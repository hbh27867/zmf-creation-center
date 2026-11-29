package comfy

import (
	"fmt"
	"math"
	"strings"
)

type Target struct {
	Node     string `json:"node"`
	Field    string `json:"field"`
	Optional bool   `json:"optional,omitempty"`
	Pass     string `json:"pass,omitempty"`
}

type SizeTarget struct {
	Node        string `json:"node"`
	WidthField  string `json:"widthField"`
	HeightField string `json:"heightField"`
}

type OutputLabel struct {
	Node string `json:"node"`
	Pass string `json:"pass"`
}

type Binding struct {
	Positive       Target        `json:"positive"`
	Negative       Target        `json:"negative"`
	Seeds          []Target      `json:"seeds"`
	Size           *SizeTarget   `json:"size,omitempty"`
	FilenamePrefix []Target      `json:"filenamePrefix,omitempty"`
	Outputs        []OutputLabel `json:"outputs,omitempty"`
	NativePixels   int           `json:"nativePixels"`
}

type Request struct {
	Positive string
	Negative string
	Seed     int64
	Seeds    map[string]int64
	Width    int
	Height   int
	Prefix   string
}

type Violation struct {
	Code  string `json:"code"`
	Field string `json:"field"`
	Msg   string `json:"msg"`
}

const areaTolerance = 0.25

func (b Binding) Apply(template Graph, request Request) (Graph, error) {
	if strings.TrimSpace(request.Positive) == "" {
		return nil, fmt.Errorf("正向提示词为空，拒绝提交")
	}
	if len(b.Seeds) == 0 {
		return nil, fmt.Errorf("binding 未配置种子节点")
	}
	graph, err := DeepCopy(template)
	if err != nil {
		return nil, err
	}
	if err := inject(graph, b.Positive, request.Positive); err != nil {
		return nil, err
	}
	if err := inject(graph, b.Negative, request.Negative); err != nil {
		return nil, err
	}
	for index, target := range b.Seeds {
		seed := request.Seed + int64(index)
		if stageSeed, ok := request.Seeds[target.Pass]; ok {
			seed = stageSeed
		}
		if err := inject(graph, target, seed); err != nil {
			return nil, err
		}
	}
	if prefix := safePrefix(request.Prefix); prefix != "" {
		for _, target := range b.FilenamePrefix {
			if err := inject(graph, target, prefix); err != nil {
				return nil, err
			}
		}
	}
	if b.Size != nil && request.Width > 0 && request.Height > 0 {
		if err := b.checkArea(request.Width, request.Height); err != nil {
			return nil, err
		}
		if err := inject(graph, Target{Node: b.Size.Node, Field: b.Size.WidthField}, request.Width); err != nil {
			return nil, err
		}
		if err := inject(graph, Target{Node: b.Size.Node, Field: b.Size.HeightField}, request.Height); err != nil {
			return nil, err
		}
	}
	return graph, nil
}

func (b Binding) checkArea(width, height int) error {
	if b.NativePixels <= 0 {
		return nil
	}
	pixels := float64(width * height)
	native := float64(b.NativePixels)
	if math.Abs(pixels-native)/native > areaTolerance {
		return fmt.Errorf("注入尺寸 %dx%d 偏离工作流原生面积超过 %.0f%%", width, height, areaTolerance*100)
	}
	return nil
}

func inject(graph Graph, target Target, value any) error {
	if strings.TrimSpace(target.Node) == "" {
		return nil
	}
	inputs, class, ok := Inputs(graph, target.Node)
	if !ok {
		if target.Optional {
			return nil
		}
		return fmt.Errorf("工作流中不存在节点 %s", target.Node)
	}
	field := strings.TrimSpace(target.Field)
	if field == "" {
		return fmt.Errorf("节点 %s（%s）的注入字段为空", target.Node, class)
	}
	if _, exists := inputs[field]; !exists {
		if target.Optional {
			return nil
		}
		return fmt.Errorf("节点 %s（%s）没有输入字段 %s", target.Node, class, field)
	}
	inputs[field] = value
	return nil
}

func (b Binding) Verify(graph Graph) []Violation {
	var violations []Violation
	add := func(code, field, message string) {
		violations = append(violations, Violation{Code: code, Field: field, Msg: message})
	}
	check := func(label string, target Target, required bool) {
		if strings.TrimSpace(target.Node) == "" {
			if required {
				add("E_BIND_MISSING", label, "未配置节点")
			}
			return
		}
		node, ok := graph[target.Node].(map[string]any)
		if !ok {
			if required && !target.Optional {
				add("E_BIND_NODE", label, "节点 "+target.Node+" 不存在")
			}
			return
		}
		inputs, ok := node["inputs"].(map[string]any)
		if !ok {
			if required && !target.Optional {
				add("E_BIND_FIELD", label, "节点 "+target.Node+" 缺少 inputs")
			}
			return
		}
		current, exists := inputs[target.Field]
		if !exists {
			if required && !target.Optional {
				add("E_BIND_FIELD", label, fmt.Sprintf("节点 %s 没有字段 %s", target.Node, target.Field))
			}
			return
		}
		if source, linked := IsLink(current); linked {
			add("W_BIND_OVERWRITE_LINK", label, fmt.Sprintf("节点 %s.%s 当前由节点 %s 驱动，注入会覆盖链接", target.Node, target.Field, source))
		}
	}
	check("positive", b.Positive, true)
	check("negative", b.Negative, true)
	if len(b.Seeds) == 0 {
		add("E_BIND_SEED", "seeds", "未配置种子注入点")
	}
	for index, target := range b.Seeds {
		check(fmt.Sprintf("seeds[%d]", index), target, true)
	}
	for index, target := range b.FilenamePrefix {
		check(fmt.Sprintf("filenamePrefix[%d]", index), target, false)
	}
	if b.Size != nil {
		check("size.width", Target{Node: b.Size.Node, Field: b.Size.WidthField}, true)
		check("size.height", Target{Node: b.Size.Node, Field: b.Size.HeightField}, true)
	}
	labelled := map[string]bool{}
	for _, output := range b.Outputs {
		labelled[output.Node] = true
	}
	for _, id := range SortedIDs(graph) {
		node, _ := graph[id].(map[string]any)
		class, _ := node["class_type"].(string)
		if strings.Contains(strings.ToLower(class), "saveimage") && !labelled[id] {
			add("W_OUTPUT_UNLABELLED", "outputs", "SaveImage 节点 "+id+" 未标注 pass")
		}
	}
	return violations
}

func (b Binding) PassOf(nodeID string) string {
	for _, output := range b.Outputs {
		if output.Node == nodeID {
			return output.Pass
		}
	}
	return "unknown"
}
