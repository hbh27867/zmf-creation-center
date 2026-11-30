package zmfseries

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
)

// Annotation is a point in normalized image coordinates. It is review metadata,
// never a prompt fragment or model input.
type Annotation struct {
	ID     string  `json:"id"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Reason string  `json:"reason"`
	Note   string  `json:"note,omitempty"`
}

// AnnotationReasons is the existing fifteen plus the platform-safety category.
func AnnotationReasons() []string {
	out := spec.RejectionReasons()
	return append(out, PlatformSafetyReason)
}

func ValidateAnnotations(rows []Annotation) ([]Annotation, error) {
	if len(rows) > 200 {
		return nil, CompareReject(http.StatusUnprocessableEntity, "annotation_limit", "annotations", "单张图最多 200 个批注点")
	}
	reasons := map[string]bool{}
	for _, reason := range AnnotationReasons() {
		reasons[reason] = true
	}
	out := make([]Annotation, 0, len(rows))
	ids := map[string]bool{}
	for i, row := range rows {
		row.Reason = strings.TrimSpace(row.Reason)
		row.Note = strings.TrimSpace(row.Note)
		row.ID = strings.TrimSpace(row.ID)
		if row.X < 0 || row.X > 1 || row.Y < 0 || row.Y > 1 || row.X != row.X || row.Y != row.Y {
			return nil, CompareReject(http.StatusUnprocessableEntity, "annotation_position", fmt.Sprintf("annotations[%d]", i), "批注坐标必须在 0–1 之间")
		}
		if !reasons[row.Reason] {
			return nil, CompareReject(http.StatusUnprocessableEntity, "annotation_reason", fmt.Sprintf("annotations[%d].reason", i), "请选择 16 类审片原因之一")
		}
		if len([]rune(row.Note)) > 500 {
			return nil, CompareReject(http.StatusUnprocessableEntity, "annotation_note", fmt.Sprintf("annotations[%d].note", i), "自由备注最多 500 字")
		}
		if row.ID == "" {
			return nil, CompareReject(http.StatusUnprocessableEntity, "annotation_id", fmt.Sprintf("annotations[%d].id", i), "批注 ID 不能为空")
		}
		if ids[row.ID] {
			return nil, CompareReject(http.StatusUnprocessableEntity, "annotation_id", fmt.Sprintf("annotations[%d].id", i), "批注 ID 不能重复")
		}
		ids[row.ID] = true
		out = append(out, row)
	}
	return out, nil
}

func DecodeAnnotations(raw string) ([]Annotation, error) {
	if strings.TrimSpace(raw) == "" {
		return []Annotation{}, nil
	}
	var rows []Annotation
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, CompareReject(http.StatusConflict, "annotation_corrupt", "annotations", "已存批注 JSON 损坏，未覆盖原数据")
	}
	return ValidateAnnotations(rows)
}
