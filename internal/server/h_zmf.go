package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/jobs"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow"
)

type zmfCompileRequest struct {
	Spec             map[string]any `json:"spec"`
	Catalog          map[string]any `json:"catalog,omitempty"`
	ModelProfileHash string         `json:"modelProfileHash"`
	OutputMode       string         `json:"outputMode,omitempty"`
	Denied           []string       `json:"denied,omitempty"`
}

type zmfTaskRequest struct {
	zmfCompileRequest
	Seed     int64  `json:"seed"`
	Generate bool   `json:"generate"`
	ComfyURL string `json:"comfyUrl"`
}

type zmfVerdictRequest struct {
	Verdict      string `json:"verdict"`
	RejectReason string `json:"rejectReason"`
}

func zmfAPIError(err error) error {
	var se *spec.Error
	if errors.As(err, &se) {
		return &apiError{Status: 400, Code: se.Code, Msg: se.Message, Extra: map[string]any{"field": se.Field, "sourceIds": se.SourceIDs}}
	}
	return err
}

func zmfWorkflowError(err error) error {
	var wfErr *workflow.Error
	if errors.As(err, &wfErr) {
		return &apiError{Status: http.StatusUnprocessableEntity, Code: wfErr.Code, Msg: wfErr.Message}
	}
	return err
}

func (s *Server) currentWorkflowStore() (*workflow.Store, error) {
	if s.workflowStore != nil {
		return s.workflowStore, nil
	}
	store, err := workflow.DefaultStore()
	if err != nil {
		return nil, err
	}
	return store, nil
}

func (s *Server) zmfWorkflowStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	store, err := s.currentWorkflowStore()
	if err != nil {
		return nil, zmfWorkflowError(err)
	}
	return map[string]any{"workflow": store.Status(), "profile": store.Profile}, nil
}

func (s *Server) zmfWorkflowImport(w http.ResponseWriter, r *http.Request) (any, error) {
	store, err := s.currentWorkflowStore()
	if err != nil {
		return nil, zmfWorkflowError(err)
	}
	r.Body = http.MaxBytesReader(w, r.Body, workflow.MaxWorkflowBytes+(1<<20))
	if err := r.ParseMultipartForm(workflow.MaxWorkflowBytes); err != nil {
		return nil, bad("工作流上传失败：请选择不超过 40 MiB 的 JSON 文件")
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, bad("缺少工作流文件")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, workflow.MaxWorkflowBytes+1))
	if err != nil {
		return nil, bad("读取工作流失败")
	}
	state, err := store.Import(raw)
	if err != nil {
		return nil, zmfWorkflowError(err)
	}
	return map[string]any{"ok": true, "workflow": state}, nil
}

func deniedSet(ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			out[id] = true
		}
	}
	return out
}

func (s *Server) zmfHub(request zmfCompileRequest) (*catalog.Hub, error) {
	var hub *catalog.Hub
	var err error
	if request.Catalog != nil {
		hub, err = catalog.New(request.Catalog)
		if err != nil {
			return nil, bad(err.Error())
		}
		raw, _ := json.Marshal(request.Catalog)
		if err := s.DB.PutDoc(&store.Doc{Kind: "zmf_catalog", ID: "active", Name: "ZMF active catalog", Data: raw}); err != nil {
			return nil, err
		}
	} else {
		doc, err := s.DB.GetDoc("zmf_catalog", "active")
		if errors.Is(err, store.ErrNotFound) {
			return nil, bad("尚未导入 ZMF 目录")
		}
		if err != nil {
			return nil, err
		}
		hub, err = catalog.Parse(doc.Data)
		if err != nil {
			return nil, bad(err.Error())
		}
	}
	active, err := hub.Active(deniedSet(request.Denied))
	if err != nil {
		return nil, zmfAPIError(err)
	}
	return active, nil
}

func (s *Server) zmfCompile(request zmfCompileRequest) (spec.Result, *catalog.Hub, error) {
	if strings.TrimSpace(request.ModelProfileHash) == "" {
		return spec.Result{}, nil, bad("缺少 modelProfileHash")
	}
	hub, err := s.zmfHub(request)
	if err != nil {
		return spec.Result{}, nil, err
	}
	result, err := spec.Compile(request.Spec, hub, request.ModelProfileHash, request.OutputMode, true)
	if err != nil {
		return spec.Result{}, nil, zmfAPIError(err)
	}
	return result, hub, nil
}

func (s *Server) zmfCatalog(w http.ResponseWriter, r *http.Request) (any, error) {
	var body zmfCompileRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	hub, err := s.zmfHub(body)
	if err != nil {
		return nil, err
	}
	rawHash, err := hub.RawSHA256()
	if err != nil {
		return nil, err
	}
	sourceHash, err := hub.SourceDataHash()
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, key := range []string{"STYLES", "COLORS", "LAYOUTS", "SCENES", "RECIPES"} {
		counts[key] = len(hub.Rows(key))
	}
	return map[string]any{"ok": true, "hubSha256": rawHash, "sourceDataHash": sourceHash, "poolRevision": hub.String("POOL_REVISION"), "counts": counts}, nil
}

func (s *Server) zmfCompileHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	var body zmfCompileRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	result, _, err := s.zmfCompile(body)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Server) zmfCreateTask(w http.ResponseWriter, r *http.Request) (any, error) {
	var body zmfTaskRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !body.Generate {
		return nil, conflict("ZMF 任务必须显式 generate=true；仅预览请使用 /api/zmf/compile")
	}
	if body.Seed < 0 {
		return nil, bad("seed 不能为负数")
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
	result, _, err := s.zmfCompile(body.zmfCompileRequest)
	if err != nil {
		return nil, err
	}
	result.Spec["seed"] = body.Seed
	signature, err := spec.SemanticSignature(result.Spec)
	if err != nil {
		return nil, zmfAPIError(err)
	}
	duplicate, err := s.DB.ZMFSpecBySignature(signature)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if err == nil && duplicate.TaskID != "" {
		return nil, &apiError{Status: 409, Code: "duplicate_semantic_signature", Msg: "语义签名重复", Extra: map[string]any{"taskId": duplicate.TaskID}}
	}
	taskID, runID := jobs.NewID("zmf"), jobs.NewID("run")
	raw, _ := json.Marshal(result)
	runMeta, _ := json.Marshal(map[string]any{"zmfTaskId": taskID})
	jobMeta, _ := json.Marshal(jobs.Spec{
		ModelRef: "local:comfyui", Prompt: result.Prompt, Ratio: "16:9",
		WPS: &jobs.WallpaperSpecRef{TaskID: taskID, BaseURL: baseURL},
	})
	image := store.Image{ID: jobs.NewID("img"), Status: "queued", Prompt: result.Prompt, Meta: jobMeta}
	run := &store.Run{ID: runID, Mode: "zmf", Title: specText(result.Spec, "theme_id"), PromptEn: result.Prompt,
		OriginalRequest: string(raw), Source: "local", Status: "queued", Dir: jobs.RunDir(runID), Meta: runMeta}
	if err := s.DB.InsertZMFTask(run, []store.Image{image}, store.ZMFSpec{
		TaskID: taskID, RunID: runID, ThemeID: specText(result.Spec, "theme_id"), RecipeID: specText(result.Spec, "recipe_id"),
		CatalogMode: specText(result.Spec, "catalog_mode"),
		ModelProfileHash: specText(result.Spec, "model_profile_hash"), SourceDataHash: specText(result.Spec, "source_data_hash"),
		CompilerVersion: result.CompilerVersion, SemanticSignature: signature, Prompt: result.Prompt,
		NegativePrompt: result.NegativePrompt, Data: raw,
	}); err != nil {
		if errors.Is(err, store.ErrDuplicateZMFSignature) {
			return nil, &apiError{Status: 409, Code: "duplicate_semantic_signature", Msg: "语义签名重复"}
		}
		return nil, err
	}
	s.Jobs.Enqueue(image.ID)
	return map[string]any{"taskId": taskID, "runId": runID, "status": "queued", "compiled": result}, nil
}

func specText(value map[string]any, key string) string {
	text, _ := value[key].(string)
	return text
}

func (s *Server) zmfTask(w http.ResponseWriter, r *http.Request) (any, error) {
	taskID := r.PathValue("id")
	stored, err := s.DB.GetZMFSpec(taskID)
	if err != nil {
		return nil, err
	}
	run, err := s.DB.GetRun(stored.RunID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.DB.ZMFEvidence(taskID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"spec": blindZMFSpec(stored), "run": run, "outputs": evidence}, nil
}

func (s *Server) zmfVerdict(w http.ResponseWriter, r *http.Request) (any, error) {
	var body zmfVerdictRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	stored, err := s.DB.SetZMFVerdict(r.PathValue("id"), body.Verdict, body.RejectReason)
	if err != nil {
		return nil, bad(err.Error())
	}
	return stored, nil
}

func (s *Server) zmfTasks(w http.ResponseWriter, r *http.Request) (any, error) {
	runs, total, err := s.DB.ListRuns(store.RunQuery{Mode: "zmf", Limit: 100, Offset: qint(r, "offset", 0)})
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(runs))
	for _, run := range runs {
		specs, err := s.DB.ZMFSpecs(run.ID)
		if err != nil {
			return nil, err
		}
		for _, stored := range specs {
			evidence, err := s.DB.ZMFEvidence(stored.TaskID)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{"spec": blindZMFSpec(stored), "run": run, "outputs": evidence})
		}
	}
	return map[string]any{"items": out, "total": total}, nil
}

func (s *Server) zmfRejectReasons(w http.ResponseWriter, r *http.Request) (any, error) {
	return map[string]any{"items": store.ZMFRejectReasons()}, nil
}
