package gene

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
)

// fakeSpecSource is the injected generation-record port. Every test seeds it
// explicitly, so a missing image is a hard error rather than an empty record.
type fakeSpecSource struct {
	data map[string]SpecSourceData
	errs map[string]error
}

func (f *fakeSpecSource) LoadSpecSource(imageID string) (SpecSourceData, error) {
	if err, ok := f.errs[imageID]; ok {
		return SpecSourceData{}, err
	}
	data, ok := f.data[imageID]
	if !ok {
		return SpecSourceData{}, fmt.Errorf("fake: 未知图片 %s", imageID)
	}
	return data, nil
}

type fakeLiked struct{ liked map[string]bool }

func (f fakeLiked) IsLiked(imageID string) (bool, error) { return f.liked[imageID], nil }

// sampleExtractSource is a complete, realistic generation record.
func sampleExtractSource(imageID string) SpecSourceData {
	return SpecSourceData{
		ImageID: imageID,
		Spec: SpecSections{
			SubjectType:     "单人女性",
			SubjectPosition: "画面中央偏右",
			Shot:            "中景",
			Pose:            "侧身回望",
			Expression:      "平静",
			Gaze:            "看向镜头外",
			HairStyle:       "长直发",
			HairColor:       "黑",
			Makeup:          "哑光红唇",
			OrnamentHead:    []string{"银质发簪"},
			OrnamentFace:    []string{"珍珠耳坠"},
			CostumeOuter:    "对襟长袄",
			CostumeInner:    "立领衬衣",

			CostumeColorMain:   "靛蓝",
			CostumeColorAccent: "月白",
			Accessory:          []string{"团扇", "玉镯"},
			FabricTexture:      "缎面",
			BgType:             "室内",
			BgLayers:           []string{"前景纱帘", "中景屏风", "远景窗棂"},
			AllowedElements:    []string{"屏风", "团扇"},
			KeyFamily:          "暖金侧光",
			KeyLight:           "左上45度",
			RimLight:           "右侧轮廓光",
			FillLight:          "正面柔补",
			Composition:        "三分法",
			FocalLength:        "85mm",
		},
		PromptCompiled:   "compiled render line",
		NegativeFull:     "lowres, bad hands, 现代建筑, 霓虹灯",
		NegativeBaseline: []string{"lowres", "bad hands"},
		Palette:          []string{"#112233", "#445566"},
		Post:             "film grain",
		Ratio:            "2:3",
		Mood:             "静谧",
		Story:            "候人不至",
		SourceSHA256:     "sha-" + imageID,
	}
}

func countGeneCards(t *testing.T, store *Store) int {
	t.Helper()
	_, total, err := store.ListCards(200, 0)
	if err != nil {
		t.Fatalf("统计基因卡失败: %v", err)
	}
	return total
}

func newCloudClient(t *testing.T, handler http.Handler) (*director.Client, *int64) {
	t.Helper()
	var hits int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&hits, 1)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	client, err := director.NewClient(director.CloudConfig{
		BaseURL:    server.URL,
		Model:      "vision-test-model",
		APIKey:     "sk-test-sentinel-not-a-real-key",
		HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatalf("构造云端客户端失败: %v", err)
	}
	return client, &hits
}

func chatStub(t *testing.T, content string) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": content}}},
		})
	})
}

// T-P3B-01: the default path extracts ten cards and never calls the cloud.
func TestExtractFromSpecNoCloudCall(t *testing.T) {
	store := openTempStore(t)
	source := &fakeSpecSource{data: map[string]SpecSourceData{}}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("img-%02d", i)
		source.data[id] = sampleExtractSource(id)
	}
	client, hits := newCloudClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("默认提取路径发起了出站请求: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	extractor := NewExtractor(store, source)

	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("img-%02d", i)
		if _, _, err := extractor.ExtractFromSpec(id); err != nil {
			t.Fatalf("提取 %s 失败: %v", id, err)
		}
	}

	if got := countGeneCards(t, store); got != 10 {
		t.Fatalf("基因卡数量为 %d，要求 10", got)
	}
	if got := client.CallCount(); got != 0 {
		t.Fatalf("默认路径云端调用次数为 %d，要求 0", got)
	}
	if got := atomic.LoadInt64(hits); got != 0 {
		t.Fatalf("默认路径 httptest 命中次数为 %d，要求 0", got)
	}
}

// T-P3B-02: the card passes P1 validation, carries exactly 36 keys, and every
// mapped value matches its source.
func TestExtractProducesValid36Key(t *testing.T) {
	store := openTempStore(t)
	source := &fakeSpecSource{data: map[string]SpecSourceData{"img-1": sampleExtractSource("img-1")}}
	extractor := NewExtractor(store, source)

	card, meta, err := extractor.ExtractFromSpec("img-1")
	if err != nil {
		t.Fatalf("提取失败: %v", err)
	}
	if err := card.Validate(); err != nil {
		t.Fatalf("输出卡未通过 P1 Validate(): %v", err)
	}
	raw, err := card.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON 失败: %v", err)
	}
	keys := topLevelKeys(t, raw)
	if len(keys) != 36 {
		t.Fatalf("键数为 %d，要求 36", len(keys))
	}
	if want := SchemaKeys(); !reflect.DeepEqual(keys, want) {
		t.Fatalf("键顺序与 P1 schema 不一致:\n实际 %v\n期望 %v", keys, want)
	}

	// Literal expectations, not the package constants: changing a default must
	// turn this test red.
	if card.FacePosition != "center" || card.BgSplit != "single" ||
		card.Brightest != "key_light" || card.MotionLine != "none" || card.Dof != "medium" {
		t.Fatalf("六个待复核字段默认值不符: %q %q %q %q %q",
			card.FacePosition, card.BgSplit, card.Brightest, card.MotionLine, card.Dof)
	}
	if len(card.Fx) != 0 {
		t.Fatalf("fx 默认值应为空列表，实际 %v", card.Fx)
	}
	if card.SubjectType != "单人女性" || card.Shot != "中景" || card.Composition != "三分法" {
		t.Fatalf("主体段映射错误: %q %q %q", card.SubjectType, card.Shot, card.Composition)
	}
	if card.Ratio != "2:3" || card.Mood != "静谧" || card.StoryShort != "候人不至" {
		t.Fatalf("批次/导演映射错误: %q %q %q", card.Ratio, card.Mood, card.StoryShort)
	}
	if !reflect.DeepEqual(card.NegativeExtra, []string{"现代建筑", "霓虹灯"}) {
		t.Fatalf("negative_extra 未剔除通用基线: %v", card.NegativeExtra)
	}
	if !reflect.DeepEqual(card.AllowedElements, []string{"屏风", "团扇"}) {
		t.Fatalf("allowed_elements 映射错误: %v", card.AllowedElements)
	}
	if !meta.ReanalysisNeeded || meta.ExtractorVersion != "spec-v1" {
		t.Fatalf("meta 应为待复核 spec-v1，实际 %+v", meta)
	}

	// palette is the fallback when the spec carries no costume colour.
	paletteOnly := sampleExtractSource("img-2")
	paletteOnly.Spec.CostumeColorMain = ""
	paletteOnly.Spec.CostumeColorAccent = ""
	paletteOnly.SourceSHA256 = "sha-img-2"
	source.data["img-2"] = paletteOnly
	card2, _, err := extractor.ExtractFromSpec("img-2")
	if err != nil {
		t.Fatalf("提取 img-2 失败: %v", err)
	}
	if card2.CostumeColorMain != "#112233" || card2.CostumeColorAccent != "#445566" {
		t.Fatalf("palette 回退未生效: %q %q", card2.CostumeColorMain, card2.CostumeColorAccent)
	}
}

// T-P3B-03: the same source SHA-256 never produces a second card.
func TestExtractCachedBySha256(t *testing.T) {
	store := openTempStore(t)
	first := sampleExtractSource("img-a")
	second := sampleExtractSource("img-b")
	second.SourceSHA256 = first.SourceSHA256
	source := &fakeSpecSource{data: map[string]SpecSourceData{"img-a": first, "img-b": second}}
	extractor := NewExtractor(store, source)

	_, metaA, err := extractor.ExtractFromSpec("img-a")
	if err != nil {
		t.Fatalf("提取 img-a 失败: %v", err)
	}
	_, metaB, err := extractor.ExtractFromSpec("img-b")
	if err != nil {
		t.Fatalf("提取 img-b 失败: %v", err)
	}

	if metaA.GeneID != GeneIDForImage("img-a") {
		t.Fatalf("首张卡 gene_id 为 %q，要求 %q", metaA.GeneID, GeneIDForImage("img-a"))
	}
	if metaB.GeneID != metaA.GeneID {
		t.Fatalf("相同 SHA-256 返回了不同 gene_id: %q vs %q", metaA.GeneID, metaB.GeneID)
	}
	if got := countGeneCards(t, store); got != 1 {
		t.Fatalf("相同 SHA-256 写出了 %d 张卡，要求 1", got)
	}
}

// T-P3B-04: a version bump only flags old cards, it never rewrites card_json.
func TestExtractVersionChangeMarksOnly(t *testing.T) {
	store := openTempStore(t)
	oldID := "img-old"
	meta := GeneMeta{
		DerivedFrom:       "spec_json",
		ExtractorVersion:  "spec-v0",
		SourceImageSHA256: "sha-old",
		ReanalysisNeeded:  false,
	}
	if err := store.Put(oldID, sampleCard(), meta); err != nil {
		t.Fatalf("写入旧卡失败: %v", err)
	}
	oldGeneID := GeneIDForImage(oldID)
	before, err := store.CardJSON(oldGeneID)
	if err != nil {
		t.Fatalf("读取旧卡 card_json 失败: %v", err)
	}

	visionID := "img-vision"
	visionMeta := GeneMeta{
		DerivedFrom:       "spec_json",
		ExtractorVersion:  "vision-v1",
		SourceImageSHA256: "sha-vision",
		ReanalysisNeeded:  false,
	}
	if err := store.Put(visionID, sampleCard(), visionMeta); err != nil {
		t.Fatalf("写入视觉卡失败: %v", err)
	}

	marked, err := store.MarkStaleVersions("spec-v1")
	if err != nil {
		t.Fatalf("标记旧版本失败: %v", err)
	}
	if marked != 1 {
		t.Fatalf("标记数量为 %d，要求 1（vision-v1 不应被降级）", marked)
	}

	_, gotMeta, err := store.Get(oldGeneID)
	if err != nil {
		t.Fatalf("读取旧卡失败: %v", err)
	}
	if !gotMeta.ReanalysisNeeded {
		t.Fatal("旧版本卡未标记 reanalysis_needed=1")
	}
	after, err := store.CardJSON(oldGeneID)
	if err != nil {
		t.Fatalf("再次读取旧卡 card_json 失败: %v", err)
	}
	if after != before {
		t.Fatalf("版本变化改写了 card_json:\n前 %s\n后 %s", before, after)
	}

	_, visionGot, err := store.Get(GeneIDForImage(visionID))
	if err != nil {
		t.Fatalf("读取视觉卡失败: %v", err)
	}
	if visionGot.ReanalysisNeeded {
		t.Fatal("vision-v1 卡被 spec 版本变化误标为待复核")
	}

	if again, err := store.MarkStaleVersions("spec-v1"); err != nil || again != 0 {
		t.Fatalf("重复标记应为 0，实际 %d, err=%v", again, err)
	}
}

// T-P3B-05: a mid-batch failure leaves no half card and marks only that row.
func TestExtractFailureNoPartialCard(t *testing.T) {
	store := openTempStore(t)
	source := &fakeSpecSource{
		data: map[string]SpecSourceData{
			"img-1": sampleExtractSource("img-1"),
			"img-3": sampleExtractSource("img-3"),
		},
		errs: map[string]error{"img-2": errors.New("boom: 出图单缺失")},
	}
	queue, err := NewExtractQueue(store, source, fakeLiked{liked: map[string]bool{
		"img-1": true, "img-2": true, "img-3": true,
	}})
	if err != nil {
		t.Fatalf("构造队列失败: %v", err)
	}
	for _, id := range []string{"img-1", "img-2", "img-3"} {
		if err := queue.Enqueue(id); err != nil {
			t.Fatalf("入队 %s 失败: %v", id, err)
		}
	}

	report, err := queue.RunBatch()
	if err != nil {
		t.Fatalf("批量提取失败: %v", err)
	}
	if report.Extracted != 2 || report.Failed != 1 || report.Reused != 0 {
		t.Fatalf("批量结果为 extracted=%d failed=%d reused=%d，要求 2/1/0",
			report.Extracted, report.Failed, report.Reused)
	}
	if got := countGeneCards(t, store); got != 2 {
		t.Fatalf("失败项写出了半张卡，卡数为 %d，要求 2", got)
	}
	if _, _, err := store.Get(GeneIDForImage("img-2")); !errors.Is(err, ErrGeneCardNotFound) {
		t.Fatalf("失败项 img-2 不应有卡，Get 返回 %v", err)
	}

	stats, err := queue.Stats()
	if err != nil {
		t.Fatalf("读取队列统计失败: %v", err)
	}
	if stats.Failed != 1 || stats.Extracted != 2 || stats.Pending != 0 {
		t.Fatalf("队列统计为 %+v，要求 pending=0 extracted=2 failed=1", stats)
	}
	snapshot, err := queue.Snapshot()
	if err != nil {
		t.Fatalf("读取队列快照失败: %v", err)
	}
	for _, item := range snapshot {
		if item.ImageID == "img-2" {
			if item.Status != "failed" || !strings.Contains(item.Reason, "boom") {
				t.Fatalf("失败项状态/原因为 %q/%q", item.Status, item.Reason)
			}
		}
	}
}

// T-P3B-06: an image that is not in the pool cannot be extracted (422).
func TestExtractOnlyLikedImages(t *testing.T) {
	store := openTempStore(t)
	source := &fakeSpecSource{data: map[string]SpecSourceData{
		"img-liked":   sampleExtractSource("img-liked"),
		"img-unliked": sampleExtractSource("img-unliked"),
	}}
	queue, err := NewExtractQueue(store, source, fakeLiked{liked: map[string]bool{"img-liked": true}})
	if err != nil {
		t.Fatalf("构造队列失败: %v", err)
	}

	err = queue.Enqueue("img-unliked")
	if !errors.Is(err, ErrExtractNotLiked) {
		t.Fatalf("未喜欢的图片入队错误为 %v，要求 ErrExtractNotLiked", err)
	}
	if got := HTTPStatus(err); got != 422 {
		t.Fatalf("HTTP 状态为 %d，要求 422", got)
	}
	if got := ErrorCode(err); got != "extract_not_liked" {
		t.Fatalf("错误码为 %q，要求 extract_not_liked", got)
	}
	if stats, err := queue.Stats(); err != nil || stats.Total != 0 {
		t.Fatalf("被拒图片不应入队，stats=%+v err=%v", stats, err)
	}

	if err := queue.Enqueue("img-liked"); err != nil {
		t.Fatalf("已喜欢图片入队失败: %v", err)
	}
	if stats, err := queue.Stats(); err != nil || stats.Pending != 1 {
		t.Fatalf("已喜欢图片应入队，stats=%+v err=%v", stats, err)
	}
}

// T-P3B-07: vision is opt-in. Disabled means 403 with zero outbound traffic;
// enabled means exactly the six visual fields change.
func TestVisionRequiresOptIn(t *testing.T) {
	store := openTempStore(t)
	source := &fakeSpecSource{data: map[string]SpecSourceData{"img-1": sampleExtractSource("img-1")}}
	extractor := NewExtractor(store, source)
	before, _, err := extractor.ExtractFromSpec("img-1")
	if err != nil {
		t.Fatalf("提取失败: %v", err)
	}
	beforeJSON, err := store.CardJSON(GeneIDForImage("img-1"))
	if err != nil {
		t.Fatalf("读取 card_json 失败: %v", err)
	}

	patch := `{"face_position":"left_third","bg_split":"left_dark_right_bright",` +
		`"brightest":"面部高光","motion_line":"自左下向右上","dof":"shallow","fx":["轻雾","浮尘"]}`
	client, hits := newCloudClient(t, chatStub(t, patch))

	vision := &VisionExtractor{Store: store, Client: client, AllowImageUpload: false}
	_, _, err = vision.ExtractWithVision(context.Background(), "img-1")
	if !errors.Is(err, ErrUploadNotAllowed) {
		t.Fatalf("未开启上传时错误为 %v，要求 ErrUploadNotAllowed", err)
	}
	if got := HTTPStatus(err); got != 403 {
		t.Fatalf("HTTP 状态为 %d，要求 403", got)
	}
	if got := client.CallCount(); got != 0 {
		t.Fatalf("未开启上传时云端调用次数为 %d，要求 0", got)
	}
	if got := atomic.LoadInt64(hits); got != 0 {
		t.Fatalf("未开启上传时 httptest 命中次数为 %d，要求 0", got)
	}
	unchanged, err := store.CardJSON(GeneIDForImage("img-1"))
	if err != nil {
		t.Fatalf("再次读取 card_json 失败: %v", err)
	}
	if unchanged != beforeJSON {
		t.Fatal("被 403 拒绝的调用改写了 card_json")
	}

	vision.AllowImageUpload = true
	after, meta, err := vision.ExtractWithVision(context.Background(), "img-1")
	if err != nil {
		t.Fatalf("开启上传后视觉补全失败: %v", err)
	}
	if client.CallCount() != 1 {
		t.Fatalf("开启上传后云端调用次数为 %d，要求 1", client.CallCount())
	}
	if after.FacePosition != "left_third" || after.BgSplit != "left_dark_right_bright" ||
		after.Brightest != "面部高光" || after.MotionLine != "自左下向右上" ||
		after.Dof != "shallow" || !reflect.DeepEqual(after.Fx, []string{"轻雾", "浮尘"}) {
		t.Fatalf("视觉字段未按返回补全: %+v", after)
	}
	if meta.ReanalysisNeeded {
		t.Fatal("视觉补全后 reanalysis_needed 应为 0")
	}
	if meta.ExtractorVersion != "vision-v1" {
		t.Fatalf("extractor_version 为 %q，要求 vision-v1", meta.ExtractorVersion)
	}
	// The other thirty fields must be byte-identical to the spec extraction.
	if !reflect.DeepEqual(withoutVisual(before), withoutVisual(after)) {
		t.Fatal("视觉补全改写了非视觉字段")
	}
}

func withoutVisual(card GeneCard) GeneCard {
	card.FacePosition = ""
	card.BgSplit = ""
	card.Brightest = ""
	card.MotionLine = ""
	card.Dof = ""
	card.Fx = nil
	return card
}

// T-P3B-08: running the same batch twice writes nothing and counts nothing.
func TestExtractQueueIdempotent(t *testing.T) {
	store := openTempStore(t)
	source := &fakeSpecSource{data: map[string]SpecSourceData{}}
	liked := fakeLiked{liked: map[string]bool{}}
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("img-%d", i)
		source.data[id] = sampleExtractSource(id)
		liked.liked[id] = true
	}
	queue, err := NewExtractQueue(store, source, liked)
	if err != nil {
		t.Fatalf("构造队列失败: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := queue.Enqueue(fmt.Sprintf("img-%d", i)); err != nil {
			t.Fatalf("入队失败: %v", err)
		}
	}

	first, err := queue.RunBatch()
	if err != nil {
		t.Fatalf("首次批量失败: %v", err)
	}
	if first.Extracted != 3 || first.Failed != 0 {
		t.Fatalf("首次批量 extracted=%d failed=%d，要求 3/0", first.Extracted, first.Failed)
	}
	statsAfterFirst, err := queue.Stats()
	if err != nil {
		t.Fatalf("读取统计失败: %v", err)
	}

	second, err := queue.RunBatch()
	if err != nil {
		t.Fatalf("二次批量失败: %v", err)
	}
	if second.Pending != 0 || second.Extracted != 0 || second.Reused != 0 || second.Failed != 0 {
		t.Fatalf("二次批量仍在工作: %+v", second)
	}
	if len(second.Items) != 0 {
		t.Fatalf("二次批量处理了 %d 项，要求 0", len(second.Items))
	}
	if got := countGeneCards(t, store); got != 3 {
		t.Fatalf("重复批量后卡数为 %d，要求 3", got)
	}
	statsAfterSecond, err := queue.Stats()
	if err != nil {
		t.Fatalf("读取统计失败: %v", err)
	}
	if statsAfterSecond != statsAfterFirst {
		t.Fatalf("重复批量改变了计数: 前 %+v 后 %+v", statsAfterFirst, statsAfterSecond)
	}
	if statsAfterSecond.Extracted != 3 || statsAfterSecond.Total != 3 {
		t.Fatalf("最终统计为 %+v，要求 extracted=3 total=3", statsAfterSecond)
	}
}
