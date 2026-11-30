package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

func TestStudioChatPlanRoutingAndFallback(t *testing.T) {
	var siteHits, relayHits atomic.Int32

	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteHits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockSite.Close()

	mockRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			relayHits.Add(1)
			var req struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			last := req.Messages[len(req.Messages)-1].Content
			if strings.Contains(last, "海报") {
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"kind\":\"single\",\"reply\":\"中转站已设计单张海报方案\",\"common\":{\"style1\":\"FA-001\",\"mode\":\"poster\",\"ratio\":\"9:16\"},\"items\":[{\"index\":1,\"title\":\"春日市集\",\"subject\":\"春日手作市集暖阳插画\",\"displayCopy\":\"春日手作市集\",\"ratio\":\"9:16\"}]}"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"kind\":\"multi\",\"reply\":\"中转站已规划 2 张手账\",\"common\":{\"style1\":\"FA-001\",\"mode\":\"graphic-text\",\"ratio\":\"3:4\"},\"items\":[{\"index\":1,\"title\":\"晨光\",\"subject\":\"窗边手账与热茶\",\"layout\":\"SC-001\"},{\"index\":2,\"title\":\"夜读\",\"subject\":\"台灯下的水彩笔记\",\"layout\":\"SC-001\"}]}"}}]}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer mockRelay.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	t.Cleanup(func() { _ = secrets.Delete(secrets.SiteToken) })
	_ = secrets.Delete(secrets.SiteToken)
	h := srv.Handler()

	// 1. Offline / unauthenticated local single-image plan.
	rrSingle := doReq(t, h, srv.Token, "POST", "/api/studio/chat-plan", map[string]any{
		"message": "雨夜街角温暖灯光下的猫咪书店",
		"selected": map[string]any{
			"mode":  "graphic-text",
			"ratio": "4:3",
		},
	})
	if rrSingle.Code != 200 {
		t.Fatalf("local single chat-plan status=%d body=%s", rrSingle.Code, rrSingle.Body.String())
	}
	var singleRes chatPlanResponse
	if err := json.Unmarshal(rrSingle.Body.Bytes(), &singleRes); err != nil {
		t.Fatal(err)
	}
	if singleRes.Source != "local" || singleRes.Kind != "single" || len(singleRes.Items) != 1 {
		t.Fatalf("unexpected local single response: %+v", singleRes)
	}
	if singleRes.Common.Style1 == "" || singleRes.Common.Ratio != "4:3" {
		t.Fatalf("expected default style and preserved ratio 4:3, got %+v", singleRes.Common)
	}

	// 2. Offline local multi-image intent detection ("画 4 张..." & multi-line list).
	rrMulti := doReq(t, h, srv.Token, "POST", "/api/studio/chat-plan", map[string]any{
		"message": "帮我画4张咖啡店治愈日常手账",
		"selected": map[string]any{
			"style1": "FA-001",
			"mode":   "graphic-text",
		},
	})
	if rrMulti.Code != 200 {
		t.Fatalf("local multi status=%d body=%s", rrMulti.Code, rrMulti.Body.String())
	}
	var multiRes chatPlanResponse
	_ = json.Unmarshal(rrMulti.Body.Bytes(), &multiRes)
	if multiRes.Kind != "multi" || len(multiRes.Items) != 4 || !multiRes.StyleLocked || multiRes.Common.Style1 != "FA-001" {
		t.Fatalf("unexpected local multi response: %+v", multiRes)
	}

	rrLines := doReq(t, h, srv.Token, "POST", "/api/studio/chat-plan", map[string]any{
		"message": "1. 清晨手冲咖啡\n2. 午后猫咪打盹\n3. 傍晚烘培香气",
		"selected": map[string]any{
			"mode": "pure-image",
		},
	})
	var linesRes chatPlanResponse
	_ = json.Unmarshal(rrLines.Body.Bytes(), &linesRes)
	if linesRes.Kind != "multi" || len(linesRes.Items) != 3 {
		t.Fatalf("expected 3 items from multi-line list, got %+v", linesRes)
	}
	if linesRes.Items[0].Subject != "清晨手冲咖啡" || linesRes.Items[0].Layout != "" {
		t.Fatalf("unexpected parsed line item in pure-image mode: %+v", linesRes.Items[0])
	}

	// 3. Login state no longer routes auto planning to the retired site AI service.
	_ = secrets.Set(secrets.SiteToken, "hwt_test_chat_plan")
	rrLocal := doReq(t, h, srv.Token, "POST", "/api/studio/chat-plan", map[string]any{
		"message": "再来 3 张咖啡日常，换温暖一点",
		"history": []map[string]string{
			{"role": "user", "content": "画咖啡主题"},
			{"role": "assistant", "content": "已规划咖啡方案"},
		},
		"selected": map[string]any{"ratio": "3:4"},
	})
	if rrLocal.Code != 200 {
		t.Fatalf("logged-in local chat-plan failed: %d %s", rrLocal.Code, rrLocal.Body.String())
	}
	var localRes chatPlanResponse
	_ = json.Unmarshal(rrLocal.Body.Bytes(), &localRes)
	if localRes.Source != "local" || localRes.Kind != "multi" || len(localRes.Items) != 3 {
		t.Fatalf("unexpected logged-in local chat-plan response: %+v", localRes)
	}
	if siteHits.Load() != 0 {
		t.Fatalf("retired site AI received %d requests", siteHits.Load())
	}

	// 4. Explicit site model references are rejected rather than silently rerouted.
	rrSiteRef := doReq(t, h, srv.Token, "POST", "/api/studio/chat-plan", map[string]any{
		"message":  "出一套2张早安咖啡插画",
		"modelRef": "site:auto",
	})
	if rrSiteRef.Code != 400 || !strings.Contains(rrSiteRef.Body.String(), "停用网站 AI") {
		t.Fatalf("expected site AI rejection, got %d %s", rrSiteRef.Code, rrSiteRef.Body.String())
	}
	if siteHits.Load() != 0 {
		t.Fatalf("rejected site model reference received %d requests", siteHits.Load())
	}

	// 5. Third-party OpenAI text provider explicit routing (single poster without locked mode).
	rrProv := doReq(t, h, srv.Token, "POST", "/api/providers", map[string]any{
		"id":      "chatrelay",
		"name":    "测试文本中转",
		"kind":    "openai",
		"purpose": "text",
		"baseUrl": mockRelay.URL + "/v1",
		"apiKey":  "sk-test",
		"enabled": true,
		"models":  []map[string]any{{"id": "gpt-4o-mini", "name": "GPT-4o Mini"}},
	})
	if rrProv.Code != 200 {
		t.Fatalf("add provider failed: %d %s", rrProv.Code, rrProv.Body.String())
	}
	rrCustom := doReq(t, h, srv.Token, "POST", "/api/studio/chat-plan", map[string]any{
		"message":  "做一个春日手作市集海报",
		"modelRef": "chatrelay:gpt-4o-mini",
		"selected": map[string]any{},
	})
	if rrCustom.Code != 200 {
		t.Fatalf("custom provider chat-plan failed: %d %s", rrCustom.Code, rrCustom.Body.String())
	}
	var customRes chatPlanResponse
	_ = json.Unmarshal(rrCustom.Body.Bytes(), &customRes)
	if customRes.Source != "provider" || customRes.Kind != "single" || customRes.Common.Mode != "poster" || customRes.Common.Ratio != "9:16" {
		t.Fatalf("unexpected custom provider response: %+v", customRes)
	}
	if relayHits.Load() != 1 {
		t.Fatalf("expected 1 relay hit, got %d", relayHits.Load())
	}
	if siteHits.Load() != 0 {
		t.Fatalf("retired site AI received %d requests", siteHits.Load())
	}
}

func TestStudioChatPlanNeverAutoFillsUserOnlyMoreSettings(t *testing.T) {
	srv, _ := setupTestServer(t, "http://127.0.0.1:1")
	p := srv.Pack()

	// Even if an upstream LLM/site response tries to auto-populate tones, moods,
	// whitespace, audience, businessScene, or per-item mood, finalizeChatPlan
	// must keep all of them empty unless the user explicitly selected them (#204).
	raw := json.RawMessage(`{
		"ok": true,
		"kind": "single",
		"reply": "已规划",
		"common": {
			"style1": "FA-001",
			"mode": "graphic-text",
			"ratio": "3:4",
			"colors": ["C-001"],
			"tones": ["T-01"],
			"moods": ["温柔怀旧", "青涩安静"],
			"whitespace": "moderate",
			"audience": "偏爱怀旧叙事的年轻文艺读者",
			"businessScene": "情感类社媒图文"
		},
		"items": [
			{"index": 1, "title": "踏青", "subject": "春日草地上的女孩\n画面文字：踏青时光", "displayCopy": "踏青时光", "mood": "治愈留白"}
		]
	}`)

	// 1. User left all "More Settings" blank -> all must stay empty.
	resEmpty, err := parseAndNormalizeChatPlan(raw, p, chatPlanSelected{Style1: "FA-001", Mode: "graphic-text"}, "provider")
	if err != nil {
		t.Fatalf("parseAndNormalizeChatPlan failed: %v", err)
	}
	if len(resEmpty.Common.Tones) != 0 || len(resEmpty.Common.Moods) != 0 ||
		resEmpty.Common.Whitespace != "" || resEmpty.Common.Audience != "" || resEmpty.Common.BusinessScene != "" {
		t.Fatalf("expected user-only More Settings to stay empty, got %+v", resEmpty.Common)
	}
	if resEmpty.Items[0].Mood != "" {
		t.Fatalf("expected item mood to be empty, got %q", resEmpty.Items[0].Mood)
	}
	if strings.Contains(resEmpty.Items[0].Subject, "画面文字") {
		t.Fatalf("expected stray 画面文字 line stripped from subject, got %q", resEmpty.Items[0].Subject)
	}

	// 2. User explicitly provided mood/audience/businessScene/whitespace -> all preserved.
	resUser, err := parseAndNormalizeChatPlan(raw, p, chatPlanSelected{
		Style1:        "FA-001",
		Mode:          "graphic-text",
		Moods:         []string{"明快"},
		Whitespace:    "high",
		Audience:      "亲子家庭",
		BusinessScene: "周末出游海报",
	}, "provider")
	if err != nil {
		t.Fatalf("parseAndNormalizeChatPlan with user settings failed: %v", err)
	}
	if len(resUser.Common.Moods) != 1 || resUser.Common.Moods[0] != "明快" ||
		resUser.Common.Whitespace != "high" || resUser.Common.Audience != "亲子家庭" || resUser.Common.BusinessScene != "周末出游海报" {
		t.Fatalf("expected explicit user More Settings preserved, got %+v", resUser.Common)
	}
}
