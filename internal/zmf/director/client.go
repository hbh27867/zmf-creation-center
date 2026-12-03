package director

// P3 AI director cloud client.
//
// The director talks to one OpenAI-compatible chat/completions endpoint. The
// endpoint, model, key and timeout are injected through CloudConfig; nothing is
// hard-coded. The api key only ever travels in the Authorization header: it is
// never written to a response body, a log line or an error string. Every log
// line prints "***" instead of the key, and every error is passed through
// redact() before it leaves this file.
//
// A timeout or a non-2xx answer is returned to the caller as an error. There is
// deliberately no fallback to a local template: a failed plan must be visible,
// not silently replaced by canned jobs.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// DefaultCloudTimeout is cloud.timeout_sec when the config omits it.
	DefaultCloudTimeout = 60 * time.Second

	// Redacted is what every log line prints in place of the api key.
	Redacted = "***"

	// maxCloudResponseBytes caps a single cloud answer so a broken server
	// cannot exhaust memory.
	maxCloudResponseBytes = 8 << 20
)

// ErrCloudNotConfigured means one of base_url / model / api_key is empty.
var ErrCloudNotConfigured = errors.New("director: 云端未配置")

// ErrCloudFailed wraps every network / status / parse failure so the HTTP layer
// can map it to one stable code without inspecting error strings.
var ErrCloudFailed = errors.New("director: 云端请求失败")

// CloudConfig is the injectable cloud configuration. It mirrors the spec keys
// cloud.base_url / cloud.model / cloud.api_key / cloud.timeout_sec (default 60).
type CloudConfig struct {
	BaseURL string
	Model   string
	APIKey  string
	// Timeout defaults to DefaultCloudTimeout (60s).
	Timeout time.Duration
	// HTTPClient overrides the default client; tests inject httptest's client.
	HTTPClient *http.Client
	// Log receives one redacted line per call. nil disables logging.
	Log io.Writer
}

// Client is one cloud endpoint handle. It is safe for concurrent use: the call
// counter is atomic and the underlying http.Client is shared.
type Client struct {
	baseURL string
	model   string
	apiKey  string
	http    *http.Client
	log     io.Writer
	calls   atomic.Int64
}

// NewClient validates the injected config and builds a client. It never logs or
// returns the api key.
func NewClient(cfg CloudConfig) (*Client, error) {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("%w: cloud.base_url 为空", ErrCloudNotConfigured)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, fmt.Errorf("%w: cloud.model 为空", ErrCloudNotConfigured)
	}
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		return nil, fmt.Errorf("%w: cloud.api_key 为空", ErrCloudNotConfigured)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultCloudTimeout
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	}
	return &Client{
		baseURL: strings.TrimRight(base, "/"),
		model:   model,
		apiKey:  key,
		http:    httpClient,
		log:     cfg.Log,
	}, nil
}

// CallCount returns how many HTTP requests this client has issued. Tests use it
// to prove batching (one call per batch) and to prove the night run never calls
// the cloud.
func (c *Client) CallCount() int64 { return c.calls.Load() }

// Model is the configured model name, persisted as cloud_model on the plan.
func (c *Client) Model() string { return c.model }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Chat issues exactly one chat/completions request and returns the assistant
// message content. It increments CallCount before the request is sent, so a
// timed-out or failed call still counts.
func (c *Client) Chat(ctx context.Context, system, user string) (string, error) {
	endpoint := c.baseURL + "/chat/completions"
	payload := chatRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature: 0.2,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("%w: 编码云端请求失败: %v", ErrCloudFailed, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("%w: 构造云端请求失败: %v", ErrCloudFailed, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	c.calls.Add(1)
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		c.logf("chat failed model=%s endpoint=%s api_key=%s err=%s",
			c.model, safeEndpoint(endpoint), Redacted, c.redact(err.Error()))
		return "", fmt.Errorf("%w: %s", ErrCloudFailed, c.redact(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()

	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxCloudResponseBytes))
	if readErr != nil {
		c.logf("chat read failed model=%s endpoint=%s api_key=%s err=%s",
			c.model, safeEndpoint(endpoint), Redacted, c.redact(readErr.Error()))
		return "", fmt.Errorf("%w: 读取云端响应失败: %s", ErrCloudFailed, c.redact(readErr.Error()))
	}
	c.logf("chat model=%s endpoint=%s api_key=%s status=%d bytes=%d elapsed=%s",
		c.model, safeEndpoint(endpoint), Redacted, resp.StatusCode, len(data),
		time.Since(start).Round(time.Millisecond))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// The body is included for diagnosis but redacted first: a misbehaving
		// provider that echoes the Authorization header must not leak the key.
		c.logf("chat error body model=%s status=%d api_key=%s body=%s",
			c.model, resp.StatusCode, Redacted, c.redact(truncate(string(data), 512)))
		return "", fmt.Errorf("%w: HTTP %d: %s", ErrCloudFailed,
			resp.StatusCode, c.redact(truncate(string(data), 512)))
	}
	var parsed chatResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("%w: 解析云端响应失败: %v", ErrCloudFailed, err)
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return "", fmt.Errorf("%w: 云端错误: %s", ErrCloudFailed, c.redact(parsed.Error.Message))
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("%w: 云端响应缺少 choices", ErrCloudFailed)
	}
	return parsed.Choices[0].Message.Content, nil
}

// redact replaces the configured key with "***" in any string that may leave
// this file. It is the single choke point for key hygiene.
func (c *Client) redact(s string) string {
	if c.apiKey == "" {
		return s
	}
	return strings.ReplaceAll(s, c.apiKey, Redacted)
}

func (c *Client) logf(format string, args ...any) {
	if c.log == nil {
		return
	}
	_, _ = io.WriteString(c.log, c.redact(fmt.Sprintf(format, args...))+"\n")
}

// safeEndpoint strips userinfo, query and fragment before a URL is logged, so a
// key smuggled into the base URL cannot reach the log either.
func safeEndpoint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "...(截断)"
}
