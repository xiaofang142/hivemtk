package router

import (
	"context"
	"fmt"
	"time"

	knowledgectrl "hivemtk-user/internal/aiagent/knowledge/controller"
	kbrepo "hivemtk-user/internal/aiagent/knowledge/repository"
	knowledgeservice "hivemtk-user/internal/aiagent/knowledge/service"
	"hivemtk-user/internal/app"
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	opsctrl "hivemtk-user/internal/ops/controller"
	"hivemtk-user/internal/pkg/cron"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
	"hivemtk-user/internal/service/reflux"
	"hivemtk-user/internal/service/translation"
	"hivemtk-user/internal/websocket"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupCustomerServiceRoutes(auth *gin.RouterGroup, aiAgentSvc *service.AIAgentService, langResolver *translation.LangConfigResolver, db *gorm.DB, webhookServices ...*service.WebhookService) {
	customerSessionCtrl := controller.NewCustomerSessionController(webhookServices...)
	auth.GET("/customer-sessions", customerSessionCtrl.GetSessions)
	auth.GET("/customer-sessions/pending", customerSessionCtrl.GetPendingSessions)
	auth.POST("/customer-sessions", customerSessionCtrl.CreateSession)
	auth.POST("/customer-sessions/assign", customerSessionCtrl.AssignSession)
	auth.GET("/customer-sessions/:id/messages", customerSessionCtrl.GetMessages)
	auth.POST("/customer-sessions/:id/messages", customerSessionCtrl.SendMessage)
	auth.POST("/customer-sessions/:id/auto-assign", customerSessionCtrl.AutoAssignSession)
	auth.POST("/customer-sessions/:id/close", customerSessionCtrl.CloseSession)
	auth.POST("/customer-sessions/:id/rate", customerSessionCtrl.RateSession)
	auth.POST("/customer-sessions/:id/transfer", customerSessionCtrl.TransferSession)
	auth.POST("/customer-sessions/:id/tags", customerSessionCtrl.TagSession)
	auth.POST("/customer-sessions/:id/takeover", customerSessionCtrl.Takeover)
	auth.POST("/customer-sessions/:id/release", customerSessionCtrl.Release)
	auth.POST("/customer-sessions/:id/switch-handler", customerSessionCtrl.SwitchHandler)
	auth.POST("/customer-sessions/:id/reply", customerSessionCtrl.Reply)
	auth.GET("/customer-sessions/blacklist", customerSessionCtrl.ListActiveBlacklist)
	auth.GET("/customer-sessions/blacklist/check", customerSessionCtrl.IsUserBlacklisted)
	auth.POST("/customer-sessions/blacklist/remove", customerSessionCtrl.Unblacklist)
	auth.POST("/customer-sessions/:id/blacklist", customerSessionCtrl.Blacklist)
	auth.PUT("/customer-sessions/:id/status", customerSessionCtrl.UpdateSessionStatus)
	auth.GET("/customer-sessions/:id", customerSessionCtrl.GetSessionByID)

	agentStatusRepo := repository.NewAgentStatusRepositoryWithDB(db)
	agentStatusCtrl := controller.NewAgentStatusController(
		service.NewAgentStatusService(agentStatusRepo, repository.NewCustomerSessionRepositoryWithDB(db)),
		service.NewCustomerServiceAgentServiceWithRepos(
			repository.NewCustomerServiceAgentRepositoryWithDB(db),
			repository.NewAIAgentRepositoryWithDB(db),
			agentStatusRepo,
			aiAgentSvc,
		),
	)
	auth.POST("/agents", agentStatusCtrl.CreateAgent)
	auth.GET("/agents/me", agentStatusCtrl.GetMyAgent)
	auth.GET("/agents/all", agentStatusCtrl.ListAllAgents)
	auth.GET("/agents/online", agentStatusCtrl.GetOnlineAgents)
	auth.GET("/agents/:id", agentStatusCtrl.GetAgentStatus)
	auth.PUT("/agents/:id/status", agentStatusCtrl.UpdateAgentStatus)
	auth.POST("/agents/:id/online", agentStatusCtrl.GoOnline)
	auth.POST("/agents/:id/offline", agentStatusCtrl.GoOffline)
	auth.GET("/agents/:id/sessions", agentStatusCtrl.GetAgentSessions)

	// 快捷回复/会话标签是客服工作台的数据面：读侧一直对登录态开放，写侧原先钉在
	// AdminAuthMiddleware 上，结果是"菜单给了坐席、页面能打开、新增改删全 403"。
	// 现在写侧交给能力档：这三条口的归属菜单（quickReply / sessionTag）由
	// menu_capability_routes.go 授权决定——勾了菜单就能改，取消勾选就改不了，
	// 与侧栏同一份口径，不再由注册处另写一套。
	quickReplyCtrl := controller.NewQuickReplyController()
	auth.GET("/quick-replies", quickReplyCtrl.GetReplies)
	auth.GET("/quick-replies/categories", quickReplyCtrl.GetReplyCategories)
	quickWrite := auth.Group("/quick-replies")
	quickWrite.POST("", quickReplyCtrl.CreateReply)
	quickWrite.PUT("/:id", quickReplyCtrl.UpdateReply)
	quickWrite.DELETE("/:id", quickReplyCtrl.DeleteReply)

	sessionTagCtrl := controller.NewSessionTagController()
	auth.GET("/session-tags", sessionTagCtrl.GetTags)
	tagWrite := auth.Group("/session-tags")
	tagWrite.POST("", sessionTagCtrl.CreateTag)
	tagWrite.PUT("/:id", sessionTagCtrl.UpdateTag)
	tagWrite.DELETE("/:id", sessionTagCtrl.DeleteTag)

	aiSuggestionCtrl := controller.NewAISuggestionController(
		service.NewAISuggestionServiceWithRepo(repository.NewAISuggestionRepositoryWithDB(db)))
	auth.GET("/ai-suggestions/:session_id", aiSuggestionCtrl.GetSuggestions)
	auth.POST("/ai-suggestions/:id/use", aiSuggestionCtrl.UseSuggestion)

	csQueueCtrl := controller.NewCustomerServiceController()
	auth.GET("/customer-service/queue", csQueueCtrl.GetQueue)
	auth.GET("/customer-service/capacity", csQueueCtrl.GetCapacity)
	auth.GET("/customer-service/agents", csQueueCtrl.GetAgents)

	wsHandler := websocket.NewWSHandler()
	wsHandler.SetLangResolver(langResolver)
	auth.GET("/ws/agent", wsHandler.HandleWebSocket)

	customer360Ctrl := controller.NewCustomer360Controller(service.NewCustomer360Service(repository.NewClueRepositoryWithDB(db)))
	auth.GET("/customer-360", customer360Ctrl.GetCustomer360)
	auth.GET("/customer-360/list", customer360Ctrl.GetCustomerList)
	auth.GET("/customer-360/basic", customer360Ctrl.GetCustomerBasicInfo)
	auth.GET("/customer-360/stats", customer360Ctrl.GetCustomerStats)
	auth.GET("/customer-360/sessions", customer360Ctrl.GetCustomerSessions)
	auth.GET("/customer-360/messages", customer360Ctrl.GetCustomerMessages)
	auth.GET("/customer-360/events", customer360Ctrl.GetCustomerEvents)
	auth.GET("/customer-360/orders", customer360Ctrl.GetCustomerOrders)
	auth.GET("/customer-360/opportunities", customer360Ctrl.GetCustomerOpportunities)
	auth.PUT("/customer-360/tags", customer360Ctrl.UpdateCustomerTags)
	auth.GET("/customer-360/tags", customer360Ctrl.GetCustomerTags)

	customerCtrl := controller.NewCustomerController()
	auth.POST("/customer", customerCtrl.CreateCustomer)
	auth.GET("/customer/list", customer360Ctrl.GetCustomerList)
	auth.GET("/customer/360/:id", customer360Ctrl.GetCustomer360ByID)
	auth.GET("/customer/:id", customer360Ctrl.GetCustomerDetail)
	auth.GET("/customer/:id/behaviors", customer360Ctrl.GetCustomerBehaviors)
	auth.GET("/customer/:id/communications", customer360Ctrl.GetCustomerCommunications)
	// 2026-11-15 审计 H-1 收权：PUT /api/customer/:id 落点是 legacy user 表（无归属列，
	// 无法按行判归属），任意登录角色此前可改任意客户资料/状态——客户身份字段（姓名/
	// 邮箱/电话/状态）的写权收归管理员档。读口行级隔离见 model.dataScopeRoutes 与
	// service 层 EnsureCustomerVisibleByKey（:id 语义按 handler 分流）。
	auth.PUT("/customer/:id", middleware.AdminAuthMiddleware(), customer360Ctrl.UpdateCustomer)
	auth.POST("/customer/:id/tags", customer360Ctrl.AddCustomerTag)
	auth.DELETE("/customer/:id/tags/:tag", customer360Ctrl.RemoveCustomerTag)

	auth.GET("/customer-360/tag-rules", customer360Ctrl.ListTagRules)
	auth.POST("/customer-360/tag-rules", customer360Ctrl.SaveTagRule)
	auth.PUT("/customer-360/tag-rules/:id", customer360Ctrl.UpdateTagRule)
	auth.DELETE("/customer-360/tag-rules/:id", customer360Ctrl.DeleteTagRule)
	auth.GET("/customer-360/tag-stats", customer360Ctrl.GetTagStats)

	oneIDCtrl := controller.NewCustomerOneIDController()
	auth.GET("/customer/oneid/list", oneIDCtrl.ListOneID)
	auth.GET("/customer/oneid/stats", oneIDCtrl.OneIDStats)
	auth.GET("/customer/oneid/conflicts", oneIDCtrl.ListConflicts)
	auth.POST("/customer/oneid/merge", oneIDCtrl.MergeIdentity)
	auth.POST("/customer/oneid/resolve", oneIDCtrl.ResolveIdentity)
	auth.POST("/customer/oneid/conflicts/:id/resolve", oneIDCtrl.ResolveConflict)
	auth.GET("/customer-oneid/:customer_id/identities", oneIDCtrl.GetIdentityMappings)
	auth.POST("/customer-oneid/:customer_id/identities", oneIDCtrl.LinkIdentity)

	auth.GET("/customer/session/list", customerSessionCtrl.GetSessions)
	auth.POST("/customer/session", customerSessionCtrl.CreateSession)
	auth.POST("/customer/session/messages", customerSessionCtrl.SendMessage)
	auth.GET("/customer/session/:id/messages", customerSessionCtrl.GetMessages)
	auth.POST("/customer/session/:id/close", customerSessionCtrl.CloseSession)
	auth.POST("/customer/session/:id/transfer", customerSessionCtrl.TransferSession)

	appConfigCtrl := controller.NewAppConfigController()

	auth.GET("/app-config/health", appConfigCtrl.HealthCheck)

}

func setupMessageRoutes(auth *gin.RouterGroup, db *gorm.DB, ingressSvc *service.InboxIngressService, webhookServices ...*service.WebhookService) {
	// 消息中心（message-hub）同理：全量跨账号消息读口，仅管理员可用
	// （菜单 messageHub 本就限 admin/manager，这里把 API 层补上同一道闸）。
	// 撤回端口（B2）按 db 装配：拿到句柄才装 —— 未装配时端点回 503，
	// 而不是回一句"撤回失败"（见 app/message_hub_recall_wiring.go）。
	messageHubCtrl := controller.NewMessageHubController(
		service.NewMessageHubService().
			WithReachRecaller(app.NewMessageHubReachRecaller(db)).
			WithTombstoneService(service.NewRecallTombstoneService(repository.NewMessageTombstoneRepositoryWithDB(db))))
	hub := auth.Group("/message-hub", middleware.RequireAdminMiddleware())
	hub.POST("/push", messageHubCtrl.Push)
	hub.POST("/push-batch", messageHubCtrl.PushBatch)
	hub.POST("/push-from-channel", messageHubCtrl.PushFromChannel)
	hub.GET("/list", messageHubCtrl.List)
	hub.GET("/stats", messageHubCtrl.Stats)
	hub.GET("/platforms", messageHubCtrl.Platforms)
	hub.GET("/:id", messageHubCtrl.GetByID)
	hub.POST("/:id/read", messageHubCtrl.MarkRead)
	// 撤回挂在 :id/recall（与 :id/read 同形）：撤回对象是**一行**消息，
	// 不是"某个会话里的某条平台号"，按主键寻址才不会跨账号撤错。
	hub.POST("/:id/recall", messageHubCtrl.Recall)

	inboxIngressCtrl := controller.NewInboxIngressController(ingressSvc)
	// lock-human 的 session_id 走 body 寻址，行级守卫的登记表只认路径参数扫不到它，
	// 所以在 controller 里补一道服务层 scope；这里把会话服务装配上（漏装即 fail-closed）。
	inboxIngressCtrl.SetSessionService(service.NewCustomerSessionService())
	auth.POST("/inbox/lock-human", inboxIngressCtrl.LockHuman)
	auth.POST("/inbox/unlock-human/:session_id", inboxIngressCtrl.UnlockHuman)

	// 统一收件箱：会话工作台（列表/详情/已读/置顶/星标/静音/标签/分配/统计/对账/消息线程）
	inboxCtrl := controller.NewInboxController(service.NewInboxService(), webhookServices...)
	auth.GET("/inbox/conversations", inboxCtrl.List)
	auth.GET("/inbox/stats", inboxCtrl.Stats)
	auth.GET("/inbox/assignments", inboxCtrl.ListAssignments)
	auth.GET("/inbox/staff/:staff/load", inboxCtrl.StaffLoad)
	auth.GET("/inbox/agents", inboxCtrl.Agents)
	auth.GET("/inbox/metrics/first-reply", inboxCtrl.FirstReplyMetrics)
	// T10 群聊合并线程口：必须与静态段并列注册在 :id 之前，避免被通配路由吞掉。
	auth.GET("/inbox/group-thread", inboxCtrl.GetGroupThread)
	auth.POST("/inbox/conversation-summary", inboxCtrl.GenerateConversationSummary)
	auth.GET("/inbox/conversations/:id", inboxCtrl.GetByID)
	auth.GET("/inbox/conversations/:id/messages", inboxCtrl.GetMessages)
	auth.POST("/inbox/conversations/:id/read", inboxCtrl.MarkRead)
	auth.POST("/inbox/conversations/:id/reply", inboxCtrl.Reply)
	auth.POST("/inbox/conversations/:id/pin", inboxCtrl.Pin)
	auth.POST("/inbox/conversations/:id/star", inboxCtrl.Star)
	auth.POST("/inbox/conversations/:id/mute", inboxCtrl.Mute)
	auth.POST("/inbox/conversations/:id/snooze", inboxCtrl.Snooze)
	auth.POST("/inbox/conversations/:id/unsnooze", inboxCtrl.Unsnooze)
	auth.POST("/inbox/conversations/:id/tags", inboxCtrl.AddTag)
	auth.DELETE("/inbox/conversations/:id/tags/:tag", inboxCtrl.RemoveTag)
	auth.DELETE("/inbox/conversations/:id/messages/:mid", inboxCtrl.DeleteMessage)
	auth.POST("/inbox/assign", inboxCtrl.Assign)
	auth.POST("/inbox/assign/auto", inboxCtrl.AutoAssign)
	// 对账治理是全库批量修数据 + 回全量计数，不是坐席工作台动作：收进 admin 组，
	// 与 message-hub / platform-accounts 那几个全局治理口同一档。
	inboxAdmin := auth.Group("", middleware.RequireAdminMiddleware())
	inboxAdmin.POST("/inbox/reconcile", inboxCtrl.Reconcile)
	// 出站 unknown（结果不明）对账管理面（CH-37b 刀5）：清单/计数是跨账号全局读口，
	// 迁移是显式人工动作（operator 落 push_error 留痕）——同收 admin 档。
	// 迁移 operator 从 JWT username 取，路由组带 JWTAuth+RequireAdmin 双闸。
	inboxAdmin.GET("/inbox/outbound-unknown", inboxIngressCtrl.ListOutboundUnknown)
	inboxAdmin.GET("/inbox/outbound-unknown/count", inboxIngressCtrl.CountOutboundUnknown)
	inboxAdmin.POST("/inbox/outbound-unknown/reconcile", inboxIngressCtrl.ReconcileOutboundUnknown)
	inboxAdmin.GET("/inbox/delayed-outbound-unknown", inboxIngressCtrl.ListDelayedOutboundUnknown)
	inboxAdmin.POST("/inbox/delayed-outbound-unknown/reconcile", inboxIngressCtrl.ReconcileDelayedOutboundUnknown)
	messageRetentionCtrl := controller.NewMessageRetentionController(service.NewMessageRetentionService())
	inboxAdmin.POST("/inbox/purge", messageRetentionCtrl.Purge)

	// 上报链路已删除，本服务现在只管 installation 绑定，构造不再需要 receipt 仓与 ingress 句柄。
	sagexSvc := service.NewSageXUploadService(repository.NewSageXInstallationRepository())
	sagexCtrl := controller.NewSageXUploadController(sagexSvc)
	sagexCtrl.RegisterAdminRoutes(inboxAdmin)
}

func setupPlatformAccountRoutes(auth *gin.RouterGroup) {
	platformAccountCtrl := controller.NewPlatformAccountController()
	auth.GET("/platform-accounts", platformAccountCtrl.GetAccounts)
	auth.GET("/platform-accounts/platforms", platformAccountCtrl.GetSupportedPlatforms)
	auth.GET("/platform-accounts/:id", platformAccountCtrl.GetAccountByID)
	auth.GET("/platform-accounts/:id/status", platformAccountCtrl.CheckLoginStatus)

	admin := auth.Group("", middleware.AdminAuthMiddleware())
	admin.POST("/platform-accounts", platformAccountCtrl.CreateAccount)
	admin.PUT("/platform-accounts/:id", platformAccountCtrl.UpdateAccount)
	admin.DELETE("/platform-accounts/:id", platformAccountCtrl.DeleteAccount)
	admin.POST("/platform-accounts/:id/login", platformAccountCtrl.LoginAccount)
}

func setupWeComHealthRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	wcHCtrl := controller.NewWeComHealthController(service.NewWeComAccountHealthService(), service.NewWeComIntegrationService())
	auth.GET("/wecom/health/accounts", wcHCtrl.ListAccountsWithHealth)
	auth.GET("/wecom/health/accounts/risks", wcHCtrl.GetRiskAccounts)
	auth.GET("/wecom/health/accounts/select", wcHCtrl.SelectHealthyAccount)
	auth.GET("/wecom/health/accounts/summary", wcHCtrl.GetHealthSummary)
	auth.GET("/wecom/health/accounts/:id", wcHCtrl.GetLatestHealth)
	auth.GET("/wecom/health/accounts/:id/history", wcHCtrl.ListHealthHistory)
	auth.POST("/wecom/health/accounts/:id", wcHCtrl.ReportHealth)
	auth.POST("/wecom/health/accounts/:id/status", wcHCtrl.UpdateAccountStatus)
	auth.POST("/wecom/health/accounts/:id/quota/consume", wcHCtrl.ConsumeQuota)
	auth.POST("/wecom/health/accounts/quota/reset", wcHCtrl.ResetDailyQuota)
	auth.POST("/wecom/messages/ingest", wcHCtrl.IngestMessage)
	auth.POST("/wecom/messages/send", wcHCtrl.SendMessage)
}

func setupIntentRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	rec := service.GetIntentRecognizer()
	if rec == nil {
		rec = service.NewIntentRecognizer(app.GetGlobalDispatcher(), nil)
	}
	intentCtrl := controller.NewIntentController(rec)
	auth.POST("/intent/recognize", intentCtrl.Recognize)
	auth.POST("/intent/recognize/batch", intentCtrl.BatchRecognize)
	auth.GET("/intent/stats", intentCtrl.Stats)
	auth.GET("/intent/recent", intentCtrl.RecentIntents)
	auth.GET("/intent/dict", intentCtrl.Intents)
	auth.POST("/intent/recognize/fine", intentCtrl.RecognizeFine)
	auth.GET("/intent/logs", intentCtrl.IntentLogs)
	auth.GET("/intent/stats/fine", intentCtrl.IntentStatsFine)
	auth.GET("/intent/config", intentCtrl.GetConfig)

	admin := auth.Group("", middleware.AdminAuthMiddleware())
	admin.PUT("/intent/config", intentCtrl.UpdateConfig)

	// TB-01 意图→工具链绑定（管理端 CRUD + 词表；未装配时控制器回 503）。
	chainCtrl := controller.NewIntentToolChainController(app.GetIntentToolChainService())
	admin.GET("/intent/tool-chains", chainCtrl.List)
	admin.GET("/intent/tool-chains/vocab", chainCtrl.Vocab)
	admin.POST("/intent/tool-chains", chainCtrl.Create)
	admin.PUT("/intent/tool-chains/:id", chainCtrl.Update)
	admin.DELETE("/intent/tool-chains/:id", chainCtrl.Delete)

	// T-09 自定义意图词条（管理端 CRUD；识别词典合并 + 绑定动态放行）。
	ciCtrl := controller.NewCustomIntentController(app.GetCustomIntentService())
	admin.GET("/intent/custom", ciCtrl.List)
	admin.POST("/intent/custom", ciCtrl.Create)
	admin.PUT("/intent/custom/:id", ciCtrl.Update)
	admin.DELETE("/intent/custom/:id", ciCtrl.Delete)

	// TB-06b 连接器连通性自检（管理端；凭证只进请求不透响应）。
	connCtrl := controller.NewConnectorController()
	admin.POST("/connector/ping", connCtrl.Ping)

	// TB-09 意图纠错反馈（管理端：改判日志→词面覆盖热生效）。
	fbSvc := service.NewIntentFeedbackService()
	// TB-11 刀3：纠错事件同步落路由聚合表（__correction__ 行；写侧 nil 守卫 fail-open）。
	fbSvc.SetIntentRouteDailyRepository(repository.NewIntentRouteDailyRepositoryWithDB(db))
	fbCtrl := controller.NewIntentFeedbackController(fbSvc)
	admin.POST("/intent/feedback/correct", fbCtrl.Correct)
	admin.GET("/intent/feedback/override", fbCtrl.Override)

	// TB-05 改单申请单（管理端：创建/审批/拒绝/执行/取消；能力路由冻结在创建期）。
	ocCtrl := controller.NewOrderChangeController(app.GetOrderChangeService())
	admin.GET("/order-change-requests", ocCtrl.List)
	admin.GET("/order-change-requests/:id", ocCtrl.Get)
	admin.POST("/order-change-requests", ocCtrl.Create)
	admin.POST("/order-change-requests/:id/approve", ocCtrl.Approve)
	admin.POST("/order-change-requests/:id/reject", ocCtrl.Reject)
	admin.POST("/order-change-requests/:id/complete", ocCtrl.Complete)
	admin.POST("/order-change-requests/:id/execute", ocCtrl.Execute)
	admin.POST("/order-change-requests/:id/cancel", ocCtrl.Cancel)
}

func setupLLMProviderRoutes(auth *gin.RouterGroup) {
	failoverSvc := service.NewLLMFailoverService(app.GetGlobalProviderFailover())
	llmProvCtrl := controller.NewLLMProviderController(failoverSvc)

	auth.GET("/llm/providers/health", llmProvCtrl.GetHealth)

	// —— 非 LLM 语义的管理面：连接器 / MCP 凭证 / 能力矩阵 / 全局 embedding ——
	// 注意：不要放进上面 admin := auth.Group("/llm") 那个组，否则路径会带 /llm 双前缀。
	authPlainAdmin := auth.Group("", middleware.AdminAuthMiddleware())
	{
		authPlainAdmin.GET("/kb-connectors", controller.ListKBConnectors)
		authPlainAdmin.POST("/kb-connectors", controller.CreateKBConnector)
		authPlainAdmin.PUT("/kb-connectors/:id", controller.UpdateKBConnector)
		authPlainAdmin.DELETE("/kb-connectors/:id", controller.DeleteKBConnector)
		authPlainAdmin.POST("/kb-connectors/:id/sync", controller.SyncKBConnector)
		authPlainAdmin.GET("/mcp/credentials", controller.ListMCPCredentials)
		authPlainAdmin.POST("/mcp/credentials", controller.CreateMCPCredential)
		authPlainAdmin.PUT("/mcp/credentials/:id", controller.UpdateMCPCredential)
		authPlainAdmin.DELETE("/mcp/credentials/:id", controller.DeleteMCPCredential)
		authPlainAdmin.GET("/llm/embedding-config/tenant", controller.GetTenantEmbeddingConfig)
		authPlainAdmin.PUT("/llm/embedding-config/tenant", controller.UpdateTenantEmbeddingConfig)
		authPlainAdmin.GET("/llm/rerank-config/tenant", controller.GetTenantRerankConfig)
		authPlainAdmin.PUT("/llm/rerank-config/tenant", controller.UpdateTenantRerankConfig)
		authPlainAdmin.GET("/llm/embedding-providers", controller.GetEmbeddingPlatformProviders)
		authPlainAdmin.GET("/llm/rerank-providers", controller.GetRerankPlatformProviders)
	}
	// F-S079-01：LLM/Embedding/Rerank 的全局覆盖是**平台级**配置（改一条全体
	// 租户的默认推理通道都变），role==admin 不够——SaaS 下租户 admin 也是
	// admin。守卫必须在 AdminAuth 之上再加 PlatformOperatorMiddleware；
	// 读接口同样收口，避免租户 admin 看到别处部署的端点/模型清单。
	platformCfg := auth.Group("", middleware.AdminAuthMiddleware(), middleware.PlatformOperatorMiddleware())
	{
		platformCfg.GET("/llm/embedding-config", controller.GetEmbeddingConfig)
		platformCfg.PUT("/llm/embedding-config", controller.UpdateEmbeddingConfig)
		platformCfg.GET("/llm/llm-config", controller.GetLLMConfig)
		platformCfg.PUT("/llm/llm-config", controller.UpdateLLMConfig)
		platformCfg.GET("/llm/rerank-config", controller.GetRerankConfig)
		platformCfg.PUT("/llm/rerank-config", controller.UpdateRerankConfig)
	}
	// /api/capabilities 由 setupCapabilityRuntimeRoutes 统一注册（D01 能力运行视图）：
	// 旧 CapabilityMatrix 同路径注册会在 Setup 时 panic（handlers already registered）。
	auth.GET("/llm/providers/health/:provider", llmProvCtrl.GetProviderHealth)
	auth.GET("/llm/providers/policy", llmProvCtrl.GetPolicy)
	auth.GET("/llm-routings/providers/health", llmProvCtrl.GetHealth)
	auth.GET("/llm-routings/providers/:provider/health", llmProvCtrl.GetProviderHealth)
	auth.GET("/llm-routings/policy", llmProvCtrl.GetPolicy)

	auth.POST("/llm-routings/resolve", llmProvCtrl.ResolveRoute)
}

func setupTraceRoutes(auth *gin.RouterGroup) {
	traceCtrl := controller.NewTraceController()
	auth.GET("/traces/recent", traceCtrl.ListRecent)
	auth.GET("/trace/:traceId", traceCtrl.GetTrace)
}

func setupSSEDashboardRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	sseCtrl := controller.NewSSEDashboardController()
	auth.GET("/dashboard/sse", sseCtrl.Stream)
	auth.GET("/dashboard/clients", sseCtrl.ListClients)
	auth.GET("/dashboard/topics", sseCtrl.ListTopics)
	auth.GET("/dashboard/stats", sseCtrl.Stats)

	// 实时驾驶舱 SSE（长连接推送）：此前 DashboardSSEController 的三个 handler
	// （Stream/Snapshot/Metrics）没有任何装配点，运行时一律 404——写好的实时面
	// 从未上线。db 传 nil 时控制器进入「离线模式」：连接可建、跳过 DB 采集返回零值快照，
	// 与该控制器原本声明的语义一致。
	dashSSECtrl := controller.NewDashboardSSEController(service.NewDashboardStatsService())
	auth.GET("/dashboards/stream", dashSSECtrl.StreamEventStream)
	auth.GET("/dashboards/snapshot", dashSSECtrl.Snapshot)
	auth.GET("/dashboards/metrics", dashSSECtrl.Metrics)
}

func setupDialogueMemoryRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	memCtrl := controller.NewDialogueMemoryController(service.NewDialogueMemoryService(nil))
	auth.POST("/memory/messages", memCtrl.AppendMessage)
	auth.GET("/memory/short", memCtrl.ShortTerm)
	auth.GET("/memory/long", memCtrl.LongTerm)
	auth.POST("/memory/facts", memCtrl.UpdateKeyFacts)
	auth.POST("/memory/objections", memCtrl.RecordObjection)
	auth.POST("/memory/purchase-intent", memCtrl.UpdatePurchaseIntent)
	auth.POST("/memory/intent-trail", memCtrl.RecordIntent)
	auth.POST("/memory/sop-history", memCtrl.RecordSOP)
	auth.GET("/memory/context", memCtrl.BuildContext)
	auth.GET("/memory/list", memCtrl.Stats)
}

func setupSOPRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	sopCtrl := controller.NewSOPController(service.NewSOPService(nil))

	sopAgentRepo := repository.NewSopAgentRepository(db)
	sopExecRepo := repository.NewSopExecutionRepository(db)
	heatmapCtrl := controller.NewSopHeatmapController(service.NewSopHeatmapService(sopAgentRepo, sopExecRepo))

	auth.GET("/sop", sopCtrl.List)
	auth.GET("/sop/stats", sopCtrl.Stats)
	auth.GET("/sop/match", sopCtrl.MatchByIntent)
	auth.GET("/sop/executions", sopCtrl.ListExecutions)
	auth.GET("/sop/executions/:id", sopCtrl.GetExecution)
	auth.GET("/sop/:id", sopCtrl.Get)
	auth.GET("/sop/:id/abtest/stats", sopCtrl.GetABTestStats)

	auth.GET("/sop/:id/heatmap", heatmapCtrl.GetHeatmap)

	admin := auth.Group("/sop", middleware.AdminAuthMiddleware())
	{
		admin.POST("", sopCtrl.Create)
		admin.PUT("/:id", sopCtrl.Update)
		admin.DELETE("/:id", sopCtrl.Delete)
		admin.POST("/:id/activate", sopCtrl.Activate)
		admin.POST("/:id/deactivate", sopCtrl.Deactivate)
		admin.POST("/executions/:id/pause", sopCtrl.Pause)
		admin.POST("/executions/:id/resume", sopCtrl.Resume)
		admin.POST("/executions/:id/cancel", sopCtrl.Cancel)
		admin.PUT("/:id/abtest/config", sopCtrl.UpdateABTestConfig)
		admin.POST("/execute", sopCtrl.Execute)
		admin.POST("/step", sopCtrl.Step)
	}

	faqCtrl := controller.NewFAQController()
	faqCtrl.RegisterRoutes(auth)

	// T1 低置信度回流：unknown-questions 运营读写口（docs/architecture/design/T1-confidence-reflux.md）
	refluxSvc := reflux.NewRefluxService(repository.NewRefluxRepository(db))
	refluxSvc.SetFAQCreate(func(ctx context.Context, req reflux.FAQCreateReq) (uint, error) {
		// 复用 FAQService.Create（Layer1 关键词索引维护一致）；agent 强绑定语义照旧
		agentID := req.AgentID
		if agentID == 0 {
			return 0, fmt.Errorf("agent_id 必填 (Task 15 强 1对1)")
		}
		enabled := true
		entry := &model.FAQEntry{
			Question: req.Question, Answer: req.Answer,
			Keywords: req.Keywords, Category: req.Category,
			AgentID: &agentID, Intent: req.Intent, Enabled: &enabled,
		}
		if err := service.NewFAQServiceDefault().Create(ctx, entry); err != nil {
			return 0, err
		}
		return entry.ID, nil
	})
	controller.NewUnknownQuestionController(refluxSvc).RegisterRoutes(auth)

	sopTplCtrl := controller.NewSOPTemplateController()
	sopTplCtrl.RegisterRoutes(auth)

	kbCtrl := controller.NewKnowledgeBaseController()
	kbCtrl.RegisterRoutes(auth)

	// T4 知识库冷启动：网站爬取 + QA 自动拆分（设计文档 docs/architecture/design/T4-kb-coldstart.md）
	kbDocumentSvc := knowledgeservice.NewKnowledgeBaseServiceWithDocs(kbrepo.NewKBDocumentRepository(db))
	crawlerSvc := knowledgeservice.NewCrawlerService(kbDocumentSvc)
	qaSplitSvc := knowledgeservice.NewQASplitService(knowledgeservice.NewGatewayLLMClient())
	crawlerSvc.SetQASplitService(qaSplitSvc)
	cron.RegisterKBCrawlerTask(crawlerSvc)
	cron.RegisterKBStaleProcessingSweepTask(kbDocumentSvc)
	knowledgectrl.NewKBCrawlerController(crawlerSvc, qaSplitSvc).RegisterRoutes(auth)

	bindCtrl := controller.NewAgentKBBindingController(service.NewAgentKBBindingService())
	bindCtrl.RegisterRoutes(auth)
}

func setupReachPipelineRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	reachSvc := service.NewReachPipelineService(repository.NewReachPipelineRepository(db))
	// SaaS 配置面改造（B15，2026-11-17）：ALERT_WEBHOOK_URL env 退役，改读参数中心
	// alerting.webhook_url（与 cmd/api/main.go 的告警通道同一键，router 是合法装配层）。
	if hook := service.NewHTTPAlertHook(service.GlobalConfigParam().GetString(context.Background(), "alerting", "webhook_url", "")); hook != nil {
		reachSvc.SetAlertHook(hook)
	}
	reachSvc.SetReachSender(app.NewPipelineReachSender(db))

	app.RegisterWeixinSender(db)
	reachSvc.StartDispatcher(context.Background(), 15*time.Second)
	reachCtrl := controller.NewReachPipelineController(reachSvc)

	auth.GET("/reach/pipelines", reachCtrl.ListPipelines)
	auth.GET("/reach/stats", reachCtrl.Stats)
	auth.GET("/reach/jobs", reachCtrl.ListJobs)
	auth.GET("/reach/pipelines/:id", reachCtrl.GetPipeline)
	auth.GET("/reach/jobs/:id", reachCtrl.GetJob)
	auth.GET("/reach/jobs/with-experiment", reachCtrl.ListJobsWithExperiment)

	admin := auth.Group("", middleware.AdminAuthMiddleware())
	admin.POST("/reach/pipelines", reachCtrl.CreatePipeline)
	admin.POST("/reach/jobs", reachCtrl.EnqueueJob)
	admin.POST("/reach/rate-limit/reset", reachCtrl.ResetRateLimit)
	admin.PUT("/reach/pipelines/:id", reachCtrl.UpdatePipeline)
	admin.DELETE("/reach/pipelines/:id", reachCtrl.DeletePipeline)
	admin.POST("/reach/pipelines/:id/pause", reachCtrl.PausePipeline)
	admin.POST("/reach/pipelines/:id/resume", reachCtrl.ResumePipeline)
	admin.POST("/reach/pipelines/:id/archive", reachCtrl.ArchivePipeline)
	admin.POST("/reach/jobs/:id/cancel", reachCtrl.CancelJob)
	admin.POST("/reach/jobs/:id/retry", reachCtrl.RetryJob)
	admin.POST("/reach/jobs/:id/execute", reachCtrl.ExecuteJob)
}

func setupProactiveReachRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	reachSvc := service.NewReachPipelineService(repository.NewReachPipelineRepository(db))
	proactiveSvc := service.NewProactiveReachService(
		repository.NewProactiveReachRepository(db),
		repository.NewCustomerDoNotContactRepository(db),
		nil,
	)
	service.BindProactiveReachSenders(proactiveSvc, service.ProactiveReachSenderSet{
		Telegram: service.NewTelegramIntegrationService(repository.NewTelegramAccountRepositoryWithDB(db)),
		WhatsApp: service.NewWhatsAppCloudIntegrationService(repository.NewWhatsAppCloudAccountRepositoryWithDB(db)),
		Feishu: service.NewFeishuIntegrationService(
			repository.NewFeishuAccountRepositoryWithDB(db),
			repository.NewFeishuMessageRepositoryWithDB(db),
		),
		WeCom:  service.NewWeComIntegrationService(),
		Wechat: service.NewWechatService(),
	})
	// T-P3-07：直接 API 这条非工具外发路径在同一处装上闸门。装在装配点而不是每个
	// handler 里，是因为这个控制器有 5 个外发入口（单发/快速/按客户/批量/校验），
	// 逐个包等于把"新加一个入口就新漏一条路径"这件事留给下一个改代码的人。
	if !app.AttachReachGate(proactiveSvc) {
		app.LogReachGateSkippedAssemblyPoint("router.setupProactiveReachRoutes")
	}
	// T-P5-03：SOP 的 reach_send 节点复用**这同一个**已装闸门实例，而不是自己 new 一个。
	// 注册节点执行器发生在 cmd/api 启动期的 InitSOPExecutionDispatcher 调用点（早于此处），
	// 所以只能像上面那样事后注入全局；
	// 若这里改成新建实例，退订/频控/闸门三判据就会出现两套互相看不见对方状态的手工装配路径。
	service.SetSOPReachSender(proactiveSvc)
	proactiveCtrl := controller.NewProactiveReachController(proactiveSvc)

	auth.POST("/reach/proactive/send", proactiveCtrl.ProactiveSend)
	auth.POST("/reach/proactive/quick", proactiveCtrl.QuickSend)
	auth.POST("/reach/proactive/validate", proactiveCtrl.ValidateReach)

	auth.POST("/reach/proactive/customer/:customer_id", proactiveCtrl.ProactiveSendFromCustomer)
	auth.GET("/reach/proactive/customer/:customer_id/channels", proactiveCtrl.ListChannels)

	auth.POST("/reach/proactive/batch", proactiveCtrl.BatchProactiveSend)

	_ = reachSvc
}

func setupLLMRoutingRoutes(auth *gin.RouterGroup) {
	dispatcher := app.GetGlobalDispatcher()
	// AV-04a：租户 provider 名单查询经仓储注入（原 Service 内 pkgdb.GetDB() 直查已下沉）
	routingService := service.NewLLMRoutingService(dispatcher, repository.NewLLMProviderRepository())
	llmCtrl := controller.NewLLMRoutingController(routingService)
	if f := app.GetGlobalProviderFailover(); f != nil {
		llmCtrl.SetFailover(service.NewLLMFailoverService(f))
	}

	admin := auth.Group("/llm", middleware.AdminAuthMiddleware())
	{
		admin.POST("/models", llmCtrl.CreateModel)
		admin.PUT("/models/:name", llmCtrl.UpdateModel)
		admin.DELETE("/models/:name", llmCtrl.DeleteModel)
		admin.POST("/models/:name/test", llmCtrl.TestModel)
		admin.GET("/llm-providers", llmCtrl.ListPlatformProviders)
	}
	// F-S090-01：场景路由是 **进程级全局 map**（按 scenario 索引），改一条就改掉
	// 所有租户的流量去向。租户 admin 的 role 同样是 admin，必须再加平台运营方判定。
	routeAdmin := auth.Group("/llm", middleware.AdminAuthMiddleware(), middleware.PlatformOperatorMiddleware())
	{
		routeAdmin.PUT("/strategies", llmCtrl.UpdateStrategies)
		routeAdmin.POST("/strategies", llmCtrl.UpdateStrategies)
		routeAdmin.PUT("/scene-routing", llmCtrl.UpdateSceneRouting)
		routeAdmin.POST("/scene-routing", llmCtrl.UpdateSceneRouting)
		routeAdmin.PUT("/fallback", llmCtrl.UpdateSceneRouting)
		routeAdmin.POST("/fallback", llmCtrl.UpdateSceneRouting)
	}

	admin.GET("/mcp/credentials", controller.ListMCPCredentials)
	admin.POST("/mcp/credentials", controller.CreateMCPCredential)
	admin.PUT("/mcp/credentials/:id", controller.UpdateMCPCredential)
	admin.DELETE("/mcp/credentials/:id", controller.DeleteMCPCredential)
	admin.GET("/kb-connectors", controller.ListKBConnectors)
	admin.POST("/kb-connectors", controller.CreateKBConnector)
	admin.PUT("/kb-connectors/:id", controller.UpdateKBConnector)
	admin.DELETE("/kb-connectors/:id", controller.DeleteKBConnector)
	admin.POST("/kb-connectors/:id/sync", controller.SyncKBConnector)
	auth.GET("/llm/models", llmCtrl.ListModels)
	auth.GET("/llm/models/:name", llmCtrl.GetModel)
	auth.GET("/llm/strategies", llmCtrl.ListStrategies)
	auth.GET("/llm/audit", llmCtrl.ListAuditHistory)
	auth.GET("/llm/stats", llmCtrl.Stats)
	auth.GET("/llm/usage", llmCtrl.Usage)
	auth.GET("/llm/usage/daily", llmCtrl.DailyUsage)
	auth.GET("/llm/cost-stats", llmCtrl.CostStats)
	auth.GET("/llm/fallback", llmCtrl.FallbackConfig)
	auth.GET("/llm/scene-routing", llmCtrl.ListStrategies)
	auth.GET("/llm/scenarios", llmCtrl.ListScenarios)
	auth.GET("/llm/health", llmCtrl.Health)
	auth.GET("/llm/scenario-stats", llmCtrl.ScenarioStats)
	auth.GET("/llm/model-type-stats", llmCtrl.ModelTypeStats)
	auth.GET("/llm/egress-alerts", llmCtrl.EgressAlerts)
	auth.GET("/llm/egress-audit", llmCtrl.EgressAudit)
}

func setupAnalyticsRoutes(auth *gin.RouterGroup) {
	funnelCtrl := opsctrl.NewConversionFunnelController()
	auth.GET("/analytics/funnel", funnelCtrl.GetFunnel)
	auth.GET("/analytics/funnel/stage", funnelCtrl.GetStageDetails)

	aiProdCtrl := opsctrl.NewAIProductivityController()
	auth.GET("/analytics/ai-productivity", aiProdCtrl.GetReport)
	auth.GET("/analytics/ai-productivity/trend", aiProdCtrl.GetDailyTrend)

	personaCtrl := controller.NewSalesPersonaController()
	auth.GET("/analytics/persona/staffs", personaCtrl.ListStaffs)
	auth.GET("/analytics/persona/staffs/:id", personaCtrl.GetReport)
}

func setupObjectionHandlerRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	objSvc := service.NewObjectionHandlerServiceWithRepo(repository.NewScriptLibraryRepository(gormDB))
	objCtrl := controller.NewObjectionHandlerController(objSvc)
	auth.POST("/objection/handle", objCtrl.Handle)
	auth.POST("/objection/classify", objCtrl.Classify)
	auth.GET("/objection/categories", objCtrl.ListCategories)
	auth.POST("/objection/usage", objCtrl.RecordUsage)
}

func setupCustomerJourneyRoutes(auth *gin.RouterGroup) {
	journeyCtrl := controller.NewCustomerJourneyController()
	auth.GET("/customer-journey/overview", journeyCtrl.GetOverview)
	auth.GET("/customer-journey/stages", journeyCtrl.ListStages)
	auth.GET("/customer-journey/by-stage", journeyCtrl.ListByStage)
	auth.POST("/customer-journey/transition", journeyCtrl.TransitionStage)
	auth.POST("/customer-journey/touch", journeyCtrl.TouchCustomer)
}

func setupQualityRoutes(auth *gin.RouterGroup) {
	perfCtrl := opsctrl.NewPerformanceTestController()

	auth.GET("/perf/list", perfCtrl.ListResults)
	auth.GET("/perf/:id", perfCtrl.GetResult)

}

func setupSecurityAuditRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	auditRepo := func() *repository.SecurityAuditRepository {
		r := repository.NewSecurityAuditRepository()
		r.SetDB(context.Background(), gormDB)
		return r
	}()
	ctrl := controller.NewSecurityAuditController(service.NewSecurityAuditService(auditRepo))
	auth.GET("/security/audit/list", ctrl.ListSecurityAudits)
	auth.GET("/security/audit/:id", ctrl.GetSecurityAudit)

	// R39-K3 overview 腿：四路聚合（登录事件/告警/最近审计/JWT 401 聚合）。
	// 401 遥测的写侧在 middleware/security_recorder（router.Setup 统一装配），
	// 读侧经同一个 platform_config_kv 键，两侧不直接依赖。
	overviewCtrl := controller.NewSecurityOverviewController(
		service.NewSecurityOverviewService(auditRepo, repository.NewPlatformConfigKVRepositoryWithDB(gormDB)))
	admin := auth.Group("", middleware.AdminAuthMiddleware())
	admin.GET("/security/overview", overviewCtrl.Overview)
	admin.POST("/security/audit", ctrl.RunSecurityAudit)
}

// setupSecurityRulesRoutes 运营后台「安全规则配置」：敏感词过滤 / 输出内容护栏 / 数据脱敏。
func setupSecurityRulesRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	rulesCtrl := controller.NewSecurityRulesController(service.NewSecurityRulesService())
	auth.GET("/security/rules", rulesCtrl.GetRules)

}

// setupSupportMetricsRoutes 运营后台「指标看板」：自助解决率 / 转人工率 / 会话轮次 / 知识库召回准确率。
func setupSupportMetricsRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	metricsCtrl := controller.NewSupportMetricsController(service.NewSupportMetricsService(repository.NewSupportMetricsRepository(gormDB)))
	auth.GET("/metrics/support", metricsCtrl.GetSupportMetrics)
}
