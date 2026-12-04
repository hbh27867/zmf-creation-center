package pool

// P2 pool tests: T-P2-01 .. T-P2-08. Every test opens its own database under
// t.TempDir(), no real ComfyUI, no port 3415, no network.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// geneSkeleton is the minimal zmf_gene_cards shape the pool foreign key needs.
// P1 owns the real table; this copy only exists so zmf_pool_cards.gene_id can
// be checked against something in a temp database.
const geneSkeleton = `
CREATE TABLE IF NOT EXISTS zmf_gene_cards (
  gene_id TEXT PRIMARY KEY,
  source_image_id TEXT NOT NULL UNIQUE,
  schema_version TEXT NOT NULL DEFAULT 'v1.1',
  card_json TEXT NOT NULL,
  created_at DATETIME NOT NULL
);`

// newTestPool opens a pool on a fresh temp database and proves the foreign key
// is actually enforced: if the DSN pragma were dropped, the dangling gene_id
// probe below would insert successfully and every test would fail here.
func newTestPool(t *testing.T) (*Pool, string) {
	t.Helper()
	dir := t.TempDir()
	p, err := Open(filepath.Join(dir, "pool.db"))
	if err != nil {
		t.Fatalf("打开卡池: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if _, err := p.sql.Exec(geneSkeleton); err != nil {
		t.Fatalf("建 gene 表骨架: %v", err)
	}

	const probe = `INSERT INTO zmf_pool_cards (
		card_id, image_id, task_id, spec_json, prompt_compiled, negative_full,
		workflow_sha256, catalog_version, gene_id, display_name, status, pinned,
		liked_count, reuse_count, liked_at, created_at
	) VALUES ('card-fkprobe', 'img-fkprobe', 'task-fkprobe', '{}', '', '', '', '',
		'gene-does-not-exist', 'probe', 'active', 0, 0, 0,
		'2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`
	_, err = p.sql.Exec(probe)
	if err == nil {
		t.Fatalf("外键未生效：悬空 gene_id 被接受，DSN 的 _pragma=foreign_keys(1) 可能被丢弃")
	}
	if !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Fatalf("外键探针失败但原因不是外键约束: %v", err)
	}
	return p, dir
}

func doJSON(t *testing.T, handler http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("编码请求体: %v", err)
		}
		reader = bytes.NewReader(payload)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func decodeCards(t *testing.T, rr *httptest.ResponseRecorder) cardsResponse {
	t.Helper()
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /pool/cards 状态码 = %d, 期望 200, body=%s", rr.Code, rr.Body.String())
	}
	var response cardsResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatalf("解析 cards 响应: %v, body=%s", err, rr.Body.String())
	}
	return response
}

func likeViaAPI(t *testing.T, api *PoolAPI, imageID, taskID string) cardView {
	t.Helper()
	rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/like", map[string]any{
		"image_id":      imageID,
		"task_id":       taskID,
		"reviewer_type": ReviewerHuman,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("like %s 状态码 = %d, 期望 200, body=%s", imageID, rr.Code, rr.Body.String())
	}
	var body struct {
		Card cardView `json:"card"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析 like 响应: %v", err)
	}
	if body.Card.CardID == "" {
		t.Fatalf("like 响应缺 card_id: %s", rr.Body.String())
	}
	return body.Card
}

func findCard(cards []cardView, cardID string) (cardView, bool) {
	for _, card := range cards {
		if card.CardID == cardID {
			return card, true
		}
	}
	return cardView{}, false
}

// T-P2-01: reviewer_type 非 human → 422 pool_not_human，且不落库。
func TestPoolOnlyFromHumanLike(t *testing.T) {
	p, _ := newTestPool(t)

	if err := p.Like("img-agent", "task-1", "agent"); !errors.Is(err, ErrNotHuman) {
		t.Fatalf("存储层 reviewer_type=agent 错误 = %v, 期望 ErrNotHuman", err)
	}
	if err := p.Like("img-agent", "task-1", "HUMAN"); !errors.Is(err, ErrNotHuman) {
		t.Fatalf("reviewer_type=HUMAN 应大小写敏感地判为非 human, 实际 = %v", err)
	}
	if cards, err := p.ListAll(); err != nil {
		t.Fatalf("ListAll: %v", err)
	} else if len(cards) != 0 {
		t.Fatalf("非 human 收藏不应落库, 实际 %d 张", len(cards))
	}

	api := &PoolAPI{Pool: p}
	rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/like", map[string]any{
		"image_id":      "img-agent",
		"task_id":       "task-1",
		"reviewer_type": "agent",
	})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非 human like 状态码 = %d, 期望 422, body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误体: %v", err)
	}
	if body.Code != "pool_not_human" {
		t.Fatalf("错误码 = %q, 期望 pool_not_human", body.Code)
	}
	if cards, err := p.ListAll(); err != nil {
		t.Fatalf("ListAll: %v", err)
	} else if len(cards) != 0 {
		t.Fatalf("HTTP 422 之后卡池仍被写入, 实际 %d 张", len(cards))
	}

	if err := p.Like("img-human", "task-1", ReviewerHuman); err != nil {
		t.Fatalf("human 收藏应成功, 实际 = %v", err)
	}
	if cards, err := p.ListActive(); err != nil {
		t.Fatalf("ListActive: %v", err)
	} else if len(cards) != 1 {
		t.Fatalf("human 收藏后活跃卡 = %d, 期望 1", len(cards))
	}
}

// T-P2-02: like 成功 → 同名 .zmf.json 存在，schema 字段正确。
func TestPoolSidecarWritten(t *testing.T) {
	p, dir := newTestPool(t)
	imageDir := filepath.Join(dir, "images")
	if err := os.MkdirAll(imageDir, 0o755); err != nil {
		t.Fatalf("建图片目录: %v", err)
	}
	p.SetImageResolver(func(imageID string) (string, error) {
		return filepath.Join(imageDir, imageID+".png"), nil
	})

	if err := p.Like("img-002", "task-2", ReviewerHuman); err != nil {
		t.Fatalf("like: %v", err)
	}

	sidecarPath := filepath.Join(imageDir, "img-002.png.zmf.json")
	raw, err := os.ReadFile(sidecarPath)
	if err != nil {
		t.Fatalf("like 后同名 sidecar 不存在: %v", err)
	}

	card, err := ReadSidecar(sidecarPath)
	if err != nil {
		t.Fatalf("ReadSidecar: %v", err)
	}
	if card.Schema != "zmf-sidecar-v1" {
		t.Fatalf("sidecar schema = %q, 期望 zmf-sidecar-v1", card.Schema)
	}
	if card.ImageID != "img-002" || card.TaskID != "task-2" {
		t.Fatalf("sidecar image_id/task_id = %q/%q", card.ImageID, card.TaskID)
	}
	if card.CardID != CardIDForImage("img-002") {
		t.Fatalf("sidecar card_id = %q, 期望 %q", card.CardID, CardIDForImage("img-002"))
	}
	if card.LikedAt.IsZero() {
		t.Fatalf("sidecar liked_at 为空")
	}

	// 字段必须正好是规格列出的 11 个，不多不少。
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("解析 sidecar 原文: %v", err)
	}
	want := []string{
		"schema", "card_id", "image_id", "task_id", "spec_json", "prompt_compiled",
		"negative_full", "workflow_sha256", "catalog_version", "gene_id", "liked_at",
	}
	if len(fields) != len(want) {
		t.Fatalf("sidecar 字段数 = %d, 期望 %d, 实际字段=%v", len(fields), len(want), fields)
	}
	for _, key := range want {
		if _, ok := fields[key]; !ok {
			t.Fatalf("sidecar 缺字段 %q, 实际字段=%v", key, fields)
		}
	}
}

// T-P2-03: hide 后 GET /pool/cards 不返回该卡，include_hidden=true 才返回。
func TestPoolHiddenNotInDefault(t *testing.T) {
	p, _ := newTestPool(t)
	api := &PoolAPI{Pool: p}

	hidden := likeViaAPI(t, api, "img-003a", "task-3")
	kept := likeViaAPI(t, api, "img-003b", "task-3")

	before := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	if before.Count != 2 {
		t.Fatalf("隐藏前活跃卡 = %d, 期望 2", before.Count)
	}

	rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/hide", map[string]any{
		"card_id": hidden.CardID,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("hide 状态码 = %d, 期望 200, body=%s", rr.Code, rr.Body.String())
	}

	after := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	if after.Count != 1 {
		t.Fatalf("隐藏后活跃卡 = %d, 期望 1", after.Count)
	}
	if _, found := findCard(after.Cards, hidden.CardID); found {
		t.Fatalf("隐藏卡 %s 仍出现在默认列表", hidden.CardID)
	}
	if _, found := findCard(after.Cards, kept.CardID); !found {
		t.Fatalf("未隐藏的卡 %s 从默认列表消失", kept.CardID)
	}

	withHidden := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards?include_hidden=true", nil))
	if withHidden.Count != 2 {
		t.Fatalf("include_hidden=true 卡数 = %d, 期望 2", withHidden.Count)
	}
	if card, found := findCard(withHidden.Cards, hidden.CardID); !found {
		t.Fatalf("include_hidden=true 仍缺隐藏卡 %s", hidden.CardID)
	} else if card.Status != StatusHidden {
		t.Fatalf("隐藏卡 status = %q, 期望 hidden", card.Status)
	}

	// 隐藏不等于删除：数据库里那张卡还在。
	if err := p.Hide("card-does-not-exist"); !errors.Is(err, ErrCardNotFound) {
		t.Fatalf("隐藏不存在的卡错误 = %v, 期望 ErrCardNotFound", err)
	}
}

// T-P2-04: unhide 后卡重新出现在 active 列表。
func TestPoolUnhideRestores(t *testing.T) {
	p, _ := newTestPool(t)
	api := &PoolAPI{Pool: p}

	card := likeViaAPI(t, api, "img-004", "task-4")
	if rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/hide", map[string]any{
		"card_id": card.CardID,
	}); rr.Code != http.StatusOK {
		t.Fatalf("hide 状态码 = %d, body=%s", rr.Code, rr.Body.String())
	}
	hiddenList := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	if hiddenList.Count != 0 {
		t.Fatalf("hide 后活跃卡 = %d, 期望 0", hiddenList.Count)
	}

	if rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/unhide", map[string]any{
		"card_id": card.CardID,
	}); rr.Code != http.StatusOK {
		t.Fatalf("unhide 状态码 = %d, body=%s", rr.Code, rr.Body.String())
	}

	restored := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	if restored.Count != 1 {
		t.Fatalf("unhide 后活跃卡 = %d, 期望 1", restored.Count)
	}
	got, found := findCard(restored.Cards, card.CardID)
	if !found {
		t.Fatalf("unhide 后卡 %s 未回到 active 列表", card.CardID)
	}
	if got.Status != StatusActive {
		t.Fatalf("unhide 后 status = %q, 期望 active", got.Status)
	}

	if err := p.Unhide("card-does-not-exist"); !errors.Is(err, ErrCardNotFound) {
		t.Fatalf("unhide 不存在的卡错误 = %v, 期望 ErrCardNotFound", err)
	}
}

// T-P2-05: 删除 DB 行 → POST /pool/recover → 卡恢复，liked_at 正确。
func TestPoolRecoveryFromSidecar(t *testing.T) {
	p, dir := newTestPool(t)
	likedAt := time.Date(2026, 12, 4, 5, 0, 0, 0, time.UTC)
	p.SetClock(func() time.Time { return likedAt })

	imageDir := filepath.Join(dir, "images")
	if err := os.MkdirAll(imageDir, 0o755); err != nil {
		t.Fatalf("建图片目录: %v", err)
	}
	p.SetImageResolver(func(imageID string) (string, error) {
		return filepath.Join(imageDir, imageID+".png"), nil
	})

	if err := p.Like("img-005", "task-5", ReviewerHuman); err != nil {
		t.Fatalf("like: %v", err)
	}
	cardID := CardIDForImage("img-005")
	if _, err := os.Stat(filepath.Join(imageDir, "img-005.png.zmf.json")); err != nil {
		t.Fatalf("恢复前 sidecar 缺失: %v", err)
	}

	// 模拟 SQLite 损坏：卡与权重行一起消失，只剩 sidecar。
	if _, err := p.sql.Exec(`DELETE FROM zmf_pool_weights`); err != nil {
		t.Fatalf("删除权重行: %v", err)
	}
	if _, err := p.sql.Exec(`DELETE FROM zmf_pool_cards`); err != nil {
		t.Fatalf("删除卡行: %v", err)
	}
	if cards, err := p.ListAll(); err != nil {
		t.Fatalf("ListAll: %v", err)
	} else if len(cards) != 0 {
		t.Fatalf("删除后卡池应为空, 实际 %d 张", len(cards))
	}

	api := &PoolAPI{Pool: p}
	rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/recover", map[string]any{
		"dir": imageDir,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("recover 状态码 = %d, 期望 200, body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Restored int `json:"restored"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析 recover 响应: %v", err)
	}
	if body.Restored != 1 {
		t.Fatalf("restored = %d, 期望 1, body=%s", body.Restored, rr.Body.String())
	}

	cards, err := p.ListActive()
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("恢复后活跃卡 = %d, 期望 1", len(cards))
	}
	if cards[0].CardID != cardID {
		t.Fatalf("恢复后 card_id = %q, 期望 %q", cards[0].CardID, cardID)
	}
	if !cards[0].LikedAt.Equal(likedAt) {
		t.Fatalf("恢复后 liked_at = %v, 期望 %v（取自 sidecar）", cards[0].LikedAt, likedAt)
	}
	if _, err := p.Weight(cardID); err != nil {
		t.Fatalf("恢复后权重行缺失: %v", err)
	}

	// 幂等：再扫一次不应重复插入。
	again := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/recover", map[string]any{"dir": imageDir})
	var againBody struct {
		Restored int `json:"restored"`
	}
	if err := json.Unmarshal(again.Body.Bytes(), &againBody); err != nil {
		t.Fatalf("解析二次 recover 响应: %v", err)
	}
	if againBody.Restored != 0 {
		t.Fatalf("二次 recover restored = %d, 期望 0", againBody.Restored)
	}
	if cards, err := p.ListAll(); err != nil {
		t.Fatalf("ListAll: %v", err)
	} else if len(cards) != 1 {
		t.Fatalf("二次 recover 后卡数 = %d, 期望 1", len(cards))
	}
}

// T-P2-06: pin 后 final_weight 高于 pin 前。
func TestPinIncreasesWeight(t *testing.T) {
	p, _ := newTestPool(t)
	api := &PoolAPI{Pool: p}

	card := likeViaAPI(t, api, "img-006", "task-6")
	before := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	beforeCard, found := findCard(before.Cards, card.CardID)
	if !found {
		t.Fatalf("pin 前列表缺卡 %s", card.CardID)
	}

	rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/pin", map[string]any{
		"card_id": card.CardID,
		"pinned":  true,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("pin 状态码 = %d, 期望 200, body=%s", rr.Code, rr.Body.String())
	}

	after := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	afterCard, found := findCard(after.Cards, card.CardID)
	if !found {
		t.Fatalf("pin 后列表缺卡 %s", card.CardID)
	}
	if !afterCard.Pinned {
		t.Fatalf("pin 后 pinned = false")
	}
	if !(afterCard.FinalWeight > beforeCard.FinalWeight) {
		t.Fatalf("pin 后 final_weight = %v, 未高于 pin 前 %v", afterCard.FinalWeight, beforeCard.FinalWeight)
	}
	if afterCard.FinalWeight != 1.5 {
		t.Fatalf("pin 后 final_weight = %v, 期望 1.5（1.0 + 0.5 钉住加成）", afterCard.FinalWeight)
	}

	// 取消钉住必须回到原值，证明变化来自 pinned 而不是别的副作用。
	if _, err := p.Pin(card.CardID, false); err != nil {
		t.Fatalf("取消钉住: %v", err)
	}
	weight, err := p.Weight(card.CardID)
	if err != nil {
		t.Fatalf("读权重: %v", err)
	}
	if weight.FinalWeight != beforeCard.FinalWeight {
		t.Fatalf("取消钉住后 final_weight = %v, 期望回到 %v", weight.FinalWeight, beforeCard.FinalWeight)
	}
}

// T-P2-07: active 卡少于 5 张 → 响应含 warning 字段。
func TestPoolLessThan5Warning(t *testing.T) {
	p, _ := newTestPool(t)
	api := &PoolAPI{Pool: p}

	likeViaAPI(t, api, "img-007a", "task-7")
	likeViaAPI(t, api, "img-007b", "task-7")

	thin := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	if thin.Count != 2 {
		t.Fatalf("卡数 = %d, 期望 2", thin.Count)
	}
	if strings.TrimSpace(thin.Warning) == "" {
		t.Fatalf("活跃卡 %d 张（<5）响应缺 warning", thin.Count)
	}

	// 字段必须在原始 JSON 里，而不是被 omitempty 吞掉。
	var raw map[string]json.RawMessage
	rr := doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil)
	if err := json.Unmarshal(rr.Body.Bytes(), &raw); err != nil {
		t.Fatalf("解析响应原文: %v", err)
	}
	if _, ok := raw["warning"]; !ok {
		t.Fatalf("响应 JSON 缺 warning 键: %s", rr.Body.String())
	}

	// 补到 5 张后 warning 必须消失，证明阈值不是恒真。
	likeViaAPI(t, api, "img-007c", "task-7")
	likeViaAPI(t, api, "img-007d", "task-7")
	likeViaAPI(t, api, "img-007e", "task-7")

	full := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	if full.Count != MinActiveCards {
		t.Fatalf("卡数 = %d, 期望 %d", full.Count, MinActiveCards)
	}
	if full.Warning != "" {
		t.Fatalf("活跃卡 %d 张时仍报 warning: %q", full.Count, full.Warning)
	}

	// 隐藏一张后又低于阈值，warning 应重新出现。
	if err := p.Hide(CardIDForImage("img-007a")); err != nil {
		t.Fatalf("hide: %v", err)
	}
	shrunk := decodeCards(t, doJSON(t, api.Handler(), http.MethodGet, "/api/zmf/pool/cards", nil))
	if shrunk.Count != MinActiveCards-1 || strings.TrimSpace(shrunk.Warning) == "" {
		t.Fatalf("隐藏后 count=%d warning=%q, 期望 count=4 且带 warning", shrunk.Count, shrunk.Warning)
	}
}

// T-P2-08: 新卡 base_weight = 1.0。
func TestWeightFormulaNewCard(t *testing.T) {
	p, _ := newTestPool(t)

	if err := p.Like("img-008", "task-8", ReviewerHuman); err != nil {
		t.Fatalf("like: %v", err)
	}
	cardID := CardIDForImage("img-008")

	weight, err := p.Weight(cardID)
	if err != nil {
		t.Fatalf("读权重: %v", err)
	}
	if weight.BaseWeight != 1.0 {
		t.Fatalf("新卡 base_weight = %v, 期望正好 1.0", weight.BaseWeight)
	}
	if weight.FinalWeight != 1.0 {
		t.Fatalf("新卡 final_weight = %v, 期望正好 1.0", weight.FinalWeight)
	}
	if weight.RatingScore != WeightDefaultRating {
		t.Fatalf("新卡 rating_score = %v, 期望 %v", weight.RatingScore, WeightDefaultRating)
	}

	// 直接查库，排除只在内存里算对的假象。
	var base, final float64
	if err := p.sql.QueryRow(
		`SELECT base_weight, final_weight FROM zmf_pool_weights WHERE card_id = ?`, cardID,
	).Scan(&base, &final); err != nil {
		t.Fatalf("查权重行: %v", err)
	}
	if base != 1.0 || final != 1.0 {
		t.Fatalf("库内 base/final = %v/%v, 期望 1.0/1.0", base, final)
	}

	// 公式本身必须对非零因子给出非 1.0，否则上面的 1.0 可能只是常量。
	if got := BaseWeight(3.0, 0, false); got != 1.0 {
		t.Fatalf("BaseWeight(3,0,false) = %v, 期望 1.0", got)
	}
	if got := BaseWeight(3.0, 4, true); got == 1.0 {
		t.Fatalf("BaseWeight(3,4,true) = %v, 不应等于 1.0", got)
	}
	if got := BaseWeight(3.0, 0, true); got != 1.5 {
		t.Fatalf("BaseWeight(3,0,true) = %v, 期望 1.5", got)
	}
	if got := BaseWeight(1.0, 0, false); got != WeightBaseMin {
		t.Fatalf("BaseWeight(1,0,false) = %v, 期望被钳到 %v", got, WeightBaseMin)
	}
	if got := BaseWeight(5.0, 20, true); got != WeightBaseMax {
		t.Fatalf("BaseWeight(5,20,true) = %v, 期望被钳到 %v", got, WeightBaseMax)
	}
}

// poolRowCount 直接数卡池行，证明一次被拒的 like 没有落库。
func poolRowCount(t *testing.T, p *Pool) int {
	t.Helper()
	cards, err := p.ListAll()
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	return len(cards)
}

// T-P8-06：body 缺 reviewer_type → 422 pool_not_human，卡池行数不变。
func TestPoolLikeMissingReviewerTypeReturns422(t *testing.T) {
	p, _ := newTestPool(t)
	api := &PoolAPI{Pool: p}

	rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/like", map[string]any{
		"image_id": "img-p8-missing",
		"task_id":  "task-p8",
	})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("缺 reviewer_type 状态码 = %d, 期望 422, body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误体: %v", err)
	}
	if body.Code != "pool_not_human" {
		t.Fatalf("code = %q, 期望 pool_not_human", body.Code)
	}
	if got := poolRowCount(t, p); got != 0 {
		t.Fatalf("被拒的 like 不应落库, 实际 %d 张", got)
	}
}

// T-P8-07：reviewer_type=ai → 422 pool_not_human，卡池行数不变。
func TestPoolLikeWrongReviewerTypeReturns422(t *testing.T) {
	p, _ := newTestPool(t)
	api := &PoolAPI{Pool: p}

	rr := doJSON(t, api.Handler(), http.MethodPost, "/api/zmf/pool/like", map[string]any{
		"image_id":      "img-p8-ai",
		"task_id":       "task-p8",
		"reviewer_type": "ai",
	})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reviewer_type=ai 状态码 = %d, 期望 422, body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误体: %v", err)
	}
	if body.Code != "pool_not_human" {
		t.Fatalf("code = %q, 期望 pool_not_human", body.Code)
	}
	if got := poolRowCount(t, p); got != 0 {
		t.Fatalf("被拒的 like 不应落库, 实际 %d 张", got)
	}
}

// T-P8-08：直接调包函数 pool.Like(..., "auto") → 返回错误且不写库。
func TestPoolLikeFuncRejectsNonHuman(t *testing.T) {
	p, _ := newTestPool(t)

	if err := p.Like("img-p8-auto", "task-p8", "auto"); !errors.Is(err, ErrNotHuman) {
		t.Fatalf("pool.Like(auto) 错误 = %v, 期望 ErrNotHuman", err)
	}
	if got := poolRowCount(t, p); got != 0 {
		t.Fatalf("包函数被拒后不应落库, 实际 %d 张", got)
	}
}
