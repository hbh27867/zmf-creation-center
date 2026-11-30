package zmfseries

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
)

const (
	NodeRecipe   = "recipe"
	NodeRotation = "rotation"
	NodeQuota    = "quota"
	NodeCompile  = "compile"
	NodeNightrun = "nightrun"
)

// maxGraphIDLength bounds every identifier so a long free sentence cannot be
// smuggled in as a "subject id". maxGraphListItems bounds ID arrays.
const (
	maxGraphIDLength  = 80
	maxGraphListItems = 200
)

var nodeOrder = map[string]int{NodeRecipe: 1, NodeRotation: 2, NodeQuota: 3, NodeCompile: 4, NodeNightrun: 5}

type GraphNode struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Params map[string]any `json:"params"`
	X      int            `json:"x,omitempty"`
	Y      int            `json:"y,omitempty"`
}

type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Type string `json:"type"`
}

type NodeGraph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

type GraphPreview struct {
	SpecCount      int                `json:"spec_count"`
	UniqueCount    int                `json:"unique_count"`
	DuplicateCount int                `json:"duplicate_count"`
	Quota          int                `json:"quota"`
	OutputCount    int                `json:"output_count"`
	UniqueOutputs  int                `json:"unique_outputs"`
	Warnings       []string           `json:"warnings"`
	Edges          []GraphEdgePreview `json:"edges"`
}

// GraphEdgePreview is what one flow edge will carry. SpecCount/UniqueCount are
// taken at the edge's source node; OutputCount applies the quota nodes upstream
// of that source. Materialized is true only once a compile node has resolved
// real Specs, so numbers on earlier edges are structured estimates.
type GraphEdgePreview struct {
	From         string `json:"from"`
	To           string `json:"to"`
	SpecCount    int    `json:"spec_count"`
	UniqueCount  int    `json:"unique_count"`
	OutputCount  int    `json:"output_count"`
	Materialized bool   `json:"materialized"`
}

// ValidateGraph rejects free-text keys at any depth before interpreting nodes.
// Only structured IDs, arrays and numeric quotas are accepted.
func ValidateGraph(graph NodeGraph) error {
	raw, err := jsonMarshalGraph(graph)
	if err != nil {
		return CompareReject(http.StatusUnprocessableEntity, "invalid_graph", "graph_json", "graph_json 必须是合法 JSON")
	}
	if forbidden, key := findFreeTextKey(raw); forbidden {
		return CompareReject(http.StatusUnprocessableEntity, "free_text_forbidden", "graph_json", "graph_json 禁止自由文本字段 "+key)
	}
	if len(graph.Nodes) < 1 || len(graph.Nodes) > 30 {
		return CompareReject(http.StatusUnprocessableEntity, "invalid_graph", "nodes", "节点数必须在 1–30 之间")
	}
	nodes := map[string]GraphNode{}
	for _, node := range graph.Nodes {
		if strings.TrimSpace(node.ID) == "" || len(node.ID) > 80 {
			return CompareReject(http.StatusUnprocessableEntity, "invalid_node", "id", "节点 ID 不能为空或超过 80 字符")
		}
		if _, exists := nodes[node.ID]; exists {
			return CompareReject(http.StatusUnprocessableEntity, "duplicate_node", "id", "节点 ID 不能重复")
		}
		if _, ok := nodeOrder[node.Type]; !ok {
			return CompareReject(http.StatusUnprocessableEntity, "node_type", "type", "节点类型不在白名单：配方 / 主体轮换 / 配额 / 编译预览 / 夜跑计划")
		}
		if node.Params == nil {
			return CompareReject(http.StatusUnprocessableEntity, "invalid_params", "params", "节点 params 必须是对象")
		}
		for key := range node.Params {
			switch node.Type {
			case NodeRecipe:
				if key != "recipe_id" && key != "series_id" {
					return graphParamError(key)
				}
			case NodeRotation:
				if key != "subject_ids" {
					return graphParamError(key)
				}
			case NodeQuota:
				if key != "quota" {
					return graphParamError(key)
				}
			case NodeCompile:
				if key != "spec_ids" {
					return graphParamError(key)
				}
			case NodeNightrun:
				if key != "series_id" && key != "draft_id" {
					return graphParamError(key)
				}
			}
		}
		if node.Type == NodeQuota {
			value, ok := numberValueGraph(node.Params["quota"])
			if !ok || value < 0 || value > HardBudgetLimit || value != float64(int(value)) {
				return CompareReject(http.StatusUnprocessableEntity, "invalid_quota", "params.quota", "配额必须是 0–360 的整数")
			}
		}
		for _, key := range []string{"recipe_id", "series_id", "draft_id"} {
			if value, exists := node.Params[key]; exists {
				text, ok := value.(string)
				if !ok || strings.TrimSpace(text) == "" {
					return CompareReject(http.StatusUnprocessableEntity, "invalid_id", "params."+key, "ID 参数必须是非空字符串")
				}
				if len([]rune(text)) > maxGraphIDLength {
					return CompareReject(http.StatusUnprocessableEntity, "invalid_id", "params."+key, "ID 参数不能超过 80 字符（不接受自由文本）")
				}
			}
		}
		if node.Type == NodeRotation {
			if _, exists := node.Params["subject_ids"]; !exists {
				return CompareReject(http.StatusUnprocessableEntity, "invalid_subjects", "params.subject_ids", "主体轮换必须使用 subject_ids 数组")
			}
		}
		for _, key := range []string{"subject_ids", "spec_ids"} {
			if value, exists := node.Params[key]; exists {
				ids, ok := stringListGraph(value)
				if !ok {
					return CompareReject(http.StatusUnprocessableEntity, "invalid_ids", "params."+key, "ID 列表必须是字符串数组")
				}
				if len(ids) > maxGraphListItems {
					return CompareReject(http.StatusUnprocessableEntity, "invalid_ids", "params."+key, "ID 列表最多 200 项")
				}
				for _, id := range ids {
					if strings.TrimSpace(id) == "" {
						return CompareReject(http.StatusUnprocessableEntity, "invalid_ids", "params."+key, "ID 列表不能包含空值")
					}
					if len([]rune(id)) > maxGraphIDLength {
						return CompareReject(http.StatusUnprocessableEntity, "invalid_ids", "params."+key, "ID 不能超过 80 字符（不接受自由文本）")
					}
				}
			}
		}
		nodes[node.ID] = node
	}
	indegree := map[string]int{}
	adjacency := map[string][]string{}
	seenEdges := map[string]bool{}
	for _, edge := range graph.Edges {
		from, fromOK := nodes[edge.From]
		to, toOK := nodes[edge.To]
		if !fromOK || !toOK {
			return CompareReject(http.StatusUnprocessableEntity, "invalid_edge", "edges", "连线端点不存在")
		}
		// Quota nodes may chain (quota → quota); every other type may only point forward.
		if edge.Type != "flow" || nodeOrder[to.Type] < nodeOrder[from.Type] || (from.Type == to.Type && from.Type != NodeQuota) {
			return CompareReject(http.StatusUnprocessableEntity, "edge_type", "edges", "仅允许 flow 连线，且只能沿配方→主体轮换→配额→编译预览→夜跑计划前进")
		}
		// A repeated edge would be counted twice by the preview dataflow.
		if seenEdges[edge.From+"\x00"+edge.To] {
			return CompareReject(http.StatusUnprocessableEntity, "duplicate_edge", "edges", "同两个节点之间只能连一条线")
		}
		seenEdges[edge.From+"\x00"+edge.To] = true
		indegree[edge.To]++
		adjacency[edge.From] = append(adjacency[edge.From], edge.To)
	}
	queue := []string{}
	for id := range nodes {
		if indegree[id] == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	visited := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		visited++
		for _, next := range adjacency[id] {
			indegree[next]--
			if indegree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if visited != len(nodes) {
		return CompareReject(http.StatusUnprocessableEntity, "graph_cycle", "edges", "节点图存在环")
	}
	return nil
}

func graphParamError(key string) error {
	return CompareReject(http.StatusUnprocessableEntity, "graph_param", "params."+key, "该节点类型不接受参数 "+key)
}

// PreviewGraph computes semantic deduplication without jobs or providers.
func PreviewGraph(graph NodeGraph, specs []map[string]any) (GraphPreview, error) {
	if err := ValidateGraph(graph); err != nil {
		return GraphPreview{}, err
	}
	preview := GraphPreview{SpecCount: len(specs), Warnings: []string{}}
	for _, node := range graph.Nodes {
		if node.Type == NodeQuota {
			quota, _ := numberValueGraph(node.Params["quota"])
			preview.Quota = int(quota)
		}
	}
	seen := map[string]bool{}
	for i, input := range specs {
		if input == nil {
			return GraphPreview{}, CompareReject(http.StatusUnprocessableEntity, "invalid_spec", fmt.Sprintf("specs[%d]", i), "Spec 不能为空")
		}
		signature, err := spec.SemanticSignature(input)
		if err != nil {
			return GraphPreview{}, CompareReject(http.StatusUnprocessableEntity, "invalid_spec", fmt.Sprintf("specs[%d]", i), "Spec 无法计算语义签名")
		}
		seen[signature] = true
	}
	preview.UniqueCount = len(seen)
	preview.DuplicateCount = preview.SpecCount - preview.UniqueCount
	flow := computeGraphFlow(graph, preview.SpecCount, preview.UniqueCount)
	preview.Warnings = append(preview.Warnings, flow.warnings...)
	preview.Edges = flow.edges
	if flow.hasNightRun {
		// Outputs are what reaches every night-run node, so a quota node on a
		// side branch cannot inflate the total.
		preview.Quota = flow.nightQuota
		preview.OutputCount = flow.outputCount
		preview.UniqueOutputs = flow.uniqueOutputs
	} else {
		preview.OutputCount = preview.SpecCount * preview.Quota
		preview.UniqueOutputs = preview.UniqueCount * preview.Quota
	}
	if preview.OutputCount > HardBudgetLimit {
		preview.Warnings = append(preview.Warnings, "预计输出超过 360 组硬上限")
	}
	if preview.DuplicateCount > 0 {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("已去重 %d 条重复 Spec", preview.DuplicateCount))
	}
	return preview, nil
}

type graphFlow struct {
	edges         []GraphEdgePreview
	warnings      []string
	hasNightRun   bool
	outputCount   int
	uniqueOutputs int
	nightQuota    int
}

// graphFlow walks nodes in whitelist order (edges only point forward, so this
// is a topological walk) and tracks how many Specs each node hands onward.
// Counts before the compile node are structured estimates; from the compile
// node on they are the real, de-duplicated Specs submitted with the request.
func computeGraphFlow(graph NodeGraph, specCount, uniqueSpecs int) graphFlow {
	counts := map[string]int{}
	uniques := map[string]int{}
	pres, preUniques := map[string]int{}, map[string]int{}
	materialized := map[string]bool{}
	upstream := map[string][]string{}
	types := map[string]string{}
	for _, node := range graph.Nodes {
		types[node.ID] = node.Type
	}
	ordered := append([]GraphNode(nil), graph.Nodes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if nodeOrder[ordered[i].Type] != nodeOrder[ordered[j].Type] {
			return nodeOrder[ordered[i].Type] < nodeOrder[ordered[j].Type]
		}
		return ordered[i].ID < ordered[j].ID
	})
	for _, edge := range graph.Edges {
		upstream[edge.To] = append(upstream[edge.To], edge.From)
	}
	var flow graphFlow
	for _, node := range ordered {
		in, inUnique, fromCompile := 0, 0, false
		for _, parent := range upstream[node.ID] {
			in += counts[parent]
			inUnique += uniques[parent]
			fromCompile = fromCompile || materialized[parent]
		}
		count, unique := in, inUnique
		base, baseUnique := in, inUnique
		if base == 0 {
			base, baseUnique = 1, 1
		}
		switch node.Type {
		case NodeRecipe:
			count, unique = 1, 1
		case NodeRotation:
			subjects, _ := stringListGraph(node.Params["subject_ids"])
			distinct := map[string]bool{}
			for _, id := range subjects {
				distinct[id] = true
			}
			count, unique = base*len(distinct), baseUnique*len(distinct)
		case NodeQuota:
			quota, _ := numberValueGraph(node.Params["quota"])
			count, unique = base*int(quota), baseUnique*int(quota)
		case NodeCompile:
			refs, _ := stringListGraph(node.Params["spec_ids"])
			if specCount > 0 {
				if len(refs) > 0 && len(refs) != specCount {
					flow.warnings = append(flow.warnings, fmt.Sprintf("节点 %s 引用 %d 个 spec_id，但提交了 %d 条 Spec，以提交的 Spec 为准", node.ID, len(refs), specCount))
				}
				if in > 0 && in != specCount {
					flow.warnings = append(flow.warnings, fmt.Sprintf("节点 %s 上游预计 %d 条 Spec，实际提交 %d 条", node.ID, in, specCount))
				}
				count, unique = specCount, uniqueSpecs
			} else if len(refs) > 0 {
				count, unique = len(refs), inUnique
			}
			materialized[node.ID] = specCount > 0
		case NodeNightrun:
			if fromCompile {
				// The same Spec listed by two compile nodes is still one Spec.
				unique = uniqueSpecs
			}
			flow.hasNightRun = true
		}
		counts[node.ID], uniques[node.ID] = count, unique
		// Only a quota node changes the count between what enters and what leaves.
		pres[node.ID], preUniques[node.ID] = count, unique
		if node.Type == NodeQuota {
			pres[node.ID], preUniques[node.ID] = base, baseUnique
		}
		if node.Type == NodeNightrun {
			quota := quotaProduct(graph, node.ID)
			flow.outputCount += count * quota
			flow.uniqueOutputs += unique * quota
			if flow.nightQuota == 0 {
				flow.nightQuota = quota
			}
		}
	}
	flow.edges = make([]GraphEdgePreview, 0, len(graph.Edges))
	for _, edge := range graph.Edges {
		// A quota node's edge shows what enters it and what leaves it; every
		// other node's output is its count times the quotas upstream of it.
		quota := 1
		if types[edge.From] != NodeQuota {
			quota = quotaProduct(graph, edge.From)
		}
		sourceType := types[edge.From]
		flow.edges = append(flow.edges, GraphEdgePreview{
			From: edge.From, To: edge.To, SpecCount: pres[edge.From], UniqueCount: preUniques[edge.From],
			OutputCount:  counts[edge.From] * quota,
			Materialized: materialized[edge.From] && (sourceType == NodeCompile || sourceType == NodeNightrun),
		})
	}
	return flow
}

// quotaProduct multiplies every quota node upstream of (and including) id.
func quotaProduct(graph NodeGraph, id string) int {
	product := 1
	seen := map[string]bool{}
	var walk func(string)
	walk = func(current string) {
		if seen[current] {
			return
		}
		seen[current] = true
		for _, node := range graph.Nodes {
			if node.ID == current && node.Type == NodeQuota {
				quota, _ := numberValueGraph(node.Params["quota"])
				product *= int(quota)
			}
		}
		for _, edge := range graph.Edges {
			if edge.To == current {
				walk(edge.From)
			}
		}
	}
	walk(id)
	return product
}

func stringListGraph(value any) ([]string, bool) {
	switch list := value.(type) {
	case []string:
		return append([]string(nil), list...), true
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, text)
		}
		return out, true
	default:
		return nil, false
	}
}

func numberValueGraph(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	default:
		return 0, false
	}
}
