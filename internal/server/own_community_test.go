package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/resources"
	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

func TestStandaloneCatalogOnlyListsLocalResources(t *testing.T) {
	var websiteCalls atomic.Int32
	fakeSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "items": []map[string]any{
			{"id": "USR-S100", "code": "USR-S100", "kind": "style", "sourceType": "community", "name": "暖纸手绘",
				"author": "me", "isMine": true, "unlocked": true, "unlockCost": 5, "personalResourceId": "rid-style"},
			{"id": "CS-001", "code": "CS-001", "kind": "style", "sourceType": "community", "name": "暖纸手绘",
				"author": "alice", "isMine": false, "unlockCost": 12},
		}})
	}))
	defer fakeSite.Close()

	srv, cancel := setupTestServer(t, fakeSite.URL)
	defer cancel()
	h := srv.Handler()
	if err := secrets.Set(secrets.SiteToken, "tok_test_own"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = secrets.Delete(secrets.SiteToken) })

	put := func(kind, id, remote, name string, v any) {
		data, _ := json.Marshal(v)
		if err := srv.DB.PutDoc(&store.Doc{Kind: kind, ID: id, Name: name, Data: data, RemoteID: remote, RemoteRev: 1}); err != nil {
			t.Fatal(err)
		}
	}
	put("style", "mine:rid-style", "rid-style", "暖纸手绘", resources.Style{Number: "MY-S-001", GroupCode: "MY",
		NameZh: "暖纸手绘", GenerationName: "暖纸手绘", Traits: "纸质肌理与细线描", Source: "mine"})
	put("style", "mine:rid-two", "rid-two", "原名画风", resources.Style{Number: "MY-S-002", GroupCode: "MY",
		NameZh: "原名画风", GenerationName: "原名画风", Traits: "蜡笔叠色", Source: "mine"})
	put(publishStateKind, "mine:rid-two", "", "原名画风", map[string]any{"code": "USR-S200", "status": "approved"})
	put("layout", "mine:rid-layout", "rid-layout", "双栏对照卡", resources.Layout{ID: "MY-L-001", Category: "mine",
		Name: "双栏对照卡", PromptZh: "左右双栏对称", Source: "mine"})

	var styles struct {
		Items []resources.Style `json:"items"`
	}
	rr := doReq(t, h, srv.Token, http.MethodGet, "/api/resources/styles", nil)
	if err := json.Unmarshal(rr.Body.Bytes(), &styles); err != nil {
		t.Fatalf("styles: %v %s", err, rr.Body.String())
	}
	count := map[string]int{}
	for _, st := range styles.Items {
		count[strings.ToUpper(st.Number)]++
	}
	if count["MY-S-001"] != 1 || count["MY-S-002"] != 1 {
		t.Fatalf("expected each local style once: %v", count)
	}
	for _, remote := range []string{"USR-S100", "USR-S200", "CS-001"} {
		if count[remote] != 0 {
			t.Fatalf("standalone catalog exposed remote style %s: %v", remote, count)
		}
	}

	var layouts struct {
		Items []resources.Layout `json:"items"`
	}
	rr = doReq(t, h, srv.Token, http.MethodGet, "/api/resources/layouts", nil)
	if err := json.Unmarshal(rr.Body.Bytes(), &layouts); err != nil {
		t.Fatalf("layouts: %v %s", err, rr.Body.String())
	}
	layoutCount := map[string]int{}
	for _, layout := range layouts.Items {
		layoutCount[strings.ToUpper(layout.ID)]++
	}
	if layoutCount["MY-L-001"] != 1 {
		t.Fatalf("expected local layout once: %v", layoutCount)
	}
	for _, remote := range []string{"USR-L100", "CS-L001"} {
		if layoutCount[remote] != 0 {
			t.Fatalf("standalone catalog exposed remote layout %s: %v", remote, layoutCount)
		}
	}

	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("standalone resource catalog made %d website requests", got)
	}
}
