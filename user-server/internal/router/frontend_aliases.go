package router

import (
	"fmt"
	"runtime/debug"

	"hivemtk-user/internal/app"
	contentctrl "hivemtk-user/internal/content/controller"
	contentrepo "hivemtk-user/internal/content/repository"
	contentService "hivemtk-user/internal/content/service"
	"hivemtk-user/internal/controller"
	emailservice "hivemtk-user/internal/email/service"
	"hivemtk-user/internal/middleware"
	opsctrl "hivemtk-user/internal/ops/controller"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
	cardsvc "hivemtk-user/internal/service/cards"
	smssvc "hivemtk-user/internal/service/sms"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// aliasRegFailures 记录 setupFrontendAliases 中注册失败的前端兼容别名。
//
// 别名层是「尽力而为」的兼容层：绝大多数失败是「权威路由已存在」的冗余注册，
// 无害。但失败也可能意味着别名**从未生效**（path 冲突、拼写错误、权威路由被改名），
// 这类问题在修复前是完全静默的。故保留可查询的记录，并由
// TestFrontendAliases_NoFailedRegistration 断言其为空 —— 让「别名没生效」变成
// 会失败的测试，而不是启动日志里没人看的告警。
var aliasRegFailures []string

func setupFrontendAliases(auth, systemAdmin *gin.RouterGroup, engine *gin.Engine, gormDB *gorm.DB) {
	aliasRegFailures = nil
	aiAgentSvc := service.NewAIAgentServiceWithRepo(repository.NewAIAgentRepositoryWithDB(gormDB))
	// doReg 注册前端兼容别名。
	//
	// ⚠️ 原实现在 recover 中 `_ = r` **静默吞掉**注册失败，导致别名层
	// 完全没有可观测性 —— 审计时实测有 58 处 doReg 在每次启动时静默失败而无人知晓
	// （同期 doRegAdmin 会打印告警，两者行为不一致）。现改为与 doRegAdmin 一致地打印
	// 告警，使「别名没生效」这件事在启动日志里可见。
	// 失败通常是「权威路由已存在」的冗余注册；若失败原因是 path 冲突或拼写错误，
	// 则说明该别名从未生效，需要人工核对。
	doReg := func(method, path string, handlers ...gin.HandlerFunc) {
		defer func() {
			if r := recover(); r != nil {
				msg := fmt.Sprintf("doReg %s %s -> %v\n%s", method, path, r, debug.Stack())
				aliasRegFailures = append(aliasRegFailures, msg)
				logger.Warn(msg)
			}
		}()
		switch method {
		case "GET":
			auth.GET(path, handlers...)
		case "POST":
			auth.POST(path, handlers...)
		case "PUT":
			auth.PUT(path, handlers...)
		case "DELETE":
			auth.DELETE(path, handlers...)
		case "PATCH":
			auth.PATCH(path, handlers...)
		}
	}

	doRegAdmin := func(method, path string, handlers ...gin.HandlerFunc) {
		defer func() {
			if r := recover(); r != nil {
				msg := fmt.Sprintf("doRegAdmin %s %s -> %v\n%s", method, path, r, debug.Stack())
				aliasRegFailures = append(aliasRegFailures, msg)
				logger.Warn(msg)
			}
		}()
		adminHandlers := append([]gin.HandlerFunc{middleware.AdminAuthMiddleware()}, handlers...)
		switch method {
		case "GET":
			auth.GET(path, adminHandlers...)
		case "POST":
			auth.POST(path, adminHandlers...)
		case "PUT":
			auth.PUT(path, adminHandlers...)
		case "DELETE":
			auth.DELETE(path, adminHandlers...)
		case "PATCH":
			auth.PATCH(path, adminHandlers...)
		}
		logger.Infof("doRegAdmin registered: %s %s (handlers=%d)", method, path, len(adminHandlers))
	}

	notifCtrl := controller.NewNotificationController(service.NewNotificationService())
	doReg("GET", "/notifications/list", notifCtrl.List)

	clueRepo := repository.NewClueRepositoryWithDB(gormDB)
	clueCtrl := controller.NewClueController(service.NewClueService(clueRepo, service.NewClueScoreService()))
	doReg("GET", "/clues", clueCtrl.GetClueList)
	doReg("GET", "/clues/import", clueCtrl.GetClueTypes)
	doReg("GET", "/clue-statistics/overview", clueCtrl.GetClueStatistics)

	customer360Ctrl := controller.NewCustomer360Controller(service.NewCustomer360Service(repository.NewClueRepositoryWithDB(gormDB)))

	doReg("GET", "/customer-tags", customer360Ctrl.GetCustomerTags)
	doReg("PUT", "/customer-tags", customer360Ctrl.UpdateCustomerTags)
	doReg("GET", "/tag-segments", customer360Ctrl.GetTagStats)
	doReg("GET", "/tag-segmentation/list", customer360Ctrl.GetTagStats)

	customerEventCtrl := controller.NewCustomerEventController()
	doReg("GET", "/customer-events", customerEventCtrl.GetEventStats)
	doReg("GET", "/customer-events/stats", customerEventCtrl.GetEventStats)
	doReg("GET", "/customer-events/customer/:customer_id", customerEventCtrl.GetEventHistory)
	doReg("POST", "/customer-events/track", customerEventCtrl.TrackEvent)
	doReg("POST", "/customer-events/pageview", customerEventCtrl.TrackPageView)
	doReg("POST", "/customer-events/click", customerEventCtrl.TrackClick)
	doReg("POST", "/customer-events/purchase", customerEventCtrl.TrackPurchase)
	doReg("POST", "/customer-events/signup", customerEventCtrl.TrackSignup)
	doReg("POST", "/customer-events/login", customerEventCtrl.TrackLogin)
	doReg("POST", "/customer-events/add-to-cart", customerEventCtrl.TrackAddToCart)

	userSegmentCtrl := controller.NewUserSegmentController()
	doReg("GET", "/user-segments/list", userSegmentCtrl.ListRFMRules)
	doReg("GET", "/user-segments/rfm/list", userSegmentCtrl.GetRFMList)
	doReg("GET", "/user-segments/layers", userSegmentCtrl.GetLayerDescription)

	unifiedMsgCtrl := controller.NewUnifiedMessageController()
	// 2026-11-10 内容重复菜单收口：unifiedMessage 菜单已除名（与统一收件箱
	// 用户视角重复，数据面由客户 360 message_history 承载），能力表里指向该
	// key 的两行同步删除。这三个只读别名从 auth 档提到 admin 档（与下面
	// oneid merge-rules 同款 doRegAdmin）——除名前它的实际口径就是仅 admin
	// （注册表 Roles=admin ⇒ 非超管无从获得授予，能力面恒拦），提到路由级
	// admin 门只是把同一口径落到更直接的机制上，无放宽。
	doRegAdmin("GET", "/unified-messages", unifiedMsgCtrl.GetMessages)
	doRegAdmin("GET", "/unified-messages/list", unifiedMsgCtrl.GetMessages)
	doRegAdmin("GET", "/unified-messages/:id", unifiedMsgCtrl.GetMessageByID)

	oneIDCtrl := controller.NewCustomerOneIDController()
	doReg("GET", "/oneid/identities", oneIDCtrl.ListOneID)
	doReg("GET", "/oneid/conflicts", oneIDCtrl.ListConflicts)

	doRegAdmin("GET", "/oneid/merge-rules", oneIDCtrl.GetMergeRules)
	doRegAdmin("POST", "/oneid/merge-rules", oneIDCtrl.SaveMergeRules)
	doRegAdmin("DELETE", "/oneid/merge-rules/:id", oneIDCtrl.DeleteMergeRule)

	doRegAdmin("POST", "/oneid/merge-rules/preview", oneIDCtrl.PreviewMergeRules)

	customerSessionCtrl := controller.NewCustomerSessionController()
	doReg("GET", "/customer-sessions/list", customerSessionCtrl.GetSessions)

	intentRec := service.GetIntentRecognizer()
	if intentRec == nil {
		intentRec = service.NewIntentRecognizer(app.GetGlobalDispatcher(), nil)
	}
	intentCtrl := controller.NewIntentController(intentRec)
	doReg("GET", "/intent-records", intentCtrl.RecentIntents)
	doReg("GET", "/intent-records/list", intentCtrl.RecentIntents)
	doReg("GET", "/intent-records/stats", intentCtrl.Stats)
	doReg("GET", "/intent-records/dict", intentCtrl.Intents)
	doReg("POST", "/intent-records/recognize", intentCtrl.Recognize)
	doReg("POST", "/intent-records/recognize/batch", intentCtrl.BatchRecognize)
	doReg("GET", "/intent-records/config", intentCtrl.GetConfig)
	doReg("GET", "/intent-records/keywords-override", intentCtrl.GetKeywordOverride)
	doRegAdmin("PUT", "/intent-records/keywords-override", intentCtrl.UpdateKeywordOverride)

	memCtrl := controller.NewDialogueMemoryController(service.NewDialogueMemoryService(nil))
	doReg("GET", "/dialogue-memories", memCtrl.Stats)
	doReg("GET", "/dialogue-memories/list", memCtrl.Stats)
	doReg("GET", "/dialogue-memories/stats", memCtrl.Stats)
	doReg("GET", "/dialogue-memories/:customer_id", memCtrl.ShortTerm)
	doReg("POST", "/dialogue-memories/messages", memCtrl.AppendMessage)
	doReg("GET", "/dialogue-memories/short", memCtrl.ShortTerm)
	doReg("GET", "/dialogue-memories/long", memCtrl.LongTerm)
	doReg("POST", "/dialogue-memories/facts", memCtrl.UpdateKeyFacts)
	doReg("POST", "/dialogue-memories/objections", memCtrl.RecordObjection)
	doReg("POST", "/dialogue-memories/purchase-intent", memCtrl.UpdatePurchaseIntent)
	doReg("POST", "/dialogue-memories/intent-trail", memCtrl.RecordIntent)
	doReg("POST", "/dialogue-memories/sop-history", memCtrl.RecordSOP)
	doReg("GET", "/dialogue-memories/context", memCtrl.BuildContext)

	// AV-04a：别名路由与主路由同口径——租户 provider 名单查询经仓储注入
	routingSvc := service.NewLLMRoutingService(app.GetGlobalDispatcher(), repository.NewLLMProviderRepository())
	llmCtrl := controller.NewLLMRoutingController(routingSvc)
	doReg("GET", "/llm-routing/rules", llmCtrl.ListStrategies)
	doReg("GET", "/llm-routing/models", llmCtrl.ListModels)

	reachCtrl := controller.NewReachPipelineController(service.NewReachPipelineService(repository.NewReachPipelineRepository(gormDB)))
	doReg("GET", "/reach-pipelines", reachCtrl.ListPipelines)
	doReg("GET", "/reach-pipelines/list", reachCtrl.ListPipelines)
	doReg("GET", "/reach-pipelines/:id", reachCtrl.GetPipeline)

	// AV-04c：MarketingFlowDeps 直构（原 service.NewMarketingFlowDeps 工厂已收口到装配处）。
	marketingFlowCtrl := contentctrl.NewMarketingFlowController(contentService.NewMarketingFlowService(contentService.MarketingFlowDeps{
		FlowRepo:         contentrepo.NewMarketingFlowRepository(gormDB),
		ExecutionRepo:    contentrepo.NewFlowExecutionRepository(gormDB),
		UserTagRepo:      repository.NewUserTagRepositoryWithDB(gormDB),
		OrderRepo:        repository.NewOrderRepositoryWithDB(gormDB),
		ClueRepo:         repository.NewClueRepositoryWithDB(gormDB),
		SessionRepo:      repository.NewCustomerSessionRepositoryWithDB(gormDB),
		AgentRepo:        repository.NewAgentStatusRepositoryWithDB(gormDB),
		OperationLogRepo: repository.NewOperationLogRepositoryWithDB(gormDB),
	}))
	doReg("GET", "/marketing-flows/list", marketingFlowCtrl.GetFlowList)

	doReg("GET", "/marketing-flows/executions", marketingFlowCtrl.GetExecutionList)
	doReg("GET", "/marketing-flows/executions/stats", marketingFlowCtrl.GetExecutionStats)

	batchOpCtrl := contentctrl.NewBatchOperationController(contentService.NewBatchOperationService(contentService.BatchOperationDeps{
		BatchOpRepo: contentrepo.NewBatchOperationRepository(gormDB),
		ClueRepo:    repository.NewClueRepositoryWithDB(gormDB),
		UserRepo:    repository.NewUserRepositoryWithDB(gormDB),
	}))
	doReg("GET", "/batch-operations", batchOpCtrl.GetTools)
	doReg("GET", "/batch-operations/list", batchOpCtrl.GetHistories)

	sopCtrl := controller.NewSOPController(service.NewSOPService(nil))
	doReg("GET", "/sop-agents", sopCtrl.List)
	doReg("GET", "/sop-agents/list", sopCtrl.List)
	doReg("GET", "/sop-agents/stats", sopCtrl.Stats)
	doReg("GET", "/sop-agents/:id", sopCtrl.Get)

	scriptCtrl := contentctrl.NewScriptTemplateController(
		contentService.NewScriptTemplateService(contentService.ScriptTemplateDeps{
			TemplateRepo: contentrepo.NewScriptTemplateRepository(gormDB),
			CategoryRepo: contentrepo.NewScriptCategoryRepository(gormDB),
		}),
		contentService.NewScriptTemplateSyncService(contentService.ScriptTemplateSyncDeps{
			TemplateRepo: contentrepo.NewScriptTemplateRepository(gormDB),
		}))
	doReg("GET", "/script-templates", scriptCtrl.GetTemplateList)
	doReg("GET", "/script-templates/list", scriptCtrl.GetTemplateList)
	doReg("GET", "/script-templates/categories", scriptCtrl.GetCategories)
	doReg("GET", "/script-templates/:id", scriptCtrl.GetTemplateByID)
	doReg("GET", "/script-templates/search", scriptCtrl.SearchTemplates)
	doReg("GET", "/script-templates/public", scriptCtrl.GetPublicTemplates)
	doReg("POST", "/script-templates/recommend", scriptCtrl.RecommendScript)

	agentStatusAliasRepo := repository.NewAgentStatusRepositoryWithDB(gormDB)
	agentStatusCtrl := controller.NewAgentStatusController(
		service.NewAgentStatusService(agentStatusAliasRepo, repository.NewCustomerSessionRepositoryWithDB(gormDB)),
		service.NewCustomerServiceAgentServiceWithRepos(
			repository.NewCustomerServiceAgentRepositoryWithDB(gormDB),
			repository.NewAIAgentRepositoryWithDB(gormDB),
			agentStatusAliasRepo,
			aiAgentSvc,
		),
	)
	doReg("GET", "/agent-statuses", agentStatusCtrl.GetOnlineAgents)
	doReg("GET", "/agent-statuses/online", agentStatusCtrl.GetOnlineAgents)
	doReg("GET", "/agent-statuses/list", agentStatusCtrl.ListAllAgents)
	doReg("GET", "/agent-statuses/:id", agentStatusCtrl.GetAgentStatus)
	doReg("PUT", "/agent-statuses/:id/status", agentStatusCtrl.UpdateAgentStatus)
	doReg("POST", "/agent-statuses/:id/online", agentStatusCtrl.GoOnline)
	doReg("POST", "/agent-statuses/:id/offline", agentStatusCtrl.GoOffline)
	doReg("GET", "/agent-statuses/available", agentStatusCtrl.GetOnlineAgents)
	doReg("GET", "/agent-statuses/:id/sessions", agentStatusCtrl.GetAgentSessions)

	quickReplyCtrl := controller.NewQuickReplyController()
	doReg("GET", "/quick-replies/list", quickReplyCtrl.GetReplies)

	aiSuggestionCtrl := controller.NewAISuggestionController(
		service.NewAISuggestionServiceWithRepo(repository.NewAISuggestionRepositoryWithDB(gormDB)))
	doReg("GET", "/ai-suggestions", aiSuggestionCtrl.GetSuggestions)

	objCtrl := controller.NewObjectionHandlerController(
		service.NewObjectionHandlerServiceWithRepo(repository.NewScriptLibraryRepository(gormDB)))
	doReg("GET", "/objection-templates", objCtrl.ListCategories)
	doReg("GET", "/objection-templates/list", objCtrl.ListCategories)
	doReg("POST", "/objection-templates/handle", objCtrl.Handle)
	doReg("POST", "/objection-templates/classify", objCtrl.Classify)
	doReg("POST", "/objection-templates/usage", objCtrl.RecordUsage)

	personaCtrl := controller.NewSalesPersonaController()
	doReg("GET", "/sales-champions", personaCtrl.ListStaffs)
	doReg("GET", "/sales-champions/list", personaCtrl.ListStaffs)
	doReg("GET", "/sales-champions/:id", personaCtrl.GetReport)

	emailListCtrl := controller.NewEmailListController(emailservice.NewEmailListService(repository.NewClueRepositoryWithDB(gormDB)))
	doReg("GET", "/email/lists", emailListCtrl.GetEmailListList)
	doReg("GET", "/email/lists/list", emailListCtrl.GetEmailListList)
	doReg("GET", "/email/lists/:id", emailListCtrl.GetEmailListDetail)
	doReg("GET", "/email/lists/:id/tracking", emailListCtrl.GetTracking)

	emailSmtpCtrl := controller.NewEmailSmtpController()
	doReg("GET", "/email/smtps", emailSmtpCtrl.GetEmailSmtpList)
	doReg("GET", "/email/smtps/list", emailSmtpCtrl.GetEmailSmtpList)
	doReg("GET", "/email/smtps/:id", emailSmtpCtrl.GetEmailSmtp)

	smsCtrl := controller.NewSmsController(smssvc.NewSmsService(repository.NewSmsRepository()))
	doReg("GET", "/sms/records", smsCtrl.GetSmsList)
	doReg("GET", "/sms/records/list", smsCtrl.GetSmsList)

	doReg("GET", "/sms/drafts", smsCtrl.GetDraftList)
	doReg("GET", "/sms/drafts/list", smsCtrl.GetDraftList)

	doReg("GET", "/sms/jobs", smsCtrl.GetJobList)
	doReg("GET", "/sms/jobs/list", smsCtrl.GetJobList)

	doReg("GET", "/sms/configs", smsCtrl.GetConfig)
	doReg("GET", "/sms/configs/list", smsCtrl.GetConfig)

	{
		douyinCtrl := controller.NewDouyinCardController(cardsvc.NewDouyinCardService(gormDB))
		doReg("GET", "/douyin-cards", douyinCtrl.GetList)
		doReg("GET", "/douyin-cards/list", douyinCtrl.GetList)
		doReg("GET", "/douyin-cards/:id", douyinCtrl.GetByID)
	}
	{
		kuaishouCtrl := controller.NewKuaishouCardController(cardsvc.NewKuaishouCardService(gormDB))
		doReg("GET", "/kuaishou-cards", kuaishouCtrl.GetList)
		doReg("GET", "/kuaishou-cards/list", kuaishouCtrl.GetList)
		doReg("GET", "/kuaishou-cards/:id", kuaishouCtrl.GetByID)
	}
	{
		xhsCtrl := controller.NewXiaohongshuCardController(cardsvc.NewXiaohongshuCardService(repository.NewXiaohongshuCardRepository(gormDB), cardsvc.NewShortLinkService(repository.NewShortLinkRepository(gormDB), repository.NewDomainPoolRepository(gormDB), repository.NewShortLinkAccessRepository(gormDB)), service.NewDomainPoolService(repository.NewDomainPoolRepository(gormDB), repository.NewDomainBlacklistRepository(gormDB))))
		doReg("GET", "/xiaohongshu-cards", xhsCtrl.GetList)
		doReg("GET", "/xiaohongshu-cards/list", xhsCtrl.GetList)
		doReg("GET", "/xiaohongshu-cards/:id", xhsCtrl.GetByID)
	}
	{
		xianyuCtrl := controller.NewXianyuCardController(cardsvc.NewXianyuCardService(gormDB), cardsvc.NewXianyuCardStatsService(gormDB))
		doReg("GET", "/xianyu-cards", xianyuCtrl.GetList)
		doReg("GET", "/xianyu-cards/list", xianyuCtrl.GetList)
		doReg("GET", "/xianyu-cards/:id", xianyuCtrl.GetByID)
	}

	tiktokCtrl := controller.NewTikTokCardController(
		cardsvc.NewTikTokCardService(),
	)
	doReg("GET", "/tiktok-cards", tiktokCtrl.List)
	doReg("GET", "/tiktok-cards/list", tiktokCtrl.List)
	doReg("GET", "/tiktok-cards/:id", tiktokCtrl.Get)

	// 渠道账号列表别名与权威口同层级：GET /api/feishu/accounts 与 /api/telegram/accounts
	// 由权威路由挂 admin，别名此前落在 doReg（登录即可读），等于"同一个 handler、
	// 换个 URL 就掉一级守卫"。这两个口回的是对端渠道的账号清单（app_id、同步状态、
	// 错误详情），属于运营配置面，不是坐席工作数据；前端零消费点（全仓 grep user-web 无引用）。
	feishuCtrl := controller.NewFeishuAccountController(
		service.NewFeishuService(repository.NewFeishuAccountRepositoryWithDB(gormDB)),
		service.NewFeishuIntegrationService(
			repository.NewFeishuAccountRepositoryWithDB(gormDB),
			repository.NewFeishuMessageRepositoryWithDB(gormDB),
		),
	)
	doRegAdmin("GET", "/feishu/accounts/list", feishuCtrl.List)

	tgCtrl := controller.NewTelegramAccountController(
		service.NewTelegramService(repository.NewTelegramAccountRepositoryWithDB(gormDB)),
	)
	doRegAdmin("GET", "/telegram/accounts/list", tgCtrl.List)

	shortLinkCtrl := controller.NewShortLinkController(cardsvc.NewShortLinkService(repository.NewShortLinkRepository(gormDB), repository.NewDomainPoolRepository(gormDB), repository.NewShortLinkAccessRepository(gormDB)))
	doReg("GET", "/short-links", shortLinkCtrl.GetList)
	doReg("GET", "/short-links/list", shortLinkCtrl.GetList)
	doReg("GET", "/short-links/:id", shortLinkCtrl.GetByID)

	liveCodeCtrl := controller.NewLiveCodeController(service.NewLiveCodeService())
	doReg("GET", "/live-codes", liveCodeCtrl.GetList)

	ragProductCtrl := controller.NewRagProductController()
	// S011-01：/api/rag-product-configs 回的是租户 LLM/Embedding/Rerank 凭据面，
	// 与权威 knowledge 控制器同级配置面，必须 admin 档；此前用 doReg（登录即可读）
	// 且未脱敏，等于换个 URL 就掉两级守卫。
	doRegAdmin("GET", "/rag-product-configs", ragProductCtrl.List)
	doRegAdmin("GET", "/rag-product-configs/list", ragProductCtrl.List)
	doRegAdmin("GET", "/rag-product-configs/stats", ragProductCtrl.Stats)
	doRegAdmin("GET", "/rag-product-configs/:id", ragProductCtrl.Get)

	aiContentCtrl := contentctrl.NewAIContentController(
		contentService.NewAIContentService(contentService.AIContentDeps{
			RecordRepo:   contentrepo.NewAIGenerationRecordRepository(gormDB),
			TemplateRepo: contentrepo.NewPromptTemplateRepository(gormDB),
		}),
		contentService.NewPromptTemplateService(contentService.PromptTemplateDeps{
			TemplateRepo: contentrepo.NewPromptTemplateRepository(gormDB),
		}),
	)
	doReg("GET", "/ai-content/list", aiContentCtrl.GetGenerationHistory)
	doReg("GET", "/ai-content/history", aiContentCtrl.GetGenerationHistory)
	doReg("GET", "/ai-content/templates", aiContentCtrl.GetTemplates)
	doReg("GET", "/ai-content/templates/:id", aiContentCtrl.GetTemplateByID)
	doReg("GET", "/ai-content/:id", aiContentCtrl.GetRecordByID)
	doReg("POST", "/ai-content/:id/favorite", aiContentCtrl.FavoriteRecord)
	doReg("POST", "/ai-content/:id/rate", aiContentCtrl.RateRecord)

	templateCtrl := contentctrl.NewTemplateMarketController(contentService.NewTemplateMarketService(contentService.TemplateMarketDeps{
		TemplateRepo: contentrepo.NewMarketTemplateRepository(gormDB),
		DownloadRepo: contentrepo.NewMarketTemplateDownloadRepository(gormDB),
	}))
	doReg("GET", "/market-templates", templateCtrl.GetTemplateList)
	doReg("GET", "/market-templates/list", templateCtrl.GetTemplateList)
	doReg("GET", "/market-templates/official", templateCtrl.GetOfficialTemplates)
	doReg("GET", "/market-templates/search", templateCtrl.SearchTemplates)
	doReg("GET", "/market-templates/my-downloads", templateCtrl.GetMyDownloads)
	doReg("GET", "/market-templates/:id", templateCtrl.GetTemplateByID)
	doReg("POST", "/market-templates", templateCtrl.CreateTemplate)
	doReg("POST", "/market-templates/:id/download", templateCtrl.DownloadTemplate)
	doReg("POST", "/market-templates/:id/rate", templateCtrl.RateTemplate)

	dashCtrl := opsctrl.NewDashboardScreenController()
	doReg("GET", "/dashboard-screens", dashCtrl.GetScreenList)
	doReg("GET", "/dashboard-screens/list", dashCtrl.GetScreenList)
	doReg("GET", "/dashboard-screens/:id", dashCtrl.GetScreenByID)
	doReg("GET", "/dashboard-screens/:id/data", dashCtrl.GetDashboardData)
	doReg("GET", "/dashboard-screens/:id/activities", dashCtrl.GetRealtimeActivities)
	doReg("GET", "/dashboards/list", dashCtrl.GetScreenList)
	doReg("GET", "/dashboards/:id/data", dashCtrl.GetDashboardData)
	doReg("GET", "/dashboard-screen/list", dashCtrl.GetScreenList)
	doReg("GET", "/dashboard-screen", dashCtrl.GetScreenList)

	funnelCtrl := opsctrl.NewConversionFunnelController()
	doReg("GET", "/conversion-funnels", funnelCtrl.GetFunnel)
	doReg("GET", "/conversion-funnels/list", funnelCtrl.GetFunnel)
	doReg("GET", "/conversion-funnels/stage", funnelCtrl.GetStageDetails)
	doReg("GET", "/conversion-funnel", funnelCtrl.GetFunnel)
	doReg("GET", "/conversion-funnel/list", funnelCtrl.GetFunnel)
	doReg("GET", "/conversion-funnel/stage", funnelCtrl.GetStageDetails)

	// T-P8-05 LTC 三率（LTC-29/AC4）：与 funnel/screen 同一族，只挂别名。
	// manage 端与 C 端走同一 /api 基址（本文件所有 doReg 皆如此，无 /manage 双挂）。
	ltcRatesCtrl := opsctrl.NewLtcRatesController()
	doReg("GET", "/ltc-rates", ltcRatesCtrl.GetLtcRates)

	aiProdCtrl := opsctrl.NewAIProductivityController()
	doReg("GET", "/ai-productivity/overview", aiProdCtrl.GetReport)
	doReg("GET", "/ai-productivity/trend", aiProdCtrl.GetDailyTrend)

	journeyCtrl := controller.NewCustomerJourneyController()
	doReg("GET", "/customer-journey/dashboard", journeyCtrl.GetOverview)

	sysCfgCtrl := controller.NewSystemConfigController()
	doReg("GET", "/system/configs", sysCfgCtrl.GetConfig)
	doReg("GET", "/system/configs/list", sysCfgCtrl.GetConfig)
	doReg("GET", "/system/configs/:key", sysCfgCtrl.GetConfig)

	obsCtrl := controller.NewObsConfigController()
	doReg("GET", "/obs-configs", obsCtrl.GetConfigList)
	doReg("GET", "/obs-configs/list", obsCtrl.GetConfigList)
	doReg("GET", "/obs-configs/default", obsCtrl.GetDefaultConfig)
	doReg("GET", "/obs-configs/:id", obsCtrl.GetConfig)

	materialCtrl := contentctrl.NewMaterialController(contentService.NewMaterialService(contentService.MaterialDeps{
		CategoryRepo: contentrepo.NewMaterialCategoryRepository(gormDB),
		MaterialRepo: contentrepo.NewMaterialRepository(gormDB),
		ObsService:   contentService.NewObsConfigServiceAdapter(repository.NewObsConfigRepositoryWithDB(gormDB)),
	}))
	doReg("GET", "/material-library/list", materialCtrl.GetMaterialList)
	doReg("GET", "/material-library", materialCtrl.GetMaterialList)
	doReg("GET", "/material-library/categories", materialCtrl.GetMaterialCategories)
	doReg("GET", "/material-library/stats", materialCtrl.GetMaterialStats)
	doReg("POST", "/material-library", materialCtrl.UploadMaterial)

	sysMonCtrl := controller.NewSystemMonitorController()
	doReg("GET", "/system-monitor/metrics", sysMonCtrl.GetMetrics)
	doReg("GET", "/system-monitor/health", sysMonCtrl.GetHealth)

	csatCtrl := controller.NewCSATController()
	doReg("GET", "/csat/stats", csatCtrl.Stats)
	doReg("GET", "/csat/template", csatCtrl.GetTemplate)

	doRegAdmin("PUT", "/csat/template", csatCtrl.SaveTemplate)
	doReg("GET", "/csat/trend", csatCtrl.Trend)
	doReg("GET", "/csat/negative", csatCtrl.Negative)
	doReg("POST", "/customer-sessions/:id/csat", csatCtrl.Submit)
	doReg("POST", "/customer-sessions/:id/csat/trigger", csatCtrl.Trigger)

	csPlusCtrl := controller.NewCustomerServicePlusController()
	doReg("GET", "/user-segments", csPlusCtrl.ListSegments)

	doReg("GET", "/office-hours", csPlusCtrl.GetOfficeHours)
	doReg("PUT", "/office-hours", csPlusCtrl.SaveOfficeHours)
	doReg("PUT", "/customer-sessions/:id/priority", csPlusCtrl.SetSessionPriority)
	doReg("POST", "/customer-sessions/:id/snooze", csPlusCtrl.SnoozeSession)
	doReg("DELETE", "/customer-sessions/:id/snooze", csPlusCtrl.UnsnoozeSession)

	macroCtrl := controller.NewMacroController()
	doRegAdmin("GET", "/macros", macroCtrl.List)
	doRegAdmin("POST", "/macros", macroCtrl.Create)
	doRegAdmin("DELETE", "/macros/:id", macroCtrl.Delete)

	growthCtrl := controller.NewGrowthController()
	doRegAdmin("GET", "/webhook-subscriptions", growthCtrl.ListWebhookSubs)
	doRegAdmin("POST", "/webhook-subscriptions", growthCtrl.CreateWebhookSub)
	doRegAdmin("DELETE", "/webhook-subscriptions/:id", growthCtrl.DeleteWebhookSub)
	doRegAdmin("GET", "/webhook-subscriptions/deliveries", growthCtrl.ListWebhookDeliveries)
	doRegAdmin("POST", "/webhook-subscriptions/deliveries/replay", growthCtrl.ReplayWebhookDeliveries)
	doReg("PUT", "/customers/:id/custom-attributes", growthCtrl.SetCustomAttributes)
	doReg("GET", "/saved-views", growthCtrl.ListSavedViews)
	doRegAdmin("POST", "/report-subscriptions", growthCtrl.CreateReportSub)
	doReg("GET", "/report-subscriptions", growthCtrl.ListReportSubs)
	doRegAdmin("DELETE", "/report-subscriptions/:id", growthCtrl.DeleteReportSub)
	doRegAdmin("POST", "/report-subscriptions/send-now", growthCtrl.SendReportsNow)
	doReg("GET", "/customer-sessions/:id/transcript", growthCtrl.Transcript)
	doReg("GET", "/analytics/ai-performance", growthCtrl.AIPerformance)

	sessionAIRepo := repository.NewSessionAIRepo(gormDB)
	sessionAISvc := service.NewSessionAIService(sessionAIRepo)
	sessionAICtrl := controller.NewSessionAIController(sessionAISvc)
	doReg("POST", "/customer-sessions/:id/ai-summary", sessionAICtrl.Generate)

	doReg("GET", "/customer-sessions/:id/ai-summary", sessionAICtrl.Get)
	doReg("POST", "/user-segments", csPlusCtrl.CreateSegment)
	doReg("POST", "/customer-sessions/:id/edit-lock", csPlusCtrl.AcquireEditLock)
	doReg("DELETE", "/customer-sessions/:id/edit-lock", csPlusCtrl.ReleaseEditLock)
	doReg("GET", "/customer-sessions/:id/edit-lock", csPlusCtrl.GetEditLock)
	doReg("POST", "/customer-sessions/:id/internal-notes", csPlusCtrl.AddInternalNote)
	doReg("GET", "/customer-sessions/:id/internal-notes", csPlusCtrl.ListInternalNotes)
	doReg("POST", "/customer-sessions/:id/apply-tag-rule", csPlusCtrl.ApplyTagRule)
	doReg("GET", "/session-tag/rules", csPlusCtrl.ListTagRules)
	doReg("POST", "/session-tag/rules", csPlusCtrl.SaveTagRule)
	doReg("GET", "/customer-service/agent-status-board", csPlusCtrl.GetAgentStatusBoard)
	doReg("GET", "/quick-reply/folders", csPlusCtrl.ListQuickReplyFolders)
	doReg("POST", "/quick-reply/folders", csPlusCtrl.CreateQuickReplyFolder)
	doReg("POST", "/quick-reply/folders/:id/reorder", csPlusCtrl.ReorderQuickReplyFolder)
	doReg("DELETE", "/quick-reply/folders/:id", csPlusCtrl.DeleteQuickReplyFolder)

	doReg("GET", "/customer-service/ai-suggestions", aiSuggestionCtrl.GetSuggestions)

	notifCtrlAlias := controller.NewNotificationController(service.NewNotificationService())
	doReg("POST", "/mentions/:id/read", notifCtrlAlias.MarkRead)
	doReg("GET", "/mentions/mine", notifCtrlAlias.List)
	// doReg("GET", "/system/menus", systemInfoCtrl.SystemMenus)
	//
	// 这条别名原指 SystemInfoController.SystemMenus，而那个方法的注释自陈
	// 「当前开源版无动态菜单配置，返回空数组供前端做初始渲染占位」。
	// 菜单 RBAC 上线后该前提已经不成立，真正实现注册在 menu_routes.go 的
	// AdminGetAllMenus（同一路径 /api/system/menus）。两者并存有两重后果：
	// 一是后注册的重复注册直接 panic，TestFrontendAliases_NoFailedRegistration 长期红；
	// 二是即便不冲突，前端 RoleList.vue 读的是 treeRes?.tree，
	// 而空数组没有 tree 字段，菜单分配对话框里一个节点都渲染不出来——
	// 也就是 RBAC 特性看起来接上了，管理员却无法给任何角色分配菜单。
	// 因此这里删除的是被取代的占位桩，不是新实现的替代品。

	domainDB := gormDB
	domainPoolRepo := repository.NewDomainPoolRepository(domainDB)
	domainCtrl := controller.NewDomainPoolController(
		service.NewDomainPoolService(repository.NewDomainPoolRepository(domainDB), repository.NewDomainBlacklistRepository(domainDB)),
		service.NewDomainHealthService(domainDB, domainPoolRepo),
	)
	doReg("GET", "/domain-pool", domainCtrl.List)
	doReg("GET", "/domain-pool/list", domainCtrl.List)
	doReg("GET", "/domain-pool/:id", domainCtrl.GetByID)

	doRegAdmin("POST", "/domain-pool", domainCtrl.Create)
	doRegAdmin("PUT", "/domain-pool/:id", domainCtrl.Update)
	doRegAdmin("DELETE", "/domain-pool/:id", domainCtrl.Delete)

	doRegAdmin("POST", "/domain-pool/check-all", domainCtrl.CheckAllDomains)
	doReg("GET", "/domain-pool/health", domainCtrl.HealthCheckAll)
	doReg("GET", "/domain-pool/alerts", domainCtrl.ListAlerts)
	doRegAdmin("POST", "/domain-pool/alerts/:id/resolve", domainCtrl.ResolveAlert)
	doReg("GET", "/domain-pool/:id/blacklist", domainCtrl.CheckBlacklist)
	doRegAdmin("POST", "/domain-pool/:id/check", domainCtrl.CheckDomainByID)
	doRegAdmin("POST", "/domain-pool/:id/rotate", domainCtrl.RotateToBackup)
	doRegAdmin("POST", "/domain-pool/:id/suspend", domainCtrl.SuspendDomain)

	// 备份/恢复操作的是全局表 backups/restore_records，别名必须以平台运营方
	// 身份注册；老实现用 doRegAdmin（租户 admin）注册，等于让任意租户管理员
	// 列出、预览、恢复整实例的数据。
	setupBackupAliases(systemAdmin, gormDB)

	ragEvalCtrl := controller.NewRagEvalGapController()
	doReg("GET", "/rag/eval/latest", ragEvalCtrl.Latest)
	doReg("GET", "/rag/eval/runs", ragEvalCtrl.Runs)
	doReg("POST", "/rag/eval/run", ragEvalCtrl.Run)
	doReg("POST", "/rag/eval/upload", ragEvalCtrl.Upload)
	doReg("GET", "/rag/eval/diff", ragEvalCtrl.Diff)

	analyticsGapCtrl := controller.NewAnalyticsGapController()
	doReg("GET", "/analytics/cohort", analyticsGapCtrl.Cohort)
	doReg("GET", "/analytics/path", analyticsGapCtrl.Path)

	emailGapCtrl := controller.NewEmailGapController()
	doReg("GET", "/email/deliverability", emailGapCtrl.Deliverability)
	doReg("GET", "/email/bounces/breakdown", emailGapCtrl.BounceBreakdown)
	doReg("GET", "/email/domain-reputation", emailGapCtrl.DomainReputation)
	doRegAdmin("POST", "/email/domains/:id/suspend", emailGapCtrl.SuspendDomain)
	// 测试发信会以租户 SMTP 域发出任意 HTML：必须管理员，且 controller 侧还有
	// 收件人上限/退订检查/按操作者限流（见 EmailGapController.TestSend）。
	doRegAdmin("POST", "/email/test-send", emailGapCtrl.TestSend)
	doReg("GET", "/user-segments/rfm", emailGapCtrl.RFMMatrix)
	doReg("GET", "/user-segments/rfm/stats", emailGapCtrl.RFMMatrixStats)
	doRegAdmin("POST", "/message-hub/dlq/batch-retry", csPlusCtrl.DLQBatchRetry)
	doRegAdmin("GET", "/message-hub/dlq", csPlusCtrl.DLQList)
	doRegAdmin("POST", "/message-hub/dlq/:id/retry", csPlusCtrl.DLQRetryOne)
	doRegAdmin("DELETE", "/message-hub/dlq/:id", csPlusCtrl.DLQDrop)
	doReg("GET", "/knowledge/playground/presets", emailGapCtrl.PlaygroundPresets)
	// 文档发布/隐藏与状态变更改变匿名帮助中心可见面，属内容发布权限：
	// 这两个别名是 5 段路径，3/4 段的 /api/knowledge/documents* 能力行匹配不到，
	// 此前 doReg 让任意登录账号都能把内部文档公开（S034-05）。
	doRegAdmin("PATCH", "/knowledge/documents/:id/public-visibility", controller.NewHelpCenterController().SetVisibility)
	doRegAdmin("PATCH", "/knowledge/documents/:id/help-center-status", controller.NewHelpCenterController().SetStatus)
	doReg("GET", "/knowledge/help-center/top", controller.NewHelpCenterController().TopArticles)
	doReg("POST", "/knowledge/help-center/retrieval-test", controller.NewHelpCenterController().RetrievalTest)
	doRegAdmin("POST", "/clues/import/apply-suggestions", emailGapCtrl.ClueApplySuggestions)
	doRegAdmin("POST", "/clues/:id/merge", emailGapCtrl.ClueMerge)
	doRegAdmin("POST", "/clues/force-create", emailGapCtrl.ClueForceCreate)

	integrationCtrl := controller.NewIntegrationController()
	doReg("GET", "/integrations/list", integrationCtrl.GetAccountList)

	opLogCtrl := controller.NewOperationLogController()
	doRegAdmin("GET", "/operation-logs", opLogCtrl.GetList)
	doRegAdmin("GET", "/operation-logs/list", opLogCtrl.GetList)
	doRegAdmin("GET", "/operation-logs/:id", opLogCtrl.GetByID)
	doRegAdmin("GET", "/operation-logs/statistics", opLogCtrl.GetStatistics)
	doRegAdmin("GET", "/operation-logs/export", opLogCtrl.ExportLogs)
	doRegAdmin("POST", "/operation-logs/clean", opLogCtrl.CleanLogs)
	doRegAdmin("POST", "/operation-logs/:id/rollback", opLogCtrl.RollbackLog)

	churnCtrl := opsctrl.NewChurnPredictionController()
	doReg("GET", "/churn-prediction", churnCtrl.GetChurnPredictions)
	doReg("GET", "/churn-prediction/list", churnCtrl.GetChurnPredictions)
	doReg("GET", "/churn-prediction/users", churnCtrl.GetHighRiskUsers)
	doReg("GET", "/churn-prediction/warnings", churnCtrl.GetChurnWarnings)
	doReg("GET", "/churn-prediction/unhandled-warnings", churnCtrl.GetUnhandledWarnings)
	doReg("GET", "/churn-prediction/statistics", churnCtrl.GetChurnStatistics)
	doReg("GET", "/churn-prediction/risk-distribution", churnCtrl.GetRiskDistribution)
	doReg("GET", "/churn-prediction/model-config", churnCtrl.GetModelConfig)
	doRegAdmin("POST", "/churn-prediction/model-config", churnCtrl.SaveModelConfig)
}

// setupBackupAliases 注册备份/恢复的前端兼容别名。
//
// 独立成函数是为了让平台运营方档位测试可以直接挂载它，而不必启动整个
// 别名层（那需要真实 DB 且会注册数百条路由）。这些别名与
// setupBackupRoutes 指向同一批全局表，档位必须一致。
func setupBackupAliases(systemAdmin *gin.RouterGroup, gormDB *gorm.DB) {
	backupGapCtrl := controller.NewBackupGapController(newBackupService(gormDB), newRestoreService(gormDB))
	systemAdmin.GET("/backup/list", backupGapCtrl.List)
	systemAdmin.GET("/backup/stats", backupGapCtrl.Stats)
	// GET strategy（2026-11-10）：备份策略编辑并入「备份恢复」页后，页面需要
	// 回显当前策略——此前只有 PUT 能保存、读不到当前值，表单只能摆默认值。
	// GetStrategy 控制器方法本来就在（r44_gap_endpoints.go），补的是路由。
	systemAdmin.GET("/backup/strategy", backupGapCtrl.GetStrategy)
	systemAdmin.PUT("/backup/strategy", backupGapCtrl.SaveStrategy)
	systemAdmin.POST("/backup/create", backupGapCtrl.Create)
	systemAdmin.GET("/backup/:id/preview", backupGapCtrl.Preview)
	systemAdmin.POST("/backup/:id/restore", backupGapCtrl.Restore)
	systemAdmin.DELETE("/backup/:id", backupGapCtrl.Delete)
	systemAdmin.GET("/backups/stats", backupGapCtrl.Stats)
}
