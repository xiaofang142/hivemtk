package router

import (
	"hivemtk-user/internal/controller"
	emailservice "hivemtk-user/internal/email/service"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
	cardsvc "hivemtk-user/internal/service/cards"
	emailsvc "hivemtk-user/internal/service/email"
	smssvc "hivemtk-user/internal/service/sms"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupAuthRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	authCtrl := controller.NewAuthController()
	auth.POST("/auth/refresh-token", authCtrl.RefreshToken)
	auth.POST("/auth/logout", authCtrl.Logout)
	auth.GET("/auth/current-user", authCtrl.GetCurrentUser)
	auth.POST("/auth/change-password", authCtrl.ChangePassword)
	// T-P1-0258 / F-S122-01：自助资料写口。必须留在裸 auth 组（仅 JWT），
	// 不能挂到 setupUserRoutes 的 admin 组——否则 staff/customer_service/viewer/manager
	// 改自己的 real_name/email/phone 会拿到 403。
	auth.PUT("/auth/profile", authCtrl.UpdateProfile)

	employeeNotifyCtrl := controller.NewEmployeeNotifyController()
	auth.GET("/auth/notify-settings", employeeNotifyCtrl.GetSelfSettings)
	auth.GET("/auth/notify-settings/identity-options", employeeNotifyCtrl.GetSelfIdentityOptions)
	auth.PUT("/auth/notify-settings", employeeNotifyCtrl.UpdateSelfSettings)
	// 2026-11-15 审计 L7：WS 一次性 ticket 铸造（JWT 在 Authorization 头里换，
	// 连接时 URL 只带一次性 ticket，长期凭据不进 access log）。
	auth.POST("/ws/ticket", authCtrl.WsTicket)

	auth.POST("/auth/mfa/setup", authCtrl.SetupMFA)
	auth.POST("/auth/mfa/confirm", authCtrl.ConfirmMFASetup)
	auth.POST("/auth/mfa/disable", authCtrl.DisableMFA)
	auth.GET("/auth/mfa/status", authCtrl.GetMFAStatus)

	auth.POST("/auth/mfa/backup-codes", authCtrl.GenerateBackupCodes)

	auth.GET("/auth/login-events", authCtrl.ListLoginEvents)
	auth.GET("/auth/security-alerts", authCtrl.ListSecurityAlerts)
	auth.POST("/auth/security-alerts/:id/resolve", authCtrl.ResolveSecurityAlert)

	anomalyCtrl := controller.NewAnomalyLoginDetectorController()
	auth.GET("/auth/anomaly/login-events", anomalyCtrl.ListLoginEvents)
	auth.GET("/auth/anomaly/alerts", anomalyCtrl.ListAlerts)
	auth.POST("/auth/anomaly/alerts/:id/resolve", anomalyCtrl.ResolveAlert)
	auth.POST("/auth/anomaly/alerts/:id/ignore", anomalyCtrl.IgnoreAlert)

	auth.GET("/auth/password-policy", authCtrl.GetPasswordPolicy)
	auth.PUT("/auth/password-policy", authCtrl.SavePasswordPolicy)

	notifCtrl := controller.NewNotificationController(service.NewNotificationService())
	auth.GET("/auth/notifications", notifCtrl.List)
	auth.POST("/auth/notifications/:id/read", notifCtrl.MarkRead)
	auth.POST("/auth/notifications/read-all", notifCtrl.MarkAllRead)
	auth.GET("/auth/notifications/unread-count", notifCtrl.UnreadCount)

	auth.GET("/notifications", notifCtrl.List)
	auth.GET("/notifications/unread-count", notifCtrl.UnreadCount)
	auth.POST("/notifications/:id/read", notifCtrl.MarkRead)
	auth.POST("/notifications/read-all", notifCtrl.MarkAllRead)

}

func setupUserRoutes(auth *gin.RouterGroup) {
	userCtrl := controller.NewSystemUserController()
	// 2026-11-15 审计 M-3 收权：用户目录读口此前在裸 auth 组，任意登录角色可遍历
	// 全库账号的 username/email/phone/real_name/role/status/last_login（撞库/钓鱼弹药）。
	// user-web 对这几条读口零消费（usersApi 仅 Login.vue 用 login/mfaVerify，2026-11-15
	// 实查），整体收进 admin 档；写侧原本就在 admin 组。
	admin := auth.Group("")
	admin.Use(middleware.AdminAuthMiddleware())
	{
		admin.GET("/user/list", userCtrl.GetUsers)
		admin.GET("/users", userCtrl.GetUsers)
		admin.GET("/users/search", userCtrl.SearchUsers)
		admin.GET("/user/:id", userCtrl.GetUser)
		admin.GET("/users/:id", userCtrl.GetUser)
		admin.POST("/users", userCtrl.CreateUser)
		admin.PUT("/users/:id", userCtrl.UpdateUser)
		admin.DELETE("/users/:id", userCtrl.DeleteUser)
		admin.PUT("/users/:id/password", userCtrl.ResetPassword)
	}
}

func setupAlertRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	alertCtrl := controller.NewAlertRuleController(service.NewAlertRuleServiceWithRepos(
		repository.NewAlertRuleRepositoryWithDB(gormDB),
		repository.NewAlertHistoryRepositoryWithDB(gormDB),
	))

	auth.GET("/alerts/rules", alertCtrl.List)
	auth.GET("/alerts/rules/:id", alertCtrl.GetByID)
	auth.GET("/alerts/histories", alertCtrl.ListHistory)

	auth.GET("/monitor/alerts/unread", alertCtrl.Unread)

	{
	}
}

func setupAccountRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	accountCtrl := controller.NewAccountController(
		service.NewAccountService(repository.NewAccountRepositoryWithDB(gormDB)),
	)
	auth.GET("/account/list", accountCtrl.GetAccounts)
	auth.GET("/account/:id", accountCtrl.GetAccount)
	auth.GET("/accounts/list", accountCtrl.GetAccounts)
}

func setupShortLinkRoutes(auth *gin.RouterGroup, public *gin.RouterGroup, gormDB *gorm.DB) {
	shortLinkCtrl := controller.NewShortLinkController(cardsvc.NewShortLinkService(repository.NewShortLinkRepository(gormDB), repository.NewDomainPoolRepository(gormDB), repository.NewShortLinkAccessRepository(gormDB)))
	shortLinkStatsCtrl := controller.NewShortLinkStatsController(cardsvc.NewShortLinkService(repository.NewShortLinkRepository(gormDB), repository.NewDomainPoolRepository(gormDB), repository.NewShortLinkAccessRepository(gormDB)))

	auth.GET("/short-link/list", shortLinkCtrl.GetList)
	auth.GET("/short-link/:id", shortLinkCtrl.GetByID)
	auth.GET("/short-link/:id/stats", shortLinkStatsCtrl.GetStats)
	auth.GET("/short-link/all-stats", shortLinkStatsCtrl.GetAllStats)
	auth.GET("/shortlink/list", shortLinkCtrl.GetList)
	auth.GET("/shortlink/:id", shortLinkCtrl.GetByID)
	auth.GET("/shortlink/:id/stats", shortLinkStatsCtrl.GetStats)
	auth.GET("/shortlink/stats/all", shortLinkStatsCtrl.GetAllStats)

	admin := auth.Group("", middleware.AdminAuthMiddleware())
	{
		admin.POST("/shortlink/create", shortLinkCtrl.Create)
		admin.PUT("/shortlink/update", shortLinkCtrl.Update)
		admin.DELETE("/shortlink/delete/:id", shortLinkCtrl.Delete)
		admin.POST("/shortlink/generate", shortLinkCtrl.GenerateShortCode)
		admin.POST("/shortlink/:id/share", shortLinkStatsCtrl.ShareShortLink)
	}
	public.POST("/short-link/access", shortLinkCtrl.AccessShortLink)
	public.POST("/shortlink/access", shortLinkCtrl.AccessShortLink)
}

func setupLiveCodeRoutes(auth *gin.RouterGroup, liveCodeController *controller.LiveCodeController) {

	auth.GET("/live-code/list", liveCodeController.GetList)
	auth.GET("/live-codes/list", liveCodeController.GetList)
	auth.GET("/live-code/:id", liveCodeController.GetByID)
	auth.GET("/live-code/:id/stats", liveCodeController.GetStats)
	auth.GET("/live-code/:id/qr-codes", liveCodeController.GetQRCodes)
	auth.GET("/live-code/:id/qr-stats", liveCodeController.GetQRStats)
	auth.GET("/live-codes/:id", liveCodeController.GetByID)
	auth.GET("/live-codes/:id/stats", liveCodeController.GetStats)
	auth.GET("/live-codes/:id/qrcodes", liveCodeController.GetQRCodes)
	auth.GET("/live-codes/qrcodes/:qr_id/stats", liveCodeController.GetQRStats)

	admin := auth.Group("", middleware.AdminAuthMiddleware())
	{
		admin.POST("/live-codes/create", liveCodeController.Create)
		admin.PUT("/live-codes/:id/update", liveCodeController.Update)
		admin.DELETE("/live-codes/:id/delete", liveCodeController.Delete)
		admin.POST("/live-codes/:id/qrcodes/create", liveCodeController.GenerateQRCode)
		admin.POST("/live-codes/:id/share", liveCodeController.Share)
		admin.DELETE("/live-codes/qrcodes/:qr_id/delete", liveCodeController.DeleteLiveCodeQR)
		admin.PUT("/live-codes/qrcodes/:qr_id/update", liveCodeController.UpdateLiveCodeQR)
	}
}

func setupEmailRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	emailListCtrl := controller.NewEmailListController(emailservice.NewEmailListService(repository.NewClueRepositoryWithDB(gormDB)))
	emailSmtpCtrl := controller.NewEmailSmtpController()
	emailDraftCtrl := controller.NewEmailDraftController()
	emailJobsCtrl := controller.NewEmailJobsController()
	emailSendCtrl := controller.NewEmailSendController()

	emailAdmin := auth.Group("", middleware.AdminAuthMiddleware())

	auth.GET("/email/list", emailListCtrl.GetEmailListList)
	auth.GET("/email/list/:id", emailListCtrl.GetEmailListDetail)
	emailAdmin.DELETE("/email/list/:id", emailListCtrl.DeleteEmailList)

	auth.GET("/email/smtp", emailSmtpCtrl.GetEmailSmtpList)
	auth.GET("/email/smtp/:id", emailSmtpCtrl.GetEmailSmtp)
	emailAdmin.POST("/email/smtp", emailSmtpCtrl.CreateEmailSmtp)
	emailAdmin.PUT("/email/smtp/:id", emailSmtpCtrl.UpdateEmailSmtp)
	emailAdmin.DELETE("/email/smtp/:id", emailSmtpCtrl.DeleteEmailSmtp)

	auth.GET("/email/drafts", emailDraftCtrl.GetEmailDraftList)
	auth.POST("/email/drafts", emailDraftCtrl.CreateEmailDraft)
	auth.GET("/email/drafts/:id", emailDraftCtrl.GetEmailDraftDetail)
	auth.PUT("/email/drafts/:id", emailDraftCtrl.UpdateEmailDraft)
	auth.DELETE("/email/drafts/:id", emailDraftCtrl.DeleteEmailDraft)

	auth.GET("/email/jobs", emailJobsCtrl.GetEmailJobsList)
	emailAdmin.DELETE("/email/jobs/:id", emailJobsCtrl.DeleteEmailJobs)
	auth.GET("/email/jobs/:id", emailJobsCtrl.GetEmailJobsDetail)

	emailAdmin.POST("/email/send", emailSendCtrl.SendEmail)

	emailUnsubscribeRepo := repository.NewEmailUnsubscribeRepository(gormDB)
	emailUnsubscribeCtrl := controller.NewEmailUnsubscribeController(
		emailsvc.NewEmailUnsubscribeService(emailUnsubscribeRepo),
	)
	emailUnsubscribeCtrl.RegisterRoutes(nil, auth)

	emailOpenTrackerCtrl := controller.NewEmailOpenTrackerController(
		emailsvc.NewEmailOpenTrackerService(nil, nil),
	)
	emailOpenTrackerCtrl.RegisterRoutes(nil, auth)

	// 邮件追踪：任务指标 / 事件列表 / 区间聚合（后台管理，需 JWT）。
	// 此前 NewEmailTrackingController 全树零调用方，3 条 /email/track/* 鉴权路由
	// 从未注册（运行时 404）；公开侧像素/点击由 setupPublicRoutes 挂在 public 组。
	emailTrackingRepo := repository.NewEmailTrackingRepository(gormDB)
	emailTrackingCtrl := controller.NewEmailTrackingController(
		emailsvc.NewEmailTrackingService(emailTrackingRepo),
	)
	emailTrackingCtrl.RegisterRoutes(nil, auth)
}

func setupSmsRoutes(auth *gin.RouterGroup, gormDB *gorm.DB) {
	smsRepo := repository.NewSmsRepository()
	smsCtrl := controller.NewSmsController(smssvc.NewSmsService(smsRepo))
	smsCtrl.RegisterRoutes(auth)

	smsUnsubscribeRepo := repository.NewSmsUnsubscribeRepository(gormDB)
	smsUnsubscribeCtrl := controller.NewSmsUnsubscribeController(
		smssvc.NewSmsUnsubscribeService(smsUnsubscribeRepo),
	)
	smsUnsubscribeCtrl.RegisterRoutes(nil, auth)

	smsDeliveryTrackerCtrl := controller.NewSmsDeliveryTrackerController(
		smssvc.NewSmsDeliveryTrackerService(nil, nil),
	)
	smsDeliveryTrackerCtrl.RegisterRoutes(nil, auth)
}
