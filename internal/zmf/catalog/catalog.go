package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

var jsAssignment = regexp.MustCompile(`(?s)^\s*const\s+ZMF_DATA\s*=\s*`)

var blockedStyles = map[string]bool{"ST-002": true, "ST-011": true, "ST-015": true, "ST-016": true}

type Hub struct {
	Data map[string]any
}

func Parse(raw []byte) (*Hub, error) {
	value, err := ParseValue(raw)
	if err != nil {
		return nil, err
	}
	data, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("目录不是 JSON 对象")
	}
	return New(data)
}

func ParseValue(raw []byte) (any, error) {
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("JSON 含多余内容")
	}
	return value, nil
}

func ParseJS(raw []byte) (*Hub, error) {
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	match := jsAssignment.FindIndex(raw)
	if match == nil {
		return nil, fmt.Errorf("不是 const ZMF_DATA = {...} 格式")
	}
	dec := json.NewDecoder(bytes.NewReader(raw[match[1]:]))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	data, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("目录不是 JSON 对象")
	}
	return New(data)
}

func New(data map[string]any) (*Hub, error) {
	if data == nil {
		return nil, fmt.Errorf("目录不能为空")
	}
	for _, key := range []string{"STYLES", "COLORS", "LAYOUTS", "SCENES", "RECIPES"} {
		rows, ok := data[key].([]any)
		if !ok {
			return nil, fmt.Errorf("目录 %s 必须是数组", key)
		}
		idField := "id"
		if key == "STYLES" {
			idField = "number"
		}
		for index, value := range rows {
			row, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("目录 %s[%d] 必须是对象", key, index)
			}
			if strings.TrimSpace(text(row[idField])) == "" {
				return nil, fmt.Errorf("目录 %s[%d] 缺少 %s", key, index, idField)
			}
		}
	}
	recipes, _ := data["RECIPES"].([]any)
	for _, value := range recipes {
		recipe := value.(map[string]any)
		if _, ok := recipe["id"].(string); !ok || strings.TrimSpace(text(recipe["id"])) == "" {
			return nil, fmt.Errorf("RECIPES 条目缺少 id")
		}
		for _, field := range []string{"style", "color", "layout"} {
			if raw, exists := recipe[field]; exists {
				if _, ok := raw.(string); !ok {
					return nil, fmt.Errorf("RECIPES %s 的 %s 必须是字符串", text(recipe["id"]), field)
				}
			}
		}
		sources, ok := recipe["sources"].([]any)
		if !ok {
			return nil, fmt.Errorf("RECIPES %s 的 sources 必须是数组", text(recipe["id"]))
		}
		for _, source := range sources {
			if _, ok := source.(string); !ok {
				return nil, fmt.Errorf("RECIPES %s 的 sources 含非字符串条目", text(recipe["id"]))
			}
		}
	}
	for _, key := range []string{"LAMP", "COMPGUIDE"} {
		if _, ok := data[key].(map[string]any); !ok {
			return nil, fmt.Errorf("目录 %s 必须是对象", key)
		}
	}
	if raw, exists := data["EXCLUDED_SOURCES"]; exists {
		sources, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("目录 EXCLUDED_SOURCES 必须是数组")
		}
		for _, source := range sources {
			if value, ok := source.(string); !ok || strings.TrimSpace(value) == "" {
				return nil, fmt.Errorf("目录 EXCLUDED_SOURCES 含无效条目")
			}
		}
	}
	return &Hub{Data: data}, nil
}

func (h *Hub) Rows(key string) []any {
	if h == nil {
		return nil
	}
	rows, _ := h.Data[key].([]any)
	return rows
}

func (h *Hub) String(key string) string {
	if h == nil {
		return ""
	}
	value, _ := h.Data[key].(string)
	return value
}

func IsBlockedStyle(id string) bool {
	if blockedStyles[id] {
		return true
	}
	for blocked := range blockedStyles {
		if strings.HasSuffix(id, "-"+blocked) {
			return true
		}
	}
	return false
}

func (h *Hub) Active(denied map[string]bool) (*Hub, error) {
	mergedDenied := map[string]bool{}
	for _, source := range stringSlice(h.Data["EXCLUDED_SOURCES"]) {
		mergedDenied[source] = true
	}
	for source := range denied {
		mergedDenied[source] = true
	}
	denied = mergedDenied
	pool := make([]any, 0, len(h.Rows("RECIPES")))
	for _, value := range h.Rows("RECIPES") {
		recipe, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("RECIPES 含非对象条目")
		}
		excluded := false
		for _, source := range stringSlice(recipe["sources"]) {
			if denied[source] {
				excluded = true
				break
			}
		}
		if !excluded && !IsBlockedStyle(text(recipe["style"])) {
			pool = append(pool, recipe)
		}
	}
	data := cloneMap(h.Data)
	data["RECIPES"] = pool
	used := map[string]map[string]bool{
		"COLORS": {}, "LAYOUTS": {}, "SCENES": {},
	}
	for _, value := range pool {
		recipe := value.(map[string]any)
		used["COLORS"][text(recipe["color"])] = true
		used["LAYOUTS"][text(recipe["layout"])] = true
		scene := text(recipe["scene_id"])
		if scene == "" {
			scene = text(recipe["id"])
		}
		used["SCENES"][scene] = true
	}
	for _, key := range []string{"COLORS", "LAYOUTS", "SCENES"} {
		data[key] = filterRows(h.Rows(key), func(row map[string]any) bool {
			id := text(row["id"])
			return used[key][id]
		})
	}
	styles := make([]any, 0)
	for _, value := range h.Rows("STYLES") {
		style := value.(map[string]any)
		id := text(style["number"])
		for _, recipeValue := range pool {
			recipe := recipeValue.(map[string]any)
			if text(recipe["style"]) != id {
				continue
			}
			copyStyle := cloneMap(style)
			copyStyle["img"] = recipe["img"]
			copyStyle["reference"] = recipe["source"]
			copyStyle["representative_id"] = recipe["id"]
			sources := map[string]bool{}
			for _, item := range pool {
				q := item.(map[string]any)
				if text(q["style"]) == id {
					for _, source := range stringSlice(q["sources"]) {
						sources[source] = true
					}
				}
			}
			copyStyle["sources"] = sortedKeys(sources)
			styles = append(styles, copyStyle)
			break
		}
	}
	data["STYLES"] = styles
	lamps := map[string]any{}
	for _, value := range data["COLORS"].([]any) {
		id := text(value.(map[string]any)["id"])
		if lamp, ok := h.Data["LAMP"].(map[string]any)[id]; ok {
			lamps[id] = lamp
		}
	}
	data["LAMP"] = lamps
	guides := map[string]any{}
	for _, value := range data["LAYOUTS"].([]any) {
		id := text(value.(map[string]any)["id"])
		if guide, ok := h.Data["COMPGUIDE"].(map[string]any)[id]; ok {
			guides[id] = guide
		}
	}
	data["COMPGUIDE"] = guides
	keys := sortedKeys(denied)
	revisionInput := []any{h.Data, keys}
	encoded, err := canonicalJSON(revisionInput, true, true)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(encoded)
	data["POOL_REVISION"] = hex.EncodeToString(sum[:])[:16]
	data["EXCLUDED_COUNT"] = int64(len(denied))
	return New(data)
}

func (h *Hub) RawSHA256() (string, error) {
	if h == nil {
		return "", fmt.Errorf("目录为空")
	}
	encoded, err := CanonicalJSON(h.Data, false)
	if err != nil {
		return "", err
	}
	return HashBytes(encoded), nil
}

func (h *Hub) SourceDataHash() (string, error) {
	data := cloneMap(h.Data)
	delete(data, "POOL_REVISION")
	delete(data, "EXCLUDED_COUNT")
	encoded, err := CanonicalJSON(data, false)
	if err != nil {
		return "", err
	}
	return HashBytes(encoded), nil
}

func ModelProfileHash(raw []byte) (string, error) {
	value, err := ParseValue(raw)
	if err != nil {
		return "", fmt.Errorf("模型档案解析失败：%w", err)
	}
	encoded, err := CanonicalJSON(value, false)
	if err != nil {
		return "", err
	}
	return HashBytes(encoded), nil
}

func HashBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func CanonicalJSON(value any, ascii bool) ([]byte, error) {
	return canonicalJSON(value, ascii, false)
}

func CanonicalJSONWithSpaces(value any, ascii bool) ([]byte, error) {
	return canonicalJSON(value, ascii, true)
}

func canonicalJSON(value any, ascii, spaced bool) ([]byte, error) {
	var out bytes.Buffer
	if err := writeCanonical(&out, value, ascii, spaced); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writeCanonical(out *bytes.Buffer, value any, ascii, spaced bool) error {
	itemSeparator, keySeparator := ",", ":"
	if spaced {
		itemSeparator, keySeparator = ", ", ": "
	}
	switch v := value.(type) {
	case nil:
		out.WriteString("null")
	case bool:
		out.WriteString(strconv.FormatBool(v))
	case string:
		writeJSONString(out, v, ascii)
	case json.Number:
		if err := validateNumber(v.String()); err != nil {
			return err
		}
		if strings.ContainsAny(v.String(), ".eE") {
			value, err := v.Float64()
			if err != nil {
				return err
			}
			out.WriteString(pythonFloat(value))
		} else {
			out.WriteString(v.String())
		}
	case float64:
		out.WriteString(pythonFloat(v))
	case float32:
		out.WriteString(pythonFloat(float64(v)))
	case int:
		out.WriteString(strconv.Itoa(v))
	case int64:
		out.WriteString(strconv.FormatInt(v, 10))
	case []any:
		out.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				out.WriteString(itemSeparator)
			}
			if err := writeCanonical(out, item, ascii, spaced); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case []string:
		out.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				out.WriteString(itemSeparator)
			}
			writeJSONString(out, item, ascii)
		}
		out.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				out.WriteString(itemSeparator)
			}
			writeJSONString(out, key, ascii)
			out.WriteString(keySeparator)
			if err := writeCanonical(out, v[key], ascii, spaced); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	default:
		return fmt.Errorf("不支持的 JSON 值 %T", value)
	}
	return nil
}

func writeJSONString(out *bytes.Buffer, value string, ascii bool) {
	out.WriteByte('"')
	for _, r := range value {
		switch r {
		case '"', '\\':
			out.WriteByte('\\')
			out.WriteRune(r)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r < 0x20 || (ascii && r > 0x7f) {
				if r <= 0xffff {
					fmt.Fprintf(out, `\u%04x`, r)
				} else {
					r -= 0x10000
					fmt.Fprintf(out, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
				}
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
}

func validateNumber(raw string) error {
	if _, err := strconv.ParseFloat(raw, 64); err != nil {
		return fmt.Errorf("无效 JSON 数字 %q", raw)
	}
	if strings.ContainsAny(raw, ".eE") {
		return nil
	}
	if strings.HasPrefix(raw, "-") {
		raw = raw[1:]
	}
	if len(raw) > 1 && raw[0] == '0' {
		return fmt.Errorf("无效 JSON 整数 %q", raw)
	}
	return nil
}

func pythonFloat(value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "null"
	}
	if value == 0 && math.Signbit(value) {
		return "-0.0"
	}
	magnitude := math.Abs(value)
	if magnitude >= 1e16 || magnitude < 1e-4 {
		text := strconv.FormatFloat(value, 'e', -1, 64)
		parts := strings.SplitN(text, "e", 2)
		exponent, _ := strconv.Atoi(parts[1])
		sign := "+"
		if exponent < 0 {
			sign = "-"
		}
		exponentAbs := exponent
		if exponentAbs < 0 {
			exponentAbs = -exponentAbs
		}
		return fmt.Sprintf("%se%s%02d", parts[0], sign, exponentAbs)
	}
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

func Text(value any) (string, bool) {
	text, ok := value.(string)
	return text, ok
}

func text(value any) string {
	text, _ := value.(string)
	return text
}

func stringSlice(value any) []string {
	rows, _ := value.([]any)
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if text, ok := row.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func StringSlice(value any) ([]string, bool) {
	if _, ok := value.([]any); !ok {
		return nil, false
	}
	return stringSlice(value), true
}

func filterRows(rows []any, keep func(map[string]any) bool) []any {
	out := make([]any, 0)
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if keep(row) {
			out = append(out, row)
		}
	}
	return out
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func cloneMap(value map[string]any) map[string]any {
	out := make(map[string]any, len(value))
	for key, item := range value {
		out[key] = item
	}
	return out
}

func ValidRuneCount(text string) int { return utf8.RuneCountInString(text) }
