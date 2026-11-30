package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

// SeriesRepository adapts the v2 tables to the domain-owned Repository
// contract without exposing SQL to HTTP/service code.
type SeriesRepository struct{ db *DB }

func NewSeriesRepository(db *DB) *SeriesRepository { return &SeriesRepository{db: db} }

var _ zmfseries.Repository = (*SeriesRepository)(nil)

func repositoryError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return zmfseries.ErrNotFound
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "unique") || strings.Contains(message, "foreign key") {
		return zmfseries.ErrConflict
	}
	return err
}

func jsonText(value any, fallback string) (string, error) {
	if value == nil {
		return fallback, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func stringListJSON(values []string) string {
	if values == nil {
		values = []string{}
	}
	raw, _ := json.Marshal(values)
	return string(raw)
}

func mapJSON(value map[string]any) string {
	if value == nil {
		value = map[string]any{}
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}

func structJSON(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func mapString(value map[string]any, key string) string {
	text, _ := value[key].(string)
	return text
}

func parseTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func timeText(value time.Time, fallback string) string {
	if value.IsZero() {
		return fallback
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func decodeStringList(value string) []string {
	out := []string{}
	_ = json.Unmarshal([]byte(value), &out)
	return out
}

func decodeMap(value string) map[string]any {
	out := map[string]any{}
	_ = json.Unmarshal([]byte(value), &out)
	return out
}

func decodeCheck(value string) zmfseries.CheckResult {
	var out zmfseries.CheckResult
	_ = json.Unmarshal([]byte(value), &out)
	return out
}

func (r *SeriesRepository) CreateSeries(ctx context.Context, series *zmfseries.Series, slots []*zmfseries.ShotSlot) error {
	if series == nil || strings.TrimSpace(series.ID) == "" || len(slots) != 15 {
		return fmt.Errorf("series and exactly 15 slots are required")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := Now()
	created := timeText(series.CreatedAt, now)
	updated := timeText(series.UpdatedAt, now)
	status := series.Status
	if status == "" {
		status = zmfseries.SeriesStatusDraft
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO zmf_series
(series_id,name,brief,style_id,color_id,lamp_id,scene_family_json,costume_rule_json,lamp_lock_json,budget_role,ref_image_path,status,created_at,updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		series.ID, series.Name, series.Brief, series.StyleID, series.ColorID, series.LampID,
		stringListJSON(series.SceneFamilies), mapJSON(map[string]any{"rule": series.CostumeRule}),
		stringListJSON(series.LampLock), series.BudgetRole, series.RefImagePath, status, created, updated); err != nil {
		return repositoryError(err)
	}
	seen := map[int]bool{}
	for _, slot := range slots {
		if slot == nil || slot.SeriesID != series.ID || slot.SlotNo < 1 || slot.SlotNo > 15 || seen[slot.SlotNo] {
			return fmt.Errorf("invalid slot in series %s", series.ID)
		}
		seen[slot.SlotNo] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO zmf_shot_slot
(slot_id,series_id,slot_no,role,camera_move,motion_elements_json,constraints_json,primary_image_id,decision,scene,composition_id,created_at,updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			slot.ID, series.ID, slot.SlotNo, slot.Role, slot.CameraMove, stringListJSON(slot.MotionElements),
			mapJSON(slot.Constraints), nullEmpty(slot.PrimaryImageID), slot.Decision, slot.Scene, slot.CompositionID, now, now); err != nil {
			return repositoryError(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return repositoryError(err)
	}
	series.CreatedAt, series.UpdatedAt, series.Status = parseTime(created), parseTime(updated), status
	return nil
}

func nullEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func scanSeries(row interface{ Scan(...any) error }) (zmfseries.Series, error) {
	var out zmfseries.Series
	var scenes, costume, lamps, created, updated string
	err := row.Scan(&out.ID, &out.Name, &out.Brief, &out.StyleID, &out.ColorID, &out.LampID,
		&scenes, &costume, &lamps, &out.BudgetRole, &out.RefImagePath, &out.Status, &created, &updated)
	if err != nil {
		return out, err
	}
	out.SceneFamilies = decodeStringList(scenes)
	out.LampLock = decodeStringList(lamps)
	out.CostumeRule = mapString(decodeMap(costume), "rule")
	out.CreatedAt, out.UpdatedAt = parseTime(created), parseTime(updated)
	return out, nil
}

const seriesColumns = `series_id,name,brief,style_id,color_id,lamp_id,scene_family_json,costume_rule_json,lamp_lock_json,budget_role,ref_image_path,status,created_at,updated_at`

func (r *SeriesRepository) ListSeries(ctx context.Context) ([]zmfseries.Series, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT `+seriesColumns+` FROM zmf_series ORDER BY updated_at DESC, series_id`)
	if err != nil {
		return nil, repositoryError(err)
	}
	defer rows.Close()
	out := []zmfseries.Series{}
	for rows.Next() {
		series, err := scanSeries(rows)
		if err != nil {
			return nil, repositoryError(err)
		}
		out = append(out, series)
	}
	return out, repositoryError(rows.Err())
}

func (r *SeriesRepository) GetSeries(ctx context.Context, id string) (*zmfseries.Series, error) {
	series, err := scanSeries(r.db.sql.QueryRowContext(ctx, `SELECT `+seriesColumns+` FROM zmf_series WHERE series_id=?`, id))
	if err != nil {
		return nil, repositoryError(err)
	}
	return &series, nil
}

func (r *SeriesRepository) UpdateSeries(ctx context.Context, series *zmfseries.Series) error {
	if series == nil || strings.TrimSpace(series.ID) == "" {
		return fmt.Errorf("series id required")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	status := series.Status
	if status == "" {
		status = zmfseries.SeriesStatusDraft
	}
	result, err := r.db.sql.ExecContext(ctx, `UPDATE zmf_series SET name=?,brief=?,style_id=?,color_id=?,lamp_id=?,
scene_family_json=?,costume_rule_json=?,lamp_lock_json=?,budget_role=?,ref_image_path=?,status=?,updated_at=? WHERE series_id=?`,
		series.Name, series.Brief, series.StyleID, series.ColorID, series.LampID, stringListJSON(series.SceneFamilies),
		mapJSON(map[string]any{"rule": series.CostumeRule}), stringListJSON(series.LampLock), series.BudgetRole,
		series.RefImagePath, status, timeText(series.UpdatedAt, Now()), series.ID)
	if err != nil {
		return repositoryError(err)
	}
	return requireAffected(result)
}

func requireAffected(result sql.Result) error {
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return zmfseries.ErrNotFound
	}
	return nil
}

const slotColumns = `slot_id,series_id,slot_no,role,camera_move,motion_elements_json,constraints_json,primary_image_id,decision,scene,composition_id,created_at,updated_at`

func scanSlot(row interface{ Scan(...any) error }) (zmfseries.ShotSlot, error) {
	var out zmfseries.ShotSlot
	var motion, constraints, created, updated string
	var primary, decision sql.NullString
	err := row.Scan(&out.ID, &out.SeriesID, &out.SlotNo, &out.Role, &out.CameraMove, &motion, &constraints,
		&primary, &decision, &out.Scene, &out.CompositionID, &created, &updated)
	if err != nil {
		return out, err
	}
	out.MotionElements = decodeStringList(motion)
	out.Constraints = decodeMap(constraints)
	out.PrimaryImageID, out.Decision = primary.String, decision.String
	out.UpdatedAt = parseTime(updated)
	return out, nil
}

func (r *SeriesRepository) ListSlots(ctx context.Context, seriesID string) ([]zmfseries.ShotSlot, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT `+slotColumns+` FROM zmf_shot_slot WHERE series_id=? ORDER BY slot_no`, seriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	defer rows.Close()
	out := []zmfseries.ShotSlot{}
	for rows.Next() {
		slot, err := scanSlot(rows)
		if err != nil {
			return nil, repositoryError(err)
		}
		out = append(out, slot)
	}
	return out, repositoryError(rows.Err())
}

func (r *SeriesRepository) GetSlot(ctx context.Context, slotID string) (*zmfseries.ShotSlot, error) {
	slot, err := scanSlot(r.db.sql.QueryRowContext(ctx, `SELECT `+slotColumns+` FROM zmf_shot_slot WHERE slot_id=?`, slotID))
	if err != nil {
		return nil, repositoryError(err)
	}
	return &slot, nil
}

func (r *SeriesRepository) UpdateSlot(ctx context.Context, slot *zmfseries.ShotSlot) error {
	if slot == nil || strings.TrimSpace(slot.ID) == "" {
		return fmt.Errorf("slot id required")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	result, err := r.db.sql.ExecContext(ctx, `UPDATE zmf_shot_slot SET role=?,camera_move=?,motion_elements_json=?,constraints_json=?,
primary_image_id=?,decision=?,scene=?,composition_id=?,updated_at=? WHERE slot_id=?`,
		slot.Role, slot.CameraMove, stringListJSON(slot.MotionElements), mapJSON(slot.Constraints), nullEmpty(slot.PrimaryImageID),
		slot.Decision, slot.Scene, slot.CompositionID, timeText(slot.UpdatedAt, Now()), slot.ID)
	if err != nil {
		return repositoryError(err)
	}
	return requireAffected(result)
}

func (r *SeriesRepository) SwapSlots(ctx context.Context, seriesID, firstSlotID, secondSlotID string) error {
	if firstSlotID == secondSlotID {
		return nil
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var firstNo, secondNo int
	if err := tx.QueryRowContext(ctx, `SELECT slot_no FROM zmf_shot_slot WHERE slot_id=? AND series_id=?`, firstSlotID, seriesID).Scan(&firstNo); err != nil {
		return repositoryError(err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT slot_no FROM zmf_shot_slot WHERE slot_id=? AND series_id=?`, secondSlotID, seriesID).Scan(&secondNo); err != nil {
		return repositoryError(err)
	}
	// SQLite checks UNIQUE per row. A fractional temporary number is inside the
	// 1..15 CHECK but cannot collide with the other integer slot number.
	var temporary float64 = float64(firstNo) + 0.5
	if temporary > 15 {
		temporary = float64(firstNo) - 0.5
	}
	if _, err := tx.ExecContext(ctx, `UPDATE zmf_shot_slot SET slot_no=? WHERE slot_id=?`, temporary, firstSlotID); err != nil {
		return repositoryError(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE zmf_shot_slot SET slot_no=? WHERE slot_id=?`, firstNo, secondSlotID); err != nil {
		return repositoryError(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE zmf_shot_slot SET slot_no=? WHERE slot_id=?`, secondNo, firstSlotID); err != nil {
		return repositoryError(err)
	}
	return repositoryError(tx.Commit())
}

func (r *SeriesRepository) AssembleSlot(ctx context.Context, seriesID, slotID, candidateID string) error {
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var candidateSlot, imageID, verdict string
	if err := tx.QueryRowContext(ctx, `SELECT slot_id,image_id,verdict FROM zmf_slot_candidate WHERE candidate_id=?`, candidateID).Scan(&candidateSlot, &imageID, &verdict); err != nil {
		if err == sql.ErrNoRows {
			return zmfseries.ErrConflict
		}
		return repositoryError(err)
	}
	var slotSeries string
	if err := tx.QueryRowContext(ctx, `SELECT series_id FROM zmf_shot_slot WHERE slot_id=?`, slotID).Scan(&slotSeries); err != nil {
		if err == sql.ErrNoRows {
			return zmfseries.ErrConflict
		}
		return repositoryError(err)
	}
	if candidateSlot != slotID || slotSeries != seriesID || verdict != zmfseries.VerdictSelected {
		return zmfseries.ErrConflict
	}
	result, err := tx.ExecContext(ctx, `UPDATE zmf_shot_slot SET primary_image_id=?,updated_at=? WHERE slot_id=?`, imageID, Now(), slotID)
	if err != nil {
		return repositoryError(err)
	}
	if err := requireAffected(result); err != nil {
		return err
	}
	return repositoryError(tx.Commit())
}

const candidateColumns = `candidate_id,slot_id,image_id,verdict,series_check,series_check_reason,motion_check,motion_check_reason,rank,triage_pass,null_note,reject_reasons_json,risk,created_at,updated_at,scope,orientation,batch_id`

func scanCandidate(row interface{ Scan(...any) error }) (zmfseries.SlotCandidate, error) {
	var out zmfseries.SlotCandidate
	var seriesCheck, seriesReason, motionCheck, motionReason, reasons, created, updated string
	var triage int
	err := row.Scan(&out.ID, &out.SlotID, &out.ImageID, &out.Verdict, &seriesCheck, &seriesReason,
		&motionCheck, &motionReason, &out.Rank, &triage, &out.NullNote, &reasons, &out.Risk, &created, &updated, &out.Scope, &out.Orientation, &out.BatchID)
	if err != nil {
		return out, err
	}
	out.SeriesCheck = decodeCheck(seriesCheck)
	if out.SeriesCheck.Reason == "" {
		out.SeriesCheck.Reason = seriesReason
	}
	out.MotionCheck = decodeCheck(motionCheck)
	if out.MotionCheck.Reason == "" {
		out.MotionCheck.Reason = motionReason
	}
	out.RejectReasons = decodeStringList(reasons)
	out.TriagePass = triage == 1
	out.CreatedAt, out.UpdatedAt = parseTime(created), parseTime(updated)
	return out, nil
}

func (r *SeriesRepository) CandidateSourceSlots(ctx context.Context, imageID string) ([]string, error) {
	query := `SELECT s.slot_id
FROM zmf_evidence e
JOIN zmf_spec s ON s.task_id=e.task_id
JOIN images i ON i.id=e.image_id
WHERE e.image_id=? AND s.imported=0 AND s.scope IN ('production','probe')`
	args := []any{imageID}
	var nightTables int
	if err := r.db.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('zmf_v2_night_candidate','zmf_v2_night_spec','zmf_v2_night_evidence')`).Scan(&nightTables); err != nil {
		return nil, repositoryError(err)
	}
	if nightTables == 3 {
		query += ` UNION
SELECT s.slot_id
FROM zmf_v2_night_candidate c
JOIN zmf_v2_night_spec s ON s.task_id=c.task_id AND s.item_id=c.item_id
JOIN zmf_v2_night_item i ON i.item_id=c.item_id
JOIN zmf_v2_night_evidence e ON e.task_id=c.task_id AND e.image_id=c.image_id AND e.pass_name=c.pass_name
JOIN images img ON img.id=c.image_id
WHERE c.image_id=? AND c.selected=0 AND c.human_verdict='' AND COALESCE(json_extract(i.generate_request_json,'$.scope'),'production') IN ('production','probe')`
		args = append(args, imageID)
	}
	rows, err := r.db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, repositoryError(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var slotID string
		if err := rows.Scan(&slotID); err != nil {
			return nil, repositoryError(err)
		}
		out = append(out, slotID)
	}
	return out, repositoryError(rows.Err())
}

func (r *SeriesRepository) ListCandidates(ctx context.Context, slotID string) ([]zmfseries.SlotCandidate, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT `+candidateColumns+` FROM zmf_slot_candidate WHERE slot_id=? ORDER BY rank,created_at,candidate_id`, slotID)
	if err != nil {
		return nil, repositoryError(err)
	}
	defer rows.Close()
	out := []zmfseries.SlotCandidate{}
	for rows.Next() {
		candidate, err := scanCandidate(rows)
		if err != nil {
			return nil, repositoryError(err)
		}
		out = append(out, candidate)
	}
	return out, repositoryError(rows.Err())
}

func (r *SeriesRepository) GetCandidate(ctx context.Context, candidateID string) (*zmfseries.SlotCandidate, error) {
	candidate, err := scanCandidate(r.db.sql.QueryRowContext(ctx, `SELECT `+candidateColumns+` FROM zmf_slot_candidate WHERE candidate_id=?`, candidateID))
	if err != nil {
		return nil, repositoryError(err)
	}
	return &candidate, nil
}

func (r *SeriesRepository) PutCandidate(ctx context.Context, candidate *zmfseries.SlotCandidate) error {
	if candidate == nil || candidate.ID == "" || candidate.SlotID == "" || candidate.ImageID == "" {
		return fmt.Errorf("candidate id/slot/image required")
	}
	if candidate.Scope == "" {
		candidate.Scope = "production"
	}
	if candidate.Orientation == "" {
		candidate.Orientation = zmfseries.OrientationLandscape
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	now := Now()
	created := timeText(candidate.CreatedAt, now)
	_, err := r.db.sql.ExecContext(ctx, `INSERT INTO zmf_slot_candidate
(candidate_id,slot_id,image_id,verdict,series_check,series_check_reason,motion_check,motion_check_reason,rank,triage_pass,null_note,reject_reasons_json,risk,created_at,updated_at,scope,orientation,batch_id)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(candidate_id) DO UPDATE SET slot_id=excluded.slot_id,image_id=excluded.image_id,verdict=excluded.verdict,
series_check=excluded.series_check,series_check_reason=excluded.series_check_reason,motion_check=excluded.motion_check,
motion_check_reason=excluded.motion_check_reason,rank=excluded.rank,triage_pass=excluded.triage_pass,null_note=excluded.null_note,
reject_reasons_json=excluded.reject_reasons_json,risk=excluded.risk,updated_at=excluded.updated_at,scope=excluded.scope,orientation=excluded.orientation,batch_id=excluded.batch_id`,
		candidate.ID, candidate.SlotID, candidate.ImageID, candidate.Verdict, structJSON(candidate.SeriesCheck),
		candidate.SeriesCheck.Reason, structJSON(candidate.MotionCheck), candidate.MotionCheck.Reason,
		candidate.Rank, boolInt(candidate.TriagePass), candidate.NullNote, stringListJSON(candidate.RejectReasons), candidate.Risk, created, now, candidate.Scope, candidate.Orientation, candidate.BatchID)
	if err != nil {
		return repositoryError(err)
	}
	candidate.CreatedAt, candidate.UpdatedAt = parseTime(created), parseTime(now)
	return nil
}

const variantColumns = `variant_id,image_id,series_id,slot_id,orientation,spec_json,generated_image_id,verdict,status,created_at,updated_at`

func scanVariant(row interface{ Scan(...any) error }) (zmfseries.Variant, error) {
	var out zmfseries.Variant
	var spec, status, created, updated string
	var seriesID, slotID, generated, verdict sql.NullString
	err := row.Scan(&out.ID, &out.ImageID, &seriesID, &slotID, &out.Orientation, &spec, &generated, &verdict, &status, &created, &updated)
	if err != nil {
		return out, err
	}
	out.SeriesID, out.SlotID, out.GeneratedImageID, out.Verdict = seriesID.String, slotID.String, generated.String, verdict.String
	out.Spec, out.Status = decodeMap(spec), status
	out.CreatedAt, out.UpdatedAt = parseTime(created), parseTime(updated)
	return out, nil
}

func (r *SeriesRepository) ListVariants(ctx context.Context, seriesID string) ([]zmfseries.Variant, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT `+variantColumns+` FROM zmf_variant WHERE series_id=? ORDER BY created_at,variant_id`, seriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	defer rows.Close()
	out := []zmfseries.Variant{}
	for rows.Next() {
		variant, err := scanVariant(rows)
		if err != nil {
			return nil, repositoryError(err)
		}
		out = append(out, variant)
	}
	return out, repositoryError(rows.Err())
}

func (r *SeriesRepository) PutVariant(ctx context.Context, variant *zmfseries.Variant) error {
	if variant == nil || variant.ID == "" || variant.ImageID == "" || variant.SeriesID == "" || variant.SlotID == "" {
		return fmt.Errorf("variant id/series/slot/image required")
	}
	if variant.Orientation == "" {
		variant.Orientation = zmfseries.OrientationLandscape
	}
	if variant.Status == "" {
		variant.Status = "planned"
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	now := Now()
	created := timeText(variant.CreatedAt, now)
	_, err := r.db.sql.ExecContext(ctx, `INSERT INTO zmf_variant
(variant_id,image_id,series_id,slot_id,orientation,spec_json,generated_image_id,verdict,status,created_at,updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(variant_id) DO UPDATE SET image_id=excluded.image_id,series_id=excluded.series_id,slot_id=excluded.slot_id,
orientation=excluded.orientation,spec_json=excluded.spec_json,generated_image_id=excluded.generated_image_id,
verdict=excluded.verdict,status=excluded.status,updated_at=excluded.updated_at`,
		variant.ID, variant.ImageID, variant.SeriesID, variant.SlotID, variant.Orientation, mapJSON(variant.Spec),
		nullEmpty(variant.GeneratedImageID), variant.Verdict, variant.Status, created, now)
	if err != nil {
		return repositoryError(err)
	}
	variant.CreatedAt, variant.UpdatedAt = parseTime(created), parseTime(now)
	return nil
}

const publishColumns = `publish_id,series_id,platform,published_at,video_path,views,completion_rate,likes,dms,sales,note,created_at,updated_at`

func scanPublish(row interface{ Scan(...any) error }) (zmfseries.Publish, error) {
	var out zmfseries.Publish
	var published, created, updated string
	err := row.Scan(&out.ID, &out.SeriesID, &out.Platform, &published, &out.VideoPath, &out.Views,
		&out.CompletionRate, &out.Likes, &out.DMs, &out.Sales, &out.Note, &created, &updated)
	if err != nil {
		return out, err
	}
	out.PublishedAt, out.CreatedAt, out.UpdatedAt = parseTime(published), parseTime(created), parseTime(updated)
	return out, nil
}

func (r *SeriesRepository) CreatePublish(ctx context.Context, publish *zmfseries.Publish) error {
	if publish == nil || publish.ID == "" || publish.SeriesID == "" {
		return fmt.Errorf("publish id/series required")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	now := Now()
	created, updated := timeText(publish.CreatedAt, now), timeText(publish.UpdatedAt, now)
	_, err := r.db.sql.ExecContext(ctx, `INSERT INTO zmf_publish (`+publishColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		publish.ID, publish.SeriesID, publish.Platform, timeText(publish.PublishedAt, now), publish.VideoPath,
		publish.Views, publish.CompletionRate, publish.Likes, publish.DMs, publish.Sales, publish.Note, created, updated)
	if err != nil {
		return repositoryError(err)
	}
	publish.PublishedAt, publish.CreatedAt, publish.UpdatedAt = parseTime(timeText(publish.PublishedAt, now)), parseTime(created), parseTime(updated)
	return nil
}

func (r *SeriesRepository) ListPublish(ctx context.Context, seriesID string) ([]zmfseries.Publish, error) {
	query := `SELECT ` + publishColumns + ` FROM zmf_publish`
	args := []any{}
	if seriesID != "" {
		query += ` WHERE series_id=?`
		args = append(args, seriesID)
	}
	query += ` ORDER BY published_at DESC,publish_id`
	rows, err := r.db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, repositoryError(err)
	}
	defer rows.Close()
	out := []zmfseries.Publish{}
	for rows.Next() {
		publish, err := scanPublish(rows)
		if err != nil {
			return nil, repositoryError(err)
		}
		out = append(out, publish)
	}
	return out, repositoryError(rows.Err())
}

func (r *SeriesRepository) GetPublish(ctx context.Context, publishID string) (*zmfseries.Publish, error) {
	publish, err := scanPublish(r.db.sql.QueryRowContext(ctx, `SELECT `+publishColumns+` FROM zmf_publish WHERE publish_id=?`, publishID))
	if err != nil {
		return nil, repositoryError(err)
	}
	return &publish, nil
}

func (r *SeriesRepository) UpdatePublish(ctx context.Context, publish *zmfseries.Publish) error {
	if publish == nil || publish.ID == "" {
		return fmt.Errorf("publish id required")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	result, err := r.db.sql.ExecContext(ctx, `UPDATE zmf_publish SET series_id=?,platform=?,published_at=?,video_path=?,views=?,
completion_rate=?,likes=?,dms=?,sales=?,note=?,updated_at=? WHERE publish_id=?`,
		publish.SeriesID, publish.Platform, timeText(publish.PublishedAt, Now()), publish.VideoPath, publish.Views,
		publish.CompletionRate, publish.Likes, publish.DMs, publish.Sales, publish.Note, timeText(publish.UpdatedAt, Now()), publish.ID)
	if err != nil {
		return repositoryError(err)
	}
	return requireAffected(result)
}

func (r *SeriesRepository) DeletePublish(ctx context.Context, publishID string) error {
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	result, err := r.db.sql.ExecContext(ctx, `DELETE FROM zmf_publish WHERE publish_id=?`, publishID)
	if err != nil {
		return repositoryError(err)
	}
	return requireAffected(result)
}
