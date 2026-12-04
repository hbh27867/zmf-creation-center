package config

// P8 任务五的自检：T-P8-11 / T-P8-12 / T-P8-13 / T-P8-14。
// 全部用临时目录里的 director.sqlite，不连云端，不读用户真实配置。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func newCloudStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "director.sqlite"))
	if err != nil {
		t.Fatalf("打开配置库失败: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	// 这几条测试都要断言「表与环境变量谁赢」，先把环境清干净。
	for _, name := range []string{EnvBaseURL, EnvModel, EnvAPIKey, EnvTimeoutSec, EnvAllowImageUpload} {
		t.Setenv(name, "")
	}
	return store
}

func doCloud(t *testing.T, handler http.Handler, method string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == nil {
		reader = strings.NewReader("")
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("编码请求体: %v", err)
		}
		reader = strings.NewReader(string(raw))
	}
	target := "/api/zmf/settings/cloud"
	if method == http.MethodPost {
		// 读写是两条路径：路由表要求一条路径只能挂一个方法。
		target = "/api/zmf/settings/cloud/save"
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:8787"+target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

// T-P8-11：设置密钥后 GET，响应体全文不含密钥的任何子串，且 api_key_set=true。
func TestCloudConfigGetNeverReturnsKey(t *testing.T) {
	store := newCloudStore(t)
	handler := store.Handler()

	if rr := doCloud(t, handler, http.MethodPost, map[string]any{
		"base_url": "https://cloud.example",
		"model":    "stub-model",
		"api_key":  "stub-key",
	}); rr.Code != http.StatusOK {
		t.Fatalf("保存配置状态码 = %d, 期望 200, body=%s", rr.Code, rr.Body.String())
	}

	rr := doCloud(t, handler, http.MethodGet, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET 状态码 = %d, 期望 200, body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "stub-key") {
		t.Fatalf("响应体泄露了密钥: %s", body)
	}
	var decoded struct {
		APIKeySet bool `json:"api_key_set"`
	}
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, body)
	}
	if !decoded.APIKeySet {
		t.Fatalf("api_key_set 应为 true: %s", body)
	}
}

// T-P8-12：POST 时 api_key="" → 旧值保留，api_key_set 仍为 true。
func TestCloudConfigEmptyKeyKeepsOld(t *testing.T) {
	store := newCloudStore(t)
	handler := store.Handler()

	if rr := doCloud(t, handler, http.MethodPost, map[string]any{
		"base_url": "https://cloud.example",
		"model":    "stub-model",
		"api_key":  "stub-key",
	}); rr.Code != http.StatusOK {
		t.Fatalf("首次保存状态码 = %d, body=%s", rr.Code, rr.Body.String())
	}

	rr := doCloud(t, handler, http.MethodPost, map[string]any{
		"base_url": "https://cloud.example",
		"model":    "stub-model-2",
		"api_key":  "",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("空密钥保存状态码 = %d, 期望 200, body=%s", rr.Code, rr.Body.String())
	}
	var decoded struct {
		APIKeySet bool   `json:"api_key_set"`
		Model     string `json:"model"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if !decoded.APIKeySet {
		t.Fatalf("空密钥不得清掉旧值: %s", rr.Body.String())
	}
	if decoded.Model != "stub-model-2" {
		t.Fatalf("model = %q, 期望 stub-model-2", decoded.Model)
	}
	rows, err := store.All()
	if err != nil {
		t.Fatalf("读配置表: %v", err)
	}
	if rows[KeyAPIKey] != "stub-key" {
		t.Fatalf("表内密钥被改动: %q", MaskKey(rows[KeyAPIKey]))
	}
}

// T-P8-13：base_url="not-a-url" → 422 config_invalid_url。
func TestCloudConfigInvalidURLReturns422(t *testing.T) {
	store := newCloudStore(t)
	rr := doCloud(t, store.Handler(), http.MethodPost, map[string]any{
		"base_url": "not-a-url",
		"model":    "stub-model",
	})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法 base_url 状态码 = %d, 期望 422, body=%s", rr.Code, rr.Body.String())
	}
	var decoded struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("解析错误体: %v", err)
	}
	if decoded.Code != "config_invalid_url" {
		t.Fatalf("code = %q, 期望 config_invalid_url", decoded.Code)
	}
}

// T-P8-32（验收补漏）：timeout_sec 越界 → 422 config_invalid_timeout；边界值必须通过。
func TestCloudConfigTimeoutOutOfRangeReturns422(t *testing.T) {
	store := newCloudStore(t)
	handler := store.Handler()

	for _, seconds := range []int{0, -1, 601} {
		rr := doCloud(t, handler, http.MethodPost, map[string]any{
			"base_url":    "https://cloud.example",
			"model":       "stub-model",
			"timeout_sec": seconds,
		})
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("timeout_sec=%d 状态码 = %d, 期望 422, body=%s", seconds, rr.Code, rr.Body.String())
		}
		var decoded struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("解析错误体: %v", err)
		}
		if decoded.Code != "config_invalid_timeout" {
			t.Fatalf("timeout_sec=%d code = %q, 期望 config_invalid_timeout", seconds, decoded.Code)
		}
	}

	// 边界内必须放行，否则上面的 422 可能只是「一律拒绝」。
	for _, seconds := range []int{MinTimeoutSec, MaxTimeoutSec} {
		rr := doCloud(t, handler, http.MethodPost, map[string]any{
			"base_url":    "https://cloud.example",
			"model":       "stub-model",
			"timeout_sec": seconds,
		})
		if rr.Code != http.StatusOK {
			t.Fatalf("timeout_sec=%d 应通过, 实际 %d, body=%s", seconds, rr.Code, rr.Body.String())
		}
	}

	// MaskKey 的契约：空值保持空，非空一律掩码。
	if MaskKey("") != "" || MaskKey("   ") != "" {
		t.Fatalf("空密钥必须保持空")
	}
	if MaskKey("stub-key") != Masked {
		t.Fatalf("非空密钥必须被掩码")
	}
}

// T-P8-14：表与环境变量都有值 → 生效的是环境变量。
func TestCloudConfigEnvOverridesDB(t *testing.T) {
	store := newCloudStore(t)
	if err := store.Set(KeyBaseURL, "https://from-table.example"); err != nil {
		t.Fatalf("写表: %v", err)
	}
	if err := store.Set(KeyModel, "table-model"); err != nil {
		t.Fatalf("写表: %v", err)
	}
	if err := store.Set(KeyAPIKey, "stub-key"); err != nil {
		t.Fatalf("写表: %v", err)
	}
	UseStore(store)
	t.Cleanup(func() { UseStore(nil) })

	t.Setenv(EnvBaseURL, "https://from-env.example")
	cfg, err := LoadCloudConfig()
	if err != nil {
		t.Fatalf("LoadCloudConfig: %v", err)
	}
	if cfg.BaseURL != "https://from-env.example" {
		t.Fatalf("生效 base_url = %q, 期望环境变量值", cfg.BaseURL)
	}
	if cfg.Model != "table-model" {
		t.Fatalf("未设环境变量的 model 应回落到表: %q", cfg.Model)
	}
	rows, err := store.All()
	if err != nil {
		t.Fatalf("读配置表: %v", err)
	}
	if rows[KeyBaseURL] != "https://from-table.example" {
		t.Fatalf("环境变量不得改写表: %q", rows[KeyBaseURL])
	}
}
