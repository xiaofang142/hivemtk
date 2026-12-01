package router

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 四链路统一后的源码级守卫（不启 engine、不连库）。
//
// 为什么不用 liveRouteGuardChains：它内部会 NewTestDB，无 PostgreSQL 时直接 Fatal，
// 于是「路由链上挂了什么中间件」这件纯静态的事反而验证不了。本文件只读源码，
// 在任何环境都能跑。
//
// 它守的是「改回去」这类回归：别人把 AppKeyResolve 加回来、把 WS 端点重新注册，
// 都会在这里变红。
const routerSourceDir = "."

func readRouterFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(routerSourceDir, name))
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", name, err)
	}
	return string(b)
}

// TestSourceGuard_VisitorChainUsesIdentifyCode 访客公开链必须挂识别码中间件。
func TestSourceGuard_VisitorChainUsesIdentifyCode(t *testing.T) {
	src := readRouterFile(t, "chat_routes.go")

	if !strings.Contains(src, "middleware.IdentifyCodeResolve()") {
		t.Error("chat_routes.go 未挂 middleware.IdentifyCodeResolve()：访客请求拿不到渠道账号")
	}
	if strings.Contains(src, "middleware.AppKeyResolve(") {
		t.Error("chat_routes.go 仍在挂 AppKeyResolve：账号识别只认渠道识别码，AppKey 已删除")
	}
	// chatPublic 组必须同时有租户提示与识别码解析（顺序：租户提示在前）
	if strings.Contains(src, "chatPublic.Use(middleware.IdentifyCodeResolve())") &&
		!strings.Contains(src, "chatPublic.Use(middleware.PublicTenantHint(") {
		t.Error("chatPublic 缺少 PublicTenantHint：多租户下会挑到别家的渠道行")
	}
}

// TestSourceGuard_NoRetiredTransportRoutes WS/SSE 端点不得再注册。
func TestSourceGuard_NoRetiredTransportRoutes(t *testing.T) {
	src := readRouterFile(t, "router.go")
	retired := []string{
		`bus.POST("/ingest"`,
		`bus.GET("/ws"`,
		`bus.GET("/outbox/sse"`,
		`bus.GET("/outbox/wake"`,
	}
	for _, r := range retired {
		if strings.Contains(src, r) {
			t.Errorf("router.go 仍注册已退役端点 %s（入站统一走 POST /gateway，出站走 GET /outbox 轮询）", r)
		}
	}
}

// TestSourceGuard_GatewayEndpointPreserved 统一入站网关与轮询/确认端点必须仍在。
func TestSourceGuard_GatewayEndpointPreserved(t *testing.T) {
	src := readRouterFile(t, "router.go")
	if !strings.Contains(src, `bus.POST("/gateway"`) {
		t.Fatal("router.go 缺 POST /api/channelbus/gateway：统一上报入口消失")
	}
	if !strings.Contains(src, `bus.GET("/outbox"`) {
		t.Fatal("router.go 缺 GET /api/channelbus/outbox：出站通道消失")
	}
	if !strings.Contains(src, `bus.POST("/outbox/ack"`) {
		t.Fatal("router.go 缺 POST /api/channelbus/outbox/ack：扩展无法确认投递结果")
	}
}

// TestSourceGuard_NoChannelWSAssembly WS 传输装配不得回潮。
func TestSourceGuard_NoChannelWSAssembly(t *testing.T) {
	src := readRouterFile(t, "router.go")
	if strings.Contains(src, "channelgw.NewWSTransport(") {
		t.Error("router.go 仍在装配 WS 传输（channelgw/ws.go 已删除）")
	}
}

// TestSourceGuard_ContractNormalizerWired 契约收敛层必须接在 NormalizeEvent 里。
func TestSourceGuard_ContractNormalizerWired(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "service", "inbox_ingress.go"))
	if err != nil {
		t.Fatalf("读取 inbox_ingress.go 失败: %v", err)
	}
	src := string(b)
	if !strings.Contains(src, "NormalizeInboundContract(event)") {
		t.Fatal("NormalizeEvent 未调用 NormalizeInboundContract：四链路契约不再收敛")
	}
	// 必须排在 EventID 生成之前——再往后就是在已被读坏的字段上做判定
	normIdx := strings.Index(src, "NormalizeInboundContract(event)")
	eventIDIdx := strings.Index(src, `if event.EventID == "" {`)
	if normIdx > eventIDIdx && eventIDIdx > 0 {
		t.Error("NormalizeInboundContract 排在了 EventID 兜底之后，收敛点位置漂移")
	}
}
