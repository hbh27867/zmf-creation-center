package h3

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// MockClient is deterministic and never contacts a network. Function hooks are
// intended for contract tests and local development.
type MockClient struct {
	mu sync.Mutex

	SubmitFunc   func(context.Context, Request) (TaskResult, error)
	QueryFunc    func(context.Context, string) (TaskResult, error)
	DownloadFunc func(context.Context, string, string) error

	submitCalls   int
	queryCalls    int
	downloadCalls int
	tasks         map[string]TaskResult
}

func NewMockClient() *MockClient {
	return &MockClient{tasks: map[string]TaskResult{}}
}

func (m *MockClient) Submit(ctx context.Context, req Request) (TaskResult, error) {
	m.mu.Lock()
	m.submitCalls++
	call := m.submitCalls
	hook := m.SubmitFunc
	m.mu.Unlock()
	if hook != nil {
		return hook(ctx, req)
	}
	taskID := fmt.Sprintf("mock-task-%d", call)
	m.mu.Lock()
	m.tasks[taskID] = TaskResult{TaskID: taskID, Status: "queued"}
	m.mu.Unlock()
	return TaskResult{TaskID: taskID, Status: "queued"}, nil
}

func (m *MockClient) Query(ctx context.Context, taskID string) (TaskResult, error) {
	m.mu.Lock()
	m.queryCalls++
	hook := m.QueryFunc
	m.mu.Unlock()
	if hook != nil {
		return hook(ctx, taskID)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok {
		return TaskResult{}, failure("task_not_found", "H3 task not found", 404)
	}
	return task, nil
}

func (m *MockClient) Download(ctx context.Context, rawURL, destination string) error {
	m.mu.Lock()
	m.downloadCalls++
	hook := m.DownloadFunc
	m.mu.Unlock()
	if hook != nil {
		return hook(ctx, rawURL, destination)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	return os.WriteFile(destination, []byte("ZMF mock video placeholder; no media generated\n"), 0o644)
}

// SetTask installs a query result without submitting any external work.
func (m *MockClient) SetTask(taskID string, result TaskResult) {
	m.mu.Lock()
	defer m.mu.Unlock()
	result.TaskID = taskID
	m.tasks[taskID] = result
}

func (m *MockClient) Calls() (submit, query, download int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.submitCalls, m.queryCalls, m.downloadCalls
}

var _ Client = (*MockClient)(nil)
