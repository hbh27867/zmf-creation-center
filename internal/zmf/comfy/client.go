package comfy

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/hbh27867/zmf-creation-center/client/internal/netutil"
)

const DefaultBaseURL = "http://127.0.0.1:8188"

type Config struct {
	BaseURL        string
	ClientID       string
	Timeout        time.Duration
	PollInterval   time.Duration
	MaxOutputBytes int64
	HTTPClient     *http.Client
	OnSubmit       func(promptID string) error
}

type Client struct {
	baseURL        string
	clientID       string
	pollInterval   time.Duration
	maxOutputBytes int64
	timeout        time.Duration
	http           *http.Client
	onSubmit       func(promptID string) error
}

type RemoteImage struct {
	Filename  string `json:"filename"`
	Subfolder string `json:"subfolder"`
	Type      string `json:"type"`
}

type Output struct {
	Node     string
	Pass     string
	PromptID string
	Filename string
	Data     []byte
	SHA256   string
}

type historyEntry struct {
	Outputs map[string]struct {
		Images []RemoteImage `json:"images"`
	} `json:"outputs"`
	Status struct {
		StatusStr string `json:"status_str"`
		Completed bool   `json:"completed"`
		Messages  []any  `json:"messages"`
	} `json:"status"`
}

func NewClient(config Config) (*Client, error) {
	baseURL, err := ValidateBaseURL(config.BaseURL)
	if err != nil {
		return nil, err
	}
	clientID := strings.TrimSpace(config.ClientID)
	if clientID == "" {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, err
		}
		clientID = hex.EncodeToString(raw[:])
	}
	pollInterval := config.PollInterval
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Minute
	}
	maxBytes := config.MaxOutputBytes
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	httpClient := config.HTTPClient
	if httpClient == nil {
		httpClient = netutil.NewClient(30 * time.Second)
	}
	return &Client{baseURL: baseURL, clientID: clientID, pollInterval: pollInterval, maxOutputBytes: maxBytes, timeout: timeout, http: httpClient, onSubmit: config.OnSubmit}, nil
}

func ValidateBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("ComfyUI 地址无效")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("ComfyUI 地址只允许 http 或 https")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("ComfyUI 地址不能包含凭据、查询参数或片段")
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", fmt.Errorf("ComfyUI 只能使用本机回环地址")
	}
	if strings.Contains(parsed.Path, "..") || path.Clean(parsed.Path) != parsed.Path && parsed.Path != "" {
		return "", fmt.Errorf("ComfyUI 地址路径无效")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func (c *Client) Submit(ctx context.Context, graph Graph) (string, error) {
	body, err := json.Marshal(map[string]any{"prompt": graph, "client_id": c.clientID})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/prompt", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	raw, err := readLimited(response.Body, 1<<20)
	if err != nil {
		return "", err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("ComfyUI 提交失败（HTTP %d）：%s", response.StatusCode, concise(raw))
	}
	var result struct {
		PromptID   string         `json:"prompt_id"`
		NodeErrors map[string]any `json:"node_errors"`
		Error      any            `json:"error"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", fmt.Errorf("ComfyUI 回执解析失败：%w", err)
	}
	if strings.TrimSpace(result.PromptID) == "" || len(result.NodeErrors) > 0 || result.Error != nil {
		return "", fmt.Errorf("ComfyUI 未接受工作流：%s", concise(raw))
	}
	return result.PromptID, nil
}

func (c *Client) Generate(ctx context.Context, template Graph, binding Binding, request Request) ([]Output, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	for _, violation := range binding.Verify(template) {
		if strings.HasPrefix(violation.Code, "E_") {
			return nil, fmt.Errorf("%s：%s", violation.Field, violation.Msg)
		}
	}
	request.Prefix = safePrefix(request.Prefix)
	graph, err := binding.Apply(template, request)
	if err != nil {
		return nil, err
	}
	promptID, err := c.Submit(ctx, graph)
	if err != nil {
		return nil, err
	}
	submitted := true
	defer func() {
		if submitted {
			interruptCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = c.interrupt(interruptCtx)
		}
	}()
	if c.onSubmit != nil {
		if err := c.onSubmit(promptID); err != nil {
			return nil, err
		}
	}

	outputs, err := c.await(ctx, promptID, binding)
	if err == nil {
		submitted = false
	}
	return outputs, err
}

func (c *Client) Recover(ctx context.Context, promptID string, binding Binding) ([]Output, error) {
	if strings.TrimSpace(promptID) == "" {
		return nil, errors.New("恢复 ComfyUI 任务缺少 promptId")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	return c.await(ctx, promptID, binding)
}

func (c *Client) await(ctx context.Context, promptID string, binding Binding) ([]Output, error) {
	ticker := time.NewTicker(c.pollInterval)
	defer ticker.Stop()
	for {
		entry, found, err := c.history(ctx, promptID)
		if err == nil && found {
			outputs, outputErr := c.outputs(ctx, promptID, binding, entry)
			if outputErr == nil {
				return outputs, nil
			}
			if entry.Status.Completed || entry.Status.StatusStr != "" {
				return nil, outputErr
			}
			err = outputErr
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (c *Client) history(ctx context.Context, promptID string) (historyEntry, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/history/"+url.PathEscape(promptID), nil)
	if err != nil {
		return historyEntry{}, false, err
	}
	response, err := c.http.Do(request)
	if err != nil {
		return historyEntry{}, false, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return historyEntry{}, false, nil
	}
	raw, err := readLimited(response.Body, 4<<20)
	if err != nil {
		return historyEntry{}, false, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return historyEntry{}, false, fmt.Errorf("ComfyUI 历史查询失败（HTTP %d）", response.StatusCode)
	}
	var entries map[string]historyEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return historyEntry{}, false, err
	}
	entry, found := entries[promptID]
	return entry, found, nil
}

func (c *Client) outputs(ctx context.Context, promptID string, binding Binding, entry historyEntry) ([]Output, error) {
	if len(binding.Outputs) == 0 {
		return nil, errors.New("binding 未标注输出节点")
	}
	var outputs []Output
	for _, label := range binding.Outputs {
		node, found := entry.Outputs[label.Node]
		if !found || len(node.Images) == 0 {
			return nil, fmt.Errorf("ComfyUI 尚未产出 %s（节点 %s）", label.Pass, label.Node)
		}
		for _, image := range node.Images {
			data, err := c.view(ctx, image)
			if err != nil {
				return nil, err
			}
			sum := sha256.Sum256(data)
			outputs = append(outputs, Output{Node: label.Node, Pass: label.Pass, PromptID: promptID, Filename: image.Filename, Data: data, SHA256: hex.EncodeToString(sum[:])})
		}
	}
	if len(outputs) == 0 {
		return nil, errors.New("ComfyUI 已完成，但没有取得 binding 标注的输出图")
	}
	return outputs, nil
}

func (c *Client) view(ctx context.Context, image RemoteImage) ([]byte, error) {
	if strings.TrimSpace(image.Filename) == "" || path.Base(image.Filename) != image.Filename {
		return nil, fmt.Errorf("ComfyUI 输出文件名无效")
	}
	for _, part := range strings.Split(image.Subfolder, "/") {
		if part == ".." {
			return nil, fmt.Errorf("ComfyUI 输出目录无效")
		}
	}
	query := url.Values{"filename": {image.Filename}, "subfolder": {image.Subfolder}, "type": {image.Type}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/view?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("ComfyUI 输出下载失败（HTTP %d）", response.StatusCode)
	}
	return readLimited(response.Body, c.maxOutputBytes)
}

func (c *Client) interrupt(ctx context.Context) error {
	body, _ := json.Marshal(map[string]any{"client_id": c.clientID})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/interrupt", bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("ComfyUI 中断失败（HTTP %d）", response.StatusCode)
	}
	return nil
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("响应超过 %d 字节上限", limit)
	}
	return raw, nil
}

func concise(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if len(text) > 500 {
		text = text[:500]
	}
	return text
}

func safePrefix(raw string) string {
	var builder strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			builder.WriteRune(r)
		} else {
			builder.WriteByte('_')
		}
	}
	prefix := strings.Trim(builder.String(), "_")
	if prefix == "" {
		return "ZMF"
	}
	if len(prefix) > 80 {
		prefix = prefix[:80]
	}
	return prefix
}
