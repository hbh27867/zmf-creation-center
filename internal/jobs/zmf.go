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

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy"
	zmfprofile "github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow"
)

type zmfOutput struct {
	Data []byte
	Pass string
	SHA  string
}

func (m *Manager) runZMF(ctx context.Context, im store.Image, job Spec) ([]zmfOutput, error) {
	if strings.TrimSpace(job.WPS.PromptID) != "" && strings.TrimSpace(job.WPS.TaskID) == "" {
		return nil, errors.New("ComfyUI 恢复任务缺少 WallpaperSpec taskId")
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
	workflowStore := m.Workflows
	if workflowStore == nil {
		workflowStore, err = workflow.DefaultStore()
		if err != nil {
			return nil, err
		}
	}
	loaded, err := workflowStore.Load()
	if err != nil {
		return nil, err
	}
	graph, binding := loaded.Graph, loaded.Binding
	templateHash, err := zmfprofile.TemplateSHA256(loaded.Raw)
	if err != nil {
		return nil, err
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
	var outputs []comfy.Output
	if strings.TrimSpace(job.WPS.PromptID) != "" {
		outputs, err = client.Recover(ctx, job.WPS.PromptID, binding)
	} else {
		seedValue := int64(0)
		switch seed := compiled.Spec["seed"].(type) {
		case json.Number:
			seedValue, _ = seed.Int64()
		case float64:
			seedValue = int64(seed)
		case int64:
			seedValue = seed
		}
		outputs, err = client.Generate(ctx, graph, binding, comfy.Request{
			Positive: compiled.Prompt,
			Negative: compiled.NegativePrompt,
			Seed:     seedValue,
			Prefix:   stored.TaskID,
		})
	}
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
			WorkflowTemplateSHA256: templateHash,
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

func (m *Manager) recordZMFPaths(im store.Image, taskID string, outputs []zmfOutput) error {
	run, err := m.DB.GetRun(im.RunID)
	if err != nil {
		return err
	}
	for index, output := range outputs {
		path, thumb := "", ""
		if index == 0 {
			current, err := m.DB.GetImage(im.ID)
			if err != nil {
				return err
			}
			path, thumb = current.Path, current.Thumb
		} else {
			pass := zmfPass(output.Pass)
			path = filepath.Join(run.Dir, fmt.Sprintf("%02d-%s%s", im.Idx+2, pass, sniffExt(output.Data)))
			thumb = filepath.Join(run.Dir, ".thumbs", fmt.Sprintf("%02d-%s.jpg", im.Idx+2, pass))
		}
		evidence, err := m.DB.ZMFEvidenceForPass(taskID, output.Pass)
		if err != nil {
			return err
		}
		evidence.Path, evidence.Thumb = path, thumb
		if err := m.DB.PutZMFEvidence(evidence); err != nil {
			return err
		}
		// H15: the per-image run.json sidecar is a backup of the evidence row;
		// SQLite stays the source of truth, so a sidecar failure must never
		// fail the generation.
		_, _ = store.WriteZMFImageRunManifest(m.DB, evidence)
	}
	return nil
}
