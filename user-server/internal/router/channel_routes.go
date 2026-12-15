package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func setupChannelRoutes(auth *gin.RouterGroup) {
	channelCtl := controller.NewChannelController(service.NewChannelMasterService())
	accountCtl := controller.NewChannelAccountController(service.NewChannelAccountService())
	identifyCtl := controller.NewChannelIdentifyCodeController(service.NewChannelIdentifyService())
	opsCtl := controller.NewChannelOperationsController()
	ctxCtl := controller.NewConversationContextController(service.NewConversationContextService())
	editionCtl := controller.ChannelEditionController{}

	auth.GET("/channels", channelCtl.List)
	auth.GET("/channels/options", channelCtl.Options)
	auth.GET("/channels/edition", editionCtl.Get)
	auth.PUT("/channels/edition", editionCtl.RejectWrite)
	auth.DELETE("/channels/edition", editionCtl.RejectWrite)
	auth.GET("/channels/catalog", opsCtl.Catalog)
	auth.PUT("/channels/:id/tenant-enabled", opsCtl.SetTenantEnabled)
	auth.GET("/channels/:id", channelCtl.Get)
	auth.POST("/channels", channelCtl.Create)
	auth.PUT("/channels/:id", channelCtl.Update)
	auth.DELETE("/channels/:id", channelCtl.Delete)

	auth.GET("/channel-accounts", accountCtl.List)
	auth.GET("/channel-accounts/options", accountCtl.Options)
	auth.GET("/channel-accounts/managed", opsCtl.ManagedList)
	grantAdmin := auth.Group("", middleware.AdminAuthMiddleware())
	grantAdmin.GET("/channel-accounts/authorization-options", opsCtl.AuthorizationAvailable)
	grantAdmin.GET("/channel-accounts/:id/authorizations", opsCtl.AuthorizationList)
	grantAdmin.POST("/channel-accounts/:id/authorizations", opsCtl.AuthorizationSave)
	grantAdmin.PUT("/channel-accounts/:id/authorizations/:account_id", opsCtl.AuthorizationSaveOne)
	grantAdmin.DELETE("/channel-accounts/:id/authorizations/:account_id", opsCtl.AuthorizationRevoke)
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
