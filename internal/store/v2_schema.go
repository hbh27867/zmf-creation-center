package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// migrateZMFV2 upgrades a database in place. It deliberately runs in one
// transaction so a failed migration cannot leave half of the v2 graph behind.
func migrateZMFV2(d *sql.DB) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err = tx.Exec(zmfSeriesSchema); err != nil {
		return err
	}
	for _, c := range zmfSpecV2Columns {
		if err := addColumnIfMissing(tx, "zmf_spec", c.name, c.definition); err != nil {
			return err
		}
	}
	for _, c := range zmfEvidenceV2Columns {
		if err := addColumnIfMissing(tx, "zmf_evidence", c.name, c.definition); err != nil {
			return err
		}
	}
	for _, statement := range zmfV2SchemaStatements {
		if _, err = tx.Exec(statement); err != nil {
			return err
		}
	}
	if err := migrateZMFClip(tx); err != nil {
		return err
	}
	for _, column := range []v2Column{
		{"created_at", `TEXT NOT NULL DEFAULT ''`},
		{"updated_at", `TEXT NOT NULL DEFAULT ''`},
	} {
		if err := addColumnIfMissing(tx, "zmf_publish", column.name, column.definition); err != nil {
			return err
		}
	}
	if err := addColumnIfMissing(tx, "zmf_slot_candidate", "null_note", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := migrateZMFSlotCandidate(tx); err != nil {
		return err
	}
	for _, column := range []v2Column{
		{"scope", `TEXT NOT NULL DEFAULT 'production' CHECK (scope IN ('production','probe'))`},
		{"orientation", `TEXT NOT NULL DEFAULT 'landscape' CHECK (orientation IN ('landscape','portrait'))`},
		{"batch_id", `TEXT NOT NULL DEFAULT ''`},
	} {
		if err := addColumnIfMissing(tx, "zmf_slot_candidate", column.name, column.definition); err != nil {
			return err
		}
	}
	// The old index rejected an otherwise valid signature in another slot.
	if _, err = tx.Exec(`DROP INDEX IF EXISTS zmf_spec_signature`); err != nil {
		return err
	}
	return tx.Commit()
}

type v2Column struct {
	name       string
	definition string
}

var zmfSpecV2Columns = []v2Column{
	{"series_id", `TEXT REFERENCES zmf_series(series_id) ON DELETE SET NULL`},
	{"slot_id", `TEXT REFERENCES zmf_shot_slot(slot_id) ON DELETE SET NULL`},
	{"orientation", `TEXT NOT NULL DEFAULT 'landscape' CHECK (orientation IN ('landscape','portrait','square'))`},
	{"ref_image_path", `TEXT NOT NULL DEFAULT ''`},
	{"scope", `TEXT NOT NULL DEFAULT 'production' CHECK (scope IN ('production','experiment','probe'))`},
	{"batch_id", `TEXT NOT NULL DEFAULT ''`},
	{"pair_id", `TEXT NOT NULL DEFAULT ''`},
	{"source_asset_id", `TEXT NOT NULL DEFAULT ''`},
	{"imported", `INTEGER NOT NULL DEFAULT 0 CHECK (imported IN (0,1))`},
}

var zmfEvidenceV2Columns = []v2Column{
	{"triage_pass", `INTEGER NOT NULL DEFAULT 0 CHECK (triage_pass IN (0,1))`},
	{"batch_reason", `TEXT NOT NULL DEFAULT ''`},
	{"null_note", `TEXT NOT NULL DEFAULT ''`},
	{"series_check", `TEXT NOT NULL DEFAULT ''`},
	{"motion_check", `TEXT NOT NULL DEFAULT ''`},
	{"motion_risk", `INTEGER NOT NULL DEFAULT 0 CHECK (motion_risk IN (0,1))`},
}

func addColumnIfMissing(tx *sql.Tx, table, name, definition string) error {
	rows, err := tx.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var existing string
		if err := rows.Scan(&existing); err != nil {
			rows.Close()
			return err
		}
		if strings.EqualFold(existing, name) {
			found = true
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	if _, err := tx.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, name, definition)); err != nil {
		return fmt.Errorf("add %s.%s: %w", table, name, err)
	}
	return nil
}

const zmfSeriesSchema = `
CREATE TABLE IF NOT EXISTS zmf_series (
  series_id TEXT PRIMARY KEY,
  name TEXT NOT NULL DEFAULT '',
  brief TEXT NOT NULL DEFAULT '',
  style_id TEXT NOT NULL DEFAULT '',
  color_id TEXT NOT NULL DEFAULT '',
  lamp_id TEXT NOT NULL DEFAULT '',
  scene_family_json TEXT NOT NULL DEFAULT '[]',
  costume_rule_json TEXT NOT NULL DEFAULT '{}',
  lamp_lock_json TEXT NOT NULL DEFAULT '[]',
  budget_role TEXT NOT NULL DEFAULT '',
  ref_image_path TEXT NOT NULL DEFAULT '',
  ref_image_id TEXT REFERENCES images(id) ON DELETE SET NULL,
  status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','planned','active','paused','completed','archived')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS zmf_series_status ON zmf_series(status, updated_at DESC);
`

// zmfClipTableSchema is the H3 clip contract. Legacy selection verdict values
// remain accepted so rebuilding an existing database never rewrites review data;
// the H3 repository itself only writes pending/pass/reject.
const zmfClipTableSchema = `CREATE TABLE zmf_clip (
  clip_id TEXT PRIMARY KEY,
  slot_id TEXT NOT NULL REFERENCES zmf_shot_slot(slot_id) ON DELETE CASCADE,
  image_id TEXT NOT NULL REFERENCES images(id) ON DELETE CASCADE,
  orientation TEXT NOT NULL CHECK (orientation IN ('landscape','portrait','square')),
  h3_prompt TEXT NOT NULL DEFAULT '',
  h3_task_id TEXT NOT NULL DEFAULT '',
  resolution TEXT NOT NULL DEFAULT '',
  duration INTEGER NOT NULL DEFAULT 0 CHECK (duration BETWEEN 0 AND 60),
  status TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned','submitting','submitted','running','succeeded','failed','cancelled','unknown')),
  retry_count INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
  cost_usd REAL NOT NULL DEFAULT 0,
  file_path TEXT NOT NULL DEFAULT '',
  verdict TEXT NOT NULL DEFAULT 'pending' CHECK (verdict IN ('','pending','pass','reject','selected','backup','rejected','null')),
  verdict_reason TEXT NOT NULL DEFAULT '' CHECK (verdict_reason IN ('','none','motion_fail','series_mismatch','identity_drift','composition_fail','camera_motion_fail','duration_mismatch','resolution_mismatch','audio_fail','text_error','visual_artifact','content_policy','source_image_mismatch','continuity_fail','other')),
  error_code TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
)`

const zmfSlotCandidateTableSchema = `CREATE TABLE zmf_slot_candidate (
  candidate_id TEXT PRIMARY KEY,
  slot_id TEXT NOT NULL REFERENCES zmf_shot_slot(slot_id) ON DELETE CASCADE,
  image_id TEXT NOT NULL REFERENCES images(id) ON DELETE CASCADE,
  verdict TEXT NOT NULL DEFAULT '' CHECK (verdict IN ('','selected','backup','rejected','null')),
  series_check TEXT NOT NULL DEFAULT '',
  series_check_reason TEXT NOT NULL DEFAULT '',
  motion_check TEXT NOT NULL DEFAULT '',
  motion_check_reason TEXT NOT NULL DEFAULT '',
  rank INTEGER NOT NULL DEFAULT 0,
  triage_pass INTEGER NOT NULL DEFAULT 0 CHECK (triage_pass IN (0,1)),
  null_note TEXT NOT NULL DEFAULT '',
  reject_reasons_json TEXT NOT NULL DEFAULT '[]',
  risk TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(slot_id, image_id)
)`

var zmfV2SchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS zmf_shot_slot (
  slot_id TEXT PRIMARY KEY,
  series_id TEXT NOT NULL REFERENCES zmf_series(series_id) ON DELETE CASCADE,
  slot_no INTEGER NOT NULL CHECK (slot_no BETWEEN 1 AND 15),
  role TEXT NOT NULL,
  camera_move TEXT NOT NULL,
  motion_elements_json TEXT NOT NULL DEFAULT '[]',
  constraints_json TEXT NOT NULL DEFAULT '{}',
  primary_image_id TEXT REFERENCES images(id) ON DELETE SET NULL,
  decision TEXT NOT NULL DEFAULT '' CHECK (decision IN ('','selected','backup','rejected','null','filled','topping','filling','fix_spec','redesign','relock')),
  scene TEXT NOT NULL DEFAULT '',
  composition_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(series_id, slot_no),
  UNIQUE(series_id, slot_id)
)`,
	`CREATE INDEX IF NOT EXISTS zmf_shot_slot_series ON zmf_shot_slot(series_id, slot_no)`,
	strings.Replace(zmfSlotCandidateTableSchema, "CREATE TABLE zmf_slot_candidate", "CREATE TABLE IF NOT EXISTS zmf_slot_candidate", 1),
	`CREATE INDEX IF NOT EXISTS zmf_candidate_verdict ON zmf_slot_candidate(slot_id, verdict, rank)`,
	`CREATE TABLE IF NOT EXISTS zmf_review_history (
  review_seq INTEGER PRIMARY KEY AUTOINCREMENT,
  review_id TEXT NOT NULL UNIQUE, candidate_id TEXT NOT NULL, action TEXT NOT NULL,
  before_json TEXT NOT NULL, after_json TEXT NOT NULL, reviewer_type TEXT NOT NULL,
  created_at TEXT NOT NULL
)`,
	`CREATE INDEX IF NOT EXISTS zmf_review_history_candidate ON zmf_review_history(candidate_id, review_seq DESC)`,
	`CREATE TABLE IF NOT EXISTS zmf_review_sample_report (
  batch_id TEXT PRIMARY KEY, sample_count INTEGER NOT NULL, overturned INTEGER NOT NULL,
  overturn_rate REAL NOT NULL, warning TEXT NOT NULL, updated_at TEXT NOT NULL
)`,
	`CREATE TABLE IF NOT EXISTS zmf_review_candidate_batch (
  batch_id TEXT NOT NULL, candidate_id TEXT NOT NULL, PRIMARY KEY(batch_id,candidate_id)
)`,
	`CREATE TABLE IF NOT EXISTS zmf_review_candidate_snapshot (
  candidate_id TEXT PRIMARY KEY, batch_id TEXT NOT NULL, snapshot_json TEXT NOT NULL
)`,
	`CREATE TABLE IF NOT EXISTS zmf_variant (
  variant_id TEXT PRIMARY KEY,
  image_id TEXT NOT NULL REFERENCES images(id) ON DELETE CASCADE,
  series_id TEXT REFERENCES zmf_series(series_id) ON DELETE SET NULL,
  slot_id TEXT REFERENCES zmf_shot_slot(slot_id) ON DELETE SET NULL,
  orientation TEXT NOT NULL DEFAULT 'landscape' CHECK (orientation IN ('landscape','portrait','square')),
  spec_json TEXT NOT NULL DEFAULT '{}',
  generated_image_id TEXT REFERENCES images(id) ON DELETE SET NULL,
  verdict TEXT NOT NULL DEFAULT '' CHECK (verdict IN ('','selected','backup','rejected','null','pass','fail')),
  status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','planned','submitted','running','succeeded','generated','pass','failed','unknown')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  FOREIGN KEY(series_id, slot_id) REFERENCES zmf_shot_slot(series_id, slot_id) ON DELETE SET NULL
)`,
	`CREATE INDEX IF NOT EXISTS zmf_variant_series ON zmf_variant(series_id, slot_id, created_at DESC)`,
	strings.Replace(zmfClipTableSchema, "CREATE TABLE zmf_clip", "CREATE TABLE IF NOT EXISTS zmf_clip", 1),
	`CREATE INDEX IF NOT EXISTS zmf_clip_slot ON zmf_clip(slot_id, status, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS zmf_publish (
  publish_id TEXT PRIMARY KEY,
  series_id TEXT NOT NULL REFERENCES zmf_series(series_id) ON DELETE CASCADE,
  platform TEXT NOT NULL,
  published_at TEXT NOT NULL,
  video_path TEXT NOT NULL DEFAULT '',
  views INTEGER NOT NULL DEFAULT 0,
  completion_rate REAL NOT NULL DEFAULT 0,
  likes INTEGER NOT NULL DEFAULT 0,
  dms INTEGER NOT NULL DEFAULT 0,
  sales INTEGER NOT NULL DEFAULT 0,
  note TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
)`,
	`CREATE INDEX IF NOT EXISTS zmf_publish_series ON zmf_publish(series_id, published_at DESC)`,
	`CREATE TABLE IF NOT EXISTS zmf_decision (
  decision_id TEXT PRIMARY KEY,
  series_id TEXT NOT NULL REFERENCES zmf_series(series_id) ON DELETE CASCADE,
  slot_id TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('select','backup','reject','null','swap','lock')),
  from_slot_id TEXT REFERENCES zmf_shot_slot(slot_id) ON DELETE SET NULL,
  to_slot_id TEXT REFERENCES zmf_shot_slot(slot_id) ON DELETE SET NULL,
  reason TEXT NOT NULL DEFAULT '',
  snapshot_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  FOREIGN KEY(series_id, slot_id) REFERENCES zmf_shot_slot(series_id, slot_id) ON DELETE CASCADE
)`,
	`CREATE INDEX IF NOT EXISTS zmf_decision_series ON zmf_decision(series_id, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS zmf_night_plan (
  plan_id TEXT PRIMARY KEY,
  batch_id TEXT NOT NULL,
  series_id TEXT REFERENCES zmf_series(series_id) ON DELETE CASCADE,
  slot_id TEXT REFERENCES zmf_shot_slot(slot_id) ON DELETE CASCADE,
  status TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned','compiled','submitting','submitted','running','succeeded','failed','unknown')),
  params_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
)`,
	`CREATE INDEX IF NOT EXISTS zmf_night_plan_batch ON zmf_night_plan(batch_id, status, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS zmf_night_run (
  run_id TEXT PRIMARY KEY,
  plan_id TEXT NOT NULL REFERENCES zmf_night_plan(plan_id) ON DELETE CASCADE,
  decision_id TEXT REFERENCES zmf_decision(decision_id) ON DELETE SET NULL,
  series_id TEXT REFERENCES zmf_series(series_id) ON DELETE SET NULL,
  slot_id TEXT REFERENCES zmf_shot_slot(slot_id) ON DELETE SET NULL,
  task_id TEXT REFERENCES zmf_spec(task_id) ON DELETE SET NULL,
  result_image_id TEXT REFERENCES images(id) ON DELETE SET NULL,
  status TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned','compiled','submitting','submitted','running','succeeded','failed','unknown')),
  attempt INTEGER NOT NULL DEFAULT 1 CHECK (attempt >= 1),
  remote_task_id TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  cost_usd REAL NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  FOREIGN KEY(series_id, slot_id) REFERENCES zmf_shot_slot(series_id, slot_id) ON DELETE SET NULL
)`,
	`CREATE INDEX IF NOT EXISTS zmf_night_run_plan ON zmf_night_run(plan_id, status, created_at DESC)`,
	`CREATE INDEX IF NOT EXISTS zmf_spec_slot_signature ON zmf_spec(slot_id, semantic_signature) WHERE semantic_signature <> ''`,
	`CREATE INDEX IF NOT EXISTS zmf_spec_batch ON zmf_spec(batch_id, imported)`,
	`CREATE INDEX IF NOT EXISTS zmf_evidence_pass ON zmf_evidence(task_id, pass, triage_pass)`,
	// Only slot-bound production specs participate in the two-candidate limit.
	// Imported historical rows have a NULL slot and must not be rewritten.
	`CREATE TRIGGER IF NOT EXISTS zmf_spec_slot_signature_insert
BEFORE INSERT ON zmf_spec
WHEN NEW.semantic_signature <> '' AND COALESCE(NEW.slot_id, '') <> ''
 AND (SELECT COUNT(*) FROM zmf_spec WHERE slot_id = NEW.slot_id AND semantic_signature = NEW.semantic_signature AND task_id <> NEW.task_id) >= 2
BEGIN
  SELECT RAISE(ABORT, 'zmf_spec.semantic_signature: same slot allows at most 2');
END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_spec_slot_signature_update
BEFORE UPDATE OF slot_id, semantic_signature ON zmf_spec
WHEN NEW.semantic_signature <> '' AND COALESCE(NEW.slot_id, '') <> ''
 AND (SELECT COUNT(*) FROM zmf_spec WHERE slot_id = NEW.slot_id AND semantic_signature = NEW.semantic_signature AND task_id <> NEW.task_id) >= 2
BEGIN
  SELECT RAISE(ABORT, 'zmf_spec.semantic_signature: same slot allows at most 2');
END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_imported_spec_no_update
BEFORE UPDATE ON zmf_spec WHEN OLD.imported = 1
BEGIN SELECT RAISE(ABORT, 'imported ZMF spec is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_imported_spec_no_delete
BEFORE DELETE ON zmf_spec WHEN OLD.imported = 1
BEGIN SELECT RAISE(ABORT, 'imported ZMF spec is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_imported_evidence_no_update
BEFORE UPDATE ON zmf_evidence
WHEN EXISTS (SELECT 1 FROM zmf_spec WHERE task_id = OLD.task_id AND imported = 1)
BEGIN SELECT RAISE(ABORT, 'imported ZMF evidence is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_imported_evidence_no_delete
BEFORE DELETE ON zmf_evidence
WHEN EXISTS (SELECT 1 FROM zmf_spec WHERE task_id = OLD.task_id AND imported = 1)
BEGIN SELECT RAISE(ABORT, 'imported ZMF evidence is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_imported_run_no_update
BEFORE UPDATE ON runs
WHEN EXISTS (SELECT 1 FROM zmf_spec WHERE run_id = OLD.id AND imported = 1)
BEGIN SELECT RAISE(ABORT, 'imported ZMF run is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_imported_run_no_delete
BEFORE DELETE ON runs
WHEN EXISTS (SELECT 1 FROM zmf_spec WHERE run_id = OLD.id AND imported = 1)
BEGIN SELECT RAISE(ABORT, 'imported ZMF run is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_imported_image_no_update
BEFORE UPDATE ON images
WHEN EXISTS (SELECT 1 FROM zmf_spec JOIN zmf_evidence ON zmf_evidence.task_id = zmf_spec.task_id WHERE zmf_spec.run_id = OLD.run_id AND zmf_spec.imported = 1 AND zmf_evidence.image_id = OLD.id)
BEGIN SELECT RAISE(ABORT, 'imported ZMF image is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_imported_image_no_delete
BEFORE DELETE ON images
WHEN EXISTS (SELECT 1 FROM zmf_spec JOIN zmf_evidence ON zmf_evidence.task_id = zmf_spec.task_id WHERE zmf_spec.run_id = OLD.run_id AND zmf_spec.imported = 1 AND zmf_evidence.image_id = OLD.id)
BEGIN SELECT RAISE(ABORT, 'imported ZMF image is immutable'); END`,
}

// migrateZMFClip rebuilds only zmf_clip when an older database lacks the H3
// verdict/status vocabulary or durable review/error fields. SQLite cannot alter
// a CHECK constraint in place. The copy, replacement and index recreation all
// happen in the caller's transaction, so any failure leaves the old table and
// every other v2 table untouched.
func migrateZMFSlotCandidate(tx *sql.Tx) error {
	var tableSQL string
	if err := tx.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='zmf_slot_candidate'`).Scan(&tableSQL); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if strings.Contains(strings.ToLower(tableSQL), "'','selected','backup','rejected','null'") {
		return nil
	}
	const temporaryTable = "zmf_slot_candidate__pending_migration"
	if _, err := tx.Exec(`DROP TABLE IF EXISTS ` + temporaryTable); err != nil {
		return err
	}
	createSQL := strings.Replace(zmfSlotCandidateTableSchema, "CREATE TABLE zmf_slot_candidate", "CREATE TABLE "+temporaryTable, 1)
	if _, err := tx.Exec(createSQL); err != nil {
		return err
	}
	columns := []string{"candidate_id", "slot_id", "image_id", "verdict", "series_check", "series_check_reason", "motion_check", "motion_check_reason", "rank", "triage_pass", "null_note", "reject_reasons_json", "risk", "created_at", "updated_at"}
	quoted := make([]string, len(columns))
	for i, column := range columns {
		quoted[i] = `"` + column + `"`
	}
	var before, after int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM zmf_slot_candidate`).Scan(&before); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO ` + temporaryTable + ` (` + strings.Join(quoted, ",") + `) SELECT ` + strings.Join(quoted, ",") + ` FROM zmf_slot_candidate`); err != nil {
		return fmt.Errorf("copy zmf_slot_candidate during pending-verdict migration: %w", err)
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM ` + temporaryTable).Scan(&after); err != nil {
		return err
	}
	if before != after {
		return fmt.Errorf("migrate zmf_slot_candidate: copied %d of %d rows", after, before)
	}
	if _, err := tx.Exec(`DROP TABLE zmf_slot_candidate`); err != nil {
		return err
	}
	if _, err := tx.Exec(`ALTER TABLE ` + temporaryTable + ` RENAME TO zmf_slot_candidate`); err != nil {
		return err
	}
	_, err := tx.Exec(`CREATE INDEX IF NOT EXISTS zmf_candidate_verdict ON zmf_slot_candidate(slot_id, verdict, rank)`)
	return err
}

func migrateZMFClip(tx *sql.Tx) error {
	var tableSQL string
	if err := tx.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='zmf_clip'`).Scan(&tableSQL); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}

	rows, err := tx.Query(`SELECT name FROM pragma_table_info('zmf_clip')`)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		existing[strings.ToLower(name)] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}

	lowerSQL := strings.ToLower(tableSQL)
	if existing["verdict_reason"] && existing["error_code"] && existing["error_message"] &&
		strings.Contains(lowerSQL, "'cancelled'") && strings.Contains(lowerSQL, "'pending'") &&
		strings.Contains(lowerSQL, "'pass'") && strings.Contains(lowerSQL, "'reject'") {
		return nil
	}

	columns := []string{
		"clip_id", "slot_id", "image_id", "orientation", "h3_prompt", "h3_task_id",
		"resolution", "duration", "status", "retry_count", "cost_usd", "file_path",
		"verdict", "verdict_reason", "error_code", "error_message", "created_at", "updated_at",
	}
	defaults := map[string]string{
		"verdict_reason": "''",
		"error_code":     "''",
		"error_message":  "''",
	}
	quotedColumns := make([]string, 0, len(columns))
	selectColumns := make([]string, 0, len(columns))
	for _, column := range columns {
		quotedColumns = append(quotedColumns, `"`+column+`"`)
		if existing[column] {
			selectColumns = append(selectColumns, `"`+column+`"`)
			continue
		}
		fallback, ok := defaults[column]
		if !ok {
			return fmt.Errorf("migrate zmf_clip: required column %q is missing", column)
		}
		selectColumns = append(selectColumns, fallback)
	}

	var before int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM zmf_clip`).Scan(&before); err != nil {
		return err
	}
	const temporaryTable = "zmf_clip__h3_migration"
	if _, err := tx.Exec(`DROP TABLE IF EXISTS ` + temporaryTable); err != nil {
		return err
	}
	createSQL := strings.Replace(zmfClipTableSchema, "CREATE TABLE zmf_clip", "CREATE TABLE "+temporaryTable, 1)
	if _, err := tx.Exec(createSQL); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO ` + temporaryTable + ` (` + strings.Join(quotedColumns, ",") + `) SELECT ` +
		strings.Join(selectColumns, ",") + ` FROM zmf_clip`); err != nil {
		return fmt.Errorf("copy zmf_clip during H3 migration: %w", err)
	}
	var after int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM ` + temporaryTable).Scan(&after); err != nil {
		return err
	}
	if before != after {
		return fmt.Errorf("migrate zmf_clip: copied %d of %d rows", after, before)
	}
	if _, err := tx.Exec(`DROP TABLE zmf_clip`); err != nil {
		return err
	}
	if _, err := tx.Exec(`ALTER TABLE ` + temporaryTable + ` RENAME TO zmf_clip`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS zmf_clip_slot ON zmf_clip(slot_id, status, created_at DESC)`); err != nil {
		return err
	}
	return nil
}

func isDuplicateZMFSignature(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "zmf_spec.semantic_signature") || strings.Contains(message, "同槽位语义签名")
}
