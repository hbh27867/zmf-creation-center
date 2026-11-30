package spec

import (
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"golang.org/x/text/unicode/norm"
)

//go:embed config.json
var configFS embed.FS

const CompilerVersion = "ZMF-WPS-2.0.1"

var positions = []string{"left_top", "top", "right_top", "left", "center", "right", "left_bottom", "bottom", "right_bottom"}
var requiredFields = []string{
	"theme_id", "hero_subject", "hero_appearance", "hero_action", "hero_relation",
	"focal_scale", "focal_position", "visual_hook", "layout_id", "color_id", "lamp",
	"style_id", "quiet_zone", "supporting_environment", "conditional_avoid",
	"recipe_id", "pool_revision", "compiler_version", "model_profile_hash", "source_data_hash", "source_asset_ids",
}
var recipeRequiredFields = []string{"hero_subject", "hero_action", "hero_relation", "visual_hook"}
var forbiddenMarkers = []string{
	"16:9", "9:16", "21:9", "obscured", "uncertain", "hidden", "camera orbit", "one beat",
	"被遮挡", "不确定", "隐藏", "镜头环绕", "一个节拍",
}
var negativeMarkers = []string{
	"不要", "不准", "禁止", "不能", "不把", "不描", "不补", "不额外", "不引入",
	"只保留", "不得", "不应", "严禁", "避免", "避开", "没有", "无题字", "无水印",
	"multiple characters", "mature woman", "cluttered background", "no text", "without text", "no watermark",
}
var rejectionReasons = []string{
	"重复", "无效风景", "背景抢主体", "主体太小", "主体错误", "动作错误", "构图普通",
	"色彩失败", "国风不足", "风格漂移", "人物异常", "材质廉价", "缺视觉钩子", "留白不合格", "分辨率或画质不足",
}
var methodologyColors = map[string][4]string{
	"C-37": {"仙金蓝", "暖金侧逆光勾亮主体轮廓", "靛蓝夜空冷调", "深青绿约占三成"},
	"C-38": {"妖夜橙", "暖橙灯笼光自下方照亮主体", "深蓝夜空", "蓝黑约占三成"},
	"C-39": {"冥暗红", "熔岩与火光的自发光暖橙", "炭黑与暗青环境", "焦黑约占四成"},
	"C-40": {"水乡青绿", "明亮日光自上方漫射", "蓝绿水色反射环境", "暗部约占四分之一"},
	"C-41": {"红金撞色", "暖金侧光照亮主体", "深蓝或暗红背景", "深红褐约占两成半"},
	"C-42": {"暮色青橙", "暖橙烛光自下方照亮主体", "暮色青蓝环境", "蓝黑约占三成"},
}
var methodologyLayouts = map[string][2]string{
	"ZL-001": {"对称纵深", "中轴线上主体、道路或门楼笔直延伸向透视灭点，两侧元素严格镜像对称，纵深层次沿中轴递进"},
	"ZL-002": {"横铺全景", "大场景沿水平方向横向铺展，散点透视排布元素，左右边角自然裁切，视线横向扫读"},
	"ZL-003": {"大景小人", "巨型的建筑、奇观或自然元素占据画面主体，人物以极小比例点缀其间，占比约一成"},
	"ZL-004": {"近景特写", "人物头像或半身近景占画面主体，浅景深把背景虚化成色块，面部细节与情绪成为视觉核心"},
	"ZL-005": {"俯瞰全景", "高角度俯瞰视角，地面元素的水平布局与图案感成为画面主体，透视向远处收敛"},
	"ZL-006": {"跟拍背影", "镜头跟随主体背影前行，背影居画面中轴或一侧，前方景物构成纵深引导线"},
	"ZL-007": {"POV 第一人称", "第一人称主观镜头，画面边缘出现观者自己的手部或身体前景，所见即所感"},
	"ZL-008": {"环形漩涡", "云层、水流或绸带卷成巨大的环形或漩涡，环绕画面中心，中心点承载主体或透视灭点"},
	"ZL-009": {"上下分层", "画面被水平线或水面分为上下两个世界，上层天界或建筑，下层倒影或暗域"},
	"ZL-010": {"框架构图", "利用门洞、窗框或巨构的开口作为画框，框内是主体或远景，框外框架结构形成遮挡与纵深"},
}
var traitFilter = regexp.MustCompile(`适用于|适配|不建议|常用于|可用作|策展|创作备注`)
var whitespace = regexp.MustCompile(`\s+`)
var lowercaseHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Config struct {
	SchemaVersion       int                `json:"schema_version"`
	CompilerVersion     string             `json:"compiler_version"`
	SubjectMinRatio     float64            `json:"subject_min_ratio"`
	EnvironmentMaxRatio float64            `json:"environment_max_ratio"`
	MaxPromptChars      int                `json:"max_prompt_chars"`
	MaxEnvironmentItems int                `json:"max_environment_items"`
	DefaultOutputMode   string             `json:"default_output_mode"`
	OutputModeStatus    string             `json:"output_mode_status"`
	BBoxCanvas          []int              `json:"bbox_canvas"`
	BBoxYAxis           string             `json:"bbox_y_axis"`
	BBoxWidthRatios     map[string]float64 `json:"bbox_width_ratios"`
	NegativeBase        string             `json:"negative_base"`
}

func LoadConfig() (Config, error) {
	raw, err := configFS.ReadFile("config.json")
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, err
	}
	if cfg.CompilerVersion != CompilerVersion {
		return Config{}, fmt.Errorf("编译器配置版本无效")
	}
	return cfg, nil
}

type Error struct {
	Message   string
	Code      string
	Field     string
	SourceIDs []string
}

func (e *Error) Error() string { return e.Message }

func invalid(message, field string) error {
	return &Error{Message: message, Code: "invalid_spec", Field: field, SourceIDs: []string{}}
}

func CleanText(value any, field string, limit int) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", invalid(field+" 必须是字符串", "")
	}
	text = strings.TrimFunc(norm.NFKC.String(text), pythonSpace)
	text = whitespace.ReplaceAllString(text, " ")
	if text == "" {
		return "", invalid(field+" 不能为空", "")
	}
	if utf8.RuneCountInString(text) > limit {
		return "", invalid(fmt.Sprintf("%s 超过 %d 字符", field, limit), "")
	}
	lowered := strings.ToLower(text)
	for _, marker := range negativeMarkers {
		if strings.Contains(lowered, strings.ToLower(marker)) {
			return "", invalid(field+" 含否定语义，请改写为正向肯定句", "")
		}
	}
	return strings.TrimRight(text, "。！？；;,.!"), nil
}

func pythonSpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

func VisibleLen(text string) int {
	return utf8.RuneCountInString(whitespace.ReplaceAllString(text, ""))
}

func Validate(input map[string]any, hub *catalog.Hub, expectedModelHash string, checkContract bool) (map[string]any, error) {
	if input == nil {
		return nil, invalid("WallpaperSpec 必须是 JSON 对象", "")
	}
	missing := make([]string, 0)
	for _, field := range requiredFields {
		if _, ok := input[field]; !ok {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		return nil, &Error{Message: "WallpaperSpec 缺字段：" + strings.Join(missing, ", "), Code: "missing_fields", Field: missing[0], SourceIDs: []string{}}
	}
	clean := cloneMap(input)
	// catalog_mode is optional so pre-dual-catalog specs keep validating; the
	// only permitted difference between A/B arms is where the spec derives from.
	mode := text(clean["catalog_mode"])
	if mode == "" {
		mode = "legacy_recipe"
	}
	if mode != "legacy_recipe" && mode != "v3" {
		return nil, invalid("catalog_mode 必须是 legacy_recipe 或 v3", "catalog_mode")
	}
	clean["catalog_mode"] = mode
	for _, field := range []string{
		"theme_id", "hero_subject", "hero_appearance", "hero_action", "hero_relation",
		"visual_hook", "layout_id", "color_id", "style_id", "quiet_zone", "recipe_id", "pool_revision",
	} {
		limit := 160
		if field == "hero_appearance" || field == "visual_hook" {
			limit = 300
		}
		value, err := CleanText(clean[field], field, limit)
		if err != nil {
			return nil, err
		}
		clean[field] = value
	}
	if clean["compiler_version"] != CompilerVersion {
		return nil, invalid("compiler_version 必须是 "+CompilerVersion, "compiler_version")
	}
	for _, field := range []string{"model_profile_hash", "source_data_hash"} {
		value, ok := clean[field].(string)
		if !ok || !lowercaseHash.MatchString(value) {
			return nil, invalid(field+" 必须是 64 位小写 SHA-256", field)
		}
	}
	scale, ok := number(clean["focal_scale"])
	if !ok || scale <= 0 || scale > 100 {
		return nil, invalid("focal_scale 必须是 0–100 的数值", "focal_scale")
	}
	if !contains(positions, text(clean["focal_position"])) {
		return nil, invalid("focal_position 必须是九宫格位置", "focal_position")
	}
	if !contains(positions, text(clean["quiet_zone"])) {
		return nil, invalid("quiet_zone 必须是九宫格位置", "quiet_zone")
	}
	if _, ok := methodologyColors[text(clean["color_id"])]; !ok && findRow(hub, "COLORS", "id", text(clean["color_id"])) == nil {
		return nil, invalid("未知色彩 ID："+text(clean["color_id"]), "color_id")
	}
	if _, ok := methodologyLayouts[text(clean["layout_id"])]; !ok && findRow(hub, "LAYOUTS", "id", text(clean["layout_id"])) == nil {
		return nil, invalid("未知构图 ID："+text(clean["layout_id"]), "layout_id")
	}
	for _, field := range []string{"supporting_environment", "conditional_avoid"} {
		rows, ok := clean[field].([]any)
		if !ok || len(rows) > 3 {
			message := field + " 必须是最多 3 项的数组"
			if field == "conditional_avoid" {
				message = field + " 必须是最多 3 项的正向限定数组"
			}
			return nil, invalid(message, field)
		}
		values := make([]any, 0, len(rows))
		seen := map[string]bool{}
		for i, row := range rows {
			value, err := CleanText(row, fmt.Sprintf("%s[%d]", field, i), 120)
			if err != nil {
				return nil, err
			}
			if seen[value] {
				return nil, invalid(field+" 不能重复", field)
			}
			seen[value] = true
			values = append(values, value)
		}
		clean[field] = values
	}
	sourceRows, ok := clean["source_asset_ids"].([]any)
	if !ok || len(sourceRows) == 0 {
		return nil, invalid("source_asset_ids 必须是非空数组", "source_asset_ids")
	}
	sourceIDs := make([]any, 0, len(sourceRows))
	seenSources := map[string]bool{}
	for i, row := range sourceRows {
		value, err := CleanText(row, fmt.Sprintf("source_asset_ids[%d]", i), 160)
		if err != nil {
			return nil, err
		}
		if seenSources[value] {
			return nil, invalid("source_asset_ids 不能重复", "source_asset_ids")
		}
		seenSources[value] = true
		sourceIDs = append(sourceIDs, value)
	}
	clean["source_asset_ids"] = sourceIDs
	if mode, exists := clean["output_mode"]; exists && mode != nil && mode != "natural" && mode != "bbox" {
		return nil, invalid("output_mode 必须是 natural 或 bbox", "output_mode")
	}
	if checkContract {
		if expectedPool := text(hub.Data["POOL_REVISION"]); expectedPool != "" && text(clean["pool_revision"]) != expectedPool {
			return nil, invalid("pool_revision 与当前配置不一致", "pool_revision")
		}
		sourceHash, err := hub.SourceDataHash()
		if err != nil {
			return nil, err
		}
		if text(clean["source_data_hash"]) != sourceHash {
			return nil, invalid("source_data_hash 与当前数据源不一致", "source_data_hash")
		}
		if expectedModelHash != "" && text(clean["model_profile_hash"]) != expectedModelHash {
			return nil, invalid("model_profile_hash 与冻结模型档案不一致", "model_profile_hash")
		}
	}
	lamp, err := resolveLamp(hub, text(clean["color_id"]), clean["lamp"])
	if err != nil {
		return nil, err
	}
	clean["lamp"] = lamp
	return clean, nil
}

func resolveLamp(hub *catalog.Hub, colorID string, supplied any) ([]any, error) {
	if supplied == nil {
		if row := findRow(hub, "COLORS", "id", colorID); row != nil {
			lamps, _ := hub.Data["LAMP"].(map[string]any)
			if values, ok := lamps[colorID].([]any); ok {
				if len(values) >= 5 && text(values[1]) == "" && text(values[2]) == "" {
					description, err := CleanText(values[0], "lamp[0]", 120)
					if err != nil {
						return nil, err
					}
					return []any{description, "环境光服从上述明暗分布", "暗部延续上述明暗关系"}, nil
				}
				out := make([]any, 0, 3)
				for i, value := range values[:min(3, len(values))] {
					clean, err := CleanText(value, fmt.Sprintf("lamp[%d]", i), 120)
					if err != nil {
						return nil, err
					}
					out = append(out, clean)
				}
				if len(out) == 3 {
					return out, nil
				}
			}
		}
		if fallback, ok := methodologyColors[colorID]; ok {
			return []any{fallback[1], fallback[2], fallback[3]}, nil
		}
		return nil, invalid("色彩 "+colorID+" 缺少灯锁三元组", "lamp")
	}
	values, ok := supplied.([]any)
	if !ok || len(values) != 3 {
		return nil, invalid("lamp 必须是主光、环境、暗部占比三元组", "lamp")
	}
	out := make([]any, 0, 3)
	for i, value := range values {
		clean, err := CleanText(value, fmt.Sprintf("lamp[%d]", i), 120)
		if err != nil {
			return nil, err
		}
		out = append(out, clean)
	}
	return out, nil
}

func Style(hub *catalog.Hub, styleID string) (string, error) {
	row := findRow(hub, "STYLES", "number", styleID)
	if row == nil {
		return "", invalid("未知风格 ID："+styleID, "style_id")
	}
	if catalog.IsBlockedStyle(styleID) {
		return "", invalid("风格 "+styleID+" 已移出壁纸生产池", "style_id")
	}
	traits := positiveTraits(text(row["traits"]))
	if traits == "" {
		return "", invalid("风格 "+styleID+" 缺少可用正向媒介机制", "style_id")
	}
	return traits, nil
}

func positiveTraits(value string) string {
	parts := regexp.MustCompile(`[。；;\n]+`).Split(value, -1)
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.Trim(part, " ，,")
		if part == "" || traitFilter.MatchString(part) {
			continue
		}
		lowered := strings.ToLower(part)
		blocked := false
		for _, marker := range negativeMarkers {
			if strings.Contains(lowered, strings.ToLower(marker)) {
				blocked = true
				break
			}
		}
		if !blocked {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "；")
}

func layout(hub *catalog.Hub, id string) (string, error) {
	if row := findRow(hub, "LAYOUTS", "id", id); row != nil && text(row["mechanism"]) != "" {
		return text(row["mechanism"]), nil
	}
	if fallback, ok := methodologyLayouts[id]; ok {
		return fallback[1], nil
	}
	return "", invalid("未知构图 ID："+id, "layout_id")
}

func shorten(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	head := string(runes[:limit])
	cut := -1
	for _, marker := range []string{"，", "；", "。", ",", ";"} {
		if index := strings.LastIndex(head, marker); index > cut {
			cut = index
		}
	}
	if cut >= limit/2 {
		return strings.TrimRight(string([]rune(head[:cut])), "，,；;。 ")
	}
	return head
}

type Result struct {
	Prompt          string             `json:"prompt"`
	Spec            map[string]any     `json:"spec"`
	PromptChars     int                `json:"prompt_chars"`
	SegmentChars    map[string]*int    `json:"segment_chars"`
	Ratios          map[string]float64 `json:"ratios"`
	OutputMode      string             `json:"output_mode"`
	Layout          map[string]any     `json:"layout"`
	NegativePrompt  string             `json:"negative_prompt"`
	NegativeRemoved []string           `json:"negative_removed"`
	CompilerVersion string             `json:"compiler_version"`
}

func Compile(input map[string]any, hub *catalog.Hub, expectedModelHash, outputMode string, checkContract bool) (Result, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return Result{}, err
	}
	clean, err := Validate(input, hub, expectedModelHash, checkContract)
	if err != nil {
		return Result{}, err
	}
	mode := outputMode
	if mode == "" {
		mode = text(clean["output_mode"])
	}
	if mode == "" {
		mode = cfg.DefaultOutputMode
	}
	if mode != "natural" && mode != "bbox" {
		return Result{}, invalid("output_mode 必须是 natural 或 bbox", "output_mode")
	}
	clean["output_mode"] = mode
	var prompt string
	var segments map[string]any
	var ratios map[string]float64
	var bboxLayout map[string]any
	if mode == "bbox" {
		prompt, bboxLayout, ratios, err = compileBBox(clean, hub, cfg)
		segments = map[string]any{"bbox": bboxLayout}
		if err == nil {
			clean["supporting_environment"] = clean["supporting_environment"].([]any)[:min(1, len(clean["supporting_environment"].([]any)))]
		}
	} else {
		var environment []any
		prompt, segments, ratios, environment, err = compileNatural(clean, hub, cfg)
		if err == nil {
			clean["supporting_environment"] = environment
		}
	}
	if err != nil {
		return Result{}, err
	}
	negative, removed, err := NegativePrompt(clean, hub, cfg.NegativeBase)
	if err != nil {
		return Result{}, err
	}
	segmentChars := map[string]*int{}
	for key, value := range segments {
		if text, ok := value.(string); ok {
			length := VisibleLen(text)
			segmentChars[key] = &length
		} else {
			segmentChars[key] = nil
		}
	}
	return Result{
		Prompt: prompt, Spec: clean, PromptChars: VisibleLen(prompt), SegmentChars: segmentChars,
		Ratios: ratios, OutputMode: mode, Layout: bboxLayout, NegativePrompt: negative,
		NegativeRemoved: removed, CompilerVersion: CompilerVersion,
	}, nil
}

func compileNatural(clean map[string]any, hub *catalog.Hub, cfg Config) (string, map[string]any, map[string]float64, []any, error) {
	environment := clean["supporting_environment"].([]any)
	variants := [][]any{environment}
	if len(environment) > 0 {
		variants = append(variants, environment[:max(1, (len(environment)+1)/2)])
	}
	variants = append(variants, []any{})
	var lastTotal, lastSubject, lastEnvironment float64
	for _, env := range variants {
		for _, detail := range []string{"full", "short", "minimal"} {
			segments, err := naturalSegments(clean, hub, detail, env)
			if err != nil {
				return "", nil, nil, nil, err
			}
			parts := make([]string, 0, 5)
			for _, key := range []string{"subject", "composition", "light", "style", "environment"} {
				if value := text(segments[key]); value != "" {
					parts = append(parts, value)
				}
			}
			prompt := strings.Join(parts, "\n\n")
			total := VisibleLen(prompt)
			subjectRatio, environmentRatio := 0.0, 0.0
			if total > 0 {
				subjectRatio = float64(VisibleLen(text(segments["subject"]))) / float64(total)
				environmentRatio = float64(VisibleLen(text(segments["environment"]))) / float64(total)
			}
			lastTotal, lastSubject, lastEnvironment = float64(total), subjectRatio, environmentRatio
			if total > cfg.MaxPromptChars || subjectRatio+1e-12 < cfg.SubjectMinRatio || environmentRatio > cfg.EnvironmentMaxRatio+1e-12 {
				continue
			}
			lowered := strings.ToLower(prompt)
			for _, marker := range forbiddenMarkers {
				if strings.Contains(lowered, strings.ToLower(marker)) {
					return "", nil, nil, nil, &Error{Message: "编译结果含禁用句式：" + marker, Code: "forbidden_phrase", Field: "prompt"}
				}
			}
			return prompt, segments, map[string]float64{"subject": subjectRatio, "environment": environmentRatio}, env, nil
		}
	}
	return "", nil, nil, nil, &Error{
		Message: fmt.Sprintf("预算冲突：最短候选 %.0f 字，主体 %.1f%%，环境 %.1f%%；要求主体≥%.0f%%、环境≤%.0f%%、总长≤%d",
			lastTotal, lastSubject*100, lastEnvironment*100, cfg.SubjectMinRatio*100, cfg.EnvironmentMaxRatio*100, cfg.MaxPromptChars),
		Code: "budget_conflict", Field: "hero_appearance", SourceIDs: sourceIDs(clean),
	}
}

func naturalSegments(clean map[string]any, hub *catalog.Hub, detail string, environment []any) (map[string]any, error) {
	limits := map[string][4]int{"full": {70, 70, 100, 120}, "short": {50, 50, 70, 80}, "minimal": {20, 20, 25, 25}}
	layoutLimit, styleLimit, hookLimit, conditionLimit := limits[detail][0], limits[detail][1], limits[detail][2], limits[detail][3]
	layoutText, err := layout(hub, text(clean["layout_id"]))
	if err != nil {
		return nil, err
	}
	styleText, err := Style(hub, text(clean["style_id"]))
	if err != nil {
		return nil, err
	}
	layoutText = shorten(layoutText, layoutLimit)
	styleText = shorten(styleText, styleLimit)
	hook := shorten(text(clean["visual_hook"]), hookLimit)
	lamps := clean["lamp"].([]any)
	keyLight, ambient, shadow := text(lamps[0]), text(lamps[1]), text(lamps[2])
	colorName := text(clean["color_id"])
	if row := findRow(hub, "COLORS", "id", colorName); row != nil {
		colorName = text(row["name_zh"])
		if colorName == "" {
			colorName = text(row["name"])
		}
	} else if fallback, ok := methodologyColors[colorName]; ok {
		colorName = fallback[0]
	}
	scale := formatNumber(clean["focal_scale"])
	subject := fmt.Sprintf("%s，%s；%s，%s。", text(clean["hero_subject"]), text(clean["hero_appearance"]), text(clean["hero_action"]), text(clean["hero_relation"]))
	var composition, light, finish string
	if detail == "minimal" {
		keyLight, ambient, shadow = shorten(keyLight, 18), shorten(ambient, 18), shorten(shadow, 18)
		composition = fmt.Sprintf("%s；%s，主体占画高%s%%，安静区%s。", layoutText, text(clean["focal_position"]), scale, text(clean["quiet_zone"]))
		light = fmt.Sprintf("%s；%s；%s。", keyLight, ambient, shadow)
		finish = fmt.Sprintf("%s；%s。", styleText, hook)
	} else {
		composition = fmt.Sprintf("%s；主体位于%s，占画高%s%%，安静区位于%s。", layoutText, text(clean["focal_position"]), scale, text(clean["quiet_zone"]))
		light = fmt.Sprintf("主光%s；环境%s；暗部%s。色板统一为%s。", keyLight, ambient, shadow, colorName)
		finish = fmt.Sprintf("横画幅东方幻想世界。%s。视觉钩子：%s。", styleText, hook)
	}
	conditions := joinStrings(clean["conditional_avoid"], "；")
	if conditions != "" {
		finish += shorten(conditions, conditionLimit) + "。"
	}
	envText := ""
	if len(environment) > 0 {
		envText = "环境仅取" + joinStrings(environment, "、") + "，远景沉入焦外。"
	}
	return map[string]any{"subject": subject, "composition": composition, "light": light, "style": finish, "environment": envText}, nil
}

func compileBBox(clean map[string]any, hub *catalog.Hub, cfg Config) (string, map[string]any, map[string]float64, error) {
	bbox, _ := bboxLayout(clean, cfg)
	segments, err := naturalSegments(clean, hub, "minimal", clean["supporting_environment"].([]any)[:min(1, len(clean["supporting_environment"].([]any)))])
	if err != nil {
		return "", nil, nil, err
	}
	subjectCaption := text(segments["subject"])
	summaryParts := make([]string, 0, 4)
	for _, key := range []string{"composition", "light", "style", "environment"} {
		if value := text(segments[key]); value != "" {
			summaryParts = append(summaryParts, value)
		}
	}
	summaryCaption := strings.Join(summaryParts, "；")
	for _, limits := range [][2]int{{180, 140}, {140, 100}, {100, 70}, {70, 45}} {
		layout := map[string]any{
			"summary":          map[string]any{"meta": []any{"wallpaper"}, "canvas": "single", "caption": shorten(summaryCaption, limits[1])},
			"items":            []any{map[string]any{"label": "object", "caption": shorten(subjectCaption, limits[0]), "bbox": bbox}},
			"bbox_coord_space": "abs_centralized", "bbox_format": "yxyx",
		}
		promptBytes, err := catalog.CanonicalJSON(layout, false)
		if err != nil {
			return "", nil, nil, err
		}
		prompt := string(promptBytes)
		if VisibleLen(prompt) > cfg.MaxPromptChars {
			continue
		}
		subjectLength := VisibleLen(text(layout["items"].([]any)[0].(map[string]any)["caption"]))
		summaryLength := VisibleLen(text(layout["summary"].(map[string]any)["caption"]))
		total := subjectLength + summaryLength
		subjectRatio, environmentRatio := 0.0, 0.0
		if total > 0 {
			subjectRatio = float64(subjectLength) / float64(total)
			environmentRatio = float64(VisibleLen(text(segments["environment"]))) / float64(total)
		}
		if subjectRatio+1e-12 < cfg.SubjectMinRatio || environmentRatio > cfg.EnvironmentMaxRatio+1e-12 {
			continue
		}
		return prompt, layout, map[string]float64{"subject": subjectRatio, "environment": environmentRatio}, nil
	}
	return "", nil, nil, &Error{Message: "bbox JSON 超过总长预算", Code: "budget_conflict", Field: "output_mode", SourceIDs: sourceIDs(clean)}
}

func bboxLayout(clean map[string]any, cfg Config) ([]any, string) {
	width, height := float64(cfg.BBoxCanvas[0]), float64(cfg.BBoxCanvas[1])
	subjectType := text(clean["subject_type"])
	if subjectType == "" {
		subjectType = "default"
	}
	joined := text(clean["hero_subject"]) + text(clean["hero_appearance"])
	if _, ok := cfg.BBoxWidthRatios[subjectType]; !ok {
		subjectType = "default"
		if containsAny(joined, "两人", "双人", "群像", "新人", "孩童") {
			subjectType = "group"
		} else if containsAny(joined, "鹤", "龙", "鲸", "兽") {
			subjectType = "animal"
		}
	}
	boxWidth := width * cfg.BBoxWidthRatios[subjectType]
	boxHeight := height * numberValue(clean["focal_scale"]) / 100
	column, row := positionXY(text(clean["focal_position"]), width, height)
	column = math.Max(math.Min(column, width/2-boxWidth/2), -width/2+boxWidth/2)
	row = math.Max(math.Min(row, height/2-boxHeight/2), -height/2+boxHeight/2)
	return []any{
		int64(math.RoundToEven(row - boxHeight/2)), int64(math.RoundToEven(column - boxWidth/2)),
		int64(math.RoundToEven(row + boxHeight/2)), int64(math.RoundToEven(column + boxWidth/2)),
	}, subjectType
}

func positionXY(position string, width, height float64) (float64, float64) {
	column, row := "center", position
	if parts := strings.SplitN(position, "_", 2); len(parts) == 2 {
		column, row = parts[0], parts[1]
	}
	x := map[string]float64{"left": -width / 3, "center": 0, "right": width / 3}[column]
	y := map[string]float64{"top": -height / 3, "center": 0, "bottom": height / 3}[row]
	return x, y
}

func NegativePrompt(clean map[string]any, hub *catalog.Hub, base string) (string, []string, error) {
	parts := splitNonEmpty(base, ",，")
	joined := strings.Join([]string{text(clean["theme_id"]), text(clean["hero_subject"]), text(clean["hero_appearance"]), text(clean["hero_action"])}, " ")
	remove := map[string]bool{}
	if containsAny(joined, "两人", "双人", "两位", "多位", "群像", "新人", "孩童", "夜市", "群仙") {
		remove["multiple characters"] = true
	}
	if strings.Contains(joined, "女") {
		remove["mature woman"] = true
	}
	if text(clean["age_rule"]) == "adult" {
		remove["mature woman"] = true
	}
	if len(clean["supporting_environment"].([]any)) >= 2 || containsAny(joined, "灯市", "楼阁", "水乡", "街市") {
		remove["cluttered background"] = true
	}
	medium, err := Style(hub, text(clean["style_id"]))
	if err != nil {
		return "", nil, err
	}
	if containsAny(medium, "工笔", "岩彩", "装饰", "绘画", "平面") {
		remove["flat shading"] = true
		remove["thick outlines"] = true
	}
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if !remove[strings.ToLower(part)] {
			kept = append(kept, part)
		}
	}
	lowered := map[string]bool{}
	for _, part := range kept {
		lowered[strings.ToLower(part)] = true
	}
	for _, required := range []string{"text", "watermark"} {
		if !lowered[required] {
			kept = append(kept, required)
		}
	}
	removed := make([]string, 0, len(remove))
	for _, part := range parts {
		if remove[strings.ToLower(part)] {
			removed = append(removed, part)
		}
	}
	sort.Strings(removed)
	return strings.Join(kept, ", "), removed, nil
}

func SemanticSignature(value map[string]any) (string, error) {
	base := map[string]any{
		"hero_subject": value["hero_subject"], "hero_action": value["hero_action"],
		"hero_relation": value["hero_relation"], "visual_hook": value["visual_hook"],
		"layout_id": value["layout_id"], "source_asset_ids": sortedSourceIDs(value),
	}
	encoded, err := catalog.CanonicalJSON(base, false)
	if err != nil {
		return "", err
	}
	return catalog.HashBytes(encoded), nil
}

func BranchChanges(a, b map[string]any) int {
	count := 0
	for _, key := range []string{"hero_subject", "hero_action", "layout_id", "color_id", "visual_hook"} {
		if !equalValue(a[key], b[key]) {
			count++
		}
	}
	return count
}

type DedupRejection struct {
	Index   int      `json:"index"`
	ID      string   `json:"id"`
	Reasons []string `json:"reasons"`
}

type DedupReport struct {
	Accepted     int              `json:"accepted"`
	Rejected     []DedupRejection `json:"rejected"`
	ThemeCounts  map[string]int   `json:"theme_counts"`
	SourceCounts map[string]int   `json:"source_counts"`
	ActionCounts map[string]int   `json:"action_counts"`
}

func Dedup(rows []map[string]any) (DedupReport, error) {
	themeCounts, sourceCounts, actionCounts := map[string]int{}, map[string]int{}, map[string]int{}
	actionKeys := make([]string, len(rows))
	signatures := make([]string, len(rows))
	signatureCounts := map[string]int{}
	for i, row := range rows {
		theme := text(row["theme_id"])
		if theme == "" {
			theme = text(row["recipe_id"])
		}
		themeCounts[theme]++
		for _, source := range sourceIDs(row) {
			sourceCounts[source]++
		}
		action := []any{row["hero_subject"], row["hero_action"], row["hero_relation"]}
		encoded, err := catalog.CanonicalJSON(action, false)
		if err != nil {
			return DedupReport{}, err
		}
		actionKeys[i] = string(encoded)
		actionCounts[actionKeys[i]]++
		signature, err := SemanticSignature(row)
		if err != nil {
			return DedupReport{}, err
		}
		signatures[i] = signature
		signatureCounts[signature]++
	}
	report := DedupReport{Rejected: []DedupRejection{}, ThemeCounts: themeCounts, SourceCounts: sourceCounts, ActionCounts: actionCounts}
	for i, row := range rows {
		reasons := map[string]bool{}
		theme := text(row["theme_id"])
		if theme == "" {
			theme = text(row["recipe_id"])
		}
		if themeCounts[theme] > 2 {
			reasons["同主题超过 2 条"] = true
		}
		for _, source := range sourceIDs(row) {
			if sourceCounts[source] > 4 {
				reasons["同源素材超过 4 条"] = true
			}
		}
		if actionCounts[actionKeys[i]] > 3 {
			reasons["同主体动作关系超过 3 次"] = true
		}
		if signatureCounts[signatures[i]] > 1 {
			reasons["语义签名重复"] = true
		}
		for _, prior := range rows[:i] {
			sameBranch := text(row["theme_id"]) == text(prior["theme_id"]) && text(row["layout_id"]) == text(prior["layout_id"]) && text(row["color_id"]) == text(prior["color_id"]) && intersects(sourceIDs(row), sourceIDs(prior))
			if sameBranch && BranchChanges(row, prior) < 2 {
				reasons["分支变化不足 2 项"] = true
				break
			}
		}
		if len(reasons) > 0 {
			list := make([]string, 0, len(reasons))
			for reason := range reasons {
				list = append(list, reason)
			}
			sort.Strings(list)
			id := text(row["id"])
			if id == "" {
				id = text(row["recipe_id"])
			}
			report.Rejected = append(report.Rejected, DedupRejection{Index: i, ID: id, Reasons: list})
		}
	}
	report.Accepted = len(rows) - len(report.Rejected)
	return report, nil
}

// PlatformSafetyReason is the sixteenth human rejection category (Z5). It is
// appended to the fifteen compiler reasons for every human-facing list and is
// the only category whose track ("负向约束") is not one of the five rating tracks.
const PlatformSafetyReason = "平台安全风险"

// RejectionReasons returns the fifteen compiler/rating reasons unchanged.
func RejectionReasons() []string { return append([]string(nil), rejectionReasons...) }

// HumanRejectionReasons is the sixteen-category list a human may choose from.
func HumanRejectionReasons() []string { return append(RejectionReasons(), PlatformSafetyReason) }

// IsHumanRejectionReason reports whether reason is one of the sixteen categories.
func IsHumanRejectionReason(reason string) bool {
	return contains(HumanRejectionReasons(), strings.TrimSpace(reason))
}

func findRow(hub *catalog.Hub, key, field, wanted string) map[string]any {
	for _, value := range hub.Rows(key) {
		if row, ok := value.(map[string]any); ok && text(row[field]) == wanted {
			return row
		}
	}
	return nil
}

func number(value any) (float64, bool) {
	switch v := value.(type) {
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func numberValue(value any) float64 { n, _ := number(value); return n }

func formatNumber(value any) string {
	if raw, ok := value.(json.Number); ok {
		if n, err := raw.Float64(); err == nil {
			return formatFloat(n)
		}
	}
	return formatFloat(numberValue(value))
}

func formatFloat(value float64) string {
	if value == math.Trunc(value) && value < 1e16 {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}

func text(value any) string { s, _ := value.(string); return s }

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func containsAny(value string, markers ...string) bool {
	for _, marker := range markers {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

func splitNonEmpty(value, separators string) []string {
	parts := regexp.MustCompile("["+regexp.QuoteMeta(separators)+"]").Split(value, -1)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func joinStrings(value any, separator string) string {
	rows, _ := value.([]any)
	parts := make([]string, 0, len(rows))
	for _, row := range rows {
		parts = append(parts, text(row))
	}
	return strings.Join(parts, separator)
}

func sourceIDs(value map[string]any) []string {
	if rows, ok := value["source_asset_ids"].([]any); ok && len(rows) > 0 {
		out := make([]string, 0, len(rows))
		for _, row := range rows {
			out = append(out, text(row))
		}
		return out
	}
	if source := text(value["source_asset_id"]); source != "" {
		return []string{source}
	}
	return nil
}

func sortedSourceIDs(value map[string]any) []string {
	ids := sourceIDs(value)
	sort.Strings(ids)
	return ids
}

func intersects(a, b []string) bool {
	for _, left := range a {
		for _, right := range b {
			if left == right {
				return true
			}
		}
	}
	return false
}

func equalValue(a, b any) bool {
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func cloneMap(value map[string]any) map[string]any {
	out := make(map[string]any, len(value))
	for key, item := range value {
		out[key] = item
	}
	return out
}
