package zmfseries

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
)

func TestCompareStyleIDsCopiesSourceAndCompilesOnlyRequestedStyles(t *testing.T) {
	source := map[string]any{"style_id": "source", "hero_subject": "subject", "seed": float64(7)}
	original, _ := json.Marshal(source)
	var seen []string
	results, err := CompareStyleIDs(source, []string{" a ", "b", "c", "d"}, func(input map[string]any) (spec.Result, error) {
		id, _ := input["style_id"].(string)
		seen = append(seen, id)
		input["hero_subject"] = "compiler-copy-mutation"
		return spec.Result{Spec: map[string]any{"style_id": id, "hero_subject": "compiled"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, []string{"a", "b", "c", "d"}) || len(results) != 4 {
		t.Fatalf("unexpected compilation calls: %v / %d", seen, len(results))
	}
	after, _ := json.Marshal(source)
	if string(after) != string(original) {
		t.Fatalf("source mutated: %s != %s", after, original)
	}
}

func TestCompareStyleIDsRejectsInvalidSelections(t *testing.T) {
	compiler := func(input map[string]any) (spec.Result, error) { return spec.Result{Spec: input}, nil }
	for _, ids := range [][]string{nil, {"a"}, {"a", "b", "c", "d", "e"}, {"a", " a "}, {"a", ""}} {
		if _, err := CompareStyleIDs(map[string]any{}, ids, compiler); err == nil {
			t.Fatalf("accepted invalid selection %v", ids)
		}
	}
}

func TestTimelineSortsRunsChronologically(t *testing.T) {
	runs := []TimelineRun{{CreatedAt: "2026-02-01", TaskID: "b", Pass: "2"}, {CreatedAt: "2026-01-01", TaskID: "z", Pass: "1"}, {CreatedAt: "2026-02-01", TaskID: "a", Pass: "2"}, {CreatedAt: "2026-02-01", TaskID: "a", Pass: "1"}}
	got := Timeline(runs)
	want := []string{"z", "a:1", "a:2", "b"}
	for i, run := range got {
		key := run.TaskID
		if run.TaskID == "a" {
			key += ":" + run.Pass
		}
		if key != want[i] {
			t.Fatalf("timeline order = %+v", got)
		}
	}
}
