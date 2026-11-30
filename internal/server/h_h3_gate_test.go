package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func TestH3GateRejectsBeforeMockSubmit(t *testing.T) {
	repo := &h3TestRepo{clips: map[string]h3.Clip{}}
	mock := h3.NewMockClient()
	api := NewH3API(repo, mock).WithReviewGate(h3ReviewGateFunc(func(context.Context, string, string, string) error {
		return &zmfseries.Error{Status: http.StatusUnprocessableEntity, Code: "h3_review_required", Message: "要求人工入选"}
	}))
	server := httptest.NewServer(api.Handler())
	defer server.Close()
	status, _ := h3TestRequest(t, server, http.MethodPost, "/api/zmf/h3/clips", map[string]any{
		"id": "blocked", "series_id": "series-1", "slot_id": "S01", "image_id": "image-1",
		"image_url": "https://example.com/frame.png", "orientation": "landscape", "resolution": "768P", "duration": 6,
	})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d, want 422", status)
	}
	submits, queries, downloads := mock.Calls()
	if submits != 0 || queries != 0 || downloads != 0 {
		t.Fatalf("external mock calls = %d/%d/%d, want zero", submits, queries, downloads)
	}
}

type h3ReviewGateFunc func(context.Context, string, string, string) error

func (f h3ReviewGateFunc) H3Eligible(ctx context.Context, series, slot, image string) error {
	return f(ctx, series, slot, image)
}
