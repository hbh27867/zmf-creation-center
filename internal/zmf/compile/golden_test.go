package compile

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
)

type goldenFile struct {
	OracleSHA256  string              `json:"oracle_sha256"`
	ConfigSHA256  string              `json:"config_sha256"`
	Hub           map[string]any      `json:"hub"`
	Profile       map[string]any      `json:"profile"`
	CompileCases  []goldenCase        `json:"compile_cases"`
	RequestCases  []goldenCase        `json:"request_cases"`
	Dedup         dedupGolden         `json:"dedup"`
	Canonical     canonicalGolden     `json:"canonical"`
	ActiveCatalog activeCatalogGolden `json:"active_catalog"`
}

type goldenCase struct {
	Name       string         `json:"name"`
	Input      map[string]any `json:"input"`
	OutputMode string         `json:"output_mode"`
	Expected   map[string]any `json:"expected"`
	Error      *goldenError   `json:"error"`
}

type goldenError struct {
	Message   string   `json:"message"`
	Code      string   `json:"code"`
	Field     string   `json:"field"`
	SourceIDs []string `json:"source_ids"`
}

type dedupGolden struct {
	Input    []map[string]any `json:"input"`
	Expected map[string]any   `json:"expected"`
}

type canonicalGolden struct {
	Input    any    `json:"input"`
	Expected string `json:"expected"`
}

type activeCatalogGolden struct {
	Denied            []string       `json:"denied"`
	RevisionCanonical string         `json:"revision_canonical"`
	Expected          map[string]any `json:"expected"`
}

func loadGolden(t *testing.T) goldenFile {
	t.Helper()
	raw, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden goldenFile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&golden); err != nil {
		t.Fatal(err)
	}
	return golden
}

func normalizeJSON(t *testing.T, value any) any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out any
	if err := decoder.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPythonGoldenCompile(t *testing.T) {
	golden := loadGolden(t)
	hub, err := catalog.New(golden.Hub)
	if err != nil {
		t.Fatal(err)
	}
	profileRaw, _ := json.Marshal(golden.Profile)
	modelHash, err := catalog.ModelProfileHash(profileRaw)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range golden.CompileCases {
		t.Run(test.Name, func(t *testing.T) {
			result, err := spec.Compile(test.Input, hub, modelHash, test.OutputMode, true)
			assertGoldenResult(t, result, err, test)
		})
	}
}

func TestPythonGoldenRequest(t *testing.T) {
	golden := loadGolden(t)
	hub, err := catalog.New(golden.Hub)
	if err != nil {
		t.Fatal(err)
	}
	profileRaw, _ := json.Marshal(golden.Profile)
	modelHash, err := catalog.ModelProfileHash(profileRaw)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range golden.RequestCases {
		t.Run(test.Name, func(t *testing.T) {
			result, err := Do(Request{Body: test.Input, Hub: hub, ModelProfileHash: modelHash, CheckContract: true})
			assertGoldenResult(t, result, err, test)
		})
	}
}

func assertGoldenResult(t *testing.T, result spec.Result, err error, test goldenCase) {
	t.Helper()
	if test.Error != nil {
		if err == nil {
			t.Fatalf("expected error %+v", test.Error)
		}
		specErr, ok := err.(*spec.Error)
		if !ok {
			t.Fatalf("error type=%T message=%q", err, err)
		}
		actual := goldenError{Message: specErr.Message, Code: specErr.Code, Field: specErr.Field, SourceIDs: specErr.SourceIDs}
		if !reflect.DeepEqual(actual, *test.Error) {
			t.Fatalf("error=%+v want=%+v", actual, *test.Error)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	actual := normalizeJSON(t, result)
	if !reflect.DeepEqual(actual, test.Expected) {
		actualRaw, _ := json.MarshalIndent(actual, "", "  ")
		expectedRaw, _ := json.MarshalIndent(test.Expected, "", "  ")
		t.Fatalf("mismatch\nactual=%s\nexpected=%s", actualRaw, expectedRaw)
	}
}

func TestPythonGoldenDedup(t *testing.T) {
	golden := loadGolden(t)
	actual, err := spec.Dedup(golden.Dedup.Input)
	if err != nil {
		t.Fatal(err)
	}
	if normalized := normalizeJSON(t, actual); !reflect.DeepEqual(normalized, golden.Dedup.Expected) {
		t.Fatalf("dedup=%+v want=%+v", normalized, golden.Dedup.Expected)
	}
}

func TestPythonGoldenCanonicalJSON(t *testing.T) {
	golden := loadGolden(t)
	actual, err := catalog.CanonicalJSON(golden.Canonical.Input, false)
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != golden.Canonical.Expected {
		t.Fatalf("canonical=%s want=%s", actual, golden.Canonical.Expected)
	}
	ascii, err := catalog.CanonicalJSON(golden.Canonical.Input, true)
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	decoder := json.NewDecoder(bytes.NewReader(ascii))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, golden.Canonical.Input) {
		t.Fatalf("ascii roundtrip=%#v want=%#v", decoded, golden.Canonical.Input)
	}
}

func TestPythonGoldenActiveCatalog(t *testing.T) {
	golden := loadGolden(t)
	hub, err := catalog.New(golden.Hub)
	if err != nil {
		t.Fatal(err)
	}
	denied := map[string]bool{}
	for _, source := range golden.ActiveCatalog.Denied {
		denied[source] = true
	}
	revisionInput := []any{hub.Data, golden.ActiveCatalog.Denied}
	revisionCanonical, err := catalog.CanonicalJSONWithSpaces(revisionInput, true)
	if err != nil {
		t.Fatal(err)
	}
	if string(revisionCanonical) != golden.ActiveCatalog.RevisionCanonical {
		t.Fatalf("revision canonical=%s want=%s", revisionCanonical, golden.ActiveCatalog.RevisionCanonical)
	}
	active, err := hub.Active(denied)
	if err != nil {
		t.Fatal(err)
	}
	if actual := normalizeJSON(t, active.Data); !reflect.DeepEqual(actual, golden.ActiveCatalog.Expected) {
		t.Fatalf("active=%#v want=%#v", actual, golden.ActiveCatalog.Expected)
	}
}

func TestParseZMFDataAssignment(t *testing.T) {
	raw := []byte("\xef\xbb\xbfconst ZMF_DATA = {\"STYLES\":[],\"COLORS\":[],\"LAYOUTS\":[],\"SCENES\":[],\"RECIPES\":[],\"LAMP\":{},\"COMPGUIDE\":{}}; const ZMF_METADATA = {\"SCHEMA_VERSION\":99};")
	hub, err := catalog.ParseJS(raw)
	if err != nil {
		t.Fatal(err)
	}
	if hub == nil {
		t.Fatal("nil hub")
	}
	if _, ok := hub.Data["SCHEMA_VERSION"]; ok {
		t.Fatal("ZMF_METADATA leaked into ZMF_DATA")
	}
	if _, err := catalog.ParseJS([]byte(`{"nodes":[]}`)); err == nil {
		t.Fatal("expected UI JSON rejection")
	}
}

func TestRejectionReasonContract(t *testing.T) {
	want := []string{"重复", "无效风景", "背景抢主体", "主体太小", "主体错误", "动作错误", "构图普通", "色彩失败", "国风不足", "风格漂移", "人物异常", "材质廉价", "缺视觉钩子", "留白不合格", "分辨率或画质不足"}
	if got := spec.RejectionReasons(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reasons=%v", got)
	}
}
