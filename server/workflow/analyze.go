package workflow

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxNodes       = 200
	maxEdges       = 400
	maxApprovers   = 50
	maxHTTPTimeout = 30
	maxHTTPBody    = 4096
	maxHeaders     = 10
	maxAssignments = 20
)

var (
	elementIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	headerKeyPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

// Plan 为校验通过的流程图及其结构信息，引擎按它推进实例
type Plan struct {
	Graph *Graph
	Form  *FormSchema
	Nodes map[string]*Node
	Edges map[string]*Edge
	// Out、In 只包含参与流转的连线
	Out   map[string][]*Edge
	In    map[string][]*Edge
	Start string
	// Scope 为节点所在的并行分支路径，每一层形如「并行节点ID:分支连线ID」
	Scope      map[string][]string
	JoinOf     map[string]string
	ParallelOf map[string]string
	Ancestors  map[string]map[string]bool
}

// Analyze 校验流程图，返回所有问题；没有问题时 Plan 可用于运行
func Analyze(g *Graph, form *FormSchema) (*Plan, []Problem) {
	p := &Plan{Graph: g, Form: form, Nodes: map[string]*Node{}, Edges: map[string]*Edge{}, Out: map[string][]*Edge{},
		In: map[string][]*Edge{}, Scope: map[string][]string{}, JoinOf: map[string]string{}, ParallelOf: map[string]string{},
		Ancestors: map[string]map[string]bool{}}
	var probs []Problem
	nodeErr := func(id, format string, args ...any) {
		probs = append(probs, Problem{NodeID: id, Message: fmt.Sprintf(format, args...)})
	}
	edgeErr := func(id, format string, args ...any) {
		probs = append(probs, Problem{EdgeID: id, Message: fmt.Sprintf(format, args...)})
	}

	if len(g.Nodes) > maxNodes || len(g.Edges) > maxEdges {
		return nil, []Problem{{Message: fmt.Sprintf("流程最多%d个节点、%d条连线", maxNodes, maxEdges)}}
	}
	var starts, ends []string
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if !elementIDPattern.MatchString(n.ID) || p.Nodes[n.ID] != nil {
			return nil, []Problem{{Message: "流程图中有无效或重复的节点ID"}}
		}
		if _, ok := nodeTypeNames[n.Type]; !ok {
			return nil, []Problem{{NodeID: n.ID, Message: fmt.Sprintf("不支持的节点类型「%s」", n.Type)}}
		}
		p.Nodes[n.ID] = n
		if utf8.RuneCountInString(n.Name()) > 32 {
			nodeErr(n.ID, "节点「%s」的名称不能超过32个字符", n.Name())
		}
		switch n.Type {
		case NodeStart:
			starts = append(starts, n.ID)
		case NodeSuccess, NodeFail:
			ends = append(ends, n.ID)
		}
	}
	switch {
	case len(starts) == 0:
		probs = append(probs, Problem{Message: "缺少开始节点"})
	case len(starts) > 1:
		for _, id := range starts[1:] {
			nodeErr(id, "只能有一个开始节点")
		}
	}
	if len(ends) == 0 {
		probs = append(probs, Problem{Message: "至少需要一个结束节点（成功或失败）"})
	}

	for i := range g.Edges {
		e := &g.Edges[i]
		if !elementIDPattern.MatchString(e.ID) || p.Edges[e.ID] != nil {
			return nil, []Problem{{Message: "流程图中有无效或重复的连线ID"}}
		}
		p.Edges[e.ID] = e
		if e.Type == EdgeReject {
			continue
		}
		if e.Type != EdgeFlow {
			edgeErr(e.ID, "不支持的连线类型「%s」", e.Type)
			continue
		}
		if p.Nodes[e.SourceNodeID] == nil || p.Nodes[e.TargetNodeID] == nil {
			edgeErr(e.ID, "连线的起点或终点不存在")
			continue
		}
		if e.SourceNodeID == e.TargetNodeID {
			edgeErr(e.ID, "节点不能连向自己")
			continue
		}
		dup := slices.ContainsFunc(p.Out[e.SourceNodeID], func(o *Edge) bool { return o.TargetNodeID == e.TargetNodeID })
		if dup {
			edgeErr(e.ID, "「%s」到「%s」之间有重复连线", p.Nodes[e.SourceNodeID].Name(), p.Nodes[e.TargetNodeID].Name())
			continue
		}
		p.Out[e.SourceNodeID] = append(p.Out[e.SourceNodeID], e)
		p.In[e.TargetNodeID] = append(p.In[e.TargetNodeID], e)
	}
	if len(starts) > 0 {
		p.Start = starts[0]
	}

	for _, n := range g.Nodes {
		out, in := len(p.Out[n.ID]), len(p.In[n.ID])
		name := n.Name()
		switch n.Type {
		case NodeStart:
			if in > 0 {
				nodeErr(n.ID, "开始节点不能有进入的连线")
			}
			if out != 1 {
				nodeErr(n.ID, "开始节点需要且只能有一条出线")
			}
		case NodeSuccess, NodeFail:
			if out > 0 {
				nodeErr(n.ID, "结束节点「%s」不能有出线", name)
			}
		case NodeApprove, NodeHTTP, NodeScript:
			if out != 1 {
				nodeErr(n.ID, "「%s」需要且只能有一条出线，需要分支时请使用决策或并行节点", name)
			}
		case NodeDecision, NodeParallel:
			if out < 2 {
				nodeErr(n.ID, "%s节点「%s」至少需要两条出线", nodeTypeNames[n.Type], name)
			}
		case NodeJoin:
			if in < 2 {
				nodeErr(n.ID, "合并节点「%s」至少需要两条进入的连线", name)
			}
			if out != 1 {
				nodeErr(n.ID, "合并节点「%s」需要且只能有一条出线", name)
			}
		}
	}

	order, cyclic := p.topoOrder()
	if len(cyclic) > 0 {
		nodeErr(cyclic[0], "流程连线形成了环路（涉及「%s」），需要重新处理时请在审批节点配置退回", p.Nodes[cyclic[0]].Name())
		return nil, probs
	}

	reachable := p.reach(p.Start, func(id string) []string {
		var next []string
		for _, e := range p.Out[id] {
			next = append(next, e.TargetNodeID)
		}
		return next
	})
	canEnd := map[string]bool{}
	for _, id := range ends {
		for k := range p.reach(id, func(id string) []string {
			var prev []string
			for _, e := range p.In[id] {
				prev = append(prev, e.SourceNodeID)
			}
			return prev
		}) {
			canEnd[k] = true
		}
	}
	for _, n := range g.Nodes {
		if p.Start != "" && !reachable[n.ID] {
			nodeErr(n.ID, "「%s」无法从开始节点到达", n.Name())
		} else if len(ends) > 0 && !canEnd[n.ID] {
			nodeErr(n.ID, "「%s」无法到达结束节点", n.Name())
		}
	}

	for _, id := range order {
		anc := map[string]bool{}
		for _, e := range p.In[id] {
			anc[e.SourceNodeID] = true
			for k := range p.Ancestors[e.SourceNodeID] {
				anc[k] = true
			}
		}
		p.Ancestors[id] = anc
	}
	probs = append(probs, p.analyzeScopes(order, reachable)...)

	varsSample := map[string]any{}
	for _, n := range g.Nodes {
		switch n.Type {
		case NodeScript:
			for _, a := range n.Properties.Assignments {
				varsSample[strings.TrimSpace(a.Var)] = nil
			}
		case NodeHTTP:
			if v := strings.TrimSpace(n.Properties.ResultVar); v != "" {
				varsSample[v] = map[string]any{"status": float64(0), "ok": false, "body": nil}
			}
		}
	}
	env := buildEnv(form, nil, varsSample, map[string]any{"id": float64(0), "deptId": float64(0), "name": ""})
	for i := range g.Nodes {
		probs = append(probs, p.checkNode(&g.Nodes[i], form, env)...)
	}
	if len(probs) > 0 {
		return nil, probs
	}
	return p, nil
}

func (p *Plan) topoOrder() (order, cyclic []string) {
	indeg := map[string]int{}
	for _, n := range p.Graph.Nodes {
		indeg[n.ID] = len(p.In[n.ID])
	}
	var queue []string
	for _, n := range p.Graph.Nodes {
		if indeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		for _, e := range p.Out[id] {
			if indeg[e.TargetNodeID]--; indeg[e.TargetNodeID] == 0 {
				queue = append(queue, e.TargetNodeID)
			}
		}
	}
	for _, n := range p.Graph.Nodes {
		if indeg[n.ID] > 0 {
			cyclic = append(cyclic, n.ID)
		}
	}
	return order, cyclic
}

func (p *Plan) reach(from string, next func(string) []string) map[string]bool {
	seen := map[string]bool{}
	if from == "" {
		return seen
	}
	stack := []string{from}
	seen[from] = true
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, n := range next(id) {
			if !seen[n] {
				seen[n] = true
				stack = append(stack, n)
			}
		}
	}
	return seen
}

// analyzeScopes 要求并行与合并成对嵌套：并行节点的每条出线开启一个分支，分支只能在对应的合并节点汇合
func (p *Plan) analyzeScopes(order []string, reachable map[string]bool) []Problem {
	var probs []Problem
	for _, id := range order {
		if !reachable[id] {
			continue
		}
		n := p.Nodes[id]
		if id == p.Start {
			p.Scope[id] = nil
			continue
		}
		var candidates [][]string
		for _, e := range p.In[id] {
			parent, ok := p.Scope[e.SourceNodeID]
			if !ok {
				continue
			}
			c := slices.Clone(parent)
			if p.Nodes[e.SourceNodeID].Type == NodeParallel {
				c = append(c, e.SourceNodeID+":"+e.ID)
			}
			candidates = append(candidates, c)
		}
		if len(candidates) == 0 {
			continue
		}
		if n.Type == NodeJoin {
			var parallel string
			var rest []string
			ok := true
			for i, c := range candidates {
				if len(c) == 0 {
					ok = false
					break
				}
				top := strings.SplitN(c[len(c)-1], ":", 2)[0]
				if i == 0 {
					parallel, rest = top, c[:len(c)-1]
				} else if top != parallel || !slices.Equal(rest, c[:len(c)-1]) {
					ok = false
					break
				}
			}
			if !ok {
				probs = append(probs, Problem{NodeID: id, Message: fmt.Sprintf("合并节点「%s」只能汇合同一个并行节点的分支", n.Name())})
				p.Scope[id] = candidates[0]
				continue
			}
			if other, dup := p.JoinOf[parallel]; dup && other != id {
				probs = append(probs, Problem{NodeID: id, Message: fmt.Sprintf("并行节点「%s」的分支只能在一个合并节点汇合", p.Nodes[parallel].Name())})
			}
			p.JoinOf[parallel] = id
			p.ParallelOf[id] = parallel
			p.Scope[id] = rest
			continue
		}
		for _, c := range candidates[1:] {
			if !slices.Equal(c, candidates[0]) {
				probs = append(probs, Problem{NodeID: id, Message: fmt.Sprintf("「%s」连接了不同的并行分支，请先用合并节点汇合", n.Name())})
				break
			}
		}
		p.Scope[id] = candidates[0]
		if (n.Type == NodeSuccess || n.Type == NodeFail) && len(candidates[0]) > 0 {
			probs = append(probs, Problem{NodeID: id, Message: "并行分支内不能直接结束，请先用合并节点汇合"})
		}
	}
	for _, n := range p.Graph.Nodes {
		if n.Type == NodeParallel && reachable[n.ID] && p.JoinOf[n.ID] == "" {
			probs = append(probs, Problem{NodeID: n.ID, Message: fmt.Sprintf("并行节点「%s」缺少对应的合并节点", n.Name())})
		}
	}
	return probs
}

func (p *Plan) checkNode(n *Node, form *FormSchema, env map[string]any) []Problem {
	var probs []Problem
	fail := func(format string, args ...any) {
		probs = append(probs, Problem{NodeID: n.ID, Message: fmt.Sprintf(format, args...)})
	}
	name := n.Name()
	props := &n.Properties
	switch n.Type {
	case NodeApprove:
		switch props.ApproverType {
		case ApproverUser:
			if len(props.UserIDs) == 0 {
				fail("审批节点「%s」请选择审批人", name)
			}
		case ApproverRole:
			if len(props.RoleIDs) == 0 {
				fail("审批节点「%s」请选择审批角色", name)
			}
		case ApproverDeptLeader:
			if props.DeptLevel < 0 || props.DeptLevel > 5 {
				fail("审批节点「%s」的部门层级应为1-5", name)
			}
		case ApproverInitiatorSelect, ApproverInitiator:
		case "":
			fail("审批节点「%s」请设置审批人", name)
		default:
			fail("审批节点「%s」的审批人类型无效", name)
		}
		if len(props.UserIDs) > maxApprovers || len(props.RoleIDs) > maxApprovers {
			fail("审批节点「%s」的审批人不能超过%d个", name, maxApprovers)
		}
		if props.Mode != "" && props.Mode != ModeAny && props.Mode != ModeAll && props.Mode != ModeSequential {
			fail("审批节点「%s」的多人审批方式无效", name)
		}
		if props.TimeoutHours < 0 || props.TimeoutHours > 720 {
			fail("审批节点「%s」的超时时间应为0-720小时", name)
		}
		if a := props.TimeoutAction; a != "" && a != TimeoutNone && a != TimeoutPass && a != TimeoutReject {
			fail("审批节点「%s」的超时处理方式无效", name)
		}
		if a := props.EmptyPolicy; a != "" && a != EmptyToAdmin && a != EmptyPass {
			fail("审批节点「%s」找不到审批人时的处理方式无效", name)
		}
		for _, t := range props.ReturnTargets {
			target := p.Nodes[t]
			if target == nil || target.Type != NodeApprove || !p.Ancestors[n.ID][t] {
				fail("审批节点「%s」的退回目标必须是它之前的审批节点", name)
				break
			}
		}
	case NodeDecision:
		defaults := 0
		for _, e := range p.Out[n.ID] {
			if e.Properties.IsDefault {
				defaults++
				continue
			}
			if strings.TrimSpace(e.Properties.Condition) == "" {
				probs = append(probs, Problem{EdgeID: e.ID, NodeID: n.ID,
					Message: fmt.Sprintf("决策节点「%s」通往「%s」的分支缺少条件", name, p.Nodes[e.TargetNodeID].Name())})
				continue
			}
			if _, err := compileExpr(e.Properties.Condition, env, true); err != nil {
				probs = append(probs, Problem{EdgeID: e.ID, NodeID: n.ID, Message: fmt.Sprintf("决策节点「%s」的%s", name, err.Error())})
			}
		}
		if defaults != 1 && len(p.Out[n.ID]) >= 2 {
			fail("决策节点「%s」需要且只能有一条默认分支（条件都不满足时走默认分支）", name)
		}
	case NodeHTTP:
		m := strings.ToUpper(props.Method)
		if m != "GET" && m != "POST" && m != "PUT" {
			fail("HTTP 节点「%s」的请求方法只能是 GET、POST 或 PUT", name)
		}
		if u, err := url.Parse(strings.TrimSpace(props.URL)); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			fail("HTTP 节点「%s」的地址应以 http:// 或 https:// 开头", name)
		}
		if props.TimeoutSec < 0 || props.TimeoutSec > maxHTTPTimeout {
			fail("HTTP 节点「%s」的超时应为1-%d秒", name, maxHTTPTimeout)
		}
		if len(props.Body) > maxHTTPBody {
			fail("HTTP 节点「%s」的请求体不能超过%d字节", name, maxHTTPBody)
		}
		if len(props.Headers) > maxHeaders {
			fail("HTTP 节点「%s」的请求头不能超过%d个", name, maxHeaders)
		}
		for _, h := range props.Headers {
			if !headerKeyPattern.MatchString(h.Key) || strings.ContainsAny(h.Value, "\r\n") {
				fail("HTTP 节点「%s」的请求头「%s」无效", name, h.Key)
				break
			}
		}
		probs = append(probs, checkVarName(n.ID, name, props.ResultVar, form)...)
	case NodeScript:
		if len(props.Assignments) == 0 {
			fail("脚本节点「%s」至少需要一条赋值", name)
		}
		if len(props.Assignments) > maxAssignments {
			fail("脚本节点「%s」的赋值不能超过%d条", name, maxAssignments)
		}
		for _, a := range props.Assignments {
			if ps := checkVarName(n.ID, name, a.Var, form); len(ps) > 0 {
				probs = append(probs, ps...)
				continue
			}
			if _, err := compileExpr(a.Expr, env, false); err != nil {
				fail("脚本节点「%s」中变量「%s」的%s", name, a.Var, err.Error())
			}
		}
	}
	return probs
}

func checkVarName(nodeID, nodeName, v string, form *FormSchema) []Problem {
	v = strings.TrimSpace(v)
	var msg string
	switch {
	case v == "":
		msg = fmt.Sprintf("「%s」请填写结果变量名", nodeName)
	case !identPattern.MatchString(v) || reservedNames[v]:
		msg = fmt.Sprintf("「%s」的变量名「%s」无效，只能包含字母、数字和下划线且以字母开头", nodeName, v)
	case slices.ContainsFunc(form.Fields, func(f FormField) bool { return f.Key == v }):
		msg = fmt.Sprintf("「%s」的变量名「%s」与表单字段重名", nodeName, v)
	}
	if msg == "" {
		return nil
	}
	return []Problem{{NodeID: nodeID, Message: msg}}
}

// ApproversToSelect 返回需要发起人自选审批人的节点
func (p *Plan) ApproversToSelect() []*Node {
	var out []*Node
	for i := range p.Graph.Nodes {
		n := &p.Graph.Nodes[i]
		if n.Type == NodeApprove && n.Properties.ApproverType == ApproverInitiatorSelect {
			out = append(out, n)
		}
	}
	return out
}

func (n *Node) mode() string {
	if n.Properties.Mode == "" {
		return ModeAny
	}
	return n.Properties.Mode
}

func scopeKey(frames []string) string {
	return strings.Join(frames, "/")
}

func splitScope(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "/")
}

// commonScope 返回两个分支路径的公共前缀
func commonScope(a, b []string) []string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	return a[:i]
}

func hasScopePrefix(s, prefix []string) bool {
	return len(s) >= len(prefix) && slices.Equal(s[:len(prefix)], prefix)
}
