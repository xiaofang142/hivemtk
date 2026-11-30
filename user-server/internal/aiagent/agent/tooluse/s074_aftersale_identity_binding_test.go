package tooluse

// F-S074-04：工具层把服务端解析出的客户身份写进低层 ctx，使 AfterSaleService.Query
// 的服务层归属守卫可独立生效；工具层原有的参数校验 + 结果过滤仍然保留。

import (
	"context"
	"os"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/agent/portcontract"
	"hivemtk-user/internal/aiagent/agent/toolidentity"
	"hivemtk-user/internal/model"
)

type s074CapturingAfterSalePort struct {
	portcontract.AfterSalePort // 嵌入接口：Create 在本用例中不会被调用
	seenCallerID               string
	views                      []*portcontract.AfterSaleView
}

func (p *s074CapturingAfterSalePort) Query(ctx context.Context, _, _, _ string) ([]*portcontract.AfterSaleView, error) {
	p.seenCallerID = toolidentity.CallerID(ctx)
	return p.views, nil
}

func TestS074AfterSaleQueryBindsCallerID(t *testing.T) {
	port := &s074CapturingAfterSalePort{views: []*portcontract.AfterSaleView{
		{ID: 1, OrderID: "A1", CustomerPhone: "13800000001", CustomerName: "Alice"},
	}}
	deps := BusinessToolDeps{
		AfterSale:     port,
		CustomerStore: &s063CustomerStore{byID: map[string]*model.Customer{"cust-A": {ID: "cust-A", Name: "Alice", Phone: "13800000001"}}},
	}
	tool := NewAfterSaleQueryTool(deps)

	res, err := tool.Execute(s063BoundCtx(), map[string]any{"customer_phone": "13800000001"})
	if err != nil || !res.Success {
		t.Fatalf("合法查询不应失败: res=%+v err=%v", res, err)
	}
	if port.seenCallerID != "13800000001" {
		t.Fatalf("port.Query 收到的 ctx 必须绑定已解析客户手机号，实际: %q", port.seenCallerID)
	}
}

func TestS074AfterSaleQueryBindingPrecedesPortQuery(t *testing.T) {
	src, err := os.ReadFile("business_tools.go")
	if err != nil {
		t.Fatalf("读取 business_tools.go 失败: %v", err)
	}
	text := string(src)
	start := strings.Index(text, "func (t *AfterSaleQueryTool) Execute")
	if start < 0 {
		t.Fatal("未找到 AfterSaleQueryTool.Execute")
	}
	rest := text[start:]
	end := strings.Index(rest, "func (t *LogisticsTrackTool) Execute")
	if end < 0 {
		end = len(rest)
	}
	body := rest[:end]

	bindAt := strings.Index(body, "toolidentity.WithCallerID(ctx,")
	queryAt := strings.Index(body, "afterSalePort.Query(ctx,")
	if bindAt < 0 {
		t.Fatal("AfterSaleQueryTool.Execute 必须调用 toolidentity.WithCallerID")
	}
	if queryAt < 0 {
		t.Fatal("未找到 port.Query 调用")
	}
	if bindAt > queryAt {
		t.Fatal("可信身份必须在 port.Query 之前绑定，否则服务层守卫拿不到身份")
	}
	if !strings.Contains(body, "identityMatchesLookupArgs(") || !strings.Contains(body, "afterSaleBelongsToIdentity(") {
		t.Fatal("工具层原有的参数校验与结果过滤不得被本修复替换掉")
	}
}
