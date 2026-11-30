package router

import (
	"os"
	"strings"
	"testing"
)

// 源码守卫：四链路必须只有**一个**上报入口地址 + **一套**请求体。
//
// 背景（2026-12-01 审计）：改造前有三个上报入口、三套请求体、两套鉴权中间件：
//
//	Bridge   → POST /api/channelbus/ingest 或 /gateway   BridgeIngressGuard
//	SageX    → POST /api/integrations/sagex/upload       controller 内自己解码 + 自己返 401
//	WebEmbed → POST /api/chat/public/sessions            IdentifyCodeResolve
//
// 请求体也不一样：messages[] / events[] / 单条对象。
// 这条守卫让「再加一个渠道就再开一个端点」这种事不会再发生。
func TestSourceGuard_SingleIngressEndpoint(t *testing.T) {
	src, err := os.ReadFile("router.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)

	// 1) SageX 旧上报端点必须已删除
	for _, dead := range []string{
		`"/integrations/sagex/upload"`,
		`"/integrations/sagex/bootstrap"`,
	} {
		if strings.Contains(body, dead) {
			t.Errorf("router.go 仍注册了 SageX 旧上报端点 %s：应统一到 /api/channelbus/gateway", dead)
		}
	}

	// 2) 统一网关必须存在
	if !strings.Contains(body, `busWS.POST("/gateway"`) {
		t.Error("缺少统一网关 POST /api/channelbus/gateway")
	}

	// 3) 统一网关注册在带 BridgeIngressGuard 的组里
	gatewayIdx := strings.Index(body, `busWS.Use(middleware.BridgeIngressGuard())`)
	gatewayRoute := strings.Index(body, `busWS.POST("/gateway"`)
	if gatewayIdx < 0 || gatewayRoute < 0 || gatewayIdx > gatewayRoute {
		t.Error("统一网关未挂在 BridgeIngressGuard 之后：识别码鉴权是唯一凭证闸门")
	}
}

// 源码守卫：前端必须用统一的识别码头。
//
// 后端只读 X-Channel-Identify-Code。前端若还发 X-Chat-Channel-Id，
// 后端根本不认——每次请求都在赌「中间件能不能从别处推出渠道」。
func TestSourceGuard_FrontendUsesUnifiedHeader(t *testing.T) {
	const rel = "../../../user-web/src/api/chatPublic.js"
	src, err := os.ReadFile(rel)
	if err != nil {
		t.Skipf("读 %s 失败（可能不在同一工作区）: %v", rel, err)
	}
	// 只看代码行：注释里出现旧头名是正常的（说明「曾经这么用」），
	// 真正要防的是它被当成请求头发出去。
	var codeLines []string
	for _, line := range strings.Split(string(src), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") ||
			strings.HasPrefix(trimmed, "/*") {
			continue
		}
		codeLines = append(codeLines, line)
	}
	body := strings.Join(codeLines, "\n")
	if strings.Contains(body, "X-Chat-Channel-Id") {
		t.Error("chatPublic.js 仍把 X-Chat-Channel-Id 当请求头发：后端只读 X-Channel-Identify-Code")
	}
	if !strings.Contains(body, "X-Channel-Identify-Code") {
		t.Error("chatPublic.js 未使用统一识别码头 X-Channel-Identify-Code")
	}
}

// 源码守卫：前端不得再回落 'default' 渠道。
//
// 后端已删除 default 回落（漏填直接拒绝）。前端再造一个 'default'
// 只会让请求带着不存在的渠道去撞 401，把真原因藏起来。
func TestSourceGuard_FrontendNoDefaultFallback(t *testing.T) {
	files := []string{
		"../../../user-web/src/views/chat/embed/Index.vue",
		"../../../user-web/src/views/chat/embed/ChatWindow.vue",
		"../../../user-web/src/utils/chatSocket.js",
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Skipf("跳过 %s（读不到）: %v", f, err)
		}
		body := string(src)
		for _, bad := range []string{
			"|| 'default'",
			"return 'default'",
		} {
			if strings.Contains(body, bad) {
				t.Errorf("%s 仍回落 %s：后端已删除 default 回落", f, bad)
			}
		}
	}
}
