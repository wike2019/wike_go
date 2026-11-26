package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"

	"github.com/wike2019/server/llm"
	"github.com/wike2019/server/model"
	"github.com/wike2019/server/workflow"
)

const (
	maxAssistMessages     = 20
	maxAssistMessageRunes = 4000
	maxAssistHistoryRunes = 16000
	maxAssistOutputRunes  = 60000
	maxAssistUsers        = 200
	// 结构错误最多重试两次；只剩校验问题时重试一次，仍有问题就把问题随方案一起返回
	maxAssistAttempts = 3
)

const assistSystemPrompt = `你是工作流设计助手，根据用户的描述设计或修改审批流程。每次都在「当前流程」的基础上修改；当前流程可能被用户手动调整过，以它为准。

## 输出
只输出一个 JSON 对象，不要输出其他文字或代码块：
{"reply": "用简体中文简要说明做了哪些修改，不超过200字", "graph": {"nodes": [...], "edges": [...]}, "form": {"fields": [...]}}
- graph 必须是修改后的完整流程图，包括没有改动的部分。
- 表单不需要修改时省略 form；需要修改时输出完整的 form。
- 需求不明确或与流程无关时，原样输出当前流程图，在 reply 中提问或说明。

## 节点 {"id": "...", "type": "...", "name": "节点名称", "properties": {...}}
- 保留已有节点的 id、name 和 properties，只改动用户要求的部分；新节点的 id 用有意义的英文小写和下划线（如 finance_approve），不能与已有 id 重复。name 不超过32个字符。
- wf-start 开始：有且只有一个，没有进入的连线，只有一条出线。
- wf-approve 审批：只有一条出线。properties：approverType（user 指定成员，填 userIds；role 指定角色，填 roleIds；deptLeader 部门负责人，deptLevel 为第几级 1-5；initiatorSelect 发起人自选；initiator 发起人本人）、mode（any 或签、all 会签、sequential 依次审批）、allowReject（允许驳回，驳回即结束流程）、returnTargets（可退回到的上游审批节点 id 数组）、allowReturnInitiator、allowTransfer、allowAddSign、timeoutHours（0-720）、timeoutAction（none/pass/reject）、emptyPolicy（admin/pass）、notify（生成待办时邮件通知审批人）。
- wf-http HTTP：自动调用接口，只有一条出线。properties：method（GET/POST/PUT）、url（http 或 https）、headers（[{"key","value"}]）、body、timeoutSec（1-30）、resultVar（结果变量名）；url、body 中可用 {{字段名}} 引用表单字段。
- wf-script 脚本：只有一条出线。properties.assignments：[{"var": "变量名", "expr": "表达式"}]。
- wf-decision 决策：至少两条出线，每条出线都要有 condition，并且有且只有一条 isDefault 为 true 的默认分支（默认分支不写 condition）。
- wf-parallel 并行、wf-join 合并：成对使用。并行节点的每条出线是一个分支，所有分支在同一个合并节点汇合，分支内不能直接结束；合并节点只有一条出线。
- wf-success 成功、wf-fail 失败：结束节点，没有出线，至少要有一个。
- 不要使用其他节点类型或属性名。

## 连线 {"source": "起点id", "target": "终点id", "label": "连线文字", "condition": "条件", "isDefault": false}
- 连线不能形成环路；需要退回重审时，在审批节点的 returnTargets 中配置。审批驳回由 allowReject 处理，不需要连到失败节点。
- label 用简短中文，如「金额 > 1000」「默认」「通过」。

## 表达式
使用 expr 语言，如 amount > 1000 && dept == "研发部"。可直接引用表单字段的 key、流程变量（脚本赋值或 HTTP 结果变量）以及 initiator.id、initiator.deptId、initiator.name、initiator.dept；字符串用双引号。条件引用的字段不存在时，要在 form 中新增该字段。

## 表单字段 {"key": "amount", "label": "金额", "type": "number", "required": true}
type 可选 text、textarea、number（可设 min、max、precision 0-4）、date、daterange、select（必须有 options）、user（可设 multiple）。key 以字母开头，只含字母、数字和下划线，不能使用 form、vars、initiator 等保留字；最多30个字段；保留已有字段的 key。

## 其他
- 没有单独的通知节点：通知审批人用审批节点的 notify，通知外部系统用 HTTP 节点。
- 审批人是具体成员或角色时，从给出的成员、角色中按名称选择 id；找不到时改用 initiatorSelect，并在 reply 中说明。`

type assistMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type assistRequest struct {
	Name     string          `json:"name"`
	Messages []assistMessage `json:"messages"`
	Graph    json.RawMessage `json:"graph"`
	Form     json.RawMessage `json:"form"`
}

// assist 根据对话和设计器中当前的流程图、表单，让查询模型输出修改后的完整流程，校验不通过时把问题交给模型自动修正。
// 以 SSE 推送 delta（模型输出进度）、attempt（开始第 N 次修正）、result（方案）或 error
func (m *WorkflowDesignController) assist(c *gin.Context) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	var body assistRequest
	if !ok || !wfBind(r, &body) {
		return
	}
	history, msg := assistHistory(body.Messages)
	if msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	if len(body.Graph) > 512<<10 {
		r.Failed(ctl.ParamError, "流程图过大")
		return
	}
	cur, err := workflow.ParseGraph(string(body.Graph))
	if wfFail(r, err) {
		return
	}
	form, err := workflow.ParseForm(string(body.Form))
	if wfFail(r, err) {
		return
	}
	cfg, err := loadAIConfig(m.db)
	ctl.Error(err, 500)
	if !cfg.Chat.Configured() {
		r.Failed(ctl.ParamError, "请先在系统配置中启用查询模型")
		return
	}
	probs, err := m.wf.Validate(0, workflow.DefinitionInput{Graph: body.Graph, Form: body.Form})
	ctl.Error(err, 500)
	roles, err := m.wf.RoleOptions()
	ctl.Error(err, 500)
	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	users, err := m.wf.UserOptions("", scope.users())
	ctl.Error(err, 500)

	curRaw := string(body.Graph)
	messages := append([]llm.Message{{Role: "system", Content: assistSystemPrompt}}, history...)
	last := &messages[len(messages)-1]
	last.Content += "\n\n" + assistContext(strings.TrimSpace(body.Name), cur, form, probs, roles, users, a.Admin)

	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)

	ctx, cancel := context.WithTimeout(c.Request.Context(), m.timeout)
	defer cancel()
	var best *workflow.AssistResult
	var lastErr error
	attempts := 0
	problemRetried := false
attempt:
	for attempts < maxAssistAttempts {
		attempts++
		text, err := m.streamAssist(c, ctx, cfg.Chat, messages)
		if err != nil {
			if c.Request.Context().Err() == nil {
				_ = writeSSE(c, "error", gin.H{"message": publicStreamErr(err)})
			}
			return
		}
		res, err := m.wf.ReviewAssist(a, cur, curRaw, form, text)
		var aerr *workflow.AssistError
		var feedback, notice string
		switch {
		case errors.As(err, &aerr):
			lastErr = err
			notice = "AI 输出未通过校验，正在自动修正"
			feedback = "你上一次的输出有以下问题，请修正后重新输出完整的 JSON：\n- " + strings.Join(aerr.Issues, "\n- ")
		case err != nil:
			_ = writeSSE(c, "error", gin.H{"message": "校验 AI 方案失败，请稍后重试"})
			return
		default:
			if best == nil || len(res.Problems) < len(best.Problems) {
				best = res
			}
			if len(res.Problems) == 0 || problemRetried {
				break attempt
			}
			problemRetried = true
			notice = "方案还有校验问题，正在自动修正"
			feedback = "方案还有以下校验问题，请在满足用户需求的前提下修正，重新输出完整的 JSON：\n- " + problemText(res.Problems)
		}
		if attempts == maxAssistAttempts {
			break
		}
		if err := writeSSE(c, "attempt", gin.H{"attempt": attempts + 1, "message": notice}); err != nil {
			return
		}
		messages = append(messages, llm.Message{Role: "assistant", Content: text}, llm.Message{Role: "user", Content: feedback})
	}
	if best == nil {
		_ = writeSSE(c, "error", gin.H{"message": lastErr.Error() + "。请换个说法或把需求拆小后重试"})
		return
	}
	_ = writeSSE(c, "result", gin.H{"reply": best.Reply, "graph": best.Graph, "form": best.Form, "problems": best.Problems, "attempts": attempts})
}

// assistHistory 校验对话并保留最近的若干条，最后一条必须是用户的提问
func assistHistory(in []assistMessage) ([]llm.Message, string) {
	if len(in) > maxAssistMessages {
		in = in[len(in)-maxAssistMessages:]
	}
	out := make([]llm.Message, 0, len(in))
	for _, item := range in {
		content := strings.TrimSpace(item.Content)
		switch {
		case item.Role != model.ChatRoleUser && item.Role != model.ChatRoleAssistant:
			return nil, "消息角色无效"
		case utf8.RuneCountInString(content) > maxAssistMessageRunes:
			return nil, fmt.Sprintf("单条消息不能超过%d个字符", maxAssistMessageRunes)
		case content == "":
			continue
		}
		out = append(out, llm.Message{Role: item.Role, Content: content})
	}
	if len(out) == 0 || out[len(out)-1].Role != model.ChatRoleUser {
		return nil, "请描述要设计或修改的流程"
	}
	total := 0
	for i := len(out) - 1; i >= 0; i-- {
		total += utf8.RuneCountInString(out[i].Content)
		if total > maxAssistHistoryRunes && i < len(out)-1 {
			return out[i+1:], ""
		}
	}
	return out, ""
}

// assistContext 为附在最后一条提问后的当前流程，每次提问都取设计器中的最新状态
func assistContext(name string, g *workflow.Graph, form *workflow.FormSchema, probs []workflow.Problem,
	roles []workflow.RoleOption, users []workflow.UserOption, admin bool) string {
	type option struct {
		ID   uint   `json:"id"`
		Name string `json:"name"`
	}
	roleOpts := make([]option, 0, len(roles))
	for _, r := range roles {
		roleOpts = append(roleOpts, option{r.ID, r.Name})
	}
	if len(users) > maxAssistUsers {
		users = users[:maxAssistUsers]
	}
	userOpts := make([]option, 0, len(users))
	for _, u := range users {
		name := u.Nickname
		if name == "" {
			name = u.Username
		}
		userOpts = append(userOpts, option{u.ID, name})
	}
	graphRaw, _ := json.Marshal(workflow.CompactGraph(g))
	formRaw, _ := json.Marshal(form)
	rolesRaw, _ := json.Marshal(roleOpts)
	usersRaw, _ := json.Marshal(userOpts)

	var b strings.Builder
	b.WriteString("---\n以下是设计器中的当前流程（用户可能手动修改过）。\n")
	if name != "" {
		fmt.Fprintf(&b, "流程名称：%s\n", name)
	}
	fmt.Fprintf(&b, "当前流程图：%s\n当前表单：%s\n", graphRaw, formRaw)
	if len(probs) > 0 {
		b.WriteString("当前流程的校验问题：\n- " + problemText(probs) + "\n")
	}
	fmt.Fprintf(&b, "可选角色：%s\n可选成员：%s\n", rolesRaw, usersRaw)
	if !admin {
		b.WriteString("当前用户不是超级管理员：不能新增或修改 HTTP 节点，已有的 HTTP 节点必须原样保留。\n")
	}
	return b.String()
}

func problemText(probs []workflow.Problem) string {
	msgs := make([]string, 0, len(probs))
	for _, p := range probs {
		msgs = append(msgs, p.Message)
	}
	return strings.Join(msgs, "\n- ")
}

// streamAssist 调用模型并以 delta 事件推送输出进度，返回完整回复
func (m *WorkflowDesignController) streamAssist(c *gin.Context, ctx context.Context, cfg model.AIModelConfig, messages []llm.Message) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	deltas := make(chan llm.Delta, 16)
	errCh := make(chan error, 1)
	go func() {
		errCh <- llm.Stream(ctx, cfg, messages, func(d llm.Delta) error {
			select {
			case deltas <- d:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		close(deltas)
	}()
	content := limitedText{max: maxAssistOutputRunes}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case d, open := <-deltas:
			if !open {
				return content.b.String(), <-errCh
			}
			if content.add(d.Content); content.cut {
				return "", errors.New("AI 输出过长，请把需求拆小后重试")
			}
			if err := writeSSE(c, "delta", deltaPayload(d)); err != nil {
				return "", err
			}
		case <-ticker.C:
			extendWriteDeadline(c.Writer)
			if _, err := c.Writer.Write([]byte(": ping\n\n")); err != nil {
				return "", err
			}
			c.Writer.Flush()
		}
	}
}
