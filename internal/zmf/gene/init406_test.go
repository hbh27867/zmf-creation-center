package gene

// P8 任务七的自检：T-P8-20 / T-P8-21 / T-P8-22 / T-P8-23。
// 全部夹具在 t.TempDir() 里构造，不读用户真实数据目录里的任何产物。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFixturePNG 写一个内容不同的假 PNG。扫描只读字节流算哈希，不需要真的能解码。
func writeFixturePNG(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建夹具目录: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写夹具 PNG: %v", err)
	}
	return path
}

func newInitStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "gacha.sqlite"))
	if err != nil {
		t.Fatalf("打开基因库: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func postInit(t *testing.T, api *Init406API) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/zmf/gene/init-406", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	api.Handler().ServeHTTP(rr, req)
	return rr
}

// T-P8-20：临时目录放 5 个内容不同的 PNG → 返回 5 条，5 个 SHA-256 互不相同。
func TestScanBatchDirFindsAllPNG(t *testing.T) {
	dir := t.TempDir()
	for index := 0; index < 5; index++ {
		writeFixturePNG(t, dir, fmt.Sprintf("shot-%d.png", index), fmt.Sprintf("bytes-%d", index))
	}
	// 子目录里的 PNG 也要被扫到。
	writeFixturePNG(t, dir, filepath.Join("nested", "shot-9.png"), "bytes-9")

	images, warnings, err := ScanBatchDir(dir)
	if err != nil {
		t.Fatalf("ScanBatchDir 失败: %v", err)
	}
	if len(images) != 6 {
		t.Fatalf("扫到 %d 张, 期望 6（5 张 + 子目录 1 张）", len(images))
	}
	seen := map[string]struct{}{}
	for _, image := range images {
		if image.SHA256 == "" {
			t.Fatalf("缺 SHA-256: %+v", image)
		}
		if _, dup := seen[image.SHA256]; dup {
			t.Fatalf("SHA-256 重复: %s", image.SHA256)
		}
		seen[image.SHA256] = struct{}{}
	}
	if len(warnings) != 6 {
		t.Fatalf("没有 sidecar 的图应各记一条 warning，实际 %d 条: %v", len(warnings), warnings)
	}
}

// T-P8-21：PNG 带同名 .zmf.json → image_id 与 task_id 取自 sidecar；无 sidecar 的那张进 warnings。
func TestScanBatchDirReadsSidecar(t *testing.T) {
	dir := t.TempDir()
	withSidecar := writeFixturePNG(t, dir, "a.png", "bytes-a")
	writeFixturePNG(t, dir, "b.png", "bytes-b")
	sidecar := withSidecar + ".zmf.json"
	if err := os.WriteFile(sidecar, []byte(`{"image_id":"img-from-sidecar","task_id":"task-from-sidecar"}`), 0o644); err != nil {
		t.Fatalf("写 sidecar: %v", err)
	}

	images, warnings, err := ScanBatchDir(dir)
	if err != nil {
		t.Fatalf("ScanBatchDir 失败: %v", err)
	}
	if len(images) != 2 {
		t.Fatalf("扫到 %d 张, 期望 2", len(images))
	}
	var fromSidecar, fromName BatchImage
	for _, image := range images {
		if filepath.Base(image.Path) == "a.png" {
			fromSidecar = image
		} else {
			fromName = image
		}
	}
	if fromSidecar.ImageID != "img-from-sidecar" || fromSidecar.TaskID != "task-from-sidecar" {
		t.Fatalf("sidecar 字段没有生效: %+v", fromSidecar)
	}
	if fromName.ImageID != "b" || fromName.TaskID != "" {
		t.Fatalf("无 sidecar 时应取文件名且 task_id 为空: %+v", fromName)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "b.png") {
		t.Fatalf("warnings 应只含无 sidecar 的那张: %v", warnings)
	}
}

// T-P8-22：其中一个文件不可读 → 返回其余 4 条，warnings 含该文件名，error 为 nil。
func TestScanBatchDirSkipsBrokenFile(t *testing.T) {
	dir := t.TempDir()
	for index := 0; index < 5; index++ {
		writeFixturePNG(t, dir, fmt.Sprintf("shot-%d.png", index), fmt.Sprintf("bytes-%d", index))
	}

	// Windows 上没有特权就造不出「不可读文件」，所以这里替换读文件的接缝。
	original := readFile
	t.Cleanup(func() { readFile = original })
	readFile = func(path string) ([]byte, error) {
		if filepath.Base(path) == "shot-2.png" {
			return nil, fmt.Errorf("模拟不可读")
		}
		return original(path)
	}

	images, warnings, err := ScanBatchDir(dir)
	if err != nil {
		t.Fatalf("单个文件读失败不得中断整批, err=%v", err)
	}
	if len(images) != 4 {
		t.Fatalf("返回 %d 张, 期望其余 4 张", len(images))
	}
	found := false
	for _, warning := range warnings {
		if strings.Contains(warning, "shot-2.png") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings 应含不可读的文件名: %v", warnings)
	}
}

// T-P8-23：连续执行两次 → 第二次 NewEntries=0、Skipped=5；接口第二次调用返回 409。
func TestInit406CacheIdempotent(t *testing.T) {
	dir := t.TempDir()
	for index := 0; index < 5; index++ {
		writeFixturePNG(t, dir, fmt.Sprintf("shot-%d.png", index), fmt.Sprintf("bytes-%d", index))
	}

	store := newInitStore(t)
	first, err := store.Init406Cache(dir)
	if err != nil {
		t.Fatalf("第一次初始化失败: %v", err)
	}
	if first.Total != 5 || first.NewEntries != 5 || first.Skipped != 0 {
		t.Fatalf("第一次报告 = %+v, 期望 Total=5 NewEntries=5 Skipped=0", first)
	}
	second, err := store.Init406Cache(dir)
	if err != nil {
		t.Fatalf("第二次初始化失败: %v", err)
	}
	if second.NewEntries != 0 || second.Skipped != 5 {
		t.Fatalf("第二次报告 = %+v, 期望 NewEntries=0 Skipped=5", second)
	}

	// 接口一侧：缓存已非空时第二次调用必须 409，不再扫描。
	apiStore := newInitStore(t)
	api := &Init406API{Store: apiStore, BatchDir: func() string { return dir }}
	if rr := postInit(t, api); rr.Code != http.StatusOK {
		t.Fatalf("接口第一次调用状态码 = %d, 期望 200, body=%s", rr.Code, rr.Body.String())
	}
	rr := postInit(t, api)
	if rr.Code != http.StatusConflict {
		t.Fatalf("接口第二次调用状态码 = %d, 期望 409, body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Code          string `json:"code"`
		ExistingCount int    `json:"existing_count"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析 409 响应失败: %v, body=%s", err, rr.Body.String())
	}
	if body.Code != "already_initialized" {
		t.Fatalf("code = %q, 期望 already_initialized", body.Code)
	}
	if body.ExistingCount != 5 {
		t.Fatalf("existing_count = %d, 期望 5", body.ExistingCount)
	}
}
