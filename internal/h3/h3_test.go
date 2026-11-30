package h3

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

type memoryRepo struct {
	mu    sync.Mutex
	clips map[string]Clip
}

func newMemoryRepo() *memoryRepo { return &memoryRepo{clips: map[string]Clip{}} }

func (r *memoryRepo) Create(clip Clip) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.clips[clip.ID]; exists {
		return ErrDuplicate
	}
	r.clips[clip.ID] = clip
	return nil
}

func (r *memoryRepo) Get(id string) (Clip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	clip, ok := r.clips[id]
	if !ok {
		return Clip{}, ErrNotFound
	}
	return clip, nil
}

func (r *memoryRepo) Update(clip Clip) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.clips[clip.ID]; !ok {
		return ErrNotFound
	}
	r.clips[clip.ID] = clip
	return nil
}

func (r *memoryRepo) ListBySeries(seriesID string) ([]Clip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var clips []Clip
	for _, clip := range r.clips {
		if clip.SeriesID == seriesID {
			clips = append(clips, clip)
		}
	}
	return clips, nil
}

func (r *memoryRepo) RecoverSubmitting() (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for id, clip := range r.clips {
		if clip.Status != StatusSubmitting {
			continue
		}
		clip.Status = StatusUnknown
		clip.ErrorCode = "WORKER_CRASH"
		r.clips[id] = clip
		count++
	}
	return count, nil
}

func TestRecoverSubmittingNeverResubmits(t *testing.T) {
	repo := newMemoryRepo()
	service := NewService(NewMockClient(), repo)
	if err := repo.Create(Clip{ID: "interrupted", SeriesID: "series-1", SlotID: "S01", ImageID: "image-1", Status: StatusSubmitting, Verdict: VerdictPending}); err != nil {
		t.Fatal(err)
	}
	count, err := service.RecoverSubmitting()
	if err != nil || count != 1 {
		t.Fatalf("recover count=%d err=%v", count, err)
	}
	clip, err := service.Get(context.Background(), "interrupted")
	if err != nil {
		t.Fatal(err)
	}
	if clip.Status != StatusUnknown || clip.ErrorCode != "WORKER_CRASH" || clip.H3TaskID != "" {
		t.Fatalf("unexpected recovered clip: %#v", clip)
	}
	if count, err := service.RecoverSubmitting(); err != nil || count != 0 {
		t.Fatalf("second recover count=%d err=%v", count, err)
	}
}

func testPrompt() PromptFields {
	return PromptFields{
		FirstFrameAnchor:    "A paper boat sits centered on still water",
		SubjectLock:         "Preserve the boat geometry and single warm occupant",
		VisualSystem:        "Muted teal water and amber rim light",
		SeriesID:            "series-1",
		SlotID:              "S01",
		ImageID:             "image-1",
		Orientation:         "landscape",
		MotionArc:           "The boat drifts forward as ripples widen",
		CameraMotion:        "Slow lateral tracking",
		NegativeConstraints: "No extra people, no text, no camera shake",
		OverallSoundscape:   "Water laps and a soft breeze",
		NonDiegeticMusic:    "None",
	}
}

func testInput() CreateClipInput {
	return CreateClipInput{
		SeriesID:    "series-1",
		SlotID:      "S01",
		ImageID:     "image-1",
		ImageURL:    "https://example.com/first-frame.png",
		Orientation: Landscape,
		Resolution:  "768P",
		Duration:    6,
		Prompt:      testPrompt(),
	}
}

func TestBuildPromptStrictTemplateReplacement(t *testing.T) {
	fields := testPrompt()
	got, err := BuildPrompt(fields)
	if err != nil {
		t.Fatal(err)
	}
	want := DeliveryTemplateV1
	replacements := map[string]string{
		"first_frame_anchor":   fields.FirstFrameAnchor,
		"subject_lock":         fields.SubjectLock,
		"visual_system":        fields.VisualSystem,
		"series_id":            fields.SeriesID,
		"slot_id":              fields.SlotID,
		"image_id":             fields.ImageID,
		"orientation":          fields.Orientation,
		"motion_arc":           fields.MotionArc,
		"camera_motion":        fields.CameraMotion,
		"negative_constraints": fields.NegativeConstraints,
		"overall_soundscape":   fields.OverallSoundscape,
		"non_diegetic_music":   fields.NonDiegeticMusic,
	}
	for key, value := range replacements {
		want = strings.ReplaceAll(want, "{{"+key+"}}", value)
	}
	if got != want {
		t.Fatalf("prompt is not strict template replacement:\n%s", got)
	}
	if strings.Contains(got, "{{") || strings.Count(got, "integrated_multimodal_description:") != 1 {
		t.Fatal("prompt contains unresolved or injected headings")
	}
	if !strings.HasPrefix(got, "For the target video, at 0.00 seconds") {
		t.Fatal("I2VA alignment instruction must be first")
	}
}

func TestBuildPromptRejectsFreeFormInjection(t *testing.T) {
	for _, mutate := range []func(*PromptFields){
		func(p *PromptFields) { p.MotionArc = "motion\nintegrated_multimodal_description: injected" },
		func(p *PromptFields) { p.SubjectLock = "subject\n\noverall_soundscape: injected" },
		func(p *PromptFields) { p.VisualSystem = "{{subject_lock}}" },
		func(p *PromptFields) { p.FirstFrameAnchor = "" },
	} {
		fields := testPrompt()
		mutate(&fields)
		if _, err := BuildPrompt(fields); err == nil {
			t.Fatalf("expected template injection/missing field rejection: %+v", fields)
		}
	}
}

func TestMockClientSubmitQueryDownloadAndFailure(t *testing.T) {
	ctx := context.Background()
	mock := NewMockClient()
	req := Request{Prompt: "prompt", ImageURL: "https://example.com/a.png", Resolution: "768P", Duration: 6}
	task, err := mock.Submit(ctx, req)
	if err != nil || task.TaskID == "" || task.Status != "queued" {
		t.Fatalf("submit: %+v %v", task, err)
	}
	queued, err := mock.Query(ctx, task.TaskID)
	if err != nil || queued.Status != "queued" {
		t.Fatalf("query queued: %+v %v", queued, err)
	}
	mock.SetTask(task.TaskID, TaskResult{Status: "succeeded", URL: "https://example.com/video.mp4"})
	succeeded, err := mock.Query(ctx, task.TaskID)
	if err != nil || succeeded.URL == "" {
		t.Fatalf("query succeeded: %+v %v", succeeded, err)
	}
	destination := filepath.Join(t.TempDir(), "clip.mp4")
	if err := mock.Download(ctx, succeeded.URL, destination); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(destination); err != nil || !strings.Contains(string(data), "mock") {
		t.Fatalf("mock download: %q %v", data, err)
	}
	mock.QueryFunc = func(context.Context, string) (TaskResult, error) {
		return TaskResult{}, errors.New("mock query failure")
	}
	if _, err := mock.Query(ctx, task.TaskID); err == nil {
		t.Fatal("expected query failure")
	}
	mock.DownloadFunc = func(context.Context, string, string) error { return errors.New("mock download failure") }
	if err := mock.Download(ctx, succeeded.URL, destination); err == nil {
		t.Fatal("expected download failure")
	}
	submit, query, download := mock.Calls()
	if submit != 1 || query != 3 || download != 2 {
		t.Fatalf("calls = %d/%d/%d", submit, query, download)
	}
}

func TestServiceSubmitQueryDownloadAndVerdict(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo()
	mock := NewMockClient()
	service := NewService(mock, repo)
	service.Root = t.TempDir()
	input := testInput()
	input.ID = "clip-1"

	clip, err := service.Submit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if clip.Status != StatusSubmitted || clip.H3TaskID == "" || clip.H3Prompt == "" {
		t.Fatalf("submitted clip: %+v", clip)
	}
	mock.SetTask(clip.H3TaskID, TaskResult{Status: "running"})
	clip, err = service.Query(ctx, clip.ID)
	if err != nil || clip.Status != StatusRunning {
		t.Fatalf("running clip: %+v %v", clip, err)
	}
	mock.SetTask(clip.H3TaskID, TaskResult{Status: "succeeded", URL: "https://example.com/video.mp4", Resolution: "768P", Duration: 6})
	clip, err = service.Refresh(ctx, clip.ID)
	if err != nil {
		t.Fatal(err)
	}
	if clip.Status != StatusSucceeded || clip.FilePath == "" {
		t.Fatalf("downloaded clip: %+v", clip)
	}
	wantPath := filepath.Join(service.Root, "series", "series-1", "clips", "landscape", "clip-1.mp4")
	if clip.FilePath != wantPath {
		t.Fatalf("path = %q, want %q", clip.FilePath, wantPath)
	}
	if _, err := os.Stat(wantPath); err != nil {
		t.Fatal(err)
	}
	clip, err = service.SetVerdict(ctx, clip.ID, VerdictPass, ReasonNone)
	if err != nil || clip.Verdict != VerdictPass {
		t.Fatalf("pass verdict: %+v %v", clip, err)
	}
	if _, err := service.SetVerdict(ctx, clip.ID, VerdictReject, ReasonNone); err == nil {
		t.Fatal("reject without reason must fail")
	}
	submit, _, _ := mock.Calls()
	if submit != 1 {
		t.Fatalf("unexpected resubmission: %d", submit)
	}
}

func TestDuplicateSubmissionDoesNotPostAgain(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo()
	mock := NewMockClient()
	service := NewService(mock, repo)
	input := testInput()
	input.ID = "duplicate-1"
	if _, err := service.Submit(ctx, input); err != nil {
		t.Fatal(err)
	}
	clip, err := service.Submit(ctx, input)
	if err == nil || clip.Status != StatusSubmitted {
		t.Fatalf("duplicate submission: %+v %v", clip, err)
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Code != "duplicate_submission" || typed.HTTPStatus != 409 {
		t.Fatalf("duplicate error: %v", err)
	}
	submit, _, _ := mock.Calls()
	if submit != 1 {
		t.Fatalf("duplicate caused %d submissions", submit)
	}
}

func TestQueryPersistsRemoteFailureWithoutResubmit(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo()
	mock := NewMockClient()
	service := NewService(mock, repo)
	input := testInput()
	input.ID = "remote-failure"
	clip, err := service.Submit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetTask(clip.H3TaskID, TaskResult{Status: "failed", ErrorCode: "1026", ErrorMessage: "sensitive content"})
	clip, err = service.Query(ctx, clip.ID)
	if err != nil || clip.Status != StatusFailed || clip.ErrorCode != "1026" {
		t.Fatalf("remote failure: %+v %v", clip, err)
	}
	submit, query, _ := mock.Calls()
	if submit != 1 || query != 1 {
		t.Fatalf("remote failure calls = %d/%d", submit, query)
	}
}

func TestUnknownSubmitNeverAutomaticallyRetries(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo()
	mock := NewMockClient()
	mock.SubmitFunc = func(context.Context, Request) (TaskResult, error) {
		return TaskResult{}, errors.New("timeout after sending request")
	}
	service := NewService(mock, repo)
	input := testInput()
	input.ID = "unknown-1"
	clip, err := service.Submit(ctx, input)
	if err == nil || !errors.Is(err, ErrUnknown) || clip.Status != StatusUnknown {
		t.Fatalf("unknown submit: %+v %v", clip, err)
	}
	if _, err := service.Submit(ctx, input); err == nil || !errors.Is(err, ErrUnknown) {
		t.Fatalf("idempotent unknown replay: %v", err)
	}
	if _, err := service.Retry(ctx, clip.ID, input.ImageURL); err == nil || !errors.Is(err, ErrUnknown) {
		t.Fatalf("unknown retry: %v", err)
	}
	submit, _, _ := mock.Calls()
	if submit != 1 {
		t.Fatalf("unknown caused %d submissions", submit)
	}
}

func TestUnknownRemoteStatusDoesNotResubmit(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo()
	mock := NewMockClient()
	service := NewService(mock, repo)
	input := testInput()
	input.ID = "clip-unknown-status"
	clip, err := service.Submit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	mock.SetTask(clip.H3TaskID, TaskResult{Status: "mystery"})
	clip, err = service.Refresh(ctx, clip.ID)
	if err == nil || clip.Status != StatusUnknown {
		t.Fatalf("unknown remote status: %+v %v", clip, err)
	}
	if _, err := service.Retry(ctx, clip.ID, input.ImageURL); err == nil {
		t.Fatal("unknown remote status must not be retryable")
	}
	submit, query, _ := mock.Calls()
	if submit != 1 || query != 1 {
		t.Fatalf("calls after unknown = submit %d query %d", submit, query)
	}
}

func TestFailedSubmitAndRetryCeiling(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo()
	mock := NewMockClient()
	mock.SubmitFunc = func(context.Context, Request) (TaskResult, error) {
		return TaskResult{}, &Error{Code: "invalid_input", Message: "rejected", HTTPStatus: 422}
	}
	service := NewService(mock, repo)
	input := testInput()
	input.ID = "failed-1"
	clip, err := service.Submit(ctx, input)
	if err == nil || clip.Status != StatusFailed {
		t.Fatalf("failed submit: %+v %v", clip, err)
	}
	mock.SubmitFunc = nil
	clip, err = service.Retry(ctx, clip.ID, input.ImageURL)
	if err != nil || clip.RetryCount != 1 || clip.Status != StatusSubmitted {
		t.Fatalf("explicit retry: %+v %v", clip, err)
	}
	stored, _ := repo.Get(clip.ID)
	stored.Status = StatusFailed
	stored.RetryCount = MaxRetries
	if err := repo.Update(stored); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Retry(ctx, clip.ID, input.ImageURL); !errors.Is(err, ErrRetryDisabled) {
		t.Fatalf("retry ceiling: %v", err)
	}
	submit, _, _ := mock.Calls()
	if submit != 2 {
		t.Fatalf("retry ceiling caused another submit: %d", submit)
	}
}

func TestCutSheetExportsOnlyPassClipsAndWritesJSON(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo()
	service := NewService(NewMockClient(), repo)
	service.Root = t.TempDir()
	now := time.Date(2026, 11, 29, 1, 2, 3, 0, time.UTC)
	service.Now = func() time.Time { return now }
	sourceDir := t.TempDir()
	for _, clip := range []Clip{
		{ID: "land-pass", SeriesID: "series-1", SlotID: "S01", Orientation: Landscape, Status: StatusSucceeded, Verdict: VerdictPass, FilePath: filepath.Join(sourceDir, "land.mp4"), CreatedAt: now},
		{ID: "portrait-pass", SeriesID: "series-1", SlotID: "S02", Orientation: Portrait, Status: StatusSucceeded, Verdict: VerdictPass, FilePath: filepath.Join(sourceDir, "portrait.mp4"), CreatedAt: now},
		{ID: "rejected", SeriesID: "series-1", SlotID: "S03", Orientation: Landscape, Status: StatusSucceeded, Verdict: VerdictReject, VerdictReason: ReasonMotionFail, FilePath: filepath.Join(sourceDir, "reject.mp4"), CreatedAt: now},
	} {
		if err := os.WriteFile(clip.FilePath, []byte(clip.ID), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := repo.Create(clip); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := service.ExportCutSheet(ctx, "series-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Clips) != 2 {
		t.Fatalf("manifest has %d clips", len(manifest.Clips))
	}
	for _, clip := range manifest.Clips {
		if clip.Verdict != VerdictPass {
			t.Fatal("non-pass clip exported")
		}
		if _, err := os.Stat(clip.FilePath); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{
		filepath.Join(service.Root, "series", "series-1", "cut_sheet.json"),
		filepath.Join(service.Root, "series", "series-1", "clips", "landscape", "cut_sheet.json"),
		filepath.Join(service.Root, "series", "series-1", "clips", "portrait", "cut_sheet.json"),
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var decoded CutSheet
		if err := json.Unmarshal(raw, &decoded); err != nil || decoded.SeriesID != "series-1" {
			t.Fatalf("invalid manifest %s: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(service.Root, "series", "series-1", "clips", "landscape", "S03_rejected.mp4")); !os.IsNotExist(err) {
		t.Fatal("rejected clip was exported")
	}
	if _, err := service.ExportCutSheet(ctx, "series-1"); err != nil {
		t.Fatalf("repeat export must atomically replace manifests/files: %v", err)
	}
}

func TestHTTPClientFromExistingKeyring(t *testing.T) {
	t.Setenv("ZMF_SECRETS", "memory")
	if err := secrets.Set(secrets.ProviderKey(ProviderID), "keyring-test-key"); err != nil {
		t.Fatal(err)
	}
	client, err := NewHTTPClientFromKeyring()
	if err != nil {
		t.Fatal(err)
	}
	if client.baseURL != DefaultBaseURL || client.apiKey != "keyring-test-key" {
		t.Fatal("live client did not use the official base URL and existing keyring entry")
	}
}

func TestHTTPClientVerifiedRequestQueryAndDownload(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/video_generation":
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer test-key" {
				t.Errorf("create method/auth = %s %q", r.Method, r.Header.Get("Authorization"))
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			allowed := map[string]bool{"model": true, "content": true, "resolution": true, "duration": true, "response_format": true}
			for key := range body {
				if !allowed[key] {
					t.Errorf("unverified request field %q", key)
				}
			}
			if body["model"] != ModelH3 || body["resolution"] != "768P" || body["duration"] != float64(6) || body["response_format"] != "task" {
				t.Errorf("create body = %#v", body)
			}
			content := body["content"].([]any)
			if len(content) != 2 {
				t.Fatalf("content = %#v", content)
			}
			image := content[1].(map[string]any)
			if image["type"] != "image_url" || image["role"] != "first_frame" {
				t.Errorf("image item = %#v", image)
			}
			writeH3TestJSON(w, map[string]any{"task_id": "task-1"})
		case "/v2/query/video_generation/task-1":
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-key" {
				t.Errorf("query method/auth = %s %q", r.Method, r.Header.Get("Authorization"))
			}
			writeH3TestJSON(w, map[string]any{"task": map[string]any{
				"id": "task-1", "status": "succeeded", "resolution": "768P", "duration": 6,
				"content": map[string]any{"url": server.URL + "/video.mp4"},
			}})
		case "/video.mp4":
			if r.Header.Get("Authorization") != "" {
				t.Error("download must not carry API authorization")
			}
			_, _ = io.WriteString(w, "mock mp4 bytes")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewHTTPClient(HTTPClientConfig{BaseURL: server.URL, APIKey: "test-key", AllowHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	task, err := client.Submit(ctx, Request{Prompt: "prompt", ImageURL: "https://example.com/frame.png", Resolution: "768P", Duration: 6})
	if err != nil || task.TaskID != "task-1" {
		t.Fatalf("submit = %+v %v", task, err)
	}
	result, err := client.Query(ctx, task.TaskID)
	if err != nil || result.Status != "succeeded" || result.URL == "" {
		t.Fatalf("query = %+v %v", result, err)
	}
	destination := filepath.Join(t.TempDir(), "video.mp4")
	if err := client.Download(ctx, result.URL, destination); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(destination); err != nil || string(data) != "mock mp4 bytes" {
		t.Fatalf("download = %q %v", data, err)
	}
}

func TestHTTPClientServerFailureIsUnknownAndNotRetried(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	client, err := NewHTTPClient(HTTPClientConfig{BaseURL: server.URL, APIKey: "test-key", AllowHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Submit(context.Background(), Request{Prompt: "prompt", ImageURL: "https://example.com/frame.png", Resolution: "768P", Duration: 6})
	if err == nil || !errors.Is(err, ErrUnknown) || calls != 1 {
		t.Fatalf("server failure = %v, calls = %d", err, calls)
	}
}

func writeH3TestJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
