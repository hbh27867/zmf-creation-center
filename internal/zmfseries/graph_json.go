package zmfseries

import (
	"encoding/json"
	"strings"
)

func jsonMarshalGraph(graph NodeGraph) ([]byte, error) { return json.Marshal(graph) }

// UnmarshalJSON checks the original payload before typed decoding can discard
// unknown top-level keys. This prevents a smuggled text/prompt field from being
// silently dropped and then persisted as a "validated" graph.
func (g *NodeGraph) UnmarshalJSON(data []byte) error {
	if forbidden, key := findFreeTextKey(data); forbidden {
		return CompareReject(422, "free_text_forbidden", "graph_json", "graph_json 禁止自由文本字段 "+key)
	}
	type plainGraph NodeGraph
	var decoded plainGraph
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*g = NodeGraph(decoded)
	return nil
}

// isFreeTextKey matches snake_case, camelCase and bare forms of text/prompt.
// No whitelisted graph key contains either word, so the substring test cannot
// reject a legitimate field.
func isFreeTextKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	return strings.Contains(lower, "text") || strings.Contains(lower, "prompt")
}

// findFreeTextKey rejects keys, not values: a note value cannot be smuggled into
// graph_json by nesting it inside params or an unknown extension object.
func findFreeTextKey(raw []byte) (bool, string) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return false, ""
	}
	return freeTextKey(value, "graph_json")
}

func freeTextKey(value any, path string) (bool, string) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if isFreeTextKey(key) {
				return true, path + "." + key
			}
			if found, field := freeTextKey(child, path+"."+key); found {
				return true, field
			}
		}
	case []any:
		for _, child := range typed {
			if found, field := freeTextKey(child, path); found {
				return true, field
			}
		}
	}
	return false, ""
}
