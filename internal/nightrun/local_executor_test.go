package nightrun

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocalExecutorUsesOnlyLocalGenerateAndTaskAPI(t *testing.T) {
	var posts, gets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/zmf/generate":
			posts.Add(1)
			if r.Method != http.MethodPost || r.Header.Get("X-Handdraw-Token") != "local-token" || r.Header.Get("Idempotency-Key") != "request-1" || r.Header.Get("X-Handdraw-Request-ID") != "request-1" {
				t.Errorf("unexpected submit method/headers: %s %#v", r.Method, r.Header)
			}
			var body GenerateRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Items) != 1 || body.Seed != 42 {
				t.Errorf("unexpected generate body: %#v, %v", body, err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"taskId": "task-1", "runId": "run-1"})
		case "/api/zmf/tasks/task-1":
			gets.Add(1)
			if r.Method != http.MethodGet {
				t.Errorf("query method = %s", r.Method)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"spec":    map[string]any{"taskId": "task-1"},
				"run":     map[string]any{"id": "run-1", "status": "done"},
				"outputs": []map[string]any{{"taskId": "task-1", "imageId": "image-1"}},
			})
		default:
			t.Errorf("executor touched forbidden endpoint %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	executor, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: server.URL, Token: "local-token"})
	if err != nil {
		t.Fatal(err)
	}
	request := SubmitRequest{RequestID: "request-1", Seed: 42, Generate: GenerateRequest{Items: []map[string]any{{"theme_id": "theme"}}}}
	result, err := executor.Submit(context.Background(), request)
	if err != nil || result.TaskID != "task-1" {
		t.Fatalf("submit = %#v, %v", result, err)
	}
	observation, err := executor.Query(context.Background(), result.TaskID)
	if err != nil || observation.State != Succeeded || len(observation.Results) != 1 {
		t.Fatalf("query = %#v, %v", observation, err)
	}
	if posts.Load() != 1 || gets.Load() != 1 {
		t.Fatalf("post/get = %d/%d", posts.Load(), gets.Load())
	}
}

func TestLocalExecutorRejectsRemoteRedirectAndBatchResponse(t *testing.T) {
	if _, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: "https://example.com"}); err == nil {
		t.Fatal("non-loopback API accepted")
	}
	var reached atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached.Store(true) }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/api/zmf/generate", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	executor, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: redirect.URL, Token: "must-not-leak"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = executor.Submit(context.Background(), SubmitRequest{RequestID: "request-1", Generate: GenerateRequest{Items: []map[string]any{{"theme_id": "theme"}}}})
	if err == nil || reached.Load() {
		t.Fatalf("redirect submit error=%v reached=%t", err, reached.Load())
	}

	batch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"taskId": "task-1", "taskIds": []string{"task-1", "task-2"}})
	}))
	defer batch.Close()
	executor, err = NewLocalExecutor(LocalExecutorConfig{BaseURL: batch.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, err = executor.Submit(context.Background(), SubmitRequest{RequestID: "request-1", Generate: GenerateRequest{Items: []map[string]any{{"theme_id": "theme"}}}})
	if typed := AsError(err); typed == nil || typed.Code != "BATCH_SUBMIT_REJECTED" {
		t.Fatalf("batch error = %v", err)
	}
}

func TestLocalExecutorUnknownWithoutTaskOnlyReconciles(t *testing.T) {
	executor, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: "http://127.0.0.1:1", Timeout: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := executor.Reconcile(context.Background(), "request-unknown", ""); err == nil || !strings.Contains(err.Error(), "request_id") {
		t.Fatalf("unsupported reconcile error = %v", err)
	}
	if _, err := executor.Query(context.Background(), "../escape"); err == nil {
		t.Fatal("path-like task ID accepted")
	}
}
