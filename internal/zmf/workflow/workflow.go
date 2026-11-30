package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile"
)

const MaxWorkflowBytes = 40 << 20

var installMu sync.Mutex

type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

type State struct {
	Ready          bool   `json:"ready"`
	Path           string `json:"path"`
	Directory      string `json:"directory,omitempty"`
	Filename       string `json:"filename"`
	ExpectedSHA256 string `json:"expectedSha256"`
	SHA256         string `json:"sha256,omitempty"`
	ErrorCode      string `json:"errorCode,omitempty"`
	Error          string `json:"error,omitempty"`
}

type Loaded struct {
	Profile profile.Profile
	Binding comfy.Binding
	Raw     []byte
	Graph   comfy.Graph
	SHA256  string
	Path    string
}

type Store struct {
	Dir     string
	Profile profile.Profile
}

func NewStore(dir string) (*Store, error) {
	p, _, err := profile.Default()
	if err != nil {
		return nil, err
	}
	return &Store{Dir: dir, Profile: p}, nil
}

func DefaultStore() (*Store, error) {
	return NewStore(appdir.Workflows())
}

func (s *Store) path() (string, error) {
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return "", &Error{Code: "E_WORKFLOW_MISSING", Message: "尚未配置本机工作流目录"}
	}
	name := s.Profile.Workflow
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\\`) {
		return "", &Error{Code: "E_WORKFLOW_INVALID", Message: "工作流文件名无效"}
	}
	return filepath.Join(s.Dir, name), nil
}

func (s *Store) Status() State {
	loaded, err := s.Load()
	if err != nil {
		path, _ := s.path()
		state := State{Path: path, Directory: filepath.Dir(path), Filename: s.Profile.Workflow, ExpectedSHA256: s.Profile.Source.APISHA256}
		var wfErr *Error
		if errors.As(err, &wfErr) {
			state.ErrorCode, state.Error = wfErr.Code, wfErr.Message
		} else {
			state.ErrorCode, state.Error = "E_WORKFLOW_INVALID", err.Error()
		}
		return state
	}
	return State{
		Ready: true, Path: loaded.Path, Directory: filepath.Dir(loaded.Path), Filename: s.Profile.Workflow,
		ExpectedSHA256: s.Profile.Source.APISHA256, SHA256: loaded.SHA256,
	}
}

func (s *Store) Load() (*Loaded, error) {
	path, err := s.path()
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			if err := s.installDefault(); err != nil {
				return nil, err
			}
			return s.Load()
		}
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &Error{Code: "E_WORKFLOW_INVALID", Message: "本机工作流不是普通文件"}
	}
	if info.Size() <= 0 || info.Size() > MaxWorkflowBytes {
		return nil, &Error{Code: "E_WORKFLOW_INVALID", Message: "本机工作流为空或超过 40 MiB"}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, &Error{Code: "E_WORKFLOW_MISSING", Message: "本机工作流不存在；请重新导入"}
		}
		return nil, err
	}
	return s.validate(raw)
}

func (s *Store) installDefault() error {
	if s.Profile.ID != profile.DefaultID {
		return &Error{Code: "E_WORKFLOW_MISSING", Message: "尚未导入匹配的 MJ4.5 V2 本机工作流"}
	}
	raw, err := profile.DefaultWorkflow()
	if err != nil {
		return err
	}
	if _, err := s.validate(raw); err != nil {
		return err
	}
	installMu.Lock()
	defer installMu.Unlock()
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	path, err := s.path()
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = file.Write(raw); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

func (s *Store) Import(raw []byte) (State, error) {
	loaded, err := s.validate(raw)
	if err != nil {
		return State{}, err
	}
	if len(raw) > MaxWorkflowBytes {
		return State{}, &Error{Code: "E_WORKFLOW_INVALID", Message: "工作流超过 40 MiB"}
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return State{}, err
	}
	tmp, err := os.CreateTemp(s.Dir, ".workflow-*.tmp")
	if err != nil {
		return State{}, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return State{}, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return State{}, err
	}
	if err := tmp.Close(); err != nil {
		return State{}, err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return State{}, err
	}
	if err := os.Rename(tmpPath, loaded.Path); err != nil {
		return State{}, err
	}
	return s.Status(), nil
}

func (s *Store) validate(raw []byte) (*Loaded, error) {
	if len(raw) == 0 || len(raw) > MaxWorkflowBytes {
		return nil, &Error{Code: "E_WORKFLOW_INVALID", Message: "工作流为空或超过 40 MiB"}
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, &Error{Code: "E_WORKFLOW_INVALID_JSON", Message: "工作流不是有效 JSON：" + err.Error()}
	}
	graph, err := comfy.ParseGraph(raw)
	if err != nil {
		return nil, &Error{Code: "E_WORKFLOW_INVALID_FORMAT", Message: err.Error()}
	}
	sum := sha256.Sum256(raw)
	actual := hex.EncodeToString(sum[:])
	expected := strings.ToLower(strings.TrimSpace(s.Profile.Source.APISHA256))
	if len(expected) != 64 || actual != expected {
		return nil, &Error{Code: "E_WORKFLOW_HASH_MISMATCH", Message: fmt.Sprintf("工作流 SHA-256 不匹配：实际 %s，要求 %s", actual, expected)}
	}
	_, bindingRaw, err := profile.Default()
	if err != nil {
		return nil, err
	}
	binding := comfyBinding(bindingRaw)
	for _, output := range bindingRaw.Outputs {
		node, ok := graph[output.Node].(map[string]any)
		class, _ := node["class_type"].(string)
		if !ok || !strings.Contains(strings.ToLower(class), "saveimage") {
			return nil, &Error{Code: "E_WORKFLOW_BINDING_MISMATCH", Message: "工作流输出节点 " + output.Node + " 不存在或不是 SaveImage"}
		}
	}
	for _, violation := range binding.Verify(graph) {
		if strings.HasPrefix(violation.Code, "E_") {
			return nil, &Error{Code: "E_WORKFLOW_BINDING_MISMATCH", Message: fmt.Sprintf("工作流绑定 %s：%s", violation.Field, violation.Msg)}
		}
	}
	path, err := s.path()
	if err != nil {
		return nil, err
	}
	return &Loaded{Profile: s.Profile, Binding: binding, Raw: raw, Graph: graph, SHA256: actual, Path: path}, nil
}

func comfyBinding(source profile.Binding) comfy.Binding {
	target := func(value profile.Target) comfy.Target {
		return comfy.Target{Node: value.Node, Field: value.Field, Optional: value.Optional, Pass: value.Pass}
	}
	out := comfy.Binding{Positive: target(source.Positive), Negative: target(source.Negative), NativePixels: source.NativePixels}
	for _, value := range source.Seeds {
		out.Seeds = append(out.Seeds, target(value))
	}
	for _, value := range source.FilenamePrefix {
		out.FilenamePrefix = append(out.FilenamePrefix, target(value))
	}
	for _, value := range source.Outputs {
		out.Outputs = append(out.Outputs, comfy.OutputLabel{Node: value.Node, Pass: value.Pass})
	}
	if source.Size != nil {
		out.Size = &comfy.SizeTarget{Node: source.Size.Node, WidthField: source.Size.WidthField, HeightField: source.Size.HeightField}
	}
	return out
}
