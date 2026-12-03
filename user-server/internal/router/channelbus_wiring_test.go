package router

import (
	"strings"
	"testing"
)

func TestChannelBusWiring_AllTransportRoutesRequireInitializationAndIdentity(t *testing.T) {
	source := readRouterFile(t, "router.go")
	group := strings.Index(source, `bus := r.Group("/api/channelbus")`)
	initializationGuard := strings.Index(source, `bus.Use(middleware.InitGuard())`)
	identityGuard := strings.Index(source, `bus.Use(middleware.BridgeIngressGuard())`)
	if group < 0 || initializationGuard <= group || identityGuard <= initializationGuard {
		t.Fatal("channelbus 必须依次装配路由组、初始化闸门及渠道识别码闸门")
	}
	for _, route := range []string{
		`bus.POST("/gateway", bridgeHandler.HandleGateway)`,
		`bus.GET("/gateway", bridgeHandler.GetBridgeOutbox)`,
		`bus.GET("/outbox", bridgeHandler.GetBridgeOutbox)`,
		`bus.POST("/outbox/commit", controller.NewBridgeOutboundController(bridgeIngressSvc).Commit)`,
		`bus.POST("/outbox/ack", bridgeHandler.AckBridgeOutbox)`,
		`bus.POST("/selector-health", selectorHealthCtrl.Ingest)`,
		`bus.GET("/capabilities", controller.NewBridgeCapabilitiesController().GetCapabilities)`,
	} {
		if registration := strings.Index(source, route); registration <= identityGuard {
			t.Errorf("端点必须使用同一受保护的生产依赖：%s", route)
		}
	}
	if !strings.Contains(source, "service.NewInboxIngressService(service.NewBridgeAccountOutboundAuthorizer())") {
		t.Error("生产 ingress 必须注入账号出站授权器，commit 才能核验账号及租户归属")
	}
}

func TestChannelBusWiring_NoLegacyBridgeTransportAliases(t *testing.T) {
	source := readRouterFile(t, "router.go")
	for _, retired := range []string{
		`bridgeWS.`, "HandleHTTPIngest", "HandleOutboxSSE", "NewBridgeOutboxWakeController", "NewWSTransport",
		"sagexCtrl.Upload", "sagexCtrl.Bootstrap", "NewSageXEventReceiptRepository",
		"setupChatPublicWebSocket(",
	} {
		if strings.Contains(source, retired) {
			t.Errorf("生产装配不得保留已退役的传输或别名：%s", retired)
		}
	}
}

func TestChannelBusWiring_ReplyProcessingAndAcknowledgementShareDispositionStore(t *testing.T) {
	source := readRouterFile(t, "router.go")
	for _, required := range []string{
		`conversationDispositionStore := repository.NewConversationDispositionRepositoryWithDB(gormDB)`,
		`service.NewConversationDispositionService(conversationDispositionStore)`,
		`webhookSvc.SetConversationDispositionService(conversationDispositionSvc)`,
		`bridgeHandler.SetOutboxAckDisposition(app.NewOutboxAckDispositionApplier(gormDB, conversationDispositionStore))`,
	} {
		if !strings.Contains(source, required) {
			t.Errorf("回复处理与真实 ACK 必须共用处置仓储，缺少装配：%s", required)
		}
	}
}

func TestChannelBusWiring_CanonicalRateExemptionAndMigrationScopes(t *testing.T) {
	source := readRouterFile(t, "router.go")
	for _, retired := range []string{`"/api/bridge/ingest"`, `"/api/ws/channel"`, "sseAllowedCORSOrigins", "sseOriginAllowed"} {
		if strings.Contains(source, retired) {
			t.Errorf("退役传输不得保留限流或 CORS 专用逻辑：%s", retired)
		}
	}
	if !strings.Contains(source, `"/api/channelbus/gateway"`) {
		t.Error("全局限流豁免必须指向 canonical gateway")
	}
	if !strings.Contains(source, `setupMigrationRoutes(tenantAdmin, systemAdmin, gormDB)`) {
		t.Error("迁移路由必须分别注入租户与平台管理组")
	}
}
