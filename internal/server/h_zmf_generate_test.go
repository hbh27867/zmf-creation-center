package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow"
)

func TestZMFGenerateHTTPToQueueToFiles(t *testing.T) {
	var submissions atomic.Int32
	var mu sync.Mutex
	histories := map[string]string{}
	comfyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/prompt":
			id := fmt.Sprintf("prompt-%d", submissions.Add(1))
			var body struct {
				Prompt map[string]any `json:"prompt"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if body.Prompt == nil {
				t.Error("empty workflow graph")
			}
			mu.Lock()
			histories[id] = fmt.Sprintf(`{%q:{"outputs":{"437":{"images":[{"filename":%q}]},"407":{"images":[{"filename":%q}]}},"status":{"completed":true,"status_str":"success"}}}`, id, id+"-a.png", id+"-b.png")
			mu.Unlock()
			_, _ = io.WriteString(w, `{"prompt_id":"`+id+`"}`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/history/"):
			id := strings.TrimPrefix(r.URL.Path, "/history/")
			mu.Lock()
			history := histories[id]
			mu.Unlock()
			if history == "" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, history)
		case r.Method == http.MethodGet && r.URL.Path == "/view":
			name := r.URL.Query().Get("filename")
			if name == "" {
				http.Error(w, "missing filename", http.StatusBadRequest)
				return
			}
			_, _ = w.Write(tinyPNG(t))
		default:
			http.NotFound(w, r)
		}
	}))
	defer comfyServer.Close()

	srv, _ := setupTestServer(t, "")
	workflowStore, err := workflow.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	srv.workflowStore = workflowStore
	srv.Jobs.Workflows = workflowStore
	fixture, _ := loadZMFFixture(t)
	items := make([]map[string]any, 0, 2)
	for index, theme := range []string{"月下仙宫", "雨夜书店"} {
		items = append(items, map[string]any{
			"theme": theme, "style": "ST-TEST", "ratio": "16:9",
			"hero_appearance": fixture.Cases[0].Input["hero_appearance"],
			"hero_action":     []string{"倚栏望月", "临窗听雨"}[index],
			"visual_hook":     []string{"白玉盏沿边缘泛起一圈金色微光", "窗上雨珠映出书店暖灯"}[index],
		})
	}
	body := map[string]any{
		"mode": "series", "title": "统一接口端到端验收", "generate": true,
		"modelRef": "local:comfyui", "comfyUrl": comfyServer.URL, "seed": 20261129,
		"catalog": fixture.Hub, "items": items,
	}
	rr := doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/generate", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("generate: %d %s", rr.Code, rr.Body.String())
	}
	if contentType := rr.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("generate returned %s instead of JSON", contentType)
	}
	var created struct {
		RunID   string        `json:"runId"`
		TaskIDs []string      `json:"taskIds"`
		Run     store.Run     `json:"run"`
		Images  []store.Image `json:"images"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.RunID == "" || created.Run.ID != created.RunID || len(created.TaskIDs) != 2 || len(created.Images) != 2 {
		t.Fatalf("incomplete response: %s", rr.Body.String())
	}
	storedRun, err := srv.DB.GetRun(created.RunID)
	if err != nil || storedRun.Mode != "zmf" {
		t.Fatalf("stored run=%+v err=%v", storedRun, err)
	}
	for _, taskID := range created.TaskIDs {
		storedSpec, err := srv.DB.GetZMFSpec(taskID)
		if err != nil || storedSpec.RunID != created.RunID || len(storedSpec.Data) == 0 {
			t.Fatalf("stored spec=%+v err=%v", storedSpec, err)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		images, err := srv.DB.Images(created.RunID)
		if err != nil {
			t.Fatal(err)
		}
		done := len(images) == 2
		for _, image := range images {
			if image.Status == "failed" {
				t.Fatalf("job failed: %+v", image)
			}
			done = done && image.Status == "done"
		}
		if done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	images, err := srv.DB.Images(created.RunID)
	if err != nil {
		t.Fatal(err)
	}
	for _, image := range images {
		if image.Status != "done" {
			t.Fatalf("image did not finish: %+v", image)
		}
		if info, err := os.Stat(image.Path); err != nil || info.Size() == 0 {
			t.Fatalf("missing primary output %s: %v", image.Path, err)
		}
		var jobMeta struct {
			WPS struct {
				TaskID   string `json:"taskId"`
				PromptID string `json:"promptId"`
			} `json:"zmfSpec"`
		}
		if err := json.Unmarshal(image.Meta, &jobMeta); err != nil {
			t.Fatal(err)
		}
		evidence, err := srv.DB.ZMFEvidence(jobMeta.WPS.TaskID)
		if err != nil || len(evidence) != 2 {
			t.Fatalf("evidence for %s=%+v err=%v", jobMeta.WPS.TaskID, evidence, err)
		}
		for _, item := range evidence {
			if item.PromptID != jobMeta.WPS.PromptID {
				t.Fatalf("evidence prompt mismatch: %+v", item)
			}
			if info, err := os.Stat(item.Path); err != nil || info.Size() == 0 {
				t.Fatalf("missing evidence output %s: %v", item.Path, err)
			}
		}
	}
	if got := submissions.Load(); got != 2 {
		t.Fatalf("ComfyUI submissions=%d, want 2", got)
	}
}
