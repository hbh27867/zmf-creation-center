package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
)

func TestNightRunStartRequiresExplicitConfirm(t *testing.T) {
	repo := newNightRunTestRepository()
	service, err := nightrun.New(repo, nightRunTestExecutor{}, nightrun.Config{DisableWatchdog: true, DisableDiskCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	handler := NewNightRunAPI(service).Handler()
	for _, payload := range []string{"", "{}", `{"confirm":false}`} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/zmf/nightrun/plans/missing/start", strings.NewReader(payload)))
		if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), "CONFIRM_REQUIRED") {
			t.Fatalf("payload=%q status=%d body=%s", payload, recorder.Code, recorder.Body.String())
		}
	}
}

type h3QueueTestSource struct{ tasks []nightrun.QueueTask }

func (s h3QueueTestSource) H3QueueTasks(context.Context) ([]nightrun.QueueTask, error) {
	return s.tasks, nil
}

func TestQueueReadDoesNotSubmitOrRefresh(t *testing.T) {
	repo := newNightRunTestRepository()
	service, err := nightrun.New(repo, nightRunTestExecutor{}, nightrun.Config{DisableWatchdog: true, DisableDiskCheck: true,
		QueueSource: h3QueueTestSource{tasks: []nightrun.QueueTask{{ID: "accepted", Kind: "h3", Status: "accepted"}, {ID: "running", Kind: "h3", Status: "running"}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	handler := NewNightRunAPI(service).Handler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/zmf/queue", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	// Accepted and running remain in the shared active queue without any POST.
	for _, id := range []string{"accepted", "running"} {
		if _, err := service.RefreshQueueTask(context.Background(), "h3", id); err == nil {
			t.Fatal("H3 refresh must go through the query-only H3 adapter")
		}
	}
}
