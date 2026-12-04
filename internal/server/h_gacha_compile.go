package server

// P8 任务一的接线：POST /api/zmf/gacha/run 在没有 tasks.json 时先编译。
//
// 编译逐条隔离（见 internal/zmf/geneengine/compile_tasks.go）：坏 job 只落库为
// failed，好 job 写进 tasks.json；整批全坏才回 422。生产链路因此不再因为
// 「缺 compile → tasks.json」而恒定 422 SNAPSHOT_UNAVAILABLE。

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/geneengine"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool"
)

// defaultGachaAspect is the batch aspect used when the wiring injects none.
// The director request carries the aspect in Settings; without it the engine
// refuses to compile, so the wiring supplies the client's wallpaper aspect.
const defaultGachaAspect = "9:16"

// directorJobSource reads the frozen jobs through the director service. It is
// read-only: the frozen snapshot is verified by hash before it is used.
type directorJobSource struct{ svc *director.Service }

func (s directorJobSource) FrozenJobs(planID string) ([]director.Job, error) {
	if s.svc == nil {
		return nil, errors.New("导演层未配置，无法读取冻结题目")
	}
	return s.svc.FrozenJobs(planID)
}

// gachaLineRenderer compiles one job into a MOSS-HF-NL-v2-EN render line and
// the merged negative line, using the pool cards the job points at.
type gachaLineRenderer struct {
	pool  *pool.Pool
	genes *gene.Store
	ratio string
}

func (g gachaLineRenderer) RenderLines(job director.Job) (string, string, error) {
	if g.pool == nil || g.genes == nil {
		return "", "", errors.New("卡池或基因库未配置")
	}
	subjectID := firstNonEmptyString(job.SubjectSource, job.AnchorCardID)
	if subjectID == "" {
		return "", "", errors.New("subject_source 与 anchor_card_id 均为空")
	}
	ids := []string{
		subjectID,
		firstNonEmptyString(job.CostumeSource, subjectID),
		firstNonEmptyString(job.BackgroundSource, subjectID),
		firstNonEmptyString(job.CompositionSource, subjectID),
	}
	cards := make(map[string]gene.GeneCard, len(ids))
	layers := make([]gene.GeneCard, 0, len(ids))
	for _, id := range ids {
		if _, exists := cards[id]; exists {
			continue
		}
		card, err := g.card(id)
		if err != nil {
			return "", "", err
		}
		cards[id] = card
		layers = append(layers, card)
	}
	merged, err := geneengine.MergeLayers(geneengine.Job{
		JobID:             job.JobID,
		AnchorCardID:      job.AnchorCardID,
		SubjectSource:     job.SubjectSource,
		CostumeSource:     job.CostumeSource,
		BackgroundSource:  job.BackgroundSource,
		CompositionSource: job.CompositionSource,
		LockedLayers:      job.LockedLayers,
		Action:            job.Action,
		AllowedEnv:        job.AllowedEnv,
		StoryShort:        job.StoryShort,
		SeedCount:         job.SeedCount,
		Ratio:             g.ratio,
	}, cards)
	if err != nil {
		return "", "", err
	}
	renderLine, err := geneengine.CompileEN(merged)
	if err != nil {
		return "", "", err
	}
	return renderLine, strings.Join(geneengine.MergeNegative(layers...), ", "), nil
}

func (g gachaLineRenderer) card(cardID string) (gene.GeneCard, error) {
	card, err := g.pool.Get(cardID)
	if err != nil {
		return gene.GeneCard{}, fmt.Errorf("来源卡 %s 不可用: %w", cardID, err)
	}
	geneID := strings.TrimSpace(card.GeneID)
	if geneID == "" {
		geneID = gene.GeneIDForImage(card.ImageID)
	}
	geneCard, _, err := g.genes.Get(geneID)
	if err != nil {
		return gene.GeneCard{}, fmt.Errorf("来源卡 %s 缺基因卡: %w", cardID, err)
	}
	return geneCard, nil
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// compileService builds the batch compiler over the production ports.
func (d *gachaDeps) compileService() *geneengine.CompileService {
	ratio := strings.TrimSpace(d.gachaAspect)
	if ratio == "" {
		ratio = defaultGachaAspect
	}
	return &geneengine.CompileService{
		Jobs:         directorJobSource{svc: d.directorSvc},
		Renderer:     gachaLineRenderer{pool: d.poolStore, genes: d.geneStore, ratio: ratio},
		Store:        d.run.store,
		ManifestPath: d.run.manifestPath,
	}
}

// compilePlan compiles one plan and reports the counts. It never starts a run.
func (d *gachaDeps) compilePlan(ctx context.Context, planID string) (geneengine.CompileResult, error) {
	return d.compileService().CompileAndPersist(ctx, planID)
}
