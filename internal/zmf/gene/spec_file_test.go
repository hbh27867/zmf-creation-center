package gene

// FileSpecSource tests: the default P3.5 source adapter reads one JSON file per
// image and refuses to guess when the file is missing or malformed. No network,
// no image upload.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const specFileFixture = `{
  "source_image_sha256": "abc123",
  "ratio": "16:9",
  "prompt_compiled": "Style: 绢本设色; Subject: 女剑客 at top",
  "negative_full": "lowres, extra fingers",
  "negative_baseline": ["lowres"],
  "palette": ["#1B2A41", "#C8A165"],
  "mood": "雨夜",
  "story": "她在等一场雪",
  "image_path": "D:/works/a.png",
  "spec": {
    "subject_type": "女剑客",
    "shot": "中景",
    "composition": "三分法",
    "costume_outer": "披风"
  }
}`

// TestFileSpecSourceReadsRecord 覆盖字段映射：spec 段被解码，其余字段原样透传。
func TestFileSpecSourceReadsRecord(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "img-a.json"), []byte(specFileFixture), 0o644); err != nil {
		t.Fatalf("写出图单失败: %v", err)
	}
	source := NewFileSpecSource(dir)

	data, err := source.LoadSpecSource("img-a")
	if err != nil {
		t.Fatalf("读取出图单失败: %v", err)
	}
	if data.ImageID != "img-a" {
		t.Fatalf("image_id 应回落到文件名，实际 %q", data.ImageID)
	}
	if data.SourceSHA256 != "abc123" || data.Ratio != "16:9" || data.Mood != "雨夜" {
		t.Fatalf("字段映射不完整: %+v", data)
	}
	if data.Spec.SubjectType != "女剑客" || data.Spec.Shot != "中景" || data.Spec.Composition != "三分法" {
		t.Fatalf("spec 段没有解码: %+v", data.Spec)
	}
	if data.ImagePath != "D:/works/a.png" {
		t.Fatalf("image_path 应原样透传，实际 %q", data.ImagePath)
	}
	if err := data.check(); err != nil {
		t.Fatalf("完整出图单不应被 check 拒绝: %v", err)
	}
}

// TestFileSpecSourceMissingIsIncomplete 覆盖「文件不存在返回 source incomplete」。
func TestFileSpecSourceMissingIsIncomplete(t *testing.T) {
	source := NewFileSpecSource(t.TempDir())

	_, err := source.LoadSpecSource("img-missing")
	if !errors.Is(err, ErrSourceIncomplete) {
		t.Fatalf("缺出图单应返回 ErrSourceIncomplete，实际 %v", err)
	}
}

// TestFileSpecSourceRejectsBadInput 覆盖坏 JSON 与带路径分隔符的 image_id。
func TestFileSpecSourceRejectsBadInput(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("写出图单失败: %v", err)
	}
	source := NewFileSpecSource(dir)

	if _, err := source.LoadSpecSource("broken"); !errors.Is(err, ErrSourceIncomplete) {
		t.Fatalf("坏 JSON 应返回 ErrSourceIncomplete，实际 %v", err)
	}
	for _, imageID := range []string{"../secret", `a\b`, "sub/dir"} {
		if _, err := source.LoadSpecSource(imageID); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("image_id=%q 应被拒绝，实际 %v", imageID, err)
		}
	}
	if _, err := source.LoadSpecSource("  "); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("空 image_id 应被拒绝，实际 %v", err)
	}
}

// TestFileSpecSourceAcceptsSpecJSONKey 覆盖另一种写法：spec_json 与 spec 等价。
func TestFileSpecSourceAcceptsSpecJSONKey(t *testing.T) {
	dir := t.TempDir()
	body := strings.Replace(specFileFixture, `"spec": {`, `"spec_json": {`, 1)
	if err := os.WriteFile(filepath.Join(dir, "img-b.json"), []byte(body), 0o644); err != nil {
		t.Fatalf("写出图单失败: %v", err)
	}
	data, err := NewFileSpecSource(dir).LoadSpecSource("img-b")
	if err != nil {
		t.Fatalf("读取出图单失败: %v", err)
	}
	if data.Spec.SubjectType != "女剑客" {
		t.Fatalf("spec_json 也应被解码，实际 %+v", data.Spec)
	}
}
