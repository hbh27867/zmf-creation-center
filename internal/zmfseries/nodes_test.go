package zmfseries

import (
	"encoding/json"
	"strings"
	"testing"
)

func validNodeGraph() NodeGraph {
	return NodeGraph{
		Nodes: []GraphNode{
			{ID: "r", Type: NodeRecipe, Params: map[string]any{"series_id": "series"}},
			{ID: "q", Type: NodeQuota, Params: map[string]any{"quota": 2}},
			{ID: "c", Type: NodeCompile, Params: map[string]any{"spec_ids": []any{"s1", "s2"}}},
			{ID: "n", Type: NodeNightrun, Params: map[string]any{"series_id": "series"}},
		},
		Edges: []GraphEdge{{From: "r", To: "q", Type: "flow"}, {From: "q", To: "c", Type: "flow"}, {From: "c", To: "n", Type: "flow"}},
	}
}

func TestValidateGraphRejectsFreeTextAtAnyDepth(t *testing.T) {
	payloads := []string{
		`{"nodes":[],"text":"free"}`,
		`{"nodes":[],"prompt":"free"}`,
		`{"nodes":[],"nested":{"meta_text":"free"}}`,
		`{"nodes":[{"id":"q","type":"quota","params":{"quota":1,"notes":[{"prompt":"free"}]}}],"edges":[]}`,
		`{"nodes":[],"freeText":"free"}`,
		`{"nodes":[],"nested":[{"promptText":"free"}]}`,
	}
	for _, payload := range payloads {
		var graph NodeGraph
		if err := json.Unmarshal([]byte(payload), &graph); err == nil {
			t.Fatalf("free text accepted: %s", payload)
		}
	}
	// Whitelisted keys never contain the words, so nothing legitimate is caught.
	for _, key := range []string{"nodes", "edges", "params", "spec_ids", "subject_ids", "series_id", "quota", "from", "to", "flow"} {
		if isFreeTextKey(key) {
			t.Fatalf("legitimate key %q treated as free text", key)
		}
	}
}

func TestValidateGraphRejectsInvalidNodesEdgesAndCycles(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*NodeGraph)
	}{
		{"type", func(g *NodeGraph) { g.Nodes[0].Type = "free_canvas" }},
		{"parameter", func(g *NodeGraph) { g.Nodes[0].Params = map[string]any{"prompt": "bad"} }},
		{"same type", func(g *NodeGraph) { g.Edges = []GraphEdge{{From: "r", To: "r", Type: "flow"}} }},
		{"reverse", func(g *NodeGraph) { g.Edges = []GraphEdge{{From: "n", To: "r", Type: "flow"}} }},
		{"edge kind", func(g *NodeGraph) { g.Edges[0].Type = "prompt" }},
		{"cycle", func(g *NodeGraph) { g.Edges = append(g.Edges, GraphEdge{From: "n", To: "r", Type: "flow"}) }},
		{"duplicate edge", func(g *NodeGraph) { g.Edges = append(g.Edges, GraphEdge{From: "q", To: "c", Type: "flow"}) }},
		{"overlong id", func(g *NodeGraph) { g.Nodes[0].Params = map[string]any{"series_id": strings.Repeat("长", 81)} }},
		{"sentence as subject", func(g *NodeGraph) {
			g.Nodes[0].Params = map[string]any{"subject_ids": []any{strings.Repeat("雪", 81)}}
			g.Nodes[0].Type = NodeRotation
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			graph := validNodeGraph()
			tc.mutate(&graph)
			if err := ValidateGraph(graph); err == nil {
				t.Fatal("invalid graph accepted")
			}
		})
	}
}

func TestPreviewGraphCountsSpecsAndSemanticDuplicates(t *testing.T) {
	graph := validNodeGraph()
	specs := []map[string]any{
		{"hero_subject": "a", "hero_action": "walk", "hero_relation": "none", "visual_hook": "hook", "layout_id": "l", "seed": float64(1)},
		{"hero_subject": "a", "hero_action": "walk", "hero_relation": "none", "visual_hook": "hook", "layout_id": "l", "seed": float64(1)},
		{"hero_subject": "b", "hero_action": "walk", "hero_relation": "none", "visual_hook": "hook", "layout_id": "l", "seed": float64(1)},
	}
	preview, err := PreviewGraph(graph, specs)
	if err != nil {
		t.Fatal(err)
	}
	if preview.SpecCount != 3 || preview.UniqueCount != 2 || preview.DuplicateCount != 1 || preview.Quota != 2 || preview.OutputCount != 6 || preview.UniqueOutputs != 4 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if len(preview.Edges) != 3 || preview.Edges[0].SpecCount != 1 || preview.Edges[2].SpecCount != 3 || preview.Edges[2].UniqueCount != 2 {
		t.Fatalf("unexpected edge preview: %+v", preview.Edges)
	}
	if hasWarning(preview.Warnings, "2 个 spec_id") == false {
		t.Fatalf("spec_ids/specs mismatch not reported: %v", preview.Warnings)
	}
}

func TestPreviewGraphReportsWhatEachEdgeCarries(t *testing.T) {
	graph := NodeGraph{
		Nodes: []GraphNode{
			{ID: "r", Type: NodeRecipe, Params: map[string]any{"series_id": "s"}},
			{ID: "rot", Type: NodeRotation, Params: map[string]any{"subject_ids": []any{"hero", "peer", "hero"}}},
			{ID: "q", Type: NodeQuota, Params: map[string]any{"quota": 3}},
			{ID: "c", Type: NodeCompile, Params: map[string]any{"spec_ids": []any{"s1", "s2", "s3"}}},
			{ID: "n", Type: NodeNightrun, Params: map[string]any{"series_id": "s"}},
		},
		Edges: []GraphEdge{{From: "r", To: "rot", Type: "flow"}, {From: "rot", To: "q", Type: "flow"}, {From: "q", To: "c", Type: "flow"}, {From: "c", To: "n", Type: "flow"}},
	}
	specs := []map[string]any{
		{"hero_subject": "a", "hero_action": "walk", "visual_hook": "hook", "layout_id": "l", "seed": float64(1)},
		{"hero_subject": "a", "hero_action": "walk", "visual_hook": "hook", "layout_id": "l", "seed": float64(1)},
		{"hero_subject": "b", "hero_action": "walk", "visual_hook": "hook", "layout_id": "l", "seed": float64(1)},
	}
	preview, err := PreviewGraph(graph, specs)
	if err != nil {
		t.Fatal(err)
	}
	if preview.SpecCount != 3 || preview.UniqueCount != 2 || preview.Quota != 3 || preview.OutputCount != 9 || preview.UniqueOutputs != 6 {
		t.Fatalf("totals: %+v", preview)
	}
	// Before the compile node the numbers are structured estimates (rotation
	// de-duplicates subjects); from the compile node on they are real Specs.
	want := []GraphEdgePreview{
		{From: "r", To: "rot", SpecCount: 1, UniqueCount: 1, OutputCount: 1, Materialized: false},
		{From: "rot", To: "q", SpecCount: 2, UniqueCount: 2, OutputCount: 2, Materialized: false},
		{From: "q", To: "c", SpecCount: 2, UniqueCount: 2, OutputCount: 6, Materialized: false},
		{From: "c", To: "n", SpecCount: 3, UniqueCount: 2, OutputCount: 9, Materialized: true},
	}
	if len(preview.Edges) != len(want) {
		t.Fatalf("edges = %+v", preview.Edges)
	}
	for i := range want {
		if preview.Edges[i] != want[i] {
			t.Fatalf("edge %d = %+v, want %+v", i, preview.Edges[i], want[i])
		}
	}
	if hasWarning(preview.Warnings, "上游预计 6 条 Spec") == false {
		t.Fatalf("upstream/actual mismatch not reported: %v", preview.Warnings)
	}
}

func TestPreviewGraphWithoutSpecsCountsStructuredEstimates(t *testing.T) {
	graph := validNodeGraph()
	preview, err := PreviewGraph(graph, nil)
	if err != nil {
		t.Fatal(err)
	}
	// No Specs submitted: the compile node falls back to its references and the
	// result is explicitly an estimate, never presented as materialized.
	if preview.SpecCount != 0 || preview.UniqueCount != 0 || preview.Quota != 2 {
		t.Fatalf("totals: %+v", preview)
	}
	if preview.Edges[2].SpecCount != 2 || preview.Edges[2].OutputCount != 4 || preview.Edges[2].Materialized {
		t.Fatalf("compile edge = %+v", preview.Edges[2])
	}
}

func TestPreviewGraphMultipliesChainedQuotas(t *testing.T) {
	// Whitelist order is recipe → rotation → quota → compile → nightrun, so a
	// second quota node can only chain after the first one.
	graph := NodeGraph{
		Nodes: []GraphNode{
			{ID: "r", Type: NodeRecipe, Params: map[string]any{"series_id": "s"}},
			{ID: "rot", Type: NodeRotation, Params: map[string]any{"subject_ids": []any{"a", "b"}}},
			{ID: "q1", Type: NodeQuota, Params: map[string]any{"quota": 2}},
			{ID: "q2", Type: NodeQuota, Params: map[string]any{"quota": 3}},
			{ID: "c", Type: NodeCompile, Params: map[string]any{"spec_ids": []any{}}},
			{ID: "n", Type: NodeNightrun, Params: map[string]any{"series_id": "s"}},
		},
		Edges: []GraphEdge{{From: "r", To: "rot", Type: "flow"}, {From: "rot", To: "q1", Type: "flow"}, {From: "q1", To: "q2", Type: "flow"}, {From: "q2", To: "c", Type: "flow"}, {From: "c", To: "n", Type: "flow"}},
	}
	specs := []map[string]any{{"hero_subject": "a", "hero_action": "walk", "visual_hook": "h", "layout_id": "l", "seed": float64(1)}}
	preview, err := PreviewGraph(graph, specs)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Quota != 6 || preview.OutputCount != 6 || preview.UniqueOutputs != 6 {
		t.Fatalf("chained quotas: %+v", preview)
	}
	// A quota node's outgoing edge shows what enters it and what leaves it:
	// rot→q1 carries 2; q1→q2 carries 2 in / 4 out; q2→c carries 4 in / 12 out;
	// c→n carries the 1 real Spec × 6.
	if preview.Edges[1].OutputCount != 2 || preview.Edges[2].SpecCount != 2 || preview.Edges[2].OutputCount != 4 || preview.Edges[3].SpecCount != 4 || preview.Edges[3].OutputCount != 12 || preview.Edges[4].OutputCount != 6 || !preview.Edges[4].Materialized {
		t.Fatalf("edges: %+v", preview.Edges)
	}
	// A quota node may not feed a rotation node backwards.
	backwards := graph
	backwards.Edges = []GraphEdge{{From: "r", To: "q1", Type: "flow"}, {From: "q1", To: "rot", Type: "flow"}}
	if err := ValidateGraph(backwards); err == nil {
		t.Fatal("quota → rotation edge accepted")
	}
}

func hasWarning(warnings []string, needle string) bool {
	for _, warning := range warnings {
		if strings.Contains(warning, needle) {
			return true
		}
	}
	return false
}
