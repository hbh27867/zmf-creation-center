package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/resources"
	"github.com/hbh27867/zmf-creation-center/client/internal/site"
)

const communityCatalogCacheKey = "community_resources_v2"

type communityCatalogSnapshot struct {
	Styles  []resources.Style  `json:"styles"`
	Layouts []resources.Layout `json:"layouts"`
}

type protectedResourceMeta struct {
	Code       string
	Kind       string
	Name       string
	Image      string
	UnlockCost int
	Unlocked   bool
	IsMine     bool
	Known      bool
}

func looksLikeProtectedCode(code string) bool {
	u := strings.ToUpper(strings.TrimSpace(code))
	if u == "" {
		return false
	}
	for _, prefix := range []string{"CS-", "CL-", "FX-", "LX-", "USR-"} {
		if strings.HasPrefix(u, prefix) {
			return true
		}
	}
	return false
}

func (s *Server) invalidateCommunityCache() {
	s.cacheMu.Lock()
	for k := range s.cache {
		if strings.HasPrefix(k, communityCatalogCacheKey) {
			delete(s.cache, k)
		}
	}
	s.cacheMu.Unlock()
}

func (s *Server) communityCatalog(context.Context, bool) communityCatalogSnapshot {
	return communityCatalogSnapshot{}
}

func (s *Server) findCommunityStyle(ctx context.Context, id string) (resources.Style, bool) {
	return s.findCommunityStyleWithRefresh(ctx, id, false)
}

func (s *Server) findCommunityStyleWithRefresh(ctx context.Context, id string, force bool) (resources.Style, bool) {
	want := strings.ToUpper(strings.TrimSpace(id))
	if want == "" {
		return resources.Style{}, false
	}
	snap := s.communityCatalog(ctx, force)
	for _, st := range snap.Styles {
		if strings.EqualFold(st.Number, want) {
			return st, true
		}
	}
	return resources.Style{}, false
}

func (s *Server) findCommunityLayout(ctx context.Context, id string) (resources.Layout, bool) {
	return s.findCommunityLayoutWithRefresh(ctx, id, false)
}

func (s *Server) findCommunityLayoutWithRefresh(ctx context.Context, id string, force bool) (resources.Layout, bool) {
	want := strings.ToUpper(strings.TrimSpace(id))
	if want == "" {
		return resources.Layout{}, false
	}
	snap := s.communityCatalog(ctx, force)
	for _, l := range snap.Layouts {
		if strings.EqualFold(l.ID, want) {
			return l, true
		}
	}
	return resources.Layout{}, false
}

// inspectProtectedResource checks if a style/layout code belongs to a community
// or exclusive resource whose prompt is hidden and restricted to website models (#162).
func (s *Server) inspectProtectedResource(ctx context.Context, kind, id string) (bool, protectedResourceMeta) {
	return s.inspectProtectedResourceWithRefresh(ctx, kind, id, false)
}

func (s *Server) inspectProtectedResourceFresh(ctx context.Context, kind, id string) (bool, protectedResourceMeta) {
	return s.inspectProtectedResourceWithRefresh(ctx, kind, id, true)
}

func (s *Server) inspectProtectedResourceWithRefresh(ctx context.Context, kind, id string, force bool) (bool, protectedResourceMeta) {
	clean := strings.TrimSpace(id)
	if clean == "" {
		return false, protectedResourceMeta{}
	}
	if kind == "layout" {
		if l, ok := s.findCommunityLayoutWithRefresh(ctx, clean, force); ok {
			return true, protectedResourceMeta{
				Code:       l.ID,
				Kind:       "layout",
				Name:       l.Name,
				Image:      l.Image,
				UnlockCost: l.UnlockCost,
				Unlocked:   l.Unlocked,
				IsMine:     l.IsMine,
				Known:      true,
			}
		}
	} else {
		if st, ok := s.findCommunityStyleWithRefresh(ctx, clean, force); ok {
			return true, protectedResourceMeta{
				Code:       st.Number,
				Kind:       "style",
				Name:       firstStr(st.NameZh, st.GenerationName, st.Number),
				Image:      st.Image,
				UnlockCost: st.UnlockCost,
				Unlocked:   st.Unlocked,
				IsMine:     st.IsMine,
				Known:      true,
			}
		}
	}
	// Fail-closed on known community/exclusive code prefixes even if offline or uncached.
	if looksLikeProtectedCode(clean) {
		return true, protectedResourceMeta{
			Code:  strings.ToUpper(clean),
			Kind:  kind,
			Name:  strings.ToUpper(clean),
			Known: false,
		}
	}
	return false, protectedResourceMeta{}
}

func (s *Server) resCommunity(w http.ResponseWriter, r *http.Request) (any, error) {
	force := r.URL.Query().Get("refresh") == "1"
	snap := s.communityCatalog(r.Context(), force)
	return map[string]any{
		"styles":  snap.Styles,
		"layouts": snap.Layouts,
		"total":   len(snap.Styles) + len(snap.Layouts),
	}, nil
}

func (s *Server) resCommunityUnlock(w http.ResponseWriter, r *http.Request) (any, error) {
	if s.Site == nil || !s.Site.LoggedIn() {
		return nil, site.ErrNotLoggedIn
	}
	code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
	if code == "" {
		return nil, bad("缺少资源编号")
	}
	raw, err := s.Site.Send(r.Context(), http.MethodPost, "/api/v1/community/resources/"+url.PathEscape(code)+"/unlock", map[string]any{})
	if err != nil {
		// Fallback to /api/unlocks if older server version
		var ae *site.APIError
		if err != nil && (!isNotFoundAPIError(err, &ae)) {
			return nil, err
		}
		raw, err = s.Site.Send(r.Context(), http.MethodPost, "/api/unlocks", map[string]any{
			"targetType": "asset",
			"targetId":   code,
		})
		if err != nil {
			return nil, err
		}
	}
	s.invalidateCommunityCache()
	s.Emit("economy_changed", map[string]any{"targetId": code})
	s.Emit("resources_changed", map[string]any{"code": code})
	var out map[string]any
	if json.Unmarshal(raw, &out) == nil && out != nil {
		delete(out, "unlockedContent")
		out["promptHidden"] = true
		out["siteModelOnly"] = true
		return out, nil
	}
	return map[string]any{"ok": true, "targetId": code, "promptHidden": true, "siteModelOnly": true}, nil
}

func isNotFoundAPIError(err error, out **site.APIError) bool {
	ae, ok := err.(*site.APIError)
	if ok {
		*out = ae
		return ae.Status == 404
	}
	return false
}
