package director

// P8 任务五的自检：T-P8-15。
// 表空且无环境变量 → POST /api/zmf/gacha/plan 返回 503 config_missing。
// 不连云端：这里验证的是「未配置时一个规划请求都不许发出去」。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/config"
)

// missingConfigCards 是最小的卡池端口：规划请求在读卡阶段之前就该被拦住。
type missingConfigCards struct{}

func (missingConfigCards) ActiveCard(string) (CardBrief, error) { return CardBrief{}, ErrCardNotFound }

func (missingConfigCards) ActiveCards() ([]CardBrief, error) { return nil, nil }

// T-P8-15：云端配置缺失（表空且无环境变量）→ POST /gacha/plan 返回 503 config_missing。
func TestDirectorReturns503WhenConfigMissing(t *testing.T) {
	// 与生产接线同形：配置由 provider 现场合成，这里让表与环境变量都为空。
	config.UseStore(nil)
	t.Cleanup(func() { config.UseStore(nil) })
	for _, name := range []string{config.EnvBaseURL, config.EnvModel, config.EnvAPIKey, config.EnvTimeoutSec, config.EnvAllowImageUpload} {
		t.Setenv(name, "")
	}

	root := t.TempDir()
	service, err := NewService(ServiceConfig{
		DBPath:  filepath.Join(root, "director.sqlite"),
		DataDir: root,
		Cards:   missingConfigCards{},
		ClientProvider: func() (*Client, error) {
			cloud, err := config.LoadCloudConfig()
			if err != nil {
				return nil, fmt.Errorf("%w: %s", ErrCloudConfigMissing, err)
			}
			return NewClient(CloudConfig{
				BaseURL: cloud.BaseURL,
				Model:   cloud.Model,
				APIKey:  cloud.APIKey,
				Timeout: time.Duration(cloud.TimeoutSec) * time.Second,
			})
		},
	})
	if err != nil {
		t.Fatalf("构造导演层失败: %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })

	api := &DirectorAPI{Service: service}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/zmf/gacha/plan",
		strings.NewReader(`{"world_id":"w-rain","count":2}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	api.Handler().ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("未配置云端时状态码 = %d, 期望 503, body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误体失败: %v, body=%s", err, rr.Body.String())
	}
	if body.Code != "config_missing" {
		t.Fatalf("code = %q, 期望 config_missing", body.Code)
	}
	if !strings.Contains(body.Message, "尚未配置 AI 服务") {
		t.Fatalf("错误提示应为中文且指明设置页: %q", body.Message)
	}
}
