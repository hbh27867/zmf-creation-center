package e2e

// P7-C 桩：ComfyUI 与云端。两个桩都用 httptest，只监听回环地址，测试结束后关闭。
//
// ComfyUI 桩的 object_info 不是手写的常量表，而是从 internal/zmf/profile 里
// 内嵌的冻结工作流推导出来的：读一遍真实工作流，把每个节点类的输入名收集成
// required，把模型类输入（unet_name / clip_name / vae_name / lora_name …）的
// 实际取值收集成 COMBO 选项。这样预检拿到的是一份「和这份工作流完全匹配」的
// 节点表，返回 pass 是推导出来的结果，不是伪造的常量。
//
// 每个端点都计数，测试用计数证明「状态不明不重发」和「运行期零云端调用」。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile"
)

// ---------------------------------------------------------------------------
// PNG 夹具
// ---------------------------------------------------------------------------

// solidPNG 返回一张 8x8 纯色 PNG。五张夹具图颜色不同，所以 sha256 也不同，
// 基因提取的「同源字节复用」分支不会被意外走到。
func solidPNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码测试 PNG: %v", err)
	}
	return buf.Bytes()
}

// sha256Hex 是夹具与断言共用的摘要函数。
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------------------
// ComfyUI 桩
// ---------------------------------------------------------------------------

// comfyStub 是一个只服务 P0 预检与 P5 夜跑的 ComfyUI 替身。
type comfyStub struct {
	t         *testing.T
	server    *httptest.Server
	outputDir string

	mu       sync.Mutex
	counts   map[string]int    // 端点 -> 次数（"prompt" / "history" / "object_info" / "view"）
	submits  map[string]int    // idem_key -> /prompt 次数
	order    []string          // 提交顺序（idem_key）
	promptID map[string]string // idem_key -> prompt_id
	histCall map[string]int    // prompt_id -> /history 次数
	nextID   int

	// dropPromptID 非空时，该 prompt 的 /history 一律直接断开连接，模拟
	// 「拿到 prompt_id 之后 ComfyUI 不可达」。清空后恢复正常应答。
	dropPromptID string
	dropped      chan struct{}
}

// comfyOptions 是桩的可选故障注入。
type comfyOptions struct {
	// DropHistoryFor 指定第几个提交（1 起）的 prompt_id 在 /history 上断连。
	DropHistoryFor int
}

func newComfyStub(t *testing.T, outputDir string, opts comfyOptions) *comfyStub {
	t.Helper()
	stub := &comfyStub{
		t:         t,
		outputDir: outputDir,
		counts:    map[string]int{},
		submits:   map[string]int{},
		promptID:  map[string]string{},
		histCall:  map[string]int{},
		dropped:   make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/object_info", stub.handleObjectInfo)
	mux.HandleFunc("/prompt", func(w http.ResponseWriter, r *http.Request) {
		stub.handlePrompt(w, r, opts.DropHistoryFor)
	})
	mux.HandleFunc("/history/", stub.handleHistory)
	mux.HandleFunc("/view", stub.handleView)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r.URL.Path)
		http.NotFound(w, r)
	})
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

func (s *comfyStub) baseURL() string       { return s.server.URL }
func (s *comfyStub) objectInfoURL() string { return s.server.URL + "/object_info" }

func (s *comfyStub) record(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counts[key]++
}

func (s *comfyStub) count(key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counts[key]
}

func (s *comfyStub) submitCount(idemKey string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.submits[idemKey]
}

func (s *comfyStub) promptIDFor(idemKey string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.promptID[idemKey]
}

func (s *comfyStub) historyCount(promptID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.histCall[promptID]
}

// release 让被断连的 prompt 恢复应答。模拟「进程重启后 ComfyUI 又回来了」。
func (s *comfyStub) release() {
	s.mu.Lock()
	s.dropPromptID = ""
	s.mu.Unlock()
}

// waitDropped 等到断连真的发生过，避免测试靠 sleep 猜时序。
func (s *comfyStub) waitDropped(timeout time.Duration) bool {
	select {
	case <-s.dropped:
		return true
	case <-time.After(timeout):
		return false
	}
}

// handleObjectInfo 返回由真实冻结工作流推导出的节点表。
func (s *comfyStub) handleObjectInfo(w http.ResponseWriter, r *http.Request) {
	s.record("object_info")
	info, err := objectInfoFromFrozenWorkflow()
	if err != nil {
		s.t.Errorf("推导 object_info: %v", err)
		http.Error(w, "stub", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

// objectInfoFromFrozenWorkflow 只读打开内嵌的冻结工作流，绝不写回。
func objectInfoFromFrozenWorkflow() (map[string]any, error) {
	raw, err := profile.DefaultWorkflow()
	if err != nil {
		return nil, fmt.Errorf("读取冻结工作流: %w", err)
	}
	var graph map[string]struct {
		ClassType string         `json:"class_type"`
		Inputs    map[string]any `json:"inputs"`
	}
	if err := json.Unmarshal(raw, &graph); err != nil {
		return nil, fmt.Errorf("解析冻结工作流: %w", err)
	}

	generic := map[string]map[string]bool{}
	options := map[string]map[string]map[string]bool{}
	for _, node := range graph {
		if generic[node.ClassType] == nil {
			generic[node.ClassType] = map[string]bool{}
		}
		if options[node.ClassType] == nil {
			options[node.ClassType] = map[string]map[string]bool{}
		}
		for name, value := range node.Inputs {
			text, isString := value.(string)
			if isString && isModelInputKey(name) {
				if options[node.ClassType][name] == nil {
					options[node.ClassType][name] = map[string]bool{}
				}
				options[node.ClassType][name][text] = true
				continue
			}
			generic[node.ClassType][name] = true
		}
	}

	info := map[string]any{}
	for class, names := range generic {
		required := map[string]any{}
		for name := range names {
			required[name] = []any{"STRING"}
		}
		for name, set := range options[class] {
			list := make([]string, 0, len(set))
			for value := range set {
				list = append(list, value)
			}
			sort.Strings(list)
			required[name] = []any{"COMBO", map[string]any{"options": list}}
		}
		info[class] = map[string]any{"input": map[string]any{"required": required}}
	}
	return info, nil
}

func isModelInputKey(name string) bool {
	for _, key := range nightrun.ModelInputKeys {
		if key == name {
			return true
		}
	}
	return false
}

// handlePrompt 记下 idem_key，把产物文件真的写到 outputDir（夜跑接管时要从
// 那里复制），再回 prompt_id。dropAfter 指定的那一次提交会在随后的 /history
// 上断连。
func (s *comfyStub) handlePrompt(w http.ResponseWriter, r *http.Request, dropAfter int) {
	s.record("prompt")
	var body struct {
		ClientID string         `json:"client_id"`
		Prompt   map[string]any `json:"prompt"`
		Extra    map[string]any `json:"extra_data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	idem := ""
	if zmf, ok := body.Extra["zmf"].(map[string]any); ok {
		idem, _ = zmf["idem_key"].(string)
	}
	if strings.TrimSpace(idem) == "" {
		http.Error(w, "missing idem_key", http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	s.nextID++
	promptID := fmt.Sprintf("pid-%03d", s.nextID)
	s.submits[idem]++
	s.order = append(s.order, idem)
	s.promptID[idem] = promptID
	call := s.submits[idem]
	if dropAfter > 0 && len(s.order) == dropAfter {
		s.dropPromptID = promptID
	}
	s.mu.Unlock()

	// ComfyUI 会把产物落在自己的 output 目录；夜跑从那里复制到 plan 目录。
	png := solidPNG(s.t, color.RGBA{R: uint8(20 * call), G: 90, B: 140, A: 255})
	if err := os.MkdirAll(s.outputDir, 0o755); err != nil {
		s.t.Errorf("创建 ComfyUI 输出目录: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s.outputDir, promptID+".png"), png, 0o644); err != nil {
		s.t.Errorf("写 ComfyUI 产物: %v", err)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"prompt_id": promptID})
}

// handleHistory 回一份成功的执行记录。被标记断连的 prompt 直接掐掉连接：
// 客户端只会看到连接中断，既拿不到结果，也不会把它当成「失败」去重发。
func (s *comfyStub) handleHistory(w http.ResponseWriter, r *http.Request) {
	s.record("history")
	promptID := strings.TrimPrefix(r.URL.Path, "/history/")

	s.mu.Lock()
	s.histCall[promptID]++
	drop := s.dropPromptID != "" && s.dropPromptID == promptID
	if drop {
		select {
		case <-s.dropped:
		default:
			close(s.dropped)
		}
	}
	s.mu.Unlock()

	if drop {
		if hijacker, ok := w.(http.Hijacker); ok {
			if conn, _, err := hijacker.Hijack(); err == nil {
				_ = conn.Close()
				return
			}
		}
		http.Error(w, "dropped", http.StatusBadGateway)
		return
	}

	payload := map[string]any{
		promptID: map[string]any{
			"status": map[string]any{"completed": true, "status_str": "success"},
			"outputs": map[string]any{
				"437": map[string]any{
					"images": []map[string]any{{
						"filename":  promptID + ".png",
						"subfolder": "",
						"type":      "output",
					}},
				},
			},
		},
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// handleView 回 PNG 字节。/view 不是 P5 客户端的取图方式（夜跑从 output 目录
// 复制），保留它是为了让桩与真实 ComfyUI 的端点集合一致。
func (s *comfyStub) handleView(w http.ResponseWriter, r *http.Request) {
	s.record("view")
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(solidPNG(s.t, color.RGBA{R: 30, G: 120, B: 200, A: 255}))
}

// ---------------------------------------------------------------------------
// 云端桩
// ---------------------------------------------------------------------------

// cloudStub 是一个 OpenAI 兼容的 chat/completions 替身。它只做一件事：把请求
// 里给出的候选卡原样变成导演题目，绝不添加候选卡之外的元素（added 恒为空），
// 所以本地防加戏校验不需要重写，一次调用就够。
type cloudStub struct {
	t      *testing.T
	server *httptest.Server
	// SeedCount 是每道题的 seed_count；1 表示一题一张图。
	SeedCount int
}

// planRequest 是 director 发给云端的用户消息，只解出断言与造题需要的字段。
type planRequest struct {
	World      string `json:"world"`
	Count      int    `json:"count"`
	Candidates []struct {
		CardID string `json:"card_id"`
	} `json:"candidates"`
}

func newCloudStub(t *testing.T) *cloudStub {
	t.Helper()
	stub := &cloudStub{t: t, SeedCount: 1}
	mux := http.NewServeMux()
	mux.HandleFunc("/chat/completions", stub.handleChat)
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

func (s *cloudStub) baseURL() string { return s.server.URL }

func (s *cloudStub) handleChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	user := ""
	for _, message := range body.Messages {
		if message.Role == "user" {
			user = message.Content
		}
	}
	var request planRequest
	if err := json.Unmarshal([]byte(user), &request); err != nil {
		s.t.Errorf("云端桩收到无法解析的请求: %v", err)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	count := request.Count
	if count < 1 {
		count = 1
	}
	jobs := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		if len(request.Candidates) == 0 {
			break
		}
		cardID := request.Candidates[i%len(request.Candidates)].CardID
		jobs = append(jobs, map[string]any{
			"title":              fmt.Sprintf("第 %02d 题", i+1),
			"anchor_card_id":     cardID,
			"subject_source":     cardID,
			"costume_source":     cardID,
			"background_source":  cardID,
			"composition_source": cardID,
			"locked_layers":      []string{},
			"action":             "静立",
			"allowed_env":        []string{"雨"},
			"added":              []string{},
			"story_short":        fmt.Sprintf("第 %02d 题：她在长廊里等一个人", i+1),
			"seed_count":         s.SeedCount,
		})
	}
	content, err := json.Marshal(map[string]any{"jobs": jobs})
	if err != nil {
		s.t.Errorf("编码云端导演计划: %v", err)
		http.Error(w, "encode", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []map[string]any{{
			"message": map[string]any{"role": "assistant", "content": string(content)},
		}},
	})
}

// newDirectorClient 构造真实的 director.Client，指向云端桩。CallCount 由这个
// 客户端自己累计，测试直接读它来证明「一批一次调用」「夜跑零调用」。
func newDirectorClient(t *testing.T, stub *cloudStub) *director.Client {
	t.Helper()
	client, err := director.NewClient(director.CloudConfig{
		BaseURL: stub.baseURL(),
		Model:   "stub-director",
		APIKey:  "stub-key",
	})
	if err != nil {
		t.Fatalf("构造导演云端客户端: %v", err)
	}
	return client
}
