package zmfseries

import (
	"context"
	"sort"
	"sync"
	"time"
)

type memoryRepository struct {
	mu         sync.Mutex
	series     map[string]Series
	slots      map[string]ShotSlot
	candidates map[string]SlotCandidate
	variants   map[string]Variant
	publishes  map[string]Publish
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{
		series: map[string]Series{}, slots: map[string]ShotSlot{}, candidates: map[string]SlotCandidate{},
		variants: map[string]Variant{}, publishes: map[string]Publish{},
	}
}

func cloneSeries(value Series) Series {
	value.LampLock = append([]string(nil), value.LampLock...)
	value.SceneFamilies = append([]string(nil), value.SceneFamilies...)
	return value
}

func cloneSlot(value ShotSlot) ShotSlot {
	value.MotionElements = append([]string(nil), value.MotionElements...)
	value.Constraints = cloneConstraints(value.Constraints)
	return value
}

func cloneCandidate(value SlotCandidate) SlotCandidate {
	value.RejectReasons = append([]string(nil), value.RejectReasons...)
	value.SeriesCheck.Items = append([]DimensionResult(nil), value.SeriesCheck.Items...)
	value.MotionCheck.Items = append([]DimensionResult(nil), value.MotionCheck.Items...)
	return value
}

func cloneVariant(value Variant) Variant {
	value.Spec = cloneJSONMap(value.Spec)
	return value
}

func (r *memoryRepository) CreateSeries(_ context.Context, series *Series, slots []*ShotSlot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if series.ID == "" || len(slots) != 15 {
		return ErrConflict
	}
	if _, exists := r.series[series.ID]; exists {
		return ErrConflict
	}
	seen := map[int]bool{}
	for _, slot := range slots {
		if slot.SeriesID != series.ID || slot.SlotNo < 1 || slot.SlotNo > 15 || seen[slot.SlotNo] {
			return ErrConflict
		}
		seen[slot.SlotNo] = true
		r.slots[slot.ID] = cloneSlot(*slot)
	}
	r.series[series.ID] = cloneSeries(*series)
	return nil
}

func (r *memoryRepository) ListSeries(_ context.Context) ([]Series, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Series, 0, len(r.series))
	for _, value := range r.series {
		out = append(out, cloneSeries(value))
	}
	return out, nil
}

func (r *memoryRepository) GetSeries(_ context.Context, id string) (*Series, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.series[id]
	if !ok {
		return nil, ErrNotFound
	}
	value = cloneSeries(value)
	return &value, nil
}

func (r *memoryRepository) UpdateSeries(_ context.Context, series *Series) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.series[series.ID]; !ok {
		return ErrNotFound
	}
	r.series[series.ID] = cloneSeries(*series)
	return nil
}

func (r *memoryRepository) CandidateSourceSlots(_ context.Context, _ string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.slots))
	for _, slot := range r.slots {
		out = append(out, slot.ID)
	}
	return out, nil
}

func (r *memoryRepository) ListSlots(_ context.Context, seriesID string) ([]ShotSlot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []ShotSlot{}
	for _, value := range r.slots {
		if value.SeriesID == seriesID {
			out = append(out, cloneSlot(value))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SlotNo < out[j].SlotNo })
	return out, nil
}

func (r *memoryRepository) GetSlot(_ context.Context, id string) (*ShotSlot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.slots[id]
	if !ok {
		return nil, ErrNotFound
	}
	value = cloneSlot(value)
	return &value, nil
}

func (r *memoryRepository) UpdateSlot(_ context.Context, slot *ShotSlot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.slots[slot.ID]; !ok {
		return ErrNotFound
	}
	r.slots[slot.ID] = cloneSlot(*slot)
	return nil
}

func (r *memoryRepository) SwapSlots(_ context.Context, seriesID, firstID, secondID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	first, ok := r.slots[firstID]
	second, ok2 := r.slots[secondID]
	if !ok || !ok2 || first.SeriesID != seriesID || second.SeriesID != seriesID {
		return ErrNotFound
	}
	first.SlotNo, second.SlotNo = second.SlotNo, first.SlotNo
	r.slots[firstID], r.slots[secondID] = first, second
	return nil
}

func (r *memoryRepository) AssembleSlot(_ context.Context, seriesID, slotID, candidateID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	slot, ok := r.slots[slotID]
	candidate, ok2 := r.candidates[candidateID]
	if !ok || !ok2 || slot.SeriesID != seriesID || candidate.SlotID != slotID || candidate.Verdict != VerdictSelected {
		return ErrConflict
	}
	slot.PrimaryImageID = candidate.ImageID
	r.slots[slotID] = slot
	return nil
}

func (r *memoryRepository) ListCandidates(_ context.Context, slotID string) ([]SlotCandidate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []SlotCandidate{}
	for _, value := range r.candidates {
		if value.SlotID == slotID {
			out = append(out, cloneCandidate(value))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *memoryRepository) GetCandidate(_ context.Context, id string) (*SlotCandidate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.candidates[id]
	if !ok {
		return nil, ErrNotFound
	}
	value = cloneCandidate(value)
	return &value, nil
}

func (r *memoryRepository) PutCandidate(_ context.Context, candidate *SlotCandidate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.slots[candidate.SlotID]; !ok {
		return ErrNotFound
	}
	r.candidates[candidate.ID] = cloneCandidate(*candidate)
	return nil
}

func (r *memoryRepository) ListVariants(_ context.Context, seriesID string) ([]Variant, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Variant{}
	for _, value := range r.variants {
		if value.SeriesID == seriesID {
			out = append(out, cloneVariant(value))
		}
	}
	return out, nil
}

func (r *memoryRepository) PutVariant(_ context.Context, variant *Variant) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.slots[variant.SlotID]; !ok {
		return ErrNotFound
	}
	r.variants[variant.ID] = cloneVariant(*variant)
	return nil
}

func (r *memoryRepository) CreatePublish(_ context.Context, publish *Publish) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.series[publish.SeriesID]; !ok {
		return ErrNotFound
	}
	r.publishes[publish.ID] = *publish
	return nil
}

func (r *memoryRepository) ListPublish(_ context.Context, seriesID string) ([]Publish, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Publish{}
	for _, value := range r.publishes {
		if seriesID == "" || value.SeriesID == seriesID {
			out = append(out, value)
		}
	}
	return out, nil
}

func (r *memoryRepository) GetPublish(_ context.Context, id string) (*Publish, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.publishes[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &value, nil
}

func (r *memoryRepository) UpdatePublish(_ context.Context, publish *Publish) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.publishes[publish.ID]; !ok {
		return ErrNotFound
	}
	r.publishes[publish.ID] = *publish
	return nil
}

func (r *memoryRepository) DeletePublish(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.publishes[id]; !ok {
		return ErrNotFound
	}
	delete(r.publishes, id)
	return nil
}

func fixedService() (*Service, *memoryRepository, Series, []*ShotSlot) {
	repo := newMemoryRepository()
	service := NewService(repo)
	service.now = func() time.Time { return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC) }
	series, slots, err := service.CreateSeries(context.Background(), validSeriesInput())
	if err != nil {
		panic(err)
	}
	return service, repo, *series, slots
}

func validSeriesInput() Series {
	return Series{
		Name: "沧海剑阁", Brief: "海上悬空剑阁，修士以剑御浪", StyleID: "ST-01", ColorID: "C-40", LampID: "左上方逆光",
		LampLock: []string{"左上方逆光", "海面青绿反光", "暗部蓝绿"}, SceneFamilies: []string{"剑阁内", "剑阁外", "海面", "云层"},
		CostumeRule: "朱红黑金，成年修士，长剑", RefImagePath: "series/ref/hero.png", Status: SeriesStatusActive,
	}
}
