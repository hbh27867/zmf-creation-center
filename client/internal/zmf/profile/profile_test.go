package profile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

type graphNode struct {
	ClassType string         `json:"class_type"`
	Inputs    map[string]any `json:"inputs"`
}

func TestDefaultMJ45V2Profile(t *testing.T) {
	p, b, raw, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if !p.Default || p.ID != DefaultID {
		t.Fatalf("profile=%+v", p)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != p.Source.APISHA256 {
		t.Fatalf("workflow sha256=%s want=%s", got, p.Source.APISHA256)
	}
	var graph map[string]graphNode
	if err := json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}
	if len(graph) != 43 {
		t.Fatalf("nodes=%d want=43", len(graph))
	}
	for id, n := range graph {
		for _, virtual := range []string{"easy getnode", "easy setnode", "fast groups muter", "markdownnote", "label (rgthree)"} {
			if strings.Contains(strings.ToLower(n.ClassType), virtual) {
				t.Fatalf("node %s retains virtual class %s", id, n.ClassType)
			}
		}
	}
	if got := graph["76"].ClassType; got != "PrimitiveStringMultiline" {
		t.Fatalf("node 76 class=%s", got)
	}
	if _, ok := graph["76"].Inputs["value"].(string); !ok {
		t.Fatalf("node 76 value=%T", graph["76"].Inputs["value"])
	}
	if got := graph["25"].Inputs["text"]; !reflect.DeepEqual(got, []any{"76", float64(0)}) {
		t.Fatalf("node 25 text=%#v", got)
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
	for _, target := range append([]Target{b.Positive, b.Negative}, b.Seeds...) {
		node, ok := graph[target.Node]
		if !ok {
			t.Fatalf("missing node %s", target.Node)
		}
		if _, ok := node.Inputs[target.Field]; !ok {
			t.Fatalf("missing field %s.%s", target.Node, target.Field)
		}
	}
}
