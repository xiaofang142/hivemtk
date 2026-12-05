package service

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
)

type pushSite struct {
	file     string
	recvType string
	fn       string
}

var settledSites = []pushSite{
	{"feishu.go", "FeishuIntegrationService", "sendMessageTypedEx"},
	{"feishu.go", "TelegramIntegrationService", "SendMessageWithReceipt"},

	{"feishu.go", "WhatsAppCloudIntegrationService", "sendMessageWithTemplate"},
	{"qq_account.go", "QQIntegrationService", "recordDirectOutbound"},
	{"email_compat.go", "MessageHubService", "PushEmailOutbound"},
}

var pendingSites = []pushSite{
	{"wecom_integration.go", "WeComIntegrationService", "SendMessage"},
}

func hubPushLiterals(decl *ast.FuncDecl) []map[string]string {
	var out []map[string]string
	ast.Inspect(decl, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if id, ok := lit.Type.(*ast.Ident); !ok || id.Name != "PushMessageRequest" {
			return true
		}
		fields := map[string]string{}
		for _, el := range lit.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			fields[key.Name] = exprString(kv.Value)
		}
		out = append(out, fields)
		return true
	})
	return out
}

func exprString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			if s, err := strconv.Unquote(v.Value); err == nil {
				return s
			}
		}
		return v.Value
	case *ast.SelectorExpr:
		return exprString(v.X) + "." + v.Sel.Name
	case *ast.Ident:
		return v.Name
	case *ast.CallExpr:
		return exprString(v.Fun) + "()"
	default:
		return fmt.Sprintf("<%T>", e)
	}
}

func TestOutboundStatusSettledAtSendSuccessSites(t *testing.T) {
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	parse := func(file string) (*ast.File, error) {
		if f, ok := parsed[file]; ok {
			return f, nil
		}
		path := filepath.Join(".", file)
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("解析 %s: %w", path, err)
		}
		parsed[file] = f
		return f, nil
	}

	check := func(site pushSite, wantStatus string) error {
		f, err := parse(site.file)
		if err != nil {
			return err
		}
		var matched []*ast.FuncDecl
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != site.fn || fn.Body == nil {
				continue
			}
			if recvTypeName(fn) != site.recvType {
				continue
			}
			matched = append(matched, fn)
		}
		if len(matched) != 1 {
			return fmt.Errorf("%s 里 %s.%s 应恰好命中 1 个函数，实得 %d（守卫的站点身份已失效，须同步本表）",
				site.file, site.recvType, site.fn, len(matched))
		}
		lits := hubPushLiterals(matched[0])
		if len(lits) != 1 {
			return fmt.Errorf("%s.%s 里应恰好有 1 个 PushMessageRequest 字面量，实得 %d",
				site.file, site.fn, len(lits))
		}
		lit := lits[0]
		if lit["Direction"] != "outbound" {
			return fmt.Errorf("%s.%s 的 Direction 期望 outbound，实得 %q（站点认错了）",
				site.file, site.fn, lit["Direction"])
		}
		if lit["Status"] != wantStatus {
			return fmt.Errorf("%s.%s 的 Status 期望 %q，实得 %q", site.file, site.fn, wantStatus, lit["Status"])
		}
		return nil
	}

	for _, site := range settledSites {
		if err := check(site, "model.BridgeAckStatusDelivered"); err != nil {
			t.Error(err)
		}
	}
	for _, site := range pendingSites {
		if err := check(site, ""); err != nil {
			t.Error(err)
		}
	}
}

func recvTypeName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	switch rt := fn.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := rt.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.Ident:
		return rt.Name
	}
	return ""
}
