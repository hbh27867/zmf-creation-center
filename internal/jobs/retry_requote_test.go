package jobs

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/site"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

func TestSiteRetryFailsWithoutRequoteOrResurrection(t *testing.T) {
	siteSrv, siteCalls := newSiteRequestMock(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "jobs_site_retry_disabled.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	runID := "run_site_retry_disabled"
	insertSiteJob(t, db, &store.Run{
		ID: runID, Mode: "series", Title: "停用网站重试", Model: "site:gpt-image-2.5", Source: "site", Status: "failed", Dir: t.TempDir(),
	}, store.Image{
		ID: "img_site_retry_disabled", Idx: 0, Status: "failed", Error: "旧网站错误", RemoteTaskID: "task_old", Prompt: "旧网站任务",
	}, Spec{
		ModelRef:   "site:gpt-image-2.5",
		Prompt:     "旧网站任务",
		Ratio:      "3:4",
		RequestID:  "req_old",
		QuoteID:    "quote_old",
		QuoteIndex: 1,
		SiteBody:   map[string]any{"model": "gpt-image-2.5", "prompt": "旧网站任务"},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var requeued atomic.Int32
	events, emit := siteEventCollector(&requeued)
	jm := New(db, site.NewWithBase(siteSrv.URL, "test"), emit)
	jm.Start(ctx, 1)

	for attempt := 1; attempt <= 2; attempt++ {
		if err := jm.Retry("img_site_retry_disabled"); err != nil {
			t.Fatalf("retry %d failed: %v", attempt, err)
		}
		waitForSiteFailure(t, events, "img_site_retry_disabled")
		assertSiteJobDisabled(t, db, jm, "img_site_retry_disabled", runID, siteCalls)
	}
	if got := requeued.Load(); got != 0 {
		t.Fatalf("disabled site retries emitted %d requeue events, want 0", got)
	}
}
