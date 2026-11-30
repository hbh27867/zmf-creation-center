package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

type annotationFixture struct {
	db       *DB
	image    string
	evidence string
	series   string
	slot     string
}

func newAnnotationFixture(t *testing.T) *annotationFixture {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "annotations.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := &annotationFixture{db: db, series: "S-annotation", slot: "S-annotation-slot-1"}
	slots := make([]*zmfseries.ShotSlot, 15)
	for i := range slots {
		slots[i] = &zmfseries.ShotSlot{ID: fmt.Sprintf("%s-slot-%d", f.series, i+1), SeriesID: f.series, SlotNo: i + 1}
	}
	if err := NewSeriesRepository(db).CreateSeries(context.Background(), &zmfseries.Series{ID: f.series, Name: f.series}, slots); err != nil {
		t.Fatal(err)
	}
	f.evidence = filepath.Join(t.TempDir(), "evidence.png")
	if err := os.WriteFile(f.evidence, []byte("annotation fixture image bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.image = "image-1"
	if err := db.InsertRun(&Run{ID: "run-1", Status: "done"}, []Image{{ID: f.image, Idx: 0, Status: "done", Path: f.evidence}, {ID: "image-0", Idx: 1, Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFSpecV2(f.spec("task-1", "sig-1", time.Now().Add(-time.Hour))); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("annotation fixture image bytes"))
	if err := db.PutZMFEvidence(ZMFEvidence{TaskID: "task-1", ImageID: f.image, Pass: "p1", Path: f.evidence, SHA256: hex.EncodeToString(sum[:])}); err != nil {
		t.Fatal(err)
	}
	if err := db.EnsureReviewAnnotations(context.Background()); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *annotationFixture) spec(taskID, signature string, created time.Time) ZMFSpecV2 {
	createdJSON, _ := json.Marshal(map[string]any{"created": created.Format(time.RFC3339)})
	return ZMFSpecV2{
		ZMFSpec: ZMFSpec{TaskID: taskID, RunID: "run-1", Verdict: "rejected", RejectReason: "主体错误", Data: createdJSON,
			SemanticSignature: signature, CreatedAt: created.UTC().Format(time.RFC3339Nano)},
		SeriesID: &f.series, SlotID: &f.slot, Scope: "probe",
	}
}

func TestSaveReviewAnnotationsIsCompareAndSwap(t *testing.T) {
	f := newAnnotationFixture(t)
	ctx := context.Background()
	rows := []zmfseries.Annotation{{ID: "a1", X: 0.25, Y: 0.75, Reason: zmfseries.PlatformSafetyReason, Note: "仅批注"}}
	if _, err := f.db.SaveReviewAnnotations(ctx, "task-1", "p1", "not-the-current-json", rows); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale CAS error = %v", err)
	}
	saved, err := f.db.SaveReviewAnnotations(ctx, "task-1", "p1", "[]", rows)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := f.db.ReviewAnnotations(ctx, "task-1", "p1")
	if err != nil || raw != saved {
		t.Fatalf("stored annotations = %q, want %q (%v)", raw, saved, err)
	}
	decoded, err := zmfseries.DecodeAnnotations(raw)
	if err != nil || len(decoded) != 1 || decoded[0].Note != "仅批注" {
		t.Fatalf("decoded = %+v %v", decoded, err)
	}
	if _, err := f.db.ReviewAnnotations(ctx, "task-1", "missing-pass"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing evidence error = %v", err)
	}
	if err := f.db.EnsureReviewAnnotations(ctx); err != nil {
		t.Fatalf("second migration must be a no-op: %v", err)
	}
	if raw2, _ := f.db.ReviewAnnotations(ctx, "task-1", "p1"); raw2 != saved {
		t.Fatal("re-running the migration rewrote annotations")
	}
}

func TestSaveReviewAnnotationsNeverTouchesVerdict(t *testing.T) {
	f := newAnnotationFixture(t)
	ctx := context.Background()
	before, err := f.db.GetZMFSpec("task-1")
	if err != nil {
		t.Fatal(err)
	}
	var historyBefore int
	if err := f.db.sql.QueryRow(`SELECT COUNT(*) FROM zmf_review_history`).Scan(&historyBefore); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SaveReviewAnnotations(ctx, "task-1", "p1", "[]", []zmfseries.Annotation{{ID: "a1", X: 0.5, Y: 0.5, Reason: "重复"}}); err != nil {
		t.Fatal(err)
	}
	after, err := f.db.GetZMFSpec("task-1")
	if err != nil {
		t.Fatal(err)
	}
	if after.Verdict != before.Verdict || after.RejectReason != before.RejectReason {
		t.Fatalf("annotation changed verdict/reject reason: %q/%q -> %q/%q", before.Verdict, before.RejectReason, after.Verdict, after.RejectReason)
	}
	var historyAfter int
	if err := f.db.sql.QueryRow(`SELECT COUNT(*) FROM zmf_review_history`).Scan(&historyAfter); err != nil {
		t.Fatal(err)
	}
	if historyAfter != historyBefore {
		t.Fatalf("annotation wrote %d review_history rows", historyAfter-historyBefore)
	}
	var humanColumns int
	if err := f.db.sql.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('zmf_evidence') WHERE name LIKE '%reviewer%'`).Scan(&humanColumns); err != nil {
		t.Fatal(err)
	}
	if humanColumns != 0 {
		t.Fatal("annotations must not add a reviewer column to zmf_evidence")
	}
}

func TestAnnotationTargetRechecksFileHash(t *testing.T) {
	f := newAnnotationFixture(t)
	ctx := context.Background()
	if _, _, _, err := f.db.AnnotationTarget(ctx, "task-1", f.image); err != nil {
		t.Fatalf("untouched file rejected: %v", err)
	}
	if _, _, _, err := f.db.AnnotationTarget(ctx, "task-1", "other-image"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown image error = %v", err)
	}
	if err := os.WriteFile(f.evidence, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.db.AnnotationTarget(ctx, "task-1", f.image); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed file error = %v", err)
	}
	if err := os.Remove(f.evidence); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.db.AnnotationTarget(ctx, "task-1", f.image); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing file error = %v", err)
	}
}

func TestCandidateAnnotationTargetAndTimeline(t *testing.T) {
	f := newAnnotationFixture(t)
	ctx := context.Background()
	older := f.spec("task-0", "sig-0", time.Now().Add(-2*time.Hour))
	if err := f.db.PutZMFSpecV2(older); err != nil {
		t.Fatal(err)
	}
	if err := f.db.PutZMFEvidence(ZMFEvidence{TaskID: "task-0", ImageID: f.image, Pass: "p0", Path: "", SHA256: ""}); err != nil {
		t.Fatal(err)
	}
	// A different slot owns image-0: its evidence must never resolve for slot 1.
	otherSlot := f.series + "-slot-2"
	other := f.spec("task-other", "sig-other", time.Now())
	other.SlotID = &otherSlot
	if err := f.db.PutZMFSpecV2(other); err != nil {
		t.Fatal(err)
	}
	if err := f.db.PutZMFEvidence(ZMFEvidence{TaskID: "task-other", ImageID: "image-0", Pass: "p1", Path: "", SHA256: ""}); err != nil {
		t.Fatal(err)
	}
	if err := NewSeriesRepository(f.db).PutCandidate(ctx, &zmfseries.SlotCandidate{ID: "candidate-1", SlotID: f.slot, ImageID: f.image, TriagePass: true}); err != nil {
		t.Fatal(err)
	}
	taskID, pass, _, _, err := f.db.CandidateAnnotationTarget(ctx, f.slot, f.image)
	if err != nil || taskID != "task-1" || pass != "p1" {
		t.Fatalf("target = %q/%q %v", taskID, pass, err)
	}
	if _, _, _, _, err := f.db.CandidateAnnotationTarget(ctx, f.slot, "image-0"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("evidence from another slot leaked: %v", err)
	}
	if _, _, _, _, err := f.db.CandidateAnnotationTarget(ctx, otherSlot, f.image); !errors.Is(err, ErrNotFound) {
		t.Fatalf("slot-1 evidence resolved for slot-2: %v", err)
	}
	runs, err := f.db.ReviewTimeline(ctx, f.series, f.slot, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].TaskID != "task-0" || runs[0].Pass != "p0" || runs[1].TaskID != "task-1" || runs[1].Pass != "p1" {
		t.Fatalf("timeline = %+v", runs)
	}
	if runs[1].Verdict != "rejected" || runs[1].Scope != "probe" || runs[1].SpecHash != "sig-1" || runs[1].Image != f.evidence {
		t.Fatalf("timeline row = %+v", runs[1])
	}
	imported := f.spec("task-imported", "sig-9", time.Now())
	imported.Imported = true
	if err := f.db.PutZMFSpecV2(imported); err != nil {
		t.Fatal(err)
	}
	if err := f.db.PutZMFEvidence(ZMFEvidence{TaskID: "task-imported", ImageID: f.image, Pass: "p2", Path: "", SHA256: ""}); err != nil {
		t.Fatal(err)
	}
	runs, err = f.db.ReviewTimeline(ctx, f.series, f.slot, "")
	if err != nil || len(runs) != 2 {
		t.Fatalf("imported rows leaked into timeline: %+v %v", runs, err)
	}
	runs, err = f.db.ReviewTimeline(ctx, f.series, f.slot, "sig-1")
	if err != nil || len(runs) != 1 || runs[0].TaskID != "task-1" {
		t.Fatalf("spec_hash filter ignored: %+v %v", runs, err)
	}
	runs, err = f.db.ReviewTimeline(ctx, f.series, f.series+"-slot-3", "")
	if err != nil || len(runs) != 0 {
		t.Fatalf("slot filter ignored: %+v %v", runs, err)
	}
}

func TestCreateReviewDocNeverOverwrites(t *testing.T) {
	f := newAnnotationFixture(t)
	ctx := context.Background()
	doc := &Doc{Kind: "zmf_node_quota_draft", ID: "unfrozen:S-x", Data: json.RawMessage(`{"a":1}`)}
	if err := f.db.CreateReviewDoc(ctx, doc); err != nil {
		t.Fatal(err)
	}
	if err := f.db.CreateReviewDoc(ctx, &Doc{Kind: doc.Kind, ID: doc.ID, Data: json.RawMessage(`{"a":2}`)}); err == nil {
		t.Fatal("second create silently overwrote the draft")
	}
	stored, err := f.db.GetDoc(doc.Kind, doc.ID)
	if err != nil || string(stored.Data) != `{"a":1}` {
		t.Fatalf("stored = %s %v", stored.Data, err)
	}
	if err := f.db.CreateReviewDoc(ctx, &Doc{Kind: "", ID: "x"}); err == nil {
		t.Fatal("accepted a document without kind")
	}
}
