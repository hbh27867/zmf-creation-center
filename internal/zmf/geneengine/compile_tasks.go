package geneengine

// P8 任务一：把冻结题目编译成夜跑要读的 tasks.json，并且逐条隔离失败。
//
// 旧行为是「任一 job 不满足下游 schema 就整批 422」，于是整批夜跑在编译阶段
// 全灭。这里改成逐条隔离：坏 job 只标记失败并写进 zmf_run_tasks，好 job 照常
// 写进 tasks.json；只有整批全部失败才向调用方返回 422。
//
// 本文件不改 internal/zmf/compile（那是冻结编译器），只做调用方的批处理逻辑。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
)

// CodeCompileAllFailed is returned when every job of a plan failed to compile.
const CodeCompileAllFailed = "E_COMPILE_ALL_FAILED"

// CompileTaskLine is one compiled task line. The JSON shape is exactly what
// nightrun.FrozenTasksFile reads back: {job_id, seed, render_line, negative_full}.
type CompileTaskLine struct {
	JobID        string `json:"job_id"`
	Seed         int64  `json:"seed"`
	RenderLine   string `json:"render_line"`
	NegativeFull string `json:"negative_full"`
}

// CompileFailure records one job that could not be compiled.
type CompileFailure struct {
	JobID  string `json:"job_id"`
	Reason string `json:"reason"`
}

// CompileResult counts jobs, not task lines: queued / failed are job counts so
// the caller can say "N 条里有 Y 条被跳过".
type CompileResult struct {
	Total      int
	QueuedJobs int
	FailedJobs int
	Lines      []CompileTaskLine
	Failures   []CompileFailure
}

// JobSource reads the frozen jobs of one plan. Production reads the frozen
// snapshot through director.Service.FrozenJobs; tests supply a literal list.
type JobSource interface {
	FrozenJobs(planID string) ([]director.Job, error)
}

// LineRenderer turns one job into a render line and a negative line.
type LineRenderer interface {
	RenderLines(job director.Job) (renderLine string, negativeFull string, err error)
}

// CompileService owns the batch loop, the manifest write and the failed rows.
type CompileService struct {
	Jobs     JobSource
	Renderer LineRenderer
	Store    *nightrun.RunStore
	// ManifestPath returns where the frozen task lines of one plan are written.
	ManifestPath func(planID string) string
}

// compileError is the HTTP-shaped error of this package.
type compileError struct {
	Status  int
	Code    string
	Message string
}

func (e *compileError) Error() string { return e.Message }

func writeCompileJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeCompileError(w http.ResponseWriter, err error) {
	status, code, message := http.StatusInternalServerError, "COMPILE_INTERNAL", "编译内部错误"
	if structured, ok := err.(*compileError); ok {
		status, code, message = structured.Status, structured.Code, structured.Message
	}
	writeCompileJSON(w, status, map[string]any{"error": message, "code": code})
}

// Compile walks every job on its own. One bad job never stops the batch.
func (c *CompileService) Compile(ctx context.Context, planID string) (CompileResult, error) {
	if c == nil || c.Jobs == nil || c.Renderer == nil || c.Store == nil || c.ManifestPath == nil {
		return CompileResult{}, &compileError{Status: http.StatusServiceUnavailable, Code: "COMPILE_NOT_CONFIGURED", Message: "编译未配置"}
	}
	jobs, err := c.Jobs.FrozenJobs(planID)
	if err != nil {
		return CompileResult{}, err
	}
	result := CompileResult{Total: len(jobs)}
	for _, job := range jobs {
		if reason := validateJobForCompile(job); reason != "" {
			result.Failures = append(result.Failures, CompileFailure{JobID: job.JobID, Reason: reason})
			result.FailedJobs++
			continue
		}
		renderLine, negativeFull, renderErr := c.Renderer.RenderLines(job)
		if renderErr != nil {
			result.Failures = append(result.Failures, CompileFailure{JobID: job.JobID, Reason: renderErr.Error()})
			result.FailedJobs++
			continue
		}
		if strings.TrimSpace(renderLine) == "" {
			result.Failures = append(result.Failures, CompileFailure{JobID: job.JobID, Reason: "渲染行为空"})
			result.FailedJobs++
			continue
		}
		if strings.TrimSpace(negativeFull) == "" {
			result.Failures = append(result.Failures, CompileFailure{JobID: job.JobID, Reason: "负向行为空"})
			result.FailedJobs++
			continue
		}
		for _, seed := range ExpandSeeds(Job{JobID: job.JobID}, job.SeedCount) {
			result.Lines = append(result.Lines, CompileTaskLine{
				JobID:        job.JobID,
				Seed:         int64(seed.Seed),
				RenderLine:   renderLine,
				NegativeFull: negativeFull,
			})
		}
		result.QueuedJobs++
	}
	return result, nil
}

// validateJobForCompile returns the reason a job cannot reach the night runner,
// or "" when it may be compiled. It never touches the database.
func validateJobForCompile(job director.Job) string {
	if strings.TrimSpace(job.JobID) == "" {
		return "job_id 为空"
	}
	if job.SeedCount < 1 || job.SeedCount > MaxSeedPerJob {
		return fmt.Sprintf("seed_count=%d 越界（只允许 1 到 %d）", job.SeedCount, MaxSeedPerJob)
	}
	return ""
}

// Reasons returns one reason per failed job, in job order.
func (r CompileResult) Reasons() []string {
	reasons := make([]string, 0, len(r.Failures))
	for _, failure := range r.Failures {
		reasons = append(reasons, failure.Reason)
	}
	return reasons
}

// CompileAndPersist compiles one plan and writes both sides of the outcome: the
// manifest with the queued lines and one failed row per bad job.
func (c *CompileService) CompileAndPersist(ctx context.Context, planID string) (CompileResult, error) {
	result, err := c.Compile(ctx, planID)
	if err != nil {
		return CompileResult{}, err
	}
	if err := c.persist(ctx, planID, result); err != nil {
		return CompileResult{}, err
	}
	return result, nil
}

// persist writes the manifest with the queued lines only, and records every
// failed job as one failed row in zmf_run_tasks with its reason.
func (c *CompileService) persist(ctx context.Context, planID string, result CompileResult) error {
	path := c.ManifestPath(planID)
	if strings.TrimSpace(path) == "" {
		return &compileError{Status: http.StatusServiceUnavailable, Code: "COMPILE_NOT_CONFIGURED", Message: "任务清单路径为空"}
	}
	manifest := struct {
		PlanID string            `json:"plan_id"`
		Tasks  []CompileTaskLine `json:"tasks"`
	}{PlanID: planID, Tasks: result.Lines}
	if manifest.Tasks == nil {
		manifest.Tasks = []CompileTaskLine{}
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("geneengine: 编码任务清单失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("geneengine: 创建任务清单目录失败: %w", err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("geneengine: 写入任务清单失败: %w", err)
	}
	for _, failure := range result.Failures {
		task := nightrun.RunTask{
			IdemKey:      nightrun.IdemKey(failure.JobID, 0),
			PlanID:       planID,
			JobID:        failure.JobID,
			Seed:         0,
			RenderLine:   "",
			NegativeFull: "",
			Status:       nightrun.TaskFailed,
			ErrorReason:  failure.Reason,
		}
		if err := c.Store.SaveTask(ctx, task); err != nil {
			return err
		}
	}
	return nil
}

// Handle is the HTTP entry of the compile step: POST {"plan_id": "..."}.
// Partial failure answers 200 with the counts; a fully failed batch answers
// 422 E_COMPILE_ALL_FAILED with one reason per job.
func (c *CompileService) Handle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PlanID string `json:"plan_id"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeCompileError(w, &compileError{Status: http.StatusBadRequest, Code: "INVALID_JSON", Message: "请求 JSON 无效"})
			return
		}
	}
	planID := strings.TrimSpace(body.PlanID)
	if planID == "" {
		writeCompileError(w, &compileError{Status: http.StatusUnprocessableEntity, Code: "INVALID_INPUT", Message: "plan_id 不能为空"})
		return
	}
	result, err := c.CompileAndPersist(r.Context(), planID)
	if err != nil {
		writeCompileError(w, err)
		return
	}
	if result.Total > 0 && result.QueuedJobs == 0 {
		writeCompileJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code":    CodeCompileAllFailed,
			"error":   "这批题目全部编译失败",
			"total":   result.Total,
			"failed":  result.FailedJobs,
			"reasons": result.Reasons(),
		})
		return
	}
	writeCompileJSON(w, http.StatusOK, map[string]any{
		"plan_id": planID,
		"total":   result.Total,
		"queued":  result.QueuedJobs,
		"failed":  result.FailedJobs,
	})
}
