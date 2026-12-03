package geneengine

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene"
)

// NegativeBudget caps the merged negative list. The 23-entry frozen baseline
// is always kept in full; only card-specific extras can be trimmed.
//
// The spec text says "22 条基线" while internal/zmf/spec/config.json (the
// baseline the legacy compiler actually emits) holds 23 entries. The engine
// uses the config list verbatim so gacha images cannot drift from the rest of
// the library; see ZMF_GACHA_P4_REPORT.md §7 item 1.
const NegativeBudget = 40

// negativeBaseline is the common frozen baseline, copied verbatim and in order
// from internal/zmf/spec/config.json `negative_base`.
var negativeBaseline = []string{
	"2D anime",
	"cel shading",
	"cartoon face",
	"oversized anime eyes",
	"thick outlines",
	"flat shading",
	"exaggerated facial proportions",
	"mature woman",
	"sharp jawline",
	"prominent cheekbones",
	"heavy makeup",
	"doll-like plastic skin",
	"waxy skin",
	"rigid hair clumps",
	"artificial hair strands",
	"excessive sharpness",
	"harsh contrast",
	"oversaturated colors",
	"flat lighting",
	"cluttered background",
	"multiple characters",
	"text",
	"watermark",
}

// NegativeBaseline returns a copy of the frozen baseline, in spec order.
func NegativeBaseline() []string { return append([]string{}, negativeBaseline...) }

// MergeNegative builds negative_full:
//
//	frozen baseline + subject + costume + background + composition extras
//
// Entries are de-duplicated case-insensitively on their trimmed form, first
// occurrence wins. When the result exceeds NegativeBudget only the trailing
// card-specific entries are dropped; the baseline is never trimmed.
func MergeNegative(layers ...gene.GeneCard) []string {
	merged := make([]string, 0, NegativeBudget)
	seen := make(map[string]struct{}, NegativeBudget)

	add := func(value string) bool {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return true
		}
		key := strings.ToLower(trimmed)
		if _, exists := seen[key]; exists {
			return true
		}
		seen[key] = struct{}{}
		merged = append(merged, trimmed)
		return len(merged) < NegativeBudget
	}

	for _, entry := range negativeBaseline {
		add(entry)
	}
	for _, layer := range layers {
		for _, entry := range layer.NegativeExtra {
			if !add(entry) {
				return merged
			}
		}
	}
	return merged
}

// recomputeBackground writes the five light fields and the environment palette
// from the background source only. No field here is taken from the subject or
// costume card, so the block can never mix sources.
func recomputeBackground(merged *MergedCard, background gene.GeneCard) {
	merged.KeyFamily = background.KeyFamily
	merged.KeyLight = background.KeyLight
	merged.RimLight = background.RimLight
	merged.FillLight = background.FillLight
	merged.Brightest = background.Brightest
	merged.Fx = clone(background.Fx)
	merged.Palette = backgroundPalette(background)
	merged.Recomputed = append(merged.Recomputed, "background_lighting", "background_palette")
}

// recomputeCostumeColors re-applies the costume colours after the environment
// palette is in place, so an environment colour can never overwrite them.
func recomputeCostumeColors(merged *MergedCard, costume gene.GeneCard) {
	merged.CostumeColorMain = costume.CostumeColorMain
	merged.CostumeColorAccent = costume.CostumeColorAccent
	merged.Recomputed = append(merged.Recomputed, "costume_colors")
}

// recomputeSubjectConsistency checks subject_position against face_position.
// The face band (top / middle / bottom) may differ from the subject band by at
// most one step and both values must be known positions. An inconsistent pair
// is rebuilt from composition_source, falling back to center.
func recomputeSubjectConsistency(merged *MergedCard, composition gene.GeneCard) {
	if consistentPositions(merged.SubjectPosition, merged.FacePosition) {
		return
	}
	merged.FacePosition = "center"
	if isPosition(composition.FacePosition) {
		merged.FacePosition = composition.FacePosition
	}
	merged.Recomputed = append(merged.Recomputed, "subject_face_position")
}

// compositionCompatible runs the seven-item check for a solo composition
// replacement. The composition card must agree with the subject layer on shot,
// subject_position, face_position, focal_length, dof and motion_line, and its
// stored ratio must equal the batch ratio.
func compositionCompatible(composition gene.GeneCard, merged MergedCard, batchRatio string) (bool, string) {
	checks := []struct {
		field string
		from  string
		want  string
	}{
		{"shot", composition.Shot, merged.Shot},
		{"subject_position", composition.SubjectPosition, merged.SubjectPosition},
		{"face_position", composition.FacePosition, merged.FacePosition},
		{"focal_length", composition.FocalLength, merged.FocalLength},
		{"dof", composition.Dof, merged.Dof},
		{"motion_line", composition.MotionLine, merged.MotionLine},
		{"ratio", composition.Ratio, batchRatio},
	}
	for _, check := range checks {
		if check.from != check.want {
			return false, fmt.Sprintf("%s: %q != %q", check.field, check.from, check.want)
		}
	}
	return true, ""
}

// positionBands is the nine-token position grid, indexed by band 0..2 from top
// to bottom. It matches spec.positions so a card and the engine agree on the
// vocabulary.
var positionBands = map[string]int{
	"left_top": 0, "top": 0, "right_top": 0,
	"left": 1, "center": 1, "right": 1,
	"left_bottom": 2, "bottom": 2, "right_bottom": 2,
}

func isPosition(value string) bool {
	_, ok := positionBands[value]
	return ok
}

func consistentPositions(subjectPosition, facePosition string) bool {
	subjectBand, okSubject := positionBands[subjectPosition]
	faceBand, okFace := positionBands[facePosition]
	if !okSubject || !okFace {
		return false
	}
	delta := subjectBand - faceBand
	if delta < 0 {
		delta = -delta
	}
	return delta <= 1
}

var hexColor = regexp.MustCompile(`#[0-9a-fA-F]{6}`)

// maxPalette is the palette slot cap: the six strongest environment colours.
const maxPalette = 6

// backgroundPalette collects HEX colours from the background source in a fixed
// field order. The 36-key card has no palette slot (see P3.5 §3.1), so the
// environment palette is recovered from the background layer's own colour
// descriptions; nothing is taken from the subject or costume card.
func backgroundPalette(background gene.GeneCard) []string {
	out := make([]string, 0, maxPalette)
	seen := make(map[string]struct{}, maxPalette)
	fields := []string{
		background.KeyLight, background.RimLight, background.FillLight,
		background.Brightest, background.BgType,
	}
	fields = append(fields, background.BgLayers...)
	for _, field := range fields {
		for _, token := range hexColor.FindAllString(field, -1) {
			key := strings.ToLower(token)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, token)
			if len(out) == maxPalette {
				return out
			}
		}
	}
	return out
}
