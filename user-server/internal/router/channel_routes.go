package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func setupChannelRoutes(auth *gin.RouterGroup) {
	channelCtl := controller.NewChannelCompatController(service.NewChannelGroupService())
	groupCtl := controller.NewChannelGroupController(service.NewChannelGroupService())
	accountCtl := controller.NewChannelAccountController(service.NewChannelAccountService())
	identifyCtl := controller.NewChannelIdentifyCodeController(service.NewChannelIdentifyService())
	opsCtl := controller.NewChannelOperationsController()
	replyGroupGrantCtl := controller.NewReplyGroupGrantController(service.NewReplyAuthorizationServiceDefault())
	// T054：共享对话上下文只读口（两智能体交叉引用展示数据源）。
	ctxCtl := controller.NewConversationContextController(service.NewConversationContextService())
	editionCtl := controller.ChannelEditionController{}
	scopeAdminCtl := controller.NewSupplyChainScopeAdminController(service.NewSupplyChainScopeAdminService(
		repository.NewSupplyChainScopeAdminRepository(), repository.NewChannelAccountRepository(),
	))

	auth.GET("/channels", channelCtl.List)
	auth.GET("/channels/options", channelCtl.Options)
	auth.GET("/channel-groups", groupCtl.List)
	auth.GET("/channel-groups/options", groupCtl.Options)
	auth.GET("/channel-groups/:group_code", groupCtl.Get)
	auth.GET("/channels/edition", editionCtl.Get)
	auth.PUT("/channels/edition", editionCtl.RejectWrite)
	auth.DELETE("/channels/edition", editionCtl.RejectWrite)
	auth.GET("/channels/catalog", opsCtl.Catalog)
	auth.GET("/channels/:id", channelCtl.Get)
	auth.POST("/channels", channelCtl.LegacyWrite)
	auth.PUT("/channels/:id", channelCtl.LegacyWrite)
	auth.DELETE("/channels/:id", channelCtl.LegacyWrite)

	auth.GET("/channel-accounts", accountCtl.List)
	auth.GET("/channel-accounts/options", accountCtl.Options)
	auth.GET("/channel-accounts/managed", opsCtl.ManagedList)
	grantAdmin := auth.Group("", middleware.AdminAuthMiddleware())
	grantAdmin.POST("/channel-groups", groupCtl.Create)
	grantAdmin.PUT("/channel-groups", groupCtl.Update)
	grantAdmin.PUT("/channel-groups/:group_code", groupCtl.Update)
	grantAdmin.DELETE("/channel-groups/:group_code", groupCtl.Delete)
	grantAdmin.PUT("/channel-groups/:group_code/tenant-enabled", groupCtl.SetTenantEnabled)
	grantAdmin.PUT("/channels/:id/tenant-enabled", opsCtl.SetTenantEnabled)
	grantAdmin.GET("/channel-accounts/authorization-options", opsCtl.AuthorizationAvailable)
	grantAdmin.GET("/channel-accounts/:id/authorizations", opsCtl.AuthorizationList)
	grantAdmin.POST("/channel-accounts/:id/authorizations", opsCtl.AuthorizationSave)
	grantAdmin.PUT("/channel-accounts/:id/authorizations/:account_id", opsCtl.AuthorizationSaveOne)
	grantAdmin.DELETE("/channel-accounts/:id/authorizations/:account_id", opsCtl.AuthorizationRevoke)
	grantAdmin.GET("/supply-chain/match-scopes", scopeAdminCtl.List)
	grantAdmin.POST("/supply-chain/match-scopes", scopeAdminCtl.Grant)
	grantAdmin.DELETE("/supply-chain/match-scopes/:id", scopeAdminCtl.Revoke)
	auth.GET("/channel-accounts/:id/reply-group-grants", middleware.RequireAdminMiddleware(), replyGroupGrantCtl.List)
	auth.POST("/channel-accounts/:id/reply-group-grants", middleware.RequireAdminMiddleware(), replyGroupGrantCtl.Create)
	auth.DELETE("/channel-accounts/:id/reply-group-grants/:grant_id", middleware.RequireAdminMiddleware(), replyGroupGrantCtl.Revoke)
	auth.GET("/channel-accounts/:id", accountCtl.Get)
	auth.PUT("/channel-accounts/:id/managed", opsCtl.ManagedUpdate)
	auth.PUT("/channel-accounts/:id/status", opsCtl.ManagedSetStatus)
	auth.POST("/channel-accounts", accountCtl.Create)
	auth.PUT("/channel-accounts/:id", accountCtl.Update)
	auth.DELETE("/channel-accounts/:id", accountCtl.Delete)

	auth.GET("/conversation-context", ctxCtl.Get)

	auth.GET("/identify-codes", identifyCtl.List)
	auth.POST("/identify-codes/:channel_id/rotate-for-account", identifyCtl.RotateForAccount)
}
