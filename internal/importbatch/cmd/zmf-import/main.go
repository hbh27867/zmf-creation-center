// Command zmf-import imports and audits the immutable 20261129 public ledger.
// It requires a database path that does not already exist so it cannot open a
// user's production database accidentally.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/hbh27867/zmf-creation-center/client/internal/importbatch"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

type auditReport struct {
	CSVPath               string                       `json:"csvPath"`
	CSVSHA256             string                       `json:"csvSha256"`
	CSVSHA256After        string                       `json:"csvSha256After"`
	RequiredColumns       []string                     `json:"requiredColumns"`
	AcceptanceValidated   bool                         `json:"acceptanceValidated"`
	DBPath                string                       `json:"dbPath"`
	FreshDatabase         bool                         `json:"freshDatabase"`
	FirstImport           store.AcceptanceImportReport `json:"firstImport"`
	SecondImport          store.AcceptanceImportReport `json:"secondImport"`
	AuditedSpecs          int                          `json:"auditedSpecs"`
	AuditedEvidence       int                          `json:"auditedEvidence"`
	NullSpecs             int                          `json:"nullSpecs"`
	RejectedSpecs         int                          `json:"rejectedSpecs"`
	NonEmptyRejectReasons int                          `json:"nonEmptyRejectReasons"`
	AnnotatedEvidence     int                          `json:"annotatedEvidence"`
	SnapshotSHA256Before  string                       `json:"snapshotSha256Before"`
	SnapshotSHA256After   string                       `json:"snapshotSha256After"`
	UnchangedOnReimport   bool                         `json:"unchangedOnReimport"`
}

type storedSnapshot struct {
	Spec     store.ZMFSpecV2     `json:"spec"`
	Evidence store.ZMFEvidenceV2 `json:"evidence"`
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: zmf-import <samples-public.csv> <new-temporary.db>")
		os.Exit(2)
	}
	report, err := run(os.Args[1], os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "zmf-import:", err)
		os.Exit(1)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		fmt.Fprintln(os.Stderr, "zmf-import:", err)
		os.Exit(1)
	}
}

func run(csvPath, dbPath string) (auditReport, error) {
	var report auditReport
	csvPath, err := filepath.Abs(csvPath)
	if err != nil {
		return report, err
	}
	dbPath, err = filepath.Abs(dbPath)
	if err != nil {
		return report, err
	}
	if samePath(csvPath, dbPath) {
		return report, fmt.Errorf("database path must differ from the read-only CSV")
	}
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(path); err == nil {
			return report, fmt.Errorf("refusing existing database or sidecar %s", path)
		} else if !os.IsNotExist(err) {
			return report, err
		}
	}
	parent, err := os.Stat(filepath.Dir(dbPath))
	if err != nil || !parent.IsDir() {
		return report, fmt.Errorf("temporary database parent must already exist: %s", filepath.Dir(dbPath))
	}
	report.CSVPath, report.DBPath = csvPath, dbPath
	report.FreshDatabase = true
	report.RequiredColumns = append([]string(nil), importbatch.RequiredColumns...)
	before, err := fileHash(csvPath)
	if err != nil {
		return report, err
	}
	report.CSVSHA256 = before

	rows, err := importbatch.LoadAcceptance(csvPath)
	if err != nil {
		return report, fmt.Errorf("RequiredColumns/ValidateAcceptance: %w", err)
	}
	report.AcceptanceValidated = true
	report.FirstImport, err = importbatch.ImportAcceptance(csvPath, dbPath)
	if err != nil {
		return report, err
	}
	if report.FirstImport.BatchID != importbatch.AcceptanceBatchID || report.FirstImport.Inserted != 406 || report.FirstImport.Existing != 0 {
		return report, fmt.Errorf("unexpected first import: %+v", report.FirstImport)
	}
	if err := validateSummary(report.FirstImport.Summary); err != nil {
		return report, err
	}

	db, err := store.Open(dbPath)
	if err != nil {
		return report, err
	}
	defer db.Close()
	beforeSnapshot, err := audit(db, rows, &report)
	if err != nil {
		return report, err
	}
	report.SnapshotSHA256Before = snapshotHash(beforeSnapshot)

	report.SecondImport, err = importbatch.ImportAcceptance(csvPath, dbPath)
	if err != nil {
		return report, err
	}
	if report.SecondImport.Inserted != 0 || report.SecondImport.Existing != 406 {
		return report, fmt.Errorf("import was not idempotent: %+v", report.SecondImport)
	}
	if err := validateSummary(report.SecondImport.Summary); err != nil {
		return report, err
	}
	afterSnapshot, err := audit(db, rows, &report)
	if err != nil {
		return report, err
	}
	report.SnapshotSHA256After = snapshotHash(afterSnapshot)
	report.UnchangedOnReimport = report.SnapshotSHA256Before == report.SnapshotSHA256After
	if !report.UnchangedOnReimport {
		return report, fmt.Errorf("stored spec/evidence changed on reimport")
	}
	after, err := fileHash(csvPath)
	if err != nil {
		return report, err
	}
	report.CSVSHA256After = after
	if before != after {
		return report, fmt.Errorf("source CSV changed from %s to %s", before, after)
	}
	return report, nil
}

func validateSummary(summary store.ZMFBatchReport) error {
	if summary.BatchID != importbatch.AcceptanceBatchID || summary.Total != 406 || summary.Rated != 403 || len(summary.Plans) != len(importbatch.ExpectedPlans) {
		return fmt.Errorf("stored acceptance summary mismatch: %+v", summary)
	}
	for plan, want := range importbatch.ExpectedPlans {
		got := summary.Plans[plan]
		if got.Total != want.Total || got.Selected != want.Selected || got.Backup != want.Backup || got.Rejected != want.Rejected || got.Null != want.Null {
			return fmt.Errorf("stored plan %s = %+v, want %+v", plan, got, want)
		}
	}
	return nil
}

func audit(db *store.DB, rows []importbatch.AcceptanceSample, report *auditReport) ([]storedSnapshot, error) {
	report.AuditedSpecs, report.AuditedEvidence = 0, 0
	report.NullSpecs, report.RejectedSpecs = 0, 0
	report.NonEmptyRejectReasons, report.AnnotatedEvidence = 0, 0
	snapshots := make([]storedSnapshot, 0, len(rows))
	for _, row := range rows {
		taskID := importbatch.AcceptanceBatchID + ":" + row.ID
		spec, err := db.GetZMFSpecV2(taskID)
		if err != nil {
			return nil, fmt.Errorf("read spec %s: %w", taskID, err)
		}
		if spec.TaskID != taskID || spec.BatchID != importbatch.AcceptanceBatchID || spec.Scope != "experiment" || !spec.Imported || spec.SeriesID != nil || spec.SlotID != nil || spec.Verdict != row.Verdict || spec.RejectReason != "" {
			return nil, fmt.Errorf("spec provenance/verdict mismatch for %s: %+v", taskID, spec)
		}
		var storedRow store.AcceptanceSample
		if err := json.Unmarshal(spec.Data, &storedRow); err != nil {
			return nil, fmt.Errorf("decode source row %s: %w", taskID, err)
		}
		wantRow := row
		wantRow.PreviewPath, wantRow.PreviewExists = "", false
		if !reflect.DeepEqual(storedRow, wantRow) {
			return nil, fmt.Errorf("source row changed in spec data for %s", taskID)
		}
		evidence, err := db.GetZMFEvidenceV2(taskID, "acceptance_"+importbatch.AcceptanceBatchID)
		if err != nil {
			return nil, fmt.Errorf("read evidence %s: %w", taskID, err)
		}
		if evidence.NullNote != "" || evidence.BatchReason != "" || evidence.SeriesCheck != "" || evidence.MotionCheck != "" || evidence.TriagePass || evidence.MotionRisk {
			return nil, fmt.Errorf("inferred annotation found for %s: %+v", taskID, evidence)
		}
		report.AuditedSpecs++
		report.AuditedEvidence++
		if spec.RejectReason != "" {
			report.NonEmptyRejectReasons++
		}
		if evidence.NullNote != "" || evidence.BatchReason != "" || evidence.SeriesCheck != "" || evidence.MotionCheck != "" || evidence.TriagePass || evidence.MotionRisk {
			report.AnnotatedEvidence++
		}
		switch spec.Verdict {
		case "null":
			report.NullSpecs++
		case "rejected":
			report.RejectedSpecs++
		}
		snapshots = append(snapshots, storedSnapshot{Spec: spec, Evidence: evidence})
	}
	if report.AuditedSpecs != 406 || report.AuditedEvidence != 406 || report.NullSpecs != 3 || report.RejectedSpecs != 337 || report.NonEmptyRejectReasons != 0 || report.AnnotatedEvidence != 0 {
		return nil, fmt.Errorf("acceptance audit counts mismatch: %+v", report)
	}
	return snapshots, nil
}

func snapshotHash(snapshots []storedSnapshot) string {
	data, err := json.Marshal(snapshots)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func fileHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func samePath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}
