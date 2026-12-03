// Package geneengine merges gene cards into one drawable card, recomputes the
// layers the director left unlocked, and compiles the result into a
// MOSS-HF-NL-v2-EN render line. It also expands seeds and de-duplicates a batch.
//
// It is a separate path from the legacy Chinese six-layer compiler in
// internal/zmf/compile. The gacha flow never calls that package and nothing
// here changes it: the old path stays byte-for-byte identical.
//
// Coupling choice: cards are gene.GeneCard (the 36-key schema of record, so the
// merge cannot drift from the stored shape). The job is a local Job struct
// instead of director.Job because the engine needs the batch aspect ratio,
// which director.Job does not carry; P5/P6 map the director row onto Job at the
// call site.
package geneengine

import (
	"errors"
	"fmt"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene"
)

// Layer names accepted by Job.LockedLayers.
const (
	LayerSubject     = "subject"
	LayerCostume     = "costume"
	LayerBackground  = "background"
	LayerComposition = "composition"
	LayerNarrative   = "narrative"
)

// Error codes taken from the spec error table (§七). No new synonyms.
const (
	CodeComposeIncompatible   = "compose_incompatible"
	CodeDirectorInvalidSource = "director_invalid_source"
	CodeDuplicateRender       = "duplicate_render"
)

// Error is a spec-coded engine error.
type Error struct {
	Code   string
	Detail string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// CodeOf returns the spec code behind err, or "" when err carries none.
func CodeOf(err error) string {
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}
	return ""
}

// Job is the engine's view of one director job. Field semantics follow the P3
// director job row; Ratio is the batch aspect ratio and is the only source of
// the output ratio.
type Job struct {
	JobID             string
	AnchorCardID      string
	SubjectSource     string
	CostumeSource     string
	BackgroundSource  string
	CompositionSource string
	LockedLayers      []string
	Action            string
	AllowedEnv        []string
	StoryShort        string
	SeedCount         int
	Ratio             string
}

// Sources records which card each layer was taken from, for audit.
type Sources struct {
	Subject     string
	Costume     string
	Background  string
	Composition string
}

// MergedCard is the per-job working card: the 36-key projection after layer
// merge and recompute, plus the batch ratio, the environment palette, the
// merged negative list and the audit trail.
//
// Ratio is copied from Job.Ratio only. It is never read from a source card.
type MergedCard struct {
	JobID string

	// 人物层（12）
	SubjectType     string
	SubjectPosition string
	Shot            string
	FacePosition    string
	Pose            string
	Expression      string
	Gaze            string
	HairStyle       string
	HairColor       string
	Makeup          string
	OrnamentHead    []string
	OrnamentFace    []string

	// 服饰层（6）
	CostumeOuter       string
	CostumeInner       string
	CostumeColorMain   string
	CostumeColorAccent string
	Accessory          []string
	FabricTexture      string

	// 背景层（9）
	BgType    string
	BgLayers  []string
	BgSplit   string
	KeyFamily string
	KeyLight  string
	RimLight  string
	FillLight string
	Brightest string
	Fx        []string

	// 构图层（4；ratio 单列）
	Composition string
	FocalLength string
	Dof         string
	MotionLine  string

	// 叙事层
	Mood            string
	StoryShort      string
	AllowedElements []string

	// 批次画幅
	Ratio string

	// 编译附属
	Action   string
	Palette  []string
	Negative []string

	// 审计
	Sources      Sources
	LockedLayers []string
	Codes        []string
	Recomputed   []string
}

// MergeLayers builds one drawable card from a job and its source cards.
//
// Layer rules (spec P4 table):
//   - subject / costume follow the locked layer and are locked by default;
//     their fields are copied from the source verbatim, never normalised.
//   - background changes by default and is carried as a block; its five
//     lighting fields and the palette are written by recompute.go.
//   - composition follows the subject layer unless the job names a different
//     composition source, which then has to pass the seven-item compatibility
//     check.
//   - mood follows the background card, story comes from the director.
//   - ratio comes from the batch (Job.Ratio), never from a source card.
func MergeLayers(job Job, cards map[string]gene.GeneCard) (MergedCard, error) {
	if strings.TrimSpace(job.JobID) == "" {
		return MergedCard{}, fmt.Errorf("geneengine: job_id 不能为空")
	}
	if strings.TrimSpace(job.Ratio) == "" {
		return MergedCard{}, fmt.Errorf("geneengine: 批次画幅 ratio 不能为空")
	}

	subjectID := firstNonEmpty(job.SubjectSource, job.AnchorCardID)
	if subjectID == "" {
		return MergedCard{}, &Error{Code: CodeDirectorInvalidSource, Detail: "subject_source 与 anchor_card_id 均为空"}
	}
	costumeID := firstNonEmpty(job.CostumeSource, subjectID)
	backgroundID := firstNonEmpty(job.BackgroundSource, subjectID)
	compositionID := firstNonEmpty(job.CompositionSource, subjectID)

	subjectCard, err := lookup(cards, subjectID, "subject_source")
	if err != nil {
		return MergedCard{}, err
	}
	costumeCard, err := lookup(cards, costumeID, "costume_source")
	if err != nil {
		return MergedCard{}, err
	}
	backgroundCard, err := lookup(cards, backgroundID, "background_source")
	if err != nil {
		return MergedCard{}, err
	}
	compositionCard, err := lookup(cards, compositionID, "composition_source")
	if err != nil {
		return MergedCard{}, err
	}

	// The subject layer is the base: every 36-key field starts there.
	merged := fromCard(subjectCard)
	merged.JobID = job.JobID
	merged.Action = job.Action
	merged.LockedLayers = append([]string{}, job.LockedLayers...)
	merged.Sources = Sources{
		Subject: subjectID, Costume: costumeID,
		Background: backgroundID, Composition: compositionID,
	}

	// Costume layer: locked by default, copied verbatim from its source.
	merged.CostumeOuter = costumeCard.CostumeOuter
	merged.CostumeInner = costumeCard.CostumeInner
	merged.CostumeColorMain = costumeCard.CostumeColorMain
	merged.CostumeColorAccent = costumeCard.CostumeColorAccent
	merged.Accessory = clone(costumeCard.Accessory)
	merged.FabricTexture = costumeCard.FabricTexture

	// Background layer: the structural block; lighting and palette follow in
	// recomputeBackground so the five light fields can never mix sources.
	merged.BgType = backgroundCard.BgType
	merged.BgLayers = clone(backgroundCard.BgLayers)
	merged.BgSplit = backgroundCard.BgSplit
	recomputeBackground(&merged, backgroundCard)

	// Costume colours are re-applied after the environment palette exists, so
	// an environment colour can never overwrite them.
	recomputeCostumeColors(&merged, costumeCard)

	// Subject layer: when it is unlocked the person changed, so position and
	// face have to be checked for consistency. A locked layer is copied
	// verbatim and is never corrected.
	if !locked(job.LockedLayers, LayerSubject) {
		recomputeSubjectConsistency(&merged, compositionCard)
	}

	// Composition layer: follows the subject by default; a solo replacement
	// must pass the seven-item check or it falls back to the subject layer.
	switch {
	case compositionID == subjectID:
		merged.Composition = compositionCard.Composition
		merged.FocalLength = compositionCard.FocalLength
		merged.Dof = compositionCard.Dof
		merged.MotionLine = compositionCard.MotionLine
	case locked(job.LockedLayers, LayerComposition):
		merged.Composition = compositionCard.Composition
		merged.FocalLength = compositionCard.FocalLength
		merged.Dof = compositionCard.Dof
		merged.MotionLine = compositionCard.MotionLine
		merged.Recomputed = append(merged.Recomputed, "composition_locked")
	default:
		if ok, detail := compositionCompatible(compositionCard, merged, job.Ratio); ok {
			merged.Composition = compositionCard.Composition
			merged.FocalLength = compositionCard.FocalLength
			merged.Dof = compositionCard.Dof
			merged.MotionLine = compositionCard.MotionLine
			merged.Recomputed = append(merged.Recomputed, "composition_solo")
		} else {
			merged.Composition = subjectCard.Composition
			merged.FocalLength = subjectCard.FocalLength
			merged.Dof = subjectCard.Dof
			merged.MotionLine = subjectCard.MotionLine
			merged.Codes = append(merged.Codes, CodeComposeIncompatible)
			merged.Recomputed = append(merged.Recomputed, "composition_fallback_subject:"+detail)
		}
	}

	// Narrative layer: mood follows the background, story is regenerated by
	// the director and never copied from a card.
	merged.Mood = backgroundCard.Mood
	merged.StoryShort = firstNonEmpty(job.StoryShort, backgroundCard.StoryShort)
	if len(job.AllowedEnv) > 0 {
		merged.AllowedElements = append([]string{}, job.AllowedEnv...)
	} else {
		merged.AllowedElements = clone(backgroundCard.AllowedElements)
	}

	// Batch ratio: the only ratio source. Overwrites whatever the base card had.
	merged.Ratio = job.Ratio

	merged.Negative = MergeNegative(subjectCard, costumeCard, backgroundCard, compositionCard)

	return merged, nil
}

// HasCode reports whether the merged card carries a spec code.
func (m MergedCard) HasCode(code string) bool {
	for _, item := range m.Codes {
		if item == code {
			return true
		}
	}
	return false
}

func lookup(cards map[string]gene.GeneCard, id, field string) (gene.GeneCard, error) {
	card, ok := cards[id]
	if !ok {
		return gene.GeneCard{}, &Error{
			Code:   CodeDirectorInvalidSource,
			Detail: fmt.Sprintf("%s 引用的卡 %q 不在活跃卡池", field, id),
		}
	}
	return card, nil
}

// fromCard copies the 36 keys of a card into the working shape. ratio is
// deliberately not copied (batch decides it) and negative_extra is not copied
// (it is merged by MergeNegative).
func fromCard(card gene.GeneCard) MergedCard {
	return MergedCard{
		SubjectType: card.SubjectType, SubjectPosition: card.SubjectPosition,
		Shot: card.Shot, FacePosition: card.FacePosition, Pose: card.Pose,
		Expression: card.Expression, Gaze: card.Gaze,
		HairStyle: card.HairStyle, HairColor: card.HairColor, Makeup: card.Makeup,
		OrnamentHead: clone(card.OrnamentHead), OrnamentFace: clone(card.OrnamentFace),

		CostumeOuter: card.CostumeOuter, CostumeInner: card.CostumeInner,
		CostumeColorMain: card.CostumeColorMain, CostumeColorAccent: card.CostumeColorAccent,
		Accessory: clone(card.Accessory), FabricTexture: card.FabricTexture,

		BgType: card.BgType, BgLayers: clone(card.BgLayers), BgSplit: card.BgSplit,
		KeyFamily: card.KeyFamily, KeyLight: card.KeyLight, RimLight: card.RimLight,
		FillLight: card.FillLight, Brightest: card.Brightest, Fx: clone(card.Fx),

		Composition: card.Composition, FocalLength: card.FocalLength,
		Dof: card.Dof, MotionLine: card.MotionLine,

		Mood: card.Mood, StoryShort: card.StoryShort,
		AllowedElements: clone(card.AllowedElements),
	}
}

func locked(layers []string, name string) bool {
	for _, layer := range layers {
		if strings.TrimSpace(layer) == name {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func clone(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string{}, values...)
}
