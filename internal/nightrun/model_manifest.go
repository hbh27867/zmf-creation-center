package nightrun

// P0 model manifest: reads the frozen workflow from internal/zmf/profile, lists
// every model-file input it actually contains, hashes the corresponding files
// under the ComfyUI models directory, and persists the result in
// zmf_model_manifest / zmf_preflight_log.
//
// The frozen graph is NOT a repository file. It is the embedded asset
// assets/default-mj45-v2.api.json, read through profile.DefaultWorkflow(); the
// workflow identity is profile.Source.APISHA256.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile"
)

// ModelInputKeys are the frozen-graph input keys that carry a model file name.
// Only unet_name, clip_name, vae_name and lora_name occur in the current frozen
// graph; the remaining keys are the generic ComfyUI loader family and cost
// nothing when absent.
var ModelInputKeys = []string{
	"ckpt_name",
	"unet_name",
	"clip_name",
	"vae_name",
	"lora_name",
	"model_name",
	"control_net_name",
	"upscale_model_name",
	"clip_vision_name",
	"style_model_name",
}

var modelExtensions = []string{".safetensors", ".ckpt", ".pt", ".pth", ".bin", ".gguf"}

const manifestSchemaManifest = `CREATE TABLE IF NOT EXISTS zmf_model_manifest (
  id INTEGER PRIMARY KEY,
  workflow_sha256 TEXT NOT NULL,
  node_id TEXT NOT NULL,
  input_name TEXT NOT NULL,
  file_name TEXT NOT NULL,
  file_sha256 TEXT,
  file_bytes INTEGER,
  checked_at DATETIME NOT NULL
)`

const manifestSchemaLog = `CREATE TABLE IF NOT EXISTS zmf_preflight_log (
  id INTEGER PRIMARY KEY,
  checked_at DATETIME NOT NULL,
  result TEXT NOT NULL CHECK(result IN ('pass','warn','block')),
  items_json TEXT NOT NULL,
  accepted_by TEXT,
  accepted_at DATETIME,
  accept_reason TEXT
)`

// ManifestEntry is one model-file reference found in the frozen graph together
// with its on-disk identity. FileSHA256 is empty when the models directory is
// not readable; that entry is then reported as "无法核对".
type ManifestEntry struct {
	WorkflowSHA256 string    `json:"workflow_sha256"`
	NodeID         string    `json:"node_id"`
	InputName      string    `json:"input_name"`
	FileName       string    `json:"file_name"`
	FileSHA256     string    `json:"file_sha256,omitempty"`
	FileBytes      int64     `json:"file_bytes,omitempty"`
	CheckedAt      time.Time `json:"checked_at"`
	Verified       bool      `json:"-"`
}

// PreflightLog is one row of zmf_preflight_log.
type PreflightLog struct {
	ID           int64      `json:"id"`
	CheckedAt    time.Time  `json:"checked_at"`
	Result       string     `json:"result"`
	ItemsJSON    string     `json:"items_json"`
	AcceptedBy   string     `json:"accepted_by,omitempty"`
	AcceptedAt   *time.Time `json:"accepted_at,omitempty"`
	AcceptReason string     `json:"accept_reason,omitempty"`
}

// ManifestStore owns the two P0 tables. It is deliberately independent of
// internal/store so P0 stays inside internal/nightrun.
type ManifestStore struct {
	db  *sql.DB
	now func() time.Time
}

// OpenManifestStore opens (and creates) the P0 tables at path. The caller owns
// Close.
func OpenManifestStore(path string, now func() time.Time) (*ManifestStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, Invalid("INVALID_INPUT", "预检数据库路径不能为空")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开预检数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		db.Close()
		return nil, fmt.Errorf("设置 busy_timeout 失败: %w", err)
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	store := &ManifestStore{db: db, now: now}
	if err := store.EnsureSchema(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

// EnsureSchema creates both P0 tables idempotently.
func (s *ManifestStore) EnsureSchema(ctx context.Context) error {
	if s == nil || s.db == nil {
		return Invalid("STORE_UNAVAILABLE", "预检数据库未打开")
	}
	for _, ddl := range []string{manifestSchemaManifest, manifestSchemaLog} {
		if _, err := s.db.ExecContext(ctx, ddl); err != nil {
			return fmt.Errorf("创建预检表失败: %w", err)
		}
	}
	return nil
}

func (s *ManifestStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// LatestHashes returns the newest recorded SHA-256 per (node,input,file) key for
// one workflow. Empty hashes are omitted so a first-time unreadable directory
// does not later look like a hash change.
func (s *ManifestStore) LatestHashes(ctx context.Context, workflowSHA string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT node_id, input_name, file_name, file_sha256
FROM zmf_model_manifest WHERE workflow_sha256 = ? ORDER BY id ASC`, workflowSHA)
	if err != nil {
		return nil, fmt.Errorf("读取模型清单失败: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var nodeID, inputName, fileName string
		var sum sql.NullString
		if err := rows.Scan(&nodeID, &inputName, &fileName, &sum); err != nil {
			return nil, fmt.Errorf("读取模型清单失败: %w", err)
		}
		if !sum.Valid || sum.String == "" {
			continue
		}
		out[manifestKey(nodeID, inputName, fileName)] = sum.String
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取模型清单失败: %w", err)
	}
	return out, nil
}

// RecordEntries appends one manifest snapshot.
func (s *ManifestStore) RecordEntries(ctx context.Context, entries []ManifestEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("写入模型清单失败: %w", err)
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO zmf_model_manifest
(workflow_sha256, node_id, input_name, file_name, file_sha256, file_bytes, checked_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("写入模型清单失败: %w", err)
	}
	defer stmt.Close()
	for _, entry := range entries {
		var sum any
		var size any
		if entry.Verified {
			sum = entry.FileSHA256
			size = entry.FileBytes
		}
		if _, err := stmt.ExecContext(ctx, entry.WorkflowSHA256, entry.NodeID, entry.InputName,
			entry.FileName, sum, size, entry.CheckedAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("写入模型清单失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("写入模型清单失败: %w", err)
	}
	return nil
}

// Entries returns the newest snapshot for one workflow.
func (s *ManifestStore) Entries(ctx context.Context, workflowSHA string) ([]ManifestEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT node_id, input_name, file_name, file_sha256, file_bytes, checked_at
FROM zmf_model_manifest WHERE workflow_sha256 = ? ORDER BY id ASC`, workflowSHA)
	if err != nil {
		return nil, fmt.Errorf("读取模型清单失败: %w", err)
	}
	defer rows.Close()
	latest := map[string]ManifestEntry{}
	for rows.Next() {
		var entry ManifestEntry
		var sum sql.NullString
		var size sql.NullInt64
		var checked string
		if err := rows.Scan(&entry.NodeID, &entry.InputName, &entry.FileName, &sum, &size, &checked); err != nil {
			return nil, fmt.Errorf("读取模型清单失败: %w", err)
		}
		entry.WorkflowSHA256 = workflowSHA
		if sum.Valid {
			entry.FileSHA256 = sum.String
			entry.Verified = sum.String != ""
		}
		if size.Valid {
			entry.FileBytes = size.Int64
		}
		entry.CheckedAt, _ = time.Parse(time.RFC3339Nano, checked)
		latest[manifestKey(entry.NodeID, entry.InputName, entry.FileName)] = entry
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取模型清单失败: %w", err)
	}
	out := make([]ManifestEntry, 0, len(latest))
	for _, entry := range latest {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		return manifestKey(out[i].NodeID, out[i].InputName, out[i].FileName) < manifestKey(out[j].NodeID, out[j].InputName, out[j].FileName)
	})
	return out, nil
}

// AppendLog writes one preflight verdict.
func (s *ManifestStore) AppendLog(ctx context.Context, result string, itemsJSON string, checkedAt time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO zmf_preflight_log (checked_at, result, items_json)
VALUES (?, ?, ?)`, checkedAt.UTC().Format(time.RFC3339Nano), result, itemsJSON)
	if err != nil {
		return 0, fmt.Errorf("写入预检日志失败: %w", err)
	}
	return res.LastInsertId()
}

// LatestLog returns the most recent preflight row.
func (s *ManifestStore) LatestLog(ctx context.Context) (PreflightLog, bool, error) {
	var entry PreflightLog
	var checked string
	var acceptedAt sql.NullString
	row := s.db.QueryRowContext(ctx, `SELECT id, checked_at, result, items_json,
COALESCE(accepted_by, ''), accepted_at, COALESCE(accept_reason, '')
FROM zmf_preflight_log ORDER BY id DESC LIMIT 1`)
	if err := row.Scan(&entry.ID, &checked, &entry.Result, &entry.ItemsJSON, &entry.AcceptedBy, &acceptedAt, &entry.AcceptReason); err != nil {
		if err == sql.ErrNoRows {
			return PreflightLog{}, false, nil
		}
		return PreflightLog{}, false, fmt.Errorf("读取预检日志失败: %w", err)
	}
	entry.CheckedAt, _ = time.Parse(time.RFC3339Nano, checked)
	if acceptedAt.Valid {
		if at, err := time.Parse(time.RFC3339Nano, acceptedAt.String); err == nil {
			entry.AcceptedAt = &at
		}
	}
	return entry, true, nil
}

// Accept marks the newest preflight verdict as accepted. It never invents a
// verdict: accepting before any preflight is a conflict.
func (s *ManifestStore) Accept(ctx context.Context, reason, acceptedBy string) (PreflightLog, error) {
	latest, ok, err := s.LatestLog(ctx)
	if err != nil {
		return PreflightLog{}, err
	}
	if !ok {
		return PreflightLog{}, Conflict("PREFLIGHT_NOT_RUN", "尚未执行预检，无法接受警告")
	}
	now := s.now().UTC()
	if _, err := s.db.ExecContext(ctx, `UPDATE zmf_preflight_log
SET accepted_by = ?, accepted_at = ?, accept_reason = ? WHERE id = ?`,
		acceptedBy, now.Format(time.RFC3339Nano), reason, latest.ID); err != nil {
		return PreflightLog{}, fmt.Errorf("写入接受记录失败: %w", err)
	}
	latest.AcceptedBy = acceptedBy
	latest.AcceptedAt = &now
	latest.AcceptReason = reason
	return latest, nil
}

func manifestKey(nodeID, inputName, fileName string) string {
	return nodeID + "\x00" + inputName + "\x00" + fileName
}

// frozenWorkflow returns the embedded frozen graph and its identity hash.
func frozenWorkflow() ([]byte, string, error) {
	raw, err := profile.DefaultWorkflow()
	if err != nil {
		return nil, "", fmt.Errorf("读取冻结工作流失败: %w", err)
	}
	sha := ""
	if p, _, err := profile.Default(); err == nil {
		sha = strings.TrimSpace(p.Source.APISHA256)
	}
	if sha == "" {
		sum := sha256.Sum256(raw)
		sha = hex.EncodeToString(sum[:])
	}
	return raw, sha, nil
}

func normalizeModelPath(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
}

func isModelInputKey(name string) bool {
	for _, key := range ModelInputKeys {
		if key == name {
			return true
		}
	}
	return false
}

func looksLikeModelFile(value string) bool {
	lower := strings.ToLower(value)
	for _, ext := range modelExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// hashFile returns the SHA-256 and size of one model file. A missing or
// unreadable file is an error, never a zero hash.
func hashFile(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", 0, err
	}
	if info.IsDir() {
		return "", 0, fmt.Errorf("模型路径是目录")
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(digest.Sum(nil)), info.Size(), nil
}

// handleManifestAccept implements POST /api/zmf/nightrun/manifest/accept.
// A reason shorter than 4 runes is rejected with 422
// preflight_reason_too_short before any database access.
func (a *PreflightAPI) handleManifestAccept(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason string `json:"reason"`
	}
	if err := decodePreflightJSON(w, r, &body); err != nil {
		writePreflightError(w, err)
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if len([]rune(reason)) < 4 {
		writePreflightError(w, Invalid("preflight_reason_too_short", "接受理由至少 4 个字符"))
		return
	}
	store := a.store()
	if store == nil {
		writePreflightError(w, Invalid("STORE_UNAVAILABLE", "预检数据库未配置"))
		return
	}
	acceptedBy := strings.TrimSpace(a.AcceptedBy)
	if acceptedBy == "" {
		acceptedBy = strings.TrimSpace(r.Header.Get("X-ZMF-Operator"))
	}
	if acceptedBy == "" {
		acceptedBy = "local"
	}
	entry, err := store.Accept(a.requestContext(r), reason, acceptedBy)
	if err != nil {
		writePreflightError(w, err)
		return
	}
	writePreflightJSON(w, http.StatusOK, entry)
}

// ManifestItemJSON is a stable JSON encoding for zmf_preflight_log.items_json.
func ManifestItemJSON(items []PreflightItem) string {
	if items == nil {
		items = []PreflightItem{}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(raw)
}
