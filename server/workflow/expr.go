package workflow

import (
	"strings"
	"unicode/utf8"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
)

// 表达式只能读取表单字段、流程变量和发起人信息，只有 expr 自带的纯函数可用，不能访问系统资源；
// 长度、语法节点数和运行内存（expr 默认预算）都有上限，避免构造超大的表达式拖垮服务
const (
	maxExprLen   = 500
	maxExprNodes = 300
)

func exprOptions(env map[string]any) []expr.Option {
	return []expr.Option{expr.Env(env), expr.MaxNodes(maxExprNodes)}
}

func compileExpr(code string, env map[string]any, asBool bool) (*vm.Program, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, bizErrf("表达式不能为空")
	}
	if utf8.RuneCountInString(code) > maxExprLen {
		return nil, bizErrf("表达式不能超过%d个字符", maxExprLen)
	}
	opts := exprOptions(env)
	if asBool {
		opts = append(opts, expr.AsBool())
	}
	program, err := expr.Compile(code, opts...)
	if err != nil {
		return nil, bizErrf("表达式「%s」有误：%s", code, firstLine(err.Error()))
	}
	return program, nil
}

func runExpr(code string, env map[string]any, asBool bool) (any, error) {
	program, err := compileExpr(code, env, asBool)
	if err != nil {
		return nil, err
	}
	out, err := expr.Run(program, env)
	if err != nil {
		return nil, bizErrf("表达式「%s」计算失败：%s", strings.TrimSpace(code), firstLine(err.Error()))
	}
	return out, nil
}

// EvalCondition 计算决策分支的条件
func EvalCondition(code string, env map[string]any) (bool, error) {
	out, err := runExpr(code, env, true)
	if err != nil {
		return false, err
	}
	b, _ := out.(bool)
	return b, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// buildEnv 组成表达式环境：表单字段和流程变量可直接按名称引用，也可通过 form.xxx、vars.xxx 引用；
// 未填写的可选字段取类型的零值，避免条件因字段缺失而报错
func buildEnv(schema *FormSchema, form, vars map[string]any, initiator map[string]any) map[string]any {
	env := schema.sampleEnv()
	formView := make(map[string]any, len(env))
	for k, v := range env {
		formView[k] = v
	}
	for k, v := range form {
		env[k] = v
		formView[k] = v
	}
	varsView := make(map[string]any, len(vars))
	for k, v := range vars {
		if _, clash := formView[k]; !clash {
			env[k] = v
		}
		varsView[k] = v
	}
	env["form"] = formView
	env["vars"] = varsView
	env["initiator"] = initiator
	return env
}
