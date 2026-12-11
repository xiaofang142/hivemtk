package router

import (
	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	"hivemtk-user/internal/app"
	"hivemtk-user/internal/config"
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/platform"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupAssetBundleRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	assetBundleRepo := repository.NewAssetBundleRepository(gormDB)
	versionLogRepo := repository.NewAssetBundleVersionLogRepository(gormDB)
	assetBundleSvc := service.NewAssetBundleService(assetBundleRepo, versionLogRepo)
	// S5 读侧：装配 AssetBundleLoader（weave + history），search 可选（nil → 无 RAG），
	// 注入推理编排器，使 chat_history 缓存可被读取（FetchHistory）。
	if orch := app.GetInferenceOrchestrator(); orch != nil {
		weave := service.NewAssetBundleWeavePortAdapter(assetBundleSvc)
		history := agent_runtime.NewChatHistoryRedisAdapter(config.GetAppConfig().Inference.Reply.ReplyHistoryMessages())
		loader := agent_runtime.NewAssetBundleLoader(weave, history, nil, agent_runtime.LoaderDefaults{})
		orch.SetAssetLoader(loader)
	}
	localAssetRepo := repository.NewLocalAssetRepository(gormDB)
	localAssetDataRepo := repository.NewLocalAssetDataRepository(gormDB)
	localAssetSyncLogRepo := repository.NewLocalAssetSyncLogRepository(gormDB)
	localAssetSvc := service.NewLocalAssetService(localAssetRepo, localAssetDataRepo, localAssetSyncLogRepo, platform.NewPlatformAPIClient())
	assetBundleSvc.SetLocalLoader(localAssetSvc)
	service.SetAssetBundleResolver(assetBundleSvc)
	// 绑定校验：智能体绑 asset_bundle_id 前必须确认包存在且可用（发布/已购）
	service.SetAssetBundleBindValidator(assetBundleSvc.ValidateBundleForBind)
	ctrl := controller.NewAssetBundleController(assetBundleSvc)

	for _, g := range []*gin.RouterGroup{
		auth.Group("/v1"),
		auth,
	} {
		ctrl.Register(g)
	}
	// T5 资产市场商店化：商户侧 listing/评分/举报 + 平台审核后台
	storeSvc := service.NewAssetStoreService()
	storeCtrl := controller.NewAssetStoreController(storeSvc)
	storeCtrl.RegisterMerchantRoutes(auth.Group("/v1/asset-store"))
	// 审核后台是**平台级**后台（跨租户过审/驳回/下架/举报/月账），必须平台运营方守卫。
	// 此前挂的是 AdminAuthMiddleware —— SaaS 模式下 role=="admin" 同时表示租户管理员，
	// 任意租户 admin 都能打开审核队列（S034-04）。off 模式 PlatformOperatorMiddleware
	// 恒放行，单机行为不变。
	storeCtrl.RegisterAdminRoutes(auth.Group("/v1/asset-admin", middleware.PlatformOperatorMiddleware()))
}

func setupAssetMarketRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	gdb := gormDB
	ar := repository.NewLocalAssetRepository(gdb)
	dr := repository.NewLocalAssetDataRepository(gdb)
	sr := repository.NewLocalAssetSyncLogRepository(gdb)
	pc := platform.NewPlatformAPIClient()
	h := controller.NewAssetMarketController(
		service.NewLocalAssetService(ar, dr, sr, pc),
		service.NewAssetMarketService(pc),
		service.NewAIAgentServiceWithRepo(repository.NewAIAgentRepositoryWithDB(gdb)),
	)

	groups := []*gin.RouterGroup{
		auth.Group("/v1/asset-market"),
	}
	for _, market := range groups {
		market.GET("/list", h.ListMarket)
		market.GET("/detail/:asset_id", h.MarketDetail)
		market.POST("/purchase", h.Purchase)
		market.POST("/sync", h.Sync)
		market.POST("/report-usage", h.ReportUsage)
		market.GET("/my-purchases", h.MyPurchases)
		market.GET("/credits", h.Credits)
		market.POST("/bind", h.BindToAgent)
	}

	localGroups := []*gin.RouterGroup{
		auth.Group("/v1/local-assets"),
	}
	for _, local := range localGroups {
		local.GET("", h.ListLocal)
		local.GET("/sync-log", h.SyncLog)
		local.GET("/:id", h.GetLocal)
		local.POST("", h.CreateLocal)
		local.PUT("/:id", h.UpdateLocal)
		local.DELETE("/:id", h.DeleteLocal)
		local.PUT("/:id/toggle-active", h.ToggleActive)
	}
}
