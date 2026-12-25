package router

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
)

const routerDocToken = "@" + "Router"

const minE2EInventoryCoverage = 715

const minLiveAnnotations = 1227

const maxAutoPlaceholderSummaries = 0

var autoPlaceholderRe = regexp.MustCompile(`^// \[` + "AUTO" + `\] \w+$`)

const minLiveAPIRoutes = 1793

var annotationScanRoot = filepath.Join("..", "..")

var skipAnnotationDirs = map[string]bool{"docs": true, "node_modules": true, "dist": true, ".git": true}

func liveRoutes(t *testing.T) (exact map[string]string, byShape map[string][]string) {
	t.Helper()
	t.Setenv("USER_WEB_DIST", t.TempDir())
	database := testutil.NewTestDB(t, &model.Opportunity{}, &model.Quote{}, &model.QuoteLineItem{},
		&model.ApprovalRequest{}, &model.SalesEvent{}, &model.SystemConfigKV{})
	prev := dbutil.GetDB()
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(prev) })

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	Setup(engine, database)

	exact = make(map[string]string, 2048)
	byShape = make(map[string][]string, 2048)
	for _, ri := range engine.Routes() {
		exact[ri.Method+" "+ri.Path] = ri.Handler
		shapeKey := ri.Method + " " + routeShape(ri.Path)
		byShape[shapeKey] = append(byShape[shapeKey], ri.Handler)
	}
	return exact, byShape
}

var paramSegRe = regexp.MustCompile(`:[A-Za-z_][A-Za-z0-9_]*|\{[A-Za-z_][A-Za-z0-9_]*(?::[^}]*)?\}`)

func routeShape(p string) string {
	return paramSegRe.ReplaceAllString(p, ":x")
}

type routeAnnotation struct {
	pos       string
	method    string
	path      string
	raw       string
	key       string
	handlerOf string
}

var annotationRe = regexp.MustCompile(regexp.QuoteMeta(routerDocToken) + `\s+(\S+)\s+\[(\w+)\]`)

var documentedCatchAllParameter = regexp.MustCompile(`^(/[^*?]*)/\{([A-Za-z_][A-Za-z0-9_]*)\}$`)

func explicitCatchAllRoute(doc *ast.CommentGroup) (string, error) {
	var declaredPaths []string
	var runtimeDeclarations []string
	for _, comment := range doc.List {
		if match := annotationRe.FindStringSubmatch(comment.Text); match != nil {
			declaredPaths = append(declaredPaths, match[1])
		}
		line := strings.TrimSpace(strings.TrimPrefix(comment.Text, "//"))
		fields := strings.Fields(line)
		if len(fields) > 0 && strings.EqualFold(fields[0], "@x-gin-route") {
			runtimeDeclarations = append(runtimeDeclarations, strings.TrimSpace(strings.TrimPrefix(line, fields[0])))
		}
	}
	if len(runtimeDeclarations) == 0 {
		return "", nil
	}
	if len(runtimeDeclarations) != 1 || len(declaredPaths) != 1 {
		return "", fmt.Errorf("运行时映射必须对应唯一接口注解与唯一扩展")
	}
	var runtimePath string
	if err := json.Unmarshal([]byte(runtimeDeclarations[0]), &runtimePath); err != nil {
		return "", fmt.Errorf("运行时映射必须为 JSON 字符串")
	}
	parameter := documentedCatchAllParameter.FindStringSubmatch(declaredPaths[0])
	if parameter == nil || runtimePath != parameter[1]+"/*"+parameter[2] {
		return "", fmt.Errorf("运行时映射必须保持路径前缀及末段参数名")
	}
	return runtimePath, nil
}

func collectAnnotations(t *testing.T) []routeAnnotation {
	t.Helper()
	var out []routeAnnotation
	fset := token.NewFileSet()
	walkErr := filepath.Walk(annotationScanRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if skipAnnotationDirs[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, perr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if perr != nil {
			return fmt.Errorf("解析 %s 失败：%w", path, perr)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Doc == nil {
				continue
			}
			owner := fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				owner = "(*" + exprIdent(fn.Recv.List[0].Type) + ")." + fn.Name.Name
			}
			runtimePath, mappingErr := explicitCatchAllRoute(fn.Doc)
			if mappingErr != nil {
				return fmt.Errorf("%s 的接口映射无效：%w", owner, mappingErr)
			}
			for _, cg := range fn.Doc.List {
				m := annotationRe.FindStringSubmatch(cg.Text)
				if m == nil {
					continue
				}
				p := routeShape(m[1])
				if runtimePath != "" {
					p = routeShape(runtimePath)
				}
				out = append(out, routeAnnotation{
					pos:       fmt.Sprintf("%s:%d", path, fset.Position(cg.Slash).Line),
					method:    strings.ToUpper(m[2]),
					path:      p,
					raw:       m[1],
					key:       strings.ToUpper(m[2]) + " " + p,
					handlerOf: owner,
				})
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("扫描接口注解失败：%v", walkErr)
	}
	return out
}

func exprIdent(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.StarExpr:
		return exprIdent(v.X)
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	}
	return fmt.Sprintf("%T", e)
}

func TestAnnotationsMatchLiveRoutes(t *testing.T) {
	_, byShape := liveRoutes(t)
	anns := collectAnnotations(t)
	if len(anns) == 0 {
		t.Fatal("一条接口注解都没扫到：扫描根或标签写法变了，这道门已经空转")
	}
	if len(anns) < minLiveAnnotations {
		t.Errorf("接口注解 %d 条，低于棘轮基线 %d：有注解被删或扫描面缩小。补回注解，"+
			"或显式下调基线并在 git message 写明删除的是哪些端点", len(anns), minLiveAnnotations)
	}
	apiRoutes := 0
	for key := range byShape {
		if strings.HasPrefix(key, "GET /api/") || strings.HasPrefix(key, "POST /api/") ||
			strings.HasPrefix(key, "PUT /api/") || strings.HasPrefix(key, "PATCH /api/") ||
			strings.HasPrefix(key, "DELETE /api/") {
			apiRoutes++
		}
	}
	if apiRoutes < minLiveAPIRoutes {
		t.Errorf("运行时 /api/ 路由（按形状去重）%d 条，低于棘轮基线 %d：有路由被静默摘除",
			apiRoutes, minLiveAPIRoutes)
	}
	t.Logf("棘轮读数：注解 %d/%d，/api/ 路由（形状去重）%d/%d",
		len(anns), minLiveAnnotations, apiRoutes, minLiveAPIRoutes)
	var ghosts, misplaced, badForm []string
	for _, a := range anns {
		if strings.Contains(a.raw, ":") {
			badForm = append(badForm, fmt.Sprintf("%s 写成 %s，参数段要用花括号形式", a.pos, a.raw))
		}
		handlers := byShape[a.key]
		if len(handlers) == 0 {
			ghosts = append(ghosts, fmt.Sprintf("%s 宣称 %s，路由表里没有", a.pos, a.key))
			continue
		}
		owned := false
		for _, h := range handlers {
			if handlerNames(h, a.handlerOf) {
				owned = true
				break
			}
		}
		if !owned {
			misplaced = append(misplaced, fmt.Sprintf("%s 宣称服务 %s，实际由 %s 服务",
				a.pos, a.key, strings.Join(handlers, "|")))
		}
	}
	t.Logf("扫到接口注解 %d 条，逐条核对路径存在性与服务方归属", len(anns))
	if len(badForm) > 0 {
		sort.Strings(badForm)
		t.Errorf("接口注解的路径参数用了 gin 的冒号写法，生成的 OpenAPI 会得到非法路径模板（%d/%d 条）：\n  %s",
			len(badForm), len(anns), strings.Join(badForm, "\n  "))
	}
	if len(ghosts) > 0 {
		sort.Strings(ghosts)
		t.Errorf("接口注解声明了路由表里不存在的端点（%d/%d 条）：\n  %s",
			len(ghosts), len(anns), strings.Join(ghosts, "\n  "))
	}
	if len(misplaced) > 0 {
		sort.Strings(misplaced)
		t.Errorf("接口注解挂错了函数——路由在、但不是这个函数在服务它（%d/%d 条）：\n  %s",
			len(misplaced), len(anns), strings.Join(misplaced, "\n  "))
	}
}

func handlerNames(ginName, owner string) bool {
	if strings.HasPrefix(owner, "(*") {
		return strings.Contains(ginName, owner)
	}
	return strings.Contains(ginName, "."+owner) && !strings.Contains(ginName, "(*")
}

func TestNoAutoPlaceholderSummaries(t *testing.T) {
	var hits []string
	fset := token.NewFileSet()
	walkErr := filepath.Walk(annotationScanRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if skipAnnotationDirs[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, perr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if perr != nil {
			return fmt.Errorf("解析 %s 失败：%w", path, perr)
		}
		for _, cg := range file.Comments {
			for _, cm := range cg.List {
				if autoPlaceholderRe.MatchString(strings.TrimRight(cm.Text, " \t")) {
					hits = append(hits, fmt.Sprintf("%s:%d  %s", path, fset.Position(cm.Slash).Line, cm.Text))
				}
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("扫描占位 Summary 失败：%v", walkErr)
	}
	if len(hits) > maxAutoPlaceholderSummaries {
		sort.Strings(hits)
		t.Errorf("接口注解里还有 %d 条 [AUTO] 占位 Summary（上限 %d）：新增 handler 必须手写 @Summary，"+
			"不许再落 [AUTO] 占位：\n  %s", len(hits), maxAutoPlaceholderSummaries, strings.Join(hits, "\n  "))
	}
}

var pageTemplateDirs = []string{"../reach/card/template"}

var goTemplateSegRe = regexp.MustCompile(`\{\{[^}]*\}\}`)

var pageMethodRe = regexp.MustCompile(`method:\s*'([A-Z]+)'`)

var pageLinkExempt = map[string]string{
	"GET /api/livecode/:x/click": "点击上报 URL 改由 data-click-url 提供，方法写在同源静态 JS 的 fetch 里（POST）",
}

func TestPageTemplateLinksMatchLiveRoutes(t *testing.T) {
	_, byShape := liveRoutes(t)
	var files []string
	for _, dir := range pageTemplateDirs {
		matches, err := filepath.Glob(filepath.Join(dir, "*.html"))
		if err != nil {
			t.Fatalf("枚举 %s 失败：%v", dir, err)
		}
		files = append(files, matches...)
	}
	if len(files) == 0 {
		t.Fatalf("一个落地页模板都没扫到（%s）：这一面已经空转", strings.Join(pageTemplateDirs, ", "))
	}
	seen := make(map[string]bool, 64)
	var ghosts, staleExempt []string
	matched := 0
	linkRe := regexp.MustCompile(`["'\x60](/api/[A-Za-z0-9_/{}.\-]+)`)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读模板 %s 失败：%v", f, err)
		}
		text := string(data)
		rel := strings.TrimPrefix(f, "../")
		for _, m := range linkRe.FindAllStringSubmatchIndex(text, -1) {
			raw := text[m[2]:m[3]]
			method := "GET"
			tail := text[m[1]:]
			if len(tail) > 260 {
				tail = tail[:260]
			}
			if mm := pageMethodRe.FindStringSubmatch(tail); mm != nil {
				method = mm[1]
			}
			key := method + " " + routeShape(goTemplateSegRe.ReplaceAllString(raw, ":x"))
			if seen[key] {
				continue
			}
			seen[key] = true
			if len(byShape[key]) > 0 {
				matched++
				continue
			}
			if _, ok := pageLinkExempt[key]; ok {
				continue
			}
			ghosts = append(ghosts, fmt.Sprintf("%s 里页面执行的是 %s，路由表里没有", rel, key))
		}
	}
	for key := range pageLinkExempt {
		if !seen[key] || len(byShape[key]) > 0 {
			staleExempt = append(staleExempt, key)
		}
	}
	if len(seen) == 0 {
		t.Fatalf("落地页模板里一个 /api 引用都没扫到（%d 份模板）：这一面已经离开门的面了", len(files))
	}
	if matched == 0 {
		t.Fatalf("落地页模板里的 %d 个 /api 引用一条都没命中路由表（已登记豁免 %d 条）：键的形状对不上，比对已经空转",
			len(seen), len(pageLinkExempt))
	}
	t.Logf("扫到落地页模板 %d 份、其中不同的 /api 引用 %d 个（命中路由表 %d 个）；已登记豁免 %d 条",
		len(files), len(seen), matched, len(pageLinkExempt))
	if len(staleExempt) > 0 {
		sort.Strings(staleExempt)
		t.Errorf("豁免表里 %d 条引用已经不在模板里出现了（口注册上了或上报删掉了），把这条豁免一并删掉：\n  %s",
			len(staleExempt), strings.Join(staleExempt, "\n  "))
	}
	if len(ghosts) > 0 {
		sort.Strings(ghosts)
		t.Errorf("落地页模板里有 %d 个 /api 引用不指向任何已注册路由，终端用户点了只会拿到 404：\n  %s",
			len(ghosts), strings.Join(ghosts, "\n  "))
	}
}

func TestE2EInventoryMatchesLiveRoutes(t *testing.T) {
	keys, _ := liveRoutes(t)
	const inventory = "../../tests/e2e/routes_user.tsv"
	data, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatalf("读不到端到端清单 %s：%v —— 清单是 probe_endpoints.sh 的唯一输入面，缺失即门空转", inventory, err)
	}
	seen := make(map[string]bool, 1024)
	var stale, dup []string
	covered, apiLive, rows := 0, 0, 0
	for k := range keys {
		if strings.Contains(k, " /api/") {
			apiLive++
		}
	}
	for i, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		rows++
		cols := strings.Split(line, "\t")
		if len(cols) != 3 {
			t.Fatalf("清单第 %d 行不是三列（标签/方法/路径）：%q", i+1, line)
		}
		key := cols[1] + " " + cols[2]
		if seen[key] {
			dup = append(dup, key)
			continue
		}
		seen[key] = true
		if _, ok := keys[key]; !ok {
			stale = append(stale, fmt.Sprintf("%s（清单第 %d 行）", key, i+1))
			continue
		}
		if strings.HasPrefix(cols[2], "/api/") {
			covered++
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Errorf("清单里 %d 行不指向任何已注册路由，探测它们只会拿到 NoRoute：\n  %s",
			len(stale), strings.Join(stale, "\n  "))
	}
	if len(dup) > 0 {
		t.Errorf("清单有重复行：%s", strings.Join(dup, ", "))
	}
	for _, outboxRoute := range []string{
		"GET /api/channelbus/outbox",
		"POST /api/channelbus/outbox/commit",
		"POST /api/channelbus/outbox/ack",
	} {
		if !seen[outboxRoute] {
			t.Errorf("清单缺少 ChannelBus 出站路由：%s", outboxRoute)
		}
	}
	if covered < minE2EInventoryCoverage {
		t.Errorf("清单覆盖的 /api/ 路由只剩 %d 条，低于下界 %d：要么删了真实接口的探测行，要么路由表口径变了",
			covered, minE2EInventoryCoverage)
	}
	t.Logf("清单 %d 行全部命中路由表；/api/ 路由 %d 条，覆盖 %d 条，未覆盖 %d 条",
		rows, apiLive, covered, apiLive-covered)
}
