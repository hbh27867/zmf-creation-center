package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

// NightRunAPI is mounted by the integrator on the existing authenticated mux.
// It does not modify routes.go and can also be served independently in tests.
type NightRunAPI struct {
	Service *nightrun.Service
	Context context.Context
	H3      *H3API
	Repo    *store.NightRunRepository
}

func NewNightRunAPI(service *nightrun.Service) *NightRunAPI {
	return &NightRunAPI{Service: service}
}

func (a *NightRunAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/zmf/nightrun/plans", a.createPlan)
	mux.HandleFunc("POST /api/zmf/nightrun/plans/{id}/freeze", a.freezePlan)
	mux.HandleFunc("POST /api/zmf/nightrun/plans/{id}/start", a.startPlan)
	mux.HandleFunc("POST /api/zmf/nightrun/plans/{id}/settle", a.settlePlan)
	mux.HandleFunc("GET /api/zmf/nightrun/plans/{id}", a.getPlan)
	mux.HandleFunc("GET /api/zmf/nightrun/plans/{id}/events", a.planEvents)
	mux.HandleFunc("GET /api/zmf/nightrun/plans/{id}/report", a.planReport)
	mux.HandleFunc("GET /api/zmf/nightrun/plans/{id}/summary", a.planSummary)
	mux.HandleFunc("POST /api/zmf/nightrun/items/{id}/reconcile", a.reconcileItem)
	mux.HandleFunc("POST /api/zmf/nightrun/items/{id}/retry", a.retryItem)
	mux.HandleFunc("GET /api/zmf/nightrun/controller", a.controllerStatus)
	mux.HandleFunc("POST /api/zmf/nightrun/stop", a.stopNightRun)
	mux.HandleFunc("GET /api/zmf/nightrun/plans", a.listPlans)
	mux.HandleFunc("GET /api/zmf/queue", a.queue)
	mux.HandleFunc("POST /api/zmf/queue/resume", a.resumeQueue)
	mux.HandleFunc("POST /api/zmf/queue/tasks/{id}/refresh", a.refreshQueueTask)
	mux.HandleFunc("POST /api/zmf/queue/tasks/{id}/fallback", a.queueFallback)
}

func (a *NightRunAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Register(mux)
	return mux
}

func (a *NightRunAPI) requestContext(r *http.Request) context.Context {
	if a.Context != nil {
		return a.Context
	}
	return r.Context()
}

func (a *NightRunAPI) createPlan(w http.ResponseWriter, r *http.Request) {
	var body nightrun.CreatePlanRequest
	if err := decodeNightRun(w, r, &body); err != nil {
		writeNightRunError(w, err)
		return
	}
	plan, err := a.Service.CreatePlan(a.requestContext(r), body)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusCreated, plan)
}

func (a *NightRunAPI) freezePlan(w http.ResponseWriter, r *http.Request) {
	plan, err := a.Service.Freeze(a.requestContext(r), r.PathValue("id"))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, plan)
}

func (a *NightRunAPI) startPlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}
	// An absent body is a missing confirmation, not a malformed request.
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeNightRunError(w, &nightrun.Error{Status: 400, Code: "INVALID_JSON", Message: "请求 JSON 无效"})
		return
	}
	result, err := a.Service.StartWithConfirm(a.requestContext(r), r.PathValue("id"), body.Confirm)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, result)
}

func (a *NightRunAPI) settlePlan(w http.ResponseWriter, r *http.Request) {
	plan, err := a.Service.Settle(a.requestContext(r), r.PathValue("id"))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, plan)
}

func (a *NightRunAPI) getPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := a.Service.GetPlan(a.requestContext(r), r.PathValue("id"))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	aggregates, err := a.Service.Aggregates(a.requestContext(r))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, struct {
		nightrun.Plan
		Aggregates []nightrun.PlanAggregate `json:"aggregates"`
	}{Plan: plan, Aggregates: aggregates})
}

func (a *NightRunAPI) planEvents(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	events, err := a.Service.Events(a.requestContext(r), r.PathValue("id"), after, limit)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, events)
}

func (a *NightRunAPI) planReport(w http.ResponseWriter, r *http.Request) {
	report, err := a.Service.Settlement(a.requestContext(r), r.PathValue("id"))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, report)
}

func (a *NightRunAPI) planSummary(w http.ResponseWriter, r *http.Request) {
	if _, err := a.Service.GetPlan(a.requestContext(r), r.PathValue("id")); err != nil {
		writeNightRunError(w, err)
		return
	}
	if a.Repo == nil {
		writeNightRunError(w, nightrun.Invalid("REPO_UNAVAILABLE", "汇总需要共享本地台账"))
		return
	}
	summary, err := a.Repo.PlanSummary(a.requestContext(r), r.PathValue("id"))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, summary)
}

func (a *NightRunAPI) reconcileItem(w http.ResponseWriter, r *http.Request) {
	item, err := a.Service.Reconcile(a.requestContext(r), r.PathValue("id"))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, item)
}

func (a *NightRunAPI) retryItem(w http.ResponseWriter, r *http.Request) {
	var body nightrun.RetryRequest
	if err := decodeNightRun(w, r, &body); err != nil {
		writeNightRunError(w, err)
		return
	}
	item, err := a.Service.Retry(a.requestContext(r), r.PathValue("id"), body.Reason)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, item)
}

func (a *NightRunAPI) controllerStatus(w http.ResponseWriter, r *http.Request) {
	controller := a.Service.Controller()
	if controller == nil {
		writeNightRunError(w, nightrun.Invalid("CONTROLLER_NOT_CONFIGURED", "夜跑控制器未配置"))
		return
	}
	status, err := controller.Status(a.requestContext(r))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, status)
}

func (a *NightRunAPI) stopNightRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if err := decodeNightRun(w, r, &body); err != nil {
		writeNightRunError(w, err)
		return
	}
	if !body.Confirm {
		writeNightRunError(w, nightrun.Invalid("CONFIRM_REQUIRED", "停止夜跑必须显式 confirm=true"))
		return
	}
	controller := a.Service.Controller()
	if controller == nil {
		writeNightRunError(w, nightrun.Invalid("CONTROLLER_NOT_CONFIGURED", "夜跑控制器未配置"))
		return
	}
	if err := controller.RequestStop(a.requestContext(r)); err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, map[string]any{"status": "stop_requested"})
}

func (a *NightRunAPI) listPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := a.Service.ListPlans(a.requestContext(r))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

func (a *NightRunAPI) queue(w http.ResponseWriter, r *http.Request) {
	snapshot, err := a.Service.Queue(a.requestContext(r))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, snapshot)
}

// ResumeH3Queue is the restart continuation boundary. It only queries durable
// task IDs; there is deliberately no Submit call in this method.
func (a *NightRunAPI) ResumeH3Queue(ctx context.Context) error {
	if a.Repo == nil || a.H3 == nil || a.H3.Service == nil {
		return nil
	}
	tasks, err := a.Repo.H3QueueTasks(ctx)
	if err != nil {
		return err
	}
	var problems []error
	for _, task := range tasks {
		if task.Kind != "h3" || task.TaskID == "" {
			continue
		}
		switch task.Status {
		case "accepted", "submitted", "running":
			if _, err := a.H3.Service.Refresh(ctx, task.ID); err != nil {
				problems = append(problems, err)
			}
		}
	}
	return errors.Join(problems...)
}

func (a *NightRunAPI) resumeQueue(w http.ResponseWriter, r *http.Request) {
	if err := a.ResumeH3Queue(a.requestContext(r)); err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, map[string]any{"status": "queried", "resubmitted": false})
}

func (a *NightRunAPI) refreshQueueTask(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	id := r.PathValue("id")
	if kind == "h3" {
		if a.H3 == nil || a.H3.Service == nil {
			writeNightRunError(w, nightrun.Invalid("QUEUE_KIND_UNAVAILABLE", "H3 队列未配置"))
			return
		}
		clip, err := a.H3.Service.Refresh(a.requestContext(r), id)
		if err != nil {
			writeH3Error(w, err)
			return
		}
		writeNightRunJSON(w, http.StatusOK, nightrun.QueueTask{ID: clip.ID, Kind: "h3", SeriesID: clip.SeriesID, SlotID: clip.SlotID,
			TaskID: clip.H3TaskID, Status: string(clip.Status), CreatedAt: clip.CreatedAt, OutputPath: clip.FilePath,
			OutputPaths: []string{clip.FilePath}, ErrorCode: string(clip.ErrorCode), Message: clip.ErrorMessage})
		return
	}
	task, err := a.Service.RefreshQueueTask(a.requestContext(r), kind, id)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeNightRunJSON(w, http.StatusOK, task)
}

func (a *NightRunAPI) queueFallback(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if a.Repo == nil {
		writeNightRunError(w, nightrun.Invalid("FALLBACK_UNAVAILABLE", "备选图需要共享本地台账"))
		return
	}
	task, found, err := a.Repo.QueueFallback(a.requestContext(r), kind, r.PathValue("id"))
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	if !found {
		writeNightRunError(w, nightrun.Conflict("BACKUP_NOT_FOUND", "没有已落盘的备选图；未创建新任务"))
		return
	}
	writeNightRunJSON(w, http.StatusOK, task)
}

func decodeNightRun(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return &nightrun.Error{Status: 400, Code: "INVALID_JSON", Message: "请求 JSON 无效"}
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return &nightrun.Error{Status: 400, Code: "INVALID_JSON", Message: "请求只能包含一个 JSON 对象"}
	}
	return nil
}

func writeNightRunJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeNightRunError(w http.ResponseWriter, err error) {
	status, code := http.StatusInternalServerError, "NIGHTRUN_INTERNAL"
	message := "夜跑内部错误"
	var structured *nightrun.Error
	switch {
	case errors.As(err, &structured):
		status, code, message = structured.Status, structured.Code, structured.Message
	case errors.Is(err, nightrun.ErrNotFound):
		status, code, message = http.StatusNotFound, "NOT_FOUND", "夜跑资源不存在"
	case errors.Is(err, nightrun.ErrConflict):
		status, code, message = http.StatusConflict, "CONFLICT", "夜跑状态冲突"
	case errors.Is(err, nightrun.ErrBusy):
		status, code, message = http.StatusServiceUnavailable, "DATABASE_BUSY", "数据库繁忙，计划已暂停"
	default:
		if status >= 400 {
			code = strings.ToUpper(code)
		}
	}
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	if status >= 500 {
		message = "夜跑操作失败，请查看结构化事件日志"
	}
	writeNightRunJSON(w, status, map[string]any{"error": message, "code": code})
}
