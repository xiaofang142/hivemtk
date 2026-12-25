package router

import (
	"context"
	"errors"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
	cardsvc "hivemtk-user/internal/service/cards"
	"hivemtk-user/internal/service/translation"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupChatPublicRoutes(public *gin.RouterGroup, db *gorm.DB, orchestrator *service.SmartCSOrchestrator, langResolver *translation.LangConfigResolver, leadMiningSvc *service.Service, ingressSvc func() *service.InboxIngressService) {
	channelSvc := service.MustNewChatChannelService(repository.NewChatChannelRepositoryWithDB(db))
	aiAgentRepo := repository.NewAIAgentRepositoryWithDB(db)
	agentBindingSvc := service.NewChannelAgentBindingServiceWithRepos(
		repository.NewChannelAgentBindingRepositoryWithDB(db),
		aiAgentRepo,
		service.NewAIAgentServiceWithRepo(aiAgentRepo),
	)
	visitorSvc := service.NewVisitorChatService(channelSvc, orchestrator, agentBindingSvc)
	visitorSvc.SetIngressOutbox(repository.NewVisitorIngressOutboxRepository(db))
	// G-02：网页客服入站归一进统一消息总线（message_hub 门禁 + 发掘），
	// 用 WithChannelOwnedAITrigger 抑制中台二次 AI；句柄在请求期取，解开装配顺序。
	if ingressSvc != nil {
		visitorSvc.SetIngressHandler(func(ctx context.Context, event *model.MessageEvent) error {
			svc := ingressSvc()
			if svc == nil {
				return errors.New("inbox ingress service not ready")
			}
			_, err := svc.HandleIngressMessage(ctx, event)
			return err
		})
	}
	// 线索发掘注入（LM-06）：embed 网页客服与其他渠道共用同一发掘队列。
	// 由 Router 传入全局唯一实例，避免重复 New 造成多组 worker 竞争。
	if leadMiningSvc != nil {
		visitorSvc.SetLeadMining(leadMiningSvc)
	}

	chatPublic := public.Group("/chat/public")
	// tenant_code 声明要排在渠道解析**之前**：default/{platform}_card 这类每租户自动
	// 建的渠道键在多租户下注定重复，解析器只有在已绑定租户的作用域里读才不会挑到
	// 别人的渠道行（跨租户同键且没声明 ⇒ 守卫判歧义，最终 401，绝不猜租户）。
	chatPublic.Use(middleware.PublicTenantHint(tenantCodeResolver))
	// 账号识别只认渠道识别码（与 Bridge/SageX/Webhook 同一入口）。
	// 取代 AppKeyResolve：不再接受 AppKey / X-Chat-Channel-Id / channel_id 槽位，
	// 也不再回落 DefaultChannelID —— 回落会把「配置漏了」伪装成「用了别人的渠道」。
	middleware.SetIdentifyCodeResolver(channelAccountIdentifyResolver{svc: service.NewChannelAccountResolver(), chatSvc: channelSvc})
	chatPublic.Use(middleware.IdentifyCodeResolve())
	chatPublic.Use(middleware.LangResolverMiddleware(langResolver))
	// 访客双维限流四条（R2 参数化）：装配期读一次塞进限流器构造，改完需重启才生效
	// （种子 ratelimit.visitor_* 标 Restart=true）。走直连范式——本包已 import service。
	// 默认值 20/40/100/200 即接线前 DefaultVisitorRateLimitConfig 的值，行为零变更。
	rlCP := service.GlobalConfigParam()
	chatPublic.Use(middleware.VisitorRateLimitMiddleware(middleware.VisitorRateLimitConfig{
		PerIPRPS:         float64(rlCP.GetInt(context.Background(), "ratelimit", "visitor_per_ip_rps", 20)),
		PerIPBucket:      rlCP.GetInt(context.Background(), "ratelimit", "visitor_per_ip_bucket", 40),
		PerChannelRPS:    float64(rlCP.GetInt(context.Background(), "ratelimit", "visitor_per_channel_rps", 100)),
		PerChannelBucket: rlCP.GetInt(context.Background(), "ratelimit", "visitor_per_channel_bucket", 200),
		Enabled:          true,
	}))

	// 这里**不能**挂 SanitizeMiddleware：它改写的是处理器实际读取的请求体，而不是日志副本。
	// 实测（2026-11-06 真机）：公开会话的 channel_id 是 36 位 UUID，命中 tokenRe
	// （\b[A-Za-z0-9_-]{30,}\b）后被替换成 `7d35...6225`，控制器拿脱敏值去查
	// chat_channels ⇒ 合法渠道也回「渠道不存在」；访客消息正文里的长串（URL/单号/
	// 英文长词）同样会在入库前被截断成 `Toke...6789`，业务数据被永久污染。
	// 脱敏/掩码是**日志出口**的职责（凭据由 APIInteractionLogger 按字段名 redact，
	// PII 如需掩码也应在日志侧另做），不能改写处理器读到的入参。
	// 渠道/会话/访客标识与消息正文都是业务数据，必须原样进入处理器。

	ctrl := controller.NewChatPublicController(visitorSvc, channelSvc)

	chatPublic.GET("/channel/:app_key/info", ctrl.GetChannelInfoByAppKey)

	chatPublic.POST("/sessions", ctrl.OpenSession)
	chatPublic.GET("/sessions/active", ctrl.GetActiveSession)
	chatPublic.GET("/sessions/recent-closed", ctrl.GetRecentClosedSessions)
	chatPublic.GET("/sessions/:session_id/messages", ctrl.GetMessages)
	chatPublic.GET("/sessions/:session_id/offline-messages", ctrl.GetOfflineMessages)
	chatPublic.POST("/sessions/:session_id/messages", ctrl.SendMessage)
	chatPublic.POST("/sessions/:session_id/transfer", ctrl.RequestHumanTransfer)
	chatPublic.POST("/sessions/:session_id/close", ctrl.CloseSession)
	chatPublic.POST("/sessions/:session_id/rate", ctrl.RateSession)
	// 访客从 recent-closed 列表点开更早的会话时，先换回该会话的 visitor_token，
	// 否则这条会话上的 history/offline/close/rate 会全部 403。
	chatPublic.POST("/sessions/:session_id/token", ctrl.ExchangeSessionToken)

	chatPublic.GET("/agents/available", ctrl.CountAvailableAgents)

	chatPublic.GET("/upload-token", ctrl.GetUploadToken)

}

func setupChatChannelAdminRoutes(auth *gin.RouterGroup, db *gorm.DB) {
	channelSvc := service.MustNewChatChannelService(repository.NewChatChannelRepositoryWithDB(db))
	ctrl := controller.NewChatChannelController(channelSvc)

	auth.GET("/chat-channels", ctrl.List)
	auth.GET("/chat-channels/:channel_id", ctrl.Get)
	admin := auth.Group("/chat-channels", middleware.AdminAuthMiddleware())
	{
		admin.POST("", ctrl.Create)
		admin.PUT("/:channel_id", ctrl.Update)
		admin.DELETE("/:channel_id", ctrl.Delete)
		admin.POST("/:channel_id/rotate-key", ctrl.RotateAppKey)
		admin.POST("/:channel_id/reset-secret", ctrl.ResetAppSecret)
	}
}

func setupWeComRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	wecomCtrl := controller.NewWeComController(service.NewWeComService())

	auth.GET("/wecom/customers", wecomCtrl.GetCustomerList)
	auth.GET("/wecom/groups", wecomCtrl.GetGroupList)
	auth.GET("/wecom/messages", wecomCtrl.GetMessageList)
	auth.GET("/wecom/tags", wecomCtrl.GetTagList)
	admin := auth.Group("/wecom", middleware.AdminAuthMiddleware())
	{
		customerService := controller.NewWeComCSAccountController(service.NewWeComCSAccountService())
		admin.GET("/cs-accounts", customerService.List)
		admin.POST("/cs-accounts", customerService.Create)
		admin.PUT("/cs-accounts/:id", customerService.Update)
		admin.DELETE("/cs-accounts/:id", customerService.Delete)
		admin.GET("/accounts", wecomCtrl.GetAccountList)
		admin.GET("/accounts/:id", wecomCtrl.GetAccountByID)
		admin.POST("/accounts", wecomCtrl.CreateAccount)
		admin.PUT("/accounts/:id", wecomCtrl.UpdateAccount)
		admin.DELETE("/accounts/:id", wecomCtrl.DeleteAccount)
		admin.POST("/accounts/:id/sync-customers", wecomCtrl.SyncCustomers)
		admin.POST("/accounts/:id/sync-groups", wecomCtrl.SyncGroups)
		admin.POST("/accounts/:id/send-message", wecomCtrl.SendMessage)
		admin.POST("/accounts/:id/refresh", wecomCtrl.RefreshAccount)
		admin.POST("/accounts/:id/sync-tags", wecomCtrl.SyncTags)
	}
}

func setupCardShareRoutes(r *gin.Engine, gormDB *gorm.DB) {
	douyinCardCtrl := controller.NewDouyinCardController(cardsvc.NewDouyinCardService(gormDB))
	r.GET("/share/douyin/:id", middleware.PublicPlatformIDTenant(gormDB, "cards", model.CardPlatformDouyin), douyinCardCtrl.SharePage)

	kuaishouCardCtrl := controller.NewKuaishouCardController(cardsvc.NewKuaishouCardService(gormDB))
	r.GET("/share/kuaishou/:id", middleware.PublicPlatformIDTenant(gormDB, "cards", model.CardPlatformKuaishou), kuaishouCardCtrl.SharePage)

	xiaohongshuCardCtrl := controller.NewXiaohongshuCardController(cardsvc.NewXiaohongshuCardService(repository.NewXiaohongshuCardRepository(gormDB), cardsvc.NewShortLinkService(repository.NewShortLinkRepository(gormDB), repository.NewDomainPoolRepository(gormDB), repository.NewShortLinkAccessRepository(gormDB)), service.NewDomainPoolService(repository.NewDomainPoolRepository(gormDB), repository.NewDomainBlacklistRepository(gormDB))))
	r.GET("/share/xiaohongshu/:id", middleware.PublicPlatformIDTenant(gormDB, "cards", model.CardPlatformXiaohongshu), xiaohongshuCardCtrl.SharePage)

	xianyuCardCtrl := controller.NewXianyuCardController(cardsvc.NewXianyuCardService(gormDB), cardsvc.NewXianyuCardStatsService(gormDB))
	r.GET("/share/xianyu/:id", middleware.PublicPlatformIDTenant(gormDB, "cards", model.CardPlatformXianyu), xianyuCardCtrl.SharePage)
}
