package pool

// P2 high-quality card pool.
//
// Only a human "like" puts an image into the pool (reviewer_type must be
// "human"), every pooled image gets a same-named ".zmf.json" sidecar next to
// it, and a damaged SQLite file can be rebuilt from those sidecars.
//
// PoolAPI is mounted by the integrator on the existing authenticated mux (P6).
// It does not modify internal/server/routes.go and can be served on its own in
// tests through Handler().

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Pool errors. ErrNotHuman is the spec's pool_not_human (422) and
// ErrCardNotFound is pool_card_not_found (404).
var (
	ErrNotHuman        = errors.New("pool: 只能由你本人收藏")
	ErrCardNotFound    = errors.New("pool: 找不到这张卡")
	ErrInvalidArgument = errors.New("pool: 参数无效")
)

const (
	// StatusActive / StatusHidden are fixed by the table CHECK constraint.
	StatusActive = "active"
	StatusHidden = "hidden"

	// ReviewerHuman is the only reviewer_type allowed to enter the pool.
	ReviewerHuman = "human"

	// MinActiveCards is the threshold under which the pool is too thin to draw
	// from. The response then carries a warning field.
	MinActiveCards = 5

	// WarningLessThan5 is the warning text for a pool thinner than 5 cards.
	WarningLessThan5 = "活跃卡池不足 5 张，抽卡效果会明显下降，建议先多收藏几张"
)

// Weight coefficients. 首版未实测，待校准：全部系数集中在下面五个常量里，
// 任何调参只改这里，不改公式结构。
const (
	// WeightRatingSlope 是 rating_score 每偏离 3.0 一分对 base_weight 的贡献。
	WeightRatingSlope = 0.35
	// WeightLikeLogSlope 是对重复收藏次数取对数后的边际贡献，抑制刷量。
	WeightLikeLogSlope = 0.12
	// WeightPinnedBonus 是钉住的固定加成。
	WeightPinnedBonus = 0.5
	// WeightBaseMin / WeightBaseMax 是 base_weight 的钳制区间。
	WeightBaseMin = 0.6
	WeightBaseMax = 2.5
	// WeightDefaultRating 是无评分时的 rating_score。
	WeightDefaultRating = 3.0
	// WeightDefaultFreshness / WeightDefaultCompatibility 是首版固定系数，
	// 新鲜度与构图兼容性尚未有数据支撑，P2 一律取 1.0。
	WeightDefaultFreshness     = 1.0
	WeightDefaultCompatibility = 1.0
)

const poolSchema = `
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS zmf_pool_cards (
  card_id TEXT PRIMARY KEY,
  image_id TEXT NOT NULL UNIQUE,
  task_id TEXT NOT NULL,
  spec_json TEXT NOT NULL,
  prompt_compiled TEXT NOT NULL,
  negative_full TEXT NOT NULL,
  workflow_sha256 TEXT NOT NULL,
  catalog_version TEXT NOT NULL,
  gene_id TEXT REFERENCES zmf_gene_cards(gene_id),
  display_name TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'active'
    CHECK(status IN ('active','hidden')),
  pinned INTEGER NOT NULL DEFAULT 0,
  liked_count INTEGER NOT NULL DEFAULT 0,
  reuse_count INTEGER NOT NULL DEFAULT 0,
  liked_at DATETIME NOT NULL,
  created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS zmf_pool_weights (
  card_id TEXT PRIMARY KEY REFERENCES zmf_pool_cards(card_id),
  rating_score REAL NOT NULL DEFAULT 3.0,
  base_weight REAL NOT NULL DEFAULT 1.0,
  freshness_factor REAL NOT NULL DEFAULT 1.0,
  compatibility_factor REAL NOT NULL DEFAULT 1.0,
  final_weight REAL NOT NULL DEFAULT 1.0,
  updated_at DATETIME NOT NULL
);
`

// PoolCard is one row of zmf_pool_cards. The JSON tags are the sidecar
// contract (11 fields, zmf-sidecar-v1); database-only columns are json:"-"
// so a sidecar never carries fields the spec did not list.
type PoolCard struct {
	Schema         string          `json:"schema"`
	CardID         string          `json:"card_id"`
	ImageID        string          `json:"image_id"`
	TaskID         string          `json:"task_id"`
	SpecJSON       json.RawMessage `json:"spec_json"`
	PromptCompiled string          `json:"prompt_compiled"`
	NegativeFull   string          `json:"negative_full"`
	WorkflowSHA256 string          `json:"workflow_sha256"`
	CatalogVersion string          `json:"catalog_version"`
	GeneID         string          `json:"gene_id"`
	LikedAt        time.Time       `json:"liked_at"`
	DisplayName    string          `json:"-"`
	Status         string          `json:"-"`
	Pinned         bool            `json:"-"`
	LikedCount     int             `json:"-"`
	ReuseCount     int             `json:"-"`
	CreatedAt      time.Time       `json:"-"`
	ImagePath      string          `json:"-"`
	BaseWeight     float64         `json:"-"`
	FinalWeight    float64         `json:"-"`
}

// PoolWeight is one row of zmf_pool_weights.
type PoolWeight struct {
	CardID              string    `json:"card_id"`
	RatingScore         float64   `json:"rating_score"`
	BaseWeight          float64   `json:"base_weight"`
	FreshnessFactor     float64   `json:"freshness_factor"`
	CompatibilityFactor float64   `json:"compatibility_factor"`
	FinalWeight         float64   `json:"final_weight"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// Pool owns the two pool tables. One process, one writer: writes are
// serialized so read-then-write paths cannot interleave.
type Pool struct {
	sql       *sql.DB
	mu        sync.Mutex
	now       func() time.Time
	imagePath func(imageID string) (string, error)
}

const poolTimeLayout = time.RFC3339Nano

// Open creates (if missing) and opens the pool tables at path.
func Open(path string) (*Pool, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: 数据库路径为空", ErrInvalidArgument)
	}
	db, err := sql.Open("sqlite", poolDSN(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(poolSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init pool schema: %w", err)
	}
	// The PRAGMA in poolSchema only covers the init connection. foreign_keys is
	// connection-local, so the guarantee has to come from the DSN; verify it on
	// two connections held at the same time, otherwise the check would just be
	// re-reading the init connection and a dropped DSN pragma would pass.
	if err := checkForeignKeys(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Pool{sql: db, now: time.Now}, nil
}

// checkForeignKeys proves the DSN's _pragma=foreign_keys(1) reached every
// pooled connection instead of failing silently.
func checkForeignKeys(db *sql.DB) error {
	ctx := context.Background()
	conns := make([]*sql.Conn, 0, 2)
	defer func() {
		for _, conn := range conns {
			_ = conn.Close()
		}
	}()
	for i := 0; i < 2; i++ {
		conn, err := db.Conn(ctx)
		if err != nil {
			return fmt.Errorf("pool: 取连接失败: %w", err)
		}
		conns = append(conns, conn)
		var enabled int
		if err := conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&enabled); err != nil {
			return fmt.Errorf("pool: 读取 foreign_keys 失败: %w", err)
		}
		if enabled != 1 {
			return fmt.Errorf("pool: 外键约束未生效（第 %d 条连接 PRAGMA foreign_keys=%d）", i+1, enabled)
		}
	}
	return nil
}

// Close releases the database handle.
func (p *Pool) Close() error { return p.sql.Close() }

// SetClock overrides the clock; tests use it to make liked_at deterministic.
func (p *Pool) SetClock(fn func() time.Time) {
	if fn != nil {
		p.now = fn
	}
}

// SetImageResolver teaches Like where an image lives, so the sidecar can be
// written next to it. Without a resolver (or an explicit PoolCard.ImagePath)
// Like only writes the database row.
func (p *Pool) SetImageResolver(fn func(imageID string) (string, error)) {
	p.imagePath = fn
}

// poolDSN mirrors internal/store: file: prefix, escaped path, and the
// connection-local pragmas carried on every pooled connection.
func poolDSN(path string) string {
	escaped := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(filepath.ToSlash(path))
	return "file:" + escaped + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
}

func (p *Pool) stamp() string {
	clock := p.now
	if clock == nil {
		clock = time.Now
	}
	return clock().UTC().Format(poolTimeLayout)
}

// CardIDForImage derives the deterministic card id for an image, so the same
// image can never produce two pool cards.
func CardIDForImage(imageID string) string {
	sum := sha256.Sum256([]byte("zmf-pool-v1:" + imageID))
	return "card-" + hex.EncodeToString(sum[:8])
}

// queryExecer is satisfied by both *sql.DB and *sql.Tx.
type queryExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Like puts an image into the pool. The spec fixes this signature, so the
// provenance columns (spec_json, prompt_compiled, negative_full,
// workflow_sha256, catalog_version, gene_id) stay empty until the compile /
// gene stages backfill them through LikeCard.
func (p *Pool) Like(imageID, taskID, reviewerType string) error {
	if reviewerType != ReviewerHuman {
		return ErrNotHuman
	}
	_, err := p.LikeCard(PoolCard{ImageID: imageID, TaskID: taskID}, reviewerType)
	return err
}

// LikeCard is the full entry point: it validates the reviewer, inserts the card
// and its weights row, then writes the sidecar when an image path is known.
// A second like on an already pooled image increments liked_count instead of
// failing.
func (p *Pool) LikeCard(card PoolCard, reviewerType string) (PoolCard, error) {
	if reviewerType != ReviewerHuman {
		return PoolCard{}, ErrNotHuman
	}
	card.ImageID = strings.TrimSpace(card.ImageID)
	card.TaskID = strings.TrimSpace(card.TaskID)
	if card.ImageID == "" || card.TaskID == "" {
		return PoolCard{}, fmt.Errorf("%w: image_id / task_id 不能为空", ErrInvalidArgument)
	}
	if card.CardID == "" {
		card.CardID = CardIDForImage(card.ImageID)
	}
	if card.DisplayName == "" {
		card.DisplayName = card.ImageID
	}
	if len(card.SpecJSON) == 0 {
		card.SpecJSON = json.RawMessage("{}")
	}

	p.mu.Lock()
	stored, err := p.upsertCardLocked(card)
	p.mu.Unlock()
	if err != nil {
		return PoolCard{}, err
	}

	imagePath := strings.TrimSpace(card.ImagePath)
	if imagePath == "" && p.imagePath != nil {
		resolved, resolveErr := p.imagePath(stored.ImageID)
		if resolveErr != nil {
			return stored, fmt.Errorf("解析图片路径: %w", resolveErr)
		}
		imagePath = strings.TrimSpace(resolved)
	}
	if imagePath != "" {
		stored.ImagePath = imagePath
		// The row is already committed: a sidecar failure is reported but never
		// rolls back a like the user actually made.
		if err := WriteSidecar(imagePath, stored); err != nil {
			return stored, fmt.Errorf("写 sidecar: %w", err)
		}
	}
	return stored, nil
}

func (p *Pool) upsertCardLocked(card PoolCard) (PoolCard, error) {
	tx, err := p.sql.Begin()
	if err != nil {
		return PoolCard{}, err
	}
	defer func() { _ = tx.Rollback() }()

	now := p.stamp()
	likedAt := card.LikedAt
	if likedAt.IsZero() {
		likedAt = p.now().UTC()
	}
	result, err := tx.Exec(
		`INSERT INTO zmf_pool_cards (
			card_id, image_id, task_id, spec_json, prompt_compiled, negative_full,
			workflow_sha256, catalog_version, gene_id, display_name, status, pinned,
			liked_count, reuse_count, liked_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0, ?, ?)
		ON CONFLICT(image_id) DO NOTHING`,
		card.CardID, card.ImageID, card.TaskID, string(card.SpecJSON), card.PromptCompiled,
		card.NegativeFull, card.WorkflowSHA256, card.CatalogVersion,
		nullableText(card.GeneID), card.DisplayName, StatusActive,
		likedAt.UTC().Format(poolTimeLayout), now,
	)
	if err != nil {
		return PoolCard{}, fmt.Errorf("insert pool card: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return PoolCard{}, err
	}
	if affected == 0 {
		// Already pooled: a repeat like only bumps the counter.
		if _, err := tx.Exec(
			`UPDATE zmf_pool_cards SET liked_count = liked_count + 1 WHERE image_id = ?`,
			card.ImageID,
		); err != nil {
			return PoolCard{}, fmt.Errorf("bump liked_count: %w", err)
		}
	}
	if _, err := p.updateWeightTx(tx, card.CardID); err != nil {
		return PoolCard{}, err
	}
	stored, err := getCardTx(tx, card.CardID)
	if err != nil {
		return PoolCard{}, err
	}
	if err := tx.Commit(); err != nil {
		return PoolCard{}, err
	}
	return stored, nil
}

// Hide marks a card hidden. Hidden cards stay in the database and in the
// sidecar; they only drop out of the default list.
func (p *Pool) Hide(cardID string) error { return p.setStatus(cardID, StatusHidden) }

// Unhide restores a hidden card to the active list.
func (p *Pool) Unhide(cardID string) error { return p.setStatus(cardID, StatusActive) }

func (p *Pool) setStatus(cardID, status string) error {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return fmt.Errorf("%w: card_id 为空", ErrInvalidArgument)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	result, err := p.sql.Exec(`UPDATE zmf_pool_cards SET status = ? WHERE card_id = ?`, status, cardID)
	if err != nil {
		return fmt.Errorf("更新卡状态: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrCardNotFound
	}
	return nil
}

// Remove deletes one card and its weights row.
//
// It is the undo path of the review stage: a like that was never reused and
// never extracted must leave no row behind. The weights row goes first because
// the foreign key carries no ON DELETE CASCADE. A missing card is reported as
// ErrCardNotFound and nothing else is touched.
func (p *Pool) Remove(cardID string) error {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return fmt.Errorf("%w: card_id 为空", ErrInvalidArgument)
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	tx, err := p.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM zmf_pool_weights WHERE card_id = ?`, cardID); err != nil {
		return fmt.Errorf("删除权重: %w", err)
	}
	result, err := tx.Exec(`DELETE FROM zmf_pool_cards WHERE card_id = ?`, cardID)
	if err != nil {
		return fmt.Errorf("删除卡: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrCardNotFound
	}
	return tx.Commit()
}

// Pin pins or unpins a card and immediately recomputes its weights.
func (p *Pool) Pin(cardID string, pinned bool) (PoolWeight, error) {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return PoolWeight{}, fmt.Errorf("%w: card_id 为空", ErrInvalidArgument)
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	tx, err := p.sql.Begin()
	if err != nil {
		return PoolWeight{}, err
	}
	defer func() { _ = tx.Rollback() }()

	flag := 0
	if pinned {
		flag = 1
	}
	result, err := tx.Exec(`UPDATE zmf_pool_cards SET pinned = ? WHERE card_id = ?`, flag, cardID)
	if err != nil {
		return PoolWeight{}, fmt.Errorf("更新 pinned: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return PoolWeight{}, err
	}
	if affected == 0 {
		return PoolWeight{}, ErrCardNotFound
	}
	weight, err := p.updateWeightTx(tx, cardID)
	if err != nil {
		return PoolWeight{}, err
	}
	if err := tx.Commit(); err != nil {
		return PoolWeight{}, err
	}
	return weight, nil
}

// UpdateWeight recomputes one card's weights from the stored factors.
func (p *Pool) UpdateWeight(cardID string) (PoolWeight, error) {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return PoolWeight{}, fmt.Errorf("%w: card_id 为空", ErrInvalidArgument)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.updateWeightTx(p.sql, cardID)
}

func (p *Pool) updateWeightTx(q queryExecer, cardID string) (PoolWeight, error) {
	var pinned, likedCount int
	err := q.QueryRow(`SELECT pinned, liked_count FROM zmf_pool_cards WHERE card_id = ?`, cardID).
		Scan(&pinned, &likedCount)
	if errors.Is(err, sql.ErrNoRows) {
		return PoolWeight{}, ErrCardNotFound
	}
	if err != nil {
		return PoolWeight{}, fmt.Errorf("读取卡: %w", err)
	}

	weight := PoolWeight{
		CardID:              cardID,
		RatingScore:         WeightDefaultRating,
		FreshnessFactor:     WeightDefaultFreshness,
		CompatibilityFactor: WeightDefaultCompatibility,
	}
	err = q.QueryRow(
		`SELECT rating_score, freshness_factor, compatibility_factor
		 FROM zmf_pool_weights WHERE card_id = ?`, cardID,
	).Scan(&weight.RatingScore, &weight.FreshnessFactor, &weight.CompatibilityFactor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PoolWeight{}, fmt.Errorf("读取权重: %w", err)
	}

	weight.BaseWeight = BaseWeight(weight.RatingScore, likedCount, pinned == 1)
	weight.FinalWeight = weight.BaseWeight * weight.FreshnessFactor * weight.CompatibilityFactor
	weight.UpdatedAt = p.now().UTC()

	_, err = q.Exec(
		`INSERT INTO zmf_pool_weights (
			card_id, rating_score, base_weight, freshness_factor,
			compatibility_factor, final_weight, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(card_id) DO UPDATE SET
			rating_score = excluded.rating_score,
			base_weight = excluded.base_weight,
			freshness_factor = excluded.freshness_factor,
			compatibility_factor = excluded.compatibility_factor,
			final_weight = excluded.final_weight,
			updated_at = excluded.updated_at`,
		weight.CardID, weight.RatingScore, weight.BaseWeight, weight.FreshnessFactor,
		weight.CompatibilityFactor, weight.FinalWeight, weight.UpdatedAt.Format(poolTimeLayout),
	)
	if err != nil {
		return PoolWeight{}, fmt.Errorf("写权重: %w", err)
	}
	return weight, nil
}

// BaseWeight is the spec formula, with every coefficient kept in the constants
// block above. 首版未实测，待校准。
//
//	base = 1 + 0.35*(rating-3) + 0.12*ln(1+liked) + 0.5*pinned
//	base = clamp(base, 0.6, 2.5)
//
// A brand-new card (rating 3, liked 0, pinned 0) lands on exactly 1.0 because
// ln(1) is exactly 0 in float64.
func BaseWeight(rating float64, likedCount int, pinned bool) float64 {
	if likedCount < 0 {
		likedCount = 0
	}
	base := 1 + WeightRatingSlope*(rating-WeightDefaultRating) +
		WeightLikeLogSlope*math.Log(1+float64(likedCount))
	if pinned {
		base += WeightPinnedBonus
	}
	return clampWeight(base)
}

func clampWeight(value float64) float64 {
	if value < WeightBaseMin {
		return WeightBaseMin
	}
	if value > WeightBaseMax {
		return WeightBaseMax
	}
	return value
}

const selectCardColumns = `
	c.card_id, c.image_id, c.task_id, c.spec_json, c.prompt_compiled, c.negative_full,
	c.workflow_sha256, c.catalog_version, COALESCE(c.gene_id, ''), c.display_name,
	c.status, c.pinned, c.liked_count, c.reuse_count, c.liked_at, c.created_at,
	COALESCE(w.base_weight, 1.0), COALESCE(w.final_weight, 1.0)
FROM zmf_pool_cards c
LEFT JOIN zmf_pool_weights w ON w.card_id = c.card_id`

func scanCard(row interface{ Scan(dest ...any) error }) (PoolCard, error) {
	var card PoolCard
	var specJSON, likedAt, createdAt string
	err := row.Scan(
		&card.CardID, &card.ImageID, &card.TaskID, &specJSON, &card.PromptCompiled,
		&card.NegativeFull, &card.WorkflowSHA256, &card.CatalogVersion, &card.GeneID,
		&card.DisplayName, &card.Status, &card.Pinned, &card.LikedCount, &card.ReuseCount,
		&likedAt, &createdAt, &card.BaseWeight, &card.FinalWeight,
	)
	if err != nil {
		return PoolCard{}, err
	}
	card.Schema = SidecarSchema
	card.SpecJSON = json.RawMessage(specJSON)
	card.LikedAt = parsePoolTime(likedAt)
	card.CreatedAt = parsePoolTime(createdAt)
	return card, nil
}

// parsePoolTime returns the zero time on a malformed value: a bad timestamp
// only affects display, never card content.
func parsePoolTime(value string) time.Time {
	parsed, err := time.Parse(poolTimeLayout, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func getCardTx(q queryExecer, cardID string) (PoolCard, error) {
	card, err := scanCard(q.QueryRow(
		`SELECT `+selectCardColumns+` WHERE c.card_id = ?`, cardID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return PoolCard{}, ErrCardNotFound
	}
	if err != nil {
		return PoolCard{}, fmt.Errorf("读取卡: %w", err)
	}
	return card, nil
}

// Get returns one card by id.
func (p *Pool) Get(cardID string) (PoolCard, error) {
	return getCardTx(p.sql, strings.TrimSpace(cardID))
}

// Weight returns the current weights row of one card.
func (p *Pool) Weight(cardID string) (PoolWeight, error) {
	var weight PoolWeight
	var updatedAt string
	err := p.sql.QueryRow(
		`SELECT card_id, rating_score, base_weight, freshness_factor,
		        compatibility_factor, final_weight, updated_at
		 FROM zmf_pool_weights WHERE card_id = ?`, strings.TrimSpace(cardID),
	).Scan(&weight.CardID, &weight.RatingScore, &weight.BaseWeight,
		&weight.FreshnessFactor, &weight.CompatibilityFactor, &weight.FinalWeight, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PoolWeight{}, ErrCardNotFound
	}
	if err != nil {
		return PoolWeight{}, err
	}
	weight.UpdatedAt = parsePoolTime(updatedAt)
	return weight, nil
}

// ListActive returns the default pool: active cards only.
func (p *Pool) ListActive() ([]PoolCard, error) {
	return p.list(`WHERE c.status = 'active'`)
}

// ListAll returns active and hidden cards.
func (p *Pool) ListAll() ([]PoolCard, error) {
	return p.list("")
}

func (p *Pool) list(where string) ([]PoolCard, error) {
	rows, err := p.sql.Query(
		`SELECT ` + selectCardColumns + ` ` + where + `
		 ORDER BY c.created_at DESC, c.card_id`,
	)
	if err != nil {
		return nil, fmt.Errorf("列卡: %w", err)
	}
	defer rows.Close()

	cards := make([]PoolCard, 0, 8)
	for rows.Next() {
		card, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		cards = append(cards, card)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cards, nil
}

func nullableText(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

// ---------------------------------------------------------------------------
// HTTP surface
// ---------------------------------------------------------------------------

// PoolAPI is the P2 HTTP surface. Register it on the existing mux at P6.
type PoolAPI struct {
	Pool *Pool
	// RecoverDir is the default sidecar scan root. When empty, the recover
	// request body must carry dir.
	RecoverDir string
}

// Register mounts the seven P2 routes on mux.
func (a *PoolAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/zmf/pool/like", a.handleLike)
	mux.HandleFunc("POST /api/zmf/pool/hide", a.handleHide)
	mux.HandleFunc("POST /api/zmf/pool/unhide", a.handleUnhide)
	mux.HandleFunc("POST /api/zmf/pool/pin", a.handlePin)
	mux.HandleFunc("GET /api/zmf/pool/cards", a.handleCards)
	mux.HandleFunc("POST /api/zmf/pool/recover", a.handleRecover)
}

// Handler serves the P2 routes independently; tests use it directly.
func (a *PoolAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Register(mux)
	return mux
}

type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string { return e.Message }

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	status, code, message := http.StatusInternalServerError, "POOL_INTERNAL", "卡池内部错误"
	var structured *apiError
	switch {
	case errors.As(err, &structured):
		status, code, message = structured.Status, structured.Code, structured.Message
	case errors.Is(err, ErrNotHuman):
		status, code, message = http.StatusUnprocessableEntity, "pool_not_human", "只能由你本人收藏"
	case errors.Is(err, ErrCardNotFound):
		status, code, message = http.StatusNotFound, "pool_card_not_found", "找不到这张卡"
	case errors.Is(err, ErrInvalidArgument):
		status, code, message = http.StatusUnprocessableEntity, "INVALID_INPUT", err.Error()
	}
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, map[string]any{"error": message, "code": code})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "INVALID_JSON", Message: "请求 JSON 无效"}
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return &apiError{Status: http.StatusBadRequest, Code: "INVALID_JSON", Message: "请求只能包含一个 JSON 对象"}
	}
	return nil
}

type likeRequest struct {
	ImageID        string          `json:"image_id"`
	TaskID         string          `json:"task_id"`
	ReviewerType   string          `json:"reviewer_type"`
	ImagePath      string          `json:"image_path"`
	DisplayName    string          `json:"display_name"`
	SpecJSON       json.RawMessage `json:"spec_json"`
	PromptCompiled string          `json:"prompt_compiled"`
	NegativeFull   string          `json:"negative_full"`
	WorkflowSHA256 string          `json:"workflow_sha256"`
	CatalogVersion string          `json:"catalog_version"`
	GeneID         string          `json:"gene_id"`
}

// handleLike maps POST /api/zmf/pool/like. reviewer_type must be present and
// equal to "human": there is no default any more, so this route can never
// become a second implicit human write path. The only caller that supplies
// "human" on its own is the /api/zmf/review/judge handler.
func (a *PoolAPI) handleLike(w http.ResponseWriter, r *http.Request) {
	if a.Pool == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "POOL_NOT_CONFIGURED", Message: "卡池未配置"})
		return
	}
	var body likeRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	reviewer := strings.TrimSpace(body.ReviewerType)
	card, err := a.Pool.LikeCard(PoolCard{
		ImageID:        body.ImageID,
		TaskID:         body.TaskID,
		ImagePath:      body.ImagePath,
		DisplayName:    body.DisplayName,
		SpecJSON:       body.SpecJSON,
		PromptCompiled: body.PromptCompiled,
		NegativeFull:   body.NegativeFull,
		WorkflowSHA256: body.WorkflowSHA256,
		CatalogVersion: body.CatalogVersion,
		GeneID:         body.GeneID,
	}, reviewer)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"card": toCardView(card)})
}

type cardIDRequest struct {
	CardID string `json:"card_id"`
}

func (a *PoolAPI) handleHide(w http.ResponseWriter, r *http.Request) {
	a.handleStatus(w, r, a.Pool.Hide)
}

func (a *PoolAPI) handleUnhide(w http.ResponseWriter, r *http.Request) {
	a.handleStatus(w, r, a.Pool.Unhide)
}

func (a *PoolAPI) handleStatus(w http.ResponseWriter, r *http.Request, apply func(string) error) {
	if a.Pool == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "POOL_NOT_CONFIGURED", Message: "卡池未配置"})
		return
	}
	var body cardIDRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := apply(body.CardID); err != nil {
		writeError(w, err)
		return
	}
	card, err := a.Pool.Get(body.CardID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"card": toCardView(card)})
}

type pinRequest struct {
	CardID string `json:"card_id"`
	Pinned *bool  `json:"pinned"`
}

func (a *PoolAPI) handlePin(w http.ResponseWriter, r *http.Request) {
	if a.Pool == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "POOL_NOT_CONFIGURED", Message: "卡池未配置"})
		return
	}
	var body pinRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Pinned == nil {
		writeError(w, &apiError{Status: http.StatusUnprocessableEntity, Code: "INVALID_INPUT", Message: "pinned 不能为空"})
		return
	}
	weight, err := a.Pool.Pin(body.CardID, *body.Pinned)
	if err != nil {
		writeError(w, err)
		return
	}
	card, err := a.Pool.Get(body.CardID)
	if err != nil {
		writeError(w, err)
		return
	}
	view := toCardView(card)
	writeJSON(w, http.StatusOK, map[string]any{"card": view, "weight": weight})
}

type cardView struct {
	CardID      string    `json:"card_id"`
	ImageID     string    `json:"image_id"`
	TaskID      string    `json:"task_id"`
	DisplayName string    `json:"display_name"`
	Status      string    `json:"status"`
	Pinned      bool      `json:"pinned"`
	LikedCount  int       `json:"liked_count"`
	LikedAt     time.Time `json:"liked_at"`
	BaseWeight  float64   `json:"base_weight"`
	FinalWeight float64   `json:"final_weight"`
}

func toCardView(card PoolCard) cardView {
	return cardView{
		CardID:      card.CardID,
		ImageID:     card.ImageID,
		TaskID:      card.TaskID,
		DisplayName: card.DisplayName,
		Status:      card.Status,
		Pinned:      card.Pinned,
		LikedCount:  card.LikedCount,
		LikedAt:     card.LikedAt,
		BaseWeight:  card.BaseWeight,
		FinalWeight: card.FinalWeight,
	}
}

type cardsResponse struct {
	Cards   []cardView `json:"cards"`
	Count   int        `json:"count"`
	Warning string     `json:"warning,omitempty"`
}

// handleCards maps GET /api/zmf/pool/cards. Hidden cards are excluded unless
// include_hidden=true. Fewer than 5 active cards adds a warning field.
func (a *PoolAPI) handleCards(w http.ResponseWriter, r *http.Request) {
	if a.Pool == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "POOL_NOT_CONFIGURED", Message: "卡池未配置"})
		return
	}
	includeHidden := false
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("include_hidden"))) {
	case "", "false", "0":
	case "true", "1":
		includeHidden = true
	default:
		writeError(w, &apiError{Status: http.StatusBadRequest, Code: "INVALID_QUERY", Message: "include_hidden 只能是 true 或 false"})
		return
	}

	cards, err := a.Pool.ListActive()
	if err != nil {
		writeError(w, err)
		return
	}
	activeCount := len(cards)
	if includeHidden {
		cards, err = a.Pool.ListAll()
		if err != nil {
			writeError(w, err)
			return
		}
	}

	views := make([]cardView, 0, len(cards))
	for _, card := range cards {
		views = append(views, toCardView(card))
	}
	response := cardsResponse{Cards: views, Count: len(views)}
	if activeCount < MinActiveCards {
		response.Warning = WarningLessThan5
	}
	writeJSON(w, http.StatusOK, response)
}

type recoverRequest struct {
	Dir string `json:"dir"`
}

// handleRecover maps POST /api/zmf/pool/recover.
func (a *PoolAPI) handleRecover(w http.ResponseWriter, r *http.Request) {
	if a.Pool == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "POOL_NOT_CONFIGURED", Message: "卡池未配置"})
		return
	}
	var body recoverRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	dir := strings.TrimSpace(body.Dir)
	if dir == "" {
		dir = strings.TrimSpace(a.RecoverDir)
	}
	if dir == "" {
		writeError(w, &apiError{Status: http.StatusUnprocessableEntity, Code: "INVALID_INPUT", Message: "dir 不能为空"})
		return
	}
	restored, err := a.Pool.ScanAndRecover(dir)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"restored": restored, "dir": dir})
}
