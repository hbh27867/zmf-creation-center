package director

// P3 AI director plan layer.
//
// One batch = one cloud call. The cloud only returns a structured director
// plan (a jobs array); it never returns prompt / cfg / steps / negative. Those
// fields are not even present in the wire struct, so encoding/json drops them
// before they can reach the database.
//
// The request sent to the cloud is a compressed candidate summary built from
// CardBrief, which carries exactly the whitelisted fields. No image path, no
// gene card, no workflow JSON and no SQLite row can ever be included because
// none of those fields exist on the type that is marshalled.
//
// DirectorAPI is mounted by the integrator on the authenticated mux at P6. It
// does not modify internal/server and can be served alone in tests.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	// MaxSeedPerJob / MinSeedPerJob bound seed_count.
	MaxSeedPerJob = 4
	MinSeedPerJob = 1
	// DefaultSeedCount is used when the cloud sends 0 or a negative count.
	DefaultSeedCount = 2
	// MaxBatchImages is the hard cap of one batch (jobs x seed_count).
	MaxBatchImages = 406
	// MaxRewriteAttempts is how many times a batch is rewritten to remove
	// added elements before the offending jobs are cancelled.
	MaxRewriteAttempts = 2

	// JobPending / JobCompiled / JobCancelled mirror the status CHECK.
	JobPending   = "pending"
	JobCompiled  = "compiled"
	JobCancelled = "cancelled"

	// ApprovedByHuman is the only value approved_by may hold.
	ApprovedByHuman = "human"

	// TimeLayout is the storage format for DATETIME columns.
	TimeLayout = time.RFC3339Nano
)

// Director errors. director_invalid_source (422), director_added_rejected (422),
// plan_frozen (409) and plan_not_approved (409/422) come from the spec table.
var (
	ErrInvalidSource   = errors.New("director: 来源卡不在活跃卡池")
	ErrPlanNotFound    = errors.New("director: 计划不存在")
	ErrJobNotFound     = errors.New("director: 题目不存在")
	ErrPlanFrozen      = errors.New("director: 计划已冻结")
	ErrPlanNotApproved = errors.New("director: 计划未通过人工审核")
	ErrInvalidInput    = errors.New("director: 参数无效")
	ErrCardNotFound    = errors.New("director: 卡不存在")
)

// directorSchema is the spec DDL, verbatim, and idempotent.
const directorSchema = `
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS zmf_director_plans (
  plan_id TEXT PRIMARY KEY,
  batch_date TEXT NOT NULL,
  world_id TEXT NOT NULL,
  total_jobs INTEGER NOT NULL,
  plan_json TEXT NOT NULL,
  plan_sha256 TEXT NOT NULL,
  cloud_model TEXT NOT NULL,
  created_at DATETIME NOT NULL,
  approved_at DATETIME,
  approved_by TEXT CHECK(approved_by = 'human')
);

CREATE TABLE IF NOT EXISTS zmf_director_jobs (
  job_id TEXT PRIMARY KEY,
  plan_id TEXT NOT NULL REFERENCES zmf_director_plans(plan_id),
  title TEXT NOT NULL,
  anchor_card_id TEXT,
  subject_source TEXT,
  costume_source TEXT,
  background_source TEXT,
  composition_source TEXT,
  locked_layers TEXT NOT NULL DEFAULT '[]',
  action TEXT NOT NULL,
  allowed_env TEXT NOT NULL DEFAULT '[]',
  added TEXT NOT NULL DEFAULT '[]',
  story_short TEXT,
  seed_count INTEGER NOT NULL DEFAULT 2,
  status TEXT NOT NULL DEFAULT 'pending'
    CHECK(status IN ('pending','compiled','cancelled')),
  created_at DATETIME NOT NULL
);
`

// CardBrief is the only view P3 has of a pooled card. It holds exactly the
// whitelisted summary fields: card_id, Chinese short name, role, primary colour,
// shot size, pose, background type, light family, score and last-used time.
type CardBrief struct {
	CardID         string
	ShortName      string
	Role           string
	PrimaryColor   string
	Shot           string
	Pose           string
	BackgroundType string
	LightFamily    string
	Score          float64
	LastUsedAt     time.Time
}

// CardLookup is the only coupling to the P2 pool. P6 injects a real adapter;
// tests inject a fake. Defining it here means P3 never imports pool or gene.
type CardLookup interface {
	ActiveCard(id string) (CardBrief, error)
	ActiveCards() ([]CardBrief, error)
}

// CandidateSummary is the cloud-facing form of a CardBrief. Every field is on
// the spec whitelist; nothing else is marshalled.
type CandidateSummary struct {
	CardID         string  `json:"card_id"`
	ShortName      string  `json:"short_name"`
	Role           string  `json:"role"`
	PrimaryColor   string  `json:"primary_color"`
	Shot           string  `json:"shot"`
	Pose           string  `json:"pose"`
	BackgroundType string  `json:"background_type"`
	LightFamily    string  `json:"light_family"`
	Score          float64 `json:"score"`
	LastUsedAt     string  `json:"last_used_at,omitempty"`
}

// PlanRequest is the entire user message sent to the cloud: world name,
// candidate summaries, history titles, allowed / forbidden elements and the
// current aspect ratio.
type PlanRequest struct {
	World             string             `json:"world"`
	Count             int                `json:"count"`
	Aspect            string             `json:"aspect,omitempty"`
	AllowedElements   []string           `json:"allowed_elements,omitempty"`
	ForbiddenElements []string           `json:"forbidden_elements,omitempty"`
	History           []string           `json:"history,omitempty"`
	Candidates        []CandidateSummary `json:"candidates"`
}

// Settings carries the non-card parts of the request. It is injected so no
// world text is hard-coded in this package.
type Settings struct {
	Aspect            string
	AllowedElements   []string
	ForbiddenElements []string
	History           []string
}

// Job is one validated director job.
type Job struct {
	JobID             string
	PlanID            string
	Title             string
	AnchorCardID      string
	SubjectSource     string
	CostumeSource     string
	BackgroundSource  string
	CompositionSource string
	LockedLayers      []string
	Action            string
	AllowedEnv        []string
	Added             []string
	StoryShort        string
	SeedCount         int
	Status            string
	CreatedAt         time.Time
}

// Plan is one director batch.
type Plan struct {
	PlanID     string
	BatchDate  string
	WorldID    string
	TotalJobs  int
	PlanJSON   []byte
	PlanSHA256 string
	CloudModel string
	CreatedAt  time.Time
	ApprovedAt time.Time
	ApprovedBy string
	Jobs       []Job
}

// cloudJob is the wire shape the model must return. prompt / cfg / steps /
// negative are deliberately absent, so json.Unmarshal discards them.
type cloudJob struct {
	Title             string   `json:"title"`
	AnchorCardID      string   `json:"anchor_card_id"`
	SubjectSource     string   `json:"subject_source"`
	CostumeSource     string   `json:"costume_source"`
	BackgroundSource  string   `json:"background_source"`
	CompositionSource string   `json:"composition_source"`
	LockedLayers      []string `json:"locked_layers"`
	Action            string   `json:"action"`
	AllowedEnv        []string `json:"allowed_env"`
	Added             []string `json:"added"`
	StoryShort        string   `json:"story_short"`
	SeedCount         int      `json:"seed_count"`
}

// jobRecord is the storage / frozen-snapshot shape. It also has no prompt /
// cfg / steps / negative.
type jobRecord struct {
	JobID             string   `json:"job_id"`
	Title             string   `json:"title"`
	AnchorCardID      string   `json:"anchor_card_id,omitempty"`
	SubjectSource     string   `json:"subject_source,omitempty"`
	CostumeSource     string   `json:"costume_source,omitempty"`
	BackgroundSource  string   `json:"background_source,omitempty"`
	CompositionSource string   `json:"composition_source,omitempty"`
	LockedLayers      []string `json:"locked_layers"`
	Action            string   `json:"action"`
	AllowedEnv        []string `json:"allowed_env"`
	Added             []string `json:"added"`
	StoryShort        string   `json:"story_short,omitempty"`
	SeedCount         int      `json:"seed_count"`
	Status            string   `json:"status"`
	CreatedAt         string   `json:"created_at"`
}

// planPayload is the canonical plan_json written to the DB and the snapshot.
type planPayload struct {
	PlanID    string      `json:"plan_id"`
	BatchDate string      `json:"batch_date"`
	WorldID   string      `json:"world_id"`
	Jobs      []jobRecord `json:"jobs"`
}

const directorSystemPrompt = `你是 ZMF 夜跑批次的导演。只输出一个 JSON 对象，格式为 {"jobs":[...]}，不要输出解释、Markdown 代码块或多余字段。
每个 job 只允许以下字段：title, anchor_card_id, subject_source, costume_source, background_source, composition_source, locked_layers, action, allowed_env, added, story_short, seed_count。
严禁输出 prompt、cfg、steps、negative、workflow 等生成参数，这些由本地编译器负责。
anchor_card_id 与所有 *_source 必须是候选卡里出现过的 card_id；added 必须是空数组，不得添加候选卡之外的元素；seed_count 取 1 到 4。`

const directorRewritePrompt = `上一版导演计划里有题目在 added 字段自行添加了候选卡之外的元素，违反防加戏规则。请重写这些题目：added 必须为空数组，其余字段保持不变或更保守。
只输出 {"jobs":[...]}，不要输出解释或代码块。`

// Service owns the two director tables and the cloud client.
type Service struct {
	db       *sql.DB
	client   *Client
	cards    CardLookup
	settings Settings
	dataDir  string
	now      func() time.Time
	mu       sync.Mutex
	// clientProvider resolves the cloud client per request when no client was
	// injected. It is how the settings page's configuration reaches the plan
	// path without a restart (P8 任务五).
	clientProvider func() (*Client, error)
}

// ServiceConfig is fully injectable so tests never touch a real cloud.
type ServiceConfig struct {
	DBPath   string
	DataDir  string
	Client   *Client
	Cards    CardLookup
	Settings Settings
	Now      func() time.Time
	// ClientProvider is consulted when Client is nil.
	ClientProvider func() (*Client, error)
}

// ErrCloudConfigMissing means the cloud configuration is incomplete, so no
// planning request may be sent.
var ErrCloudConfigMissing = errors.New("director: 尚未配置 AI 服务")

// cloudClient resolves the client for one request: the injected client wins,
// otherwise the provider is asked.
func (s *Service) cloudClient() (*Client, error) {
	if s.client != nil {
		return s.client, nil
	}
	if s.clientProvider == nil {
		return nil, ErrCloudConfigMissing
	}
	client, err := s.clientProvider()
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, ErrCloudConfigMissing
	}
	return client, nil
}

// cloudClientChat resolves the client and sends one chat turn.
func (s *Service) cloudClientChat(ctx context.Context, system, user string) (string, error) {
	client, err := s.cloudClient()
	if err != nil {
		return "", err
	}
	return client.Chat(ctx, system, user)
}

// NewService opens (creating if needed) the director tables.
func NewService(cfg ServiceConfig) (*Service, error) {
	if strings.TrimSpace(cfg.DBPath) == "" {
		return nil, fmt.Errorf("%w: 数据库路径为空", ErrInvalidInput)
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		return nil, fmt.Errorf("%w: 快照根目录为空", ErrInvalidInput)
	}
	if cfg.Client == nil && cfg.ClientProvider == nil {
		return nil, fmt.Errorf("%w: 云端客户端为空", ErrInvalidInput)
	}
	if cfg.Cards == nil {
		return nil, fmt.Errorf("%w: 卡池来源为空", ErrInvalidInput)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	db, err := sql.Open("sqlite", directorDSN(cfg.DBPath))
	if err != nil {
		return nil, fmt.Errorf("director: 打开数据库失败: %w", err)
	}
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(directorSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("director: 初始化表结构失败: %w", err)
	}
	return &Service{
		db:             db,
		client:         cfg.Client,
		cards:          cfg.Cards,
		settings:       cfg.Settings,
		dataDir:        cfg.DataDir,
		now:            now,
		clientProvider: cfg.ClientProvider,
	}, nil
}

// Close releases the database handle.
func (s *Service) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func directorDSN(path string) string {
	escaped := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(filepath.ToSlash(path))
	return "file:" + escaped + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
}

// BuildRequest compresses the local candidate pool into the whitelisted
// summary. It never reads an image path or a gene card.
func (s *Service) BuildRequest(worldID string, count int) (PlanRequest, error) {
	if count < 1 {
		count = 1
	}
	cards, err := s.cards.ActiveCards()
	if err != nil {
		return PlanRequest{}, fmt.Errorf("director: 读取候选卡失败: %w", err)
	}
	summaries := make([]CandidateSummary, 0, len(cards))
	for _, card := range cards {
		summary := CandidateSummary{
			CardID:         strings.TrimSpace(card.CardID),
			ShortName:      card.ShortName,
			Role:           card.Role,
			PrimaryColor:   card.PrimaryColor,
			Shot:           card.Shot,
			Pose:           card.Pose,
			BackgroundType: card.BackgroundType,
			LightFamily:    card.LightFamily,
			Score:          card.Score,
		}
		if !card.LastUsedAt.IsZero() {
			summary.LastUsedAt = card.LastUsedAt.UTC().Format(time.RFC3339)
		}
		summaries = append(summaries, summary)
	}
	return PlanRequest{
		World:             strings.TrimSpace(worldID),
		Count:             count,
		Aspect:            s.settings.Aspect,
		AllowedElements:   append([]string(nil), s.settings.AllowedElements...),
		ForbiddenElements: append([]string(nil), s.settings.ForbiddenElements...),
		History:           append([]string(nil), s.settings.History...),
		Candidates:        summaries,
	}, nil
}

// ParseResponse turns the assistant message into validated-shape jobs. Unknown
// keys (prompt, cfg, steps, negative, ...) are ignored by encoding/json.
func ParseResponse(content string) ([]Job, error) {
	var payload struct {
		Jobs []cloudJob `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(stripCodeFence(content)), &payload); err != nil {
		return nil, fmt.Errorf("director: 解析导演计划失败: %w", err)
	}
	jobs := make([]Job, 0, len(payload.Jobs))
	for _, cj := range payload.Jobs {
		jobs = append(jobs, Job{
			Title:             strings.TrimSpace(cj.Title),
			AnchorCardID:      strings.TrimSpace(cj.AnchorCardID),
			SubjectSource:     strings.TrimSpace(cj.SubjectSource),
			CostumeSource:     strings.TrimSpace(cj.CostumeSource),
			BackgroundSource:  strings.TrimSpace(cj.BackgroundSource),
			CompositionSource: strings.TrimSpace(cj.CompositionSource),
			LockedLayers:      nonNilStrings(cj.LockedLayers),
			Action:            strings.TrimSpace(cj.Action),
			AllowedEnv:        nonNilStrings(cj.AllowedEnv),
			Added:             nonNilStrings(cj.Added),
			StoryShort:        strings.TrimSpace(cj.StoryShort),
			SeedCount:         cj.SeedCount,
		})
	}
	return jobs, nil
}

// Plan is the whole batch: one cloud call, local anti-embellish validation,
// optional rewrites, then persistence.
func (s *Service) Plan(ctx context.Context, worldID string, count int) (Plan, error) {
	client, err := s.cloudClient()
	if err != nil {
		return Plan{}, err
	}
	request, err := s.BuildRequest(worldID, count)
	if err != nil {
		return Plan{}, err
	}
	userMessage, err := json.Marshal(request)
	if err != nil {
		return Plan{}, fmt.Errorf("director: 编码规划请求失败: %w", err)
	}
	content, err := client.Chat(ctx, directorSystemPrompt, string(userMessage))
	if err != nil {
		return Plan{}, err
	}
	jobs, err := ParseResponse(content)
	if err != nil {
		return Plan{}, err
	}
	if len(jobs) == 0 {
		return Plan{}, fmt.Errorf("%w: 云端未返回任何题目", ErrCloudFailed)
	}
	jobs, err = s.normalizeJobs(jobs)
	if err != nil {
		return Plan{}, err
	}
	jobs, err = s.resolveAdded(ctx, request, jobs)
	if err != nil {
		return Plan{}, err
	}
	return s.persistPlan(worldID, jobs, client.Model())
}

// persistPlan writes one plan and its jobs in a single transaction.
func (s *Service) persistPlan(worldID string, jobs []Job, model string) (Plan, error) {
	now := s.now().UTC()
	planID := newPlanID()
	batchDate := now.Format("2006-01-02")
	createdAt := now.Format(TimeLayout)
	for i := range jobs {
		jobs[i].PlanID = planID
		if strings.TrimSpace(jobs[i].JobID) == "" {
			jobs[i].JobID = fmt.Sprintf("%s-job-%03d", planID, i+1)
		}
		if jobs[i].Status == "" {
			jobs[i].Status = JobPending
		}
		jobs[i].CreatedAt = now
	}
	planJSON, planSHA, err := encodePlan(planID, batchDate, strings.TrimSpace(worldID), jobs)
	if err != nil {
		return Plan{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Plan{}, fmt.Errorf("director: 开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`INSERT INTO zmf_director_plans
		(plan_id, batch_date, world_id, total_jobs, plan_json, plan_sha256,
		 cloud_model, created_at, approved_at, approved_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL)`,
		planID, batchDate, strings.TrimSpace(worldID), len(jobs),
		string(planJSON), planSHA, model, createdAt); err != nil {
		return Plan{}, fmt.Errorf("director: 写入计划失败: %w", err)
	}
	for _, job := range jobs {
		if _, err := tx.Exec(`INSERT INTO zmf_director_jobs
			(job_id, plan_id, title, anchor_card_id, subject_source, costume_source,
			 background_source, composition_source, locked_layers, action,
			 allowed_env, added, story_short, seed_count, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			job.JobID, planID, job.Title, job.AnchorCardID, job.SubjectSource,
			job.CostumeSource, job.BackgroundSource, job.CompositionSource,
			mustJSON(job.LockedLayers), job.Action, mustJSON(job.AllowedEnv),
			mustJSON(job.Added), job.StoryShort, job.SeedCount, job.Status, createdAt); err != nil {
			return Plan{}, fmt.Errorf("director: 写入题目失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Plan{}, fmt.Errorf("director: 提交计划失败: %w", err)
	}
	return Plan{
		PlanID:     planID,
		BatchDate:  batchDate,
		WorldID:    strings.TrimSpace(worldID),
		TotalJobs:  len(jobs),
		PlanJSON:   planJSON,
		PlanSHA256: planSHA,
		CloudModel: model,
		CreatedAt:  now,
		Jobs:       jobs,
	}, nil
}

// GetPlan returns one plan and its current jobs.
func (s *Service) GetPlan(planID string) (Plan, error) {
	plan, err := loadPlanRow(s.db, planID)
	if err != nil {
		return Plan{}, err
	}
	jobs, err := loadJobs(s.db, plan.PlanID)
	if err != nil {
		return Plan{}, err
	}
	plan.Jobs = jobs
	return plan, nil
}

// GetJob returns one job by id.
func (s *Service) GetJob(jobID string) (Job, error) {
	job, err := scanJob(s.db.QueryRow(selectJobColumns+` WHERE job_id = ?`, strings.TrimSpace(jobID)))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrJobNotFound
	}
	if err != nil {
		return Job{}, fmt.Errorf("director: 读取题目失败: %w", err)
	}
	return job, nil
}

const selectJobColumns = `SELECT job_id, plan_id, title, anchor_card_id,
	subject_source, costume_source, background_source, composition_source,
	locked_layers, action, allowed_env, added, story_short, seed_count, status,
	created_at FROM zmf_director_jobs`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJob(row rowScanner) (Job, error) {
	var job Job
	var lockedLayers, allowedEnv, added, createdAt string
	if err := row.Scan(&job.JobID, &job.PlanID, &job.Title, &job.AnchorCardID,
		&job.SubjectSource, &job.CostumeSource, &job.BackgroundSource,
		&job.CompositionSource, &lockedLayers, &job.Action, &allowedEnv,
		&added, &job.StoryShort, &job.SeedCount, &job.Status, &createdAt); err != nil {
		return Job{}, err
	}
	job.LockedLayers = parseStringArray(lockedLayers)
	job.AllowedEnv = parseStringArray(allowedEnv)
	job.Added = parseStringArray(added)
	job.CreatedAt = parseTime(createdAt)
	return job, nil
}

func loadPlanRow(db *sql.DB, planID string) (Plan, error) {
	var plan Plan
	var planJSON, createdAt string
	var approvedAt, approvedBy sql.NullString
	err := db.QueryRow(`SELECT plan_id, batch_date, world_id, total_jobs,
		plan_json, plan_sha256, cloud_model, created_at, approved_at, approved_by
		FROM zmf_director_plans WHERE plan_id = ?`, strings.TrimSpace(planID)).Scan(
		&plan.PlanID, &plan.BatchDate, &plan.WorldID, &plan.TotalJobs, &planJSON,
		&plan.PlanSHA256, &plan.CloudModel, &createdAt, &approvedAt, &approvedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return Plan{}, ErrPlanNotFound
	}
	if err != nil {
		return Plan{}, fmt.Errorf("director: 读取计划失败: %w", err)
	}
	plan.PlanJSON = []byte(planJSON)
	plan.CreatedAt = parseTime(createdAt)
	if approvedAt.Valid {
		plan.ApprovedAt = parseTime(approvedAt.String)
	}
	if approvedBy.Valid {
		plan.ApprovedBy = approvedBy.String
	}
	return plan, nil
}

func loadJobs(db *sql.DB, planID string) ([]Job, error) {
	rows, err := db.Query(selectJobColumns+` WHERE plan_id = ? ORDER BY job_id`, planID)
	if err != nil {
		return nil, fmt.Errorf("director: 列出题目失败: %w", err)
	}
	defer func() { _ = rows.Close() }()
	jobs := make([]Job, 0, 8)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("director: 读取题目失败: %w", err)
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("director: 遍历题目失败: %w", err)
	}
	return jobs, nil
}

func encodePlan(planID, batchDate, worldID string, jobs []Job) ([]byte, string, error) {
	records := make([]jobRecord, 0, len(jobs))
	for _, job := range jobs {
		records = append(records, jobRecord{
			JobID:             job.JobID,
			Title:             job.Title,
			AnchorCardID:      job.AnchorCardID,
			SubjectSource:     job.SubjectSource,
			CostumeSource:     job.CostumeSource,
			BackgroundSource:  job.BackgroundSource,
			CompositionSource: job.CompositionSource,
			LockedLayers:      nonNilStrings(job.LockedLayers),
			Action:            job.Action,
			AllowedEnv:        nonNilStrings(job.AllowedEnv),
			Added:             nonNilStrings(job.Added),
			StoryShort:        job.StoryShort,
			SeedCount:         job.SeedCount,
			Status:            job.Status,
			CreatedAt:         job.CreatedAt.UTC().Format(TimeLayout),
		})
	}
	payload := planPayload{PlanID: planID, BatchDate: batchDate, WorldID: worldID, Jobs: records}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, "", fmt.Errorf("director: 编码计划快照失败: %w", err)
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]), nil
}

func jobsFromRecords(records []jobRecord) []Job {
	jobs := make([]Job, 0, len(records))
	for _, record := range records {
		jobs = append(jobs, Job{
			JobID:             record.JobID,
			Title:             record.Title,
			AnchorCardID:      record.AnchorCardID,
			SubjectSource:     record.SubjectSource,
			CostumeSource:     record.CostumeSource,
			BackgroundSource:  record.BackgroundSource,
			CompositionSource: record.CompositionSource,
			LockedLayers:      nonNilStrings(record.LockedLayers),
			Action:            record.Action,
			AllowedEnv:        nonNilStrings(record.AllowedEnv),
			Added:             nonNilStrings(record.Added),
			StoryShort:        record.StoryShort,
			SeedCount:         record.SeedCount,
			Status:            record.Status,
			CreatedAt:         parseTime(record.CreatedAt),
		})
	}
	return jobs
}

func batchIndexFor(db *sql.DB, plan Plan) (int, error) {
	stamp := plan.CreatedAt.UTC().Format(TimeLayout)
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM zmf_director_plans
		WHERE batch_date = ? AND (created_at < ? OR (created_at = ? AND plan_id <= ?))`,
		plan.BatchDate, stamp, stamp, plan.PlanID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("director: 计算批次号失败: %w", err)
	}
	if n < 1 {
		n = 1
	}
	return n, nil
}

func newPlanID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("plan-%d", time.Now().UnixNano())
	}
	return "plan-" + hex.EncodeToString(buf[:])
}

func mustJSON(values []string) string {
	if values == nil {
		return "[]"
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func parseStringArray(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func parseTime(value string) time.Time {
	if strings.TrimSpace(value) == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(TimeLayout, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func stripCodeFence(content string) string {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	if idx := strings.LastIndex(trimmed, "```"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	return strings.TrimSpace(trimmed)
}

// ---------------------------------------------------------------------------
// HTTP surface
// ---------------------------------------------------------------------------

// DirectorAPI is the P3 HTTP surface. Register it on the authenticated mux at P6.
type DirectorAPI struct {
	Service *Service
}

// Register mounts the four P3 routes.
func (a *DirectorAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/zmf/gacha/plan", a.handlePlan)
	mux.HandleFunc("GET /api/zmf/gacha/plan/{plan_id}", a.handleGetPlan)
	mux.HandleFunc("POST /api/zmf/gacha/approve", a.handleApprove)
	mux.HandleFunc("POST /api/zmf/gacha/cancel-job", a.handleCancelJob)
}

// Handler serves the P3 routes independently; tests use it directly.
func (a *DirectorAPI) Handler() http.Handler {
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
	status, code, message := http.StatusInternalServerError, "DIRECTOR_INTERNAL", "导演层内部错误"
	var structured *apiError
	switch {
	case errors.As(err, &structured):
		status, code, message = structured.Status, structured.Code, structured.Message
	case errors.Is(err, ErrInvalidSource):
		status, code, message = http.StatusUnprocessableEntity, "director_invalid_source", "有一张参考卡已不可用，正在重新规划"
	case errors.Is(err, ErrPlanFrozen):
		status, code, message = http.StatusConflict, "plan_frozen", "这批已经确认，不能再改"
	case errors.Is(err, ErrPlanNotApproved):
		status, code, message = http.StatusConflict, "plan_not_approved", "请先确认这批题目"
	case errors.Is(err, ErrPlanNotFound):
		status, code, message = http.StatusNotFound, "director_plan_not_found", "找不到这批计划"
	case errors.Is(err, ErrJobNotFound):
		status, code, message = http.StatusNotFound, "director_job_not_found", "找不到这个题目"
	case errors.Is(err, ErrInvalidInput):
		status, code, message = http.StatusUnprocessableEntity, "INVALID_INPUT", err.Error()
	case errors.Is(err, ErrCloudFailed), errors.Is(err, ErrCloudNotConfigured):
		status, code, message = http.StatusBadGateway, "DIRECTOR_CLOUD_FAILED", "云端规划失败，请稍后重试"
	case errors.Is(err, ErrCloudConfigMissing):
		status, code, message = http.StatusServiceUnavailable, "config_missing", "尚未配置 AI 服务，请在设置页填写"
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

type createPlanRequest struct {
	WorldID string `json:"world_id"`
	Count   int    `json:"count"`
}

func (a *DirectorAPI) handlePlan(w http.ResponseWriter, r *http.Request) {
	if a.Service == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "DIRECTOR_NOT_CONFIGURED", Message: "导演层未配置"})
		return
	}
	var body createPlanRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	worldID := strings.TrimSpace(body.WorldID)
	if worldID == "" {
		writeError(w, &apiError{Status: http.StatusUnprocessableEntity, Code: "INVALID_INPUT", Message: "world_id 不能为空"})
		return
	}
	if body.Count < 1 {
		body.Count = 1
	}
	plan, err := a.Service.Plan(r.Context(), worldID, body.Count)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.planView(plan))
}

func (a *DirectorAPI) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	if a.Service == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "DIRECTOR_NOT_CONFIGURED", Message: "导演层未配置"})
		return
	}
	plan, err := a.Service.GetPlan(r.PathValue("plan_id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.planView(plan))
}

type approveRequest struct {
	PlanID     string `json:"plan_id"`
	ApprovedBy string `json:"approved_by"`
}

// handleApprove is the only place that may write approved_by='human'. It runs
// on a user page action, then freezes the snapshot.
func (a *DirectorAPI) handleApprove(w http.ResponseWriter, r *http.Request) {
	if a.Service == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "DIRECTOR_NOT_CONFIGURED", Message: "导演层未配置"})
		return
	}
	var body approveRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	planID := strings.TrimSpace(body.PlanID)
	if planID == "" {
		writeError(w, &apiError{Status: http.StatusUnprocessableEntity, Code: "INVALID_INPUT", Message: "plan_id 不能为空"})
		return
	}
	approver := strings.TrimSpace(body.ApprovedBy)
	if approver == "" {
		approver = ApprovedByHuman
	}
	if approver != ApprovedByHuman {
		// Reject before writing anything: only a human page action may approve.
		writeError(w, &apiError{Status: http.StatusUnprocessableEntity, Code: "plan_not_approved", Message: "请先确认这批题目"})
		return
	}
	if err := a.Service.Approve(planID); err != nil {
		writeError(w, err)
		return
	}
	info, err := a.Service.Freeze(planID)
	if err != nil {
		writeError(w, err)
		return
	}
	plan, err := a.Service.GetPlan(planID)
	if err != nil {
		writeError(w, err)
		return
	}
	view := a.planView(plan)
	view.FrozenPath = info.Path
	writeJSON(w, http.StatusOK, view)
}

type cancelJobRequest struct {
	JobID string `json:"job_id"`
}

func (a *DirectorAPI) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	if a.Service == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "DIRECTOR_NOT_CONFIGURED", Message: "导演层未配置"})
		return
	}
	var body cancelJobRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	job, err := a.Service.CancelJob(strings.TrimSpace(body.JobID))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": toJobView(job)})
}

type jobView struct {
	JobID             string   `json:"job_id"`
	Title             string   `json:"title"`
	AnchorCardID      string   `json:"anchor_card_id"`
	SubjectSource     string   `json:"subject_source"`
	CostumeSource     string   `json:"costume_source"`
	BackgroundSource  string   `json:"background_source"`
	CompositionSource string   `json:"composition_source"`
	LockedLayers      []string `json:"locked_layers"`
	Action            string   `json:"action"`
	AllowedEnv        []string `json:"allowed_env"`
	Added             []string `json:"added"`
	StoryShort        string   `json:"story_short"`
	SeedCount         int      `json:"seed_count"`
	Status            string   `json:"status"`
	// Code is only set on a job cancelled by the anti-embellish rule.
	Code string `json:"code,omitempty"`
}

func toJobView(job Job) jobView {
	view := jobView{
		JobID:             job.JobID,
		Title:             job.Title,
		AnchorCardID:      job.AnchorCardID,
		SubjectSource:     job.SubjectSource,
		CostumeSource:     job.CostumeSource,
		BackgroundSource:  job.BackgroundSource,
		CompositionSource: job.CompositionSource,
		LockedLayers:      nonNilStrings(job.LockedLayers),
		Action:            job.Action,
		AllowedEnv:        nonNilStrings(job.AllowedEnv),
		Added:             nonNilStrings(job.Added),
		StoryShort:        job.StoryShort,
		SeedCount:         job.SeedCount,
		Status:            job.Status,
	}
	if job.Status == JobCancelled && len(job.Added) > 0 {
		view.Code = "director_added_rejected"
	}
	return view
}

type planView struct {
	PlanID     string    `json:"plan_id"`
	BatchDate  string    `json:"batch_date"`
	WorldID    string    `json:"world_id"`
	TotalJobs  int       `json:"total_jobs"`
	PlanSHA256 string    `json:"plan_sha256"`
	CloudModel string    `json:"cloud_model"`
	CreatedAt  string    `json:"created_at"`
	ApprovedAt string    `json:"approved_at,omitempty"`
	ApprovedBy string    `json:"approved_by,omitempty"`
	Frozen     bool      `json:"frozen"`
	FrozenPath string    `json:"frozen_path,omitempty"`
	Jobs       []jobView `json:"jobs"`
}

func (a *DirectorAPI) planView(plan Plan) planView {
	view := planView{
		PlanID:     plan.PlanID,
		BatchDate:  plan.BatchDate,
		WorldID:    plan.WorldID,
		TotalJobs:  plan.TotalJobs,
		PlanSHA256: plan.PlanSHA256,
		CloudModel: plan.CloudModel,
		CreatedAt:  plan.CreatedAt.UTC().Format(TimeLayout),
	}
	if !plan.ApprovedAt.IsZero() {
		view.ApprovedAt = plan.ApprovedAt.UTC().Format(TimeLayout)
	}
	view.ApprovedBy = plan.ApprovedBy
	view.Jobs = make([]jobView, 0, len(plan.Jobs))
	for _, job := range plan.Jobs {
		view.Jobs = append(view.Jobs, toJobView(job))
	}
	if frozen, path, err := a.Service.FrozenState(plan.PlanID); err == nil {
		view.Frozen = frozen
		if frozen {
			view.FrozenPath = path
		}
	}
	return view
}
