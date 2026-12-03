package gene

// P1 store: three new tables (zmf_gene_cards / zmf_gene_meta /
// zmf_candidate_cache), an append-only card writer and the 406-batch candidate
// cache stub. No existing table is touched and no image is generated here.
//
// GeneAPI is mounted by the integrator on the existing authenticated mux (P6).
// It does not modify internal/server/routes.go and can be served on its own in
// tests through Handler().

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Store errors. ErrGeneCardExists is the spec's gene_card_exists (409).
var (
	ErrGeneCardExists   = errors.New("gene: 同一 source_image_id 已存在基因卡")
	ErrGeneCardNotFound = errors.New("gene: 基因卡不存在")
	ErrInvalidArgument  = errors.New("gene: 参数无效")
)

// Candidate cache statuses, fixed by the table CHECK constraint.
const (
	CandidatePending   = "pending"
	CandidateExtracted = "extracted"
	CandidateFailed    = "failed"
)

const geneSchema = `
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS zmf_gene_cards (
  gene_id TEXT PRIMARY KEY,
  source_image_id TEXT NOT NULL UNIQUE,
  schema_version TEXT NOT NULL DEFAULT 'v1.1',
  card_json TEXT NOT NULL,
  created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS zmf_gene_meta (
  gene_id TEXT PRIMARY KEY REFERENCES zmf_gene_cards(gene_id),
  derived_from TEXT NOT NULL,
  extractor_model TEXT,
  extractor_version TEXT,
  source_image_sha256 TEXT,
  reanalysis_needed INTEGER NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS zmf_candidate_cache (
  image_id TEXT PRIMARY KEY,
  batch_date TEXT NOT NULL,
  gene_id TEXT REFERENCES zmf_gene_cards(gene_id),
  cache_status TEXT NOT NULL
    CHECK(cache_status IN ('pending','extracted','failed'))
);
`

// Store owns the gene tables. One process, one writer: writes are serialized so
// the read-then-write paths cannot interleave.
type Store struct {
	sql *sql.DB
	mu  sync.Mutex
	now func() time.Time
}

// Open creates (if missing) and opens the gene tables at path.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: 数据库路径为空", ErrInvalidArgument)
	}
	db, err := sql.Open("sqlite", geneDSN(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(geneSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init gene schema: %w", err)
	}
	return &Store{sql: db, now: time.Now}, nil
}

// Close releases the database handle.
func (s *Store) Close() error { return s.sql.Close() }

// geneDSN mirrors internal/store: file: prefix, escaped path, connection-local
// pragmas carried on every pooled connection.
func geneDSN(path string) string {
	escaped := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(filepath.ToSlash(path))
	return "file:" + escaped + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
}

const geneTimeLayout = time.RFC3339Nano

func (s *Store) stamp() string {
	clock := s.now
	if clock == nil {
		clock = time.Now
	}
	return clock().UTC().Format(geneTimeLayout)
}

// Put writes a card and its provenance. A second Put for the same
// source_image_id returns ErrGeneCardExists and leaves the stored card and meta
// untouched (the insert is ON CONFLICT DO NOTHING, never an update).
func (s *Store) Put(imageID string, card GeneCard, meta GeneMeta) error {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return fmt.Errorf("%w: imageID 为空", ErrInvalidArgument)
	}
	if err := card.Validate(); err != nil {
		return err
	}
	if err := meta.Validate(); err != nil {
		return err
	}
	cardJSON, err := card.ToJSON()
	if err != nil {
		return err
	}

	geneID := GeneIDForImage(imageID)
	createdAt := s.stamp()

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.Exec(
		`INSERT INTO zmf_gene_cards (gene_id, source_image_id, schema_version, card_json, created_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(source_image_id) DO NOTHING`,
		geneID, imageID, SchemaVersion, string(cardJSON), createdAt,
	)
	if err != nil {
		return fmt.Errorf("insert gene card: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrGeneCardExists
	}

	reanalysis := 0
	if meta.ReanalysisNeeded {
		reanalysis = 1
	}
	if _, err := tx.Exec(
		`INSERT INTO zmf_gene_meta
		   (gene_id, derived_from, extractor_model, extractor_version, source_image_sha256, reanalysis_needed, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		geneID, meta.DerivedFrom, meta.ExtractorModel, meta.ExtractorVersion,
		meta.SourceImageSHA256, reanalysis, createdAt,
	); err != nil {
		return fmt.Errorf("insert gene meta: %w", err)
	}
	return tx.Commit()
}

// Get returns the card and its provenance. An incomplete record (card without
// meta) is reported as ErrGeneCardNotFound rather than a half-filled card.
func (s *Store) Get(geneID string) (GeneCard, GeneMeta, error) {
	geneID = strings.TrimSpace(geneID)
	if geneID == "" {
		return GeneCard{}, GeneMeta{}, fmt.Errorf("%w: geneID 为空", ErrInvalidArgument)
	}
	var (
		rawCard    string
		imageID    string
		schemaVer  string
		cardCreate string
	)
	err := s.sql.QueryRow(
		`SELECT source_image_id, schema_version, card_json, created_at
		   FROM zmf_gene_cards WHERE gene_id = ?`, geneID,
	).Scan(&imageID, &schemaVer, &rawCard, &cardCreate)
	if errors.Is(err, sql.ErrNoRows) {
		return GeneCard{}, GeneMeta{}, ErrGeneCardNotFound
	}
	if err != nil {
		return GeneCard{}, GeneMeta{}, err
	}
	card, err := FromJSON([]byte(rawCard))
	if err != nil {
		return GeneCard{}, GeneMeta{}, fmt.Errorf("基因卡 %s 的 card_json 损坏: %w", geneID, err)
	}

	var (
		meta         GeneMeta
		reanalysis   int
		metaCreate   string
		model        sql.NullString
		version      sql.NullString
		sourceSHA256 sql.NullString
	)
	err = s.sql.QueryRow(
		`SELECT derived_from, extractor_model, extractor_version, source_image_sha256, reanalysis_needed, created_at
		   FROM zmf_gene_meta WHERE gene_id = ?`, geneID,
	).Scan(&meta.DerivedFrom, &model, &version, &sourceSHA256, &reanalysis, &metaCreate)
	if errors.Is(err, sql.ErrNoRows) {
		return GeneCard{}, GeneMeta{}, ErrGeneCardNotFound
	}
	if err != nil {
		return GeneCard{}, GeneMeta{}, err
	}
	meta.GeneID = geneID
	meta.ExtractorModel = model.String
	meta.ExtractorVersion = version.String
	meta.SourceImageSHA256 = sourceSHA256.String
	meta.ReanalysisNeeded = reanalysis != 0
	if parsed, err := time.Parse(geneTimeLayout, metaCreate); err == nil {
		meta.CreatedAt = parsed
	}
	return card, meta, nil
}

// CardJSON returns the stored card_json verbatim. Used to prove provenance never
// leaks into the card body.
func (s *Store) CardJSON(geneID string) (string, error) {
	var raw string
	err := s.sql.QueryRow(`SELECT card_json FROM zmf_gene_cards WHERE gene_id = ?`, geneID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrGeneCardNotFound
	}
	return raw, err
}

// CardRecord is one row of GET /api/zmf/gene/cards.
type CardRecord struct {
	GeneID        string    `json:"gene_id"`
	SourceImageID string    `json:"source_image_id"`
	SchemaVersion string    `json:"schema_version"`
	CreatedAt     time.Time `json:"created_at"`
	Card          GeneCard  `json:"card"`
}

// ListCards returns one page plus the total row count.
func (s *Store) ListCards(limit, offset int) ([]CardRecord, int, error) {
	limit, offset = normalizePaging(limit, offset)
	var total int
	if err := s.sql.QueryRow(`SELECT COUNT(*) FROM zmf_gene_cards`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.sql.Query(
		`SELECT gene_id, source_image_id, schema_version, card_json, created_at
		   FROM zmf_gene_cards
		  ORDER BY created_at DESC, gene_id ASC
		  LIMIT ? OFFSET ?`, limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	records := make([]CardRecord, 0, limit)
	for rows.Next() {
		var (
			record    CardRecord
			rawCard   string
			createdAt string
		)
		if err := rows.Scan(&record.GeneID, &record.SourceImageID, &record.SchemaVersion, &rawCard, &createdAt); err != nil {
			return nil, 0, err
		}
		card, err := FromJSON([]byte(rawCard))
		if err != nil {
			return nil, 0, fmt.Errorf("基因卡 %s 的 card_json 损坏: %w", record.GeneID, err)
		}
		record.Card = card
		if parsed, err := time.Parse(geneTimeLayout, createdAt); err == nil {
			record.CreatedAt = parsed
		}
		records = append(records, record)
	}
	return records, total, rows.Err()
}

// CandidateInitReport is the body of POST /api/zmf/gene/candidate-cache/init.
type CandidateInitReport struct {
	BatchDate string `json:"batch_date"`
	Total     int    `json:"total"`
	Inserted  int    `json:"inserted"`
	Skipped   int    `json:"skipped"`
}

// InitCandidateCache writes every image as pending. Re-running it is a no-op for
// rows that already exist, so the 406 batch can be initialised repeatedly.
func (s *Store) InitCandidateCache(imageIDs []string, batchDate string) error {
	_, err := s.InitCandidateCacheReport(imageIDs, batchDate)
	return err
}

// InitCandidateCacheReport is InitCandidateCache with insert/skip counts.
func (s *Store) InitCandidateCacheReport(imageIDs []string, batchDate string) (CandidateInitReport, error) {
	batchDate = strings.TrimSpace(batchDate)
	if batchDate == "" {
		return CandidateInitReport{}, fmt.Errorf("%w: batchDate 为空", ErrInvalidArgument)
	}
	for _, imageID := range imageIDs {
		if strings.TrimSpace(imageID) == "" {
			return CandidateInitReport{}, fmt.Errorf("%w: imageID 为空", ErrInvalidArgument)
		}
	}

	report := CandidateInitReport{BatchDate: batchDate, Total: len(imageIDs)}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.sql.Begin()
	if err != nil {
		return CandidateInitReport{}, err
	}
	defer func() { _ = tx.Rollback() }()

	statement, err := tx.Prepare(
		`INSERT INTO zmf_candidate_cache (image_id, batch_date, gene_id, cache_status)
		 VALUES (?, ?, NULL, 'pending')
		 ON CONFLICT(image_id) DO NOTHING`,
	)
	if err != nil {
		return CandidateInitReport{}, err
	}
	defer statement.Close()

	for _, imageID := range imageIDs {
		result, err := statement.Exec(strings.TrimSpace(imageID), batchDate)
		if err != nil {
			return CandidateInitReport{}, fmt.Errorf("insert candidate %s: %w", imageID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return CandidateInitReport{}, err
		}
		if affected == 0 {
			report.Skipped++
			continue
		}
		report.Inserted++
	}
	if err := tx.Commit(); err != nil {
		return CandidateInitReport{}, err
	}
	return report, nil
}

// CandidateEntry is one row of GET /api/zmf/gene/candidate-cache.
type CandidateEntry struct {
	ImageID     string `json:"image_id"`
	BatchDate   string `json:"batch_date"`
	GeneID      string `json:"gene_id,omitempty"`
	CacheStatus string `json:"cache_status"`
}

// CandidateCounts returns per-status counts plus the total row count.
func (s *Store) CandidateCounts() (map[string]int, int, error) {
	rows, err := s.sql.Query(`SELECT cache_status, COUNT(*) FROM zmf_candidate_cache GROUP BY cache_status`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	counts := map[string]int{}
	total := 0
	for rows.Next() {
		var (
			status string
			count  int
		)
		if err := rows.Scan(&status, &count); err != nil {
			return nil, 0, err
		}
		counts[status] = count
		total += count
	}
	return counts, total, rows.Err()
}

// ListCandidates returns one page, optionally filtered by status.
func (s *Store) ListCandidates(status string, limit, offset int) ([]CandidateEntry, error) {
	limit, offset = normalizePaging(limit, offset)
	query := `SELECT image_id, batch_date, COALESCE(gene_id, ''), cache_status FROM zmf_candidate_cache`
	args := make([]any, 0, 3)
	if status = strings.TrimSpace(status); status != "" {
		query += ` WHERE cache_status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY image_id ASC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := s.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]CandidateEntry, 0, limit)
	for rows.Next() {
		var entry CandidateEntry
		if err := rows.Scan(&entry.ImageID, &entry.BatchDate, &entry.GeneID, &entry.CacheStatus); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func normalizePaging(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// GeneAPI serves the four P1 endpoints. It is self-contained so P6 can mount it
// on the authenticated mux without touching routes.go.
type GeneAPI struct {
	Store *Store
}

// NewGeneAPI wires the API to a store.
func NewGeneAPI(store *Store) *GeneAPI { return &GeneAPI{Store: store} }

// Register mounts the routes on mux.
func (a *GeneAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/zmf/gene/cards", a.listCards)
	mux.HandleFunc("GET /api/zmf/gene/cards/{id}", a.getCard)
	mux.HandleFunc("POST /api/zmf/gene/candidate-cache/init", a.initCandidateCache)
	mux.HandleFunc("GET /api/zmf/gene/candidate-cache", a.listCandidateCache)
}

// Handler returns a standalone handler for httptest.
func (a *GeneAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Register(mux)
	return mux
}

func (a *GeneAPI) listCards(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := pagingFromQuery(r)
	if err != nil {
		writeGeneError(w, http.StatusBadRequest, "INVALID_QUERY", "分页参数无效")
		return
	}
	records, total, err := a.Store.ListCards(limit, offset)
	if err != nil {
		writeGeneStoreError(w, err)
		return
	}
	writeGeneJSON(w, http.StatusOK, map[string]any{
		"items":  records,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

func (a *GeneAPI) getCard(w http.ResponseWriter, r *http.Request) {
	geneID := strings.TrimSpace(r.PathValue("id"))
	card, meta, err := a.Store.Get(geneID)
	if err != nil {
		writeGeneStoreError(w, err)
		return
	}
	writeGeneJSON(w, http.StatusOK, map[string]any{
		"gene_id":             meta.GeneID,
		"schema_version":      SchemaVersion,
		"card":                card,
		"derived_from":        meta.DerivedFrom,
		"extractor_model":     meta.ExtractorModel,
		"extractor_version":   meta.ExtractorVersion,
		"source_image_sha256": meta.SourceImageSHA256,
		"reanalysis_needed":   meta.ReanalysisNeeded,
	})
}

type candidateInitRequest struct {
	ImageIDs  []string `json:"image_ids"`
	BatchDate string   `json:"batch_date"`
}

func (a *GeneAPI) initCandidateCache(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request candidateInitRequest
	if err := decoder.Decode(&request); err != nil {
		writeGeneError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 无效")
		return
	}
	report, err := a.Store.InitCandidateCacheReport(request.ImageIDs, request.BatchDate)
	if err != nil {
		writeGeneStoreError(w, err)
		return
	}
	writeGeneJSON(w, http.StatusOK, report)
}

func (a *GeneAPI) listCandidateCache(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := pagingFromQuery(r)
	if err != nil {
		writeGeneError(w, http.StatusBadRequest, "INVALID_QUERY", "分页参数无效")
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	entries, err := a.Store.ListCandidates(status, limit, offset)
	if err != nil {
		writeGeneStoreError(w, err)
		return
	}
	counts, total, err := a.Store.CandidateCounts()
	if err != nil {
		writeGeneStoreError(w, err)
		return
	}
	writeGeneJSON(w, http.StatusOK, map[string]any{
		"items":  entries,
		"total":  total,
		"counts": counts,
		"limit":  limit,
		"offset": offset,
	})
}

func pagingFromQuery(r *http.Request) (int, int, error) {
	query := r.URL.Query()
	limit, offset := 0, 0
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0, err
		}
		limit = parsed
	}
	if raw := strings.TrimSpace(query.Get("offset")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0, err
		}
		offset = parsed
	}
	return limit, offset, nil
}

func writeGeneJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeGeneError(w http.ResponseWriter, status int, code, message string) {
	writeGeneJSON(w, status, map[string]any{"error": message, "code": code})
}

func writeGeneStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrGeneCardExists):
		writeGeneError(w, http.StatusConflict, CodeCardExists, "这张图已经有记录了")
	case errors.Is(err, ErrGeneCardNotFound):
		writeGeneError(w, http.StatusNotFound, "gene_card_not_found", "找不到这张卡")
	case errors.Is(err, ErrMetaInvalid), errors.Is(err, ErrInvalidArgument), AsSchemaError(err) != nil:
		writeGeneError(w, http.StatusUnprocessableEntity, CodeSchemaInvalid, "图片信息读取不完整，稍后重试")
	default:
		writeGeneError(w, http.StatusInternalServerError, "GENE_INTERNAL", "基因卡服务内部错误")
	}
}
