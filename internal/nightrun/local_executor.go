package nightrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const DefaultLocalAPI = "http://127.0.0.1:18520"

type LocalExecutorConfig struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
	Timeout    time.Duration
}

// LocalExecutor never imports or calls ComfyUI. Submit has exactly one remote
// operation: POST /api/zmf/generate on the authenticated loopback API. Query
// reads the existing local task ledger by task_id.
type LocalExecutor struct {
	baseURL string
	token   string
	http    *http.Client
	timeout time.Duration
}

func NewLocalExecutor(config LocalExecutorConfig) (*LocalExecutor, error) {
	baseURL := strings.TrimSpace(config.BaseURL)
	if baseURL == "" {
		baseURL = DefaultLocalAPI
	}
	validated, err := validateLocalURL(baseURL)
	if err != nil {
		return nil, Invalid("INVALID_LOCAL_API", "本地 API 必须使用回环地址")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	clientCopy := *client
	// Never forward the local token or generation body across a redirect.
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client = &clientCopy
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &LocalExecutor{baseURL: validated, token: config.Token, http: client, timeout: timeout}, nil
}

func (e *LocalExecutor) Submit(ctx context.Context, request SubmitRequest) (SubmitResult, error) {
	if err := validateID(request.RequestID, "request_id"); err != nil {
		return SubmitResult{}, err
	}
	generate := request.Generate
	generate.Seed = request.Seed
	if err := validateGenerate(generate, "submit"); err != nil {
		return SubmitResult{}, err
	}
	raw, err := json.Marshal(generate)
	if err != nil {
		return SubmitResult{}, Invalid("INVALID_GENERATE_REQUEST", "生成请求无法序列化")
	}
	response, err := e.do(ctx, http.MethodPost, "/api/zmf/generate", bytes.NewReader(raw), request.RequestID)
	if err != nil {
		return SubmitResult{}, err
	}
	defer response.Body.Close()
	var result struct {
		TaskID  string   `json:"taskId"`
		TaskIDs []string `json:"taskIds"`
		RunID   string   `json:"runId"`
	}
	if err := decodeLimited(response.Body, 2<<20, &result); err != nil {
		return SubmitResult{}, UnknownError("INVALID_SUBMIT_RESPONSE", "提交回执无效；状态不明，需要对账")
	}
	if strings.TrimSpace(result.TaskID) == "" {
		return SubmitResult{}, UnknownError("EMPTY_TASK_ID", "提交回执缺少 task_id；状态不明，需要对账")
	}
	if len(result.TaskIDs) > 1 || (len(result.TaskIDs) == 1 && result.TaskIDs[0] != result.TaskID) {
		return SubmitResult{}, UnknownError("BATCH_SUBMIT_REJECTED", "本地接口返回了批量任务；夜跑拒绝批处理")
	}
	return SubmitResult{TaskID: result.TaskID, RunID: result.RunID}, nil
}

func (e *LocalExecutor) Query(ctx context.Context, taskID string) (Observation, error) {
	if err := validateTaskID(taskID); err != nil {
		return Observation{}, err
	}
	response, err := e.do(ctx, http.MethodGet, "/api/zmf/tasks/"+url.PathEscape(taskID), nil, "")
	if err != nil {
		return Observation{}, err
	}
	defer response.Body.Close()
	var payload struct {
		Spec struct {
			TaskID string `json:"taskId"`
		} `json:"spec"`
		Run struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"run"`
		Outputs []struct {
			TaskID  string `json:"taskId"`
			ImageID string `json:"imageId"`
			Pass    string `json:"pass"`
			SHA256  string `json:"sha256"`
			Path    string `json:"path"`
			Thumb   string `json:"thumb"`
			Width   int    `json:"width"`
			Height  int    `json:"height"`
		} `json:"outputs"`
	}
	if err := decodeLimited(response.Body, 8<<20, &payload); err != nil {
		return Observation{}, UnknownError("INVALID_QUERY_RESPONSE", "任务查询回执无效："+err.Error())
	}
	if payload.Spec.TaskID == "" || payload.Spec.TaskID != taskID {
		return Observation{}, Conflict("TASK_ID_MISMATCH", "查询返回的 task_id 与请求不一致")
	}
	observation := Observation{TaskID: taskID, RunID: payload.Run.ID}
	switch strings.ToLower(strings.TrimSpace(payload.Run.Status)) {
	case "", "queued", "pending":
		observation.State = Submitted
	case "running":
		observation.State = Running
	case "done", "completed", "success", "succeeded", "partial":
		if len(payload.Outputs) == 0 {
			observation.State, observation.ErrorCode = Running, "RESULT_PENDING"
		} else {
			observation.State = Succeeded
		}
	case "failed", "error", "canceled", "cancelled":
		observation.State, observation.ErrorCode, observation.Message = Failed, "REMOTE_FAILED", "本地生成任务失败"
	default:
		return Observation{}, UnknownError("REMOTE_STATE_UNKNOWN", "本地任务状态无法识别，保持原状态")
	}
	for _, output := range payload.Outputs {
		observation.Results = append(observation.Results, Result{
			RunID: payload.Run.ID, ImageID: output.ImageID, SpecTaskID: output.TaskID,
			Pass: output.Pass, GroupIndex: 1, SHA256: output.SHA256, Path: output.Path, Thumb: output.Thumb,
			Width: output.Width, Height: output.Height,
		})
	}
	return observation, nil
}

func (e *LocalExecutor) Reconcile(ctx context.Context, requestID, taskID string) (Observation, error) {
	if strings.TrimSpace(taskID) != "" {
		return e.Query(ctx, taskID)
	}
	_ = validateID(requestID, "request_id")
	// The current local API has no request-id lookup endpoint. Failing closed is
	// safer than inventing an idempotency guarantee or issuing another POST.
	return Observation{}, UnknownError("RECONCILE_UNSUPPORTED", "本地 API 尚不支持按 request_id 对账；保持 unknown")
}

func (e *LocalExecutor) QueueDepth(ctx context.Context) (int, error) {
	// The local task API does not expose a queue-depth endpoint. Zero means
	// unknown, not an assertion that the queue is empty.
	return 0, nil
}

func (e *LocalExecutor) do(ctx context.Context, method, path string, body io.Reader, requestID string) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, e.timeout)
	req, err := http.NewRequestWithContext(ctx, method, e.baseURL+path, body)
	if err != nil {
		cancel()
		return nil, UnknownError("LOCAL_REQUEST_INVALID", "本地 API 请求无效")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if e.token != "" {
		req.Header.Set("X-Handraw-Token", e.token)
		req.Header.Set("X-Handdraw-Token", e.token)
	}
	if requestID != "" {
		req.Header.Set("Idempotency-Key", requestID)
		req.Header.Set("X-Handdraw-Request-ID", requestID)
	}
	response, err := e.http.Do(req)
	if err != nil {
		cancel()
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, UnknownError("SUBMIT_TIMEOUT", "本地生成请求超时；状态不明，禁止重提")
		}
		return nil, UnknownError("LOCAL_API_UNREACHABLE", "本地 API 不可达；状态不明，禁止重提")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
		_ = response.Body.Close()
		cancel()
		code := localErrorCode(response.StatusCode)
		var payload struct {
			Error  string `json:"error"`
			Code   string `json:"code"`
			TaskID string `json:"taskId"`
		}
		decoded := len(raw) <= 64<<10 && json.Unmarshal(raw, &payload) == nil
		if decoded {
			if candidate := safeLocalErrorCode(payload.Code); candidate != "" {
				code = candidate
			}
		}
		if response.StatusCode == http.StatusConflict && (!decoded || safeLocalErrorCode(payload.Code) == "") {
			return nil, Conflict("LOCAL_CONFLICT_UNKNOWN", "本地 API 返回冲突；提交状态不明，禁止重提")
		}
		if decoded {
			if relatedTaskID := safeRelatedTaskID(payload.TaskID); relatedTaskID != "" {
				if code == "duplicate_semantic_signature" {
					return nil, &Error{Status: response.StatusCode, Code: code, Message: "语义签名重复；已有 task_id=" + relatedTaskID, RelatedTaskID: relatedTaskID}
				}
				return nil, &Error{Status: response.StatusCode, Code: code, Message: "本地 API 拒绝请求", RelatedTaskID: relatedTaskID}
			}
		}
		message := "本地 API 拒绝请求"
		if response.StatusCode >= 500 {
			message = "本地 API 返回错误；提交状态不明"
		}
		switch {
		case response.StatusCode >= 400 && response.StatusCode < 500:
			return nil, RemoteFailure(response.StatusCode, code, message)
		default:
			return nil, UnknownError(code, message)
		}
	}
	response.Body = &cancelReadCloser{ReadCloser: response.Body, cancel: cancel}
	return response, nil
}

type cancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
	once   sync.Once
}

func (b *cancelReadCloser) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.cancel)
	return err
}

func localErrorCode(status int) string {
	switch status {
	case http.StatusConflict:
		return "LOCAL_CONFLICT"
	case http.StatusUnauthorized, http.StatusForbidden:
		return "LOCAL_AUTH_REJECTED"
	case http.StatusNotFound:
		return "LOCAL_NOT_FOUND"
	case http.StatusUnprocessableEntity:
		return "LOCAL_VALIDATION_REJECTED"
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "LOCAL_API_UNAVAILABLE"
	default:
		return fmt.Sprintf("LOCAL_HTTP_%d", status)
	}
}

func safeLocalErrorCode(code string) string {
	code = strings.TrimSpace(code)
	switch code {
	case "duplicate_semantic_signature", "invalid_spec", "missing_fields", "forbidden_phrase", "budget_conflict", "migration_review_required", "invalid_request", "conflict", "RATE_LIMITED", "LOCKED", "BUSY", "SUBMIT_LOCK_CONFLICT", "LOCAL_CONFLICT", "LOCAL_AUTH_REJECTED", "LOCAL_NOT_FOUND", "LOCAL_VALIDATION_REJECTED", "LOCAL_API_UNAVAILABLE", "TASK_ID_MISMATCH":
		return code
	default:
		return ""
	}
}

var zmfTaskIDPattern = regexp.MustCompile(`^zmf_[0-9]{8}T[0-9]{6}_[0-9a-f]{12}$`)

func safeRelatedTaskID(taskID string) string {
	if !zmfTaskIDPattern.MatchString(taskID) {
		return ""
	}
	return taskID
}

func validateTaskID(taskID string) error {
	if err := validateID(taskID, "task_id"); err != nil {
		return err
	}
	if strings.ContainsAny(taskID, "/\\?#") {
		return Invalid("INVALID_TASK_ID", "task_id 格式无效")
	}
	return nil
}

func decodeLimited(reader io.Reader, limit int64, target any) error {
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("response too large")
	}
	return json.Unmarshal(raw, target)
}

// LocalWorkflowHealth checks the local workflow ledger and frozen SHA. It is
// separate from Executor so the executor's only submission destination remains
// /api/zmf/generate. A deployment may wrap this with its approved local ComfyUI
// health probe; this package never opens a direct ComfyUI connection.
type LocalWorkflowHealth struct {
	baseURL string
	token   string
	http    *http.Client
}

func NewLocalWorkflowHealth(config LocalExecutorConfig) (*LocalWorkflowHealth, error) {
	executor, err := NewLocalExecutor(config)
	if err != nil {
		return nil, err
	}
	return &LocalWorkflowHealth{baseURL: executor.baseURL, token: executor.token, http: executor.http}, nil
}

func (h *LocalWorkflowHealth) Healthy(ctx context.Context, plan Plan) (bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, h.baseURL+"/api/zmf/workflow", nil)
	if err != nil {
		return false, err
	}
	if h.token != "" {
		request.Header.Set("X-Handraw-Token", h.token)
		request.Header.Set("X-Handdraw-Token", h.token)
	}
	response, err := h.http.Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	var payload struct {
		Workflow struct {
			Ready          bool   `json:"ready"`
			SHA256         string `json:"sha256"`
			ExpectedSHA256 string `json:"expectedSha256"`
		} `json:"workflow"`
	}
	if response.StatusCode != http.StatusOK || decodeLimited(response.Body, 1<<20, &payload) != nil || !payload.Workflow.Ready {
		return false, nil
	}
	expected := strings.ToLower(strings.TrimSpace(payload.Workflow.ExpectedSHA256))
	actual := strings.ToLower(strings.TrimSpace(payload.Workflow.SHA256))
	if expected == "" || actual == "" || expected != actual {
		return false, nil
	}
	return plan.WorkflowSHA256 == "" || strings.EqualFold(plan.WorkflowSHA256, actual), nil
}
