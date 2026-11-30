package zmfseries

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
)

// CompareStyleIDs replaces only style_id on copies of the same structured Spec.
// It never submits jobs, changes the source Spec, or chooses a production scope.
func CompareStyleIDs(input map[string]any, styleIDs []string, compile func(map[string]any) (spec.Result, error)) ([]spec.Result, error) {
	if input == nil {
		return nil, invalid("invalid_spec", "spec", "Spec 不能为空")
	}
	if compile == nil {
		return nil, invalid("compiler_required", "spec", "编译器不能为空")
	}
	if len(styleIDs) < 2 || len(styleIDs) > 4 {
		return nil, invalid("invalid_style_count", "style_ids", "请选择 2–4 个 style_id")
	}
	seen := map[string]bool{}
	for _, id := range styleIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return nil, invalid("invalid_style_ids", "style_ids", "style_id 不能为空或重复")
		}
		seen[id] = true
	}
	results := make([]spec.Result, 0, len(styleIDs))
	for _, id := range styleIDs {
		candidate := make(map[string]any, len(input))
		for key, value := range input {
			candidate[key] = value
		}
		candidate["style_id"] = strings.TrimSpace(id)
		result, err := compile(candidate)
		if err != nil {
			return nil, invalid("compile_failed", "style_id", fmt.Sprintf("风格 %s 编译失败：%v", id, err))
		}
		if result.Spec["style_id"] != strings.TrimSpace(id) {
			return nil, invalid("compiler_contract", "style_id", "编译结果 style_id 与请求不一致")
		}
		results = append(results, result)
	}
	return results, nil
}

// TimelineRun is one evidence-backed rerun. SpecHash groups only identical Specs;
// callers must additionally constrain the query to the same series and slot.
type TimelineRun struct {
	TaskID    string `json:"task_id"`
	RunID     string `json:"run_id"`
	SpecHash  string `json:"spec_hash"`
	CreatedAt string `json:"created_at"`
	ImageID   string `json:"image_id"`
	Image     string `json:"image,omitempty"`
	Scope     string `json:"scope"`
	Pass      string `json:"pass"`
	SHA256    string `json:"sha256,omitempty"`
	Verdict   string `json:"verdict,omitempty"`
}

// Timeline returns chronological runs with deterministic ID tie-breaking.
func Timeline(runs []TimelineRun) []TimelineRun {
	out := append([]TimelineRun(nil), runs...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		if out[i].TaskID != out[j].TaskID {
			return out[i].TaskID < out[j].TaskID
		}
		return out[i].Pass < out[j].Pass
	})
	return out
}

// CompareHTTPError lets adapters retain 422 semantics without importing server.
type CompareHTTPError struct {
	Status int
	Code   string
	Field  string
	Msg    string
}

func (e *CompareHTTPError) Error() string { return e.Msg }

func CompareReject(status int, code, field, message string) error {
	if status == 0 {
		status = http.StatusUnprocessableEntity
	}
	return &CompareHTTPError{Status: status, Code: code, Field: field, Msg: message}
}
