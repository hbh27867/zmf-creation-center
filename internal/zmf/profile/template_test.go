package profile

import (
	"bytes"
	"encoding/json"
	"testing"
)

func mutateTemplate(t *testing.T, raw []byte, mutate func(map[string]any)) []byte {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var graph map[string]any
	if err := decoder.Decode(&graph); err != nil {
		t.Fatal(err)
	}
	mutate(graph)
	out, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func nodeInputs(t *testing.T, graph map[string]any, node string) map[string]any {
	t.Helper()
	n, ok := graph[node].(map[string]any)
	if !ok {
		t.Fatalf("missing node %s", node)
	}
	inputs, ok := n["inputs"].(map[string]any)
	if !ok {
		t.Fatalf("missing inputs for node %s", node)
	}
	return inputs
}

func TestWorkflowTemplateHashIgnoresVariableInputs(t *testing.T) {
	raw, err := DefaultWorkflow()
	if err != nil {
		t.Fatal(err)
	}
	base, err := TemplateSHA256(raw)
	if err != nil {
		t.Fatal(err)
	}
	variableOnly := mutateTemplate(t, raw, func(graph map[string]any) {
		nodeInputs(t, graph, "16")["seed"] = json.Number("123456789")
		nodeInputs(t, graph, "276")["noise_seed"] = json.Number("987654321")
		nodeInputs(t, graph, "76")["value"] = "完全不同的正向提示词"
		nodeInputs(t, graph, "26")["text"] = "different negative prompt"
		nodeInputs(t, graph, "419")["image"] = "another-reference.png"
		nodeInputs(t, graph, "437")["filename_prefix"] = "OTHER_PREFIX"
		nodeInputs(t, graph, "407")["filename_prefix"] = "OTHER_PREFIX_2"
	})
	changed, err := TemplateSHA256(variableOnly)
	if err != nil {
		t.Fatal(err)
	}
	if changed != base {
		t.Fatalf("seed/prompt/prefix/reference must not change template hash: %s != %s", changed, base)
	}
	stepsOnly := mutateTemplate(t, raw, func(graph map[string]any) {
		nodeInputs(t, graph, "16")["steps"] = json.Number("999")
	})
	stepsHash, err := TemplateSHA256(stepsOnly)
	if err != nil {
		t.Fatal(err)
	}
	if stepsHash == base {
		t.Fatal("changing steps must change the template hash")
	}
}