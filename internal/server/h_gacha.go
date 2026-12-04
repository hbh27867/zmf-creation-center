package server

// P7-A: mounting of the 29 抽卡 endpoints.
//
// The route list lives in internal/zmf (ZMFRoutes) and this file never repeats
// it. Every sub-package keeps owning its own patterns through Register; the
// patterns are first laid down on a scratch mux, and the manifest is then
// mirrored onto the authenticated mux one entry at a time. A manifest entry
// without a matching handler panics at startup, so a forgotten wire-up can never
// degrade into a silent 404.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
	"github.com/hbh27867/zmf-creation-center/client/internal/config"
	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/geneengine"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/review"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/schemacheck"
)

// GachaWiring overrides the ports the 抽卡 routes are built from. A zero field
// means the production default. Tests set it so no real ComfyUI endpoint, no
// cloud call and no user data directory is touched.
type GachaWiring struct {
	// DataDir holds the 抽卡 SQLite files and the per-plan task manifests.
	// Default: <appdir.Root()>/zmf-gacha.
	DataDir string
	// ObjectInfoURL is the ComfyUI /object_info endpoint P0 preflight reads.
	// Default: http://127.0.0.1:8188/object_info.
	ObjectInfoURL string
	// ModelsDir is the ComfyUI models directory the preflight hashes. Empty
	// means 无法核对, which is the production default as well.
	ModelsDir string
	// WorksDir is where run artifacts land. Default: settings.WorksDir.
	WorksDir string

	// ComfyBaseURL is the ComfyUI base the P5 scheduler submits to. Default:
	// comfy.DefaultBaseURL. NewHTTPComfy still rejects a non-loopback value.
	ComfyBaseURL string
	// ComfyOutputDir is where ComfyUI writes its images, so the scheduler can
	// copy an adopted output into the plan directory. Empty means "record the
	// target path only", which is the production default (ComfyUI is configured
	// separately and the copy is done by the operator).
	ComfyOutputDir string

	// Cloud is the P3 director cloud client. A nil value keeps the director
	// unmounted-in-spirit: the four P3 routes answer 503 DIRECTOR_NOT_CONFIGURED
	// instead of calling anything. There is no fabricated fallback client, so a
	// machine without cloud.* configuration cannot silently plan.
	Cloud *director.Client
	// DirectorSettings carries the non-card parts of the plan request (aspect,
	// allowed / forbidden elements, history titles).
	DirectorSettings director.Settings

	// The five fields below shorten the P5 scheduler for tests. Zero keeps the
	// production defaults (2 s poll, 30 s heartbeat, 60 s submit, 30 min task,
	// 2 GiB free-space floor); the defaults themselves are never changed here.
	PollInterval      time.Duration
	HeartbeatInterval time.Duration
	SubmitTimeout     time.Duration
	TaskTimeout       time.Duration
	MinFreeBytes      int64
}

const (
	// gachaDataSubdir keeps the 抽卡 tables out of the legacy db.sqlite, so a
	// rollback of this stage never touches the 406 批 ledger tables.
	gachaDataSubdir = "zmf-gacha"
	// gachaGenePoolDB holds zmf_gene_cards and zmf_pool_cards. The pool table
	// carries a foreign key onto zmf_gene_cards, so both must live in one file.
	gachaGenePoolDB = "gacha.sqlite"
	gachaRunDB      = "run.sqlite"
	gachaPreflight  = "preflight.sqlite"
	gachaReviewDB   = "review.sqlite"
	// gachaDirectorDB holds the two P3 tables. The frozen plan snapshot lives
	// under the same data directory, so one rollback drops the whole batch.
	gachaDirectorDB = "director.sqlite"
	// gachaSpecsSubdir holds the P3.5 generation records, one JSON per image.
	gachaSpecsSubdir = "specs"
	// gachaImagesSubdir is the fallback image location when a record does not
	// carry image_path.
	gachaImagesSubdir = "images"
)

// gachaPathParam matches the {name} form used by both the mux and the manifest.
var gachaPathParam = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)

// gachaMethods is every verb a client might try on a 抽卡 path. Only the
// manifest method is served; the others are registered explicitly because
// routes.go ends with a "/" SPA catch-all, which would otherwise answer a wrong
// verb with index.html instead of 405.
var gachaMethods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
}

// registerGacha mounts every entry of zmf.ZMFRoutes on the authenticated mux.
func (s *Server) registerGacha(m *http.ServeMux) {
	deps := s.newGachaDeps()

	// The sub-packages own their own routing tables; the scratch mux is only a
	// staging area so the manifest can be checked against them.
	s.gachaDeps = deps
	scratch := http.NewServeMux()
	deps.register(scratch)

	for _, route := range zmf.ZMFRoutes {
		pattern := route.Method + " " + route.Path
		if got := probePattern(scratch, route); got != pattern {
			// A manifest entry without a handler is a wiring bug, not a runtime
			// condition: fail loudly instead of serving 404 forever.
			panic("zmf: 路由 " + pattern + " 没有对应 handler（scratch 匹配到 " + strconv.Quote(got) + "）")
		}
		m.HandleFunc(pattern, s.h(asHandler(scratch.ServeHTTP)))
		for _, method := range gachaMethods {
			if method == route.Method {
				continue
			}
			m.HandleFunc(method+" "+route.Path, methodNotAllowed(route.Method))
		}
	}
}

// methodNotAllowed answers a wrong verb on a mounted 抽卡 path. The code reuses
// the string routes.go already returns for read-only legacy paths.
func methodNotAllowed(allowed string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allowed)
		writeGachaError(w, http.StatusMethodNotAllowed, "method_not_allowed", "该接口只接受 "+allowed)
	}
}

// asHandler adapts a self-contained http.HandlerFunc to the server's handler
// shape, so every 抽卡 route keeps the panic guard and the error envelope.
func asHandler(fn http.HandlerFunc) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		fn(w, r)
		return nil, nil
	}
}

// probePattern asks mux which pattern would serve one manifest route. The
// answer is "" when the path is unknown or only served under another method.
func probePattern(mux *http.ServeMux, route zmf.Route) string {
	probe := gachaPathParam.ReplaceAllString(route.Path, "probe")
	req, err := http.NewRequest(route.Method, "http://zmf.local"+probe, nil)
	if err != nil {
		return ""
	}
	_, pattern := mux.Handler(req)
	return pattern
}

// gachaDeps is the constructed wiring behind the 29 routes.
type gachaDeps struct {
	preflight      *nightrun.PreflightAPI
	preflightStore *nightrun.ManifestStore
	geneAPI        *gene.GeneAPI
	geneStore      *gene.Store
	poolAPI        *pool.PoolAPI
	poolStore      *pool.Pool
	director       *director.DirectorAPI
	directorSvc    *director.Service
	extract        *gene.ExtractQueue
	review         *review.Reviewer
	run            *gachaRun
	// configStore owns the cloud_config table inside director.sqlite.
	configStore *config.Store
	// dataDir is the 抽卡 data directory, needed by the schema report.
	dataDir string
	// schemaError is non-nil when the database is incomplete. It never stops
	// the process: only 规划 and 开跑 answer 503 schema_incomplete.
	schemaError error
	// startupPreflight is the result of the startup check, shown on the draw page.
	startupPreflight nightrun.StartupPreflightResult
	// preflightBlock is the Chinese reason when the startup check blocks. Empty
	// means the client may start a draw or a run.
	preflightBlock string
	// gachaAspect is the batch aspect the compile step renders with. Empty
	// falls back to defaultGachaAspect.
	gachaAspect string
}

// close releases every SQLite handle this feature opened. Without it a Windows
// temp directory cannot be removed while the process still holds the file.
func (d *gachaDeps) close() {
	if d == nil {
		return
	}
	if d.preflightStore != nil {
		_ = d.preflightStore.Close()
	}
	if d.geneStore != nil {
		_ = d.geneStore.Close()
	}
	if d.poolStore != nil {
		_ = d.poolStore.Close()
	}
	if d.directorSvc != nil {
		_ = d.directorSvc.Close()
	}
	if d.review != nil {
		_ = d.review.Close()
	}
	if d.configStore != nil {
		_ = d.configStore.Close()
	}
	if d.run != nil && d.run.store != nil {
		_ = d.run.store.Close()
	}
}

// guardStart answers 503 when the database is incomplete or the startup
// preflight blocked, and otherwise hands the request to next. The process keeps
// running either way: only 规划 and 开跑 are gated.
func (d *gachaDeps) guardStart(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.schemaError != nil {
			writeGachaError(w, http.StatusServiceUnavailable, "schema_incomplete", "数据库缺表，请先修复："+d.schemaError.Error())
			return
		}
		if reason := strings.TrimSpace(d.preflightBlock); reason != "" {
			writeGachaError(w, http.StatusServiceUnavailable, "E_PREFLIGHT_BLOCKED", reason)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleStartupPreflight maps GET /api/zmf/nightrun/preflight/startup-result.
func (d *gachaDeps) handleStartupPreflight(w http.ResponseWriter, r *http.Request) {
	writeGachaJSON(w, http.StatusOK, d.startupPreflight)
}

// handleSchema maps GET /api/zmf/system/schema.
func (d *gachaDeps) handleSchema(w http.ResponseWriter, r *http.Request) {
	report, err := schemacheck.Verify(d.dataDir)
	if err != nil {
		writeGachaError(w, http.StatusInternalServerError, "SCHEMA_CHECK_FAILED", "核对建表失败："+err.Error())
		return
	}
	writeGachaJSON(w, http.StatusOK, report)
}

// register lays every handler on mux. Adapters live here; the four packages
// with an XxxAPI keep registering themselves.
func (d *gachaDeps) register(m *http.ServeMux) {
	d.preflight.Register(m)
	d.geneAPI.Register(m)
	d.poolAPI.Register(m)

	// P3 的四条路由挂在一个子 mux 上：只有「规划」在库不完整时被拦。
	directorMux := http.NewServeMux()
	d.director.Register(directorMux)
	m.Handle("POST /api/zmf/gacha/plan", d.guardStart(directorMux))
	m.Handle("GET /api/zmf/gacha/plan/{plan_id}", directorMux)
	m.Handle("POST /api/zmf/gacha/approve", directorMux)
	m.Handle("POST /api/zmf/gacha/cancel-job", directorMux)

	// P8 任务五：设置页的 AI 服务读写接口。
	if d.configStore != nil {
		m.Handle("GET /api/zmf/settings/cloud", d.configStore.Handler())
		m.Handle("POST /api/zmf/settings/cloud/save", d.configStore.Handler())
	}

	// P8 任务六：设置页显示的建表核对结果。
	m.HandleFunc("GET /api/zmf/system/schema", d.handleSchema)

	// P8 任务七：历史 406 批候选缓存初始化。
	if d.geneStore != nil {
		m.Handle("POST /api/zmf/gene/init-406", (&gene.Init406API{Store: d.geneStore}).Handler())
	}

	// P8 任务八：本次启动的预检结果，抽卡页据此显示提示条。
	m.HandleFunc("GET /api/zmf/nightrun/preflight/startup-result", d.handleStartupPreflight)

	// P3.5: the gene package exposes the queue as functions, not as an API, so
	// the four signatures are bridged here.
	m.HandleFunc("POST /api/zmf/gene/extract", d.handleExtract)
	m.HandleFunc("POST /api/zmf/gene/extract/batch", d.handleExtractBatch)
	m.HandleFunc("GET /api/zmf/gene/extract/queue", d.handleExtractQueue)
	m.HandleFunc("POST /api/zmf/gene/extract/vision", d.handleExtractVision)

	// P5: same situation — the scheduler is a library, not an API.
	m.HandleFunc("POST /api/zmf/gacha/run", d.handleRunStart)
	m.HandleFunc("GET /api/zmf/gacha/run/{plan_id}/status", d.handleRunStatus)
	m.HandleFunc("POST /api/zmf/gacha/run/{plan_id}/stop", d.handleRunStop)
	m.HandleFunc("GET /api/zmf/gacha/run/{plan_id}/reconcile", d.handleRunReconcile)

	// P7-B: 审图会话。口径、事件与撤回都在 internal/zmf/review 里，这里只做
	// 请求解码与错误码映射。
	m.HandleFunc("POST /api/zmf/review/session/start", d.handleReviewStart)
	m.HandleFunc("POST /api/zmf/review/judge", d.handleReviewJudge)
	m.HandleFunc("POST /api/zmf/review/undo", d.handleReviewUndo)
	m.HandleFunc("POST /api/zmf/review/session/end", d.handleReviewEnd)
	m.HandleFunc("GET /api/zmf/review/session/{id}/summary", d.handleReviewSummary)
}

// newGachaDeps opens the stores and builds the adapters. Every failure is fatal
// for this feature: a 抽卡 API without its database cannot answer anything, and
// half-mounted routes are worse than a clear startup error.
func (s *Server) newGachaDeps() *gachaDeps {
	cfg := GachaWiring{}
	if s.Gacha != nil {
		cfg = *s.Gacha
	}
	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		dataDir = filepath.Join(appdir.Root(), gachaDataSubdir)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		panic("zmf: 创建抽卡数据目录失败: " + err.Error())
	}

	deps := &gachaDeps{dataDir: dataDir}

	// ComfyUI 的节点目录地址：启动预检与 P0 预检共用同一个来源。
	objectInfo := strings.TrimSpace(cfg.ObjectInfoURL)
	if objectInfo == "" {
		objectInfo = comfy.DefaultBaseURL + "/object_info"
	}

	// P8 任务六：路由注册之前先把五个库核一遍。缺表不退出进程，只记在内存里，
	// 让规划与开跑回 503 schema_incomplete，自由画布等旧功能照常可用。
	if schemaErr := schemacheck.EnsureAll(dataDir); schemaErr != nil {
		deps.schemaError = schemaErr
	}

	// P8 任务八：启动预检。block 绝不退出进程，只把「开始抽卡」与夜跑拦住。
	startup, startupErr := nightrun.RunStartupPreflight(objectInfo)
	if startupErr != nil {
		deps.startupPreflight = nightrun.StartupPreflightResult{
			Result: nightrun.PreflightWarn,
			Reason: "启动预检没跑成：" + startupErr.Error(),
			Items:  []nightrun.PreflightItem{},
		}
	} else {
		deps.startupPreflight = startup
	}
	if deps.startupPreflight.Blocked() {
		deps.preflightBlock = deps.startupPreflight.Reason
	}

	// P3.5 出图单来源：<dataDir>/specs/<image_id>.json。只读本地文件，不连云端、
	// 不上传图片；文件不存在时按 source incomplete 记录失败原因，绝不写半张卡。
	specs := gene.NewFileSpecSource(filepath.Join(dataDir, gachaSpecsSubdir))

	// P0 预检：只读 ComfyUI 的 object_info，并把清单与接受记录写进本地库。
	preflightStore, err := nightrun.OpenManifestStore(filepath.Join(dataDir, gachaPreflight), nil)
	if err != nil {
		panic("zmf: 打开预检库失败: " + err.Error())
	}
	preflight, err := nightrun.NewPreflight(nightrun.PreflightConfig{
		ObjectInfoURL: objectInfo,
		ModelsDir:     cfg.ModelsDir,
		Store:         preflightStore,
	})
	if err != nil {
		panic("zmf: 构造预检失败: " + err.Error())
	}
	deps.preflight = &nightrun.PreflightAPI{Preflight: preflight, Store: preflightStore, Context: s.v2Context}
	deps.preflightStore = preflightStore

	// P1 + P2 共用一个文件：zmf_pool_cards.gene_id 外键指向 zmf_gene_cards。
	sharedDB := filepath.Join(dataDir, gachaGenePoolDB)
	geneStore, err := gene.Open(sharedDB)
	if err != nil {
		panic("zmf: 打开基因库失败: " + err.Error())
	}
	poolStore, err := pool.Open(sharedDB)
	if err != nil {
		panic("zmf: 打开卡池失败: " + err.Error())
	}
	worksDir := strings.TrimSpace(cfg.WorksDir)
	if worksDir == "" {
		worksDir = settings.Get().WorksDir
	}
	deps.geneStore = geneStore
	deps.poolStore = poolStore
	// 喜欢时把同名 sidecar 写在图片旁边，撤回时也从同一处找回来删除。
	// 图片路径先取出图单里的 image_path，其次 <dataDir>/images/<image_id>.png，
	// 两者都没有就只写库：绝不凭空造一个不存在的图片路径。
	imagePath := imagePathResolver(specs, dataDir)
	poolStore.SetImageResolver(imagePath)
	deps.geneAPI = gene.NewGeneAPI(geneStore)
	deps.poolAPI = &pool.PoolAPI{Pool: poolStore, RecoverDir: worksDir}

	// P3 导演层：卡片摘要来自「卡池 × 基因卡」的联合视图。云端客户端由调用方
	// 注入；没有注入时按「环境变量 > cloud_config 表 > 默认值」现场合成，没配就
	// 让规划接口回 503 config_missing——绝不内置一个假客户端。
	deps.gachaAspect = strings.TrimSpace(cfg.DirectorSettings.Aspect)
	configStore, cfgErr := config.Open(filepath.Join(dataDir, gachaDirectorDB))
	if cfgErr != nil {
		panic("zmf: 打开云端配置库失败: " + cfgErr.Error())
	}
	config.UseStore(configStore)
	deps.configStore = configStore

	var clientProvider func() (*director.Client, error)
	if cfg.Cloud == nil {
		clientProvider = func() (*director.Client, error) {
			cloud, err := config.LoadCloudConfig()
			if err != nil {
				if errors.Is(err, config.ErrCloudConfigMissing) {
					return nil, fmt.Errorf("%w: %s", director.ErrCloudConfigMissing, err.Error())
				}
				return nil, err
			}
			return director.NewClient(director.CloudConfig{
				BaseURL: cloud.BaseURL,
				Model:   cloud.Model,
				APIKey:  cloud.APIKey,
				Timeout: time.Duration(cloud.TimeoutSec) * time.Second,
			})
		}
	}
	service, svcErr := director.NewService(director.ServiceConfig{
		DBPath:         filepath.Join(dataDir, gachaDirectorDB),
		DataDir:        dataDir,
		Client:         cfg.Cloud,
		ClientProvider: clientProvider,
		Cards:          &poolCardLookup{pool: poolStore, genes: geneStore},
		Settings:       cfg.DirectorSettings,
	})
	if svcErr != nil {
		panic("zmf: 构造导演层失败: " + svcErr.Error())
	}
	deps.director = &director.DirectorAPI{Service: service}
	deps.directorSvc = service

	// P3.5 提取队列：入队只看 P2 卡池里有没有这张图；出图单从本地 specs 目录读。
	queue, err := gene.NewExtractQueue(geneStore, specs, poolLiked{pool: poolStore})
	if err != nil {
		panic("zmf: 构造提取队列失败: " + err.Error())
	}
	deps.extract = queue

	// P7-B 审图：事件表与统计口径。提取队列在会话结束时被调用一次。
	reviewer, err := review.Open(review.Config{
		DBPath:  filepath.Join(dataDir, gachaReviewDB),
		Cards:   &review.PoolCards{Pool: poolStore, Genes: geneStore, ImagePath: imagePath},
		Extract: &review.GeneExtract{Queue: queue},
	})
	if err != nil {
		panic("zmf: 打开审图库失败: " + err.Error())
	}
	deps.review = reviewer

	// P5 夜跑：状态库与 ComfyUI 客户端都是惰性的，构造期不连 8188。
	runStore, err := nightrun.OpenRunStore(filepath.Join(dataDir, gachaRunDB), nil)
	if err != nil {
		panic("zmf: 打开夜跑状态库失败: " + err.Error())
	}
	comfyBase := strings.TrimSpace(cfg.ComfyBaseURL)
	if comfyBase == "" {
		comfyBase = comfy.DefaultBaseURL
	}
	comfyClient, err := nightrun.NewHTTPComfy(comfyBase, nil)
	if err != nil {
		panic("zmf: 构造 ComfyUI 客户端失败: " + err.Error())
	}
	deps.run = &gachaRun{
		store:             runStore,
		client:            comfyClient,
		dataDir:           dataDir,
		outputDir:         filepath.Join(worksDir, "zmf-gacha"),
		comfyOutputDir:    strings.TrimSpace(cfg.ComfyOutputDir),
		pollInterval:      cfg.PollInterval,
		heartbeatInterval: cfg.HeartbeatInterval,
		submitTimeout:     cfg.SubmitTimeout,
		taskTimeout:       cfg.TaskTimeout,
		minFreeBytes:      cfg.MinFreeBytes,
		ctx:               s.v2Context,
	}
	return deps
}

// ---------------------------------------------------------------------------
// P3 adapters
// ---------------------------------------------------------------------------

// poolCardLookup answers director.CardLookup from the P2 pool joined with the
// P1 gene cards. It is the only place that knows both stores, so the director
// package keeps seeing nothing but CardBrief.
//
// A pool row written by the review judge carries no gene_id: extraction happens
// later and nothing backfills the column. The gene id is therefore derived from
// the image id (gene.GeneIDForImage) when the column is empty, which is exactly
// how the review undo decides whether a gene card exists.
type poolCardLookup struct {
	pool  *pool.Pool
	genes *gene.Store
}

// ActiveCard returns one active card, or ErrCardNotFound for a hidden or
// unknown id.
func (l *poolCardLookup) ActiveCard(id string) (director.CardBrief, error) {
	id = strings.TrimSpace(id)
	if l == nil || l.pool == nil || id == "" {
		return director.CardBrief{}, director.ErrCardNotFound
	}
	card, err := l.pool.Get(id)
	if err != nil {
		if errors.Is(err, pool.ErrCardNotFound) {
			return director.CardBrief{}, director.ErrCardNotFound
		}
		return director.CardBrief{}, err
	}
	if card.Status != pool.StatusActive {
		return director.CardBrief{}, director.ErrCardNotFound
	}
	return l.brief(card), nil
}

// ActiveCards returns every active card in the pool's own order.
func (l *poolCardLookup) ActiveCards() ([]director.CardBrief, error) {
	if l == nil || l.pool == nil {
		return nil, director.ErrCardNotFound
	}
	cards, err := l.pool.ListActive()
	if err != nil {
		return nil, err
	}
	out := make([]director.CardBrief, 0, len(cards))
	for _, card := range cards {
		out = append(out, l.brief(card))
	}
	return out, nil
}

// brief projects one pool row (plus its gene card, when present) onto the
// director's whitelisted summary. A missing gene card leaves the descriptive
// fields empty: the director must not be told a detail nobody extracted.
func (l *poolCardLookup) brief(card pool.PoolCard) director.CardBrief {
	brief := director.CardBrief{
		CardID:     card.CardID,
		ShortName:  card.DisplayName,
		Score:      card.FinalWeight,
		LastUsedAt: card.CreatedAt,
	}
	if l.genes == nil {
		return brief
	}
	geneID := strings.TrimSpace(card.GeneID)
	if geneID == "" {
		geneID = gene.GeneIDForImage(card.ImageID)
	}
	geneCard, _, err := l.genes.Get(geneID)
	if err != nil {
		return brief
	}
	brief.Role = geneCard.SubjectType
	brief.PrimaryColor = geneCard.CostumeColorMain
	brief.Shot = geneCard.Shot
	brief.Pose = geneCard.Pose
	brief.BackgroundType = geneCard.BgType
	brief.LightFamily = geneCard.KeyFamily
	return brief
}

// ---------------------------------------------------------------------------
// P3.5 adapters
// ---------------------------------------------------------------------------

// poolLiked answers gene.LikedChecker from the P2 pool: a row exists if and only
// if the image was liked. It is a lookup, not a filter: hidden cards still count
// as liked, exactly like zmf_pool_cards itself.
type poolLiked struct{ pool *pool.Pool }

func (l poolLiked) IsLiked(imageID string) (bool, error) {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" || l.pool == nil {
		return false, nil
	}
	if _, err := l.pool.Get(pool.CardIDForImage(imageID)); err != nil {
		if errors.Is(err, pool.ErrCardNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// imagePathResolver maps an image_id onto the file on disk, so the pool can
// write (and the review undo can delete) the same-named sidecar.
//
// The generation record wins when it carries image_path; otherwise the default
// <dataDir>/images/<image_id>.png is used if it exists. An empty answer means
// "no known file", and the pool then writes no sidecar at all.
func imagePathResolver(specs *gene.FileSpecSource, dataDir string) func(string) (string, error) {
	return func(imageID string) (string, error) {
		if specs != nil {
			if data, err := specs.LoadSpecSource(imageID); err == nil && strings.TrimSpace(data.ImagePath) != "" {
				return strings.TrimSpace(data.ImagePath), nil
			}
		}
		fallback := filepath.Join(dataDir, gachaImagesSubdir, strings.TrimSpace(imageID)+".png")
		if _, err := os.Stat(fallback); err == nil {
			return fallback, nil
		}
		return "", nil
	}
}

func (d *gachaDeps) handleExtract(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ImageID string `json:"image_id"`
	}
	if err := decodeGachaJSON(w, r, &body); err != nil {
		writeGachaError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 无效")
		return
	}
	if err := d.extract.Enqueue(body.ImageID); err != nil {
		writeGeneError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, map[string]any{
		"image_id": strings.TrimSpace(body.ImageID),
		"status":   gene.QueuePending,
	})
}

func (d *gachaDeps) handleExtractBatch(w http.ResponseWriter, r *http.Request) {
	report, err := d.extract.RunBatch()
	if err != nil {
		writeGeneError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, report)
}

func (d *gachaDeps) handleExtractQueue(w http.ResponseWriter, r *http.Request) {
	stats, err := d.extract.Stats()
	if err != nil {
		writeGeneError(w, err)
		return
	}
	items, err := d.extract.Snapshot()
	if err != nil {
		writeGeneError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, map[string]any{"stats": stats, "items": items})
}

func (d *gachaDeps) handleExtractVision(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ImageID string `json:"image_id"`
	}
	if err := decodeGachaJSON(w, r, &body); err != nil {
		writeGachaError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 无效")
		return
	}
	// cloud.allow_image_upload 这个配置键尚未落地，按方案默认值 false 处理：
	// 一律 403，且不发起任何出站请求。
	extractor := &gene.VisionExtractor{Store: d.geneStore, AllowImageUpload: false}
	card, meta, err := extractor.ExtractWithVision(r.Context(), body.ImageID)
	if err != nil {
		writeGeneError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, map[string]any{"card": card, "meta": meta})
}

// ---------------------------------------------------------------------------
// P5 adapters
// ---------------------------------------------------------------------------

// gachaRun is the lifecycle glue behind the four P5 endpoints: it loads the
// frozen task lines into the run store, starts one serial scheduler and keeps a
// handle so /stop can reach the run that is actually in flight.
type gachaRun struct {
	store     *nightrun.RunStore
	client    nightrun.ComfyClient
	dataDir   string
	outputDir string
	ctx       context.Context

	// Scheduler overrides. Zero keeps the P5 production default; only the
	// wiring decides, the scheduler constants are untouched.
	comfyOutputDir    string
	pollInterval      time.Duration
	heartbeatInterval time.Duration
	submitTimeout     time.Duration
	taskTimeout       time.Duration
	minFreeBytes      int64

	mu     sync.Mutex
	active *nightrun.Scheduler
	planID string
}

// manifestPath is where the P4 compile step writes the frozen task lines of one
// plan. P7-A only reads it and never writes back.
func (r *gachaRun) manifestPath(planID string) string {
	return filepath.Join(r.dataDir, "plans", planID, "tasks.json")
}

func (r *gachaRun) start(ctx context.Context, planID string) (nightrun.LoadSummary, error) {
	if err := validatePlanID(planID); err != nil {
		return nightrun.LoadSummary{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil {
		return nightrun.LoadSummary{}, nightrun.Conflict("run_already_active", "还有一批正在跑")
	}
	source := nightrun.FrozenTasksFile{Path: r.manifestPath(planID)}
	if _, err := os.Stat(source.Path); err != nil {
		return nightrun.LoadSummary{}, nightrun.Invalid("SNAPSHOT_UNAVAILABLE", "冻结任务清单不存在，请先完成编译")
	}
	summary, err := r.store.LoadTasks(ctx, planID, source)
	if err != nil {
		return nightrun.LoadSummary{}, err
	}
	scheduler, err := nightrun.NewScheduler(nightrun.SchedulerConfig{
		Store:             r.store,
		Client:            r.client,
		OutputDir:         filepath.Join(r.outputDir, planID),
		ComfyOutputDir:    r.comfyOutputDir,
		HeartbeatPath:     filepath.Join(r.outputDir, "heartbeat.json"),
		PollInterval:      r.pollInterval,
		HeartbeatInterval: r.heartbeatInterval,
		SubmitTimeout:     r.submitTimeout,
		TaskTimeout:       r.taskTimeout,
		MinFreeBytes:      r.minFreeBytes,
	})
	if err != nil {
		return nightrun.LoadSummary{}, err
	}
	runCtx := r.ctx
	if runCtx == nil {
		runCtx = context.Background()
	}
	r.active, r.planID = scheduler, planID
	go func() {
		_, _ = scheduler.Run(runCtx, planID)
		r.mu.Lock()
		if r.active == scheduler {
			r.active, r.planID = nil, ""
		}
		r.mu.Unlock()
	}()
	return summary, nil
}

// stop asks the running scheduler to stop filling new tasks. The task already in
// flight runs to completion, per the P5 rule.
func (r *gachaRun) stop(planID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil || r.planID != planID {
		return false
	}
	r.active.Stop()
	return true
}

func (r *gachaRun) running(planID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active != nil && r.planID == planID
}

// resolvedOutputDir reports the ComfyUI output directory of one plan and
// whether it is known. The running scheduler wins; otherwise the last
// output_dir_resolved event is read back; a configured directory is the last
// resort. An unknown directory is never turned into a guess.
func (r *gachaRun) resolvedOutputDir(ctx context.Context, planID string) (string, bool) {
	r.mu.Lock()
	active := r.active
	r.mu.Unlock()
	if active != nil {
		if directory, known := active.OutputDir(); known {
			return directory, true
		}
	}
	if events, err := r.store.Events(ctx, planID, 0); err == nil {
		for index := len(events) - 1; index >= 0; index-- {
			event := events[index]
			if event.EventType != "output_dir_resolved" {
				continue
			}
			var detail struct {
				OutputDir string `json:"output_dir"`
			}
			if json.Unmarshal([]byte(event.Detail), &detail) == nil && strings.TrimSpace(detail.OutputDir) != "" {
				return detail.OutputDir, true
			}
		}
	}
	if directory := strings.TrimSpace(r.comfyOutputDir); directory != "" {
		return directory, true
	}
	return "", false
}

func (d *gachaDeps) handleRunStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PlanID string `json:"plan_id"`
	}
	if err := decodeGachaJSON(w, r, &body); err != nil {
		writeGachaError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 无效")
		return
	}
	planID := strings.TrimSpace(body.PlanID)
	if err := validatePlanID(planID); err != nil {
		writeNightRunError(w, err)
		return
	}
	if d.schemaError != nil {
		writeGachaError(w, http.StatusServiceUnavailable, "schema_incomplete", "数据库缺表，请先修复："+d.schemaError.Error())
		return
	}
	if reason := strings.TrimSpace(d.preflightBlock); reason != "" {
		writeGachaError(w, http.StatusServiceUnavailable, "E_PREFLIGHT_BLOCKED", reason)
		return
	}
	// 没有冻结任务清单时先编译：坏 job 逐条隔离，整批全坏才 422。
	compiled := map[string]any{}
	if _, statErr := os.Stat(d.run.manifestPath(planID)); statErr != nil {
		result, compileErr := d.compilePlan(r.Context(), planID)
		if compileErr != nil {
			writeGachaError(w, http.StatusServiceUnavailable, "COMPILE_FAILED", "编译这批题目失败："+compileErr.Error())
			return
		}
		if result.Total > 0 && result.QueuedJobs == 0 {
			writeGachaJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"code":    geneengine.CodeCompileAllFailed,
				"error":   "这批题目全部编译失败",
				"total":   result.Total,
				"failed":  result.FailedJobs,
				"reasons": result.Reasons(),
			})
			return
		}
		compiled = map[string]any{
			"total":  result.Total,
			"queued": result.QueuedJobs,
			"failed": result.FailedJobs,
		}
	}
	summary, err := d.run.start(r.Context(), planID)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	response := map[string]any{
		"plan_id": planID,
		"loaded":  summary,
		"status":  "running",
	}
	if len(compiled) > 0 {
		response["compiled"] = compiled
	}
	writeGachaJSON(w, http.StatusOK, response)
}

func (d *gachaDeps) handleRunStatus(w http.ResponseWriter, r *http.Request) {
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	if err := validatePlanID(planID); err != nil {
		writeNightRunError(w, err)
		return
	}
	tasks, err := d.run.store.Tasks(r.Context(), planID)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	counts := map[string]int{}
	for _, task := range tasks {
		counts[string(task.Status)]++
	}
	eta, err := d.run.store.ETA(r.Context(), planID)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	var outputDir any
	if directory, known := d.run.resolvedOutputDir(r.Context(), planID); known {
		outputDir = directory
	}
	writeGachaJSON(w, http.StatusOK, map[string]any{
		"plan_id":    planID,
		"planned":    len(tasks),
		"counts":     counts,
		"eta":        eta,
		"running":    d.run.running(planID),
		"output_dir": outputDir,
	})
}

func (d *gachaDeps) handleRunStop(w http.ResponseWriter, r *http.Request) {
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	if err := validatePlanID(planID); err != nil {
		writeNightRunError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, map[string]any{
		"plan_id":  planID,
		"stopping": d.run.stop(planID),
	})
}

func (d *gachaDeps) handleRunReconcile(w http.ResponseWriter, r *http.Request) {
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	if err := validatePlanID(planID); err != nil {
		writeNightRunError(w, err)
		return
	}
	// The artifact source is only known when ComfyUI's output directory was
	// resolved; otherwise an empty missing list would be a false "all good".
	_, sourceKnown := d.run.resolvedOutputDir(r.Context(), planID)
	report, err := d.run.store.ReconcileArtifacts(r.Context(), planID, filepath.Join(d.run.outputDir, planID), sourceKnown)
	if err != nil {
		writeNightRunError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, report)
}

func validatePlanID(planID string) error {
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return nightrun.Invalid("INVALID_INPUT", "plan_id 不能为空")
	}
	// plan_id 会拼进任务清单路径，必须挡住路径分隔符与上跳，否则 ../../ 能读到
	// 任意 tasks.json。
	if strings.ContainsAny(planID, `/\`) || strings.Contains(planID, "..") {
		return nightrun.Invalid("INVALID_INPUT", "plan_id 格式无效")
	}
	return nil
}

// ---------------------------------------------------------------------------
// P7-B 审图 adapters
// ---------------------------------------------------------------------------

// handleReviewStart maps POST /api/zmf/review/session/start.
func (d *gachaDeps) handleReviewStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
		PlanID string `json:"plan_id"`
	}
	if err := decodeGachaJSON(w, r, &body); err != nil {
		writeGachaError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 无效")
		return
	}
	session, err := d.review.StartSession(body.Source, body.PlanID)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, session)
}

// handleReviewJudge maps POST /api/zmf/review/judge.
//
// This handler is the only place in the program that writes reviewer_type
// "human": the like port is built here, per request, and nowhere else. Every
// other route that touches the pool keeps its own reviewer or rejects the call.
func (d *gachaDeps) handleReviewJudge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID string `json:"session_id"`
		ImageID   string `json:"image_id"`
		TaskID    string `json:"task_id"`
		Verdict   string `json:"verdict"`
	}
	if err := decodeGachaJSON(w, r, &body); err != nil {
		writeGachaError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 无效")
		return
	}
	result, err := d.review.Judge(review.JudgeRequest{
		SessionID: body.SessionID,
		ImageID:   body.ImageID,
		TaskID:    body.TaskID,
		Verdict:   body.Verdict,
	}, func(imageID, taskID string) error {
		return d.poolStore.Like(imageID, taskID, pool.ReviewerHuman)
	})
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, result)
}

// handleReviewUndo maps POST /api/zmf/review/undo.
func (d *gachaDeps) handleReviewUndo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID string `json:"session_id"`
	}
	if err := decodeGachaJSON(w, r, &body); err != nil {
		writeGachaError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 无效")
		return
	}
	result, err := d.review.Undo(body.SessionID)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, result)
}

// handleReviewEnd maps POST /api/zmf/review/session/end.
func (d *gachaDeps) handleReviewEnd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID string `json:"session_id"`
	}
	if err := decodeGachaJSON(w, r, &body); err != nil {
		writeGachaError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 无效")
		return
	}
	result, err := d.review.EndSession(body.SessionID)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, result)
}

// handleReviewSummary maps GET /api/zmf/review/session/{id}/summary.
func (d *gachaDeps) handleReviewSummary(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("id"))
	summary, err := d.review.Summary(sessionID)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeGachaJSON(w, http.StatusOK, summary)
}

// writeReviewError maps the review package's conditions onto the plan's error
// table. Pool and gene errors keep their own codes, so no synonym is invented.
func writeReviewError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, review.ErrSessionNotFound):
		writeGachaError(w, http.StatusNotFound, "review_session_not_found", "找不到这次审图")
	case errors.Is(err, review.ErrSessionEnded):
		writeGachaError(w, http.StatusConflict, "review_session_ended", "这次审图已经结束了")
	case errors.Is(err, review.ErrNothingToUndo):
		writeGachaError(w, http.StatusUnprocessableEntity, "review_nothing_to_undo", "没有可以撤回的判定")
	case errors.Is(err, review.ErrInvalidVerdict):
		writeGachaError(w, http.StatusUnprocessableEntity, "review_invalid_verdict", "判定只能是喜欢、不要或跳过")
	case errors.Is(err, review.ErrInvalidArgument):
		writeGachaError(w, http.StatusUnprocessableEntity, "INVALID_INPUT", err.Error())
	case errors.Is(err, pool.ErrNotHuman):
		writeGachaError(w, http.StatusUnprocessableEntity, "pool_not_human", "只能由你本人收藏")
	case errors.Is(err, pool.ErrCardNotFound):
		writeGachaError(w, http.StatusNotFound, "pool_card_not_found", "找不到这张卡")
	case errors.Is(err, pool.ErrInvalidArgument),
		errors.Is(err, gene.ErrInvalidArgument),
		errors.Is(err, gene.ErrExtractNotLiked),
		errors.Is(err, gene.ErrSourceIncomplete),
		gene.AsSchemaError(err) != nil:
		writeGeneError(w, err)
	default:
		writeGachaError(w, http.StatusInternalServerError, "REVIEW_INTERNAL", err.Error())
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func writeGachaJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeGachaError(w http.ResponseWriter, status int, code, message string) {
	writeGachaJSON(w, status, map[string]any{"error": message, "code": code})
}

// writeGeneError maps the gene package's own error codes, so no synonymous code
// is invented here.
func writeGeneError(w http.ResponseWriter, err error) {
	status := gene.HTTPStatus(err)
	code := gene.ErrorCode(err)
	if code == "" {
		code = "GENE_INTERNAL"
	}
	writeGachaError(w, status, code, err.Error())
}

// writeNightRunError (h_nightrun.go) already maps the nightrun package's
// structured error onto its status and code; the P5 adapters reuse it.

func decodeGachaJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	return nil
}
