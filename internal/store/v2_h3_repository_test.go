package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
)

func TestH3RepositoryPersistsDurableClipFieldsAndListsBySeries(t *testing.T) {
	db, repo := openH3RepositoryFixture(t)
	insertH3SeriesFixture(t, db, "series-a", "slot-a1", "slot-a2")
	insertH3SeriesFixture(t, db, "series-b", "slot-b1")

	created := time.Date(2026, 11, 30, 8, 9, 10, 123456789, time.UTC)
	clip := h3.Clip{
		ID:            "clip-1",
		SeriesID:      "series-a",
		SlotID:        "slot-a1",
		ImageID:       "image-slot-a1",
		Orientation:   h3.Portrait,
		H3Prompt:      "frozen H3 prompt",
		H3TaskID:      "task-1",
		Resolution:    "2K",
		Duration:      15,
		Status:        h3.StatusSucceeded,
		RetryCount:    2,
		CostUSD:       0,
		FilePath:      filepath.Join(t.TempDir(), "clip-1.mp4"),
		Verdict:       h3.VerdictReject,
		VerdictReason: h3.ReasonMotionFail,
		CreatedAt:     created,
		DownloadURL:   "https://example.com/transient.mp4",
		ErrorCode:     "remote-code",
		ErrorMessage:  "remote message",
	}
	if err := repo.Create(clip); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(clip.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertH3ClipEqual(t, durableH3Clip(clip), got)

	other := clip
	other.ID = "clip-2"
	other.SlotID = "slot-a2"
	other.ImageID = "image-slot-a2"
	other.CreatedAt = created.Add(time.Minute)
	other.Status = h3.StatusUnknown
	other.Verdict = h3.VerdictPending
	other.VerdictReason = h3.ReasonNone
	other.H3TaskID = "task-2"
	other.ErrorCode = "submit_unknown"
	other.ErrorMessage = h3.ErrUnknown.Error()
	if err := repo.Create(other); err != nil {
		t.Fatal(err)
	}
	foreign := clip
	foreign.ID = "clip-b"
	foreign.SeriesID = "series-b"
	foreign.SlotID = "slot-b1"
	foreign.ImageID = "image-slot-b1"
	if err := repo.Create(foreign); err != nil {
		t.Fatal(err)
	}

	listed, err := repo.ListBySeries("series-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != "clip-2" || listed[1].ID != "clip-1" {
		t.Fatalf("series-a clips = %+v", listed)
	}
	foreignList, err := repo.ListBySeries("series-b")
	if err != nil || len(foreignList) != 1 || foreignList[0].ID != "clip-b" {
		t.Fatalf("series-b clips = %+v, %v", foreignList, err)
	}
	empty, err := repo.ListBySeries("missing")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("missing series list = %+v, %v", empty, err)
	}

	updated := got
	updated.Status = h3.StatusCancelled
	updated.RetryCount = 3
	updated.FilePath = "updated.mp4"
	updated.Verdict = h3.VerdictPass
	updated.VerdictReason = h3.ReasonNone
	updated.ErrorCode = ""
	updated.ErrorMessage = ""
	updated.DownloadURL = "https://example.com/still-transient.mp4"
	if err := repo.Update(updated); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(clip.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertH3ClipEqual(t, durableH3Clip(updated), got)

	if _, err := repo.Get("missing"); !errors.Is(err, h3.ErrNotFound) {
		t.Fatalf("missing Get error = %v", err)
	}
	missing := updated
	missing.ID = "missing"
	if err := repo.Update(missing); !errors.Is(err, h3.ErrNotFound) {
		t.Fatalf("missing Update error = %v", err)
	}

	// H3 review must never reuse the candidate-selection vocabulary, even though
	// legacy values remain readable for lossless migration.
	for _, verdict := range []h3.Verdict{"selected", "human"} {
		invalid := updated
		invalid.ID = "invalid-" + string(verdict)
		invalid.Verdict = verdict
		if err := repo.Create(invalid); err == nil {
			t.Fatalf("H3 repository accepted verdict %q", verdict)
		}
	}
	var decision string
	if err := db.sql.QueryRow(`SELECT decision FROM zmf_shot_slot WHERE slot_id='slot-a1'`).Scan(&decision); err != nil {
		t.Fatal(err)
	}
	if decision != "" {
		t.Fatalf("H3 write changed slot decision to %q", decision)
	}
}

func TestH3RepositoryCreateIsAtomicallyUnique(t *testing.T) {
	_, repo := openH3RepositoryFixture(t)
	insertH3SeriesFixture(t, repo.db, "series", "slot")
	clip := h3.Clip{
		ID: "same-id", SeriesID: "series", SlotID: "slot", ImageID: "image-slot",
		Orientation: h3.Landscape, Status: h3.StatusUnknown, Verdict: h3.VerdictPending,
		VerdictReason: h3.ReasonNone, H3TaskID: "task", ErrorCode: "submit_unknown",
		CreatedAt: time.Now().UTC(),
	}

	const attempts = 12
	start := make(chan struct{})
	errs := make(chan error, attempts)
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- repo.Create(clip)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	created := 0
	for err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, h3.ErrDuplicate):
		default:
			t.Fatalf("concurrent Create error = %v", err)
		}
	}
	if created != 1 {
		t.Fatalf("successful creates = %d, want 1", created)
	}
	got, err := repo.Get(clip.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertH3ClipEqual(t, durableH3Clip(clip), got)
}

func TestH3RepositoryUnknownStateSurvivesReopenAndUpdatesInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	insertH3SeriesFixture(t, db, "series", "slot")
	repo := NewH3Repository(db)
	clip := h3.Clip{
		ID: "unknown", SeriesID: "series", SlotID: "slot", ImageID: "image-slot",
		Orientation: h3.Landscape, H3Prompt: "prompt", H3TaskID: "task-unknown",
		Resolution: "768P", Duration: 6, Status: h3.StatusUnknown, Verdict: h3.VerdictPending,
		VerdictReason: h3.ReasonNone, ErrorCode: "submit_unknown", ErrorMessage: h3.ErrUnknown.Error(),
		CreatedAt: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC),
	}
	if err := repo.Create(clip); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo = NewH3Repository(db)
	got, err := repo.Get(clip.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertH3ClipEqual(t, durableH3Clip(clip), got)
	if err := repo.Create(clip); !errors.Is(err, h3.ErrDuplicate) {
		t.Fatalf("recovery duplicate Create error = %v", err)
	}

	got.Status = h3.StatusRunning
	got.ErrorCode = ""
	got.ErrorMessage = ""
	if err := repo.Update(got); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM zmf_clip WHERE clip_id=?`, clip.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("recovery Update inserted %d rows", count)
	}
	got, err = repo.Get(clip.ID)
	if err != nil || got.Status != h3.StatusRunning || got.H3TaskID != clip.H3TaskID {
		t.Fatalf("recovered clip = %+v, %v", got, err)
	}
}

func TestH3ClipMigrationPreservesLegacyRowsAndEnablesH3Verdicts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-h3.db")
	createLegacyH3Database(t, path, "selected", "")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := NewH3Repository(db)

	legacy, err := repo.Get("legacy")
	if err != nil {
		t.Fatal(err)
	}
	if legacy.SeriesID != "series" || legacy.SlotID != "slot" || legacy.Verdict != "selected" ||
		legacy.H3Prompt != "legacy prompt" || legacy.H3TaskID != "legacy-task" || legacy.FilePath != "legacy.mp4" {
		t.Fatalf("legacy clip changed during migration: %+v", legacy)
	}
	var keptSpec string
	if err := db.sql.QueryRow(`SELECT verdict FROM zmf_spec WHERE task_id='legacy-spec'`).Scan(&keptSpec); err != nil || keptSpec != "selected" {
		t.Fatalf("unrelated v2 row was not preserved: %q, %v", keptSpec, err)
	}
	var tableSQL string
	if err := db.sql.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='zmf_clip'`).Scan(&tableSQL); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"'pending'", "'pass'", "'reject'", "'cancelled'", "verdict_reason", "error_code", "error_message"} {
		if !strings.Contains(strings.ToLower(tableSQL), strings.ToLower(token)) {
			t.Fatalf("migrated zmf_clip schema lacks %q: %s", token, tableSQL)
		}
	}
	var indexCount int
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='zmf_clip_slot'`).Scan(&indexCount); err != nil || indexCount != 1 {
		t.Fatalf("clip index count = %d, %v", indexCount, err)
	}

	pass := h3.Clip{ID: "pass", SeriesID: "series", SlotID: "slot", ImageID: "image-slot", Orientation: h3.Landscape,
		Status: h3.StatusSucceeded, Verdict: h3.VerdictPass, VerdictReason: h3.ReasonNone, CreatedAt: time.Now().UTC()}
	reject := h3.Clip{ID: "reject", SeriesID: "series", SlotID: "slot", ImageID: "image-slot", Orientation: h3.Landscape,
		Status: h3.StatusSucceeded, Verdict: h3.VerdictReject, VerdictReason: h3.ReasonContinuityFail, CreatedAt: time.Now().UTC()}
	if err := repo.Create(pass); err != nil {
		t.Fatalf("migrated schema rejected pass: %v", err)
	}
	if err := repo.Create(reject); err != nil {
		t.Fatalf("migrated schema rejected reject: %v", err)
	}
	rows, err := db.sql.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		rows.Close()
		t.Fatal("migration left a foreign-key violation")
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo = NewH3Repository(db)
	legacy, err = repo.Get("legacy")
	if err != nil || legacy.Verdict != "selected" {
		t.Fatalf("second open changed legacy clip: %+v, %v", legacy, err)
	}
	listed, err := repo.ListBySeries("series")
	if err != nil || len(listed) != 3 {
		t.Fatalf("post-migration series rows = %+v, %v", listed, err)
	}
}

func TestH3ClipMigrationFailureRollsBackWithoutDroppingLegacyTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback-h3.db")
	createLegacyH3Database(t, path, "future-value", ",'future-value'")
	if db, err := Open(path); err == nil {
		db.Close()
		t.Fatal("expected incompatible legacy verdict to abort migration")
	}

	raw, err := sql.Open("sqlite", sqliteFileDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var verdict, prompt string
	if err := raw.QueryRow(`SELECT verdict,h3_prompt FROM zmf_clip WHERE clip_id='legacy'`).Scan(&verdict, &prompt); err != nil {
		t.Fatalf("failed migration lost legacy clip: %v", err)
	}
	if verdict != "future-value" || prompt != "legacy prompt" {
		t.Fatalf("failed migration changed legacy clip: %q %q", verdict, prompt)
	}
	var temporary int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='zmf_clip__h3_migration'`).Scan(&temporary); err != nil || temporary != 0 {
		t.Fatalf("failed migration left temporary table: %d, %v", temporary, err)
	}
	var keptSpec int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM zmf_spec WHERE task_id='legacy-spec'`).Scan(&keptSpec); err != nil || keptSpec != 1 {
		t.Fatalf("failed migration changed another table: %d, %v", keptSpec, err)
	}
}

func openH3RepositoryFixture(t *testing.T) (*DB, *H3Repository) {
	t.Helper()
	db := openV2TestDB(t)
	return db, NewH3Repository(db)
}

func insertH3SeriesFixture(t *testing.T, db *DB, seriesID string, slotIDs ...string) {
	t.Helper()
	images := make([]Image, 0, len(slotIDs))
	for _, slotID := range slotIDs {
		images = append(images, Image{ID: "image-" + slotID, Status: "done"})
	}
	if err := db.InsertRun(&Run{ID: "run-" + seriesID, Mode: "series", Status: "done"}, images); err != nil {
		t.Fatal(err)
	}
	now := Now()
	if _, err := db.sql.Exec(`INSERT INTO zmf_series(series_id,created_at,updated_at) VALUES(?,?,?)`, seriesID, now, now); err != nil {
		t.Fatal(err)
	}
	for i, slotID := range slotIDs {
		if _, err := db.sql.Exec(`INSERT INTO zmf_shot_slot
(slot_id,series_id,slot_no,role,camera_move,created_at,updated_at) VALUES(?,?,?,'主镜','缓推',?,?)`,
			slotID, seriesID, i+1, now, now); err != nil {
			t.Fatal(err)
		}
	}
}

func durableH3Clip(clip h3.Clip) h3.Clip {
	clip.DownloadURL = ""
	return clip
}

func assertH3ClipEqual(t *testing.T, want, got h3.Clip) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("clip mismatch\nwant: %+v\n got: %+v", want, got)
	}
}

func createLegacyH3Database(t *testing.T, path, verdict, extraVerdictCheck string) {
	t.Helper()
	raw, err := sql.Open("sqlite", sqliteFileDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(zmfSeriesSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE zmf_shot_slot (
  slot_id TEXT PRIMARY KEY,
  series_id TEXT NOT NULL REFERENCES zmf_series(series_id) ON DELETE CASCADE,
  slot_no INTEGER NOT NULL DEFAULT 1,
  role TEXT NOT NULL DEFAULT '',
  camera_move TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(series_id,slot_id)
)`); err != nil {
		t.Fatal(err)
	}
	oldClipSchema := fmt.Sprintf(`CREATE TABLE zmf_clip (
  clip_id TEXT PRIMARY KEY,
  slot_id TEXT NOT NULL REFERENCES zmf_shot_slot(slot_id) ON DELETE CASCADE,
  image_id TEXT NOT NULL REFERENCES images(id) ON DELETE CASCADE,
  orientation TEXT NOT NULL CHECK (orientation IN ('landscape','portrait','square')),
  h3_prompt TEXT NOT NULL DEFAULT '',
  h3_task_id TEXT NOT NULL DEFAULT '',
  resolution TEXT NOT NULL DEFAULT '',
  duration INTEGER NOT NULL DEFAULT 0 CHECK (duration BETWEEN 0 AND 60),
  status TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned','submitting','submitted','running','succeeded','failed','unknown')),
  retry_count INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
  cost_usd REAL NOT NULL DEFAULT 0,
  file_path TEXT NOT NULL DEFAULT '',
  verdict TEXT NOT NULL DEFAULT '' CHECK (verdict IN ('','selected','backup','rejected','null'%s)),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
)`, extraVerdictCheck)
	if _, err := raw.Exec(oldClipSchema); err != nil {
		t.Fatal(err)
	}
	now := "2026-11-30T08:00:00Z"
	if _, err := raw.Exec(`INSERT INTO runs(id,created_at,updated_at,mode) VALUES('legacy-run',?,?,'series')`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO images(id,run_id,idx,status,created_at,updated_at) VALUES('image-slot','legacy-run',0,'done',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO zmf_series(series_id,created_at,updated_at) VALUES('series',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO zmf_shot_slot(slot_id,series_id,slot_no,role,camera_move,created_at,updated_at)
VALUES('slot','series',1,'主镜','缓推',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO zmf_spec(task_id,run_id,data,verdict,created_at,updated_at)
VALUES('legacy-spec','legacy-run','{}','selected',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO zmf_clip
(clip_id,slot_id,image_id,orientation,h3_prompt,h3_task_id,resolution,duration,status,retry_count,cost_usd,file_path,verdict,created_at,updated_at)
VALUES('legacy','slot','image-slot','landscape','legacy prompt','legacy-task','768P',6,'unknown',2,0,'legacy.mp4',?,?,?)`,
		verdict, now, now); err != nil {
		t.Fatal(err)
	}
}
