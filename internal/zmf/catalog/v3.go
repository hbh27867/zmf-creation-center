package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile"
)

const (
	V3TransformVersion  = "v3-1"
	V3TransformVersion2 = "v3-2"
	// V3TransformVersion3 keeps the v3-1 status/cleaning rules (building nouns
	// move to curation notes; production needs traits + >=2 sources) as a new
	// version so v3-2 cards and their tests stay untouched.
	V3TransformVersion3 = "v3-3"
)

// ErrCatalogNotProduction marks a card that must never feed production
// prompts: retired cards and retired/reference-only libraries.
var ErrCatalogNotProduction = errors.New("E_CATALOG_NOT_PRODUCTION")

// ErrCatalogNoActiveVersion means no transform version has been activated yet.
// Readers must fail instead of guessing the newest version.
var ErrCatalogNoActiveVersion = errors.New("E_CATALOG_NO_ACTIVE_VERSION")

type AttributionStat struct {
	Selected int
	Total    int
}

type Attribution struct {
	Styles         map[string]AttributionStat
	Colors         map[string]AttributionStat
	Layouts        map[string]AttributionStat
	WorkflowHashes map[string]map[string]int
	Records        int
	Unattributable int
}

type TransformStats struct {
	SourceSHA256        string              `json:"sourceSha256"`
	SourceVersion       string              `json:"sourceVersion"`
	TransformVersion    string              `json:"transformVersion"`
	Cards               map[string]int      `json:"cards"`
	MapActions          map[string]int      `json:"mapActions"`
	Dropped             map[string][]string `json:"dropped"`
	StyleProduction     int                 `json:"styleProduction"`
	StyleProbe          int                 `json:"styleProbe"`
	StyleReviewPending  int                 `json:"styleReviewPending"`
	SeriesTemplateStyle string              `json:"seriesTemplateStyle"`
	StyleFallback       bool                `json:"styleFallback"`
	StyleFallbackReason string              `json:"styleFallbackReason,omitempty"`
	AttributionRecords  int                 `json:"attributionRecords"`
	Unattributable      int                 `json:"unattributable"`
	MatchedStyleCards   int                 `json:"matchedStyleCards"`
	MatchedLampCards    int                 `json:"matchedLampCards"`
	MatchedLayoutCards  int                 `json:"matchedLayoutCards"`
	UnmatchedColors     int                 `json:"unmatchedColors"`
	UnmatchedLayouts    int                 `json:"unmatchedLayouts"`
}

var v3LampBuiltin = map[string][3]string{
	"C-37": {"暖金侧逆光勾亮主体轮廓", "靛蓝夜空冷调", "深青绿约占三成"},
	"C-38": {"暖橙灯笼光自下方照亮主体", "深蓝夜空", "蓝黑约占三成"},
	"C-39": {"熔岩与火光的自发光暖橙", "炭黑与暗青环境", "焦黑约占四成"},
	"C-40": {"明亮日光自上方漫射", "蓝绿水色反射环境", "暗部约占四分之一"},
	"C-41": {"暖金侧光照亮主体", "深蓝或暗红背景", "深红褐约占两成半"},
	"C-42": {"暖橙烛光自下方照亮主体", "暮色青蓝环境", "蓝黑约占三成"},
}

var v3LayoutBuiltin = map[string][2]string{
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

var v3LayoutSlots = map[string][]string{
	"ZL-004": {"01", "04", "08", "10"},
	"ZL-003": {"02", "11", "15"},
	"ZL-010": {"03", "09", "14"},
	"ZL-006": {"05", "13"},
	"ZL-008": {"07"},
	"ZL-002": {"06"},
	"ZL-009": {"12"},
	"ZL-001": {"reserve"},
	"ZL-005": {"reserve"},
	"ZL-007": {},
}

// default15SlotLayouts is the fixed 15-slot order. ZL-007 is intentionally
// absent because its subjective POV motion is unsuitable for the default arm.
const default15SlotLayouts = "ZL-004,ZL-003,ZL-010,ZL-004,ZL-006,ZL-002,ZL-008,ZL-004,ZL-010,ZL-004,ZL-003,ZL-009,ZL-006,ZL-010,ZL-003"

var v3StyleAvoidMarkers = []string{"不", "无", "避免", "禁止"}

// v3StyleMoveMarkers are character / costume / plot nouns. Sentences that
// mention them leave the prompt and become curation notes. Building, material
// and object nouns are intentionally absent: v3-2 keeps them in traits.
var v3StyleMoveMarkers = []string{
	"人物", "角色", "少女", "女子", "男子", "少年", "将军", "刺客", "仙子", "书生",
	"医者", "乐师", "斥候", "衣裙", "发髻", "衣袖", "战衣", "绶带", "盔甲", "披帛",
	"剧情", "情节",
}

// v3CurationMarkersV31 is the original v3-1 move list, which also moved
// building/material nouns. v3-2 keeps those nouns in traits.
var v3CurationMarkersV31 = []string{
	"人物", "角色", "少女", "女子", "男子", "少年", "将军", "刺客", "仙子", "书生",
	"医者", "乐师", "斥候", "衣裙", "发髻", "衣袖", "战衣", "绶带", "盔甲", "披帛",
	"建筑", "殿", "楼", "塔", "阁", "檐", "柱", "门洞", "窗框", "桥", "城", "墙",
	"院", "亭", "宫",
}

type manualSubject struct {
	ID    string
	Name  string
	Poses []string
}

var manualSubjects = []manualSubject{
	{"SUB-SG-01", "青绶女将", []string{"回望扶剑", "掀帷入帐", "披风行于甲板"}},
	{"SUB-SG-02", "女谋士", []string{"立于窗前", "执兵符", "展卷"}},
	{"SUB-SG-03", "女刺客", []string{"侧身拔剑", "背影立于门洞"}},
	{"SUB-SG-04", "医者或乐师", []string{"帐内抚琴", "整理药匣"}},
	{"SUB-SG-05", "斥候", []string{"远眺江面", "牵马立岸"}},
}

var manualSceneFamilies = []struct {
	ID       string
	Name     string
	Elements []string
}{
	{"SF-SG-01", "军帐内", []string{"帷帐", "兵器架", "案几", "灯架", "竹帘"}},
	{"SF-SG-02", "楼船甲板", []string{"桅杆", "战旗", "船舷", "缆绳", "江雾"}},
	{"SF-SG-03", "竹窗帷幕", []string{"竹窗", "纱幕", "光斑", "屏风"}},
	{"SF-SG-04", "江岸城楼", []string{"城门", "石阶", "营帐群", "远山", "江面"}},
	{"SF-SG-05", "水面倒影", []string{"水纹", "倒影", "芦苇", "薄雾"}},
}

var manualSceneFamilyIDs = []string{"SF-SG-01", "SF-SG-02", "SF-SG-03", "SF-SG-04", "SF-SG-05"}
var manualSubjectIDs = []string{"SUB-SG-01", "SUB-SG-02", "SUB-SG-03", "SUB-SG-04", "SUB-SG-05"}

const manualCostumeFamily = "青绿绶带加象牙白战衣加少量金饰"

// LoadLedgerAttribution reads the human-review ledgers beneath root. Only
// records that carry explicit style/color/layout IDs are attributable; every
// other record stays unattributable instead of being matched by plan name.
func LoadLedgerAttribution(root string) (Attribution, error) {
	attr := Attribution{
		Styles:         map[string]AttributionStat{},
		Colors:         map[string]AttributionStat{},
		Layouts:        map[string]AttributionStat{},
		WorkflowHashes: map[string]map[string]int{},
	}
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && strings.Contains(strings.ToLower(entry.Name()), "backup") {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() == "ledger.json" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return attr, err
	}
	sort.Strings(files)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return attr, err
		}
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.UseNumber()
		var records []map[string]any
		if err := decoder.Decode(&records); err != nil {
			return attr, fmt.Errorf("parse %s: %w", file, err)
		}
		for _, record := range records {
			attr.Records++
			spec, _ := record["fixed_parameters"].(map[string]any)
			spec, _ = spec["spec"].(map[string]any)
			styleID, colorID, layoutID := text(spec["style_id"]), text(spec["color_id"]), text(spec["layout_id"])
			if styleID == "" && colorID == "" && layoutID == "" {
				attr.Unattributable++
				continue
			}
			selected := false
			if review, ok := record["human_review"].(map[string]any); ok {
				selected = text(review["selection"]) == "selected"
			}
			workflow := ledgerTemplateHash(record)
			bumpAttribution(attr.Styles, styleID, selected)
			bumpAttribution(attr.Colors, colorID, selected)
			bumpAttribution(attr.Layouts, layoutID, selected)
			bumpWorkflow(attr.WorkflowHashes, "style", styleID, workflow)
			bumpWorkflow(attr.WorkflowHashes, "lamp", colorID, workflow)
			bumpWorkflow(attr.WorkflowHashes, "layout", layoutID, workflow)
		}
	}
	return attr, nil
}

func bumpAttribution(target map[string]AttributionStat, id string, selected bool) {
	if id == "" {
		return
	}
	stat := target[id]
	stat.Total++
	if selected {
		stat.Selected++
	}
	target[id] = stat
}

func bumpWorkflow(target map[string]map[string]int, track, id, hash string) {
	if id == "" || hash == "" {
		return
	}
	key := track + "\x00" + id
	if target[key] == nil {
		target[key] = map[string]int{}
	}
	target[key][hash]++
}

// ledgerTemplateHash recomputes the template hash only when the ledger record
// carries a full node graph. The 2026-11-29 ledgers store only a record id in
// "graph", so they resolve to pre_template_hash instead of a guessed value.
func ledgerTemplateHash(record map[string]any) string {
	var raw []byte
	switch graph := record["graph"].(type) {
	case map[string]any:
		if len(graph) > 0 {
			raw, _ = json.Marshal(graph)
		}
	case string:
		trimmed := strings.TrimSpace(graph)
		if strings.HasPrefix(trimmed, "{") && strings.Contains(trimmed, "class_type") {
			raw = []byte(trimmed)
		}
	}
	if len(raw) == 0 {
		return "pre_template_hash"
	}
	hash, err := profile.TemplateSHA256(raw)
	if err != nil {
		return "pre_template_hash"
	}
	return hash
}

// BackfillLedgerTemplateHashes writes one audit row per ledger record. Records
// without a full graph are stored as pre_template_hash, never approximated.
func BackfillLedgerTemplateHashes(db Store, root string) (total, computed int, err error) {
	if db == nil {
		return 0, 0, fmt.Errorf("database is nil")
	}
	var files []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && strings.Contains(strings.ToLower(entry.Name()), "backup") {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() == "ledger.json" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	sort.Strings(files)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return total, computed, err
		}
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.UseNumber()
		var records []map[string]any
		if err := decoder.Decode(&records); err != nil {
			return total, computed, fmt.Errorf("parse %s: %w", file, err)
		}
		for _, record := range records {
			total++
			recordID := text(record["id"])
			if recordID == "" {
				recordID = text(record["pair_id"])
			}
			hash := ledgerTemplateHash(record)
			segment := "pre_template_hash"
			if hash != "pre_template_hash" {
				computed++
				segment = hash
			}
			if err := db.PutLedgerTemplateHash(recordID, hash, segment); err != nil {
				return total, computed, err
			}
		}
	}
	return total, computed, nil
}

// TransformV3 rebuilds zmf_catalog_v3 and zmf_catalog_map from the latest
// imported legacy source. The transform is a pure function of that source,
// transformVersion and the supplied attribution snapshot.
func TransformV3(db Store, transformVersion string, attribution Attribution) (TransformStats, error) {
	stats := TransformStats{
		TransformVersion: transformVersion,
		Cards:            map[string]int{},
		MapActions:       map[string]int{},
		Dropped:          map[string][]string{},
	}
	if db == nil {
		return stats, fmt.Errorf("database is nil")
	}
	if strings.TrimSpace(transformVersion) == "" {
		return stats, fmt.Errorf("transform_version is empty")
	}
	if transformVersion == V3TransformVersion3 {
		log.Printf("catalog: transform_version=v3-3 使用 v3-1 清洗规则（建筑专名移入 curation_notes；production 需 traits 非空且 sources>=2）")
	}
	sourceHash, err := db.LatestLegacySourceHash()
	if err != nil {
		return stats, fmt.Errorf("legacy catalog is empty: %w", err)
	}
	stats.SourceSHA256 = sourceHash
	rows := map[string][]LegacyCatalogRow{}
	for _, track := range []string{"style", "color", "layout", "scene", "recipe", "lamp", "compguide"} {
		list, err := db.ListLegacyCatalogBySource(track, sourceHash)
		if err != nil {
			return stats, err
		}
		rows[track] = list
	}
	if len(rows["style"]) > 0 {
		stats.SourceVersion = rows["style"][0].SourceVersion
	}
	updatedAt := ""
	for _, list := range rows {
		for _, row := range list {
			if row.ImportedAt > updatedAt {
				updatedAt = row.ImportedAt
			}
		}
	}
	if updatedAt == "" {
		updatedAt = nowStamp()
	}

	var cards []V3Card
	var maps []CatalogMapRow
	addCard := func(track, id, status, origin string, payload map[string]any, selected, total int, hashSegment string) error {
		encoded, err := CanonicalJSON(payload, false)
		if err != nil {
			return err
		}
		cards = append(cards, V3Card{
			CardID: id, Track: track, PayloadJSON: string(encoded), Status: status, Origin: origin,
			TransformVersion: transformVersion, SelectedN: selected, TotalN: total,
			WorkflowHashSegment: hashSegment, UpdatedAt: updatedAt,
		})
		stats.Cards[track]++
		return nil
	}
	addMap := func(legacyTrack, legacyID, v3Track, v3ID, action, reason string) {
		maps = append(maps, CatalogMapRow{
			LegacyCardID: legacyID, LegacyTrack: legacyTrack, V3CardID: v3ID, V3Track: v3Track,
			Action: action, Reason: reason, TransformVersion: transformVersion,
		})
		stats.MapActions[action]++
	}
	drop := func(track, id, reason string) {
		stats.Dropped[track] = append(stats.Dropped[track], id)
		addMap(track, id, track, id, "dropped", reason)
	}

	styleStatus := map[string]string{}
	styleTraits := map[string]string{}
	for _, row := range rows["style"] {
		payload, err := decodeLegacyObject(row.PayloadJSON)
		if err != nil {
			return stats, err
		}
		id := text(payload["number"])
		if !strings.HasPrefix(id, "ZM-") {
			drop("style", id, "非 ZM- 风格")
			continue
		}
		raw := text(payload["traits"])
		sources := stringSlice(payload["sources"])
		var clean string
		var avoid, moved []string
		var status string
		if transformVersion == V3TransformVersion2 {
			clean, avoid, moved = cleanStyleTraits(raw, v3StyleMoveMarkers)
			status = "probe"
			if clean != "" {
				status = "review_pending"
			}
		} else {
			clean, avoid, moved = cleanStyleTraits(raw, v3CurationMarkersV31)
			status = "probe"
			if clean != "" && len(sources) >= 2 {
				status = "production"
			}
		}
		notes := append(stringSlice(payload["curation_notes"]), moved...)
		out := map[string]any{
			"id": id, "generation_name": text(payload["generation_name"]), "not_for_prompt": true,
			"traits": clean, "traits_before_clean": raw, "style_avoid": avoid,
			"curation_notes": notes, "sources": sources,
		}
		attr := attribution.Styles[id]
		if err := addCard("style", id, status, "derived", out, attr.Selected, attr.Total, workflowSegment(attribution, "style", id)); err != nil {
			return stats, err
		}
		if attr.Total > 0 {
			stats.MatchedStyleCards++
		}
		switch status {
		case "production":
			stats.StyleProduction++
		case "review_pending":
			stats.StyleReviewPending++
		default:
			stats.StyleProbe++
		}
		styleStatus[id] = status
		styleTraits[id] = clean
		action, reason := "kept", "无需清洗"
		if clean != raw || len(avoid) > 0 || len(moved) > 0 {
			action, reason = "cleaned", "否定句移入 style_avoid，专有名词句移入 curation_notes"
		}
		addMap("style", id, "style", id, action, reason)
	}

	lampValues := map[string]any{}
	for _, row := range rows["lamp"] {
		value, err := decodeLegacyValue(row.PayloadJSON)
		if err != nil {
			return stats, err
		}
		lampValues[row.CardID] = value
	}
	for _, row := range rows["color"] {
		payload, err := decodeLegacyObject(row.PayloadJSON)
		if err != nil {
			return stats, err
		}
		id := text(payload["id"])
		builtin, valid := v3LampBuiltin[id]
		if !valid {
			drop("color", id, "无灯锁三元组")
			continue
		}
		keyLight, ambient, shadow := builtin[0], builtin[1], builtin[2]
		var conflicts []string
		if lamp, ok := lampValues[id].([]any); ok && len(lamp) >= 3 {
			if value := text(lamp[0]); value != "" && value != keyLight {
				conflicts = append(conflicts, "key_light")
			}
			if value := text(lamp[1]); value != "" && value != ambient {
				conflicts = append(conflicts, "ambient")
			}
			if value := text(lamp[2]); value != "" && value != shadow {
				conflicts = append(conflicts, "shadow_ratio")
			}
			if value := text(lamp[0]); value != "" {
				keyLight = value
			}
			if value := text(lamp[1]); value != "" {
				ambient = value
			}
			if value := text(lamp[2]); value != "" {
				shadow = value
			}
		}
		out := map[string]any{
			"id": id, "name_zh": text(payload["name_zh"]),
			"key_light": keyLight, "ambient": ambient, "shadow_ratio": shadow,
			"forbidden_drift": []string{}, "conflicts": conflicts,
			"builtin": map[string]any{"key_light": builtin[0], "ambient": builtin[1], "shadow_ratio": builtin[2]},
		}
		attr := attribution.Colors[id]
		if err := addCard("lamp", id, "production", "derived", out, attr.Selected, attr.Total, workflowSegment(attribution, "lamp", id)); err != nil {
			return stats, err
		}
		if attr.Total > 0 {
			stats.MatchedLampCards++
		}
		addMap("color", id, "lamp", id, "cleaned", "COLORS 与 LAMP 合并为灯锁三元组")
	}
	for _, row := range rows["lamp"] {
		id := row.CardID
		if _, ok := v3LampBuiltin[id]; ok {
			addMap("lamp", id, "lamp", id, "merged", "与色彩卡合并为灯锁三元组")
		} else {
			drop("lamp", id, "无灯锁三元组")
		}
	}

	compguides := map[string]string{}
	for _, row := range rows["compguide"] {
		value, err := decodeLegacyValue(row.PayloadJSON)
		if err != nil {
			return stats, err
		}
		if md, ok := value.(string); ok {
			compguides[row.CardID] = md
		}
	}
	for _, row := range rows["layout"] {
		payload, err := decodeLegacyObject(row.PayloadJSON)
		if err != nil {
			return stats, err
		}
		id := text(payload["id"])
		builtin, valid := v3LayoutBuiltin[id]
		if !valid {
			drop("layout", id, "不在 ZL-001–ZL-010")
			continue
		}
		compguide := extractCompositionMechanism(compguides[id])
		mechanism := builtin[1]
		var conflicts []string
		if compguide != "" {
			if !strings.Contains(compguide, builtin[1]) {
				conflicts = append(conflicts, "mechanism")
			}
			mechanism = compguide
		}
		motion := "normal"
		if id == "ZL-007" {
			motion = "low"
		}
		out := map[string]any{
			"id": id, "name": builtin[0], "mechanism": mechanism,
			"builtin_mechanism": builtin[1], "compguide_mechanism": compguide,
			"slot_roles": v3LayoutSlots[id], "motion_suitability": motion, "conflicts": conflicts,
		}
		attr := attribution.Layouts[id]
		if err := addCard("layout", id, "production", "derived", out, attr.Selected, attr.Total, workflowSegment(attribution, "layout", id)); err != nil {
			return stats, err
		}
		if attr.Total > 0 {
			stats.MatchedLayoutCards++
		}
		addMap("layout", id, "layout", id, "cleaned", "与 COMPGUIDE 机制合并")
	}
	for _, row := range rows["compguide"] {
		id := row.CardID
		if _, ok := v3LayoutBuiltin[id]; ok {
			addMap("compguide", id, "layout", id, "merged", "与构图卡合并为布局机制")
		} else {
			drop("compguide", id, "不在 ZL-001–ZL-010")
		}
	}

	groups := map[string][]map[string]any{}
	for _, row := range rows["scene"] {
		payload, err := decodeLegacyObject(row.PayloadJSON)
		if err != nil {
			return stats, err
		}
		series := text(payload["series"])
		groups[series] = append(groups[series], payload)
	}
	seriesNames := make([]string, 0, len(groups))
	for series := range groups {
		seriesNames = append(seriesNames, series)
	}
	sort.Strings(seriesNames)
	for index, series := range seriesNames {
		familyID := fmt.Sprintf("SF-%02d", index+1)
		sourceIDs := make([]string, 0, len(groups[series]))
		sourcePrompts := map[string]any{}
		for _, scene := range groups[series] {
			id := text(scene["id"])
			sourceIDs = append(sourceIDs, id)
			if moss := text(scene["prompt_moss"]); moss != "" {
				sourcePrompts[id] = moss
			}
		}
		out := map[string]any{
			"id": familyID, "name": series, "series": series,
			"source_scene_ids": sourceIDs, "source_prompts": sourcePrompts,
			"supporting_environment_pool": []string{},
		}
		if err := addCard("scene_family", familyID, "probe", "derived", out, 0, 0, ""); err != nil {
			return stats, err
		}
		action := "merged"
		if len(sourceIDs) == 1 {
			action = "kept"
		}
		for _, id := range sourceIDs {
			addMap("scene", id, "scene_family", familyID, action, "按 series 聚合为场景族 "+familyID)
		}
	}
	for _, row := range rows["recipe"] {
		addMap("recipe", row.CardID, "recipe", row.CardID, "kept", "保留为 legacy 配方，待对照后决定")
	}

	for _, subject := range manualSubjects {
		out := map[string]any{
			"id": subject.ID, "name": subject.Name, "poses": subject.Poses,
			"age_rule": "adult", "costume_family": manualCostumeFamily,
		}
		if err := addCard("subject", subject.ID, "probe", "manual", out, 0, 0, ""); err != nil {
			return stats, err
		}
	}
	for _, family := range manualSceneFamilies {
		out := map[string]any{
			"id": family.ID, "name": family.Name, "elements": family.Elements,
			"source_scene_ids": []string{}, "source_prompts": map[string]any{},
			"supporting_environment_pool": family.Elements,
		}
		if err := addCard("scene_family", family.ID, "probe", "manual", out, 0, 0, ""); err != nil {
			return stats, err
		}
	}

	styleID := "ZM-R2-L"
	fallback := false
	fallbackReason := ""
	if transformVersion == V3TransformVersion2 {
		styleID = "ZM-R2-C"
	} else if styleStatus[styleID] != "production" || strings.TrimSpace(styleTraits[styleID]) == "" {
		styleID = "ZM-R2-C"
		fallback = true
		fallbackReason = "ZM-R2-L 清洗后为 probe 或 traits 为空，回退 ZM-R2-C"
	}
	stats.SeriesTemplateStyle = styleID
	stats.StyleFallback = fallback
	stats.StyleFallbackReason = fallbackReason
	template := map[string]any{
		"id": "ST-SG-01", "name": "青绶三国·江东帷帐",
		"lamp_id": "C-40", "style_id": styleID,
		"scene_family_ids": manualSceneFamilyIDs, "subject_ids": manualSubjectIDs,
		"slot_template": "default15", "slot_count": 15,
		"slot_layouts":   strings.Split(default15SlotLayouts, ","),
		"style_fallback": fallback, "style_fallback_reason": fallbackReason,
	}
	if err := addCard("series_template", "ST-SG-01", "probe", "manual", template, 0, 0, ""); err != nil {
		return stats, err
	}

	if err := db.ReplaceV3Catalog(cards, maps); err != nil {
		return stats, err
	}
	stats.AttributionRecords = attribution.Records
	stats.Unattributable = attribution.Unattributable
	for id := range attribution.Colors {
		if _, ok := v3LampBuiltin[id]; !ok {
			stats.UnmatchedColors++
		}
	}
	for id := range attribution.Layouts {
		if _, ok := v3LayoutBuiltin[id]; !ok {
			stats.UnmatchedLayouts++
		}
	}
	return stats, nil
}

func workflowSegment(attribution Attribution, track, id string) string {
	counts := attribution.WorkflowHashes[track+"\x00"+id]
	if len(counts) == 0 {
		return ""
	}
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	hash := keys[0]
	if hash == "pre_template_hash" {
		return hash
	}
	if len(hash) > 12 {
		hash = hash[:12]
	}
	return hash
}

func cleanStyleTraits(raw string, markers []string) (string, []string, []string) {
	sentences := splitSentences(raw)
	keep := make([]string, 0, len(sentences))
	avoid := []string{}
	moved := []string{}
	for _, sentence := range sentences {
		if containsAny(sentence, v3StyleAvoidMarkers) {
			avoid = append(avoid, sentence)
			continue
		}
		if containsAny(sentence, markers) {
			moved = append(moved, sentence)
			continue
		}
		keep = append(keep, sentence)
	}
	return strings.Join(keep, "；"), avoid, moved
}

func splitSentences(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case '。', '；', '！', '？', ';', '!', '?', '\n', '\r':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if value := strings.TrimSpace(field); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func containsAny(value string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

func extractCompositionMechanism(markdown string) string {
	const marker = "## 构图机制"
	start := strings.Index(markdown, marker)
	if start < 0 {
		return ""
	}
	body := markdown[start+len(marker):]
	if end := strings.Index(body, "\n## "); end >= 0 {
		body = body[:end]
	}
	return strings.TrimSpace(body)
}

// V3Resolution is one slot of a series template resolved to its five-track cards.
type V3Resolution struct {
	SlotNo         int            `json:"slotNo"`
	SeriesTemplate map[string]any `json:"seriesTemplate"`
	Style          map[string]any `json:"style"`
	Lamp           map[string]any `json:"lamp"`
	Layout         map[string]any `json:"layout"`
	SceneFamily    map[string]any `json:"sceneFamily"`
	Subject        map[string]any `json:"subject"`
}

func ResolveV3(db Store, seriesID string, slotNo int) (*V3Resolution, error) {
	if db == nil {
		return nil, fmt.Errorf("database is nil")
	}
	seriesID = strings.TrimSpace(seriesID)
	if seriesID == "" {
		return nil, fmt.Errorf("series_id is empty")
	}
	version, err := db.CatalogActiveVersion()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(version) == "" {
		return nil, ErrCatalogNoActiveVersion
	}
	templateCard, err := db.V3Card("series_template", seriesID, version)
	if err != nil {
		return nil, fmt.Errorf("%w: series template %s", ErrCatalogNotProduction, seriesID)
	}
	if templateCard.Status == "retired" {
		return nil, fmt.Errorf("%w: series template %s is retired", ErrCatalogNotProduction, seriesID)
	}
	template, err := decodeLegacyObject(templateCard.PayloadJSON)
	if err != nil {
		return nil, fmt.Errorf("decode series template %s: %w", seriesID, err)
	}
	slotCount := intValue(template["slot_count"])
	if slotNo < 1 || slotNo > slotCount {
		return nil, fmt.Errorf("slot_no %d out of range 1..%d", slotNo, slotCount)
	}
	layouts := stringSlice(template["slot_layouts"])
	if len(layouts) < slotNo {
		return nil, fmt.Errorf("series template %s has no layout for slot %d", seriesID, slotNo)
	}
	subjects := stringSlice(template["subject_ids"])
	scenes := stringSlice(template["scene_family_ids"])
	if len(subjects) == 0 || len(scenes) == 0 {
		return nil, fmt.Errorf("series template %s has empty subject or scene family list", seriesID)
	}
	resolve := func(track, id string) (map[string]any, error) {
		if id == "" {
			return nil, fmt.Errorf("%w: empty %s id", ErrCatalogNotProduction, track)
		}
		card, err := db.V3Card(track, id, version)
		if err != nil {
			return nil, fmt.Errorf("%w: %s %s not found", ErrCatalogNotProduction, track, id)
		}
		if card.Status == "retired" {
			return nil, fmt.Errorf("%w: %s %s is retired", ErrCatalogNotProduction, track, id)
		}
		return decodeLegacyObject(card.PayloadJSON)
	}
	style, err := resolve("style", text(template["style_id"]))
	if err != nil {
		return nil, err
	}
	lamp, err := resolve("lamp", text(template["lamp_id"]))
	if err != nil {
		return nil, err
	}
	layout, err := resolve("layout", layouts[slotNo-1])
	if err != nil {
		return nil, err
	}
	scene, err := resolve("scene_family", scenes[(slotNo-1)%len(scenes)])
	if err != nil {
		return nil, err
	}
	subject, err := resolve("subject", subjects[(slotNo-1)%len(subjects)])
	if err != nil {
		return nil, err
	}
	return &V3Resolution{
		SlotNo: slotNo, SeriesTemplate: template, Style: style, Lamp: lamp, Layout: layout,
		SceneFamily: scene, Subject: subject,
	}, nil
}

func intValue(value any) int {
	switch typed := value.(type) {
	case json.Number:
		result, _ := typed.Int64()
		return int(result)
	case float64:
		return int(typed)
	case int:
		return typed
	}
	return 0
}

// V3ContentHash hashes the deterministic content of the derived catalog, so
// two transform runs over the same legacy source must produce the same hash.
func V3ContentHash(db Store) (string, error) {
	cards, err := db.ListV3Cards("")
	if err != nil {
		return "", err
	}
	maps, err := db.ListCatalogMap()
	if err != nil {
		return "", err
	}
	cardDigest := make([]any, 0, len(cards))
	for _, card := range cards {
		cardDigest = append(cardDigest, map[string]any{
			"cardId": card.CardID, "track": card.Track, "payload": card.PayloadJSON,
			"status": card.Status, "origin": card.Origin, "transformVersion": card.TransformVersion,
			"selectedN": card.SelectedN, "totalN": card.TotalN, "workflowHashSegment": card.WorkflowHashSegment,
		})
	}
	mapDigest := make([]any, 0, len(maps))
	for _, row := range maps {
		mapDigest = append(mapDigest, map[string]any{
			"legacyCardId": row.LegacyCardID, "legacyTrack": row.LegacyTrack,
			"v3CardId": row.V3CardID, "v3Track": row.V3Track,
			"action": row.Action, "reason": row.Reason,
		})
	}
	payload := map[string]any{"cards": cardDigest, "map": mapDigest}
	encoded, err := CanonicalJSON(payload, false)
	if err != nil {
		return "", err
	}
	return HashBytes(encoded), nil
}
