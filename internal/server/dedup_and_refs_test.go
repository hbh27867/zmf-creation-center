package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

func writeTestPNGFile(t *testing.T, path string, w, h int, fill color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSingleChannelLocalRefDedupAndResolvePipeline(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()
	tmp := t.TempDir()
	outImg := filepath.Join(tmp, "out1.png")
	refImg := filepath.Join(tmp, "ref_char.png")
	ruicPath := filepath.Join(tmp, "galleries", "ruic-poseatlas", "poses", "pose_042", "3_4_front.jpg")
	writeTestPNGFile(t, outImg, 256, 256, color.RGBA{220, 120, 80, 255})
	writeTestPNGFile(t, refImg, 320, 240, color.RGBA{50, 120, 180, 255})
	writeTestPNGFile(t, ruicPath, 128, 128, color.RGBA{200, 200, 200, 255})

	gid, iid, variant, ok := parseRuiCPathRef(ruicPath)
	if !ok || gid != "ruic-poses" || iid != "pose_042" || variant != "3_4_front" {
		t.Fatalf("parseRuiCPathRef unexpected: ok=%v gid=%q iid=%q variant=%q", ok, gid, iid, variant)
	}

	refs := srv.buildRunRefMeta(
		[]RunRefMeta{{Source: "upload", LocalPath: refImg}},
		[]GalleryRef{{Kind: "ruic-poses", ID: "pose_042", Variant: "3_4_front"}},
		[]string{refImg, ruicPath},
	)
	if len(refs) != 2 {
		t.Fatalf("expected deduplicated refs [upload, gallery], got %#v", refs)
	}
	if refs[0].Source != "upload" || refs[0].LocalPath != refImg || refs[0].Index != 1 {
		t.Fatalf("unexpected upload ref: %#v", refs[0])
	}
	if refs[1].Source != "gallery" || refs[1].GalleryID != "ruic-poses" || refs[1].ItemID != "pose_042" || refs[1].Index != 2 {
		t.Fatalf("unexpected gallery ref: %#v", refs[1])
	}

	meta, err := json.Marshal(map[string]any{"directPrompt": true, "refs": refs})
	if err != nil {
		t.Fatal(err)
	}
	run := &store.Run{
		ID:              "run_direct_local",
		Mode:            "single",
		Title:           "直出带图参角色",
		OriginalRequest: "参考图1姿态和图2主角绘制插画",
		PromptZh:        "参考图1姿态和图2主角绘制插画",
		Recipe:          json.RawMessage(`{}`),
		Status:          "done",
		Meta:            meta,
	}
	if err := srv.DB.InsertRun(run, []store.Image{{ID: "im_local", Idx: 0, Status: "done", Path: outImg}}); err != nil {
		t.Fatal(err)
	}
	if got := extractRunRefMeta(*run); len(got) != 2 || got[1].GalleryID != "ruic-poses" {
		t.Fatalf("run refs did not round-trip: %#v", got)
	}

	rrCreate := doReq(t, h, srv.Token, http.MethodPost, "/api/inspirations", map[string]any{
		"title":     "直出带图参角色",
		"imagePath": outImg,
		"prompt":    run.PromptZh,
		"runId":     run.ID,
	})
	if rrCreate.Code != http.StatusOK {
		t.Fatalf("create local inspiration failed: %d %s", rrCreate.Code, rrCreate.Body.String())
	}
	var created struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	if err := json.Unmarshal(rrCreate.Body.Bytes(), &created); err != nil || created.Item.ID == "" {
		t.Fatalf("unexpected local inspiration: %s (%v)", rrCreate.Body.String(), err)
	}
	for _, path := range []string{
		"/api/inspirations/" + created.Item.ID + "/publish",
		"/api/works/" + run.ID + "/publish",
	} {
		rr := doReq(t, h, srv.Token, http.MethodPost, path, map[string]any{"price": 5})
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"website_feature_disabled"`) {
			t.Fatalf("%s was not disabled: %d %s", path, rr.Code, rr.Body.String())
		}
	}

	specs, err := srv.preparePublishRefSpecs(t.Context(), refs, nil)
	if err != nil {
		t.Fatalf("resolve local refs: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("expected 2 local ref specs, got %#v", specs)
	}
	if specs[0]["source"] != "upload" || !strings.HasPrefix(specs[0]["dataUrl"].(string), "data:image/") {
		t.Fatalf("normal local ref should remain an upload payload: %#v", specs[0])
	}
	if specs[1]["source"] != "gallery" || specs[1]["galleryId"] != "ruic-poses" || specs[1]["dataUrl"] != nil {
		t.Fatalf("RuiC ref must remain pure coordinates without image bytes: %#v", specs[1])
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("local ref handling and disabled publishing made %d website calls", got)
	}
}
