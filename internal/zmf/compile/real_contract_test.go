package compile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

type realContract struct {
	HubSHA256         string         `json:"hub_sha256"`
	RawSourceDataHash string         `json:"raw_source_data_hash"`
	SourceDataHash    string         `json:"source_data_hash"`
	PoolRevision      string         `json:"pool_revision"`
	ModelProfileHash  string         `json:"model_profile_hash"`
	Counts            map[string]int `json:"counts"`
}

func TestRealCatalogContract(t *testing.T) {
	sourceRoot := os.Getenv("ZMF_SOURCE_REPO")
	if sourceRoot == "" {
		t.Skip("set ZMF_SOURCE_REPO for the read-only production catalog check")
	}
	raw, err := os.ReadFile("testdata/real_contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract realContract
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatal(err)
	}
	hubPath := filepath.Join(sourceRoot, "handraw-skill", "gallery", "zmf-data.js")
	hubRaw, err := os.ReadFile(hubPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog.HashBytes(hubRaw); got != contract.HubSHA256 {
		t.Fatalf("formal hub changed: sha256=%s want=%s", got, contract.HubSHA256)
	}
	hub, err := catalog.ParseJS(hubRaw)
	if err != nil {
		t.Fatal(err)
	}
	sourceHash, err := hub.SourceDataHash()
	if err != nil {
		t.Fatal(err)
	}
	if sourceHash != contract.RawSourceDataHash {
		t.Fatalf("raw source hash=%s want=%s", sourceHash, contract.RawSourceDataHash)
	}
	profilePath := filepath.Join(sourceRoot, "evidence", "real-samples-20261128", "model_profile_v2.json")
	profileRaw, err := os.ReadFile(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	modelHash, err := catalog.ModelProfileHash(profileRaw)
	if err != nil {
		t.Fatal(err)
	}
	if modelHash != contract.ModelProfileHash {
		t.Fatalf("model profile hash=%s want=%s", modelHash, contract.ModelProfileHash)
	}
}
