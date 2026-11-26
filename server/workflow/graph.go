package workflow

import (
	"encoding/json"
	"strings"
)

// 节点类型，与前端设计器注册的 LogicFlow 节点类型一致
const (
	NodeStart    = "wf-start"
	NodeApprove  = "wf-approve"
	NodeHTTP     = "wf-http"
	NodeScript   = "wf-script"
	NodeSuccess  = "wf-success"
	NodeFail     = "wf-fail"
	NodeDecision = "wf-decision"
	NodeParallel = "wf-parallel"
	NodeJoin     = "wf-join"

	EdgeFlow = "wf-flow"
	// EdgeReject 只用于在图上展示审批节点的退回目标，由节点属性 returnTargets 生成，不参与流转
	EdgeReject = "wf-reject"
)

var nodeTypeNames = map[string]string{
	NodeStart: "开始", NodeApprove: "审批", NodeHTTP: "HTTP", NodeScript: "脚本", NodeSuccess: "成功",
	NodeFail: "失败", NodeDecision: "决策", NodeParallel: "并行", NodeJoin: "合并",
}

// 审批人类型
const (
	ApproverUser            = "user"
	ApproverRole            = "role"
	ApproverDeptLeader      = "deptLeader"
	ApproverInitiatorSelect = "initiatorSelect"
	ApproverInitiator       = "initiator"
)

// 多人审批方式
const (
	ModeAny        = "any"        // 或签：一人通过即可
	ModeAll        = "all"        // 会签：全部通过
	ModeSequential = "sequential" // 依次：按顺序逐个审批
)

// 超时处理
const (
	TimeoutNone   = "none"
	TimeoutPass   = "pass"
	TimeoutReject = "reject"
)

// 找不到审批人时的处理
const (
	EmptyToAdmin = "admin"
	EmptyPass    = "pass"
)

type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

type Node struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	X          float64         `json:"x"`
	Y          float64         `json:"y"`
	Text       json.RawMessage `json:"text,omitempty"`
	Properties NodeProps       `json:"properties"`
}

type Edge struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	SourceNodeID string          `json:"sourceNodeId"`
	TargetNodeID string          `json:"targetNodeId"`
	Text         json.RawMessage `json:"text,omitempty"`
	Properties   EdgeProps       `json:"properties"`
}

type Header struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type Assignment struct {
	Var  string `json:"var"`
	Expr string `json:"expr"`
}

// NodeProps 汇总各类节点的属性，按节点类型取用
type NodeProps struct {
	// 审批节点
	ApproverType         string   `json:"approverType,omitempty"`
	UserIDs              []uint   `json:"userIds,omitempty"`
	RoleIDs              []uint   `json:"roleIds,omitempty"`
	DeptLevel            int      `json:"deptLevel,omitempty"`
	Mode                 string   `json:"mode,omitempty"`
	AllowReject          bool     `json:"allowReject,omitempty"`
	AllowReturnInitiator bool     `json:"allowReturnInitiator,omitempty"`
	ReturnTargets        []string `json:"returnTargets,omitempty"`
	AllowTransfer        bool     `json:"allowTransfer,omitempty"`
	AllowAddSign         bool     `json:"allowAddSign,omitempty"`
	TimeoutHours         float64  `json:"timeoutHours,omitempty"`
	TimeoutAction        string   `json:"timeoutAction,omitempty"`
	EmptyPolicy          string   `json:"emptyPolicy,omitempty"`
	Notify               bool     `json:"notify,omitempty"`
	// HTTP 节点
	Method     string   `json:"method,omitempty"`
	URL        string   `json:"url,omitempty"`
	Headers    []Header `json:"headers,omitempty"`
	Body       string   `json:"body,omitempty"`
	TimeoutSec int      `json:"timeoutSec,omitempty"`
	ResultVar  string   `json:"resultVar,omitempty"`
	// 脚本节点
	Assignments []Assignment `json:"assignments,omitempty"`
}

type EdgeProps struct {
	Condition string `json:"condition,omitempty"`
	IsDefault bool   `json:"isDefault,omitempty"`
}

func ParseGraph(raw string) (*Graph, error) {
	g := new(Graph)
	if strings.TrimSpace(raw) == "" {
		return g, nil
	}
	if err := json.Unmarshal([]byte(raw), g); err != nil {
		return nil, bizErrf("流程图格式错误：%w", err)
	}
	return g, nil
}

// textValue 兼容 LogicFlow 的文本格式：{"value": "..."} 或直接是字符串
func textValue(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var t struct {
		Value string `json:"value"`
	}
	_ = json.Unmarshal(raw, &t)
	return strings.TrimSpace(t.Value)
}

func (n *Node) Name() string {
	if name := textValue(n.Text); name != "" {
		return name
	}
	return nodeTypeNames[n.Type]
}

func (e *Edge) Label() string {
	return textValue(e.Text)
}

// Problem 为一条校验错误，NodeID 或 EdgeID 指向出错的元素，便于设计器高亮
type Problem struct {
	NodeID  string `json:"nodeId,omitempty"`
	EdgeID  string `json:"edgeId,omitempty"`
	Message string `json:"message"`
}

type ValidationError struct {
	Problems []Problem
}

func (e *ValidationError) Error() string {
	msgs := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		msgs = append(msgs, p.Message)
	}
	return "流程校验未通过：" + strings.Join(msgs, "；")
}
