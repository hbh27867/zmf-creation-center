package store

import "database/sql"

func migrateNightRunQuotaGroups(tx *sql.Tx) error {
	for _, column := range []struct{ table, name, definition string }{
		{"zmf_v2_night_plan", "quota_unit", "TEXT NOT NULL DEFAULT 'image'"},
		{"zmf_v2_night_image", "group_id", "TEXT NOT NULL DEFAULT ''"},
		{"zmf_v2_night_image", "group_index", "INTEGER NOT NULL DEFAULT 0"},
		{"zmf_v2_night_candidate", "group_id", "TEXT NOT NULL DEFAULT ''"},
	} {
		var tableCount int
		err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, column.table).Scan(&tableCount)
		if err != nil {
			return err
		}
		if tableCount == 0 {
			continue
		}
		rows, err := tx.Query(`PRAGMA table_info(` + column.table + `)`)
		if err != nil {
			return err
		}
		found := false
		for rows.Next() {
			var cid, notNull, primaryKey int
			var name, definition string
			var defaultValue any
			if err := rows.Scan(&cid, &name, &definition, &notNull, &defaultValue, &primaryKey); err != nil {
				rows.Close()
				return err
			}
			if name == column.name {
				found = true
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if !found {
			if _, err := tx.Exec(`ALTER TABLE ` + column.table + ` ADD COLUMN ` + column.name + ` ` + column.definition); err != nil {
				return err
			}
		}
	}
	return nil
}

func migrateNightRunStageIdentity(tx *sql.Tx) error {
	var imageTable int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='zmf_v2_night_image'`).Scan(&imageTable); err != nil {
		return err
	}
	if imageTable == 0 {
		return nil
	}
	rows, err := tx.Query(`PRAGMA table_info(zmf_v2_night_image)`)
	if err != nil {
		return err
	}
	imageIDPrimary, passPrimary := false, false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, definition string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &definition, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		if primaryKey > 0 && name == "image_id" {
			imageIDPrimary = true
		}
		if primaryKey > 0 && name == "pass_name" {
			passPrimary = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	var candidatePass int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('zmf_v2_night_candidate') WHERE name='pass_name'`).Scan(&candidatePass); err != nil {
		return err
	}
	if imageIDPrimary && passPrimary && candidatePass == 1 {
		return nil
	}
	for _, statement := range []string{
		`DROP TABLE IF EXISTS zmf_v2_night_evidence_stage_migration`,
		`DROP TABLE IF EXISTS zmf_v2_night_candidate_stage_migration`,
		`DROP TABLE IF EXISTS zmf_v2_night_image_stage_migration`,
		`CREATE TABLE zmf_v2_night_image_stage_migration (
		  image_id TEXT NOT NULL,
		  item_id TEXT NOT NULL REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
		  run_id TEXT NOT NULL REFERENCES zmf_v2_night_run(run_id) ON DELETE CASCADE,
		  pass_name TEXT NOT NULL DEFAULT '',
		  group_id TEXT NOT NULL DEFAULT '',
		  group_index INTEGER NOT NULL DEFAULT 0 CHECK (group_index >= 0),
		  sha256 TEXT NOT NULL DEFAULT '',
		  path TEXT NOT NULL DEFAULT '',
		  thumb TEXT NOT NULL DEFAULT '',
		  width INTEGER NOT NULL DEFAULT 0 CHECK (width >= 0),
		  height INTEGER NOT NULL DEFAULT 0 CHECK (height >= 0),
		  created_at TEXT NOT NULL,
		  PRIMARY KEY (image_id, pass_name),
		  UNIQUE(run_id, image_id, pass_name)
		)`,
		`CREATE TABLE zmf_v2_night_evidence_stage_migration (
		  evidence_id INTEGER PRIMARY KEY AUTOINCREMENT,
		  item_id TEXT NOT NULL REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
		  image_id TEXT NOT NULL,
		  task_id TEXT NOT NULL REFERENCES zmf_v2_night_spec(task_id) ON DELETE CASCADE,
		  pass_name TEXT NOT NULL DEFAULT '',
		  sha256 TEXT NOT NULL DEFAULT '',
		  width INTEGER NOT NULL DEFAULT 0 CHECK (width >= 0),
		  height INTEGER NOT NULL DEFAULT 0 CHECK (height >= 0),
		  path TEXT NOT NULL DEFAULT '',
		  thumb TEXT NOT NULL DEFAULT '',
		  created_at TEXT NOT NULL,
		  FOREIGN KEY (image_id, pass_name) REFERENCES zmf_v2_night_image_stage_migration(image_id, pass_name) ON DELETE CASCADE,
		  UNIQUE(item_id, image_id, pass_name)
		)`,
		`CREATE TABLE zmf_v2_night_candidate_stage_migration (
		  candidate_id TEXT PRIMARY KEY,
		  item_id TEXT NOT NULL REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
		  plan_id TEXT NOT NULL REFERENCES zmf_v2_night_plan(plan_id) ON DELETE CASCADE,
		  series_id TEXT NOT NULL,
		  slot_id TEXT NOT NULL,
		  run_id TEXT NOT NULL REFERENCES zmf_v2_night_run(run_id) ON DELETE CASCADE,
		  image_id TEXT NOT NULL,
		  pass_name TEXT NOT NULL DEFAULT '',
		  group_id TEXT NOT NULL DEFAULT '',
		  task_id TEXT NOT NULL REFERENCES zmf_v2_night_spec(task_id) ON DELETE CASCADE,
		  kind TEXT NOT NULL CHECK (kind = 'candidate'),
		  selected INTEGER NOT NULL CHECK (selected = 0),
		  human_verdict TEXT NOT NULL CHECK (human_verdict = ''),
		  source_batch TEXT NOT NULL CHECK (source_batch = ''),
		  created_at TEXT NOT NULL,
		  FOREIGN KEY (image_id, pass_name) REFERENCES zmf_v2_night_image_stage_migration(image_id, pass_name) ON DELETE CASCADE,
		  UNIQUE(item_id, image_id, pass_name)
		)`,
		`INSERT INTO zmf_v2_night_image_stage_migration
		 SELECT image_id,item_id,run_id,pass_name,group_id,group_index,sha256,path,thumb,width,height,created_at FROM zmf_v2_night_image`,
		`INSERT INTO zmf_v2_night_evidence_stage_migration
		 SELECT evidence_id,item_id,image_id,task_id,pass_name,sha256,width,height,path,thumb,created_at FROM zmf_v2_night_evidence`,
		`INSERT INTO zmf_v2_night_candidate_stage_migration
		 SELECT candidate_id,item_id,plan_id,series_id,slot_id,run_id,image_id,
		   COALESCE((SELECT e.pass_name FROM zmf_v2_night_evidence e WHERE e.item_id=c.item_id AND e.image_id=c.image_id ORDER BY e.evidence_id LIMIT 1),''),
		   group_id,task_id,kind,selected,human_verdict,source_batch,created_at FROM zmf_v2_night_candidate c`,
		`DROP TABLE zmf_v2_night_evidence`,
		`DROP TABLE zmf_v2_night_candidate`,
		`DROP TABLE zmf_v2_night_image`,
		`ALTER TABLE zmf_v2_night_image_stage_migration RENAME TO zmf_v2_night_image`,
		`ALTER TABLE zmf_v2_night_evidence_stage_migration RENAME TO zmf_v2_night_evidence`,
		`ALTER TABLE zmf_v2_night_candidate_stage_migration RENAME TO zmf_v2_night_candidate`,
	} {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

// zmfV2NightRunSchemaStatements is intentionally separate from the legacy ZMF
// graph. Night runs may create candidates, but they never write human verdicts
// or the imported 20261129 acceptance ledger.
var zmfV2NightRunSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_plan (
	  plan_id TEXT PRIMARY KEY,
	  revision INTEGER NOT NULL CHECK (revision >= 1),
	  status TEXT NOT NULL CHECK (status IN ('planned','frozen','running','paused','completed','failed')),
	  budget INTEGER NOT NULL CHECK (budget BETWEEN 1 AND 406),
	  quota_unit TEXT NOT NULL DEFAULT 'image' CHECK (quota_unit IN ('image','group')),
	  workflow_sha256 TEXT NOT NULL DEFAULT '',
	  output_dir TEXT NOT NULL DEFAULT '',
	  created_at TEXT NOT NULL,
	  updated_at TEXT NOT NULL,
	  frozen_at TEXT NOT NULL DEFAULT '',
	  started_at TEXT NOT NULL DEFAULT '',
	  completed_at TEXT NOT NULL DEFAULT '',
	  pause_reason TEXT NOT NULL DEFAULT '',
	  last_progress_at TEXT NOT NULL,
	  last_heartbeat_at TEXT NOT NULL DEFAULT '',
	  CHECK (quota_unit <> 'group' OR budget <= 360)
	)`,
	`CREATE INDEX IF NOT EXISTS zmf_v2_night_plan_status ON zmf_v2_night_plan(status, updated_at DESC, plan_id)`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_item (
	  item_id TEXT PRIMARY KEY,
	  plan_id TEXT NOT NULL REFERENCES zmf_v2_night_plan(plan_id) ON DELETE CASCADE,
	  version INTEGER NOT NULL CHECK (version >= 1),
	  series_id TEXT NOT NULL,
	  slot_id TEXT NOT NULL,
	  decision_id TEXT NOT NULL,
	  quota INTEGER NOT NULL CHECK (quota >= 1),
	  seed INTEGER NOT NULL CHECK (seed >= 0),
	  spec_hash TEXT NOT NULL,
	  generate_request_json TEXT NOT NULL,
	  state TEXT NOT NULL CHECK (state IN ('planned','compiled','submitting','submitted','running','succeeded','failed','unknown')),
	  request_id TEXT NOT NULL DEFAULT '',
	  task_id TEXT NOT NULL DEFAULT '',
	  submit_attempts INTEGER NOT NULL DEFAULT 0 CHECK (submit_attempts >= 0),
	  conflict_retries INTEGER NOT NULL DEFAULT 0 CHECK (conflict_retries >= 0),
	  error_code TEXT NOT NULL DEFAULT '',
	  message TEXT NOT NULL DEFAULT '',
	  created_at TEXT NOT NULL,
	  updated_at TEXT NOT NULL,
	  UNIQUE(plan_id, series_id, slot_id, decision_id)
	)`,
	`CREATE INDEX IF NOT EXISTS zmf_v2_night_item_plan ON zmf_v2_night_item(plan_id, state, item_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS zmf_v2_night_item_task ON zmf_v2_night_item(task_id) WHERE task_id <> ''`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_event (
	  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
	  timestamp TEXT NOT NULL,
	  plan_id TEXT NOT NULL REFERENCES zmf_v2_night_plan(plan_id) ON DELETE CASCADE,
	  item_id TEXT REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
	  series_id TEXT NOT NULL DEFAULT '',
	  slot_id TEXT NOT NULL DEFAULT '',
	  stage TEXT NOT NULL DEFAULT '',
	  status TEXT NOT NULL DEFAULT '',
	  attempt INTEGER NOT NULL DEFAULT 0 CHECK (attempt >= 0),
	  task_id TEXT NOT NULL DEFAULT '',
	  request_id TEXT NOT NULL DEFAULT '',
	  spec_hash TEXT NOT NULL DEFAULT '',
	  error_code TEXT NOT NULL DEFAULT '',
	  message TEXT NOT NULL DEFAULT '',
	  duration_ms INTEGER NOT NULL DEFAULT 0 CHECK (duration_ms >= 0)
	)`,
	`CREATE INDEX IF NOT EXISTS zmf_v2_night_event_plan ON zmf_v2_night_event(plan_id, sequence)`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_lock (
	  scope TEXT PRIMARY KEY,
	  owner TEXT NOT NULL,
	  expires_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_heartbeat (
	  plan_id TEXT PRIMARY KEY REFERENCES zmf_v2_night_plan(plan_id) ON DELETE CASCADE,
	  status TEXT NOT NULL CHECK (status IN ('planned','frozen','running','paused','completed','failed')),
	  started_at TEXT NOT NULL DEFAULT '',
	  last_heartbeat_at TEXT NOT NULL,
	  planned_count INTEGER NOT NULL DEFAULT 0 CHECK (planned_count >= 0),
	  compiled_count INTEGER NOT NULL DEFAULT 0 CHECK (compiled_count >= 0),
	  submitting_count INTEGER NOT NULL DEFAULT 0 CHECK (submitting_count >= 0),
	  submitted_count INTEGER NOT NULL DEFAULT 0 CHECK (submitted_count >= 0),
	  running_count INTEGER NOT NULL DEFAULT 0 CHECK (running_count >= 0),
	  succeeded_count INTEGER NOT NULL DEFAULT 0 CHECK (succeeded_count >= 0),
	  failed_count INTEGER NOT NULL DEFAULT 0 CHECK (failed_count >= 0),
	  unknown_count INTEGER NOT NULL DEFAULT 0 CHECK (unknown_count >= 0),
	  active_slot_count INTEGER NOT NULL DEFAULT 0 CHECK (active_slot_count >= 0),
	  queue_depth INTEGER NOT NULL DEFAULT 0 CHECK (queue_depth >= 0),
	  disk_free_bytes INTEGER NOT NULL DEFAULT 0 CHECK (disk_free_bytes >= 0),
	  comfyui_healthy INTEGER NOT NULL CHECK (comfyui_healthy IN (0,1)),
	  estimated_remaining_minutes REAL NOT NULL DEFAULT 0 CHECK (estimated_remaining_minutes >= 0),
	  stale INTEGER NOT NULL CHECK (stale IN (0,1)),
	  diagnostic TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_run (
	  run_id TEXT PRIMARY KEY,
	  item_id TEXT NOT NULL UNIQUE REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
	  plan_id TEXT NOT NULL REFERENCES zmf_v2_night_plan(plan_id) ON DELETE CASCADE,
	  series_id TEXT NOT NULL,
	  slot_id TEXT NOT NULL,
	  task_id TEXT NOT NULL UNIQUE,
	  status TEXT NOT NULL CHECK (status = 'succeeded'),
	  created_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_image (
	  image_id TEXT NOT NULL,
	  item_id TEXT NOT NULL REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
	  run_id TEXT NOT NULL REFERENCES zmf_v2_night_run(run_id) ON DELETE CASCADE,
	  pass_name TEXT NOT NULL DEFAULT '',
	  group_id TEXT NOT NULL DEFAULT '',
	  group_index INTEGER NOT NULL DEFAULT 0 CHECK (group_index >= 0),
	  sha256 TEXT NOT NULL DEFAULT '',
	  path TEXT NOT NULL DEFAULT '',
	  thumb TEXT NOT NULL DEFAULT '',
	  width INTEGER NOT NULL DEFAULT 0 CHECK (width >= 0),
	  height INTEGER NOT NULL DEFAULT 0 CHECK (height >= 0),
	  created_at TEXT NOT NULL,
	  PRIMARY KEY (image_id, pass_name),
	  UNIQUE(run_id, image_id, pass_name)
	)`,
	`CREATE INDEX IF NOT EXISTS zmf_v2_night_image_item ON zmf_v2_night_image(item_id, image_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS zmf_v2_night_image_group_pass ON zmf_v2_night_image(item_id, pass_name)
	 WHERE group_id <> '' AND pass_name IN ('moss_base','krea2_refine')`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_spec (
	  task_id TEXT PRIMARY KEY,
	  item_id TEXT NOT NULL UNIQUE REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
	  plan_id TEXT NOT NULL REFERENCES zmf_v2_night_plan(plan_id) ON DELETE CASCADE,
	  series_id TEXT NOT NULL,
	  slot_id TEXT NOT NULL,
	  spec_hash TEXT NOT NULL,
	  run_id TEXT NOT NULL REFERENCES zmf_v2_night_run(run_id) ON DELETE CASCADE,
	  created_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_evidence (
	  evidence_id INTEGER PRIMARY KEY AUTOINCREMENT,
	  item_id TEXT NOT NULL REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
	  image_id TEXT NOT NULL,
	  task_id TEXT NOT NULL REFERENCES zmf_v2_night_spec(task_id) ON DELETE CASCADE,
	  pass_name TEXT NOT NULL DEFAULT '',
	  sha256 TEXT NOT NULL DEFAULT '',
	  width INTEGER NOT NULL DEFAULT 0 CHECK (width >= 0),
	  height INTEGER NOT NULL DEFAULT 0 CHECK (height >= 0),
	  path TEXT NOT NULL DEFAULT '',
	  thumb TEXT NOT NULL DEFAULT '',
	  created_at TEXT NOT NULL,
	  FOREIGN KEY (image_id, pass_name) REFERENCES zmf_v2_night_image(image_id, pass_name) ON DELETE CASCADE,
	  UNIQUE(item_id, image_id, pass_name)
	)`,
	`CREATE INDEX IF NOT EXISTS zmf_v2_night_evidence_task ON zmf_v2_night_evidence(task_id, image_id)`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_candidate (
	  candidate_id TEXT PRIMARY KEY,
	  item_id TEXT NOT NULL REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
	  plan_id TEXT NOT NULL REFERENCES zmf_v2_night_plan(plan_id) ON DELETE CASCADE,
	  series_id TEXT NOT NULL,
	  slot_id TEXT NOT NULL,
	  run_id TEXT NOT NULL REFERENCES zmf_v2_night_run(run_id) ON DELETE CASCADE,
	  image_id TEXT NOT NULL,
	  pass_name TEXT NOT NULL DEFAULT '',
	  group_id TEXT NOT NULL DEFAULT '',
	  task_id TEXT NOT NULL REFERENCES zmf_v2_night_spec(task_id) ON DELETE CASCADE,
	  kind TEXT NOT NULL CHECK (kind = 'candidate'),
	  selected INTEGER NOT NULL CHECK (selected = 0),
	  human_verdict TEXT NOT NULL CHECK (human_verdict = ''),
	  source_batch TEXT NOT NULL CHECK (source_batch = ''),
	  created_at TEXT NOT NULL,
	  FOREIGN KEY (image_id, pass_name) REFERENCES zmf_v2_night_image(image_id, pass_name) ON DELETE CASCADE,
	  UNIQUE(item_id, image_id, pass_name)
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS zmf_v2_night_candidate_group ON zmf_v2_night_candidate(item_id, group_id) WHERE group_id <> ''`,
	`CREATE INDEX IF NOT EXISTS zmf_v2_night_candidate_item ON zmf_v2_night_candidate(item_id, candidate_id)`,
	`CREATE TABLE IF NOT EXISTS zmf_v2_night_group (
	  group_id TEXT PRIMARY KEY,
	  item_id TEXT NOT NULL UNIQUE REFERENCES zmf_v2_night_item(item_id) ON DELETE CASCADE,
	  run_id TEXT NOT NULL REFERENCES zmf_v2_night_run(run_id) ON DELETE CASCADE,
	  plan_id TEXT NOT NULL REFERENCES zmf_v2_night_plan(plan_id) ON DELETE CASCADE,
	  group_no INTEGER NOT NULL CHECK (group_no >= 1),
	  created_at TEXT NOT NULL,
	  UNIQUE(item_id, group_no)
	)`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_plan_group_budget_insert
	BEFORE INSERT ON zmf_v2_night_plan
	WHEN NEW.quota_unit='group' AND NEW.budget>360
	BEGIN SELECT RAISE(ABORT, 'group budget exceeds 360'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_plan_group_budget_update
	BEFORE UPDATE OF budget, quota_unit ON zmf_v2_night_plan
	WHEN NEW.quota_unit='group' AND NEW.budget>360
	BEGIN SELECT RAISE(ABORT, 'group budget exceeds 360'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_plan_frozen_definition
	BEFORE UPDATE OF budget, quota_unit, workflow_sha256, output_dir ON zmf_v2_night_plan
	WHEN OLD.status <> 'planned' AND (
	  NEW.budget IS NOT OLD.budget OR NEW.quota_unit IS NOT OLD.quota_unit OR NEW.workflow_sha256 IS NOT OLD.workflow_sha256 OR NEW.output_dir IS NOT OLD.output_dir
	)
	BEGIN SELECT RAISE(ABORT, 'frozen night plan definition is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_plan_no_unfreeze
	BEFORE UPDATE OF status ON zmf_v2_night_plan
	WHEN OLD.status <> 'planned' AND NEW.status = 'planned'
	BEGIN SELECT RAISE(ABORT, 'frozen night plan cannot become planned'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_plan_created_immutable
	BEFORE UPDATE OF created_at ON zmf_v2_night_plan
	WHEN NEW.created_at IS NOT OLD.created_at
	BEGIN SELECT RAISE(ABORT, 'night plan created_at is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_item_definition_immutable
	BEFORE UPDATE OF plan_id, series_id, slot_id, decision_id, quota, seed, spec_hash, generate_request_json, created_at ON zmf_v2_night_item
	WHEN NEW.plan_id IS NOT OLD.plan_id OR NEW.series_id IS NOT OLD.series_id OR NEW.slot_id IS NOT OLD.slot_id
	 OR NEW.decision_id IS NOT OLD.decision_id OR NEW.quota IS NOT OLD.quota OR NEW.seed IS NOT OLD.seed
	 OR NEW.spec_hash IS NOT OLD.spec_hash OR NEW.generate_request_json IS NOT OLD.generate_request_json
	 OR NEW.created_at IS NOT OLD.created_at
	BEGIN SELECT RAISE(ABORT, 'night item definition is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_item_frozen_no_delete
	BEFORE DELETE ON zmf_v2_night_item
	WHEN EXISTS (SELECT 1 FROM zmf_v2_night_plan WHERE plan_id = OLD.plan_id AND status <> 'planned')
	BEGIN SELECT RAISE(ABORT, 'frozen night plan items are immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_event_immutable
	BEFORE UPDATE ON zmf_v2_night_event
	BEGIN SELECT RAISE(ABORT, 'night event is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_event_no_delete
	BEFORE DELETE ON zmf_v2_night_event
	BEGIN SELECT RAISE(ABORT, 'night event is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_run_immutable
	BEFORE UPDATE ON zmf_v2_night_run
	BEGIN SELECT RAISE(ABORT, 'night result run is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_run_no_delete
	BEFORE DELETE ON zmf_v2_night_run
	BEGIN SELECT RAISE(ABORT, 'night result run is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_image_immutable
	BEFORE UPDATE ON zmf_v2_night_image
	BEGIN SELECT RAISE(ABORT, 'night result image is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_image_no_delete
	BEFORE DELETE ON zmf_v2_night_image
	BEGIN SELECT RAISE(ABORT, 'night result image is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_spec_immutable
	BEFORE UPDATE ON zmf_v2_night_spec
	BEGIN SELECT RAISE(ABORT, 'night result spec is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_spec_no_delete
	BEFORE DELETE ON zmf_v2_night_spec
	BEGIN SELECT RAISE(ABORT, 'night result spec is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_evidence_immutable
	BEFORE UPDATE ON zmf_v2_night_evidence
	BEGIN SELECT RAISE(ABORT, 'night result evidence is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_evidence_no_delete
	BEFORE DELETE ON zmf_v2_night_evidence
	BEGIN SELECT RAISE(ABORT, 'night result evidence is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_group_immutable
	BEFORE UPDATE ON zmf_v2_night_group
	BEGIN SELECT RAISE(ABORT, 'night result group is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_group_no_delete
	BEFORE DELETE ON zmf_v2_night_group
	BEGIN SELECT RAISE(ABORT, 'night result group is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_candidate_immutable
	BEFORE UPDATE ON zmf_v2_night_candidate
	BEGIN SELECT RAISE(ABORT, 'night candidate is immutable'); END`,
	`CREATE TRIGGER IF NOT EXISTS zmf_v2_night_candidate_no_delete
	BEFORE DELETE ON zmf_v2_night_candidate
	BEGIN SELECT RAISE(ABORT, 'night candidate is immutable'); END`,
}
