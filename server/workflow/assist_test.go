package workflow

import (
	"errors"
	"strings"
	"testing"
)

func assistBase(t *testing.T) (*Graph, *FormSchema) {
	t.Helper()
	g, err := ParseGraph(defaultGraph)
	if err != nil {
		t.Fatal(err)
	}
	return g, &FormSchema{Fields: []FormField{}}
}

func nodeByID(g *Graph, id string) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return &g.Nodes[i]
		}
	}
	return nil
}

func TestCompactGraphDropsLayoutAndRejectEdges(t *testing.T) {
	g, _ := assistBase(t)
	g.Edges = append(g.Edges, Edge{ID: "r_approve_start", Type: EdgeReject, SourceNodeID: "approve", TargetNodeID: "start"})
	c := CompactGraph(g)
	if len(c.Nodes) != 3 || c.Nodes[1].Name != "审批" || !strings.Contains(string(c.Nodes[1].Properties), `"deptLeader"`) {
		t.Fatalf("nodes = %+v", c.Nodes)
	}
	if c.Nodes[0].Properties != nil {
		t.Fatalf("empty properties should be omitted: %s", c.Nodes[0].Properties)
	}
	if len(c.Edges) != 2 || c.Edges[1].Label != "通过" || c.Edges[1].Source != "approve" {
		t.Fatalf("edges = %+v", c.Edges)
	}
}

func TestParseAssistOutputTolerance(t *testing.T) {
	text := "<think>先想想 {不是JSON}</think>好的，方案如下：\n```json\n" +
		`{"reply":"已添加财务审批","graph":{"nodes":[{"id":"start","type":"wf-start"}],"edges":[]}}` + "\n```"
	out, err := ParseAssistOutput(text)
	if err != nil || out.Reply != "已添加财务审批" || len(out.Graph.Nodes) != 1 || out.Form != nil {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
	var aerr *AssistError
	if _, err := ParseAssistOutput("抱歉，我不明白"); !errors.As(err, &aerr) {
		t.Fatalf("plain text err = %v", err)
	}
	if _, err := ParseAssistOutput(`{"graph": {"nodes": [}`); !errors.As(err, &aerr) || !strings.Contains(err.Error(), "JSON 格式错误") {
		t.Fatalf("broken json err = %v", err)
	}
}

func TestBuildAssistGraphReportsStructuralIssues(t *testing.T) {
	cur, _ := assistBase(t)
	_, err := buildAssistGraph(AssistGraph{
		Nodes: []AssistNode{
			{ID: "start", Type: "wf-start"},
			{ID: "start", Type: "wf-approve"},
			{ID: "notify", Type: "wf-notify"},
			{ID: "bad id", Type: "wf-success"},
			{ID: "a", Type: "wf-approve", Properties: []byte(`{"approvers":[1]}`)},
			{ID: "ok", Type: "wf-success"},
		},
		Edges: []AssistEdge{
			{Source: "start", Target: "ghost"},
			{Source: "ok", Target: "ok"},
			{Source: "start", Target: "ok"},
			{Source: "start", Target: "ok"},
		},
	}, cur)
	var aerr *AssistError
	if !errors.As(err, &aerr) {
		t.Fatalf("err = %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"节点ID「start」重复", "类型「wf-notify」不存在", "节点ID「bad id」无效", `unknown field "approvers"`,
		"引用了不存在的节点", "起点和终点都是「ok」", "重复连线"} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in %s", want, msg)
		}
	}
	if _, err := buildAssistGraph(AssistGraph{}, cur); !errors.As(err, &aerr) {
		t.Fatalf("empty graph err = %v", err)
	}
}

// 在「审批 → 成功」之间插入节点：原节点保留坐标和连线ID，下游节点后移让出位置
func TestBuildAssistGraphKeepsLayoutAndInsertsNode(t *testing.T) {
	cur, _ := assistBase(t)
	g, err := buildAssistGraph(AssistGraph{
		Nodes: []AssistNode{
			{ID: "start", Type: "wf-start", Name: "开始"},
			{ID: "approve", Type: "wf-approve", Name: "审批", Properties: []byte(`{"approverType":"deptLeader","deptLevel":1}`)},
			{ID: "finance", Type: "wf-approve", Name: "财务审批", Properties: []byte(`{"approverType":"role","roleIds":[3]}`)},
			{ID: "success", Type: "wf-success", Name: "成功"},
		},
		Edges: []AssistEdge{
			{Source: "start", Target: "approve"},
			{Source: "approve", Target: "finance", Label: "通过"},
			{Source: "finance", Target: "success"},
		},
	}, cur)
	if err != nil {
		t.Fatal(err)
	}
	start, approve, finance, success := nodeByID(g, "start"), nodeByID(g, "approve"), nodeByID(g, "finance"), nodeByID(g, "success")
	if start.X != 160 || approve.X != 400 || approve.Y != 200 {
		t.Fatalf("kept nodes moved: start=%v approve=%v", start, approve)
	}
	if finance.X != approve.X+layoutGapX || finance.Y != approve.Y {
		t.Fatalf("finance = (%v,%v)", finance.X, finance.Y)
	}
	if success.X < finance.X+layoutGapX {
		t.Fatalf("success was not shifted: %v", success.X)
	}
	if g.Edges[0].ID != "e1" || g.Edges[1].ID == "e2" || !strings.HasPrefix(g.Edges[1].ID, "e_ai") {
		t.Fatalf("edge ids = %s %s", g.Edges[0].ID, g.Edges[1].ID)
	}
	if finance.Name() != "财务审批" || len(finance.Properties.RoleIDs) != 1 {
		t.Fatalf("finance = %+v", finance)
	}
}

func TestBuildAssistGraphLayoutsNewFlowInLayers(t *testing.T) {
	g, err := buildAssistGraph(AssistGraph{
		Nodes: []AssistNode{
			{ID: "s", Type: "wf-start"}, {ID: "d", Type: "wf-decision"}, {ID: "a", Type: "wf-approve"},
			{ID: "b", Type: "wf-approve"}, {ID: "ok", Type: "wf-success"},
		},
		Edges: []AssistEdge{
			{Source: "s", Target: "d"}, {Source: "d", Target: "a", Condition: "days > 3"},
			{Source: "d", Target: "b", IsDefault: true, Condition: "ignored"}, {Source: "a", Target: "ok"}, {Source: "b", Target: "ok"},
		},
	}, &Graph{})
	if err != nil {
		t.Fatal(err)
	}
	a, b, ok := nodeByID(g, "a"), nodeByID(g, "b"), nodeByID(g, "ok")
	if a.X != b.X || a.Y == b.Y || ok.X <= a.X || nodeByID(g, "s").X != layoutStartX {
		t.Fatalf("layout a=(%v,%v) b=(%v,%v) ok=%v", a.X, a.Y, b.X, b.Y, ok.X)
	}
	if def := g.Edges[2]; def.Properties.Condition != "" || def.Label() != "默认" {
		t.Fatalf("default edge = %+v", def)
	}
}

func TestReviewAssistValidatesAndGuardsHTTP(t *testing.T) {
	s, _ := newTestService(t)
	cur, form := assistBase(t)
	curRaw := encode(cur)
	good := `{"reply":"按金额分流","graph":{"nodes":[
		{"id":"start","type":"wf-start","name":"开始"},
		{"id":"check","type":"wf-decision","name":"金额判断"},
		{"id":"approve","type":"wf-approve","name":"审批","properties":{"approverType":"deptLeader","deptLevel":1}},
		{"id":"success","type":"wf-success","name":"成功"}],
		"edges":[{"source":"start","target":"check"},{"source":"check","target":"approve","condition":"amount > 1000","label":"金额 > 1000"},
		{"source":"check","target":"success","isDefault":true},{"source":"approve","target":"success"}]},
		"form":{"fields":[{"key":"amount","label":"金额","type":"number","required":true}]}}`
	res, err := s.ReviewAssist(Actor{UserID: 2}, cur, curRaw, form, good)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 0 || len(res.Form.Fields) != 1 || res.Reply != "按金额分流" {
		t.Fatalf("result = %+v", res)
	}

	// 条件引用了不存在的字段：结构正确，作为校验问题返回
	noField := strings.Replace(good, `"form":{"fields":[{"key":"amount","label":"金额","type":"number","required":true}]}`, `"form":null`, 1)
	res, err = s.ReviewAssist(Actor{UserID: 2}, cur, curRaw, form, noField)
	if err != nil || len(res.Problems) == 0 || res.Problems[0].EdgeID == "" {
		t.Fatalf("problems = %+v, err = %v", res, err)
	}

	withHTTP := `{"reply":"","graph":{"nodes":[{"id":"start","type":"wf-start"},{"id":"h","type":"wf-http","properties":{"method":"GET","url":"https://example.com"}},
		{"id":"ok","type":"wf-success"}],"edges":[{"source":"start","target":"h"},{"source":"h","target":"ok"}]}}`
	var aerr *AssistError
	if _, err := s.ReviewAssist(Actor{UserID: 2}, cur, curRaw, form, withHTTP); !errors.As(err, &aerr) || !strings.Contains(err.Error(), "HTTP") {
		t.Fatalf("non-admin http err = %v", err)
	}
	if _, err := s.ReviewAssist(Actor{UserID: 1, Admin: true}, cur, curRaw, form, withHTTP); err != nil {
		t.Fatalf("admin http err = %v", err)
	}
	badForm := strings.Replace(good, `"key":"amount"`, `"key":"form"`, 1)
	if _, err := s.ReviewAssist(Actor{UserID: 1, Admin: true}, cur, curRaw, form, badForm); !errors.As(err, &aerr) || !strings.Contains(err.Error(), "保留字") {
		t.Fatalf("bad form err = %v", err)
	}
}

// 非超级管理员保存由 AI 原样保留的 HTTP 节点时，空数组与未填写的属性视为未修改
func TestCheckHTTPNodesIgnoresEmptyArrays(t *testing.T) {
	old := `{"nodes":[{"id":"h","type":"wf-http","properties":{"method":"GET","url":"https://example.com","headers":[]}}],"edges":[]}`
	same := `{"nodes":[{"id":"h","type":"wf-http","properties":{"method":"GET","url":"https://example.com"}}],"edges":[]}`
	changed := `{"nodes":[{"id":"h","type":"wf-http","properties":{"method":"POST","url":"https://example.com"}}],"edges":[]}`
	if err := checkHTTPNodes(Actor{UserID: 2}, old, same); err != nil {
		t.Fatalf("same = %v", err)
	}
	if err := checkHTTPNodes(Actor{UserID: 2}, old, changed); err == nil {
		t.Fatal("changed http node should be rejected")
	}
}
