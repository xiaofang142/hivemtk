package app

import (
	"context"
	"os"

	"hivemtk-user/internal/aiagent/agent/tooluse"
	knowledgesvc "hivemtk-user/internal/aiagent/knowledge/service"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/bridge"
	contentrepo "hivemtk-user/internal/content/repository"
	contentservice "hivemtk-user/internal/content/service"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
	"hivemtk-user/internal/service/reflux"
	"hivemtk-user/internal/service/translation"

	"gorm.io/gorm"
)

func BuildSalesEngine(gormDB *gorm.DB) *service.SalesEngine {
	dispatcher := llm.GetGlobalDispatcher()

	memorySvc := service.NewDialogueMemoryService(dispatcher)

	intentSvc := service.GetIntentRecognizer()
	if intentSvc == nil {
		intentSvc = service.NewIntentRecognizer(dispatcher, nil)
	}

	sopSvc := service.NewSOPService(dispatcher)

	ragSearcher := knowledgesvc.NewRagSearcher()

	scriptLookup := service.NewScriptLookupAdapter(contentservice.NewScriptTemplateService(contentservice.ScriptTemplateDeps{
		TemplateRepo: contentrepo.NewScriptTemplateRepository(gormDB),
		CategoryRepo: contentrepo.NewScriptCategoryRepository(gormDB),
	}))
	customerLookup := service.NewCustomerLookupAdapter(repository.NewCustomerRepository())

	engine := service.NewSalesEngine(
		dispatcher,
		intentSvc,
		memorySvc,
		sopSvc,
		ragSearcher,
		scriptLookup,
		customerLookup,
	)

	engine.SetFeedbackLearner(context.Background(), service.NewFeedbackLearner(repository.NewFeedbackRecordRepository(gormDB)))
	engine.SetModelDispatchOutcomeService(service.NewModelDispatchOutcomeService(repository.NewModelDispatchOutcomeRepositoryWithDB(gormDB)))

	faqSvc := service.NewFAQService()
	engine.SetFAQService(faqSvc)
	logger.Info("[agent] ✅ SalesEngine 已注入 FAQ 快速通道（命中标准答案直答）")

	confidenceAgg := service.GetConfidenceAggregator()
	if confidenceAgg == nil {
		confidenceAgg = service.InitConfidenceAggregator(repository.NewThresholdPolicyRepositoryWithDB(gormDB), repository.NewConfidenceSignalRepositoryWithDB(gormDB), repository.NewConfidenceCalibrationRepositoryWithDB(gormDB), service.NewLocalConfidenceEmbedder())
	}

	engine.SetConfidenceAggregator(context.Background(), confidenceAgg)

	confidenceAgg.StartConformalBackground(context.Background())

	llm.SetFanoutVoteEnabledGetter(func() bool {
		return service.GlobalConfigParam().GetBool(context.Background(), "agent_llm", "fanout_vote_enabled", false)
	})

	humanizeSvc := service.GetHumanizeEvalService()
	if humanizeSvc == nil {
		humanizeSvc = service.InitHumanizeEvalService(dispatcher)
	}
	engine.SetHumanizeEvaluator(context.Background(), humanizeSvc)
	service.SetHumanizeRegenerateDispatcher(dispatcher)

	toolExec := tooluse.GetGlobalExecutor()
	if toolExec != nil {
		engine.SetToolExecutor(context.Background(), NewToolExecutorAdapter(toolExec))
		logger.Info("[agent] ✅ SalesEngine 已注入 ToolExecutor（Agent Loop 已启用）")

		if chainSvc := GetIntentToolChainService(); chainSvc != nil {
			engine.SetIntentChainLookup(chainSvc)
			logger.Info("[agent] ✅ SalesEngine 已注入意图→工具调用流绑定层（TB-03）")
		}

		engine.SetIntentRouteDailyRepository(repository.NewIntentRouteDailyRepositoryWithDB(gormDB))
		logger.Info("[agent] ✅ SalesEngine 已注入路由观测聚合仓储（TB-11）")
	} else {
		logger.Warn("[agent] SalesEngine 未注入 ToolExecutor（globalExecutor 未初始化，走原 9 步流水线）")
	}

	if pc := GetGlobalPermissionChecker(); pc != nil {
		engine.SetPermissionChecker(pc)
		logger.Info("[agent] ✅ SalesEngine 已注入工具权限检查器（按 Agent 白名单执行期放行）")
	}

	glossarySvc := translation.NewGlossaryService(repository.NewGlossaryRepositoryWithDB(db.GetDB()), nil)
	engine.SetGlossaryRenderer(glossarySvc)
	engine.SetOutputCalibrator(glossarySvc)
	logger.Info("[agent] ✅ SalesEngine 已注入回复语言链路（术语表 + 后置校准）")

	return engine
}

func BuildSmartOrchestrator(engine *service.SalesEngine, kbRepo *repository.KnowledgeBaseRepository, gormDB *gorm.DB) *service.SmartCSOrchestrator {
	cfg := service.DefaultOrchestratorConfig()
	cfg.ConfidenceThreshold = 0.5
	o := service.NewSmartCSOrchestrator(engine, cfg, kbRepo)
	o.SetSuggestionRepo(repository.NewAISuggestionRepositoryWithDB(gormDB))
	o.SetIdentityService(service.NewCustomerIdentityService())

	o.SetContextBuilder(service.NewConversationContextBuilder(
		service.NewMessageHistoryReader(
			repository.NewMessageHubRepositoryWithDB(gormDB),
			repository.NewSessionMessageRepositoryWithDB(gormDB),
		),
	))
	o.SetConversationDispositionService(service.NewConversationDispositionService(
		repository.NewConversationDispositionRepositoryWithDB(gormDB),
	))
	if gormDB != nil {
		o.SetContextFactProvider(service.NewAgentContextFactsProvider(
			service.NewCustomerLookupAdapter(repository.NewCustomerRepository()),
			repository.NewDialogueMemoryRepositoryWithDB(gormDB),
			repository.NewConversationContextRepositoryWithDB(gormDB),
			repository.NewLeadMiningJudgementRepositoryWithDB(gormDB),
		))
		logger.Info("[agent] ✅ 统一上下文事实 provider 已注入（客户/线索/共享备注/摘要/群成员）")
	}

	o.SetConfidenceAggregator(engine.ConfidenceAggregator())

	if gormDB != nil {
		refluxEnabled := os.Getenv("REFLUX_ENABLED") == "true"
		refluxRepo := repository.NewRefluxRepository(gormDB)
		collector := reflux.NewCollector(refluxRepo, 512, refluxEnabled)
		collector.SetClusterer(reflux.NewClusterer(refluxRepo))
		o.SetRefluxCollector(collector)

		dncRepo := repository.NewCustomerDoNotContactRepository(gormDB)
		dncSvc := service.NewDoNotContactService(dncRepo)
		o.SetDNCChecker(dncSvc)
	}

	attachOrderDraftProducer(o, currentOrderDraftRuntime())

	attachHumanTaskProducer(o)

	attachBadCaseMarker(o)

	attachFAQAnswerCache(o, gormDB)
	return o
}

func RegisterAgentReachTools(gormDB *gorm.DB) {
	adapter := bridge.NewBridgeReachAdapter(NewIntegrationReachAdapterFromDB(gormDB), GetBridgeIngressSvc())
	deps := NewReachToolDepsWithAdapter(gormDB, adapter)

	if err := tooluse.RegisterReachTools(tooluse.GetGlobalRegistry(), deps); err != nil {
		logger.Errorf("[agent] 注册触达工具失败（reach.web.send 等将不可用）：%v", err)
		return
	}
	logger.Info("[agent] ✅ 触达工具（含 reach.web.send 网页客服）已真实接入全局注册中心")
}
