package profile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// TemplateVariableFields lists the only inputs that are allowed to vary between
// two submissions of the same workflow. Every listed field is replaced with a
// fixed placeholder before hashing, so seed/prompt/prefix/reference changes do
// not change the template identity. Steps, CFG, sampler, scheduler and model
// references are intentionally NOT replaced.
var TemplateVariableFields = []struct {
	Node     string
	Field    string
	Optional bool
}{
	{"76", "value", false}, // positive prompt
	{"26", "text", false},  // negative prompt
	{"16", "seed", false},  // KSampler seed
	{"276", "noise_seed", false},
	{"437", "filename_prefix", false},
	{"407", "filename_prefix", false},
	{"419", "image", true}, // reference image filename; absent in reference-free workflows
}

const templatePlaceholder = "<VAR>"

// NormalizeTemplate replaces the variable inputs with a fixed placeholder,
// sorts nodes and object keys, and emits compact JSON with LF newlines.
func NormalizeTemplate(raw []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var graph map[string]any
	if err := decoder.Decode(&graph); err != nil {
		return nil, fmt.Errorf("parse workflow template: %w", err)
	}
	if err := decoder.Decode(new(any)); err == nil {
		return nil, fmt.Errorf("workflow template contains trailing content")
	}
	for _, target := range TemplateVariableFields {
		node, ok := graph[target.Node].(map[string]any)
		if !ok {
			if target.Optional {
				continue
			}
			return nil, fmt.Errorf("workflow template is missing node %s", target.Node)
		}
		inputs, ok := node["inputs"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("workflow node %s is missing inputs", target.Node)
		}
		if _, exists := inputs[target.Field]; !exists {
			if target.Optional {
				continue
			}
			return nil, fmt.Errorf("workflow node %s is missing field %s", target.Node, target.Field)
		}
		inputs[target.Field] = templatePlaceholder
	}
	ordered := orderedGraph(graph)
	encoded, err := json.Marshal(ordered)
	if err != nil {
		return nil, err
	}
	return bytes.ReplaceAll(encoded, []byte("\r\n"), []byte("\n")), nil
}

// TemplateSHA256 returns the SHA-256 of the normalized workflow template.
func TemplateSHA256(raw []byte) (string, error) {
	normalized, err := NormalizeTemplate(raw)
	if err != nil {
		return "", err
	}
	return hashBytes(normalized), nil
}

// orderedGraph rebuilds the graph with node ids in ascending numeric order and
// each node's keys emitted in sorted order by the JSON encoder.
func orderedGraph(graph map[string]any) map[string]any {
	ids := make([]string, 0, len(graph))
	for id := range graph {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return lessNodeID(ids[i], ids[j]) })
	out := make(map[string]any, len(graph))
	for _, id := range ids {
		out[id] = graph[id]
	}
	return out
}

func lessNodeID(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

func hashBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
