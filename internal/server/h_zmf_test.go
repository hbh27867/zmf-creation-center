package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow"
)

type zmfGoldenFixture struct {
	Hub     map[string]any `json:"hub"`
	Profile map[string]any `json:"profile"`
	Cases   []struct {
		Name  string         `json:"name"`
		Input map[string]any `json:"input"`
	} `json:"compile_cases"`
}

func loadZMFFixture(t *testing.T) (zmfGoldenFixture, string) {
	t.Helper()
	raw, err := os.ReadFile("../zmf/compile/testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture zmfGoldenFixture
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	profileRaw, err := json.Marshal(fixture.Profile)
	if err != nil {
		t.Fatal(err)
	}
	modelHash, err := catalog.ModelProfileHash(profileRaw)
	if err != nil {
		t.Fatal(err)
	}
	hub, err := catalog.New(fixture.Hub)
	if err != nil {
		t.Fatal(err)
	}
	active, err := hub.Active(nil)
	if err != nil {
		t.Fatal(err)
	}
	sourceHash, err := active.SourceDataHash()
	if err != nil {
		t.Fatal(err)
	}
	fixture.Cases[0].Input["pool_revision"] = active.String("POOL_REVISION")
	fixture.Cases[0].Input["source_data_hash"] = sourceHash
	fixture.Cases[0].Input["hero_appearance"] = "月白襦裙，手持白玉盏。" + strings.Repeat("月白襦裙以银线绣出疏落云纹，袖缘缀着细密珍珠，腰间玉带垂落一枚青玉环。", 3)
	return fixture, modelHash
}

func TestZMFCompileAPI(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	cancel()
	fixture, modelHash := loadZMFFixture(t)
	body := zmfCompileRequest{Spec: fixture.Cases[0].Input, Catalog: fixture.Hub, ModelProfileHash: modelHash}
	rr := doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/compile", body)
	if rr.Code != 200 {
		t.Fatalf("compile: %d %s", rr.Code, rr.Body.String())
	}
	var result spec.Result
	if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.CompilerVersion != "ZMF-WPS-2.0.1" || result.Prompt == "" || result.NegativePrompt == "" {
		t.Fatalf("result=%+v", result)
	}

	bad := body
	bad.Spec = map[string]any{"theme_id": "缺字段"}
	rr = doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/compile", bad)
	if rr.Code != 400 {
		t.Fatalf("invalid compile: %d %s", rr.Code, rr.Body.String())
	}
}

func TestZMFTaskAPIRequiresExplicitGenerationAndLoopback(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	cancel()
	fixture, modelHash := loadZMFFixture(t)
	body := zmfTaskRequest{
		zmfCompileRequest: zmfCompileRequest{Spec: fixture.Cases[0].Input, Catalog: fixture.Hub, ModelProfileHash: modelHash},
		Generate:          true,
		ComfyURL:          "http://example.com:8188",
	}
	rr := doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/tasks", body)
	if rr.Code != 400 {
		t.Fatalf("remote comfy accepted: %d %s", rr.Code, rr.Body.String())
	}
	body.Generate = false
	body.ComfyURL = "http://127.0.0.1:8188"
	rr = doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/tasks", body)
	if rr.Code != 409 {
		t.Fatalf("implicit generation accepted: %d %s", rr.Code, rr.Body.String())
	}
}

func TestZMFTaskAPIDeduplicatesAndStoresGroupVerdict(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	cancel()
	srv.Site = nil
	srv.Jobs.Site = nil
	installTestWorkflow(t, srv)
	fixture, modelHash := loadZMFFixture(t)
	body := zmfTaskRequest{
		zmfCompileRequest: zmfCompileRequest{Spec: fixture.Cases[0].Input, Catalog: fixture.Hub, ModelProfileHash: modelHash},
		Seed:              42,
		Generate:          true,
		ComfyURL:          "http://127.0.0.1:8188",
	}
	rr := doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/tasks", body)
	if rr.Code != 200 {
		t.Fatalf("create: %d %s", rr.Code, rr.Body.String())
	}
	var created struct {
		TaskID string `json:"taskId"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil || created.TaskID == "" {
		t.Fatalf("created=%s err=%v", rr.Body.String(), err)
	}
	rr = doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/tasks", body)
	if rr.Code != 409 {
		t.Fatalf("duplicate: %d %s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/tasks/"+created.TaskID+"/verdict", zmfVerdictRequest{Verdict: "rejected"})
	if rr.Code != 400 {
		t.Fatalf("reasonless rejection: %d %s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/tasks/"+created.TaskID+"/verdict", zmfVerdictRequest{Verdict: "alternate"})
	if rr.Code != 200 {
		t.Fatalf("verdict: %d %s", rr.Code, rr.Body.String())
	}
	stored, err := srv.DB.GetZMFSpec(created.TaskID)
	if err != nil || stored.Verdict != "backup" || stored.AutoPass {
		t.Fatalf("stored=%+v err=%v", stored, err)
	}
}

func testWorkflowJSON(t *testing.T) []byte {
	t.Helper()
	node := func(class string, inputs map[string]any) map[string]any {
		return map[string]any{"class_type": class, "inputs": inputs}
	}
	raw, err := json.Marshal(map[string]any{
		"76":  node("PrimitiveStringMultiline", map[string]any{"value": "old"}),
		"26":  node("PrimitiveString", map[string]any{"text": "old"}),
		"16":  node("KSampler", map[string]any{"seed": 0}),
		"276": node("KSamplerAdvanced", map[string]any{"noise_seed": 0}),
		"437": node("SaveImage", map[string]any{"filename_prefix": "old"}),
		"407": node("SaveImage", map[string]any{"filename_prefix": "old"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func installTestWorkflow(t *testing.T, srv *Server) {
	t.Helper()
	store, err := workflow.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw := testWorkflowJSON(t)
	sum := sha256.Sum256(raw)
	store.Profile.Source.APISHA256 = hex.EncodeToString(sum[:])
	if _, err := store.Import(raw); err != nil {
		t.Fatal(err)
	}
	srv.workflowStore = store
	srv.Jobs.Workflows = store
}

func uploadWorkflow(t *testing.T, srv *Server, raw []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "workflow.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:8787/api/zmf/workflow/import", &body)
	req.Header.Set("X-Handraw-Token", srv.Token)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	return rr
}

func TestZMFMissingWorkflowDoesNotCreateTaskOrEvidence(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	cancel()
	custom, err := workflow.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	custom.Profile.ID = "missing-custom-workflow"
	srv.workflowStore = custom
	srv.Jobs.Workflows = custom
	fixture, modelHash := loadZMFFixture(t)
	body := zmfTaskRequest{
		zmfCompileRequest: zmfCompileRequest{Spec: fixture.Cases[0].Input, Catalog: fixture.Hub, ModelProfileHash: modelHash},
		Generate:          true, ComfyURL: "http://127.0.0.1:8188",
	}
	rr := doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/tasks", body)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "E_WORKFLOW_MISSING") {
		t.Fatalf("missing workflow: %d %s", rr.Code, rr.Body.String())
	}
	runs, total, err := srv.DB.ListRuns(store.RunQuery{Mode: "zmf", Limit: 10})
	if err != nil || total != 0 || len(runs) != 0 {
		t.Fatalf("runs=%d total=%d err=%v", len(runs), total, err)
	}
}

func TestZMFWorkflowImportValidatesBeforeWriting(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	cancel()
	rr := doReq(t, srv.Handler(), srv.Token, "GET", "/api/zmf/workflow", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rr.Code, rr.Body.String())
	}
	var status struct {
		Workflow workflow.State `json:"workflow"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	state := status.Workflow
	if !state.Ready || state.SHA256 != "92a233d9b91b6b5a4f22b53b9644d2658b7bccdf276e8506e567ec8d118009d3" {
		t.Fatalf("default workflow was not released correctly: %+v", state)
	}
	released, err := os.ReadFile(state.Path)
	if err != nil {
		t.Fatal(err)
	}
	releasedSum := sha256.Sum256(released)
	if hex.EncodeToString(releasedSum[:]) != state.SHA256 {
		t.Fatal("released workflow hash mismatch")
	}
	rr = uploadWorkflow(t, srv, []byte(`{"76":`))
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "E_WORKFLOW_INVALID_JSON") {
		t.Fatalf("invalid json: %d %s", rr.Code, rr.Body.String())
	}
	rr = uploadWorkflow(t, srv, testWorkflowJSON(t))
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "E_WORKFLOW_HASH_MISMATCH") {
		t.Fatalf("hash mismatch: %d %s", rr.Code, rr.Body.String())
	}
	if _, err := os.Stat(state.Path); err != nil {
		t.Fatal("failed import changed the released workflow")
	}
	after, err := os.ReadFile(state.Path)
	if err != nil || !bytes.Equal(after, released) {
		t.Fatal("failed import modified the released workflow")
	}
	custom, err := workflow.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw := testWorkflowJSON(t)
	sum := sha256.Sum256(raw)
	custom.Profile.Source.APISHA256 = hex.EncodeToString(sum[:])
	srv.workflowStore = custom
	srv.Jobs.Workflows = custom
	rr = uploadWorkflow(t, srv, raw)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"ready":true`) {
		t.Fatalf("valid import: %d %s", rr.Code, rr.Body.String())
	}
}

func TestZMFCatalogCannotCancelFormalExclusions(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	cancel()
	fixture, modelHash := loadZMFFixture(t)
	fixture.Hub["EXCLUDED_SOURCES"] = []any{"BV1TEST00001/s00"}
	rr := doReq(t, srv.Handler(), srv.Token, "POST", "/api/zmf/compile", zmfCompileRequest{
		Spec: fixture.Cases[0].Input, Catalog: fixture.Hub, ModelProfileHash: modelHash,
	})
	if rr.Code != 400 {
		t.Fatalf("formal exclusion bypassed: %d %s", rr.Code, rr.Body.String())
	}
}
