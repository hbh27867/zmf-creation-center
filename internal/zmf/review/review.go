// Package review owns the P7-B 审图 session: an append-only verdict log, the
// viewed / like_rate definition fixed by the plan, and an undo path that
// compensates an event instead of deleting it.
//
// Two rules shape every function here:
//
//   - viewed counts images that received a valid verdict, and like_rate is
//     liked/(liked+rejected) with a null answer when the denominator is zero.
//     A skip counts as viewed but never enters the like_rate denominator.
//   - undo never deletes a row. It appends verdict='undo' pointing at the event
//     it compensates, and the statistics are recomputed from what is still
//     effective.
//
// The package talks to the pool and the extraction queue through ports, so the
// metrics and the undo rules can be tested without a card pool. The concrete
// adapters live in adapters.go.
package review

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Verdicts. The event table's CHECK constraint accepts exactly these four
// values; anything else must be rejected before it reaches SQL.
const (
	VerdictLike   = "like"
	VerdictReject = "reject"
	VerdictSkip   = "skip"
	VerdictUndo   = "undo"
)

// Session sources, fixed by zmf_review_sessions' CHECK constraint.
const (
	SourceHistory406 = "history_406"
	SourceBatch      = "batch"
)

// Errors. The handler layer maps them onto the plan's error table; no synonym
// code is invented for a condition that already has one.
var (
	ErrSessionNotFound = errors.New("review: 审图会话不存在")
	ErrSessionEnded    = errors.New("review: 审图会话已结束")
	ErrInvalidVerdict  = errors.New("review: 判定只能是 like、reject、skip")
	ErrNothingToUndo   = errors.New("review: 没有可以撤回的判定")
	ErrInvalidArgument = errors.New("review: 参数无效")
)

// reviewSchema is copied verbatim from the P7 construction order, section four.
// Both statements are idempotent, so opening an existing database is a no-op.
const reviewSchema = `
CREATE TABLE IF NOT EXISTS zmf_review_events (
  event_id INTEGER PRIMARY KEY,
  session_id TEXT NOT NULL,
  image_id TEXT NOT NULL,
  task_id TEXT,
  verdict TEXT NOT NULL CHECK(verdict IN ('like','reject','skip','undo')),
  undoes_event_id INTEGER REFERENCES zmf_review_events(event_id),
  created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS zmf_review_sessions (
  session_id TEXT PRIMARY KEY,
  source TEXT NOT NULL CHECK(source IN ('history_406','batch')),
  plan_id TEXT,
  started_at DATETIME NOT NULL,
  ended_at DATETIME
);
`

const reviewTimeLayout = time.RFC3339Nano

// CardState is the slice of one pool card the undo rules look at.
type CardState struct {
	Found      bool
	CardID     string
	Status     string
	ReuseCount int
	// HasGene is true when a gene card already exists for this image. Such a
	// card is never deleted by an undo: the extraction would lose its source.
	HasGene bool
}

// Cards is the P2 pool port used by Undo and Summary.
type Cards interface {
	State(imageID string) (CardState, error)
	ActiveCount() (int, error)
	Remove(imageID string) error
	Hide(imageID string) error
}

// ExtractResult is one RunBatch result, reduced to the four counts the session
// end reports.
type ExtractResult struct {
	Pending   int `json:"pending"`
	Extracted int `json:"extracted"`
	Reused    int `json:"reused"`
	Failed    int `json:"failed"`
}

// Extract is the P3.5 queue port used by EndSession.
type Extract interface {
	Enqueue(imageID string) error
	RunBatch() (ExtractResult, error)
}

// HumanLike is the P2 pool's human like. It is passed in by the
// /api/zmf/review/judge handler on every call, which keeps the literal
// reviewer_type='human' inside that one handler and nowhere else.
type HumanLike func(imageID, taskID string) error

// Config wires a Reviewer.
type Config struct {
	// DBPath is the SQLite file holding the two review tables. It is a
	// separate file from the pool so a rollback of this stage drops nothing.
	DBPath  string
	Cards   Cards
	Extract Extract
	// Now is injectable for deterministic tests; nil means time.Now.
	Now func() time.Time
}

// Reviewer owns the review tables. One process, one writer: writes are
// serialized so a judge and an undo cannot interleave.
type Reviewer struct {
	sql     *sql.DB
	cards   Cards
	extract Extract
	now     func() time.Time
	mu      sync.Mutex
}

// Open creates (if missing) and opens the review tables at cfg.DBPath.
func Open(cfg Config) (*Reviewer, error) {
	path := strings.TrimSpace(cfg.DBPath)
	if path == "" {
		return nil, fmt.Errorf("%w: 数据库路径为空", ErrInvalidArgument)
	}
	if cfg.Cards == nil {
		return nil, fmt.Errorf("%w: 未提供卡池端口", ErrInvalidArgument)
	}
	if cfg.Extract == nil {
		return nil, fmt.Errorf("%w: 未提供提取队列端口", ErrInvalidArgument)
	}
	db, err := sql.Open("sqlite", reviewDSN(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(reviewSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init review schema: %w", err)
	}
	clock := cfg.Now
	if clock == nil {
		clock = time.Now
	}
	return &Reviewer{sql: db, cards: cfg.Cards, extract: cfg.Extract, now: clock}, nil
}

// Close releases the database handle.
func (r *Reviewer) Close() error { return r.sql.Close() }

// reviewDSN mirrors internal/store: file: prefix, escaped path, and the
// connection-local pragmas carried on every pooled connection.
func reviewDSN(path string) string {
	escaped := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(filepath.ToSlash(path))
	return "file:" + escaped + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
}

func (r *Reviewer) stamp() string { return r.now().UTC().Format(reviewTimeLayout) }

// Session is one review session as returned by StartSession.
type Session struct {
	SessionID string    `json:"session_id"`
	Source    string    `json:"source"`
	PlanID    string    `json:"plan_id,omitempty"`
	StartedAt time.Time `json:"started_at"`
	Ended     bool      `json:"ended"`
}

// Summary is the viewed definition from the plan, verbatim.
//
//	liked    当前有效判定为喜欢的图片数
//	rejected 当前有效判定为不要的图片数
//	skipped  当前有效判定为跳过的图片数
//	viewed   liked + rejected + skipped
//	like_rate liked / (liked + rejected)，分母为 0 时为 null
type Summary struct {
	SessionID   string   `json:"session_id"`
	Viewed      int      `json:"viewed"`
	Liked       int      `json:"liked"`
	Rejected    int      `json:"rejected"`
	Skipped     int      `json:"skipped"`
	LikeRate    *float64 `json:"like_rate"`
	ActiveCards int      `json:"active_cards"`
	Ended       bool     `json:"ended"`
}

// JudgeRequest is one verdict coming from the review page.
type JudgeRequest struct {
	SessionID string
	ImageID   string
	TaskID    string
	Verdict   string
}

// Judgement is what Judge returns: the appended event plus the recomputed
// summary, so the page does not need a second round trip.
type Judgement struct {
	EventID   int64   `json:"event_id"`
	SessionID string  `json:"session_id"`
	ImageID   string  `json:"image_id"`
	Verdict   string  `json:"verdict"`
	Summary   Summary `json:"summary"`
}

// UndoResult is what Undo returns. CardAction is one of "removed", "hidden" or
// "none"; Note explains the card-pool decision in plain Chinese.
type UndoResult struct {
	SessionID     string  `json:"session_id"`
	UndoEventID   int64   `json:"undo_event_id"`
	UndoneEventID int64   `json:"undone_event_id"`
	ImageID       string  `json:"image_id"`
	Verdict       string  `json:"verdict"`
	CardAction    string  `json:"card_action"`
	Note          string  `json:"note"`
	Summary       Summary `json:"summary"`
}

// EndResult is what EndSession returns.
type EndResult struct {
	SessionID    string        `json:"session_id"`
	Queued       int           `json:"queued"`
	AlreadyEnded bool          `json:"already_ended"`
	Report       ExtractResult `json:"report"`
	Summary      Summary       `json:"summary"`
}

// StartSession opens a session. source must be history_406 or batch.
func (r *Reviewer) StartSession(source, planID string) (Session, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	if source != SourceHistory406 && source != SourceBatch {
		return Session{}, fmt.Errorf("%w: source 只能是 %s 或 %s", ErrInvalidArgument, SourceHistory406, SourceBatch)
	}
	sessionID, err := newSessionID()
	if err != nil {
		return Session{}, err
	}
	started := r.now().UTC()
	planID = strings.TrimSpace(planID)

	r.mu.Lock()
	_, err = r.sql.Exec(
		`INSERT INTO zmf_review_sessions (session_id, source, plan_id, started_at, ended_at)
		 VALUES (?, ?, ?, ?, NULL)`,
		sessionID, source, nullableText(planID), started.Format(reviewTimeLayout),
	)
	r.mu.Unlock()
	if err != nil {
		return Session{}, fmt.Errorf("start review session: %w", err)
	}
	return Session{SessionID: sessionID, Source: source, PlanID: planID, StartedAt: started}, nil
}

// Judge appends one verdict. A like is written to the P2 pool first, through
// the human-like port handed in by the handler, and only then recorded: the
// pool is the real side effect, so it must not be lost if the event insert
// fails. A failed event insert is reported, not swallowed.
func (r *Reviewer) Judge(req JudgeRequest, like HumanLike) (Judgement, error) {
	sessionID := strings.TrimSpace(req.SessionID)
	imageID := strings.TrimSpace(req.ImageID)
	taskID := strings.TrimSpace(req.TaskID)
	verdict := strings.ToLower(strings.TrimSpace(req.Verdict))

	switch verdict {
	case VerdictLike, VerdictReject, VerdictSkip:
	default:
		return Judgement{}, fmt.Errorf("%w: %q", ErrInvalidVerdict, req.Verdict)
	}
	if imageID == "" {
		return Judgement{}, fmt.Errorf("%w: image_id 不能为空", ErrInvalidArgument)
	}
	session, err := r.session(sessionID)
	if err != nil {
		return Judgement{}, err
	}
	if session.Ended {
		return Judgement{}, ErrSessionEnded
	}
	if verdict == VerdictLike {
		if like == nil {
			return Judgement{}, fmt.Errorf("%w: 未注入喜欢写入端口", ErrInvalidArgument)
		}
		if taskID == "" {
			return Judgement{}, fmt.Errorf("%w: 喜欢需要 task_id", ErrInvalidArgument)
		}
		if err := like(imageID, taskID); err != nil {
			return Judgement{}, err
		}
	}

	r.mu.Lock()
	result, err := r.sql.Exec(
		`INSERT INTO zmf_review_events (session_id, image_id, task_id, verdict, undoes_event_id, created_at)
		 VALUES (?, ?, ?, ?, NULL, ?)`,
		sessionID, imageID, nullableText(taskID), verdict, r.stamp(),
	)
	r.mu.Unlock()
	if err != nil {
		return Judgement{}, fmt.Errorf("append review event: %w", err)
	}
	eventID, err := result.LastInsertId()
	if err != nil {
		return Judgement{}, err
	}
	summary, err := r.Summary(sessionID)
	if err != nil {
		return Judgement{}, err
	}
	return Judgement{
		EventID:   eventID,
		SessionID: sessionID,
		ImageID:   imageID,
		Verdict:   verdict,
		Summary:   summary,
	}, nil
}

// Undo compensates the latest still-effective verdict of the session.
//
// The compensating event is appended first: the log is the source of truth for
// the statistics, and a failure while touching the pool must not leave the
// verdict counted as valid. The event row is never deleted.
func (r *Reviewer) Undo(sessionID string) (UndoResult, error) {
	sessionID = strings.TrimSpace(sessionID)
	if _, err := r.session(sessionID); err != nil {
		return UndoResult{}, err
	}
	events, err := r.events(sessionID)
	if err != nil {
		return UndoResult{}, err
	}
	target, ok := lastEffective(events)
	if !ok {
		return UndoResult{}, ErrNothingToUndo
	}

	r.mu.Lock()
	result, err := r.sql.Exec(
		`INSERT INTO zmf_review_events (session_id, image_id, task_id, verdict, undoes_event_id, created_at)
		 VALUES (?, ?, ?, 'undo', ?, ?)`,
		sessionID, target.ImageID, nullableText(target.TaskID), target.EventID, r.stamp(),
	)
	r.mu.Unlock()
	if err != nil {
		return UndoResult{}, fmt.Errorf("append undo event: %w", err)
	}
	undoEventID, err := result.LastInsertId()
	if err != nil {
		return UndoResult{}, err
	}

	out := UndoResult{
		SessionID:     sessionID,
		UndoEventID:   undoEventID,
		UndoneEventID: target.EventID,
		ImageID:       target.ImageID,
		Verdict:       target.Verdict,
		CardAction:    "none",
	}
	if target.Verdict == VerdictLike {
		action, note, err := r.compensateLike(target.ImageID)
		if err != nil {
			return out, err
		}
		out.CardAction, out.Note = action, note
	}
	out.Summary, err = r.Summary(sessionID)
	if err != nil {
		return out, err
	}
	return out, nil
}

// compensateLike applies the plan's card-pool table for an undone like.
//
//	fresh (reuse_count=0 and no gene card) -> delete card row, weights row and sidecar
//	reused or extracted                    -> status=hidden, nothing is deleted
func (r *Reviewer) compensateLike(imageID string) (string, string, error) {
	state, err := r.cards.State(imageID)
	if err != nil {
		return "none", "", err
	}
	switch {
	case !state.Found:
		return "none", "卡已经不在了，只回退了判定", nil
	case state.ReuseCount == 0 && !state.HasGene:
		if err := r.cards.Remove(imageID); err != nil {
			return "none", "", err
		}
		return "removed", "这张卡还没被复用、也没提取基因卡，已连同权重和同名 sidecar 一起删除", nil
	default:
		if err := r.cards.Hide(imageID); err != nil {
			return "none", "", err
		}
		return "hidden", "这张卡已被复用或已提取基因卡，只改为隐藏，不删除", nil
	}
}

// EndSession enqueues every still-effective like of the session into the P3.5
// extraction queue and runs one batch. The spec path is local: no cloud call
// and no image upload happens here.
func (r *Reviewer) EndSession(sessionID string) (EndResult, error) {
	sessionID = strings.TrimSpace(sessionID)
	session, err := r.session(sessionID)
	if err != nil {
		return EndResult{}, err
	}
	events, err := r.events(sessionID)
	if err != nil {
		return EndResult{}, err
	}
	liked := likedImages(effective(events))

	out := EndResult{SessionID: sessionID, AlreadyEnded: session.Ended}
	for _, imageID := range liked {
		if err := r.extract.Enqueue(imageID); err != nil {
			return out, err
		}
	}
	out.Queued = len(liked)
	report, err := r.extract.RunBatch()
	if err != nil {
		return out, err
	}
	out.Report = report

	if !session.Ended {
		r.mu.Lock()
		_, err = r.sql.Exec(
			`UPDATE zmf_review_sessions SET ended_at = ? WHERE session_id = ? AND ended_at IS NULL`,
			r.stamp(), sessionID,
		)
		r.mu.Unlock()
		if err != nil {
			return out, fmt.Errorf("end review session: %w", err)
		}
	}
	out.Summary, err = r.Summary(sessionID)
	if err != nil {
		return out, err
	}
	return out, nil
}

// Summary recomputes the session's statistics from the events that are still
// effective, plus the current number of active pool cards.
func (r *Reviewer) Summary(sessionID string) (Summary, error) {
	sessionID = strings.TrimSpace(sessionID)
	session, err := r.session(sessionID)
	if err != nil {
		return Summary{}, err
	}
	events, err := r.events(sessionID)
	if err != nil {
		return Summary{}, err
	}
	out := statsOf(effective(events))
	out.SessionID = sessionID
	out.Ended = session.Ended
	active, err := r.cards.ActiveCount()
	if err != nil {
		return Summary{}, err
	}
	out.ActiveCards = active
	return out, nil
}

// ---------------------------------------------------------------------------
// storage
// ---------------------------------------------------------------------------

// eventRow is one row of zmf_review_events.
type eventRow struct {
	EventID   int64
	SessionID string
	ImageID   string
	TaskID    string
	Verdict   string
	Undoes    int64
}

func (r *Reviewer) session(sessionID string) (Session, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return Session{}, fmt.Errorf("%w: session_id 不能为空", ErrInvalidArgument)
	}
	var (
		source    string
		planID    string
		startedAt string
		endedAt   sql.NullString
	)
	err := r.sql.QueryRow(
		`SELECT source, COALESCE(plan_id, ''), started_at, ended_at
		   FROM zmf_review_sessions WHERE session_id = ?`, sessionID,
	).Scan(&source, &planID, &startedAt, &endedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("读取审图会话: %w", err)
	}
	session := Session{
		SessionID: sessionID,
		Source:    source,
		PlanID:    planID,
		StartedAt: parseTime(startedAt),
		Ended:     endedAt.Valid && strings.TrimSpace(endedAt.String) != "",
	}
	return session, nil
}

func (r *Reviewer) events(sessionID string) ([]eventRow, error) {
	rows, err := r.sql.Query(
		`SELECT event_id, session_id, image_id, COALESCE(task_id, ''), verdict,
		        COALESCE(undoes_event_id, 0)
		   FROM zmf_review_events
		  WHERE session_id = ?
		  ORDER BY event_id ASC`, sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("读取审图事件: %w", err)
	}
	defer rows.Close()
	out := make([]eventRow, 0, 16)
	for rows.Next() {
		var row eventRow
		if err := rows.Scan(&row.EventID, &row.SessionID, &row.ImageID, &row.TaskID, &row.Verdict, &row.Undoes); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// metrics
// ---------------------------------------------------------------------------

// effective keeps the latest still-valid verdict per image.
//
// An undo event disables the event it points at. A later verdict on the same
// image replaces the earlier one, so re-judging an image never double counts:
// the image contributes exactly once to viewed.
func effective(events []eventRow) map[string]eventRow {
	undone := make(map[int64]struct{}, len(events))
	for _, row := range events {
		if row.Verdict == VerdictUndo && row.Undoes != 0 {
			undone[row.Undoes] = struct{}{}
		}
	}
	latest := make(map[string]eventRow, len(events))
	for _, row := range events {
		if row.Verdict == VerdictUndo {
			continue
		}
		if _, ok := undone[row.EventID]; ok {
			continue
		}
		latest[row.ImageID] = row
	}
	return latest
}

// lastEffective is the event the next undo compensates: the newest non-undo
// event that no undo event points at yet.
func lastEffective(events []eventRow) (eventRow, bool) {
	undone := make(map[int64]struct{}, len(events))
	for _, row := range events {
		if row.Verdict == VerdictUndo && row.Undoes != 0 {
			undone[row.Undoes] = struct{}{}
		}
	}
	for i := len(events) - 1; i >= 0; i-- {
		row := events[i]
		if row.Verdict == VerdictUndo {
			continue
		}
		if _, ok := undone[row.EventID]; ok {
			continue
		}
		return row, true
	}
	return eventRow{}, false
}

// statsOf turns the effective verdicts into the plan's five numbers.
func statsOf(latest map[string]eventRow) Summary {
	var out Summary
	for _, row := range latest {
		switch row.Verdict {
		case VerdictLike:
			out.Liked++
		case VerdictReject:
			out.Rejected++
		case VerdictSkip:
			out.Skipped++
		}
	}
	out.Viewed = out.Liked + out.Rejected + out.Skipped
	if denominator := out.Liked + out.Rejected; denominator > 0 {
		rate := float64(out.Liked) / float64(denominator)
		out.LikeRate = &rate
	}
	return out
}

// likedImages lists the effective likes in a stable order, so one session end
// always enqueues in the same sequence.
func likedImages(latest map[string]eventRow) []string {
	out := make([]string, 0, len(latest))
	for imageID, row := range latest {
		if row.Verdict == VerdictLike {
			out = append(out, imageID)
		}
	}
	sortStrings(out)
	return out
}

// sortStrings is a tiny insertion sort: the lists here are at most a few dozen
// entries and keeping the dependency surface at zero matters more than speed.
func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newSessionID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成审图会话号: %w", err)
	}
	return "rev-" + hex.EncodeToString(buf), nil
}

func nullableText(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func parseTime(value string) time.Time {
	parsed, err := time.Parse(reviewTimeLayout, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
