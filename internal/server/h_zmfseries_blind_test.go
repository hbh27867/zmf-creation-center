package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func (r *seriesAPITestRepo) ListCandidates(_ context.Context, slotID string) ([]zmfseries.SlotCandidate, error) {
	return append([]zmfseries.SlotCandidate(nil), r.candidates...), nil
}

func (r *seriesAPITestRepo) GetCandidate(_ context.Context, id string) (*zmfseries.SlotCandidate, error) {
	for i := range r.candidates {
		if r.candidates[i].ID == id {
			copy := r.candidates[i]
			return &copy, nil
		}
	}
	return nil, zmfseries.ErrNotFound
}

func (r *seriesAPITestRepo) GetSlot(_ context.Context, slotID string) (*zmfseries.ShotSlot, error) {
	for _, slots := range r.slots {
		for i := range slots {
			if slots[i].ID == slotID {
				copy := slots[i]
				return &copy, nil
			}
		}
	}
	return nil, zmfseries.ErrNotFound
}

func collectJSONKeys(node any, acc map[string]bool) {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			acc[key] = true
			collectJSONKeys(child, acc)
		}
	case []any:
		for _, child := range value {
			collectJSONKeys(child, acc)
		}
	}
}

func TestReviewQueueBlindStripsIdentityFields(t *testing.T) {
	repo := &seriesAPITestRepo{
		series: []zmfseries.Series{{ID: "series-1", Name: "长安"}},
		slots: map[string][]zmfseries.ShotSlot{
			"series-1": {{ID: "slot-1", SeriesID: "series-1", SlotNo: 3, Role: "朱雀街"}},
		},
		candidates: []zmfseries.SlotCandidate{
			{ID: "cand-pending", SlotID: "slot-1", ImageID: "img-2", Verdict: "", BatchID: "batch-9", Rank: 2},
		},
	}
	api := NewSeriesAPI(repo)

	req := httptest.NewRequest(http.MethodGet, "/api/zmf/review/queue?blind=true", nil)
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("blind queue status=%d body=%s", rec.Code, rec.Body.String())
	}
	var blindBody any
	if err := json.Unmarshal(rec.Body.Bytes(), &blindBody); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	collectJSONKeys(blindBody, keys)
	for hidden := range blindReviewHiddenKeys {
		if keys[hidden] {
			t.Fatalf("blind queue leaks %s: %s", hidden, rec.Body.String())
		}
	}

	// The strip is blind-only: a plain queue still carries provenance keys so
	// non-blind callers are unaffected.
	reqPlain := httptest.NewRequest(http.MethodGet, "/api/zmf/review/queue", nil)
	recPlain := httptest.NewRecorder()
	api.Handler().ServeHTTP(recPlain, reqPlain)
	var plainBody any
	if err := json.Unmarshal(recPlain.Body.Bytes(), &plainBody); err != nil {
		t.Fatal(err)
	}
	plainKeys := map[string]bool{}
	collectJSONKeys(plainBody, plainKeys)
	if !plainKeys["slot_id"] || !plainKeys["batch_id"] {
		t.Fatalf("plain queue missing provenance keys: %s", recPlain.Body.String())
	}
}

func TestRevealCandidateRequiresVerdictAndExposesFields(t *testing.T) {
	repo := &seriesAPITestRepo{
		series: []zmfseries.Series{{ID: "series-1", Name: "长安"}},
		slots: map[string][]zmfseries.ShotSlot{
			"series-1": {{ID: "slot-1", SeriesID: "series-1", SlotNo: 3, Role: "朱雀街"}},
		},
		candidates: []zmfseries.SlotCandidate{
			{ID: "cand-reviewed", SlotID: "slot-1", ImageID: "img-1", Verdict: "selected", BatchID: "batch-9", Rank: 1},
			{ID: "cand-pending", SlotID: "slot-1", ImageID: "img-2", Verdict: "", BatchID: "batch-9", Rank: 2},
		},
	}
	api := NewSeriesAPI(repo)

	// Unreviewed candidate: reveal must conflict (409), not leak fields.
	reqPending := httptest.NewRequest(http.MethodGet, "/api/zmf/review/reveal/cand-pending", nil)
	recPending := httptest.NewRecorder()
	api.Handler().ServeHTTP(recPending, reqPending)
	if recPending.Code != http.StatusConflict {
		t.Fatalf("pending reveal status=%d body=%s", recPending.Code, recPending.Body.String())
	}
	var conflictBody struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(recPending.Body.Bytes(), &conflictBody); err != nil {
		t.Fatal(err)
	}
	if conflictBody.Code != "verdict_not_recorded" {
		t.Fatalf("conflict code=%q want verdict_not_recorded", conflictBody.Code)
	}

	// Reviewed candidate: reveal restores the withheld provenance fields.
	reqReviewed := httptest.NewRequest(http.MethodGet, "/api/zmf/review/reveal/cand-reviewed", nil)
	recReviewed := httptest.NewRecorder()
	api.Handler().ServeHTTP(recReviewed, reqReviewed)
	if recReviewed.Code != http.StatusOK {
		t.Fatalf("reviewed reveal status=%d body=%s", recReviewed.Code, recReviewed.Body.String())
	}
	var revealed struct {
		Candidate  zmfseries.SlotCandidate `json:"candidate"`
		SeriesName string                  `json:"series_name"`
	}
	if err := json.Unmarshal(recReviewed.Body.Bytes(), &revealed); err != nil {
		t.Fatal(err)
	}
	if revealed.Candidate.SlotID != "slot-1" || revealed.Candidate.BatchID != "batch-9" {
		t.Fatalf("revealed candidate=%+v", revealed.Candidate)
	}
	if revealed.SeriesName != "长安" {
		t.Fatalf("series_name=%q", revealed.SeriesName)
	}
}
