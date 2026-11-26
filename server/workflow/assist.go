package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// AssistNode、AssistEdge 为与大模型交换的精简流程图：去掉坐标和退回展示线，连线按起止节点识别，
// 模型只需关心结构和配置，坐标和连线ID由服务端补齐
type AssistNode struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Name       string          `json:"name,omitempty"`
	Properties json.RawMessage `json:"properties,omitempty"`
}

type AssistEdge struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Label     string `json:"label,omitempty"`
	Condition string `json:"condition,omitempty"`
	IsDefault bool   `json:"isDefault,omitempty"`
}

type AssistGraph struct {
	Nodes []AssistNode `json:"nodes"`
	Edges []AssistEdge `json:"edges"`
}

// AssistOutput 为模型按约定返回的 JSON，Form 为空表示表单不变
type AssistOutput struct {
	Reply string      `json:"reply"`
	Graph AssistGraph `json:"graph"`
	Form  *FormSchema `json:"form"`
}

// AssistResult 为可以直接载入设计器的方案，Problems 为仍未通过完整校验的问题
type AssistResult struct {
	Reply    string      `json:"reply"`
	Graph    *Graph      `json:"graph"`
	Form     *FormSchema `json:"form"`
	Problems []Problem   `json:"problems"`
}

// AssistError 为模型输出的结构错误（格式、节点类型、连线端点等），交给模型修正后重试
type AssistError struct {
	Issues []string
}

func (e *AssistError) Error() string {
	return "AI 输出的流程图无效：" + strings.Join(e.Issues, "；")
}

const maxAssistReplyRunes = 500

// 新节点的布局间距，与设计器默认流程图一致
const (
	layoutStartX = 160
	layoutStartY = 200
	layoutGapX   = 200
	layoutGapY   = 120
)

// CompactGraph 把设计器的流程图转为发给模型的精简结构，只保留参与流转的连线
func CompactGraph(g *Graph) AssistGraph {
	out := AssistGraph{Nodes: make([]AssistNode, 0, len(g.Nodes)), Edges: []AssistEdge{}}
	for _, n := range g.Nodes {
		an := AssistNode{ID: n.ID, Type: n.Type, Name: textValue(n.Text)}
		if props, _ := json.Marshal(n.Properties); string(props) != "{}" {
			an.Properties = props
		}
		out.Nodes = append(out.Nodes, an)
	}
	for _, e := range g.Edges {
		if e.Type != EdgeFlow {
			continue
		}
		out.Edges = append(out.Edges, AssistEdge{Source: e.SourceNodeID, Target: e.TargetNodeID, Label: e.Label(),
			Condition: e.Properties.Condition, IsDefault: e.Properties.IsDefault})
	}
	return out
}

// ParseAssistOutput 从模型回复中取出 JSON，兼容代码块包裹、前后附带说明文字和 <think> 思考内容
func ParseAssistOutput(text string) (*AssistOutput, error) {
	if i := strings.LastIndex(text, "</think>"); i >= 0 {
		text = text[i+len("</think>"):]
	}
	start, end := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
	if start < 0 || end < start {
		return nil, &AssistError{Issues: []string{"回复中没有 JSON 对象，请只输出约定格式的 JSON"}}
	}
	out := new(AssistOutput)
	if err := json.Unmarshal([]byte(text[start:end+1]), out); err != nil {
		return nil, &AssistError{Issues: []string{"JSON 格式错误：" + firstLine(err.Error())}}
	}
	out.Reply = strings.TrimSpace(out.Reply)
	if r := []rune(out.Reply); len(r) > maxAssistReplyRunes {
		out.Reply = string(r[:maxAssistReplyRunes]) + "…"
	}
	return out, nil
}

// ReviewAssist 把模型输出转为设计器使用的流程图和表单：结构错误返回 *AssistError，
// 能载入设计器但未通过完整校验的问题放在 Problems 中。cur、curRaw、curForm 为提问时设计器中的流程
func (s *Service) ReviewAssist(a Actor, cur *Graph, curRaw string, curForm *FormSchema, text string) (*AssistResult, error) {
	out, err := ParseAssistOutput(text)
	if err != nil {
		return nil, err
	}
	g, err := buildAssistGraph(out.Graph, cur)
	if err != nil {
		return nil, err
	}
	form := curForm
	if out.Form != nil {
		if err := out.Form.Check(); err != nil {
			return nil, &AssistError{Issues: []string{"表单：" + err.Error()}}
		}
		form = out.Form
	}
	graphRaw, _ := json.Marshal(g)
	if err := checkHTTPNodes(a, curRaw, string(graphRaw)); err != nil {
		return nil, &AssistError{Issues: []string{"当前用户不是超级管理员，不能新增或修改 HTTP 节点，已有的 HTTP 节点必须原样保留"}}
	}
	formRaw, _ := json.Marshal(form)
	probs, err := s.validate(string(graphRaw), string(formRaw))
	if err != nil {
		return nil, err
	}
	if probs == nil {
		probs = []Problem{}
	}
	return &AssistResult{Reply: out.Reply, Graph: g, Form: form, Problems: probs}, nil
}

// buildAssistGraph 校验精简流程图的结构并转为设计器的图数据：已有节点保留坐标，已有连线保留ID，新节点自动排布
func buildAssistGraph(in AssistGraph, cur *Graph) (*Graph, error) {
	switch {
	case len(in.Nodes) == 0:
		return nil, &AssistError{Issues: []string{"graph.nodes 不能为空，请输出修改后的完整流程图"}}
	case len(in.Nodes) > maxNodes || len(in.Edges) > maxEdges:
		return nil, &AssistError{Issues: []string{fmt.Sprintf("流程最多%d个节点、%d条连线", maxNodes, maxEdges)}}
	}
	var issues []string
	fail := func(format string, args ...any) {
		issues = append(issues, fmt.Sprintf(format, args...))
	}
	old := map[string]*Node{}
	for i := range cur.Nodes {
		old[cur.Nodes[i].ID] = &cur.Nodes[i]
	}
	oldEdges := map[[2]string]string{}
	for _, e := range cur.Edges {
		if e.Type == EdgeFlow {
			oldEdges[[2]string{e.SourceNodeID, e.TargetNodeID}] = e.ID
		}
	}

	g := &Graph{Nodes: make([]Node, 0, len(in.Nodes)), Edges: make([]Edge, 0, len(in.Edges))}
	ids := map[string]bool{}
	for _, an := range in.Nodes {
		id := strings.TrimSpace(an.ID)
		switch {
		case !elementIDPattern.MatchString(id):
			fail("节点ID「%s」无效，只能包含字母、数字、下划线和连字符，最多64个字符", an.ID)
			continue
		case ids[id]:
			fail("节点ID「%s」重复", id)
			continue
		}
		ids[id] = true
		if _, ok := nodeTypeNames[an.Type]; !ok {
			fail("节点「%s」的类型「%s」不存在，只能使用 %s", id, an.Type, strings.Join(nodeTypeList(), "、"))
			continue
		}
		props, err := decodeNodeProps(an.Properties)
		if err != nil {
			fail("节点「%s」的 properties 无效：%s", id, err.Error())
			continue
		}
		name := strings.TrimSpace(an.Name)
		if utf8.RuneCountInString(name) > 32 {
			fail("节点「%s」的名称不能超过32个字符", id)
			continue
		}
		n := Node{ID: id, Type: an.Type, Properties: props}
		if name != "" {
			n.Text = jsonString(name)
		}
		if o := old[id]; o != nil {
			n.X, n.Y = o.X, o.Y
		}
		g.Nodes = append(g.Nodes, n)
	}

	pairs := map[[2]string]bool{}
	used := map[string]bool{}
	for i, ae := range in.Edges {
		key := [2]string{strings.TrimSpace(ae.Source), strings.TrimSpace(ae.Target)}
		switch {
		case !ids[key[0]] || !ids[key[1]]:
			fail("第%d条连线（%s → %s）引用了不存在的节点", i+1, ae.Source, ae.Target)
			continue
		case key[0] == key[1]:
			fail("第%d条连线的起点和终点都是「%s」", i+1, key[0])
			continue
		case pairs[key]:
			fail("「%s」到「%s」有重复连线", key[0], key[1])
			continue
		}
		pairs[key] = true
		e := Edge{ID: oldEdges[key], Type: EdgeFlow, SourceNodeID: key[0], TargetNodeID: key[1],
			Properties: EdgeProps{Condition: strings.TrimSpace(ae.Condition), IsDefault: ae.IsDefault}}
		if e.Properties.IsDefault {
			e.Properties.Condition = ""
		}
		label := strings.TrimSpace(ae.Label)
		if label == "" && e.Properties.IsDefault {
			label = "默认"
		}
		if label != "" {
			e.Text = jsonString(label)
		}
		used[e.ID] = e.ID != ""
		g.Edges = append(g.Edges, e)
	}
	if len(issues) > 0 {
		return nil, &AssistError{Issues: issues}
	}
	seq := 0
	for i := range g.Edges {
		for g.Edges[i].ID == "" {
			seq++
			if id := fmt.Sprintf("e_ai%d", seq); !used[id] {
				g.Edges[i].ID = id
			}
		}
	}
	layoutAssist(g, old)
	return g, nil
}

func nodeTypeList() []string {
	out := make([]string, 0, len(nodeTypeNames))
	for t := range nodeTypeNames {
		out = append(out, t)
	}
	slices.Sort(out)
	return out
}

// decodeNodeProps 拒绝未定义的属性，避免模型编造的配置被静默丢弃
func decodeNodeProps(raw json.RawMessage) (NodeProps, error) {
	var p NodeProps
	if len(raw) == 0 || string(raw) == "null" {
		return p, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, errors.New(strings.TrimPrefix(firstLine(err.Error()), "json: "))
	}
	return p, nil
}

func jsonString(s string) json.RawMessage {
	raw, _ := json.Marshal(s)
	return raw
}

// layoutAssist 为新节点安排坐标。大部分节点都是新增时整体按层级重新排布；
// 否则保留原有节点的位置，新节点放在上游节点右侧，插入到已有节点之间时把右侧的节点整体后移
func layoutAssist(g *Graph, old map[string]*Node) {
	kept := 0
	for _, n := range g.Nodes {
		if old[n.ID] != nil {
			kept++
		}
	}
	if kept*2 < len(g.Nodes) {
		layoutLayers(g)
		return
	}
	nodes := map[string]*Node{}
	placed := map[string]bool{}
	for i := range g.Nodes {
		nodes[g.Nodes[i].ID] = &g.Nodes[i]
		placed[g.Nodes[i].ID] = old[g.Nodes[i].ID] != nil
	}
	in, out := flowAdjacency(g)
	for _, id := range flowOrder(g, in, out) {
		if placed[id] {
			continue
		}
		n := nodes[id]
		var preds, succs []*Node
		for _, p := range in[id] {
			if placed[p] {
				preds = append(preds, nodes[p])
			}
		}
		for _, s := range out[id] {
			if placed[s] {
				succs = append(succs, nodes[s])
			}
		}
		switch {
		case len(preds) > 0:
			n.X, n.Y = maxX(preds)+layoutGapX, avgY(preds)
			makeRoom(g, nodes, placed, out, id, n.X)
		case len(succs) > 0:
			n.X, n.Y = minX(succs)-layoutGapX, avgY(succs)
		default:
			n.X, n.Y = layoutStartX, layoutStartY
			for _, o := range g.Nodes {
				if placed[o.ID] {
					n.X = math.Max(n.X, o.X+layoutGapX)
				}
			}
		}
		for i := 0; i < 50 && overlaps(g, placed, n); i++ {
			n.Y += layoutGapY
		}
		placed[id] = true
	}
}

// makeRoom 在 id 下游已排布的节点离得太近时，把 x 右侧的节点整体右移一列
func makeRoom(g *Graph, nodes map[string]*Node, placed map[string]bool, out map[string][]string, id string, x float64) {
	seen := map[string]bool{id: true}
	stack := []string{id}
	closest := math.Inf(1)
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, next := range out[cur] {
			if seen[next] {
				continue
			}
			seen[next] = true
			stack = append(stack, next)
			if placed[next] && nodes[next].X > x-layoutGapX/2 {
				closest = math.Min(closest, nodes[next].X)
			}
		}
	}
	if math.IsInf(closest, 1) || closest >= x+layoutGapX*3/4 {
		return
	}
	shift := x + layoutGapX - closest
	for i := range g.Nodes {
		if n := &g.Nodes[i]; n.ID != id && placed[n.ID] && n.X >= closest {
			n.X += shift
		}
	}
}

func overlaps(g *Graph, placed map[string]bool, n *Node) bool {
	for _, o := range g.Nodes {
		if o.ID != n.ID && placed[o.ID] && math.Abs(o.X-n.X) < layoutGapX/2 && math.Abs(o.Y-n.Y) < layoutGapY*2/3 {
			return true
		}
	}
	return false
}

// layoutLayers 按到开始节点的最长路径分层，同层节点按上游节点的平均高度排序后纵向居中排列
func layoutLayers(g *Graph) {
	in, out := flowAdjacency(g)
	order := flowOrder(g, in, out)
	rank := map[string]int{}
	for _, id := range order {
		for _, s := range out[id] {
			rank[s] = max(rank[s], rank[id]+1)
		}
	}
	nodes := map[string]*Node{}
	for i := range g.Nodes {
		nodes[g.Nodes[i].ID] = &g.Nodes[i]
	}
	layers := map[int][]string{}
	top := 0
	for _, id := range order {
		layers[rank[id]] = append(layers[rank[id]], id)
		top = max(top, rank[id])
	}
	index := map[string]int{}
	for i, id := range order {
		index[id] = i
	}
	for r := 0; r <= top; r++ {
		layer := layers[r]
		weight := map[string]float64{}
		for _, id := range layer {
			var preds []*Node
			for _, p := range in[id] {
				if rank[p] < r {
					preds = append(preds, nodes[p])
				}
			}
			weight[id] = layoutStartY
			if len(preds) > 0 {
				weight[id] = avgY(preds)
			}
		}
		slices.SortStableFunc(layer, func(a, b string) int {
			if weight[a] != weight[b] {
				return int(math.Copysign(1, weight[a]-weight[b]))
			}
			return index[a] - index[b]
		})
		for i, id := range layer {
			nodes[id].X = float64(layoutStartX + r*layoutGapX)
			nodes[id].Y = layoutStartY + (float64(i)-float64(len(layer)-1)/2)*layoutGapY
		}
	}
}

func flowAdjacency(g *Graph) (in, out map[string][]string) {
	in, out = map[string][]string{}, map[string][]string{}
	for _, e := range g.Edges {
		if e.Type == EdgeFlow {
			out[e.SourceNodeID] = append(out[e.SourceNodeID], e.TargetNodeID)
			in[e.TargetNodeID] = append(in[e.TargetNodeID], e.SourceNodeID)
		}
	}
	return in, out
}

// flowOrder 返回拓扑序，环路中的节点按原顺序排在最后
func flowOrder(g *Graph, in, out map[string][]string) []string {
	indeg := map[string]int{}
	var queue, order []string
	for _, n := range g.Nodes {
		if indeg[n.ID] = len(in[n.ID]); indeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		for _, s := range out[id] {
			if indeg[s]--; indeg[s] == 0 {
				queue = append(queue, s)
			}
		}
	}
	for _, n := range g.Nodes {
		if indeg[n.ID] > 0 {
			order = append(order, n.ID)
		}
	}
	return order
}

func maxX(ns []*Node) float64 {
	v := math.Inf(-1)
	for _, n := range ns {
		v = math.Max(v, n.X)
	}
	return v
}

func minX(ns []*Node) float64 {
	v := math.Inf(1)
	for _, n := range ns {
		v = math.Min(v, n.X)
	}
	return v
}

func avgY(ns []*Node) float64 {
	sum := 0.0
	for _, n := range ns {
		sum += n.Y
	}
	return sum / float64(len(ns))
}
