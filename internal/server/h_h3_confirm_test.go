package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
)

func h3ConfirmTestBody(id string, extra map[string]any) map[string]any {
	body := map[string]any{
		"id": id, "series_id": "series-1", "slot_id": "S01", "image_id": "image-1",
		"image_url": "https://example.com/frame.png", "orientation": "landscape", "resolution": "768P", "duration": 6,
		"prompt_fields": map[string]any{
			"first_frame_anchor": "A paper boat on still water", "subject_lock": "Keep the boat and occupant identity",
			"visual_system": "Teal water with amber light", "motion_arc": "The boat drifts forward",
			"camera_motion": "Slow tracking", "negative_constraints": "No text or extra people",
			"overall_soundscape": "Water and breeze", "non_diegetic_music": "None",
		},
	}
	for key, value := range extra {
		body[key] = value
	}
	return body
}

func TestH3ConfirmGateBlocksBeforeSubmit(t *testing.T) {
	for _, payload := range []string{"", "{}", `{"confirm":false}`} {
		repo := &h3TestRepo{clips: map[string]h3.Clip{}}
		handler := NewH3API(repo, h3.NewMockClient()).WithConfirmGate().Handler()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/zmf/h3/clips", strings.NewReader(payload)))
		if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), "CONFIRM_REQUIRED") {
			t.Fatalf("payload=%q status=%d body=%s", payload, recorder.Code, recorder.Body.String())
		}
		if len(repo.clips) != 0 {
			t.Fatalf("payload=%q created clips: %+v", payload, repo.clips)
		}
	}
}

func TestH3ConfirmGateAllowsExplicitConfirm(t *testing.T) {
	repo := &h3TestRepo{clips: map[string]h3.Clip{}}
	api := NewH3API(repo, h3.NewMockClient()).WithConfirmGate()
	api.Service.Root = t.TempDir()
	server := httptest.NewServer(api.Handler())
	defer server.Close()
	status, raw := h3TestRequest(t, server, http.MethodPost, "/api/zmf/h3/clips", h3ConfirmTestBody("clip-confirm", map[string]any{"confirm": true}))
	if status != http.StatusCreated {
		t.Fatalf("create status %d: %s", status, raw)
	}
}

func TestH3LegacyHarnessKeepsConfirmOptional(t *testing.T) {
	repo := &h3TestRepo{clips: map[string]h3.Clip{}}
	api := NewH3API(repo, h3.NewMockClient())
	api.Service.Root = t.TempDir()
	server := httptest.NewServer(api.Handler())
	defer server.Close()
	status, raw := h3TestRequest(t, server, http.MethodPost, "/api/zmf/h3/clips", h3ConfirmTestBody("clip-legacy", nil))
	if status != http.StatusCreated {
		t.Fatalf("legacy create status %d: %s", status, raw)
	}
}
