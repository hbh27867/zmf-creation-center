package spec

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Z15: reverse-parse a legacy Chinese prompt_moss into a Spec draft. The
// parser only extracts fields it can locate deterministically; everything it
// cannot find stays empty and the draft is flagged migration_review_required,
// so a legacy prompt can never compile until a human completes the structured
// fields through the normal Resolve -> Validate -> Compile path.
const PromptMOSSSource = "prompt_moss"

type MigrationReview struct {
	Required bool     `json:"migration_review_required"`
	Missing  []string `json:"missing"`
}

type PromptMOSSDraft struct {
	Source          string            `json:"source"`
	Segments        map[string]string `json:"segments"`
	Audit           TokenAudit        `json:"audit"`
	Draft           map[string]any    `json:"draft"`
	MigrationReview MigrationReview   `json:"migration_review"`
}

var (
	mossSentenceSplit    = regexp.MustCompile(`[。．.!！\n]+`)
	mossClauseGroupSplit = regexp.MustCompile(`[；;]+`)
	mossClauseSplit      = regexp.MustCompile(`[，,]+`)
	mossPositionPhrase   = regexp.MustCompile(`(位于|处在|出现在|置于)([^，,]*?)(?:并|且|而)(.*)$`)
	mossPositionSimple   = regexp.MustCompile(`(位于|处在|出现在|置于)([^，,]*)$`)
	mossMeasure          = regexp.MustCompile(`^(一|两|三|四|几|多|数|群)名(.*?)的?(女子|男子|女人|男人|姑娘|少女|少年|老者|老人|仙人|僧人|道士|士兵|行者|旅人|人物|女将|将军|孩童|书生|公子|王爷|皇帝|皇后|妃子)`)
	mossAgentMarker      = regexp.MustCompile(`(一|两|三|四|几|多|数|群)(名|位|个|只|头|匹|艘|座|辆|峰|团|对|行)`)
	mossLightMarker      = regexp.MustCompile(`光|照明|漫射|逆光|侧光|阴天|日光|烛光|灯笼|月色|阳光|霞|晨|暮|夕|夜色|天光`)
	mossTextureMarker    = regexp.MustCompile(`纹理|质感|材质|绒|鳞|布帛|木器|金属|磨损|釉|漆`)
	mossCompositionMark  = regexp.MustCompile(`框住|包围|前景|中景|远景|纵深|俯瞰|仰视|视角|构图|对称|引导线|裁切|出画|占据|围绕`)
	mossSceneSuffix      = regexp.MustCompile(`(?:下|上|中|前|里|旁|边|间|处|内|外)$`)
)

// ReversePromptMOSS extracts what it can from a legacy prompt. It returns an
// error only for an empty prompt; a prompt that cannot be parsed yields an
// empty draft with migration_review_required=true. The draft never carries the
// raw prompt: nothing here is a free-text bypass.
func ReversePromptMOSS(prompt, title string) (PromptMOSSDraft, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return PromptMOSSDraft{}, invalid("prompt_moss 不能为空", "prompt_moss")
	}
	segments, parts := splitPromptMOSS(prompt)
	draft := map[string]any{}
	if title = strings.TrimSpace(title); title != "" {
		draft["theme_id"] = clipRunes(title, 160)
	}
	if parts.subject != "" {
		draft["hero_subject"] = clipRunes(parts.subject, 160)
	}
	if parts.appearance != "" {
		draft["hero_appearance"] = clipRunes(parts.appearance, 300)
	}
	if parts.action != "" {
		draft["hero_action"] = clipRunes(parts.action, 160)
	}
	if len(parts.environment) > 0 {
		draft["supporting_environment"] = parts.environment
	}
	if parts.position != "" {
		draft["focal_position"] = parts.position
	}
	missing := make([]string, 0, 8)
	for _, field := range append(append([]string{}, recipeRequiredFields...), "style_id", "color_id", "layout_id", "source_asset_ids") {
		if value, ok := draft[field]; !ok || value == "" || value == nil {
			missing = append(missing, field)
		}
	}
	return PromptMOSSDraft{
		Source: PromptMOSSSource, Segments: segments, Audit: AuditTokens(segments, VisibleLen(prompt)), Draft: draft,
		MigrationReview: MigrationReview{Required: len(missing) > 0, Missing: missing},
	}, nil
}

type mossParts struct {
	subject, appearance, action, position, positionText string
	environment                                         []string
}

// splitPromptMOSS mirrors the audit layout: 画质前缀 / 主体 / 环境配角 /
// 构图 / 光线 / 纹理风格. The hero is the first semicolon group of the first
// sentence; its trailing position phrase becomes focal_position.
func splitPromptMOSS(prompt string) (map[string]string, mossParts) {
	segments := map[string]string{}
	var parts mossParts
	body := prompt
	if index := strings.IndexAny(prompt, "：:"); index > 0 && utf8.RuneCountInString(prompt[:index]) <= 40 && !mossAgentMarker.MatchString(prompt[:index]) {
		_, width := utf8.DecodeRuneInString(prompt[index:])
		segments[TokenSegmentPrefix] = strings.TrimSpace(prompt[:index])
		body = strings.TrimSpace(prompt[index+width:])
	}
	var environment, composition, light, texture []string
	sentences := splitByRegexp(mossSentenceSplit, body)
	if len(sentences) > 0 {
		for groupIndex, group := range splitByRegexp(mossClauseGroupSplit, sentences[0]) {
			if groupIndex == 0 {
				var scene string
				parts.subject, parts.appearance, parts.action, parts.position, parts.positionText, scene = parseSubjectClause(group)
				if scene != "" {
					environment = append(environment, scene)
				}
				continue
			}
			environment = append(environment, splitClauses(group)...)
		}
		for _, sentence := range sentences[1:] {
			for _, clause := range splitClauses(sentence) {
				switch {
				case mossLightMarker.MatchString(clause):
					light = append(light, clause)
				case mossTextureMarker.MatchString(clause):
					texture = append(texture, clause)
				case mossCompositionMark.MatchString(clause):
					composition = append(composition, clause)
				default:
					environment = append(environment, clause)
				}
			}
		}
	}
	if parts.positionText != "" {
		composition = append([]string{parts.positionText}, composition...)
	}
	segments[TokenSegmentSubject] = joinNonEmpty([]string{parts.subject, parts.action})
	// An unparseable hero still has to be visible in the audit: the whole
	// opening sentence becomes the subject segment instead of vanishing.
	if segments[TokenSegmentSubject] == "" && len(sentences) > 0 {
		segments[TokenSegmentSubject] = strings.TrimSpace(sentences[0])
	}
	segments[TokenSegmentEnvironment] = strings.Join(environment, "，")
	segments[TokenSegmentComposition] = strings.Join(composition, "，")
	segments[TokenSegmentLight] = strings.Join(light, "，")
	segments[TokenSegmentTexture] = strings.Join(texture, "，")
	parts.environment = make([]string, 0, len(environment))
	for _, clause := range environment {
		if clause = clipRunes(clause, 120); clause != "" {
			parts.environment = append(parts.environment, clause)
		}
		if len(parts.environment) == 3 {
			break
		}
	}
	return segments, parts
}

func splitClauses(sentence string) []string {
	return splitByRegexp(mossClauseSplit, sentence)
}

func splitByRegexp(splitter *regexp.Regexp, value string) []string {
	out := make([]string, 0, 4)
	for _, part := range splitter.Split(value, -1) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func joinNonEmpty(values []string) string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" {
			out = append(out, value)
		}
	}
	return strings.Join(out, "，")
}

// parseSubjectClause splits the hero group into subject, appearance, action,
// the trailing position phrase and a leading scene-setting clause. A clause
// without a recognised "一名…女子/男子…" head yields no subject so nothing
// is invented.
func parseSubjectClause(clause string) (subject, appearance, action, position, positionText, scene string) {
	subclauses := splitClauses(clause)
	if len(subclauses) == 0 {
		return "", "", "", "", "", ""
	}
	if len(subclauses) > 1 && mossSceneSuffix.MatchString(subclauses[0]) && !mossAgentMarker.MatchString(subclauses[0]) {
		scene, subclauses = subclauses[0], subclauses[1:]
	}
	last := subclauses[len(subclauses)-1]
	trailing := ""
	if match := mossPositionPhrase.FindStringSubmatch(last); match != nil {
		position, positionText = mossPosition(match[2]), match[2]
		trailing = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(match[3]), "并"))
		last = strings.TrimSpace(last[:len(last)-len(match[0])])
	} else if match := mossPositionSimple.FindStringSubmatch(last); match != nil {
		position, positionText = mossPosition(match[2]), match[2]
		last = strings.TrimSpace(last[:len(last)-len(match[0])])
	}
	if last == "" {
		subclauses = subclauses[:len(subclauses)-1]
	} else {
		subclauses[len(subclauses)-1] = last
	}
	action = trailing
	agentIndex := -1
	for index, subclause := range subclauses {
		if mossMeasure.MatchString(subclause) {
			agentIndex = index
			break
		}
	}
	if agentIndex < 0 {
		// No recognised hero head: the clause cannot be mapped to a field, so
		// it is left empty and the draft is flagged for migration review.
		return "", "", action, position, positionText, scene
	}
	match := mossMeasure.FindStringSubmatch(subclauses[agentIndex])
	appearance = strings.TrimSuffix(strings.TrimSpace(match[2]), "的")
	subject = match[0]
	rest := strings.TrimSpace(strings.TrimPrefix(subclauses[agentIndex], match[0]))
	// Sub-clauses that are neither the scene nor the recognised hero stay
	// verbatim: they are prepended to the subject rather than guessed.
	subject = joinNonEmpty(append(append([]string{}, subclauses[:agentIndex]...), subject))
	action = joinNonEmpty(append(append(append([]string{}, subclauses[agentIndex+1:]...), rest), action))
	return subject, appearance, action, position, positionText, scene
}

// mossPosition maps a position phrase onto the nine-grid positions. The
// primary anchor (中央/左/右) wins over a secondary offset (偏左/偏右).
func mossPosition(phrase string) string {
	phrase = strings.TrimSpace(phrase)
	switch {
	case strings.Contains(phrase, "中央") || strings.Contains(phrase, "正中") || strings.Contains(phrase, "居中") || strings.Contains(phrase, "中心"):
		return "center"
	case strings.Contains(phrase, "左") && strings.Contains(phrase, "上"):
		return "left_top"
	case strings.Contains(phrase, "左") && strings.Contains(phrase, "下"):
		return "left_bottom"
	case strings.Contains(phrase, "左"):
		return "left"
	case strings.Contains(phrase, "右") && strings.Contains(phrase, "上"):
		return "right_top"
	case strings.Contains(phrase, "右") && strings.Contains(phrase, "下"):
		return "right_bottom"
	case strings.Contains(phrase, "右"):
		return "right"
	case strings.Contains(phrase, "上") || strings.Contains(phrase, "顶部"):
		return "top"
	case strings.Contains(phrase, "下") || strings.Contains(phrase, "底部"):
		return "bottom"
	}
	return ""
}

func clipRunes(value string, limit int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return strings.TrimSpace(string(runes[:limit]))
}
