package router

import (
	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/service"
	cardsvc "hivemtk-user/internal/service/cards"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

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
