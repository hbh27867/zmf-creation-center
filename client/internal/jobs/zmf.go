package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/yang0/handraw-client/internal/store"
	"github.com/yang0/handraw-client/internal/zmf/comfy"
	zmfprofile "github.com/yang0/handraw-client/internal/zmf/profile"
	"github.com/yang0/handraw-client/internal/zmf/spec"
)

type zmfOutput struct {
	Data []byte
	Pass string
	SHA  string
}

func comfyBinding(source zmfprofile.Binding) comfy.Binding {
	target := func(value zmfprofile.Target) comfy.Target {
		return comfy.Target{Node: value.Node, Field: value.Field, Optional: value.Optional, Pass: value.Pass}
	}
	out := comfy.Binding{
		Positive: target(source.Positive), Negative: target(source.Negative), NativePixels: source.NativePixels,
	}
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

func (m *Manager) runZMF(ctx context.Context, im store.Image, job Spec) ([]zmfOutput, error) {
	if m.Site != nil {
		return nil, errors.New("ZMF 本机任务不得携带网站会话")
	}
	if strings.TrimSpace(job.WPS.PromptID) != "" {
		return nil, errors.New("ComfyUI 已提交任务不能自动重提；请核对 history 后人工处理")
	}
	stored, err := m.DB.GetZMFSpec(job.WPS.TaskID)
	if err != nil {
		return nil, err
	}
	if stored.RunID != im.RunID {
		return nil, errors.New("WallpaperSpec 与作品任务不匹配")
	}
	var compiled spec.Result
	if err := json.Unmarshal(stored.Data, &compiled); err != nil {
		return nil, fmt.Errorf("WallpaperSpec 编译结果损坏：%w", err)
	}
	_, profileBinding, template, err := zmfprofile.Default()
	if err != nil {
		return nil, err
	}
	binding := comfyBinding(profileBinding)
	graph, err := comfy.ParseGraph(template)
	if err != nil {
		return nil, err
	}
	for _, violation := range binding.Verify(graph) {
		if strings.HasPrefix(violation.Code, "E_") {
			return nil, fmt.Errorf("binding %s：%s", violation.Field, violation.Msg)
		}
	}
	client, err := comfy.NewClient(comfy.Config{
		BaseURL: job.WPS.BaseURL,
		OnSubmit: func(promptID string) error {
			job.WPS.PromptID = promptID
			meta, err := json.Marshal(job)
			if err != nil {
				return err
			}
			return m.DB.UpdateImage(im.ID, map[string]any{"meta": meta, "remote_task_id": promptID})
		},
	})
	if err != nil {
		return nil, err
	}
	seedValue := int64(0)
	switch seed := compiled.Spec["seed"].(type) {
	case json.Number:
		seedValue, _ = seed.Int64()
	case float64:
		seedValue = int64(seed)
	case int64:
		seedValue = seed
	}
	outputs, err := client.Generate(ctx, graph, binding, comfy.Request{
		Positive: compiled.Prompt,
		Negative: compiled.NegativePrompt,
		Seed:     seedValue,
		Prefix:   stored.TaskID,
	})
	if err != nil {
		return nil, err
	}
	if len(outputs) == 0 || len(outputs) != len(binding.Outputs) {
		return nil, errors.New("ComfyUI 输出与 binding 标注不一致")
	}
	result := make([]zmfOutput, 0, len(outputs))
	for index, output := range outputs {
		label := binding.Outputs[index]
		if output.Pass != label.Pass || output.Node != label.Node {
			return nil, errors.New("ComfyUI 输出顺序与 binding 不一致")
		}
		if _, _, err := image.DecodeConfig(bytes.NewReader(output.Data)); err != nil {
			return nil, fmt.Errorf("输出 %s 不是有效图片：%w", output.Pass, err)
		}
		result = append(result, zmfOutput{Data: output.Data, Pass: output.Pass, SHA: output.SHA256})
	}
	promptID := outputPromptID(outputs)
	if err := m.DB.UpdateImage(im.ID, map[string]any{"remote_task_id": promptID}); err != nil {
		return nil, err
	}
	for _, output := range outputs {
		cfg, _, _ := image.DecodeConfig(bytes.NewReader(output.Data))
		if err := m.DB.PutZMFEvidence(store.ZMFEvidence{
			TaskID: stored.TaskID, ImageID: im.ID, Pass: output.Pass, SHA256: output.SHA256,
			Width: cfg.Width, Height: cfg.Height, PromptID: promptID, Backend: "comfyui-local",
		}); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func outputPromptID(outputs []comfy.Output) string {
	if len(outputs) > 0 {
		return outputs[0].PromptID
	}
	return ""
}

func (m *Manager) saveZMFExtra(im store.Image, output zmfOutput) error {
	run, err := m.DB.GetRun(im.RunID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(run.Dir, 0o755); err != nil {
		return err
	}
	pass := zmfPass(output.Pass)
	path := filepath.Join(run.Dir, fmt.Sprintf("%02d-%s%s", im.Idx+2, pass, sniffExt(output.Data)))
	if err := os.WriteFile(path, output.Data, 0o644); err != nil {
		return err
	}
	if thumb, err := makeThumb(output.Data, 480); err == nil {
		thumbPath := filepath.Join(run.Dir, ".thumbs", fmt.Sprintf("%02d-%s.jpg", im.Idx+2, pass))
		if os.MkdirAll(filepath.Dir(thumbPath), 0o755) == nil {
			_ = os.WriteFile(thumbPath, thumb, 0o644)
		}
	}
	return WriteRunJSON(m.DB, im.RunID)
}

func zmfPass(pass string) string {
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, pass)
	if clean == "" {
		return "output"
	}
	return clean
}

func (m *Manager) recordZMFPaths(im store.Image, taskID string, outputs []zmfOutput) {
	run, err := m.DB.GetRun(im.RunID)
	if err != nil {
		return
	}
	for index, output := range outputs {
		path, thumb := "", ""
		if index == 0 {
			current, err := m.DB.GetImage(im.ID)
			if err != nil {
				continue
			}
			path, thumb = current.Path, current.Thumb
		} else {
			pass := zmfPass(output.Pass)
			path = filepath.Join(run.Dir, fmt.Sprintf("%02d-%s%s", im.Idx+2, pass, sniffExt(output.Data)))
			thumb = filepath.Join(run.Dir, ".thumbs", fmt.Sprintf("%02d-%s.jpg", im.Idx+2, pass))
		}
		evidence, err := m.DB.ZMFEvidenceForPass(taskID, output.Pass)
		if err != nil {
			continue
		}
		evidence.Path, evidence.Thumb = path, thumb
		_ = m.DB.PutZMFEvidence(evidence)
	}
}
