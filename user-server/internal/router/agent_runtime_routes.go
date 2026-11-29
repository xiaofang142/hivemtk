package router

import (
	"context"

	"hivemtk-user/internal/aiagent/agent/lifecycle"
	"hivemtk-user/internal/app"
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"

	"github.com/gin-gonic/gin"
)

func setupInferenceRoutes(auth *gin.RouterGroup) {
	ctrl := controller.NewAgentInferenceController(app.GetInferenceOrchestrator, app.GetGlobalPermissionChecker)
	auth.POST("/agent/inference/run", ctrl.Run)
	auth.GET("/agent/inference/stats", ctrl.Stats)
}

func setupToolPermissionRoutes(auth *gin.RouterGroup) {
	ctrl := controller.NewAgentInferenceController(app.GetInferenceOrchestrator, app.GetGlobalPermissionChecker)
	// 读端点保持登录态可读；**写端点**改的是进程级授权策略（defaultAllow 与
	// 白名单表都没有租户维度），必须平台运营方守卫 —— 否则任意已登录租户用户
	// 都能 PUT default_allow=true 放宽所有租户的工具授权（S062 cross-module note，
	// 与 S034-04 资产审核后台同一处理）。off 模式该中间件恒放行，单机行为不变。
	op := auth.Group("", middleware.PlatformOperatorMiddleware())
	auth.GET("/tools/permission/default", ctrl.GetPermissionDefault)
	op.PUT("/tools/permission/default", ctrl.SetPermissionDefault)
	auth.GET("/tools/permission/global", ctrl.GetGlobalWhitelist)
	op.POST("/tools/permission/global", ctrl.AddGlobalWhitelist)
	auth.GET("/tools/permission/agents", ctrl.ListConfiguredAgents)
	auth.GET("/tools/permission/agents/:agent_id", ctrl.GetAgentWhitelist)
	op.POST("/tools/permission/agents/:agent_id", ctrl.SetAgentWhitelist)
	op.DELETE("/tools/permission/agents/:agent_id", ctrl.RemoveAgentWhitelist)
}

func setupAgentLifecycleRoutes(auth *gin.RouterGroup) {
	var run func(context.Context, uint, *lifecycle.LifecycleRequest) (*lifecycle.LifecycleResult, error)
	if rt := app.GetAgentLifecycleRuntime(); rt != nil {
		run = rt.Run
	}
	ctrl := controller.NewAgentLifecycleController(run)
	auth.POST("/agent/lifecycle/run", ctrl.Run)
}
