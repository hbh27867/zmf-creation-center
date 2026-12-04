// Package config owns the cloud (AI service) configuration of the director
// layer: where it is written, how it is read back and what may be shown.
//
// P8 任务五（阻断项 B1）。优先级固定为：环境变量 > director.sqlite 的
// cloud_config 表 > 内置默认值。密钥永不回传前端，永不进日志。
package config

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Environment variable names. They win over the table.
const (
	EnvBaseURL          = "ZMF_CLOUD_BASE_URL"
	EnvModel            = "ZMF_CLOUD_MODEL"
	EnvAPIKey           = "ZMF_CLOUD_API_KEY"
	EnvTimeoutSec       = "ZMF_CLOUD_TIMEOUT_SEC"
	EnvAllowImageUpload = "ZMF_ALLOW_IMAGE_UPLOAD"
)

// cloud_config row keys.
const (
	KeyBaseURL          = "base_url"
	KeyModel            = "model"
	KeyAPIKey           = "api_key"
	KeyTimeoutSec       = "timeout_sec"
	KeyAllowImageUpload = "allow_image_upload"
)

// Timeout bounds and the built-in default.
const (
	DefaultTimeoutSec = 60
	MinTimeoutSec     = 1
	MaxTimeoutSec     = 600
)

// Masked is what every log, event and response prints instead of the key.
const Masked = "***"

// ErrCloudConfigMissing means base_url, model or the key is still empty.
var ErrCloudConfigMissing = errors.New("config: 尚未配置 AI 服务")

// Error is the HTTP-shaped error of this package.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// MaskKey replaces a non-empty key with the mask. It is the mask helper of this
// package: an empty key stays empty so a caller can tell "not set" from "set".
//
// The settings responses never carry the key at all (only api_key_set), and the
// director's own log choke point is director.Client.redact, which uses its own
// Redacted constant. Both masks are the same three asterisks; this function
// exists for any future log, event or report written from this package.
func MaskKey(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return Masked
}

// CloudConfig is the effective configuration.
type CloudConfig struct {
	BaseURL          string
	Model            string
	APIKey           string
	TimeoutSec       int
	AllowImageUpload bool
}

const cloudConfigSchema = `CREATE TABLE IF NOT EXISTS cloud_config (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at DATETIME NOT NULL
)`

// Store owns the cloud_config table inside director.sqlite.
type Store struct {
	db *sql.DB
}

// Open creates (if missing) and opens the cloud_config table at path.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("config: 数据库路径为空")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(cloudConfigSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("config: 建 cloud_config 表失败: %w", err)
	}
	return &Store{db: db}, nil
}

// Close releases the handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Set writes one key.
func (s *Store) Set(key, value string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("config: 配置库未打开")
	}
	_, err := s.db.Exec(`INSERT INTO cloud_config (key, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("config: 写入配置失败: %w", err)
	}
	return nil
}

// All returns every stored row.
func (s *Store) All() (map[string]string, error) {
	rows := map[string]string{}
	if s == nil || s.db == nil {
		return rows, nil
	}
	result, err := s.db.Query(`SELECT key, value FROM cloud_config`)
	if err != nil {
		return nil, fmt.Errorf("config: 读取配置失败: %w", err)
	}
	defer result.Close()
	for result.Next() {
		var key, value string
		if err := result.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("config: 读取配置失败: %w", err)
		}
		rows[key] = value
	}
	return rows, result.Err()
}

var (
	activeMu sync.RWMutex
	active   *Store
)

// UseStore installs the store LoadCloudConfig reads from.
func UseStore(store *Store) {
	activeMu.Lock()
	defer activeMu.Unlock()
	active = store
}

// ActiveStore returns the installed store, or nil.
func ActiveStore() *Store {
	activeMu.RLock()
	defer activeMu.RUnlock()
	return active
}

// Compose merges the three sources: environment first, then the table, then the
// built-in defaults. It never returns an error, so a test can assert the
// precedence directly.
func Compose(getenv func(string) string, rows map[string]string) CloudConfig {
	pick := func(key, env string) string {
		if value := strings.TrimSpace(getenv(env)); value != "" {
			return value
		}
		return strings.TrimSpace(rows[key])
	}
	cfg := CloudConfig{
		BaseURL:    pick(KeyBaseURL, EnvBaseURL),
		Model:      pick(KeyModel, EnvModel),
		APIKey:     pick(KeyAPIKey, EnvAPIKey),
		TimeoutSec: DefaultTimeoutSec,
	}
	if raw := pick(KeyTimeoutSec, EnvTimeoutSec); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil {
			cfg.TimeoutSec = seconds
		}
	}
	switch strings.ToLower(pick(KeyAllowImageUpload, EnvAllowImageUpload)) {
	case "1", "true", "yes", "on":
		cfg.AllowImageUpload = true
	}
	return cfg
}

// LoadCloudConfig returns the effective configuration, or ErrCloudConfigMissing
// when base_url, model or the key is still empty.
func LoadCloudConfig() (CloudConfig, error) {
	rows := map[string]string{}
	if store := ActiveStore(); store != nil {
		loaded, err := store.All()
		if err != nil {
			return CloudConfig{}, err
		}
		rows = loaded
	}
	cfg := Compose(os.Getenv, rows)
	if cfg.BaseURL == "" || cfg.Model == "" || cfg.APIKey == "" {
		return cfg, fmt.Errorf("%w，请在设置页填写", ErrCloudConfigMissing)
	}
	return cfg, nil
}

// ValidateURL rejects anything that is not an http/https URL.
func ValidateURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return &Error{Status: http.StatusUnprocessableEntity, Code: "config_invalid_url", Message: "Base URL 必须是 http 或 https 地址"}
	}
	return nil
}

// ValidateTimeout rejects a timeout outside [MinTimeoutSec, MaxTimeoutSec].
func ValidateTimeout(seconds int) error {
	if seconds < MinTimeoutSec || seconds > MaxTimeoutSec {
		return &Error{Status: http.StatusUnprocessableEntity, Code: "config_invalid_timeout", Message: "超时必须是 1 到 600 秒"}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	status, code, message := http.StatusInternalServerError, "CONFIG_INTERNAL", "配置内部错误"
	var structured *Error
	if errors.As(err, &structured) {
		status, code, message = structured.Status, structured.Code, structured.Message
	}
	writeJSON(w, status, map[string]any{"error": message, "code": code})
}

// view is the response shape. The key itself never appears in it.
func view(cfg CloudConfig) map[string]any {
	return map[string]any{
		"base_url":           cfg.BaseURL,
		"model":              cfg.Model,
		"timeout_sec":        cfg.TimeoutSec,
		"allow_image_upload": cfg.AllowImageUpload,
		"api_key_set":        strings.TrimSpace(cfg.APIKey) != "",
	}
}

// Handler serves the two settings routes. They are two paths on purpose: the
// route table allows only one method per path.
func (s *Store) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/zmf/settings/cloud", s.handleGet)
	mux.HandleFunc("POST /api/zmf/settings/cloud/save", s.handlePost)
	return mux
}

func (s *Store) handleGet(w http.ResponseWriter, r *http.Request) {
	rows, err := s.All()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view(Compose(os.Getenv, rows)))
}

type cloudSettingsRequest struct {
	BaseURL          string  `json:"base_url"`
	Model            string  `json:"model"`
	APIKey           *string `json:"api_key"`
	TimeoutSec       *int    `json:"timeout_sec"`
	AllowImageUpload *bool   `json:"allow_image_upload"`
}

func (s *Store) handlePost(w http.ResponseWriter, r *http.Request) {
	var body cloudSettingsRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, &Error{Status: http.StatusBadRequest, Code: "INVALID_JSON", Message: "请求 JSON 无效"})
			return
		}
	}
	if err := ValidateURL(body.BaseURL); err != nil {
		writeError(w, err)
		return
	}
	if body.TimeoutSec != nil {
		if err := ValidateTimeout(*body.TimeoutSec); err != nil {
			writeError(w, err)
			return
		}
	}
	rows, err := s.All()
	if err != nil {
		writeError(w, err)
		return
	}
	if strings.TrimSpace(body.BaseURL) != "" {
		if err := s.Set(KeyBaseURL, strings.TrimSpace(body.BaseURL)); err != nil {
			writeError(w, err)
			return
		}
	}
	if strings.TrimSpace(body.Model) != "" {
		if err := s.Set(KeyModel, strings.TrimSpace(body.Model)); err != nil {
			writeError(w, err)
			return
		}
	}
	// An empty key keeps the stored one: the settings page never sends the
	// placeholder back, so an untouched field must not wipe the secret.
	if body.APIKey != nil && strings.TrimSpace(*body.APIKey) != "" {
		if err := s.Set(KeyAPIKey, strings.TrimSpace(*body.APIKey)); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.TimeoutSec != nil {
		if err := s.Set(KeyTimeoutSec, strconv.Itoa(*body.TimeoutSec)); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.AllowImageUpload != nil {
		if err := s.Set(KeyAllowImageUpload, strconv.FormatBool(*body.AllowImageUpload)); err != nil {
			writeError(w, err)
			return
		}
	}
	rows, err = s.All()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view(Compose(os.Getenv, rows)))
}
