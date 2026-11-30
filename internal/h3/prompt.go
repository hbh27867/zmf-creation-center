package h3

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// DeliveryTemplateV1 is frozen. BuildPrompt performs placeholder substitution
// only: it does not append, rewrite, or generate creative prose.
const DeliveryTemplateV1 = `For the target video, at 0.00 seconds into the target video, <Picture 1> (from [Shot 1]) is fully referenced.

integrated_multimodal_description: [Shot 1] {{first_frame_anchor}} Subject lock: {{subject_lock}}. Visual system: {{visual_system}}. Identity anchors: series={{series_id}}, slot={{slot_id}}, image={{image_id}}, orientation={{orientation}}. [Shot 2] {{motion_arc}} Camera movement: {{camera_motion}}. Negative constraints: {{negative_constraints}}.

overall_soundscape: {{overall_soundscape}}

non_diegetic_music: {{non_diegetic_music}}`

// BuildPrompt strictly fills DeliveryTemplateV1. Single-line values and the
// heading denylist prevent a template value from injecting new prompt sections.
func BuildPrompt(fields PromptFields) (string, error) {
	values := map[string]string{
		"first_frame_anchor":   fields.FirstFrameAnchor,
		"subject_lock":         fields.SubjectLock,
		"visual_system":        fields.VisualSystem,
		"series_id":            fields.SeriesID,
		"slot_id":              fields.SlotID,
		"image_id":             fields.ImageID,
		"orientation":          fields.Orientation,
		"motion_arc":           fields.MotionArc,
		"camera_motion":        fields.CameraMotion,
		"negative_constraints": fields.NegativeConstraints,
		"overall_soundscape":   fields.OverallSoundscape,
		"non_diegetic_music":   fields.NonDiegeticMusic,
	}
	for name, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return "", invalid(fmt.Sprintf("prompt_fields.%s is required", name))
		}
		if strings.ContainsAny(value, "\r\n") || strings.Contains(value, "{{") || strings.Contains(value, "}}") {
			return "", invalid(fmt.Sprintf("prompt_fields.%s must be one line without template delimiters", name))
		}
		lower := strings.ToLower(value)
		for _, heading := range []string{"integrated_multimodal_description:", "overall_soundscape:", "non_diegetic_music:", "subject_definitions:", "retention_analysis:"} {
			if strings.Contains(lower, heading) {
				return "", invalid(fmt.Sprintf("prompt_fields.%s cannot inject a prompt heading", name))
			}
		}
		values[name] = value
	}
	if fields.Orientation != string(Landscape) && fields.Orientation != string(Portrait) {
		return "", invalid("prompt_fields.orientation must be landscape or portrait")
	}

	args := make([]string, 0, len(values)*2)
	for name, value := range values {
		args = append(args, "{{"+name+"}}", value)
	}
	prompt := strings.NewReplacer(args...).Replace(DeliveryTemplateV1)
	if strings.Contains(prompt, "{{") || strings.Contains(prompt, "}}") {
		return "", invalid("prompt template contains an unknown placeholder")
	}
	if utf8.RuneCountInString(prompt) > 7000 {
		return "", invalid("H3 prompt exceeds 7000 characters")
	}
	return prompt, nil
}
