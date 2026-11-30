package nightrun

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocalExecutorPreservesDuplicateSignatureError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{"error":"语义签名重复","code":"duplicate_semantic_signature","taskId":"zmf_20261130T104539_8ade4f3b11bf"}`)
	}))
	defer server.Close()
	executor, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, err = executor.do(context.Background(), http.MethodPost, "/api/zmf/generate", nil, "")
	structured := AsError(err)
	if structured == nil || structured.Status != 409 || structured.Code != "duplicate_semantic_signature" {
		t.Fatalf("error = %#v, want structured duplicate signature", structured)
	}
	if structured.RelatedTaskID != "zmf_20261130T104539_8ade4f3b11bf" || !strings.Contains(structured.Message, "zmf_20261130T104539_8ade4f3b11bf") {
		t.Fatalf("existing task identity lost: %#v", structured)
	}
}

func TestLocalExecutorConflictClassification(t *testing.T) {
	cases := []struct {
		name        string
		body        string
		wantCode    string
		wantUnknown bool
		wantRelated string
	}{
		{name: "malformed", body: `{`, wantCode: "LOCAL_CONFLICT_UNKNOWN", wantUnknown: true},
		{name: "missing_code", body: `{"error":"conflict"}`, wantCode: "LOCAL_CONFLICT_UNKNOWN", wantUnknown: true},
		{name: "unknown_code", body: `{"code":"sk-secret-token","taskId":"secret-token"}`, wantCode: "LOCAL_CONFLICT_UNKNOWN", wantUnknown: true},
		{name: "oversized", body: `{"code":"conflict","padding":"` + strings.Repeat("x", 64<<10) + `"}`, wantCode: "LOCAL_CONFLICT_UNKNOWN", wantUnknown: true},
		{name: "known_rejection", body: `{"code":"duplicate_semantic_signature","taskId":"zmf_20261130T104539_8ade4f3b11bf"}`, wantCode: "duplicate_semantic_signature", wantRelated: "zmf_20261130T104539_8ade4f3b11bf"},
		{name: "unsafe_task_id", body: `{"code":"duplicate_semantic_signature","taskId":"secret-token"}`, wantCode: "duplicate_semantic_signature"},
		{name: "retryable", body: `{"code":"RATE_LIMITED"}`, wantCode: "RATE_LIMITED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			executor, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			_, err = executor.do(context.Background(), http.MethodPost, "/api/zmf/generate", nil, "")
			structured := AsError(err)
			if structured == nil || structured.Status != 409 || structured.Code != tc.wantCode || structured.Unknown != tc.wantUnknown || structured.RelatedTaskID != tc.wantRelated {
				t.Fatalf("error = %#v, want code=%s unknown=%v related=%q", structured, tc.wantCode, tc.wantUnknown, tc.wantRelated)
			}
			if strings.Contains(err.Error(), "secret-token") {
				t.Fatalf("unsafe metadata leaked: %v", err)
			}
		})
	}
}

func TestLocalExecutorMalformedConflictStaysUnknownInService(t *testing.T) {
	var posts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&posts, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{`)
	}))
	defer server.Close()
	executor, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	repo := newFakeRepository()
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	item := repo.mustPlan(t, plan.ID).Items[0]
	if item.State != Unknown || item.ErrorCode != "LOCAL_CONFLICT_UNKNOWN" {
		t.Fatalf("malformed conflict item = %#v", item)
	}
	if got := atomic.LoadInt32(&posts); got != 1 {
		t.Fatalf("POST count = %d, want 1", got)
	}
}

func TestLocalExecutorKeepsResponseBodyContextAlive(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		fmt.Fprint(w, `{"spec":{"taskId":"task-1"},"run":{"id":"run-1","status":"done"},"outputs":[]}`)
	}))
	defer server.Close()
	executor, err := NewLocalExecutor(LocalExecutorConfig{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	observation, err := executor.Query(context.Background(), "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if observation.TaskID != "task-1" || observation.RunID != "run-1" {
		t.Fatalf("observation=%+v", observation)
	}
}
