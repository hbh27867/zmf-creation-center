package profile

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"testing"
)

func TestDefaultMJ45V2Profile(t *testing.T) {
	p, b, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if !p.Default || p.ID != DefaultID {
		t.Fatalf("profile=%+v", p)
	}
	if p.Workflow != "default-mj45-v2.api.json" {
		t.Fatalf("workflow=%s", p.Workflow)
	}
	if len(p.Source.APISHA256) != 64 {
		t.Fatalf("apiSha256=%s", p.Source.APISHA256)
	}
	if b.Positive != (Target{Node: "76", Field: "value"}) {
		t.Fatalf("positive=%+v", b.Positive)
	}
	if b.Negative != (Target{Node: "26", Field: "text"}) {
		t.Fatalf("negative=%+v", b.Negative)
	}
	wantSeeds := []Target{{Node: "16", Field: "seed", Pass: "moss_base"}, {Node: "276", Field: "noise_seed", Pass: "krea2_refine"}}
	if !reflect.DeepEqual(b.Seeds, wantSeeds) {
		t.Fatalf("seeds=%+v", b.Seeds)
	}
	if b.Size != nil {
		t.Fatalf("size=%+v want nil", b.Size)
	}
	wantOutputs := []OutputLabel{{Node: "437", Pass: "moss_base"}, {Node: "407", Pass: "krea2_refine"}}
	if !reflect.DeepEqual(b.Outputs, wantOutputs) {
		t.Fatalf("outputs=%+v", b.Outputs)
	}
	if b.NativePixels != 1050624 {
		t.Fatalf("nativePixels=%d", b.NativePixels)
	}
	wantPrefixes := []Target{{Node: "437", Field: "filename_prefix", Optional: true}, {Node: "407", Field: "filename_prefix", Optional: true}}
	if !reflect.DeepEqual(b.FilenamePrefix, wantPrefixes) {
		t.Fatalf("filenamePrefix=%+v", b.FilenamePrefix)
	}
}

func TestDefaultEmbedsVerifiedWorkflow(t *testing.T) {
	raw, err := DefaultWorkflow()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	p, _, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(sum[:]); got != p.Source.APISHA256 {
		t.Fatalf("workflow sha256=%s want %s", got, p.Source.APISHA256)
	}
}
