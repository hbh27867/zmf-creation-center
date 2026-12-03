package nightrun

// P0 preflight: reads ComfyUI /object_info (read-only, GET only), compares every
// node of the embedded frozen workflow against it, and produces a pass / warn /
// block verdict. It never submits anything to /prompt and never touches port
// 3415.
//
// PreflightAPI is mounted by the integrator on the existing authenticated mux
// (P6). It does not modify internal/server/routes.go and can be served on its
// own in tests through Handler().

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultObjectInfoURL is the local ComfyUI node catalogue endpoint.
	DefaultObjectInfoURL = "http://127.0.0.1:8188/object_info"
	// DefaultPreflightTimeout is the hard limit for the object_info read.
	DefaultPreflightTimeout = 10 * time.Second

	// PreflightPass means every node class, input name and COMBO value matched.
	PreflightPass = "pass"
	// PreflightWarn means the run may start but a human must accept the warning.
	PreflightWarn = "warn"
	// PreflightBlock means the run must not start.
	PreflightBlock = "block"
)

// PreflightItem is one verdict line. Level is block or warn; pass produces none.
type PreflightItem struct {
	Level     string `json:"level"`
	Kind      string `json:"kind"`
	NodeID    string `json:"node_id,omitempty"`
	ClassType string `json:"class_type,omitempty"`
	InputName string `json:"input_name,omitempty"`
	FileName  string `json:"file_name,omitempty"`
	Message   string `json:"message"`
}

// PreflightResult is the GET /api/zmf/nightrun/preflight body.
type PreflightResult struct {
	Result          string          `json:"result"`
	WorkflowSHA256  string          `json:"workflow_sha256"`
	NodeCount       int             `json:"node_count"`
	ModelCount      int             `json:"model_count"`
	UnverifiedCount int             `json:"unverified_count"`
	CheckedAt       time.Time       `json:"checked_at"`
	Items           []PreflightItem `json:"items"`
}

// PreflightConfig is fully injectable so tests never touch a real ComfyUI.
type PreflightConfig struct {
	// ObjectInfoURL defaults to http://127.0.0.1:8188/object_info.
	ObjectInfoURL string
	// ModelsDir is the ComfyUI models directory. Empty means "无法核对".
	ModelsDir string
	// Store is optional; when nil nothing is persisted.
	Store *ManifestStore
	// HTTPClient overrides the default client.
	HTTPClient *http.Client
	// Timeout defaults to 10s.
	Timeout time.Duration
	Now     func() time.Time
}

type Preflight struct {
	cfg    PreflightConfig
	client *http.Client
	now    func() time.Time
}

func NewPreflight(cfg PreflightConfig) (*Preflight, error) {
	if strings.TrimSpace(cfg.ObjectInfoURL) == "" {
		cfg.ObjectInfoURL = DefaultObjectInfoURL
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultPreflightTimeout
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	return &Preflight{cfg: cfg, client: client, now: cfg.Now}, nil
}

// PreflightAPI is the HTTP surface. Register it on the existing mux at P6.
type PreflightAPI struct {
	Preflight  *Preflight
	Store      *ManifestStore
	AcceptedBy string
	Context    context.Context
}

func (a *PreflightAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/zmf/nightrun/preflight", a.handlePreflight)
	mux.HandleFunc("POST /api/zmf/nightrun/manifest/accept", a.handleManifestAccept)
}

// Handler serves the P0 routes independently; tests use it directly.
func (a *PreflightAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Register(mux)
	return mux
}

func (a *PreflightAPI) requestContext(r *http.Request) context.Context {
	if a.Context != nil {
		return a.Context
	}
	return r.Context()
}

func (a *PreflightAPI) store() *ManifestStore {
	if a.Store != nil {
		return a.Store
	}
	if a.Preflight != nil {
		return a.Preflight.cfg.Store
	}
	return nil
}

func (a *PreflightAPI) handlePreflight(w http.ResponseWriter, r *http.Request) {
	if a.Preflight == nil {
		writePreflightError(w, Invalid("PREFLIGHT_NOT_CONFIGURED", "预检未配置"))
		return
	}
	result, err := a.Preflight.Check(a.requestContext(r))
	if err != nil {
		writePreflightError(w, err)
		return
	}
	// A read-only report: a block verdict is still HTTP 200. The 409 is raised
	// by RequirePass at the Start boundary.
	writePreflightJSON(w, http.StatusOK, result)
}

// Check runs the full read-only comparison and persists manifest + log rows.
func (p *Preflight) Check(ctx context.Context) (PreflightResult, error) {
	raw, workflowSHA, err := frozenWorkflow()
	if err != nil {
		return PreflightResult{}, err
	}
	nodes, err := parseWorkflow(raw)
	if err != nil {
		return PreflightResult{}, err
	}
	catalogue, err := p.fetchObjectInfo(ctx)
	if err != nil {
		return PreflightResult{}, err
	}

	checkedAt := p.now().UTC()
	result := PreflightResult{
		Result:         PreflightPass,
		WorkflowSHA256: workflowSHA,
		NodeCount:      len(nodes),
		CheckedAt:      checkedAt,
		Items:          []PreflightItem{},
	}

	var entries []ManifestEntry
	for _, node := range nodes {
		class, ok := catalogue[node.ClassType]
		if !ok {
			result.Items = append(result.Items, PreflightItem{
				Level:     PreflightBlock,
				Kind:      "node_class",
				NodeID:    node.ID,
				ClassType: node.ClassType,
				Message:   "ComfyUI 缺少节点类 " + node.ClassType,
			})
			continue
		}
		for _, inputName := range node.inputOrder {
			if !class.hasInput(inputName) {
				result.Items = append(result.Items, PreflightItem{
					Level:     PreflightBlock,
					Kind:      "input_name",
					NodeID:    node.ID,
					ClassType: node.ClassType,
					InputName: inputName,
					Message:   "节点类 " + node.ClassType + " 缺少输入名 " + inputName,
				})
				continue
			}
			value, isString := node.Inputs[inputName].(string)
			if !isString || !(isModelInputKey(inputName) || looksLikeModelFile(value)) {
				continue
			}
			options, isCombo := class.combo(inputName)
			if !isCombo {
				// A plain STRING input cannot be verified against a catalogue.
				continue
			}
			if !comboContains(options, value) {
				result.Items = append(result.Items, PreflightItem{
					Level:     PreflightBlock,
					Kind:      "model_file",
					NodeID:    node.ID,
					ClassType: node.ClassType,
					InputName: inputName,
					FileName:  value,
					Message:   "ComfyUI 模型列表中没有 " + value,
				})
				continue
			}
			entries = append(entries, ManifestEntry{
				WorkflowSHA256: workflowSHA,
				NodeID:         node.ID,
				InputName:      inputName,
				FileName:       value,
				CheckedAt:      checkedAt,
			})
		}
	}
	result.ModelCount = len(entries)

	// Hash the model files. An unreadable directory leaves file_sha256 NULL and
	// is reported as 无法核对; it never becomes a block by itself.
	var previous map[string]string
	if p.cfg.Store != nil {
		previous, _ = p.cfg.Store.LatestHashes(ctx, workflowSHA)
	}
	if strings.TrimSpace(p.cfg.ModelsDir) != "" {
		for i := range entries {
			path := filepath.Join(p.cfg.ModelsDir, filepath.FromSlash(normalizeModelPath(entries[i].FileName)))
			sum, size, err := hashFile(path)
			if err != nil {
				continue
			}
			entries[i].FileSHA256 = sum
			entries[i].FileBytes = size
			entries[i].Verified = true
			if old, ok := previous[manifestKey(entries[i].NodeID, entries[i].InputName, entries[i].FileName)]; ok && old != "" && old != sum {
				result.Items = append(result.Items, PreflightItem{
					Level:     PreflightWarn,
					Kind:      "model_hash",
					NodeID:    entries[i].NodeID,
					InputName: entries[i].InputName,
					FileName:  entries[i].FileName,
					Message:   "模型文件哈希已变化，需要人工确认",
				})
			}
		}
	}
	result.UnverifiedCount = len(entries)
	for _, entry := range entries {
		if entry.Verified {
			result.UnverifiedCount--
		}
	}

	if p.cfg.Store != nil {
		if len(entries) > 0 {
			if err := p.cfg.Store.RecordEntries(ctx, entries); err != nil {
				return PreflightResult{}, err
			}
		}
	}

	sortPreflightItems(result.Items)
	result.Result = preflightLevel(result.Items)
	if p.cfg.Store != nil {
		if _, err := p.cfg.Store.AppendLog(ctx, result.Result, ManifestItemJSON(result.Items), checkedAt); err != nil {
			return PreflightResult{}, err
		}
	}
	return result, nil
}

// RequirePass is the Start gate. Any block verdict yields E_PREFLIGHT_BLOCKED
// with HTTP 409; warnings are allowed and must be accepted separately.
func (p *Preflight) RequirePass(ctx context.Context) error {
	result, err := p.Check(ctx)
	if err != nil {
		return err
	}
	if result.Result == PreflightBlock {
		return Conflict("E_PREFLIGHT_BLOCKED", "预检存在阻断项，禁止开始夜跑")
	}
	return nil
}

type comfyClass struct {
	Required map[string]json.RawMessage `json:"required"`
	Optional map[string]json.RawMessage `json:"optional"`
}

func (c comfyClass) hasInput(name string) bool {
	if _, ok := c.Required[name]; ok {
		return true
	}
	_, ok := c.Optional[name]
	return ok
}

// combo returns the COMBO option list of one input. Both the legacy
// [[...], {...}] shape and the newer ["COMBO", {"options": [...]}] shape are
// accepted.
func (c comfyClass) combo(name string) ([]string, bool) {
	raw, ok := c.Required[name]
	if !ok {
		raw, ok = c.Optional[name]
	}
	if !ok {
		return nil, false
	}
	var spec []json.RawMessage
	if err := json.Unmarshal(raw, &spec); err != nil || len(spec) == 0 {
		return nil, false
	}
	var list []string
	if err := json.Unmarshal(spec[0], &list); err == nil {
		return list, true
	}
	var kind string
	if err := json.Unmarshal(spec[0], &kind); err == nil && kind == "COMBO" && len(spec) > 1 {
		var meta struct {
			Options []string `json:"options"`
		}
		if err := json.Unmarshal(spec[1], &meta); err == nil {
			return meta.Options, true
		}
	}
	return nil, false
}

func (p *Preflight) fetchObjectInfo(ctx context.Context) (map[string]comfyClass, error) {
	ctx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.ObjectInfoURL, nil)
	if err != nil {
		return nil, UnknownError("PREFLIGHT_UNAVAILABLE", "object_info 请求构造失败")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, UnknownError("PREFLIGHT_UNAVAILABLE", "无法读取 ComfyUI object_info")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, UnknownError("PREFLIGHT_UNAVAILABLE", "ComfyUI object_info 返回非 200")
	}
	var raw map[string]struct {
		Input comfyClass `json:"input"`
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64<<20))
	if err := decoder.Decode(&raw); err != nil {
		return nil, UnknownError("PREFLIGHT_UNAVAILABLE", "object_info 解析失败")
	}
	out := make(map[string]comfyClass, len(raw))
	for name, node := range raw {
		out[name] = node.Input
	}
	return out, nil
}

type graphNode struct {
	ID         string
	ClassType  string
	Inputs     map[string]any
	inputOrder []string
}

func parseWorkflow(raw []byte) ([]graphNode, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var graph map[string]struct {
		ClassType string         `json:"class_type"`
		Inputs    map[string]any `json:"inputs"`
	}
	if err := decoder.Decode(&graph); err != nil {
		return nil, fmt.Errorf("解析冻结工作流失败: %w", err)
	}
	nodes := make([]graphNode, 0, len(graph))
	for id, node := range graph {
		names := make([]string, 0, len(node.Inputs))
		for name := range node.Inputs {
			names = append(names, name)
		}
		sort.Strings(names)
		nodes = append(nodes, graphNode{ID: id, ClassType: node.ClassType, Inputs: node.Inputs, inputOrder: names})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodeIDLess(nodes[i].ID, nodes[j].ID) })
	return nodes, nil
}

func nodeIDLess(a, b string) bool {
	ai, aerr := strconv.Atoi(a)
	bi, berr := strconv.Atoi(b)
	if aerr == nil && berr == nil {
		if ai != bi {
			return ai < bi
		}
		return a < b
	}
	return a < b
}

func comboContains(options []string, value string) bool {
	target := normalizeModelPath(value)
	for _, option := range options {
		if normalizeModelPath(option) == target {
			return true
		}
	}
	return false
}

func preflightLevel(items []PreflightItem) string {
	level := PreflightPass
	for _, item := range items {
		switch item.Level {
		case PreflightBlock:
			return PreflightBlock
		case PreflightWarn:
			level = PreflightWarn
		}
	}
	return level
}

func sortPreflightItems(items []PreflightItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Level != items[j].Level {
			return items[i].Level == PreflightBlock
		}
		if items[i].NodeID != items[j].NodeID {
			return nodeIDLess(items[i].NodeID, items[j].NodeID)
		}
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].InputName < items[j].InputName
	})
}

func writePreflightJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writePreflightError(w http.ResponseWriter, err error) {
	status, code, message := http.StatusInternalServerError, "PREFLIGHT_INTERNAL", "预检内部错误"
	if structured := AsError(err); structured != nil {
		status, code, message = structured.Status, structured.Code, structured.Message
	}
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	writePreflightJSON(w, status, map[string]any{"error": message, "code": code})
}

func decodePreflightJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return &Error{Status: http.StatusBadRequest, Code: "INVALID_JSON", Message: "请求 JSON 无效"}
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return &Error{Status: http.StatusBadRequest, Code: "INVALID_JSON", Message: "请求只能包含一个 JSON 对象"}
	}
	return nil
}
