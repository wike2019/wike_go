package controller

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/kernel"
)

const (
	apiDocDir   = "../../docs/api"
	apiDocIndex = "README.md"
	serverMain  = "../main.go"
)

// apiDocControllers 须包含 main.go 挂载的全部控制器构造函数，TestApiDocCoversMountedControllers 会核对。
// 这里只用构造函数推断控制器类型，按零值构建路由，所以 Build 不能依赖构造函数注入的字段
var apiDocControllers = []any{
	NewAuthController, NewMenuController, NewRoleController, NewApiController, NewDeptController, NewUserController,
	NewDictionaryController, NewDictionaryDetailController, NewSettingController, NewOperationLogController,
	NewLoginLogController, NewOnlineController, NewServerController, NewMonitorController, NewFileLogController,
	NewMeetingController, NewSqlTemplateController, NewAIChatController, NewKnowledgeController, NewCronJobController,
	NewMailController, NewWorkflowDesignController, NewWorkflowController, NewWorkflowMonitorController,
}

var (
	apiDocTitle    = regexp.MustCompile(`^#\s+(.+?)\s*$`)
	apiDocHeading  = regexp.MustCompile(`^###\s+(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(/\S*)\s*$`)
	apiDocDesc     = regexp.MustCompile(`^-\s+简介：(.+?)\s*$`)
	apiDocIndexRef = regexp.MustCompile(`\]\(\./?([^)#\s]+\.md)\)`)
)

type apiDocEntry struct {
	file, group, desc string
	line              int
}

func funcName(f any) string {
	return runtime.FuncForPC(reflect.ValueOf(f).Pointer()).Name()
}

// mountedControllers 返回 main.go 中 Mount/MountWithEmpty 挂载的构造函数全名，如 github.com/wike2019/server/controller.NewAuthController
func mountedControllers(t *testing.T) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, serverMain, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s 失败：%v", serverMain, err)
	}
	imports := map[string]string{}
	for _, spec := range file.Imports {
		p, _ := strconv.Unquote(spec.Path.Value)
		name := filepath.Base(p)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		imports[name] = p
	}
	var names []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || (sel.Sel.Name != "Mount" && sel.Sel.Name != "MountWithEmpty") {
			return true
		}
		switch arg := call.Args[0].(type) {
		case *ast.SelectorExpr:
			if pkg, ok := arg.X.(*ast.Ident); ok {
				names = append(names, imports[pkg.Name]+"."+arg.Sel.Name)
				return true
			}
		case *ast.Ident:
			names = append(names, "main."+arg.Name)
			return true
		}
		names = append(names, fmt.Sprintf("%s 处无法识别的挂载参数", fset.Position(call.Pos())))
		return true
	})
	return names
}

// buildDocRoutes 以零值控制器构建路由，只为取得注册的路由表，不调用任何处理函数
func buildDocRoutes(t *testing.T) []kernel.ApiRoute {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r, g := gin.New(), kernel.God()
	var routes []kernel.ApiRoute
	for _, ctor := range apiDocControllers {
		typ := reflect.TypeOf(ctor).Out(0)
		ctrl, ok := reflect.New(typ.Elem()).Interface().(kernel.Controller)
		if typ.Kind() != reflect.Pointer || !ok {
			t.Fatalf("%s 的返回值不是 kernel.Controller 指针", funcName(ctor))
		}
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Errorf("以零值构建 %s 的路由失败（Build 不应依赖注入字段）：%v", typ, err)
				}
			}()
			routes = append(routes, kernel.BuildController(r, ctrl, g)...)
		}()
	}
	return routes
}

// parseApiDocs 解析 docs/api 下的全部 Markdown：一级标题为分组名，
// 每个接口以「### 方法 完整路径」开头，其后第一条「- 简介：」为注册时的简介
func parseApiDocs(t *testing.T) (map[string][]apiDocEntry, map[string]string, []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(apiDocDir, "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("未找到接口文档目录 docs/api：%v", err)
	}
	entries := map[string][]apiDocEntry{}
	groupFiles := map[string]string{}
	var problems []string
	for _, path := range files {
		name := filepath.Base(path)
		if name == apiDocIndex {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var group string
		var current *apiDocEntry
		inFence := false
		for i, line := range strings.Split(string(data), "\n") {
			line = strings.TrimRight(line, "\r")
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				inFence = !inFence
				continue
			}
			if inFence {
				continue
			}
			if m := apiDocTitle.FindStringSubmatch(line); m != nil && group == "" {
				group = m[1]
				if other, ok := groupFiles[group]; ok {
					problems = append(problems, fmt.Sprintf("分组「%s」同时出现在 %s 和 %s，每个分组只能有一个文档文件", group, other, name))
				}
				groupFiles[group] = name
				continue
			}
			if strings.HasPrefix(line, "### ") {
				m := apiDocHeading.FindStringSubmatch(line)
				if m == nil {
					problems = append(problems, fmt.Sprintf("%s:%d 三级标题只用于接口，格式须为「### 方法 完整路径」：%q", name, i+1, line))
					current = nil
					continue
				}
				key := m[1] + " " + m[2]
				entries[key] = append(entries[key], apiDocEntry{file: name, group: group, line: i + 1})
				current = &entries[key][len(entries[key])-1]
				continue
			}
			if m := apiDocDesc.FindStringSubmatch(line); m != nil && current != nil && current.desc == "" {
				current.desc = m[1]
			}
		}
		if group == "" {
			problems = append(problems, fmt.Sprintf("%s 缺少一级标题（应为 API 分组名，如「# 知识库」）", name))
		}
	}
	return entries, groupFiles, problems
}

func TestApiDocCoversMountedControllers(t *testing.T) {
	registered := map[string]bool{}
	for _, ctor := range apiDocControllers {
		registered[funcName(ctor)] = true
	}
	var missing []string
	for _, name := range mountedControllers(t) {
		if !registered[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("main.go 挂载了以下控制器，但 apidoc_test.go 的 apiDocControllers 未登记，接口文档检查会漏掉它们的路由：\n  %s",
			strings.Join(missing, "\n  "))
	}
}

func TestApiDocMatchesRoutes(t *testing.T) {
	routes := buildDocRoutes(t)
	entries, groupFiles, problems := parseApiDocs(t)

	var undocumented, mismatched []string
	seen := map[string]bool{}
	for _, route := range routes {
		key := route.Method + " " + route.Path
		seen[key] = true
		docs := entries[key]
		if len(docs) == 0 {
			target := groupFiles[route.Group]
			if target == "" {
				target = "新建分组文件（一级标题「# " + route.Group + "」）并在 README.md 索引中登记"
			}
			undocumented = append(undocumented, fmt.Sprintf("%s（%s：%s）→ %s", key, route.Group, route.Description, target))
			continue
		}
		if len(docs) > 1 {
			var at []string
			for _, d := range docs {
				at = append(at, fmt.Sprintf("%s:%d", d.file, d.line))
			}
			problems = append(problems, fmt.Sprintf("%s 重复出现在 %s", key, strings.Join(at, "、")))
		}
		doc := docs[0]
		if doc.group != route.Group {
			mismatched = append(mismatched, fmt.Sprintf("%s 属于分组「%s」，却写在 %s（分组「%s」）", key, route.Group, doc.file, doc.group))
		}
		if doc.desc != route.Description {
			mismatched = append(mismatched, fmt.Sprintf("%s:%d %s 的简介应为「%s」，文档中为「%s」", doc.file, doc.line, key, route.Description, doc.desc))
		}
	}
	var stale []string
	for key, docs := range entries {
		if !seen[key] {
			for _, d := range docs {
				stale = append(stale, fmt.Sprintf("%s（%s:%d）", key, d.file, d.line))
			}
		}
	}

	index, err := os.ReadFile(filepath.Join(apiDocDir, apiDocIndex))
	if err != nil {
		t.Fatalf("缺少接口文档索引 docs/api/%s：%v", apiDocIndex, err)
	}
	linked := map[string]bool{}
	for _, m := range apiDocIndexRef.FindAllStringSubmatch(string(index), -1) {
		linked[m[1]] = true
	}
	for group, file := range groupFiles {
		if !linked[file] {
			problems = append(problems, fmt.Sprintf("docs/api/%s 的索引表未链接分组「%s」的文档 %s", apiDocIndex, group, file))
		}
	}

	var report []string
	for _, part := range []struct {
		title string
		items []string
	}{
		{"以下路由已注册但没有接口文档，请按 docs/api/README.md 的模板补齐", undocumented},
		{"以下文档对应的路由已不存在，请删除或改为新的方法和路径", stale},
		{"以下文档的分组或简介与注册信息不一致", mismatched},
		{"以下文档格式有误", problems},
	} {
		if len(part.items) > 0 {
			slices.Sort(part.items)
			report = append(report, fmt.Sprintf("%s（%d 条）：\n  %s", part.title, len(part.items), strings.Join(part.items, "\n  ")))
		}
	}
	if len(report) > 0 {
		t.Fatalf("接口文档与注册的路由不一致，共注册 %d 条路由：\n%s", len(routes), strings.Join(report, "\n"))
	}
}
