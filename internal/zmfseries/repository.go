package zmfseries

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Repository is the persistence boundary for the series domain. Adapters must
// return ErrNotFound for missing rows and should implement CreateSeries,
// SwapSlots and AssembleSlot atomically.
type Repository interface {
	CreateSeries(ctx context.Context, series *Series, slots []*ShotSlot) error
	ListSeries(ctx context.Context) ([]Series, error)
	GetSeries(ctx context.Context, id string) (*Series, error)
	UpdateSeries(ctx context.Context, series *Series) error
	ListSlots(ctx context.Context, seriesID string) ([]ShotSlot, error)
	GetSlot(ctx context.Context, slotID string) (*ShotSlot, error)
	UpdateSlot(ctx context.Context, slot *ShotSlot) error
	SwapSlots(ctx context.Context, seriesID, firstSlotID, secondSlotID string) error
	AssembleSlot(ctx context.Context, seriesID, slotID, candidateID string) error

	// CandidateSourceSlots identifies production evidence eligible for review.
	// Historical/imported experiment evidence must never become production candidates.
	CandidateSourceSlots(ctx context.Context, imageID string) ([]string, error)
	ListCandidates(ctx context.Context, slotID string) ([]SlotCandidate, error)
	GetCandidate(ctx context.Context, candidateID string) (*SlotCandidate, error)
	PutCandidate(ctx context.Context, candidate *SlotCandidate) error

	ListVariants(ctx context.Context, seriesID string) ([]Variant, error)
	PutVariant(ctx context.Context, variant *Variant) error

	CreatePublish(ctx context.Context, publish *Publish) error
	// ListPublish returns all records when seriesID is empty.
	ListPublish(ctx context.Context, seriesID string) ([]Publish, error)
	GetPublish(ctx context.Context, publishID string) (*Publish, error)
	UpdatePublish(ctx context.Context, publish *Publish) error
	DeletePublish(ctx context.Context, publishID string) error
}

var ErrNotFound = errors.New("zmfseries: not found")
var ErrConflict = errors.New("zmfseries: conflict")

// Error maps domain failures to the shared 404/409/422 HTTP semantics.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
	cause   error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.cause }

func invalid(code, field, message string) error {
	if code == "" {
		code = "invalid_input"
	}
	return &Error{Status: http.StatusUnprocessableEntity, Code: code, Message: message, Field: field}
}

func missing(kind, id string) error {
	return &Error{Status: http.StatusNotFound, Code: "not_found", Message: kind + " 不存在", Field: "id", cause: ErrNotFound}
}

func conflict(code, message string) error {
	return &Error{Status: http.StatusConflict, Code: code, Message: message, cause: ErrConflict}
}

func repositoryError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return missing("资源", "")
	}
	if errors.Is(err, ErrConflict) {
		return conflict("conflict", "资源状态冲突，请刷新后重试")
	}
	return err
}

func cleanRequired(value, field, label string, limit int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", invalid("", field, label+"不能为空")
	}
	if limit > 0 && len([]rune(value)) > limit {
		return "", invalid("", field, label+"过长")
	}
	return value, nil
}

func cleanList(values []string, field, label string, max int, required bool) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if seen[value] {
			return nil, invalid("", field, label+"不能重复")
		}
		seen[value] = true
		out = append(out, value)
	}
	if required && len(out) == 0 {
		return nil, invalid("", field, label+"至少需要一项")
	}
	if max > 0 && len(out) > max {
		return nil, invalid("", field, fmt.Sprintf("%s最多 %d 项", label, max))
	}
	return out, nil
}

func cloneConstraints(input map[string]any) map[string]any {
	if input == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = cloneJSONValue(value)
	}
	return out
}
