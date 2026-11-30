package jobs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
	"github.com/hbh27867/zmf-creation-center/client/internal/site"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

const testTinyPNGB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

const siteGenerationDisabledError = "ZMF 客户端已停用网站生成任务"

func testTinyPNGBytes() []byte {
	b, _ := base64.StdEncoding.DecodeString(testTinyPNGB64)
	return b
}

func newSiteRequestMock(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	calls := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "site requests are disabled", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

func insertSiteJob(t *testing.T, db *store.DB, run *store.Run, im store.Image, spec Spec) {
	t.Helper()
	meta, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	im.RunID = run.ID
	im.Meta = meta
	if err := db.InsertRun(run, []store.Image{im}); err != nil {
		t.Fatalf("insert site job: %v", err)
	}
}

func siteEventCollector(requeued *atomic.Int32) (chan Event, func(Event)) {
	terminal := make(chan Event, 16)
	return terminal, func(ev Event) {
		if ev.Type != "image" {
			return
		}
		switch ev.Status {
		case "queued":
			requeued.Add(1)
		case "failed", "done", "canceled":
			terminal <- ev
		}
	}
}

func waitForSiteFailure(t *testing.T, events <-chan Event, imageID string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev := <-events:
			if ev.ImageID != imageID {
				continue
			}
			if ev.Status != "failed" {
				t.Fatalf("site image %s status = %q, want failed", imageID, ev.Status)
			}
			return
		case <-timer.C:
			t.Fatalf("timed out waiting for site image %s to fail directly", imageID)
		}
	}
}

func assertSiteJobDisabled(t *testing.T, db *store.DB, mgr *Manager, imageID, runID string, calls *atomic.Int32) {
	t.Helper()
	im, err := db.GetImage(imageID)
	if err != nil {
		t.Fatalf("get site image: %v", err)
	}
	if im.Status != "failed" || im.Error != siteGenerationDisabledError {
		t.Fatalf("site image status=%q error=%q, want failed with %q", im.Status, im.Error, siteGenerationDisabledError)
	}
	if im.Path != "" {
		t.Fatalf("disabled site image unexpectedly has output path %q", im.Path)
	}
	run, err := db.GetRun(runID)
	if err != nil {
		t.Fatalf("get site run: %v", err)
	}
	if run.Status != "failed" {
		t.Fatalf("site run status = %q, want failed", run.Status)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled site job sent %d requests, want 0", got)
	}
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	if len(mgr.queue) != 0 || len(mgr.sitePending) != 0 || len(mgr.waiting) != 0 || mgr.siteInFlight != 0 || len(mgr.busyAttempts) != 0 {
		t.Fatalf("disabled site job left pending work: queue=%d sitePending=%d waiting=%d inFlight=%d busy=%d",
			len(mgr.queue), len(mgr.sitePending), len(mgr.waiting), mgr.siteInFlight, len(mgr.busyAttempts))
	}
	if _, ok := mgr.running[imageID]; ok {
		t.Fatalf("disabled site image %s is still registered as running", imageID)
	}
}

func TestDefaultWorkersIsFiveAndQueuesExcess(t *testing.T) {
	if DefaultWorkers != 5 {
		t.Fatalf("expected DefaultWorkers == 5, got %d", DefaultWorkers)
	}

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	fiveReached := make(chan struct{})
	var closedFive atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur >= 5 && closedFive.CompareAndSwap(false, true) {
			close(fiveReached)
		}
		select {
		case <-fiveReached:
			time.Sleep(25 * time.Millisecond)
		case <-time.After(1500 * time.Millisecond):
		}
		inFlight.Add(-1)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": testTinyPNGB64}},
		})
	}))
	defer srv.Close()

	t.Setenv("ZMF_SECRETS", "memory")
	t.Setenv("ZMF_HOME", t.TempDir())
	settings.Reset()
	t.Cleanup(func() {
		_ = secrets.Delete(secrets.ProviderKey("mock5"))
		settings.Reset()
	})
	_ = secrets.Set(secrets.ProviderKey("mock5"), "sk-mock5")
	worksDir := filepath.Join(t.TempDir(), "works")
	_, _ = settings.Update(func(st *settings.Settings) error {
		st.WorksDir = worksDir
		st.Providers = append(st.Providers, settings.Provider{
			ID:      "mock5",
			Name:    "Mock5",
			Kind:    "openai",
			Purpose: "image",
			BaseURL: srv.URL + "/v1",
			Enabled: true,
			Models:  []settings.Model{{ID: "fast-img", Label: "Fast Img"}},
		})
		return nil
	})

	db, err := store.Open(filepath.Join(t.TempDir(), "jobs_default5.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runDone := make(chan string, 4)
	jm := New(db, site.New("test"), func(ev Event) {
		if ev.Type == "run" && ev.Status == "done" {
			runDone <- ev.RunID
		}
	})
	// Passing 0 exercises DefaultWorkers (5).
	jm.Start(ctx, 0)

	const totalImages = 7
	runID := "run_default5"
	run := &store.Run{
		ID:     runID,
		Mode:   "article",
		Title:  "五并发排队测试",
		Model:  "mock5:fast-img",
		Source: "provider",
		Status: "queued",
		Dir:    filepath.Join(worksDir, runID),
	}
	imgs := make([]store.Image, 0, totalImages)
	for i := 0; i < totalImages; i++ {
		meta, _ := json.Marshal(Spec{
			ModelRef: "mock5:fast-img",
			Prompt:   fmt.Sprintf("illustration %d", i),
			Ratio:    "4:3",
		})
		imgs = append(imgs, store.Image{
			ID:     fmt.Sprintf("img_d5_%d", i),
			RunID:  runID,
			Idx:    i,
			Prompt: fmt.Sprintf("illustration %d", i),
			Status: "queued",
			Meta:   meta,
		})
	}
	if err := db.InsertRun(run, imgs); err != nil {
		t.Fatalf("create run: %v", err)
	}
	for _, im := range imgs {
		jm.Enqueue(im.ID)
	}

	select {
	case <-runDone:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for 7 images to finish (maxInFlight=%d)", maxInFlight.Load())
	}

	if got := maxInFlight.Load(); got != 5 {
		t.Fatalf("expected peak concurrency == 5, got %d", got)
	}
	gotImgs, err := db.Images(runID)
	if err != nil {
		t.Fatalf("db images: %v", err)
	}
	for _, im := range gotImgs {
		if im.Status != "done" {
			t.Fatalf("image %s status = %q, err=%q; want done", im.ID, im.Status, im.Error)
		}
	}
}

func TestSiteJobsFailWithoutConcurrencyCallsOrBusyRequeue(t *testing.T) {
	siteSrv, siteCalls := newSiteRequestMock(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "jobs_site_disabled.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	const totalImages = 6
	runID := "run_site_disabled"
	run := &store.Run{ID: runID, Mode: "article", Title: "停用网站任务", Model: "site:gpt-image-2.5", Source: "site", Status: "queued", Dir: t.TempDir()}
	imgs := make([]store.Image, 0, totalImages)
	for i := 0; i < totalImages; i++ {
		imgs = append(imgs, store.Image{
			ID:     fmt.Sprintf("img_site_disabled_%d", i),
			Idx:    i,
			Prompt: fmt.Sprintf("site illustration %d", i),
			Status: "queued",
		})
	}
	meta, err := json.Marshal(Spec{
		ModelRef:   "site:gpt-image-2.5",
		Prompt:     "site illustration",
		Ratio:      "16:9",
		RequestID:  "req_disabled",
		QuoteID:    "q_disabled",
		QuoteIndex: 1,
		SiteBody:   map[string]any{"model": "gpt-image-2.5", "prompt": "site illustration"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range imgs {
		imgs[i].Meta = meta
	}
	if err := db.InsertRun(run, imgs); err != nil {
		t.Fatalf("insert run: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var requeued atomic.Int32
	events, emit := siteEventCollector(&requeued)
	jm := New(db, site.NewWithBase(siteSrv.URL, "test"), emit)
	jm.Start(ctx, DefaultWorkers)

	failed := make(map[string]bool, totalImages)
	deadline := time.After(5 * time.Second)
	for len(failed) < totalImages {
		select {
		case ev := <-events:
			if ev.Status != "failed" {
				t.Fatalf("site image %s status = %q, want failed", ev.ImageID, ev.Status)
			}
			failed[ev.ImageID] = true
		case <-deadline:
			t.Fatalf("timed out waiting for site jobs to fail directly: %v", failed)
		}
	}
	for _, im := range imgs {
		assertSiteJobDisabled(t, db, jm, im.ID, runID, siteCalls)
	}
	if got := requeued.Load(); got != 0 {
		t.Fatalf("disabled site jobs emitted %d requeue events, want 0", got)
	}
}

func TestProvider429ConcurrencyRequeuesAndQuotaFails(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		prompt, _ := body["prompt"].(string)
		w.Header().Set("Content-Type", "application/json")
		if prompt == "permanent-quota" {
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{
					"code":    "insufficient_quota",
					"message": "You exceeded your current quota, please check your billing details.",
				},
			})
			return
		}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{
					"code":    "rate_limit_exceeded",
					"message": "Too many concurrent requests, please retry shortly.",
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": testTinyPNGB64}},
		})
	}))
	defer srv.Close()

	t.Setenv("ZMF_SECRETS", "memory")
	t.Setenv("ZMF_HOME", t.TempDir())
	settings.Reset()
	t.Cleanup(func() {
		_ = secrets.Delete(secrets.ProviderKey("mockp429"))
		settings.Reset()
	})
	_ = secrets.Set(secrets.ProviderKey("mockp429"), "sk-test")
	worksDir := filepath.Join(t.TempDir(), "works")
	_, _ = settings.Update(func(st *settings.Settings) error {
		st.WorksDir = worksDir
		st.Providers = append(st.Providers, settings.Provider{
			ID:      "mockp429",
			Name:    "MockP429",
			Kind:    "openai",
			Purpose: "image",
			BaseURL: srv.URL + "/v1",
			Enabled: true,
			Models:  []settings.Model{{ID: "img-1", Label: "Img 1"}},
		})
		return nil
	})

	db, err := store.Open(filepath.Join(t.TempDir(), "jobs_prov429.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	imgDone := make(chan Event, 8)
	jm := New(db, site.New("test"), func(ev Event) {
		if ev.Type == "image" && (ev.Status == "done" || ev.Status == "failed") {
			imgDone <- ev
		}
	})
	jm.BusyRetryBase = 25 * time.Millisecond
	jm.BusyRetryMax = 50 * time.Millisecond
	jm.Start(ctx, 2)

	runID := "run_prov429"
	m1, _ := json.Marshal(Spec{ModelRef: "mockp429:img-1", Prompt: "transient-busy", Ratio: "1:1"})
	m2, _ := json.Marshal(Spec{ModelRef: "mockp429:img-1", Prompt: "permanent-quota", Ratio: "1:1"})
	err = db.InsertRun(&store.Run{
		ID: runID, Mode: "article", Title: "429分类测试", Model: "mockp429:img-1", Source: "provider", Status: "queued", Dir: filepath.Join(worksDir, runID),
	}, []store.Image{
		{ID: "img_transient", RunID: runID, Idx: 0, Prompt: "transient-busy", Status: "queued", Meta: m1},
		{ID: "img_quota", RunID: runID, Idx: 1, Prompt: "permanent-quota", Status: "queued", Meta: m2},
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	jm.Enqueue("img_transient")
	jm.Enqueue("img_quota")

	results := map[string]string{}
	deadline := time.After(8 * time.Second)
	for len(results) < 2 {
		select {
		case ev := <-imgDone:
			results[ev.ImageID] = ev.Status
		case <-deadline:
			t.Fatalf("timed out waiting for provider 429 test results: %v", results)
		}
	}
	if results["img_transient"] != "done" {
		t.Fatalf("expected transient 429 to requeue and succeed, got %q", results["img_transient"])
	}
	if results["img_quota"] != "failed" {
		t.Fatalf("expected permanent quota 429 to fail immediately, got %q", results["img_quota"])
	}
}

func TestCancelQueuedProviderBusyRetryDoesNotResurrect(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"code":    "rate_limit_exceeded",
				"message": "Too many concurrent requests, please retry shortly.",
			},
		})
	}))
	defer srv.Close()

	t.Setenv("ZMF_SECRETS", "memory")
	t.Setenv("ZMF_HOME", t.TempDir())
	settings.Reset()
	t.Cleanup(func() {
		_ = secrets.Delete(secrets.ProviderKey("mockcancel"))
		settings.Reset()
	})
	_ = secrets.Set(secrets.ProviderKey("mockcancel"), "sk-test")
	_, _ = settings.Update(func(st *settings.Settings) error {
		st.WorksDir = t.TempDir()
		st.Providers = append(st.Providers, settings.Provider{
			ID:      "mockcancel",
			Name:    "MockCancel",
			Kind:    "openai",
			Purpose: "image",
			BaseURL: srv.URL + "/v1",
			Enabled: true,
			Models:  []settings.Model{{ID: "img-1", Label: "Img 1"}},
		})
		return nil
	})

	db, err := store.Open(filepath.Join(t.TempDir(), "jobs_cancel_busy.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	requeued := make(chan struct{}, 1)
	jm := New(db, site.New("test"), func(ev Event) {
		if ev.Type == "image" && ev.ImageID == "img_cancel_busy" && ev.Status == "queued" {
			select {
			case requeued <- struct{}{}:
			default:
			}
		}
	})
	jm.BusyRetryBase = 120 * time.Millisecond
	jm.BusyRetryMax = 200 * time.Millisecond
	jm.Start(ctx, 1)

	meta, _ := json.Marshal(Spec{ModelRef: "mockcancel:img-1", Prompt: "cancel me", Ratio: "1:1"})
	if err := db.InsertRun(&store.Run{
		ID: "run_cancel_busy", Mode: "article", Title: "取消排队测试", Model: "mockcancel:img-1", Source: "provider", Status: "queued", Dir: t.TempDir(),
	}, []store.Image{
		{ID: "img_cancel_busy", RunID: "run_cancel_busy", Idx: 0, Prompt: "cancel me", Status: "queued", Meta: meta},
	}); err != nil {
		t.Fatalf("insert run: %v", err)
	}
	jm.Enqueue("img_cancel_busy")

	select {
	case <-requeued:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for provider busy retry")
	}
	if err := jm.Cancel("img_cancel_busy"); err != nil {
		t.Fatalf("cancel failed: %v", err)
	}
	hitsAfterCancel := hits.Load()
	time.Sleep(250 * time.Millisecond)
	if hits.Load() != hitsAfterCancel {
		t.Fatalf("canceled busy-retry image resurrected: hits went from %d to %d", hitsAfterCancel, hits.Load())
	}
	im, err := db.GetImage("img_cancel_busy")
	if err != nil {
		t.Fatalf("get canceled image: %v", err)
	}
	if im.Status != "canceled" {
		t.Fatalf("expected status canceled, got %q", im.Status)
	}
}
