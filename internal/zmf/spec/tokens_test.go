package spec

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestZ16TokenAuditSixSegmentsAndSubjectThinThreshold(t *testing.T) {
	subject := strings.Repeat("主", 20)
	result := Result{
		OutputMode: "natural",
		Prompt:     strings.Join([]string{subject, strings.Repeat("构", 30), strings.Repeat("光", 20), strings.Repeat("风", 20), strings.Repeat("境", 10)}, "\n\n"),
	}
	result.PromptChars = VisibleLen(result.Prompt)
	audit := AuditResult(result)
	if len(audit.Segments) != 6 || audit.TotalChars != 100 || audit.SubjectIdx != 2 {
		t.Fatalf("audit=%+v", audit)
	}
	want := []struct {
		key   string
		label string
		chars int
	}{
		{TokenSegmentPrefix, "画质前缀", 0}, {TokenSegmentSubject, "主体", 20}, {TokenSegmentEnvironment, "环境配角", 10},
		{TokenSegmentComposition, "构图", 30}, {TokenSegmentLight, "光线", 20}, {TokenSegmentTexture, "纹理风格", 20},
	}
	for index, expected := range want {
		segment := audit.Segments[index]
		if segment.Index != index+1 || segment.Key != expected.key || segment.Label != expected.label || segment.Chars != expected.chars {
			t.Fatalf("segment %d=%+v want %+v", index, segment, expected)
		}
		if segment.Share != float64(expected.chars)/100 {
			t.Fatalf("segment %d share=%v", index, segment.Share)
		}
	}
	if audit.SubjectShare() != 0.2 || !audit.HasWarning(WarningSubjectThin) || len(audit.Warnings) != 1 {
		t.Fatalf("thin subject not flagged: %+v", audit)
	}
	if audit.SubjectThin != SubjectThinThreshold || SubjectThinThreshold != 0.25 {
		t.Fatalf("threshold=%v", audit.SubjectThin)
	}
	// 25% exactly is not thin; 1 char less is.
	exact := map[string]string{TokenSegmentSubject: strings.Repeat("主", 25), TokenSegmentComposition: strings.Repeat("构", 75)}
	if audit := AuditTokens(exact, 100); audit.SubjectShare() != 0.25 || audit.HasWarning(WarningSubjectThin) {
		t.Fatalf("25%% flagged thin: %+v", audit)
	}
	if audit := AuditTokens(map[string]string{TokenSegmentSubject: strings.Repeat("主", 24)}, 100); !audit.HasWarning(WarningSubjectThin) {
		t.Fatalf("24%% not flagged: %+v", audit)
	}
	// Empty and zero-length inputs never divide by zero.
	if audit := AuditTokens(nil, 0); audit.TotalChars != 0 || len(audit.Segments) != 6 || audit.Segments[1].Share != 0 || audit.HasWarning(WarningSubjectThin) != true {
		t.Fatalf("empty audit=%+v", audit)
	}
	// A healthy natural result carries no warning and the subject share equals Result.Ratios.subject.
	healthy := Result{OutputMode: "natural", Prompt: strings.Join([]string{strings.Repeat("主", 60), strings.Repeat("构", 20), strings.Repeat("光", 20), strings.Repeat("风", 20), ""}, "\n\n")}
	healthy.PromptChars = VisibleLen(healthy.Prompt)
	audit = AuditResult(healthy)
	if audit.HasWarning(WarningSubjectThin) || audit.SubjectShare() != 0.5 || audit.Segments[2].Chars != 0 || audit.Segments[4].Key != TokenSegmentLight {
		t.Fatalf("healthy audit=%+v", audit)
	}
	// bbox prompts are measured from the captions.
	bbox := Result{OutputMode: "bbox", Prompt: "{}", PromptChars: 90, Layout: map[string]any{
		"items":   []any{map[string]any{"caption": strings.Repeat("主", 30)}},
		"summary": map[string]any{"caption": strings.Repeat("风", 60)},
	}}
	bboxAudit := AuditResult(bbox)
	if bboxAudit.SubjectShare() != 1.0/3 || bboxAudit.Segments[1].Chars != 30 || bboxAudit.Segments[5].Chars != 60 || bboxAudit.HasWarning(WarningSubjectThin) {
		t.Fatalf("bbox audit=%+v", bboxAudit)
	}
	raw, _ := json.Marshal(bboxAudit)
	if !strings.Contains(string(raw), `"index":2,"key":"subject","label":"主体","chars":30,"share":0.3333`) {
		t.Fatalf("wire=%s", raw)
	}
}

const legacyPromptMOSS1 = "细节丰富的绘画感 AI 奇幻电影静帧：冷青天空下，一名朱红兜帽、靛蓝长裙的女子骑在驼背上怀抱木琵琶，位于画面中央偏右；左前景是一匹被下缘裁切的骆驼，右侧一名士兵骑驼、一名披甲士兵站在驼旁，远处废墟前可见两只大型长颈恐龙，右侧一只身体部分出画。低角度暖光勾亮人物与砂岩城垒，驼毛、布帛、木器和鳞甲纹理清晰。"
const legacyPromptMOSS2 = "细节丰富的绘画感 AI 奇幻电影静帧：一名束发留须、身穿靛蓝长袍的男子位于右前景并面向镜头；两名成年行者和一名圆耳矮小人物沿海边木栈桥向远处排列，左侧可见一只白色尖耳四足兽和一头背负甲壳的青绿色巨兽。陡峭岩壁与木栏杆框住海湾和远处村镇，阴天漫射光照出湿木、粗布、兽毛与甲壳的纹理。"

func TestZ15ReversePromptMOSSExtractsDraftAndFlagsMigrationReview(t *testing.T) {
	cases := []struct {
		name       string
		prompt     string
		subject    string
		appearance string
		action     string
		position   string
		env        []string
		light      string
		texture    string
	}{
		{"沙城驼琶", legacyPromptMOSS1, "一名朱红兜帽、靛蓝长裙的女子", "朱红兜帽、靛蓝长裙", "骑在驼背上怀抱木琵琶", "center",
			[]string{"冷青天空下", "左前景是一匹被下缘裁切的骆驼", "右侧一名士兵骑驼、一名披甲士兵站在驼旁"},
			"低角度暖光勾亮人物与砂岩城垒", "驼毛、布帛、木器和鳞甲纹理清晰"},
		{"海栈异行", legacyPromptMOSS2, "一名束发留须、身穿靛蓝长袍的男子", "束发留须、身穿靛蓝长袍", "面向镜头", "right",
			[]string{"两名成年行者和一名圆耳矮小人物沿海边木栈桥向远处排列", "左侧可见一只白色尖耳四足兽和一头背负甲壳的青绿色巨兽"},
			"阴天漫射光照出湿木、粗布、兽毛与甲壳的纹理", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			draft, err := ReversePromptMOSS(tc.prompt, "标题")
			if err != nil {
				t.Fatal(err)
			}
			if draft.Source != PromptMOSSSource || draft.Draft["hero_subject"] != tc.subject || draft.Draft["hero_appearance"] != tc.appearance || draft.Draft["hero_action"] != tc.action || draft.Draft["focal_position"] != tc.position || draft.Draft["theme_id"] != "标题" {
				t.Fatalf("draft=%+v", draft.Draft)
			}
			if got := draft.Draft["supporting_environment"].([]string); len(got) != len(tc.env) || strings.Join(got, "|") != strings.Join(tc.env, "|") {
				t.Fatalf("environment=%v want %v", got, tc.env)
			}
			if draft.Segments[TokenSegmentPrefix] != "细节丰富的绘画感 AI 奇幻电影静帧" || draft.Segments[TokenSegmentLight] != tc.light || draft.Segments[TokenSegmentTexture] != tc.texture {
				t.Fatalf("segments=%+v", draft.Segments)
			}
			// Structured catalog fields are never guessed: they stay absent and flagged.
			for _, field := range []string{"hero_relation", "visual_hook", "style_id", "color_id", "layout_id", "recipe_id", "source_asset_ids", "lamp"} {
				if _, exists := draft.Draft[field]; exists {
					t.Fatalf("field %q was invented: %v", field, draft.Draft[field])
				}
			}
			if !draft.MigrationReview.Required || strings.Join(draft.MigrationReview.Missing, ",") != "hero_relation,visual_hook,style_id,color_id,layout_id,source_asset_ids" {
				t.Fatalf("migration review=%+v", draft.MigrationReview)
			}
			// The Spec draft carries fields only: no raw prompt, no quality prefix.
			raw, _ := json.Marshal(draft.Draft)
			if strings.Contains(string(raw), "prompt") || strings.Contains(string(raw), "细节丰富的绘画感") || strings.Contains(string(raw), tc.prompt) {
				t.Fatalf("draft leaks raw prompt text: %s", raw)
			}
			// The same six-segment audit drives the compile preview.
			if len(draft.Audit.Segments) != 6 || draft.Audit.Segments[1].Key != TokenSegmentSubject || draft.Audit.Segments[1].Index != 2 || draft.Audit.TotalChars != VisibleLen(tc.prompt) {
				t.Fatalf("audit=%+v", draft.Audit)
			}
			if draft.Audit.Segments[1].Chars != VisibleLen(draft.Segments[TokenSegmentSubject]) || draft.Audit.Segments[2].Chars != VisibleLen(draft.Segments[TokenSegmentEnvironment]) {
				t.Fatalf("segment chars=%+v", draft.Audit.Segments)
			}
		})
	}
	// The legacy prompts are exactly the thin-subject case the audit guards.
	first, _ := ReversePromptMOSS(legacyPromptMOSS1, "")
	if first.Audit.TotalChars != 150 || first.Audit.Segments[1].Chars != 25 || !first.Audit.HasWarning(WarningSubjectThin) {
		t.Fatalf("legacy audit=%+v", first.Audit)
	}
	if first.Audit.SubjectShare() != 25.0/150 {
		t.Fatalf("subject share=%v", first.Audit.SubjectShare())
	}
	second, _ := ReversePromptMOSS(legacyPromptMOSS2, "")
	if second.Audit.TotalChars != 138 || second.Audit.Segments[1].Chars != 21 || !second.Audit.HasWarning(WarningSubjectThin) {
		t.Fatalf("legacy audit=%+v", second.Audit)
	}
	if second.Segments[TokenSegmentComposition] != "右前景，陡峭岩壁与木栏杆框住海湾和远处村镇" {
		t.Fatalf("composition segment=%q", second.Segments[TokenSegmentComposition])
	}
	// An unparseable prompt yields an empty, flagged draft instead of an error.
	opaque, err := ReversePromptMOSS("飞流直下三千尺", "")
	if err != nil || len(opaque.Draft) != 0 || !opaque.MigrationReview.Required || opaque.Segments[TokenSegmentSubject] != "飞流直下三千尺" || !strings.Contains(strings.Join(opaque.MigrationReview.Missing, ","), "hero_subject") {
		t.Fatalf("opaque=%+v err=%v", opaque, err)
	}
	if _, err := ReversePromptMOSS("   ", ""); err == nil {
		t.Fatal("empty prompt accepted")
	}
	var specErr *Error
	if _, err := ReversePromptMOSS("", ""); !errors.As(err, &specErr) || specErr.Code != "invalid_spec" {
		t.Fatalf("empty prompt error=%v", err)
	}
	titled, err := ReversePromptMOSS("画面：一名女子站在楼阁上。月光照在瓦面上。", strings.Repeat("题", 200))
	if err != nil {
		t.Fatal(err)
	}
	if title, _ := titled.Draft["theme_id"].(string); len([]rune(title)) != 160 {
		t.Fatalf("title not clipped: %d", len([]rune(title)))
	}
	// "站在楼阁上" is an action, not a positional copula: no focal_position is inferred.
	if titled.Draft["hero_subject"] != "一名女子" || titled.Draft["hero_action"] != "站在楼阁上" || titled.Draft["focal_position"] != nil || titled.Segments[TokenSegmentLight] != "月光照在瓦面上" {
		t.Fatalf("titled draft=%+v segments=%+v", titled.Draft, titled.Segments)
	}
}
