package nightrun

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalExecutorUsesServerAuthenticationHeader(t *testing.T) {
	var token, requestID string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token = r.Header.Get("X-Handraw-Token")
		requestID = r.Header.Get("Idempotency-Key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"taskId":"task-auth-regression","runId":"run-auth-regression"}`))
	}))
	defer remote.Close()

	executor, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: remote.URL, Token: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := executor.Submit(context.Background(), SubmitRequest{
		RequestID: "request-auth-regression", Seed: 42,
		Generate: GenerateRequest{Mode: "single", Items: []map[string]any{{"theme": "test"}}, Seed: 42},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.TaskID != "task-auth-regression" {
		t.Fatalf("unexpected task id: %q", result.TaskID)
	}
	if token != "test-token" {
		t.Fatalf("expected X-Handraw-Token, got %q", token)
	}
	if requestID != "request-auth-regression" {
		t.Fatalf("expected durable idempotency key, got %q", requestID)
	}
}
