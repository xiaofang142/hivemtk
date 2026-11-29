package connector

// s007_fix_test.go S007 回归：连接器读路径的越权/SSRF/资源边界修复。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/pkg/tenant"
)

// F-S007-04：只读调用不得跟随重定向（跳转目标不过 SSRF 基址校验）。
func TestConnector_ReadRedirectNotFollowed(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/metadata", http.StatusFound)
	}))
	defer redirector.Close()

	ex := NewExecutorWithValidator(func(string) error { return nil })
	_, err := ex.Call(context.Background(), tb06bCfg(redirector.URL, "generic"), EndpointConfig{
		Name: "query_redirect", Method: http.MethodGet, Path: "/", Capabilities: []string{"query_x"},
	}, nil)
	if err == nil {
		t.Fatal("3xx 必须进错误面，不得静默跟随")
	}
	if redirected.Load() != 0 {
		t.Fatalf("重定向目标必须零外发，实际命中 %d", redirected.Load())
	}
}

// F-S007-05：preset Path 不得替换请求 authority。
func TestConnector_EndpointPathCannotReplaceAuthority(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	ex := NewExecutorWithValidator(func(string) error { return nil })
	for _, path := range []string{"@evil.example/x", "//evil.example/x", "https://evil.example/x", "/../admin"} {
		_, err := ex.Call(context.Background(), tb06bCfg(srv.URL, "generic"), EndpointConfig{
			Name: "query_path", Method: http.MethodGet, Path: path, Capabilities: []string{"query_x"},
		}, nil)
		if err == nil {
			t.Fatalf("Path=%q 必须被拒绝", path)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("非法 Path 必须零外发，实际命中 %d", hits.Load())
	}
}

// F-S007-03：连接器响应体封顶，超限报错不静默截断。
func TestConnector_ResponseBodyCapped(t *testing.T) {
	old := maxConnectorRespBodyBytes
	maxConnectorRespBodyBytes = 16
	t.Cleanup(func() { maxConnectorRespBodyBytes = old })

	srv, _ := tb06bServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", 17)))
	})
	ex := NewExecutorWithValidator(func(string) error { return nil })
	_, err := ex.Call(context.Background(), tb06bCfg(srv.URL, "generic"), EndpointConfig{
		Name: "query_big", Method: http.MethodGet, Path: "/", Capabilities: []string{"query_x"},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("超限响应体必须报错, got %v", err)
	}

	okSrv, _ := tb06bServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", 16)))
	})
	if _, err := ex.Call(context.Background(), tb06bCfg(okSrv.URL, "generic"), EndpointConfig{
		Name: "query_ok", Method: http.MethodGet, Path: "/", Capabilities: []string{"query_x"},
	}, nil); err != nil {
		t.Fatalf("恰封顶应放行: %v", err)
	}
}

// F-S007-01：只读端点必须按租户/店铺限定，拒绝发生在出站前。
func TestBridge_ReadEndpointTenantScope(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	cell := localWriteCellRef() // 已登记的 cell 定义；仅作店铺证据锚点
	tools, _, _ := BridgePresetsWithExecutor(NewExecutorWithValidator(func(string) error { return nil }), ConnectorPreset{
		Name:   "read_scope_shop",
		Config: tb06bCfg(upstream.URL, "generic"),
		Endpoints: []EndpointConfig{{
			Name: "query_order", Method: http.MethodGet, Path: "/order", Capabilities: []string{"query_order"}, Cell: cell,
		}},
	})
	if len(tools) != 1 {
		t.Fatalf("只读端点应桥接, got %d", len(tools))
	}
	key := capregistry.CellKey{TenantID: 7, ShopID: "shop-a", Product: cell.Product, Region: cell.Region, Action: cell.Action, Carrier: cell.Carrier}
	ctxA := capregistry.WithCellEvidence(tenant.WithTenantID(context.Background(), 7), readyConnectorCellEvidence(key, time.Now()))
	if _, err := tools[0].Execute(ctxA, map[string]any{"shop_id": "shop-a"}); err != nil {
		t.Fatalf("授权店铺的只读调用应放行: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("放行应恰出站 1 次, got %d", hits.Load())
	}
	// 租户 B 拿着自己的上下文调用同一个只读工具：没有店铺证据 → 拒绝且零外发。
	ctxB := tenant.WithTenantID(context.Background(), 8)
	if _, err := tools[0].Execute(ctxB, map[string]any{"shop_id": "shop-a"}); err == nil {
		t.Fatal("跨租户只读调用必须拒绝")
	}
	if hits.Load() != 1 {
		t.Fatalf("跨租户拒绝不得出站, hits=%d", hits.Load())
	}

	// 未声明店铺能力格的只读端点：租户调用 fail-closed（无法限定读取范围）。
	unscoped, _, _ := BridgePresetsWithExecutor(NewExecutorWithValidator(func(string) error { return nil }), ConnectorPreset{
		Name:      "read_scope_missing",
		Config:    tb06bCfg(upstream.URL, "generic"),
		Endpoints: []EndpointConfig{{Name: "query_any", Method: http.MethodGet, Path: "/any", Capabilities: []string{"query_any"}}},
	})
	if _, err := unscoped[0].Execute(tenant.WithTenantID(context.Background(), 7), nil); err == nil {
		t.Fatal("缺店铺能力格的只读端点不得对租户开放")
	}
	if hits.Load() != 1 {
		t.Fatalf("无能力格拒绝不得出站, hits=%d", hits.Load())
	}
}

// F-S007-02：没有能力执行绑定的写端点不得注册成工具。
func TestBridge_WriteEndpointWithoutExecutionBindingSkipped(t *testing.T) {
	tools, skipped, _ := BridgePresetsWithExecutor(NewExecutorWithValidator(func(string) error { return nil }), ConnectorPreset{
		Name:   "unbound_write_shop",
		Config: tb06bCfg("https://unbound.example.com", "generic"),
		Endpoints: []EndpointConfig{{
			Name: "modify_order", Method: http.MethodPost, Path: "/write", Capabilities: []string{"modify_order"}, Cell: localWriteCellRef(),
		}},
	})
	if len(tools) != 0 {
		t.Fatalf("未绑定执行目标的写端点不得成为工具: %v", namesOf(tools))
	}
	if len(skipped) != 1 || !strings.Contains(skipped[0].Reason, "未绑定能力执行目标") {
		t.Fatalf("跳过原因应说明执行目标未绑定: %+v", skipped)
	}
}
