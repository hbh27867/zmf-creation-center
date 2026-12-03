package geneengine

import (
	"fmt"
	"strings"
)

// Render-line slot labels, in the fixed MOSS-HF-NL-v2-EN order. The order of
// this slice is the contract: compile walks it once and never reorders.
const (
	slotStyle      = "Style"
	slotSubject    = "Subject"
	slotHair       = "Hair/makeup"
	slotCostume    = "Costume"
	slotLighting   = "Lighting"
	slotCamera     = "Camera"
	slotBackground = "Background"
	slotPalette    = "Palette"
	slotPost       = "Post"
	slotNegative   = "Negative"
)

// SlotLabels returns the ten slot labels in emission order. CompileEN always
// emits them in exactly this order.
func SlotLabels() []string {
	return []string{
		slotStyle, slotSubject, slotHair, slotCostume, slotLighting,
		slotCamera, slotBackground, slotPalette, slotPost, slotNegative,
	}
}

// v2 verified expressions. These three were validated against real output in
// v2 and must survive the rewrite: the film-still style phrase, the lantern
// halo above and behind the head, and a concrete torso angle (carried through
// from the director action verbatim, never paraphrased).
const (
	stylePhrase  = "cinematic film-still, 35mm anamorphic, natural grain, restrained contrast"
	lanternHalo  = "the key light sits above and behind the head, forming a lantern halo around the silhouette"
	postPhrase   = "fine film grain, gentle halation, natural contrast, no digital sharpening"
	maxBgElement = 3
)

// CompileEN renders a merged card as one MOSS-HF-NL-v2-EN line.
//
// The output is deterministic: same input, byte-identical output. There is no
// timestamp, no random source and no map iteration in the path.
func CompileEN(merged MergedCard) (string, error) {
	if strings.TrimSpace(merged.SubjectType) == "" {
		return "", fmt.Errorf("geneengine: subject_type 为空，无法编译")
	}
	if strings.TrimSpace(merged.Ratio) == "" {
		return "", fmt.Errorf("geneengine: ratio 为空，无法编译")
	}

	slots := make([]string, 0, len(SlotLabels()))
	slots = append(slots, slot(slotStyle, stylePhrase))

	subject := joinParts(
		merged.SubjectType,
		"at "+merged.SubjectPosition,
		merged.Shot+" shot",
		merged.Pose,
		merged.Expression,
		merged.Gaze,
		merged.Action,
	)
	slots = append(slots, slot(slotSubject, subject))

	hair := joinParts(
		merged.HairStyle, merged.HairColor, merged.Makeup,
		joinList("head", merged.OrnamentHead),
		joinList("face", merged.OrnamentFace),
	)
	slots = append(slots, slot(slotHair, hair))

	costume := joinParts(
		merged.CostumeOuter, merged.CostumeInner,
		labelValue("main", merged.CostumeColorMain),
		labelValue("accent", merged.CostumeColorAccent),
		strings.Join(merged.Accessory, ", "),
		merged.FabricTexture,
	)
	slots = append(slots, slot(slotCostume, costume))

	lighting := joinParts(
		labelValue("key", merged.KeyLight),
		labelValue("rim", merged.RimLight),
		labelValue("fill", merged.FillLight),
		labelValue("brightest", merged.Brightest),
		labelValue("family", merged.KeyFamily),
		lanternHalo,
	)
	slots = append(slots, slot(slotLighting, lighting))

	camera := joinParts(
		merged.FocalLength,
		labelValue("dof", merged.Dof),
		labelValue("composition", merged.Composition),
		labelValue("motion", merged.MotionLine),
		labelValue("ratio", merged.Ratio),
	)
	slots = append(slots, slot(slotCamera, camera))

	slots = append(slots, slot(slotBackground, backgroundSlot(merged)))
	slots = append(slots, slot(slotPalette, strings.Join(merged.Palette, ", ")))
	slots = append(slots, slot(slotPost, postPhrase))
	slots = append(slots, slot(slotNegative, strings.Join(merged.Negative, ", ")))

	return strings.Join(nonEmptySlots(slots), "; "), nil
}

// backgroundSlot renders at most three environment elements, far to near. The
// card's bg_layers are already ordered by depth; anything past the third is
// truncated. When the layer list is empty the director's allowed elements and
// then bg_type stand in, so the slot is never filled with invented scenery.
func backgroundSlot(merged MergedCard) string {
	elements := merged.BgLayers
	if len(elements) == 0 {
		elements = merged.AllowedElements
	}
	if len(elements) == 0 && merged.BgType != "" {
		return merged.BgType
	}
	depth := []string{"far", "mid", "near"}
	parts := make([]string, 0, maxBgElement)
	for index, element := range elements {
		if index == maxBgElement {
			break
		}
		if trimmed := strings.TrimSpace(element); trimmed != "" {
			parts = append(parts, depth[index]+" "+trimmed)
		}
	}
	return strings.Join(parts, ", ")
}

func slot(label, content string) string {
	if strings.TrimSpace(content) == "" {
		return ""
	}
	return label + ": " + content
}

func nonEmptySlots(slots []string) []string {
	out := make([]string, 0, len(slots))
	for _, item := range slots {
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func labelValue(label, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return label + " " + value
}

func joinList(label string, values []string) string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	return label + " " + strings.Join(cleaned, ", ")
}

func joinParts(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return strings.Join(kept, ", ")
}
