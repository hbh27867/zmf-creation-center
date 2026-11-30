package spec

import "strings"

// Z16: the compile preview reports the same six segments the legacy
// scripts/audit_prompt_tokens.py measured on prompt_moss. The order is fixed so
// that "第 2 段" is always the subject; the compiler itself emits no quality
// prefix because the technical words are frozen inside the workflow, so that
// segment stays empty for compiled prompts.
const (
	TokenSegmentPrefix      = "prefix"
	TokenSegmentSubject     = "subject"
	TokenSegmentEnvironment = "environment"
	TokenSegmentComposition = "composition"
	TokenSegmentLight       = "light"
	TokenSegmentTexture     = "texture"

	// TokenSubjectIndex is the 1-based position of the subject segment.
	TokenSubjectIndex = 2
	// SubjectThinThreshold is the share below which W_SUBJECT_THIN is raised.
	SubjectThinThreshold = 0.25
	// WarningSubjectThin marks a prompt whose subject segment is underweight.
	WarningSubjectThin = "W_SUBJECT_THIN"
)

var tokenSegmentOrder = []string{
	TokenSegmentPrefix, TokenSegmentSubject, TokenSegmentEnvironment,
	TokenSegmentComposition, TokenSegmentLight, TokenSegmentTexture,
}

var tokenSegmentLabels = map[string]string{
	TokenSegmentPrefix:      "画质前缀",
	TokenSegmentSubject:     "主体",
	TokenSegmentEnvironment: "环境配角",
	TokenSegmentComposition: "构图",
	TokenSegmentLight:       "光线",
	TokenSegmentTexture:     "纹理风格",
}

// TokenSegment is one measured segment of a prompt.
type TokenSegment struct {
	Index int     `json:"index"`
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Chars int     `json:"chars"`
	Share float64 `json:"share"`
}

// TokenAudit is the read-only token accounting shown under the compile
// preview. It never alters the prompt.
type TokenAudit struct {
	Segments    []TokenSegment `json:"segments"`
	TotalChars  int            `json:"total_chars"`
	SubjectIdx  int            `json:"subject_index"`
	SubjectThin float64        `json:"subject_thin_threshold"`
	Warnings    []string       `json:"warnings"`
}

// AuditTokens measures six segment texts against total characters. Empty
// segments are reported with zero chars; total is the visible length of the
// whole prompt so the shares are comparable with Result.Ratios.
func AuditTokens(segments map[string]string, total int) TokenAudit {
	if total < 0 {
		total = 0
	}
	audit := TokenAudit{
		Segments: make([]TokenSegment, 0, len(tokenSegmentOrder)), TotalChars: total,
		SubjectIdx: TokenSubjectIndex, SubjectThin: SubjectThinThreshold, Warnings: []string{},
	}
	for index, key := range tokenSegmentOrder {
		text := strings.TrimSpace(segments[key])
		chars := 0
		if text != "" {
			chars = VisibleLen(text)
		}
		share := 0.0
		if total > 0 {
			share = float64(chars) / float64(total)
		}
		audit.Segments = append(audit.Segments, TokenSegment{Index: index + 1, Key: key, Label: tokenSegmentLabels[key], Chars: chars, Share: share})
	}
	if audit.SubjectShare()+1e-12 < SubjectThinThreshold {
		audit.Warnings = append(audit.Warnings, WarningSubjectThin)
	}
	return audit
}

// SubjectShare is the share of the subject segment (第 2 段).
func (a TokenAudit) SubjectShare() float64 {
	for _, segment := range a.Segments {
		if segment.Key == TokenSegmentSubject {
			return segment.Share
		}
	}
	return 0
}

// HasWarning reports whether code was raised.
func (a TokenAudit) HasWarning(code string) bool {
	for _, warning := range a.Warnings {
		if warning == code {
			return true
		}
	}
	return false
}

// naturalPromptOrder is the order in which compileNatural joins the segments.
var naturalPromptOrder = []string{"subject", "composition", "light", "style", "environment"}

// AuditResult audits a compiled Result. Natural prompts are split back into
// their segments; bbox prompts are measured from the subject and summary
// captions because the prompt itself is JSON.
func AuditResult(result Result) TokenAudit {
	segments := map[string]string{}
	if result.OutputMode == "bbox" {
		if items, ok := result.Layout["items"].([]any); ok && len(items) > 0 {
			if item, ok := items[0].(map[string]any); ok {
				segments[TokenSegmentSubject] = text(item["caption"])
			}
		}
		if summary, ok := result.Layout["summary"].(map[string]any); ok {
			segments[TokenSegmentTexture] = text(summary["caption"])
		}
		return AuditTokens(segments, result.PromptChars)
	}
	parts := strings.Split(result.Prompt, "\n\n")
	for index, part := range parts {
		if index >= len(naturalPromptOrder) {
			break
		}
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		switch naturalPromptOrder[index] {
		case "subject":
			segments[TokenSegmentSubject] = part
		case "composition":
			segments[TokenSegmentComposition] = part
		case "light":
			segments[TokenSegmentLight] = part
		case "style":
			segments[TokenSegmentTexture] = part
		case "environment":
			segments[TokenSegmentEnvironment] = part
		}
	}
	return AuditTokens(segments, result.PromptChars)
}
