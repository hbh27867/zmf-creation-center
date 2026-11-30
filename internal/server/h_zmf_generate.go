package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/jobs"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/resolve"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
)

type zmfGenerateRequest struct {
	zmfCompileRequest
	Mode         string           `json:"mode"`
	Title        string           `json:"title"`
	ModelRef     string           `json:"modelRef"`
	Resolution   string           `json:"resolution"`
	Quality      string           `json:"quality"`
	Refs         []string         `json:"refs"`
	Items        []map[string]any `json:"items"`
	Seed         int64            `json:"seed"`
	ComfyURL     string           `json:"comfyUrl"`
	DirectPrompt bool             `json:"directPrompt"`
	Prompt       string           `json:"prompt"`
}

type zmfPreparedTask struct {
	Result    spec.Result
	Signature string
	Image     store.Image
	Stored    store.ZMFSpec
}

func (s *Server) zmfGenerate(w http.ResponseWriter, r *http.Request) (any, error) {
	var body zmfGenerateRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if strings.HasPrefix(body.ModelRef, "site:") {
		return nil, bad("ZMF 独立客户端已停用网站生图模型")
	}
	if body.DirectPrompt || strings.TrimSpace(body.Prompt) != "" {
		return nil, zmfAPIError(&spec.Error{Code: "invalid_spec", Message: "prompt/directPrompt 旁路已关闭；请提交原始 items 创作字段", Field: "items"})
	}
	if len(body.Items) == 0 {
		return nil, bad("items 必须包含至少一个生成主题")
	}
	if body.Seed < 0 {
		return nil, bad("seed 不能为负数")
	}
	if strings.TrimSpace(body.ModelRef) == "" {
		body.ModelRef = "local:comfyui"
	}
	if strings.HasPrefix(body.ModelRef, "site:") {
		return nil, bad("ZMF 独立客户端已停用网站生图模型")
	}
	baseURL := strings.TrimSpace(body.ComfyURL)
	if baseURL == "" {
		baseURL = comfy.DefaultBaseURL
	}
	if _, err := comfy.ValidateBaseURL(baseURL); err != nil {
		return nil, bad(err.Error())
	}
	workflowStore, err := s.currentWorkflowStore()
	if err != nil {
		return nil, zmfWorkflowError(err)
	}
	if _, err := workflowStore.Load(); err != nil {
		return nil, zmfWorkflowError(err)
	}
	profileRaw, err := json.Marshal(workflowStore.Profile)
	if err != nil {
		return nil, err
	}
	modelHash, err := catalog.ModelProfileHash(profileRaw)
	if err != nil {
		return nil, err
	}
	hub, err := s.zmfHub(body.zmfCompileRequest)
	if err != nil {
		return nil, err
	}
	prepared := make([]zmfPreparedTask, 0, len(body.Items))
	seen := map[string]bool{}
	for index, item := range body.Items {
		input, err := resolve.Item(item, hub, modelHash, body.OutputMode, index)
		if err != nil {
			return nil, zmfAPIError(err)
		}
		result, err := spec.Compile(input, hub, modelHash, body.OutputMode, true)
		if err != nil {
			return nil, zmfAPIError(err)
		}
		result.Spec["seed"] = body.Seed
		signature, err := spec.SemanticSignature(result.Spec)
		if err != nil {
			return nil, zmfAPIError(err)
		}
		if seen[signature] {
			return nil, &apiError{Status: 422, Code: "duplicate_semantic_signature", Msg: fmt.Sprintf("items[%d] 与本次请求中的另一主题语义签名重复", index)}
		}
		seen[signature] = true
		duplicate, err := s.DB.ZMFSpecBySignature(signature)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if err == nil && duplicate.TaskID != "" {
			return nil, &apiError{Status: 409, Code: "duplicate_semantic_signature", Msg: "语义签名重复", Extra: map[string]any{"taskId": duplicate.TaskID, "field": fmt.Sprintf("items[%d]", index)}}
		}
		taskID := jobs.NewID("zmf")
		raw, _ := json.Marshal(result)
		itemRatio := normalizeChatRatio(fmt.Sprint(item["ratio"]), "16:9")
		itemRefs, err := resolveItemRefs(item, body.Refs, index)
		if err != nil {
			return nil, zmfAPIError(err)
		}
		job := jobs.Spec{ModelRef: body.ModelRef, Prompt: result.Prompt, Ratio: itemRatio, Resolution: body.Resolution, Quality: body.Quality, Refs: itemRefs}
		if body.ModelRef == "local:comfyui" {
			job.WPS = &jobs.WallpaperSpecRef{TaskID: taskID, BaseURL: baseURL}
		}
		jobMeta, _ := json.Marshal(job)
		prepared = append(prepared, zmfPreparedTask{
			Result: result, Signature: signature,
			Image: store.Image{ID: jobs.NewID("img"), Idx: index, Status: "queued", Prompt: result.Prompt, Theme: specText(result.Spec, "theme_id"), Meta: jobMeta},
			Stored: store.ZMFSpec{
				TaskID: taskID, ThemeID: specText(result.Spec, "theme_id"), RecipeID: specText(result.Spec, "recipe_id"),
				ModelProfileHash: modelHash, SourceDataHash: specText(result.Spec, "source_data_hash"),
				CompilerVersion: result.CompilerVersion, SemanticSignature: signature,
				Prompt: result.Prompt, NegativePrompt: result.NegativePrompt, Data: raw,
			},
		})
	}
	runID := jobs.NewID("run")
	images := make([]store.Image, 0, len(prepared))
	stored := make([]store.ZMFSpec, 0, len(prepared))
	compiled := make([]spec.Result, 0, len(prepared))
	taskIDs := make([]string, 0, len(prepared))
	for _, task := range prepared {
		images = append(images, task.Image)
		stored = append(stored, task.Stored)
		compiled = append(compiled, task.Result)
		taskIDs = append(taskIDs, task.Stored.TaskID)
	}
	raw, _ := json.Marshal(compiled)
	runRatio := normalizeChatRatio(fmt.Sprint(body.Items[0]["ratio"]), "16:9")
	runMeta, _ := json.Marshal(map[string]any{"zmfTaskIds": taskIDs, "ratio": runRatio, "resolution": body.Resolution, "quality": body.Quality})
	recipe, _ := json.Marshal(map[string]any{
		"styleIds": []string{specText(prepared[0].Result.Spec, "style_id")},
		"layoutId": specText(prepared[0].Result.Spec, "layout_id"),
		"colors":   []string{specText(prepared[0].Result.Spec, "color_id")},
		"ratio":    runRatio, "resolution": body.Resolution, "quality": body.Quality,
	})
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = specText(prepared[0].Result.Spec, "theme_id")
	}
	source := "local"
	if body.ModelRef != "local:comfyui" {
		source = "provider"
	}
	run := &store.Run{ID: runID, Mode: "zmf", Title: title, PromptEn: prepared[0].Result.Prompt,
		OriginalRequest: string(raw), Recipe: recipe, Source: source, Status: "queued", Dir: jobs.RunDir(runID), Meta: runMeta}
	for index := range stored {
		stored[index].RunID = runID
	}
	if err := s.DB.InsertZMFTasks(run, images, stored); err != nil {
		if errors.Is(err, store.ErrDuplicateZMFSignature) {
			return nil, &apiError{Status: 409, Code: "duplicate_semantic_signature", Msg: "语义签名重复"}
		}
		return nil, err
	}
	for _, image := range images {
		s.Jobs.Enqueue(image.ID)
	}
	responseRun, err := s.DB.GetRun(runID)
	if err != nil {
		return nil, err
	}
	responseImages, err := s.DB.Images(runID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"taskId": taskIDs[0], "taskIds": taskIDs, "runId": runID, "status": "queued",
		"compiled": prepared[0].Result, "compiledItems": compiled, "run": responseRun, "images": responseImages,
	}, nil
}

func resolveItemRefs(item map[string]any, fallback []string, index int) ([]string, error) {
	raw, exists := item["refs"]
	if !exists || raw == nil {
		return fallback, nil
	}
	values, ok := raw.([]any)
	if !ok {
		return nil, &spec.Error{Code: "invalid_spec", Message: "refs 必须是字符串数组", Field: fmt.Sprintf("items[%d].refs", index)}
	}
	refs := make([]string, 0, len(values))
	for refIndex, value := range values {
		ref, ok := value.(string)
		if !ok || strings.TrimSpace(ref) == "" {
			return nil, &spec.Error{Code: "invalid_spec", Message: "参考图路径必须是非空字符串", Field: fmt.Sprintf("items[%d].refs[%d]", index, refIndex)}
		}
		refs = append(refs, ref)
	}
	return refs, nil
}
