package server

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/yang0/handraw-client/internal/zmf/catalog"
	"github.com/yang0/handraw-client/internal/zmf/spec"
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
