package gene

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// sampleCard fills all 36 keys so every assertion runs against a complete card.
func sampleCard() GeneCard {
	return GeneCard{
		SubjectType:        "单人女性",
		SubjectPosition:    "画面中央偏右",
		Shot:               "中景",
		FacePosition:       "上三分之一",
		Pose:               "侧身回望",
		Expression:         "平静",
		Gaze:               "看向镜头外",
		HairStyle:          "长直发",
		HairColor:          "黑",
		Makeup:             "哑光红唇",
		OrnamentHead:       []string{"银质发簪"},
		OrnamentFace:       []string{"珍珠耳坠"},
		CostumeOuter:       "对襟长袄",
		CostumeInner:       "立领衬衣",
		CostumeColorMain:   "靛蓝",
		CostumeColorAccent: "月白",
		Accessory:          []string{"团扇", "玉镯"},
		FabricTexture:      "缎面",
		BgType:             "室内",
		BgLayers:           []string{"前景纱帘", "中景屏风", "远景窗棂"},
		BgSplit:            "左暗右亮",
		KeyFamily:          "暖金侧光",
		KeyLight:           "左上45度",
		RimLight:           "右侧轮廓光",
		FillLight:          "正面柔补",
		Brightest:          "面部高光",
		Fx:                 []string{"轻雾", "浮尘"},
		Composition:        "三分法",
		FocalLength:        "85mm",
		Dof:                "浅景深",
		MotionLine:         "自左下向右上",
		Ratio:              "2:3",
		Mood:               "静谧",
		StoryShort:         "候人不至",
		AllowedElements:    []string{"屏风", "团扇"},
		NegativeExtra:      []string{"现代建筑"},
	}
}

func mustJSON(t *testing.T, card GeneCard) []byte {
	t.Helper()
	raw, err := card.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON 失败: %v", err)
	}
	return raw
}

// topLevelKeys returns object keys in document order, which is how the fixed
// 36-key order is verified.
func topLevelKeys(t *testing.T, data []byte) []string {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil {
		t.Fatalf("读取 JSON 起始符失败: %v", err)
	}
	if delimiter, ok := token.(json.Delim); !ok || delimiter != '{' {
		t.Fatalf("顶层不是 JSON 对象: %v", token)
	}
	keys := make([]string, 0, GeneCardKeyCount)
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			t.Fatalf("读取键名失败: %v", err)
		}
		key, ok := keyToken.(string)
		if !ok {
			t.Fatalf("键名不是字符串: %v", keyToken)
		}
		keys = append(keys, key)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			t.Fatalf("跳过键 %s 的值失败: %v", key, err)
		}
	}
	return keys
}

func cardObject(t *testing.T, raw []byte) map[string]json.RawMessage {
	t.Helper()
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatalf("解析 card_json 失败: %v", err)
	}
	return object
}

func encodeObject(t *testing.T, object map[string]json.RawMessage) []byte {
	t.Helper()
	raw, err := json.Marshal(object)
	if err != nil {
		t.Fatalf("重新编码 card_json 失败: %v", err)
	}
	return raw
}

func openTempStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "gene.db"))
	if err != nil {
		t.Fatalf("打开临时库失败: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("关闭临时库失败: %v", err)
		}
	})
	return store
}

// T-P1-01: card_json 解析后正好 36 个键，多一个或少一个都失败。
func TestGeneCardHasExactly36Keys(t *testing.T) {
	raw := mustJSON(t, sampleCard())

	keys := topLevelKeys(t, raw)
	if len(keys) != GeneCardKeyCount {
		t.Fatalf("键数为 %d，要求 %d", len(keys), GeneCardKeyCount)
	}
	if want := SchemaKeys(); !reflect.DeepEqual(keys, want) {
		t.Fatalf("键顺序与规格不一致:\n实际 %v\n期望 %v", keys, want)
	}

	object := cardObject(t, raw)

	// 少一个键必须失败。
	short := make(map[string]json.RawMessage, len(object)-1)
	for key, value := range object {
		if key == "ratio" {
			continue
		}
		short[key] = value
	}
	if _, err := FromJSON(encodeObject(t, short)); err == nil {
		t.Fatal("缺少 ratio 键的 card_json 被接受了")
	} else if schemaErr := AsSchemaError(err); schemaErr == nil || schemaErr.Code != CodeSchemaInvalid {
		t.Fatalf("错误码应为 %s，实际 %v", CodeSchemaInvalid, err)
	}

	// 多一个键必须失败。
	extra := make(map[string]json.RawMessage, len(object)+1)
	for key, value := range object {
		extra[key] = value
	}
	extra["extra_key"] = json.RawMessage(`"x"`)
	if _, err := FromJSON(encodeObject(t, extra)); err == nil {
		t.Fatal("多出 extra_key 的 card_json 被接受了")
	} else if schemaErr := AsSchemaError(err); schemaErr == nil || schemaErr.Code != CodeSchemaInvalid {
		t.Fatalf("错误码应为 %s，实际 %v", CodeSchemaInvalid, err)
	}

	// 正好 36 个键必须通过，且往返后仍然 36 个键。
	parsed, err := FromJSON(raw)
	if err != nil {
		t.Fatalf("36 键 card_json 应被接受，实际 %v", err)
	}
	if again := topLevelKeys(t, mustJSON(t, parsed)); len(again) != GeneCardKeyCount {
		t.Fatalf("往返后键数为 %d，要求 %d", len(again), GeneCardKeyCount)
	}
}

// T-P1-02: 所有值为 string 或 []string，无嵌套对象（递归检查）。
func TestGeneCardIsFlat(t *testing.T) {
	raw := mustJSON(t, sampleCard())

	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("解析 card_json 失败: %v", err)
	}
	if len(parsed) != GeneCardKeyCount {
		t.Fatalf("键数为 %d，要求 %d", len(parsed), GeneCardKeyCount)
	}
	stringFields, listFields := 0, 0
	for key, value := range parsed {
		switch value.(type) {
		case string:
			stringFields++
		case []any:
			listFields++
		}
		assertFlatValue(t, key, value)
	}
	if stringFields == 0 || listFields == 0 {
		t.Fatalf("样例卡未覆盖两种合法类型: string=%d []string=%d", stringFields, listFields)
	}

	// 反证一：数组里塞对象必须被递归检查抓到（顶层类型仍是 []string 形状）。
	nestedList := cardObject(t, raw)
	nestedList["bg_layers"] = json.RawMessage(`[{"layer":"前景"}]`)
	if _, err := FromJSON(encodeObject(t, nestedList)); err == nil {
		t.Fatal("数组内嵌套对象被接受了")
	}

	// 反证二：值直接换成对象必须被抓到。
	nestedObject := cardObject(t, raw)
	nestedObject["mood"] = json.RawMessage(`{"value":"静谧"}`)
	if _, err := FromJSON(encodeObject(t, nestedObject)); err == nil {
		t.Fatal("字段值为嵌套对象被接受了")
	}

	// 反证三：null 与数字都不是 string / []string。
	nullField := cardObject(t, raw)
	nullField["makeup"] = json.RawMessage(`null`)
	if _, err := FromJSON(encodeObject(t, nullField)); err == nil {
		t.Fatal("字段值为 null 被接受了")
	}
	numberField := cardObject(t, raw)
	numberField["focal_length"] = json.RawMessage(`85`)
	if _, err := FromJSON(encodeObject(t, numberField)); err == nil {
		t.Fatal("字段值为数字被接受了")
	}

	// 反证四：顶层不是对象必须失败。
	if _, err := FromJSON([]byte(`[]`)); err == nil {
		t.Fatal("顶层数组被接受了")
	}
}

func assertFlatValue(t *testing.T, path string, value any) {
	t.Helper()
	switch typed := value.(type) {
	case string:
		return
	case []any:
		for index, item := range typed {
			if _, ok := item.(string); !ok {
				t.Fatalf("%s[%d] 类型为 %T，只允许 string", path, index, item)
			}
		}
		return
	default:
		t.Fatalf("%s 类型为 %T，只允许 string 或 []string", path, value)
	}
}

// T-P1-03: 同一 source_image_id 重复写入返回 ErrGeneCardExists，原卡不变。
func TestGeneCardImmutable(t *testing.T) {
	store := openTempStore(t)

	original := sampleCard()
	meta := GeneMeta{
		DerivedFrom:       "image:hist-0001",
		ExtractorModel:    "stub-extractor",
		ExtractorVersion:  "0.1.0",
		SourceImageSHA256: strings.Repeat("a", 64),
	}
	if err := store.Put("hist-0001", original, meta); err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	geneID := GeneIDForImage("hist-0001")
	before := mustJSON(t, original)

	changed := original
	changed.Mood = "躁动"
	changed.NegativeExtra = []string{"现代建筑", "霓虹灯"}
	changedMeta := meta
	changedMeta.DerivedFrom = "image:hist-9999"
	changedMeta.ExtractorVersion = "9.9.9"
	changedMeta.ReanalysisNeeded = true

	err := store.Put("hist-0001", changed, changedMeta)
	if !errors.Is(err, ErrGeneCardExists) {
		t.Fatalf("重复写入应返回 ErrGeneCardExists，实际 %v", err)
	}

	stored, storedMeta, err := store.Get(geneID)
	if err != nil {
		t.Fatalf("读取已存卡失败: %v", err)
	}
	if after := mustJSON(t, stored); !bytes.Equal(before, after) {
		t.Fatalf("重复写入修改了原卡:\n之前 %s\n之后 %s", before, after)
	}
	if storedMeta.ExtractorVersion != meta.ExtractorVersion {
		t.Fatalf("重复写入修改了 meta.extractor_version: %q", storedMeta.ExtractorVersion)
	}
	if storedMeta.DerivedFrom != meta.DerivedFrom {
		t.Fatalf("重复写入修改了 meta.derived_from: %q", storedMeta.DerivedFrom)
	}
	if storedMeta.ReanalysisNeeded {
		t.Fatal("重复写入修改了 meta.reanalysis_needed")
	}

	// 行数没有增加。
	if _, total, err := store.ListCards(10, 0); err != nil {
		t.Fatalf("统计失败: %v", err)
	} else if total != 1 {
		t.Fatalf("zmf_gene_cards 行数为 %d，要求 1", total)
	}

	// 换一张图可以正常写入，证明拒绝只针对同一 source_image_id。
	if err := store.Put("hist-0002", changed, meta); err != nil {
		t.Fatalf("不同 source_image_id 写入失败: %v", err)
	}
}

// T-P1-04: derived_from、extractor_version 不出现在 card_json。
func TestGeneMetaSeparate(t *testing.T) {
	store := openTempStore(t)

	meta := GeneMeta{
		DerivedFrom:       "ledger:2026-11-29/row-7",
		ExtractorModel:    "vision-x",
		ExtractorVersion:  "2.3.1",
		SourceImageSHA256: strings.Repeat("b", 64),
		ReanalysisNeeded:  true,
	}
	if err := store.Put("hist-0007", sampleCard(), meta); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	geneID := GeneIDForImage("hist-0007")

	raw, err := store.CardJSON(geneID)
	if err != nil {
		t.Fatalf("读取 card_json 失败: %v", err)
	}
	for _, forbidden := range []string{
		"derived_from",
		"extractor_model",
		"extractor_version",
		"source_image_sha256",
		"reanalysis_needed",
	} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("card_json 里出现了 meta 字段 %q: %s", forbidden, raw)
		}
	}

	keys := topLevelKeys(t, []byte(raw))
	if want := SchemaKeys(); !reflect.DeepEqual(keys, want) {
		t.Fatalf("card_json 键集被 meta 污染:\n实际 %v\n期望 %v", keys, want)
	}

	// meta 的值确实存在，只是存到了另一张表。
	card, storedMeta, err := store.Get(geneID)
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if storedMeta.DerivedFrom != meta.DerivedFrom {
		t.Fatalf("derived_from 未落库: %q", storedMeta.DerivedFrom)
	}
	if storedMeta.ExtractorVersion != meta.ExtractorVersion {
		t.Fatalf("extractor_version 未落库: %q", storedMeta.ExtractorVersion)
	}
	if storedMeta.ExtractorModel != meta.ExtractorModel {
		t.Fatalf("extractor_model 未落库: %q", storedMeta.ExtractorModel)
	}
	if storedMeta.SourceImageSHA256 != meta.SourceImageSHA256 {
		t.Fatalf("source_image_sha256 未落库: %q", storedMeta.SourceImageSHA256)
	}
	if !storedMeta.ReanalysisNeeded {
		t.Fatal("reanalysis_needed 未落库")
	}
	if card.Mood != "静谧" {
		t.Fatalf("card 内容异常: mood=%q", card.Mood)
	}
}

// T-P1-05: ratio 变化不触发重算，只记录。
//
// P1 没有抽取/编译引擎，"不触发重算"的可观测语义是：ratio 不进入
// ContentHash，也不进入任何内容派生输入。测试同时验证对照组——改非 ratio
// 字段必须改变哈希，否则哈希常量也能骗过本测试。
func TestRatioNotAffectsDrawing(t *testing.T) {
	base := sampleCard()
	base.Ratio = "2:3"
	wider := base
	wider.Ratio = "16:9"

	baseHash, err := base.ContentHash()
	if err != nil {
		t.Fatalf("计算 ContentHash 失败: %v", err)
	}
	widerHash, err := wider.ContentHash()
	if err != nil {
		t.Fatalf("计算 ContentHash 失败: %v", err)
	}
	if baseHash != widerHash {
		t.Fatalf("ratio 变化改变了内容哈希: %s vs %s", baseHash, widerHash)
	}

	basePayload, err := base.contentJSON()
	if err != nil {
		t.Fatalf("生成内容派生输入失败: %v", err)
	}
	widerPayload, err := wider.contentJSON()
	if err != nil {
		t.Fatalf("生成内容派生输入失败: %v", err)
	}
	if !bytes.Equal(basePayload, widerPayload) {
		t.Fatalf("ratio 变化改变了内容派生输入:\n%s\n%s", basePayload, widerPayload)
	}

	// ratio 仍被记录：card_json 因 ratio 不同而不同。
	baseJSON := mustJSON(t, base)
	widerJSON := mustJSON(t, wider)
	if bytes.Equal(baseJSON, widerJSON) {
		t.Fatal("ratio 变化没有反映到 card_json，说明只记录没有生效")
	}
	baseFields := cardObject(t, baseJSON)
	widerFields := cardObject(t, widerJSON)
	delete(baseFields, "ratio")
	delete(widerFields, "ratio")
	if !reflect.DeepEqual(baseFields, widerFields) {
		t.Fatal("除 ratio 外的字段发生了变化")
	}

	// 对照组：改非 ratio 字段必须改变哈希。
	other := base
	other.Mood = "躁动"
	otherHash, err := other.ContentHash()
	if err != nil {
		t.Fatalf("计算 ContentHash 失败: %v", err)
	}
	if otherHash == baseHash {
		t.Fatal("改 mood 没有改变内容哈希，ContentHash 没有真正参与派生")
	}

	// 落库后各自 ratio 保留，内容哈希仍相同。
	store := openTempStore(t)
	meta := GeneMeta{DerivedFrom: "image:hist-0101", ExtractorVersion: "0.1.0"}
	if err := store.Put("hist-0101", base, meta); err != nil {
		t.Fatalf("写入 base 失败: %v", err)
	}
	if err := store.Put("hist-0102", wider, meta); err != nil {
		t.Fatalf("写入 wider 失败: %v", err)
	}
	storedBase, _, err := store.Get(GeneIDForImage("hist-0101"))
	if err != nil {
		t.Fatalf("读取 base 失败: %v", err)
	}
	storedWider, _, err := store.Get(GeneIDForImage("hist-0102"))
	if err != nil {
		t.Fatalf("读取 wider 失败: %v", err)
	}
	if storedBase.Ratio != "2:3" || storedWider.Ratio != "16:9" {
		t.Fatalf("ratio 未被原样记录: %q / %q", storedBase.Ratio, storedWider.Ratio)
	}
	storedBaseHash, err := storedBase.ContentHash()
	if err != nil {
		t.Fatalf("计算 ContentHash 失败: %v", err)
	}
	storedWiderHash, err := storedWider.ContentHash()
	if err != nil {
		t.Fatalf("计算 ContentHash 失败: %v", err)
	}
	if storedBaseHash != storedWiderHash {
		t.Fatal("落库后两张卡的 ratio 影响了内容哈希")
	}
}

// T-P1-06: 初始化后 406 条记录全部存在，status=pending。
func TestCandidateCacheCovers406(t *testing.T) {
	const batchSize = 406
	const batchDate = "2026-11-29"

	store := openTempStore(t)
	imageIDs := make([]string, 0, batchSize)
	for index := 1; index <= batchSize; index++ {
		imageIDs = append(imageIDs, fmt.Sprintf("hist-%04d", index))
	}

	if err := store.InitCandidateCache(imageIDs, batchDate); err != nil {
		t.Fatalf("初始化候选缓存失败: %v", err)
	}

	counts, total, err := store.CandidateCounts()
	if err != nil {
		t.Fatalf("统计候选缓存失败: %v", err)
	}
	if total != batchSize {
		t.Fatalf("候选缓存总数为 %d，要求 %d", total, batchSize)
	}
	if counts[CandidatePending] != batchSize {
		t.Fatalf("pending 数为 %d，要求 %d（分布 %v）", counts[CandidatePending], batchSize, counts)
	}
	if counts[CandidateExtracted] != 0 || counts[CandidateFailed] != 0 {
		t.Fatalf("出现非 pending 状态: %v", counts)
	}

	// 逐条核对：分页遍历，确认 406 个 image_id 都在且状态正确。
	seen := make(map[string]struct{}, batchSize)
	for offset := 0; ; offset += 200 {
		page, err := store.ListCandidates("", 200, offset)
		if err != nil {
			t.Fatalf("分页读取失败: %v", err)
		}
		for _, entry := range page {
			if entry.CacheStatus != CandidatePending {
				t.Fatalf("%s 状态为 %q，要求 %q", entry.ImageID, entry.CacheStatus, CandidatePending)
			}
			if entry.BatchDate != batchDate {
				t.Fatalf("%s batch_date 为 %q，要求 %q", entry.ImageID, entry.BatchDate, batchDate)
			}
			seen[entry.ImageID] = struct{}{}
		}
		if len(page) < 200 {
			break
		}
	}
	if len(seen) != batchSize {
		t.Fatalf("去重后记录数为 %d，要求 %d", len(seen), batchSize)
	}
	for _, imageID := range imageIDs {
		if _, ok := seen[imageID]; !ok {
			t.Fatalf("缺少候选记录 %s", imageID)
		}
	}

	// 幂等：重复初始化不新增、不报错。
	report, err := store.InitCandidateCacheReport(imageIDs, batchDate)
	if err != nil {
		t.Fatalf("重复初始化失败: %v", err)
	}
	if report.Inserted != 0 || report.Skipped != batchSize {
		t.Fatalf("重复初始化 inserted=%d skipped=%d，要求 0/%d", report.Inserted, report.Skipped, batchSize)
	}
	if _, total, err := store.CandidateCounts(); err != nil {
		t.Fatalf("统计失败: %v", err)
	} else if total != batchSize {
		t.Fatalf("重复初始化后总数为 %d，要求 %d", total, batchSize)
	}
}
