package zmfseries

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestAnnotationReasonsContainSixteenCategories(t *testing.T) {
	reasons := AnnotationReasons()
	if len(reasons) != 16 || reasons[15] != PlatformSafetyReason {
		t.Fatalf("unexpected reasons: %v", reasons)
	}
	for _, reason := range reasons {
		if _, err := ValidateAnnotations([]Annotation{{ID: "point", X: 0.5, Y: 0.25, Reason: reason}}); err != nil {
			t.Fatalf("valid reason %q rejected: %v", reason, err)
		}
	}
}

func TestValidateAnnotationsRejectsInvalidPoints(t *testing.T) {
	base := Annotation{ID: "point", X: 0.5, Y: 0.25, Reason: AnnotationReasons()[0]}
	cases := []Annotation{
		{ID: "", X: 0.5, Y: 0.5, Reason: base.Reason},
		{ID: "point", X: -0.1, Y: 0.5, Reason: base.Reason},
		{ID: "point", X: 0.5, Y: 1.1, Reason: base.Reason},
		{ID: "point", X: math.NaN(), Y: 0.5, Reason: base.Reason},
		{ID: "point", X: 0.5, Y: 0.5, Reason: "其他"},
		{ID: "point", X: 0.5, Y: 0.5, Reason: base.Reason, Note: strings.Repeat("字", 501)},
	}
	for _, row := range cases {
		if _, err := ValidateAnnotations([]Annotation{row}); err == nil {
			t.Fatalf("accepted invalid annotation: %+v", row)
		}
	}
	if _, err := ValidateAnnotations([]Annotation{base, base}); err == nil {
		t.Fatal("accepted duplicate annotation IDs")
	}
}

func TestAnnotationJSONRoundTripAndCorruption(t *testing.T) {
	rows := []Annotation{{ID: "a", X: 0.1, Y: 0.9, Reason: AnnotationReasons()[15], Note: "备注不送模型"}}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeAnnotations(string(raw))
	if err != nil || len(got) != 1 || got[0].Reason != PlatformSafetyReason {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if _, err := DecodeAnnotations("{broken"); err == nil {
		t.Fatal("corrupt JSON accepted")
	}
}
