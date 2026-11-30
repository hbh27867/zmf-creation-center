package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

func TestRecipesLocalCRUDAndDisabledSync(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		http.Error(w, "site must not be called", http.StatusBadGateway)
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_recipe_sync"); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	listRecipes := func() []struct {
		ID         string   `json:"id"`
		Name       string   `json:"name"`
		References []string `json:"references"`
	} {
		t.Helper()
		rr := doReq(t, h, srv.Token, http.MethodGet, "/api/mine/recipes", nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /api/mine/recipes failed: %d %s", rr.Code, rr.Body.String())
		}
		var out struct {
			Total int `json:"total"`
			Items []struct {
				ID         string   `json:"id"`
				Name       string   `json:"name"`
				References []string `json:"references"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode recipes: %v (%s)", err, rr.Body.String())
		}
		if out.Total != len(out.Items) {
			t.Fatalf("recipe total=%d items=%d", out.Total, len(out.Items))
		}
		return out.Items
	}

	if items := listRecipes(); len(items) != 0 {
		t.Fatalf("expected no builtin official recipes, got %+v", items)
	}
	if rr := doReq(t, h, srv.Token, http.MethodPost, "/api/mine/recipes", map[string]any{
		"name": "   ", "styleIds": []string{"FA-001"},
	}); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty recipe name, got %d %s", rr.Code, rr.Body.String())
	}

	createBody := map[string]any{
		"name":       "客户端水彩风",
		"styleIds":   []string{"FA-001", "FA-002"},
		"layoutId":   "SC-001",
		"colors":     []string{"C-15"},
		"tones":      []string{"T-01"},
		"ratio":      "3:4",
		"mode":       "graphic-text",
		"references": []string{"C:/local/secret.png"},
	}
	rrCreate := doReq(t, h, srv.Token, http.MethodPost, "/api/mine/recipes", createBody)
	if rrCreate.Code != http.StatusOK {
		t.Fatalf("create local recipe failed: %d %s", rrCreate.Code, rrCreate.Body.String())
	}
	var created struct {
		Recipe struct {
			ID         string   `json:"id"`
			References []string `json:"references"`
		} `json:"recipe"`
	}
	if err := json.Unmarshal(rrCreate.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if _, err := uuid.Parse(created.Recipe.ID); err != nil {
		t.Fatalf("expected UUID recipe ID, got %q", created.Recipe.ID)
	}
	if len(created.Recipe.References) != 0 {
		t.Fatalf("local references must not be persisted in the recipe: %v", created.Recipe.References)
	}

	items := listRecipes()
	if len(items) != 1 || items[0].ID != created.Recipe.ID || items[0].Name != "客户端水彩风" {
		t.Fatalf("local recipe was not persisted: %+v", items)
	}
	editBody := map[string]any{
		"id": created.Recipe.ID, "name": "客户端离线改名",
		"styleIds": []string{"FA-001"}, "ratio": "4:3", "mode": "pure-image",
	}
	if rr := doReq(t, h, srv.Token, http.MethodPost, "/api/mine/recipes", editBody); rr.Code != http.StatusOK {
		t.Fatalf("edit local recipe failed: %d %s", rr.Code, rr.Body.String())
	}
	items = listRecipes()
	if len(items) != 1 || items[0].Name != "客户端离线改名" {
		t.Fatalf("local edit was not persisted: %+v", items)
	}

	for _, target := range []string{"/api/mine/sync", "/api/mine/recipes/sync"} {
		rr := doReq(t, h, srv.Token, http.MethodPost, target, nil)
		requireWebsiteFeatureDisabled(t, rr)
	}
	if rr := doReq(t, h, srv.Token, http.MethodDelete, "/api/mine/recipes/"+created.Recipe.ID, nil); rr.Code != http.StatusOK {
		t.Fatalf("delete local recipe failed: %d %s", rr.Code, rr.Body.String())
	}
	if items := listRecipes(); len(items) != 0 {
		t.Fatalf("deleted recipe remains: %+v", items)
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("local recipe CRUD and disabled sync made %d website requests", got)
	}
}
