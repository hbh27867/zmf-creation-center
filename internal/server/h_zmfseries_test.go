package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

type seriesAPITestRepo struct {
	zmfseries.Repository
	series     []zmfseries.Series
	slots      map[string][]zmfseries.ShotSlot
	candidates []zmfseries.SlotCandidate
}

func (r *seriesAPITestRepo) ListSeries(context.Context) ([]zmfseries.Series, error) {
	return append([]zmfseries.Series(nil), r.series...), nil
}

func (r *seriesAPITestRepo) GetSeries(_ context.Context, id string) (*zmfseries.Series, error) {
	for _, item := range r.series {
		if item.ID == id {
			copy := item
			return &copy, nil
		}
	}
	return nil, zmfseries.ErrNotFound
}

func (r *seriesAPITestRepo) CreateSeries(_ context.Context, series *zmfseries.Series, slots []*zmfseries.ShotSlot) error {
	r.series = append(r.series, *series)
	r.slots[series.ID] = make([]zmfseries.ShotSlot, 0, len(slots))
	for _, slot := range slots {
		r.slots[series.ID] = append(r.slots[series.ID], *slot)
	}
	return nil
}

func (r *seriesAPITestRepo) ListSlots(_ context.Context, seriesID string) ([]zmfseries.ShotSlot, error) {
	items := append([]zmfseries.ShotSlot(nil), r.slots[seriesID]...)
	sort.Slice(items, func(i, j int) bool { return items[i].SlotNo < items[j].SlotNo })
	return items, nil
}

func TestSeriesAPICreateReturnsFifteenSlotsWithoutServer(t *testing.T) {
	repo := &seriesAPITestRepo{slots: map[string][]zmfseries.ShotSlot{}}
	api := NewSeriesAPI(repo)
	body := []byte(`{"name":"沧海剑阁","brief":"海上悬空剑阁","style_id":"ST-01","color_id":"C-40","lamp_id":"左上方逆光","scene_families":["海面","剑阁"],"costume_rule":"朱红黑金","ref_image_path":"series/ref.png"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/zmf/series", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Series zmfseries.Series     `json:"series"`
		Slots  []zmfseries.ShotSlot `json:"slots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Series.ID == "" || len(response.Slots) != 15 {
		t.Fatalf("invalid create response: %#v", response)
	}
	for i, slot := range response.Slots {
		if slot.SlotNo != i+1 {
			t.Fatalf("slot %d has slot_no %d", i, slot.SlotNo)
		}
	}
}

func TestSeriesAPIErrorSemantics(t *testing.T) {
	repo := &seriesAPITestRepo{slots: map[string][]zmfseries.ShotSlot{}}
	api := NewSeriesAPI(repo)
	cases := []struct {
		method, path, body string
		status             int
		code               string
	}{
		{http.MethodPost, "/api/zmf/series", `{}`, http.StatusUnprocessableEntity, "invalid_input"},
		{http.MethodGet, "/api/zmf/series/missing", "", http.StatusNotFound, "not_found"},
		{http.MethodPatch, "/api/zmf/series/missing", `{"name":"x"}`, http.StatusNotFound, "not_found"},
	}
	for _, test := range cases {
		req := httptest.NewRequest(test.method, test.path, bytes.NewBufferString(test.body))
		rec := httptest.NewRecorder()
		api.Handler().ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Fatalf("%s %s: status=%d body=%s", test.method, test.path, rec.Code, rec.Body.String())
		}
		var response struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || response.Code != test.code {
			t.Fatalf("error code=%q want %q: %s", response.Code, test.code, rec.Body.String())
		}
	}
}
