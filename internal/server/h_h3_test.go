package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
)

type h3TestRepo struct {
	mu    sync.Mutex
	clips map[string]h3.Clip
}

func (r *h3TestRepo) Create(clip h3.Clip) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.clips[clip.ID]; ok {
		return h3.ErrDuplicate
	}
	r.clips[clip.ID] = clip
	return nil
}
func (r *h3TestRepo) Get(id string) (h3.Clip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	clip, ok := r.clips[id]
	if !ok {
		return h3.Clip{}, h3.ErrNotFound
	}
	return clip, nil
}
func (r *h3TestRepo) Update(clip h3.Clip) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.clips[clip.ID]; !ok {
		return h3.ErrNotFound
	}
	r.clips[clip.ID] = clip
	return nil
}
func (r *h3TestRepo) RecoverSubmitting() (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for id, clip := range r.clips {
		if clip.Status == h3.StatusSubmitting {
			clip.Status = h3.StatusUnknown
			clip.ErrorCode = "WORKER_CRASH"
			r.clips[id] = clip
			count++
		}
	}
	return count, nil
}

func (r *h3TestRepo) ListBySeries(seriesID string) ([]h3.Clip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var clips []h3.Clip
	for _, clip := range r.clips {
		if clip.SeriesID == seriesID {
			clips = append(clips, clip)
		}
	}
	return clips, nil
}

func TestH3APIMockLifecycleAndCutSheet(t *testing.T) {
	repo := &h3TestRepo{clips: map[string]h3.Clip{}}
	mock := h3.NewMockClient()
	api := NewH3API(repo, mock)
	api.Service.Root = t.TempDir()
	server := httptest.NewServer(api.Handler())
	defer server.Close()

	body := map[string]any{
		"id": "clip-1", "series_id": "series-1", "slot_id": "S01", "image_id": "image-1",
		"image_url": "https://example.com/frame.png", "orientation": "landscape", "resolution": "768P", "duration": 6,
		"prompt_fields": map[string]any{
			"first_frame_anchor":   "A paper boat on still water",
			"subject_lock":         "Keep the boat and occupant identity",
			"visual_system":        "Teal water with amber light",
			"motion_arc":           "The boat drifts forward",
			"camera_motion":        "Slow tracking",
			"negative_constraints": "No text or extra people",
			"overall_soundscape":   "Water and breeze",
			"non_diegetic_music":   "None",
		},
	}
	status, raw := h3TestRequest(t, server, http.MethodPost, "/api/zmf/h3/clips", body)
	if status != http.StatusCreated {
		t.Fatalf("create status %d: %s", status, raw)
	}
	var clip h3.Clip
	if err := json.Unmarshal(raw, &clip); err != nil || clip.H3TaskID == "" || clip.Status != h3.StatusSubmitted {
		t.Fatalf("create response: %+v %v", clip, err)
	}

	status, raw = h3TestRequest(t, server, http.MethodGet, "/api/zmf/h3/clips/clip-1", nil)
	if status != http.StatusOK {
		t.Fatalf("get status %d: %s", status, raw)
	}
	mock.SetTask(clip.H3TaskID, h3.TaskResult{Status: "succeeded", URL: "https://example.com/video.mp4"})
	status, raw = h3TestRequest(t, server, http.MethodPost, "/api/zmf/h3/clips/clip-1/refresh", nil)
	if status != http.StatusOK {
		t.Fatalf("refresh status %d: %s", status, raw)
	}
	if err := json.Unmarshal(raw, &clip); err != nil || clip.Status != h3.StatusSucceeded || clip.FilePath == "" {
		t.Fatalf("refresh response: %+v %v", clip, err)
	}
	if _, err := os.Stat(clip.FilePath); err != nil {
		t.Fatal(err)
	}

	status, raw = h3TestRequest(t, server, http.MethodPost, "/api/zmf/h3/clips/clip-1/verdict", map[string]any{
		"verdict": "pass", "verdict_reason": "none",
	})
	if status != http.StatusOK {
		t.Fatalf("verdict status %d: %s", status, raw)
	}
	status, raw = h3TestRequest(t, server, http.MethodPost, "/api/zmf/series/series-1/cut-sheet", nil)
	if status != http.StatusOK {
		t.Fatalf("cut-sheet status %d: %s", status, raw)
	}
	var manifest h3.CutSheet
	if err := json.Unmarshal(raw, &manifest); err != nil || len(manifest.Clips) != 1 {
		t.Fatalf("cut-sheet response: %+v %v", manifest, err)
	}
	if _, err := os.Stat(filepath.Join(api.Service.Root, "series", "series-1", "cut_sheet.json")); err != nil {
		t.Fatal(err)
	}

	// A free-form h3_prompt is not part of the frozen request contract.
	body["h3_prompt"] = "do not accept arbitrary prose"
	status, raw = h3TestRequest(t, server, http.MethodPost, "/api/zmf/h3/clips", body)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("free-form prompt status %d: %s", status, raw)
	}
	submit, _, _ := mock.Calls()
	if submit != 1 {
		t.Fatalf("free-form request caused a submit: %d", submit)
	}

	// Retry-of is explicit and still obeys the hard retry ceiling.
	stored, _ := repo.Get(clip.ID)
	stored.Status = h3.StatusFailed
	stored.RetryCount = h3.MaxRetries
	if err := repo.Update(stored); err != nil {
		t.Fatal(err)
	}
	retryBody := map[string]any{
		"series_id": "series-1", "slot_id": "S01", "image_id": "image-1",
		"image_url": "https://example.com/frame.png", "orientation": "landscape", "resolution": "768P", "duration": 6,
		"retry_of": "clip-1",
	}
	status, raw = h3TestRequest(t, server, http.MethodPost, "/api/zmf/h3/clips", retryBody)
	if status != http.StatusConflict {
		t.Fatalf("retry ceiling status %d: %s", status, raw)
	}
	submit, _, _ = mock.Calls()
	if submit != 1 {
		t.Fatalf("retry ceiling caused a submit: %d", submit)
	}
}

func h3TestRequest(t *testing.T, server *httptest.Server, method, path string, body any) (int, []byte) {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, server.URL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buffer bytes.Buffer
	if _, err := buffer.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, buffer.Bytes()
}
