// Package gene defines the ZMF 36-key flat gene card schema and its SQLite
// store. A gene card is a flat record: every value is either a string or a
// []string, never a nested object. The key set, its order and its grouping are
// fixed by the P1 spec and must not be extended without a schema version bump.
//
// Two fields carry extra rules:
//   - ratio only records the source image aspect ratio. It is excluded from
//     ContentHash, so it never takes part in any derivation (drawing, sampling,
//     de-duplication) keyed on card content.
//   - negative_extra only holds card-specific banned words. The 22 common
//     baseline negatives are not stored here.
//
// Provenance lives in GeneMeta, never in card_json: derived_from,
// extractor_model, extractor_version, source_image_sha256, reanalysis_needed.
package gene

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	// SchemaVersion is the only card schema this package reads or writes.
	SchemaVersion = "v1.1"

	// GeneCardKeyCount is the exact number of keys a card must carry.
	GeneCardKeyCount = 36

	// CodeSchemaInvalid is the error code from the spec error table (HTTP 422).
	CodeSchemaInvalid = "gene_schema_invalid"
	// CodeCardExists is the error code from the spec error table (HTTP 409).
	CodeCardExists = "gene_card_exists"
)

// ErrMetaInvalid is returned when provenance metadata is unusable. It is a
// programming error (empty derived_from), not a user-facing condition.
var ErrMetaInvalid = errors.New("gene: meta.derived_from 不能为空")

// SchemaError carries the spec error code plus a human readable detail.
type SchemaError struct {
	Code   string
	Detail string
}

func (e *SchemaError) Error() string { return e.Code + ": " + e.Detail }

func newSchemaError(format string, args ...any) *SchemaError {
	return &SchemaError{Code: CodeSchemaInvalid, Detail: fmt.Sprintf(format, args...)}
}

// AsSchemaError returns the *SchemaError behind err, or nil.
func AsSchemaError(err error) *SchemaError {
	var target *SchemaError
	if errors.As(err, &target) {
		return target
	}
	return nil
}

// SchemaGroup is one layer of the fixed schema. Group order and key order are
// the spec order and are part of the contract.
type SchemaGroup struct {
	Name string
	Keys []string
}

var schemaGroups = []SchemaGroup{
	{Name: "人物层", Keys: []string{
		"subject_type", "subject_position", "shot", "face_position",
		"pose", "expression", "gaze", "hair_style", "hair_color",
		"makeup", "ornament_head", "ornament_face",
	}},
	{Name: "服饰层", Keys: []string{
		"costume_outer", "costume_inner", "costume_color_main",
		"costume_color_accent", "accessory", "fabric_texture",
	}},
	{Name: "背景层", Keys: []string{
		"bg_type", "bg_layers", "bg_split",
		"key_family", "key_light", "rim_light", "fill_light", "brightest", "fx",
	}},
	{Name: "构图层", Keys: []string{
		"composition", "focal_length", "dof", "motion_line", "ratio",
	}},
	{Name: "叙事层", Keys: []string{
		"mood", "story_short", "allowed_elements", "negative_extra",
	}},
}

var schemaKeySet = buildSchemaKeySet()

func buildSchemaKeySet() map[string]struct{} {
	set := make(map[string]struct{}, GeneCardKeyCount)
	for _, group := range schemaGroups {
		for _, key := range group.Keys {
			set[key] = struct{}{}
		}
	}
	return set
}

// SchemaGroups returns a deep copy of the fixed grouping.
func SchemaGroups() []SchemaGroup {
	out := make([]SchemaGroup, len(schemaGroups))
	for i, group := range schemaGroups {
		keys := make([]string, len(group.Keys))
		copy(keys, group.Keys)
		out[i] = SchemaGroup{Name: group.Name, Keys: keys}
	}
	return out
}

// SchemaKeys returns the 36 keys in spec order.
func SchemaKeys() []string {
	out := make([]string, 0, GeneCardKeyCount)
	for _, group := range schemaGroups {
		out = append(out, group.Keys...)
	}
	return out
}

// GeneCard is the 36-key flat card. Field order is the spec order: encoding/json
// emits struct fields in declaration order, so ToJSON is stable.
type GeneCard struct {
	// 人物层（12）
	SubjectType     string   `json:"subject_type"`
	SubjectPosition string   `json:"subject_position"`
	Shot            string   `json:"shot"`
	FacePosition    string   `json:"face_position"`
	Pose            string   `json:"pose"`
	Expression      string   `json:"expression"`
	Gaze            string   `json:"gaze"`
	HairStyle       string   `json:"hair_style"`
	HairColor       string   `json:"hair_color"`
	Makeup          string   `json:"makeup"`
	OrnamentHead    []string `json:"ornament_head"`
	OrnamentFace    []string `json:"ornament_face"`

	// 服饰层（6）
	CostumeOuter       string   `json:"costume_outer"`
	CostumeInner       string   `json:"costume_inner"`
	CostumeColorMain   string   `json:"costume_color_main"`
	CostumeColorAccent string   `json:"costume_color_accent"`
	Accessory          []string `json:"accessory"`
	FabricTexture      string   `json:"fabric_texture"`

	// 背景层（9）
	BgType    string   `json:"bg_type"`
	BgLayers  []string `json:"bg_layers"`
	BgSplit   string   `json:"bg_split"`
	KeyFamily string   `json:"key_family"`
	KeyLight  string   `json:"key_light"`
	RimLight  string   `json:"rim_light"`
	FillLight string   `json:"fill_light"`
	Brightest string   `json:"brightest"`
	Fx        []string `json:"fx"`

	// 构图层（5）
	Composition string `json:"composition"`
	FocalLength string `json:"focal_length"`
	Dof         string `json:"dof"`
	MotionLine  string `json:"motion_line"`
	Ratio       string `json:"ratio"`

	// 叙事层（4）
	Mood            string   `json:"mood"`
	StoryShort      string   `json:"story_short"`
	AllowedElements []string `json:"allowed_elements"`
	NegativeExtra   []string `json:"negative_extra"`
}

// normalized replaces nil slices with empty slices so the JSON projection is
// always 36 keys with []string values, never null.
func (c GeneCard) normalized() GeneCard {
	empty := func(in []string) []string {
		if in == nil {
			return []string{}
		}
		return in
	}
	c.OrnamentHead = empty(c.OrnamentHead)
	c.OrnamentFace = empty(c.OrnamentFace)
	c.Accessory = empty(c.Accessory)
	c.BgLayers = empty(c.BgLayers)
	c.Fx = empty(c.Fx)
	c.AllowedElements = empty(c.AllowedElements)
	c.NegativeExtra = empty(c.NegativeExtra)
	return c
}

// MarshalJSON always emits the normalized 36-key projection. It does not
// validate; ToJSON is the checked write path.
func (c GeneCard) MarshalJSON() ([]byte, error) {
	type plain GeneCard // drops methods, prevents recursion
	return json.Marshal(plain(c.normalized()))
}

// ToJSON validates the card and returns its canonical JSON.
func (c GeneCard) ToJSON() ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(c)
}

// Validate reports whether the card projects to exactly 36 flat keys. A nested
// object, an array of non-strings, null, a number, a bool, a missing key, an
// extra key or an empty key name all fail with gene_schema_invalid.
func (c GeneCard) Validate() error {
	raw, err := json.Marshal(c)
	if err != nil {
		return newSchemaError("序列化失败: %v", err)
	}
	return validateCardJSON(raw)
}

// FromJSON parses and strictly validates a stored card_json value. Unknown
// keys, missing keys, wrong value types and nesting are all rejected.
func FromJSON(data []byte) (GeneCard, error) {
	if err := validateCardJSON(data); err != nil {
		return GeneCard{}, err
	}
	var card GeneCard
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&card); err != nil {
		return GeneCard{}, newSchemaError("解析 card_json 失败: %v", err)
	}
	return card.normalized(), nil
}

// validateCardJSON is the single structural gate shared by Validate and
// FromJSON. It works on raw JSON so it can catch shapes the struct could not
// produce (nulls, nested objects, numbers).
func validateCardJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return newSchemaError("不是合法 JSON: %v", err)
	}
	if err := ensureSingleJSONValue(decoder); err != nil {
		return err
	}
	object, ok := root.(map[string]any)
	if !ok {
		return newSchemaError("顶层必须是 JSON 对象，实际是 %T", root)
	}
	if len(object) != GeneCardKeyCount {
		return newSchemaError("键数为 %d，要求恰好 %d 个", len(object), GeneCardKeyCount)
	}
	var missing, extra []string
	for _, key := range SchemaKeys() {
		if _, ok := object[key]; !ok {
			missing = append(missing, key)
		}
	}
	for key := range object {
		if _, ok := schemaKeySet[key]; !ok {
			extra = append(extra, key)
		}
	}
	if len(missing) > 0 {
		return newSchemaError("缺少键: %s", strings.Join(missing, ","))
	}
	if len(extra) > 0 {
		return newSchemaError("多出键: %s", strings.Join(extra, ","))
	}
	for key, value := range object {
		if strings.TrimSpace(key) == "" {
			return newSchemaError("存在空键名")
		}
		if err := validateFlatValue(key, value); err != nil {
			return err
		}
	}
	return nil
}

func ensureSingleJSONValue(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return newSchemaError("只能包含一个 JSON 值")
	}
	return nil
}

// validateFlatValue recursively rejects anything that is not a string or a
// []string. Recursion is deliberate: a top-level-only check would let a nested
// object through.
func validateFlatValue(path string, value any) error {
	switch typed := value.(type) {
	case string:
		return nil
	case []any:
		for index, item := range typed {
			if _, ok := item.(string); !ok {
				return newSchemaError("%s[%d] 类型为 %s，只允许 string", path, index, describeJSONType(item))
			}
		}
		return nil
	default:
		return newSchemaError("%s 类型为 %s，只允许 string 或 []string", path, describeJSONType(value))
	}
}

func describeJSONType(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "嵌套对象"
	case []any:
		return "数组"
	case json.Number:
		return "数字"
	case bool:
		return "布尔"
	case string:
		return "string"
	default:
		return fmt.Sprintf("%T", value)
	}
}

// ContentHash hashes the card content with ratio replaced by a constant. Two
// cards that differ only in ratio therefore share a hash, so nothing derived
// from the hash (drawing seeds, sampling keys, de-duplication) can depend on
// ratio. ratio itself is still stored and returned verbatim.
func (c GeneCard) ContentHash() (string, error) {
	payload, err := c.contentJSON()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

// contentJSON is the canonical, ratio-free projection used for hashing. It
// keeps all 36 keys so the hash input stays schema-shaped.
func (c GeneCard) contentJSON() ([]byte, error) {
	normalized := c.normalized()
	normalized.Ratio = ""
	type plain GeneCard
	return json.Marshal(plain(normalized))
}

// GeneMeta is provenance. None of these fields enter card_json.
type GeneMeta struct {
	GeneID            string
	DerivedFrom       string
	ExtractorModel    string
	ExtractorVersion  string
	SourceImageSHA256 string
	ReanalysisNeeded  bool
	CreatedAt         time.Time
}

// Validate checks the one NOT NULL provenance field.
func (m GeneMeta) Validate() error {
	if strings.TrimSpace(m.DerivedFrom) == "" {
		return ErrMetaInvalid
	}
	return nil
}

// GeneIDForImage derives the primary key from the source image. It is
// deterministic so the same image can never produce a second card row.
func GeneIDForImage(imageID string) string {
	sum := sha256.Sum256([]byte("zmf-gene:" + SchemaVersion + ":" + imageID))
	return "gene-" + hex.EncodeToString(sum[:8])
}
