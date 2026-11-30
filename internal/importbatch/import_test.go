package importbatch

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

func acceptanceFixture(t *testing.T, dir string) (string, []AcceptanceSample) {
	t.Helper()
	plans := make([]string, 0, len(ExpectedPlans))
	for plan := range ExpectedPlans {
		plans = append(plans, plan)
	}
	sort.Strings(plans)
	rows := []AcceptanceSample{}
	index := 0
	for _, plan := range plans {
		counts := ExpectedPlans[plan]
		verdicts := []string{}
		for i := 0; i < counts.Selected; i++ {
			verdicts = append(verdicts, "selected")
		}
		for i := 0; i < counts.Backup; i++ {
			verdicts = append(verdicts, "backup")
		}
		for i := 0; i < counts.Rejected; i++ {
			verdicts = append(verdicts, "rejected")
		}
		for i := 0; i < counts.Null; i++ {
			verdicts = append(verdicts, "null")
		}
		for _, verdict := range verdicts {
			index++
			contact := ""
			if index == 1 {
				contact = "preview.png"
			}
			rows = append(rows, AcceptanceSample{
				Plan: plan, ID: fmt.Sprintf("fixture-%03d", index), RunID: fmt.Sprintf("run-%03d", index),
				Verdict: verdict, VerdictZH: "source-text-retained", Title: "fixture " + plan, Seed: fmt.Sprint(index),
				Width: 1920, Height: 1080, ContactSheet: contact, ContactSheetURL: "https://example.invalid/" + contact,
				SourceRef: "fixture", ImageFilename: fmt.Sprintf("image-%03d.png", index), ImageSHA256: fmt.Sprintf("%064x", index),
				CompletedAt: "2026-11-29T00:00:00Z", SourceImage: "source", SourceAssetID: fmt.Sprintf("asset-%03d", index),
				PromptSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			})
		}
	}
	path := filepath.Join(dir, "samples-public.csv")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	if err := w.Write(RequiredColumns); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		record := []string{
			row.Plan, row.ID, row.Graph, row.RunID, row.PairID, row.Variant, row.Verdict, row.VerdictZH, row.Title, row.Seed,
			fmt.Sprint(row.Width), fmt.Sprint(row.Height), row.ContactSheet, row.ContactSheetURL, row.SourceRef, row.ImageFilename,
			row.ImageSHA256, row.CompletedAt, row.SourceImage, row.SourceAssetID, row.PromptSHA256,
		}
		if err := w.Write(record); err != nil {
			t.Fatal(err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "preview.png"), []byte("test contact sheet, not an original image"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, rows
}

func TestAcceptanceFixtureValidationAndSummary(t *testing.T) {
	_, rows := acceptanceFixture(t, t.TempDir())
	if err := ValidateAcceptance(rows); err != nil {
		t.Fatal(err)
	}
	summary := Summarize(rows)
	if summary.Total != 406 || summary.Rated != 403 || summary.Verdicts["selected"] != 43 || summary.Verdicts["backup"] != 23 || summary.Verdicts["rejected"] != 337 || summary.Verdicts["null"] != 3 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if !reflect.DeepEqual(summary.Plans, ExpectedPlans) {
		t.Fatalf("plan matrix mismatch: %+v", summary.Plans)
	}
	if err := ValidateAcceptance(rows[:405]); err == nil {
		t.Fatal("partial ledger passed validation")
	}
	duplicate := append([]AcceptanceSample(nil), rows...)
	duplicate[1].ID = duplicate[0].ID
	if err := ValidateAcceptance(duplicate); err == nil {
		t.Fatal("duplicate ledger ID passed validation")
	}
}

func TestReadCSVRejectsMalformedDimensions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.csv")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	if err := w.Write(RequiredColumns); err != nil {
		t.Fatal(err)
	}
	record := make([]string, len(RequiredColumns))
	for i, name := range RequiredColumns {
		switch name {
		case "width":
			record[i] = "12x"
		case "height":
			record[i] = "1080"
		}
	}
	if err := w.Write(record); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	f.Close()
	if _, err := ReadCSV(path); err == nil {
		t.Fatal("malformed width passed CSV parser")
	}
}

func realSourceRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv("ZMF_SOURCE_REPO")
	if root == "" {
		project, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		root = filepath.Join(project, "..", "zmf-source-repo")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return ""
	} else if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestRealAcceptanceSourceAndCatalogReproducibility(t *testing.T) {
	sourceRoot := realSourceRoot(t)
	if sourceRoot == "" {
		return // The immutable fixture tests above remain portable without the evidence checkout.
	}
	csvPath := filepath.Join(sourceRoot, "evidence", "acceptance-samples-20261129", "samples-public.csv")
	before, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(before)); got != "ac3cf3c78666e0d9ad9862147d4e0f3364abc3df926447c3a283338d9b39e357" {
		t.Fatalf("real acceptance CSV hash changed: %s", got)
	}
	rows, err := LoadAcceptance(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateAcceptance(rows); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(csvPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("real acceptance source was not read-only: %v", err)
	}

	sourcePath := filepath.Join(sourceRoot, "handraw-skill", "gallery", "zmf-data.js")
	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	generated, err := catalog.MigrateJS(raw)
	if err != nil {
		t.Fatal(err)
	}
	assetRaw, err := os.ReadFile(filepath.Join("..", "..", "zmf-catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	asset, err := catalog.Parse(assetRaw)
	if err != nil {
		t.Fatal(err)
	}
	want, err := catalog.CanonicalJSON(generated.Data, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := catalog.CanonicalJSON(asset.Data, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("zmf-catalog.json is not reproducible from the read-only real gallery source")
	}
	wantCounts := map[string]int{"STYLES": 63, "COLORS": 133, "LAYOUTS": 85, "SCENES": 138, "RECIPES": 120}
	for collection, count := range wantCounts {
		if len(generated.Rows(collection)) != count || len(asset.Rows(collection)) != count {
			t.Fatalf("real catalog %s count = %d/%d, want %d", collection, len(generated.Rows(collection)), len(asset.Rows(collection)), count)
		}
	}
	styles, colors, layouts, scenes := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	nonProduction := 0
	for _, value := range asset.Rows("STYLES") {
		row := value.(map[string]any)
		id := row["number"].(string)
		styles[id] = true
		if row["inProduction"] != true {
			nonProduction++
		}
	}
	for collection, ids := range map[string]map[string]bool{"COLORS": colors, "LAYOUTS": layouts, "SCENES": scenes} {
		for _, value := range asset.Rows(collection) {
			ids[value.(map[string]any)["id"].(string)] = true
		}
	}
	if nonProduction != 10 {
		t.Fatalf("non-production style count = %d, want 10", nonProduction)
	}
	for _, value := range asset.Rows("RECIPES") {
		row := value.(map[string]any)
		if row["auto"] != false || row["inProduction"] != true || row["candidate_origin"] == "" || !styles[row["style"].(string)] || !colors[row["color"].(string)] || !layouts[row["layout"].(string)] || !scenes[row["scene_id"].(string)] {
			t.Fatalf("recipe is not candidate-only or has a dangling old-library reference: %+v", row)
		}
	}
	if _, err := asset.ProductionReady(); err != nil {
		t.Fatalf("production catalog readiness: %v", err)
	}
}

func TestImportAcceptanceReadOnlyIdempotentAndNullExcluded(t *testing.T) {
	dir := t.TempDir()
	csvPath, _ := acceptanceFixture(t, dir)
	before, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeHash := sha256.Sum256(before)
	rows, err := LoadAcceptance(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 406 || !rows[0].PreviewExists || rows[0].PreviewPath == "" {
		t.Fatalf("contact-sheet preview resolution failed: %d %+v", len(rows), rows[0])
	}
	dbPath := filepath.Join(dir, "acceptance.db")
	first, err := ImportAcceptance(csvPath, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if first.Inserted != 406 || first.Existing != 0 || first.PreviewOnly != 406 || first.MissingPreview != 405 {
		t.Fatalf("unexpected first import: %+v", first)
	}
	if first.Summary.Total != 406 || first.Summary.Rated != 403 || len(first.Summary.Plans) != 7 {
		t.Fatalf("unexpected stored summary: %+v", first.Summary)
	}
	for plan, want := range ExpectedPlans {
		got := first.Summary.Plans[plan]
		if got.Total != want.Total || got.Selected != want.Selected || got.Backup != want.Backup || got.Rejected != want.Rejected || got.Null != want.Null {
			t.Fatalf("stored plan %s = %+v, want %+v", plan, got, want)
		}
	}
	second, err := ImportAcceptance(csvPath, dbPath)
	if err != nil || second.Inserted != 0 || second.Existing != 406 || second.Summary.Total != 406 {
		t.Fatalf("idempotent import = %+v, %v", second, err)
	}
	after, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	if afterHash := sha256.Sum256(after); afterHash != beforeHash {
		t.Fatal("source CSV changed during import")
	}

	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var rejectedID, nullID string
	for _, row := range rows {
		switch row.Verdict {
		case "rejected":
			if rejectedID == "" {
				rejectedID = AcceptanceBatchID + ":" + row.ID
			}
		case "null":
			if nullID == "" {
				nullID = AcceptanceBatchID + ":" + row.ID
			}
		}
	}
	rejected, err := db.GetZMFSpecV2(rejectedID)
	if err != nil || rejected.Verdict != "rejected" || rejected.RejectReason != "" || rejected.BatchID != AcceptanceBatchID || !rejected.Imported || rejected.Scope != "experiment" || rejected.SeriesID != nil || rejected.SlotID != nil {
		t.Fatalf("rejected evidence changed meaning: %+v, %v", rejected, err)
	}
	nullSpec, err := db.GetZMFSpecV2(nullID)
	if err != nil || nullSpec.Verdict != "null" || nullSpec.RejectReason != "" {
		t.Fatalf("null verdict was relabeled: %+v, %v", nullSpec, err)
	}
	nullEvidence, err := db.GetZMFEvidenceV2(nullID, "acceptance_"+AcceptanceBatchID)
	if err != nil || nullEvidence.NullNote != "" || nullEvidence.BatchReason != "" || nullEvidence.SeriesCheck != "" || nullEvidence.MotionCheck != "" {
		t.Fatalf("null evidence received inferred annotations: %+v, %v", nullEvidence, err)
	}
	previewRun, err := db.GetRun(AcceptanceBatchID + ":run:" + rows[0].RunID)
	if err != nil || len(previewRun.Images) != 1 || previewRun.Images[0].Path != rows[0].PreviewPath {
		t.Fatalf("real contact-sheet preview not retained: %+v, %v", previewRun, err)
	}
}
