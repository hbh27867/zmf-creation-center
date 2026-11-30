package h3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

// Verified against the official MiniMax OpenAPI on 2026-11-29:
// https://platform.minimax.io/docs/api-reference/video-generation-v2-create
// https://platform.minimax.io/docs/api-reference/video-generation-v2-query
// Only model/content/resolution/duration/response_format are sent. Fields such
// as orientation, slot_id and image_id are local metadata, not H3 parameters.
const (
	DefaultBaseURL = "https://api.minimax.io"
	ModelH3        = "MiniMax-H3"
	ProviderID     = "minimax"
	maxDownload    = 1 << 30 // 1 GiB local safety ceiling, not an API field.
)

type HTTPClientConfig struct {
	BaseURL   string
	APIKey    string
	HTTP      *http.Client
	AllowHTTP bool // test-only explicit opt-in for loopback servers.
}

// HTTPClient is the real, paid H3 V2 client. It performs no automatic retries.
// Its API key is private, read from the keyring by NewHTTPClientFromKeyring.
type HTTPClient struct {
	baseURL   string
	apiKey    string
	http      *http.Client
	allowHTTP bool
}

func NewHTTPClientFromKeyring() (*HTTPClient, error) {
	key, err := secrets.Get(secrets.ProviderKey(ProviderID))
	if err != nil {
		return nil, failure("key_unavailable", "MiniMax API key is unavailable in the keyring", 503)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, failure("key_unavailable", "MiniMax API key is unavailable in the keyring", 503)
	}
	return NewHTTPClient(HTTPClientConfig{BaseURL: DefaultBaseURL, APIKey: key})
}

// NewHTTPClient is an explicit live-client opt-in. Tests may point it at a
// loopback server with AllowHTTP; the default constructor never does so.
func NewHTTPClient(cfg HTTPClientConfig) (*HTTPClient, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, invalid("invalid H3 base URL")
	}
	if u.Scheme != "https" && !(cfg.AllowHTTP && u.Scheme == "http" && isLoopback(u.Hostname())) {
		return nil, invalid("H3 base URL must use HTTPS")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, invalid("H3 API key is required")
	}
	client := cfg.HTTP
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	// Clone before adding a redirect policy so callers can safely reuse their
	// http.Client. No redirect may downgrade HTTPS or expose the bearer key.
	clientCopy := *client
	clientCopy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		u := req.URL
		if u.Scheme != "https" && !(cfg.AllowHTTP && u.Scheme == "http" && isLoopback(u.Hostname())) {
			return errors.New("redirect to insecure URL blocked")
		}
		return nil
	}
	return &HTTPClient{baseURL: base, apiKey: strings.TrimSpace(cfg.APIKey), http: &clientCopy, allowHTTP: cfg.AllowHTTP}, nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

type contentItem struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
	Role string `json:"role,omitempty"`
}

type createRequest struct {
	Model          string        `json:"model"`
	Content        []contentItem `json:"content"`
	Resolution     string        `json:"resolution"`
	Duration       int           `json:"duration"`
	ResponseFormat string        `json:"response_format"`
}

func (c *HTTPClient) Submit(ctx context.Context, req Request) (TaskResult, error) {
	if err := validateRequest(req); err != nil {
		return TaskResult{}, err
	}
	image := &struct {
		URL string `json:"url"`
	}{URL: req.ImageURL}
	payload := createRequest{
		Model: ModelH3,
		Content: []contentItem{
			{Type: "text", Text: req.Prompt},
			{Type: "image_url", ImageURL: image, Role: "first_frame"},
		},
		Resolution:     req.Resolution,
		Duration:       req.Duration,
		ResponseFormat: "task",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return TaskResult{}, failure("encode_failed", "could not encode H3 request", 500)
	}
	if len(body) > 64<<20 {
		return TaskResult{}, invalid("H3 request exceeds 64 MiB")
	}
	status, raw, err := c.apiJSON(ctx, http.MethodPost, "/v2/video_generation", body)
	if err != nil {
		return TaskResult{}, unknownSubmit()
	}
	if status < 200 || status >= 300 {
		return TaskResult{}, classifySubmitHTTP(status)
	}
	var response struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || strings.TrimSpace(response.TaskID) == "" {
		// The remote may have accepted the task even if its response was lost or
		// malformed. Never turn this into an automatic resubmission.
		return TaskResult{}, unknownSubmit()
	}
	return TaskResult{TaskID: response.TaskID, Status: "queued"}, nil
}

func (c *HTTPClient) Query(ctx context.Context, taskID string) (TaskResult, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || strings.ContainsAny(taskID, "/?#") {
		return TaskResult{}, invalid("invalid H3 task ID")
	}
	status, raw, err := c.apiJSON(ctx, http.MethodGet, "/v2/query/video_generation/"+url.PathEscape(taskID), nil)
	if err != nil {
		return TaskResult{}, failure("query_failed", "H3 task query failed", 502)
	}
	if status == http.StatusNotFound {
		return TaskResult{}, failure("task_not_found", "H3 task not found or outside the 7-day query window", 404)
	}
	if status < 200 || status >= 300 {
		return TaskResult{}, failure("query_failed", fmt.Sprintf("H3 task query returned HTTP %d", status), 502)
	}
	var response struct {
		Task *struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			Resolution string `json:"resolution"`
			Duration   int    `json:"duration"`
			Content    struct {
				URL string `json:"url"`
			} `json:"content"`
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"task"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || response.Task == nil || response.Task.Status == "" {
		return TaskResult{}, failure("query_failed", "H3 task query returned an invalid response", 502)
	}
	result := TaskResult{
		TaskID:     response.Task.ID,
		Status:     response.Task.Status,
		URL:        strings.TrimSpace(response.Task.Content.URL),
		Resolution: response.Task.Resolution,
		Duration:   response.Task.Duration,
	}
	if result.TaskID == "" {
		result.TaskID = taskID
	}
	if result.TaskID != taskID {
		return TaskResult{}, failure("query_failed", "H3 task query returned a mismatched task ID", 502)
	}
	if response.Task.Error != nil {
		result.ErrorCode = response.Task.Error.Code
		result.ErrorMessage = response.Task.Error.Message
	}
	return result, nil
}

func (c *HTTPClient) Download(ctx context.Context, rawURL, destination string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" || u.User != nil {
		return invalid("invalid H3 download URL")
	}
	if u.Scheme != "https" && !(c.allowHTTP && u.Scheme == "http" && isLoopback(u.Hostname())) {
		return invalid("H3 download URL must use HTTPS")
	}
	if strings.TrimSpace(destination) == "" {
		return invalid("download destination is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return failure("download_failed", "could not create H3 download request", 502)
	}
	// The official time-limited content.url is downloaded without the API
	// Authorization header.
	resp, err := c.http.Do(req)
	if err != nil {
		return failure("download_failed", "H3 video download failed", 502)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return failure("download_failed", fmt.Sprintf("H3 video download returned HTTP %d", resp.StatusCode), 502)
	}
	if resp.ContentLength > maxDownload {
		return failure("download_failed", "H3 video download exceeds the local size limit", 502)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return failure("download_failed", "could not create clip directory", 500)
	}
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".h3-download-*")
	if err != nil {
		return failure("download_failed", "could not create clip file", 500)
	}
	tmpName := tmp.Name()
	defer func() { _ = tmp.Close(); _ = os.Remove(tmpName) }()
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return failure("download_failed", "H3 video download was interrupted", 502)
	}
	if n == 0 || n > maxDownload {
		return failure("download_failed", "H3 video download has an invalid size", 502)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return failure("download_failed", "could not set clip file permissions", 500)
	}
	if err := tmp.Close(); err != nil {
		return failure("download_failed", "could not finish clip file", 500)
	}
	if err := os.Rename(tmpName, destination); err != nil {
		return failure("download_failed", "could not save clip file", 500)
	}
	return nil
}

func (c *HTTPClient) apiJSON(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

func classifySubmitHTTP(status int) error {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return failure("invalid_input", "MiniMax rejected the video request", 422)
	case http.StatusUnauthorized:
		return failure("unauthorized", "MiniMax API key was rejected", 502)
	case http.StatusPaymentRequired:
		return failure("insufficient_balance", "MiniMax account balance is insufficient", 502)
	case http.StatusNotFound:
		return failure("endpoint_not_found", "MiniMax video endpoint is unavailable", 502)
	default:
		// A timeout, rate limit, or server failure can occur after acceptance.
		return unknownSubmit()
	}
}

func validateRequest(req Request) error {
	if strings.TrimSpace(req.Prompt) == "" || utf8.RuneCountInString(req.Prompt) > 7000 {
		return invalid("H3 prompt must contain 1-7000 characters")
	}
	if !validImageURL(req.ImageURL) {
		return invalid("image_url must be an HTTPS URL, mm_file reference, or image data URI")
	}
	if req.Resolution != "480P" && req.Resolution != "768P" && req.Resolution != "2K" {
		return invalid("resolution must be 480P, 768P, or 2K")
	}
	if req.Duration < 4 || req.Duration > 15 {
		return invalid("duration must be an integer from 4 to 15")
	}
	return nil
}

func validImageURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "mm_file://") || strings.HasPrefix(raw, "data:image/") {
		return true
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func isUnknown(err error) bool {
	var typed *Error
	return errors.As(err, &typed) && typed.Unknown
}

var _ Client = (*HTTPClient)(nil)
