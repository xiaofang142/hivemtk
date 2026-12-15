package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// setupChannelRoutes 渠道域路由映射（仅映射 + 依赖装配，无内联闭包）。
// 服务装配沿用 router.Setup 既有的构造注入口径，租户上下文由 auth 组的
// TenantMiddleware 提供，缺租户在 Controller 层 fail-closed。
func setupChannelRoutes(auth *gin.RouterGroup) {
	channelCtl := controller.NewChannelController(service.NewChannelMasterService())
	accountCtl := controller.NewChannelAccountController(service.NewChannelAccountService())
	identifyCtl := controller.NewChannelIdentifyCodeController(service.NewChannelIdentifyService())
	opsCtl := controller.NewChannelOperationsController()
	replyGroupGrantCtl := controller.NewReplyGroupGrantController(service.NewReplyAuthorizationServiceDefault())
	// T054：共享对话上下文只读口（两智能体交叉引用展示数据源）。
	ctxCtl := controller.NewConversationContextController(service.NewConversationContextService())
	editionCtl := controller.NewChannelEditionController(service.GlobalTenantEdition())

	// 渠道主数据
	auth.GET("/channels", channelCtl.List)
	auth.GET("/channels/options", channelCtl.Options)
	auth.GET("/channels/edition", editionCtl.Get)
	auth.PUT("/channels/edition", middleware.RequireAdminMiddleware(), editionCtl.Set)
	// DELETE 清除本地设置，版本类型回落平台心跳/环境变量（仅管理员）。
	auth.DELETE("/channels/edition", middleware.RequireAdminMiddleware(), editionCtl.Reset)
	// 统一目录：一次返回已启用渠道 + 渠道下已启用账号。
	auth.GET("/channels/catalog", opsCtl.Catalog)
	auth.PUT("/channels/:id/tenant-enabled", opsCtl.SetTenantEnabled)
	auth.GET("/channels/:id", channelCtl.Get)
	auth.POST("/channels", channelCtl.Create)
	auth.PUT("/channels/:id", channelCtl.Update)
	auth.DELETE("/channels/:id", channelCtl.Delete)

	// 渠道账号（列表/下拉统一走 ListOptions）
	auth.GET("/channel-accounts", accountCtl.List)
	auth.GET("/channel-accounts/options", accountCtl.Options)
	// 管理面：含停用账号的分页列表/详情/编辑/启停。
	auth.GET("/channel-accounts/managed", opsCtl.ManagedList)
	auth.GET("/channel-accounts/authorization-options", opsCtl.AuthorizationAvailable)
	auth.GET("/channel-accounts/:id/authorizations", opsCtl.AuthorizationList)
	auth.POST("/channel-accounts/:id/authorizations", opsCtl.AuthorizationSave)
	auth.DELETE("/channel-accounts/:id/authorizations/:account_id", opsCtl.AuthorizationRevoke)
	auth.GET("/channel-accounts/:id/reply-group-grants", middleware.RequireAdminMiddleware(), replyGroupGrantCtl.List)
	auth.POST("/channel-accounts/:id/reply-group-grants", middleware.RequireAdminMiddleware(), replyGroupGrantCtl.Create)
	auth.DELETE("/channel-accounts/:id/reply-group-grants/:grant_id", middleware.RequireAdminMiddleware(), replyGroupGrantCtl.Revoke)
	auth.GET("/channel-accounts/:id", accountCtl.Get)
	auth.PUT("/channel-accounts/:id/managed", opsCtl.ManagedUpdate)
	auth.PUT("/channel-accounts/:id/status", opsCtl.ManagedSetStatus)
	auth.POST("/channel-accounts", accountCtl.Create)
	auth.PUT("/channel-accounts/:id", accountCtl.Update)
	auth.DELETE("/channel-accounts/:id", accountCtl.Delete)

	// 共享对话上下文 / 交叉引用（T054 前端展示）
	auth.GET("/conversation-context", ctxCtl.Get)

	// 识别码：权威是账号级 identify_code；列表/重置均以账号为单位。
	// GET /:channel_id 保留供历史渠道码只读兼容；渠道级 rotate 入口已移除。
	auth.GET("/identify-codes", identifyCtl.List)
	// 渠道级查询端点已删除：识别码是一账号一码，不存在「一个渠道一个码」。
	// 查某个渠道下各账号的码请看 GET /identify-codes（列表已按账号展开）。
	auth.POST("/identify-codes/:channel_id/rotate-for-account", identifyCtl.RotateForAccount)
}
