package jobs

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/site"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

func TestSiteReferenceJobFailsBeforeEncodingOrNetwork(t *testing.T) {
	siteSrv, siteCalls := newSiteRequestMock(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "jobs_site_refs_disabled.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	refs := []string{filepath.Join(t.TempDir(), "orig.png"), filepath.Join(t.TempDir(), "guide.png")}
	for _, path := range refs {
		if err := os.WriteFile(path, testTinyPNGBytes(), 0o600); err != nil {
			t.Fatalf("write reference image: %v", err)
		}
	}
	runID := "run_site_refs_disabled"
	insertSiteJob(t, db, &store.Run{
		ID: runID, Mode: "edit", Title: "停用网站参考图任务", Model: "site:gpt-image-2.5", Source: "site", Status: "queued", Dir: t.TempDir(),
	}, store.Image{
		ID: "img_site_refs_disabled", Idx: 0, Status: "queued", Prompt: "基于参考图编辑",
	}, Spec{
		ModelRef:   "site:gpt-image-2.5",
		Prompt:     "基于参考图编辑",
		Ratio:      "3:4",
		Refs:       refs,
		RequestID:  "req_edit_disabled",
		QuoteID:    "quote_edit_disabled",
		QuoteIndex: 0,
		SiteBody:   map[string]any{"model": "gpt-image-2.5", "mode": "edit", "prompt": "基于参考图编辑"},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var requeued atomic.Int32
	events, emit := siteEventCollector(&requeued)
	jm := New(db, site.NewWithBase(siteSrv.URL, "test"), emit)
	jm.Start(ctx, 1)
	waitForSiteFailure(t, events, "img_site_refs_disabled")
	assertSiteJobDisabled(t, db, jm, "img_site_refs_disabled", runID, siteCalls)
	if got := requeued.Load(); got != 0 {
		t.Fatalf("disabled site reference job emitted %d requeue events, want 0", got)
	}
}

func TestPersistedSiteTaskDoesNotRecoverOrResurrect(t *testing.T) {
	siteSrv, siteCalls := newSiteRequestMock(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "jobs_site_recovery_disabled.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	runID := "run_site_recovery_disabled"
	insertSiteJob(t, db, &store.Run{
		ID: runID, Mode: "edit", Title: "停用网站恢复任务", Model: "site:gpt-image-2.5", Source: "site", Status: "running", Dir: t.TempDir(),
	}, store.Image{
		ID: "img_site_recovery_disabled", Idx: 0, Status: "running", RemoteTaskID: "task_after_520", Prompt: "旧网站任务",
	}, Spec{
		ModelRef:   "site:gpt-image-2.5",
		Prompt:     "旧网站任务",
		Ratio:      "3:4",
		RequestID:  "req_after_520",
		QuoteID:    "quote_after_520",
		QuoteIndex: 0,
		SiteBody:   map[string]any{"model": "gpt-image-2.5", "mode": "edit"},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var requeued atomic.Int32
	events, emit := siteEventCollector(&requeued)
	jm := New(db, site.NewWithBase(siteSrv.URL, "test"), emit)
	jm.Start(ctx, 1)
	waitForSiteFailure(t, events, "img_site_recovery_disabled")
	assertSiteJobDisabled(t, db, jm, "img_site_recovery_disabled", runID, siteCalls)
	if got := requeued.Load(); got != 0 {
		t.Fatalf("persisted site job emitted %d requeue events, want 0", got)
	}
}
