package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/service"
	cardsvc "hivemtk-user/internal/service/cards"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"hivemtk-user/internal/repository"
)

func setupTelegramRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	telegramAccountCtrl := controller.NewTelegramAccountController(
		service.NewTelegramService(repository.NewTelegramAccountRepositoryWithDB(gormDB)),
	)
	admin := auth.Group("", middleware.AdminAuthMiddleware())
	telegramAccountCtrl.RegisterRoutes(admin)
	gateCtrl := controller.NewTelegramGateController(service.NewTelegramGateService())
	gateCtrl.RegisterRoutes(admin)
}

func setupFeishuRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	feishuCtrl := controller.NewFeishuAccountController(
		service.NewFeishuService(repository.NewFeishuAccountRepositoryWithDB(gormDB)),
		service.NewFeishuIntegrationService(
			repository.NewFeishuAccountRepositoryWithDB(gormDB),
			repository.NewFeishuMessageRepositoryWithDB(gormDB),
		),
	)
	admin := auth.Group("", middleware.AdminAuthMiddleware())
	feishuCtrl.RegisterRoutes(admin)
}

func setupWhatsAppCloudRoutes(auth *gin.RouterGroup, whatsappCloudSvc *service.WhatsAppCloudService, gormDB *gorm.DB) {
	waCtrl := controller.NewWhatsAppCloudAccountController(whatsappCloudSvc,
		service.NewWhatsAppCloudIntegrationService(repository.NewWhatsAppCloudAccountRepositoryWithDB(gormDB)))
	admin := auth.Group("", middleware.AdminAuthMiddleware())
	waCtrl.RegisterRoutes(admin)
}

func setupDingTalkAppRoutes(auth *gin.RouterGroup, dingtalkAppSvc *service.DingTalkAppService) {
	dtCtrl := controller.NewDingTalkAppAccountController(dingtalkAppSvc)
	admin := auth.Group("", middleware.AdminAuthMiddleware())
	dtCtrl.RegisterRoutes(admin)
}

func setupWechatRoutes(auth *gin.RouterGroup, gormDB *gorm.DB, ingressSvc *service.InboxIngressService) {
	wechatCtrl := controller.NewWechatController(service.NewWechatService())
	if ingressSvc != nil {
		wechatCtrl.SetIngressSvc(ingressSvc)
	}
	admin := auth.Group("", middleware.AdminAuthMiddleware())
	wechatCtrl.RegisterRoutes(admin)
}

func setupWechatWebhookRoutes(r *gin.RouterGroup, gormDB *gorm.DB, ingressSvc *service.InboxIngressService) {
	wechatCtrl := controller.NewWechatController(service.NewWechatService())
	if ingressSvc != nil {
		wechatCtrl.SetIngressSvc(ingressSvc)
	}
	wechatCtrl.RegisterWebhookRoutes(r)
}

func setupTiktokRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	tiktokCardCtrl := controller.NewTikTokCardController(
		cardsvc.NewTikTokCardService(),
	)
	tiktokCardCtrl.RegisterRoutes(auth)
}

func setupQQRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	qqAccountCtrl := controller.NewQQAccountController(service.NewQQService())
	admin := auth.Group("", middleware.AdminAuthMiddleware())
	qqAccountCtrl.RegisterRoutes(admin)
}
