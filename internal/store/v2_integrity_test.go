package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func ledgerRow(id, status string, stages, files int, selection *string, selected bool) string {
	stageList, fileList := make([]string, 0, stages), make([]string, 0, files)
	for index := 0; index < stages; index++ {
		stageList = append(stageList, fmt.Sprintf(`"M%d"`, index+1))
	}
	for index := 0; index < files; index++ {
		fileList = append(fileList, fmt.Sprintf(`{"stage":"M%d","filename":"%s-%d.png","sha256":"%064x"}`, index+1, id, index, index+1))
	}
	encodedSelection := "null"
	if selection != nil {
		encodedSelection = fmt.Sprintf("%q", *selection)
	}
	return fmt.Sprintf(`{"id":%q,"status":%q,"output_stages":[%s],"files":[%s],"human_review":{"selection":%s,"selected":%t}}`,
		id, status, strings.Join(stageList, ","), strings.Join(fileList, ","), encodedSelection, selected)
}

func ledger(rows ...string) []byte { return []byte("[" + strings.Join(rows, ",") + "]") }

func TestZ1NightLedgerLoadRejectsInvalidRowsWithLineNumbers(t *testing.T) {
	selected := "selected"
	cases := []struct {
		name   string
		raw    []byte
		line   int
		reason string
	}{
		{"selected 与 verdict 不一致", ledger(ledgerRow("a", "done", 1, 1, &selected, false)), 1, `human_review.selected 必须等于`},
		{"id 重复", ledger(ledgerRow("a", "done", 1, 1, nil, false), ledgerRow("a", "accepted", 1, 0, nil, false)), 2, "id 与第 1 行重复"},
		{"status 非法", ledger(ledgerRow("a", "failed", 1, 1, nil, false)), 1, "status 仅允许 submitting/accepted/done"},
		{"output_stages 非法组合", ledger(ledgerRow("a", "done", 3, 3, nil, false)), 1, "output_stages 仅允许"},
		{"done 文件数不等于 stage 数", ledger(ledgerRow("a", "done", 2, 1, nil, false)), 1, "done 行文件数必须等于 output_stages 数"},
		{"文件名不合法", []byte(`[{"id":"a","status":"done","output_stages":["M1"],"files":[{"stage":"M1","filename":"bad name.png","sha256":"0000000000000000000000000000000000000000000000000000000000000001"}]}]`), 1, "文件名"},
		{"sha256 非法", []byte(`[{"id":"a","status":"done","output_stages":["M1"],"files":[{"stage":"M1","filename":"a.png","sha256":"ABC"}]}]`), 1, "sha256"},
		{"文件名全局重复", ledger(ledgerRow("a", "done", 1, 1, nil, false), `{"id":"b","status":"done","output_stages":["M1"],"files":[{"stage":"M1","filename":"a-0.png","sha256":"0000000000000000000000000000000000000000000000000000000000000002"}]}`), 2, "全局重复"},
		{"文件 stage 不在 output_stages", []byte(`[{"id":"a","status":"done","output_stages":["M1"],"files":[{"stage":"M2","filename":"a.png","sha256":"0000000000000000000000000000000000000000000000000000000000000001"}]}]`), 1, "不在 output_stages"},
		{"空台账", ledger(), 0, "不能为空"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := ParseNightLedgerJSON(tc.raw)
			if err == nil || rows != nil {
				t.Fatalf("invalid ledger loaded: rows=%+v err=%v", rows, err)
			}
			var ledgerErr *NightLedgerError
			if !errors.As(err, &ledgerErr) || ledgerErr.Line != tc.line || !strings.Contains(ledgerErr.Reason, tc.reason) {
				t.Fatalf("error=%v", err)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "ledger.json")
	if err := os.WriteFile(path, ledger(ledgerRow("a", "done", 1, 1, &selected, true), ledgerRow("b", "accepted", 1, 0, nil, false), ledgerRow("c", "done", 2, 2, nil, false)), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, err := ReadNightLedger(path)
	if err != nil || len(rows) != 3 || rows[0].HumanReview.Selected != true || rows[0].HumanReview.Selection == nil || *rows[0].HumanReview.Selection != "selected" {
		t.Fatalf("valid ledger rejected: rows=%+v err=%v", rows, err)
	}
}

func seedVerifiedTask(t *testing.T, db *DB, taskID, imageID string) (path, sha string) {
	t.Helper()
	raw := pngBytes(t, 8, 4)
	dir := t.TempDir()
	path = filepath.Join(dir, imageID+".png")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	sha, err := ZMFFileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	runID := "run-" + taskID
	if err := db.InsertRun(&Run{ID: runID, Mode: "zmf"}, []Image{{ID: imageID, Idx: 0, Status: "done", Path: path, SHA256: sha}}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFSpec(ZMFSpec{TaskID: taskID, RunID: runID, ThemeID: "theme", RecipeID: "R-1", CatalogMode: "legacy_recipe",
		ModelProfileHash: strings.Repeat("a", 64), Data: json.RawMessage(`{"spec":{"style_id":"ZM-R2-L","color_id":"C-40","layout_id":"ZL-004","recipe_id":"R-1","pool_revision":"p1"}}`)}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFEvidence(ZMFEvidence{TaskID: taskID, ImageID: imageID, Pass: "krea2_refine", SHA256: sha, Path: path, Width: 8, Height: 4}); err != nil {
		t.Fatal(err)
	}
	return path, sha
}

func TestZ2VerifiedImageRejectsChangedBytesWith409(t *testing.T) {
	db := openV2TestDB(t)
	ctx := context.Background()
	path, sha := seedVerifiedTask(t, db, "task", "img")
	item, err := db.VerifyZMFImage(ctx, "img", "", sha)
	if err != nil || item.SHA256 != sha || item.TaskID != "task" || item.Pass != "krea2_refine" || item.Status != "done" {
		t.Fatalf("verified=%+v err=%v", item, err)
	}
	if status, code := ZMFIntegrityStatus(nil); status != 0 || code != "" {
		t.Fatalf("nil error mapped to %d %s", status, code)
	}
	raw, _ := os.ReadFile(path)
	raw[len(raw)-1] ^= 0x01
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = db.VerifyZMFImage(ctx, "img", "", "")
	if !errors.Is(err, ErrImageFileChanged) || !errors.Is(err, ErrConflict) {
		t.Fatalf("changed file error=%v", err)
	}
	if status, code := ZMFIntegrityStatus(err); status != 409 || code != "image_file_changed" {
		t.Fatalf("changed file maps to %d %s", status, code)
	}
	if _, err := db.VerifyZMFImage(ctx, "img", "", strings.Repeat("0", 64)); !errors.Is(err, ErrImageFileChanged) {
		t.Fatalf("expected the disk check to fire before the request hash: %v", err)
	}
}

func TestZ2VerifiedImageRequiresFourWayMapping(t *testing.T) {
	db := openV2TestDB(t)
	ctx := context.Background()
	_, sha := seedVerifiedTask(t, db, "task", "img")
	if _, err := db.VerifyZMFImage(ctx, "missing", "", ""); !errors.Is(err, ErrImageMappingMissing) {
		t.Fatalf("unknown image error=%v", err)
	}
	if status, code := ZMFIntegrityStatus(ErrImageMappingMissing); status != 422 || code != "image_mapping_missing" {
		t.Fatalf("mapping miss maps to %d %s", status, code)
	}
	if _, err := db.VerifyZMFImage(ctx, "img", "", "not-a-sha"); !errors.Is(err, ErrImageMappingMissing) {
		t.Fatalf("malformed request hash error=%v", err)
	}
	if _, err := db.VerifyZMFImage(ctx, "img", "", strings.Repeat("b", 64)); !errors.Is(err, ErrImageMappingMissing) {
		t.Fatalf("wrong request hash error=%v", err)
	}
	// Evidence hash and images.sha256 must agree.
	if _, err := db.sql.Exec(`UPDATE images SET sha256='' WHERE id='img'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyZMFImage(ctx, "img", "", sha); !errors.Is(err, ErrImageMappingMissing) {
		t.Fatalf("image row hash missing error=%v", err)
	}
	if _, err := db.sql.Exec(`UPDATE images SET sha256=? WHERE id='img'`, sha); err != nil {
		t.Fatal(err)
	}
	// Not done is a state conflict (409), not a mapping miss.
	if err := db.UpdateImage("img", map[string]any{"status": "running"}); err != nil {
		t.Fatal(err)
	}
	_, err := db.VerifyZMFImage(ctx, "img", "", sha)
	if !errors.Is(err, ErrImageNotDone) {
		t.Fatalf("not done error=%v", err)
	}
	if status, code := ZMFIntegrityStatus(err); status != 409 || code != "image_not_done" {
		t.Fatalf("not done maps to %d %s", status, code)
	}
	if err := db.UpdateImage("img", map[string]any{"status": "done"}); err != nil {
		t.Fatal(err)
	}
	// Missing file on disk is a mapping miss: nothing can be verified.
	if err := os.Remove(shaPath(t, db, "img")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyZMFImage(ctx, "img", "", sha); !errors.Is(err, ErrImageMappingMissing) {
		t.Fatalf("missing file error=%v", err)
	}
}

func shaPath(t *testing.T, db *DB, imageID string) string {
	t.Helper()
	item, err := db.GetImage(imageID)
	if err != nil {
		t.Fatal(err)
	}
	return item.Path
}

func TestZ4Z5Z6HumanVerdictGate(t *testing.T) {
	db := openV2TestDB(t)
	ctx := context.Background()
	_, sha := seedVerifiedTask(t, db, "task", "img")
	seedVerifiedTask(t, db, "other", "img-other")
	cases := []struct {
		name    string
		request ZMFHumanVerdictRequest
		want    error
		status  int
		code    string
	}{
		{"backup 带原因", ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", Verdict: "backup", RejectReason: "重复"}, ErrRejectReasonNotAllowed, 422, "reject_reason_not_allowed"},
		{"selected 带原因", ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", Verdict: "selected", RejectReason: "重复"}, ErrRejectReasonNotAllowed, 422, "reject_reason_not_allowed"},
		{"rejected 无原因", ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", Verdict: "rejected"}, ErrRejectReasonRequired, 422, "reject_reason_required"},
		{"未知原因", ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", Verdict: "rejected", RejectReason: "其他"}, ErrInvalidRejectReason, 422, "invalid_reject_reason"},
		{"缺 imageId", ZMFHumanVerdictRequest{TaskID: "task", Verdict: "selected", ImageSHA256: sha}, ErrImageMappingMissing, 422, "image_mapping_missing"},
		{"错误 sha", ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", Verdict: "selected", ImageSHA256: strings.Repeat("c", 64)}, ErrImageMappingMissing, 422, "image_mapping_missing"},
		{"图属于另一 spec", ZMFHumanVerdictRequest{TaskID: "other", ImageID: "img", Verdict: "selected", ImageSHA256: sha}, ErrSpecMismatch, 422, "image_mapping_missing"},
		{"未知 spec", ZMFHumanVerdictRequest{TaskID: "nope", ImageID: "img", Verdict: "selected", ImageSHA256: sha}, ErrNotFound, 0, ""},
		{"未知裁决", ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", Verdict: "maybe"}, nil, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before, _ := db.GetZMFSpec("task")
			_, err := db.SetZMFVerdictHuman(ctx, tc.request)
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("err=%v want=%v", err, tc.want)
			}
			if status, code := ZMFIntegrityStatus(err); status != tc.status || code != tc.code {
				t.Fatalf("status=%d code=%s want=%d %s", status, code, tc.status, tc.code)
			}
			after, _ := db.GetZMFSpec("task")
			if after.Verdict != before.Verdict || after.RejectReason != before.RejectReason {
				t.Fatalf("rejected request changed the spec: %+v -> %+v", before, after)
			}
		})
	}
	// Without a request hash the disk recheck still runs: a modified file is
	// refused with 409 even though the client never sent imageSha256.
	imagePath := shaPath(t, db, "img")
	original, err := os.ReadFile(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte(nil), original...)
	tampered[len(tampered)-1] ^= 0x01
	if err := os.WriteFile(imagePath, tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = db.SetZMFVerdictHuman(ctx, ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", Verdict: "selected", RejectReason: ""})
	status, code := ZMFIntegrityStatus(err)
	if !errors.Is(err, ErrImageFileChanged) || status != 409 || code != "image_file_changed" {
		t.Fatalf("changed file accepted without request hash: %v", err)
	}
	if err := os.WriteFile(imagePath, original, 0o644); err != nil {
		t.Fatal(err)
	}
	// A rejected write must leave no reviewer_type=human anywhere.
	if count, err := db.ZMFReviewerTypeCount(ctx, ZMFReviewerTypeHuman); err != nil || count != 0 {
		t.Fatalf("human rows after rejected writes=%d err=%v", count, err)
	}
	// The sixteenth reason is accepted.
	result, err := db.SetZMFVerdictHuman(ctx, ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", ImageSHA256: sha, Verdict: "rejected", RejectReason: spec.PlatformSafetyReason})
	if err != nil || result.Verdict != "rejected" || result.RejectReason != spec.PlatformSafetyReason || result.ReviewerType != ZMFReviewerTypeHuman || result.ImageSHA256 != sha || result.Pass != "krea2_refine" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if count, err := db.ZMFReviewerTypeCount(ctx, ZMFReviewerTypeHuman); err != nil || count != 2 {
		t.Fatalf("human rows=%d err=%v (run + one image expected)", count, err)
	}
	run, _ := db.GetRun("run-task")
	var runMeta map[string]any
	if err := json.Unmarshal(run.Meta, &runMeta); err != nil || runMeta["zmfReviewerType"] != "human" || runMeta["zmfVerdict"] != "rejected" || runMeta["zmfRejectReason"] != spec.PlatformSafetyReason {
		t.Fatalf("run meta=%s", run.Meta)
	}
	storedSpec, _ := db.GetZMFSpec("task")
	if storedSpec.Verdict != "rejected" || storedSpec.RejectReason != spec.PlatformSafetyReason {
		t.Fatalf("spec=%+v", storedSpec)
	}
	// Not-done rows are refused even when everything else matches.
	if err := db.UpdateImage("img", map[string]any{"status": "queued"}); err != nil {
		t.Fatal(err)
	}
	_, err = db.SetZMFVerdictHuman(ctx, ZMFHumanVerdictRequest{TaskID: "task", ImageID: "img", ImageSHA256: sha, Verdict: "selected"})
	if !errors.Is(err, ErrImageNotDone) {
		t.Fatalf("not-done verdict error=%v", err)
	}
	if storedSpec, _ = db.GetZMFSpec("task"); storedSpec.Verdict != "rejected" {
		t.Fatalf("not-done write changed the spec: %+v", storedSpec)
	}
}

func TestZ5SixteenReasonsMatchReasonMap(t *testing.T) {
	reasons := ZMFHumanRejectReasons()
	if len(reasons) != 16 || len(spec.RejectionReasons()) != 15 || reasons[15] != spec.PlatformSafetyReason {
		t.Fatalf("reasons=%v", reasons)
	}
	if fmt.Sprint(reasons[:15]) != fmt.Sprint(ZMFRejectReasons()) {
		t.Fatalf("first fifteen differ from the legacy list: %v", reasons)
	}
	if fmt.Sprint(reasons) != fmt.Sprint(spec.HumanRejectionReasons()) {
		t.Fatalf("store and spec lists differ")
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "ZMF_REASON_MAP.json"))
	if err != nil {
		t.Fatal(err)
	}
	var asset struct {
		Reasons []struct {
			Reason string `json:"reason"`
		} `json:"reasons"`
	}
	if err := json.Unmarshal(raw, &asset); err != nil {
		t.Fatal(err)
	}
	if len(asset.Reasons) != 16 {
		t.Fatalf("ZMF_REASON_MAP.json reasons=%d", len(asset.Reasons))
	}
	for index, entry := range asset.Reasons {
		if entry.Reason != reasons[index] {
			t.Fatalf("reason %d: asset=%q code=%q", index, entry.Reason, reasons[index])
		}
	}
	if spec.IsHumanRejectionReason(" 平台安全风险 ") != true || spec.IsHumanRejectionReason("其他") != false {
		t.Fatalf("IsHumanRejectionReason mismatch")
	}
}

func TestZ9AutomaticReviewNeverSelectsOrWritesHumanFields(t *testing.T) {
	db := openV2TestDB(t)
	repo := NewSeriesRepository(db)
	ctx := context.Background()
	slots := seedSeries(t, repo)
	candidate := &zmfseries.SlotCandidate{ID: "candidate", SlotID: slots[0].ID, ImageID: "image-1", Verdict: ""}
	if err := repo.PutCandidate(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	review := NewZMFAutomaticReview(ZMFCheckPromptPrecheck, 0.8, 3, true, " ", "主体太弱")
	raw, _ := json.Marshal(review)
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil || wire["reviewer_type"] != "automatic" || wire["selected"] != false || wire["verdict"] != "" {
		t.Fatalf("wire=%s err=%v", raw, err)
	}
	if string(raw) != `{"reviewer_type":"automatic","selected":false,"verdict":"","check":"prompt_precheck","score":0.8,"rank":3,"triage_pass":true,"reasons":["主体太弱"]}` {
		t.Fatalf("unexpected wire shape: %s", raw)
	}
	forged := ZMFAutomaticReview{ReviewerType: "automatic", Selected: true, Check: ZMFCheckVisualConstraint}
	if forged.Validate() == nil {
		t.Fatal("selected=true accepted")
	}
	forged.Selected, forged.Verdict = false, "selected"
	if !errors.Is(forged.Validate(), ErrAutomaticReviewSelected) {
		t.Fatalf("verdict accepted: %v", forged.Validate())
	}
	forged.Verdict, forged.ReviewerType = "", "human"
	if !errors.Is(forged.Validate(), ErrAutomaticReviewSelected) {
		t.Fatalf("human reviewer accepted: %v", forged.Validate())
	}
	if raw, _ := json.Marshal(forged); !strings.Contains(string(raw), `"reviewer_type":"automatic","selected":false`) {
		t.Fatalf("hand-built payload escaped the fixed shape: %s", raw)
	}
	if _, err := repo.SaveAutomaticReview(ctx, "candidate", forged); !errors.Is(err, ErrAutomaticReviewSelected) {
		t.Fatalf("forged review saved: %v", err)
	}
	unknown := NewZMFAutomaticReview("visual_score", 1, 1, true)
	if !errors.Is(unknown.Validate(), ErrUnknownAutomaticCheck) {
		t.Fatalf("unknown check accepted: %v", unknown.Validate())
	}
	if status, code := ZMFIntegrityStatus(unknown.Validate()); status != 422 || code != "automatic_review_invalid" {
		t.Fatalf("unknown check maps to %d %s", status, code)
	}
	if _, err := repo.SaveAutomaticReview(ctx, "missing", review); !errors.Is(err, zmfseries.ErrNotFound) {
		t.Fatalf("missing candidate error=%v", err)
	}
	saved, err := repo.SaveAutomaticReview(ctx, "candidate", review)
	if err != nil || saved.Selected || saved.ReviewerType != ZMFReviewerTypeAutomatic || saved.Rank != 3 {
		t.Fatalf("saved=%+v err=%v", saved, err)
	}
	after, err := repo.GetCandidate(ctx, "candidate")
	if err != nil || after.Rank != 3 || !after.TriagePass || after.Verdict != "" || len(after.RejectReasons) != 0 || after.NullNote != "" || after.SeriesCheck.Status != "" || after.MotionCheck.Status != "" {
		t.Fatalf("candidate after automatic review=%+v err=%v", after, err)
	}
	// The legacy verdict writer is not a human path either.
	if count, err := db.ZMFReviewerTypeCount(ctx, ZMFReviewerTypeHuman); err != nil || count != 0 {
		t.Fatalf("non-human paths wrote %d human rows (err=%v)", count, err)
	}
	var history int
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM zmf_review_history`).Scan(&history); err != nil || history != 0 {
		t.Fatalf("automatic review wrote review history: %d %v", history, err)
	}
	seedVerifiedTask(t, db, "auto", "img-auto")
	if _, err := db.SetZMFVerdict("auto", "selected", ""); err != nil {
		t.Fatal(err)
	}
	if count, err := db.ZMFReviewerTypeCount(ctx, ZMFReviewerTypeHuman); err != nil || count != 0 {
		t.Fatalf("SetZMFVerdict wrote %d human rows (err=%v)", count, err)
	}
	if _, err := db.SetZMFVerdictHuman(ctx, ZMFHumanVerdictRequest{TaskID: "auto", ImageID: "img-auto", Verdict: "selected"}); err != nil {
		t.Fatal(err)
	}
	if count, err := db.ZMFReviewerTypeCount(ctx, ZMFReviewerTypeHuman); err != nil || count != 2 {
		t.Fatalf("human path wrote %d rows (err=%v)", count, err)
	}
}

func seedSeries(t *testing.T, repo *SeriesRepository) []*zmfseries.ShotSlot {
	t.Helper()
	ctx := context.Background()
	if err := repo.db.InsertRun(&Run{ID: "series-images", Mode: "single", Status: "done"}, []Image{{ID: "image-1", Status: "done"}, {ID: "image-2", Status: "done"}, {ID: "image-3", Status: "done"}, {ID: "image-4", Status: "done"}, {ID: "image-5", Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	series := &zmfseries.Series{ID: "series", Name: "云海", Brief: "十五镜", StyleID: "style", ColorID: "color", LampID: "lamp", SceneFamilies: []string{"云海"}, CostumeRule: "白衣"}
	slots := make([]*zmfseries.ShotSlot, 0, 15)
	for _, template := range zmfseries.DefaultSlots() {
		slots = append(slots, &zmfseries.ShotSlot{ID: fmt.Sprintf("slot-%02d", template.SlotNo), SeriesID: series.ID, SlotNo: template.SlotNo, Role: template.Role, CameraMove: template.CameraMove, MotionElements: template.MotionElements, Constraints: template.Constraints, Scene: fmt.Sprintf("scene-%d", template.SlotNo)})
	}
	if err := repo.CreateSeries(ctx, series, slots); err != nil {
		t.Fatal(err)
	}
	return slots
}

func TestZ7AttributionNullNotInDenominatorAndSegmentsNeverMerge(t *testing.T) {
	db := openV2TestDB(t)
	repo := NewSeriesRepository(db)
	ctx := context.Background()
	slots := seedSeries(t, repo)
	seedVerifiedTask(t, db, "t1", "z7-image-1")
	seedVerifiedTask(t, db, "t2", "z7-image-2")
	seedVerifiedTask(t, db, "t3", "z7-image-3")
	seedVerifiedTask(t, db, "t4", "z7-image-4")
	// image-5 has no Spec/evidence row at all.
	if _, err := db.sql.Exec(`UPDATE zmf_spec SET model_profile_hash=? WHERE task_id IN ('t3','t4')`, strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.Exec(`UPDATE zmf_spec SET data=json_set(data,'$.spec.recipe_id','R-2','$.spec.style_id','ZM-R3-L') WHERE task_id IN ('t3','t4')`); err != nil {
		t.Fatal(err)
	}
	candidates := []*zmfseries.SlotCandidate{
		{ID: "c1", SlotID: slots[0].ID, ImageID: "z7-image-1", Verdict: zmfseries.VerdictSelected, RejectReasons: []string{}},
		{ID: "c2", SlotID: slots[0].ID, ImageID: "z7-image-2", Verdict: zmfseries.VerdictRejected, RejectReasons: []string{"重复", "国风不足"}},
		{ID: "c3", SlotID: slots[1].ID, ImageID: "z7-image-3", Verdict: zmfseries.VerdictBackup},
		{ID: "c4", SlotID: slots[1].ID, ImageID: "z7-image-4", Verdict: zmfseries.VerdictNull, NullNote: "source final null"},
		{ID: "c5", SlotID: slots[2].ID, ImageID: "image-5", Verdict: zmfseries.VerdictRejected, RejectReasons: []string{"重复"}},
	}
	for _, candidate := range candidates {
		if err := repo.PutCandidate(ctx, candidate); err != nil {
			t.Fatal(err)
		}
	}
	records, err := db.ZMFAttributionRecords(ctx)
	if err != nil || len(records) != 5 {
		t.Fatalf("records=%+v err=%v", records, err)
	}
	if records[0].Recipe != "R-1" || records[0].Style != "ZM-R2-L" || records[0].Color != "C-40" || records[0].Layout != "ZL-004" || records[0].Scene != "scene-1" || records[0].Series != "series" || records[0].Slot != "01" || records[0].WorkflowHash != strings.Repeat("a", 64) || records[0].PoolRevision != "p1" {
		t.Fatalf("record[0]=%+v", records[0])
	}
	if records[2].Recipe != "R-2" || records[2].WorkflowHash != strings.Repeat("b", 64) || records[2].Slot != "02" {
		t.Fatalf("record[2]=%+v", records[2])
	}
	if records[4].Recipe != "" || records[4].WorkflowHash != "" || records[4].Slot != "03" || records[4].Scene != "scene-3" {
		t.Fatalf("record[4]=%+v", records[4])
	}
	segments, err := db.ZMFAttribution(ctx)
	if err != nil || len(segments) != 3 {
		t.Fatalf("segments=%+v err=%v", segments, err)
	}
	if segments[0].WorkflowHash != strings.Repeat("a", 64) || segments[1].WorkflowHash != strings.Repeat("b", 64) || segments[2].WorkflowHash != "" {
		t.Fatalf("segment order=%+v", segments)
	}
	first := segments[0].Dimensions[zmfseries.AttributionByRecipe]["R-1"]
	if first.Total != 2 || first.Selected != 1 || first.Rejected != 1 || first.Backup != 0 || first.SelectionRate != 0.5 || first.CandidateRate != 0.5 || first.Reasons["重复"] != 1 || first.Reasons["国风不足"] != 1 {
		t.Fatalf("R-1 bucket=%+v", first)
	}
	second := segments[1].Dimensions[zmfseries.AttributionByRecipe]["R-2"]
	if second.Total != 1 || second.Backup != 1 || second.SelectionRate != 0 || second.CandidateRate != 1 {
		t.Fatalf("null entered the denominator or R-2 merged: %+v", second)
	}
	// No segment ever carries the other workflow's style.
	if _, merged := segments[0].Dimensions[zmfseries.AttributionByStyle]["ZM-R3-L"]; merged {
		t.Fatalf("styles merged across workflow hashes: %+v", segments[0].Dimensions[zmfseries.AttributionByStyle])
	}
	unknown := segments[2].Dimensions[zmfseries.AttributionByRecipe][ZMFAttributionUnknownLabel]
	if unknown.Total != 1 || unknown.Rejected != 1 {
		t.Fatalf("orphan candidate bucket=%+v", unknown)
	}
}
