package comfy

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type Graph map[string]any

var virtualClasses = []string{
	"easy getnode", "easy setnode", "reroute", "note", "markdownnote",
	"label (rgthree)", "fast groups muter", "fast groups bypasser",
	"primitivenode", "getnode", "setnode",
}

func ParseGraph(raw []byte) (Graph, error) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, fmt.Errorf("工作流不是 JSON 对象：%w", err)
	}
	for _, key := range []string{"nodes", "links", "last_node_id", "groups"} {
		if _, ok := probe[key]; ok {
			return nil, fmt.Errorf("这是 ComfyUI 的界面保存格式，不能提交给 /prompt；请重新导出 API 格式")
		}
	}
	var graph Graph
	if err := json.Unmarshal(raw, &graph); err != nil {
		return nil, fmt.Errorf("工作流解析失败：%w", err)
	}
	if len(graph) == 0 {
		return nil, fmt.Errorf("工作流为空")
	}
	for _, id := range SortedIDs(graph) {
		node, ok := graph[id].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("节点 %s 不是对象，疑似非 API 格式", id)
		}
		class, _ := node["class_type"].(string)
		if strings.TrimSpace(class) == "" {
			return nil, fmt.Errorf("节点 %s 缺少 class_type，疑似非 API 格式", id)
		}
		for _, virtual := range virtualClasses {
			if strings.Contains(strings.ToLower(class), virtual) {
				return nil, fmt.Errorf("API 图中残留虚拟节点 %s:%s，拒绝使用", id, class)
			}
		}
	}
	return graph, nil
}

func SortedIDs(graph Graph) []string {
	ids := make([]string, 0, len(graph))
	for id := range graph {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if len(ids[i]) != len(ids[j]) {
			return len(ids[i]) < len(ids[j])
		}
		return ids[i] < ids[j]
	})
	return ids
}

func Inputs(graph Graph, nodeID string) (map[string]any, string, bool) {
	node, ok := graph[nodeID].(map[string]any)
	if !ok {
		return nil, "", false
	}
	inputs, ok := node["inputs"].(map[string]any)
	if !ok {
		inputs = map[string]any{}
		node["inputs"] = inputs
	}
	class, _ := node["class_type"].(string)
	return inputs, class, true
}

func IsLink(value any) (string, bool) {
	link, ok := value.([]any)
	if !ok || len(link) != 2 {
		return "", false
	}
	source, ok := link[0].(string)
	return source, ok
}

func DeepCopy(graph Graph) (Graph, error) {
	raw, err := json.Marshal(graph)
	if err != nil {
		return nil, err
	}
	var copy Graph
	if err := json.Unmarshal(raw, &copy); err != nil {
		return nil, err
	}
	return copy, nil
}
