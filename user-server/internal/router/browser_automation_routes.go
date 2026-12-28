package router

import (
	"hivemtk-user/internal/service"
	"context"

	"hivemtk-user/internal/aiagent/agent/tooluse"
	bactrl "hivemtk-user/internal/browser_automation/controller"
	_ "hivemtk-user/internal/browser_automation/platform/douyin"      // 平台适配器 init() 自注册（L3 注册表）
	_ "hivemtk-user/internal/browser_automation/platform/xianyu"      // 平台适配器 init() 自注册（L3 注册表）
	_ "hivemtk-user/internal/browser_automation/platform/xiaohongshu" // 平台适配器 init() 自注册（L3 注册表）
	barepo "hivemtk-user/internal/browser_automation/repository"
	basvc "hivemtk-user/internal/browser_automation/service"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	hrepo "hivemtk-user/internal/repository"
	wfsvc "hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// SetupBrowserAutomationRoutes 浏览器自动化路由（寄生式 Chrome Native Messaging）。
// 业务路由挂 auth（JWT）；Host WS 挂 engine（自带 token + 本地回环 IP 双层防护，不走 JWT）。
func SetupBrowserAutomationRoutes(auth *gin.RouterGroup, engine *gin.Engine, gormDB *gorm.DB) {
	// --- Repository ---
	taskRepo := barepo.NewBrowserTaskRepositoryWithDB(gormDB)
	sessionRepo := barepo.NewBrowserSessionRepositoryWithDB(gormDB)
	stepRepo := barepo.NewBrowserStepRepositoryWithDB(gormDB)
	cronRepo := barepo.NewBrowserCronTriggerRepositoryWithDB(gormDB)
	planRepo := barepo.NewBrowserLLMPlanRepositoryWithDB(gormDB)
	cmdLogRepo := barepo.NewBrowserCommandLogRepositoryWithDB(gormDB)
	digestRepo := barepo.NewBrowserAuditDigestRepositoryWithDB(gormDB)
	writeClaimRepo := barepo.NewBrowserWriteClaimRepositoryWithDB(gormDB)
	profileHealthRepo := barepo.NewBrowserProfileHealthRepositoryWithDB(gormDB)
	outreachDedupeRepo := barepo.NewBrowserOutreachDedupeRepositoryWithDB(gormDB)
	outreachReceiptRepo := barepo.NewBrowserOutreachReceiptRepositoryWithDB(gormDB)
	// Host token 是实例级通道凭证（WS 握手发生在租户解析之前），走平台 KV：
	// 租户 KV 在 on 模式下无租户上下文会 fail-closed。
	kvRepo := hrepo.NewPlatformConfigKVRepositoryWithDB(gormDB)

	// --- Service（进程级单例：registry / hand）---
	registry := basvc.NewHostRegistry()
	hand := basvc.NewHand(registry)
	brainSvc := basvc.NewBrainService(planRepo)
	feedbackSvc := basvc.NewFeedbackService(sessionRepo, taskRepo)
	executor := basvc.NewExecutor(hand, sessionRepo, stepRepo, brainSvc, feedbackSvc)
	executor.SetCommandLogRepository(cmdLogRepo)
	executor.SetWriteClaimRepository(writeClaimRepo) // 批20f（A12）：漏这一行 = 所有写步拒绝下发
	executor.SetProfileHealthRepo(profileHealthRepo) // Chunk2：封号熔断落库。漏这一行 = 熔断面静默关闭
	// Chunk3：跨任务触达去重。漏这一行不报错，但同目标同文案的重复打扰会全部放行
	// （resolveOutreachDedupe 在 repo 为 nil 时 fail-open）。
	executor.SetOutreachDedupeRepository(outreachDedupeRepo)
	// Chunk4：活动触达条数预算的原子扣减。漏这一行不报错（consumeCampaignActBudget 在
	// repo 为 nil 时 fail-open），代价是活动预算形同虚设——cron 可以一直发到号被封。
	executor.SetTaskRepository(taskRepo)
	// Chunk5：触达回执（截图 + 帖子链接 + 文案快照）。漏这一行不报错（enqueue 与
	// capture 都会因 repo nil 短路），代价是触达照发但验收面永远为空。
	executor.SetOutreachReceiptRepository(outreachReceiptRepo)
	taskSvc := basvc.NewTaskService(taskRepo, sessionRepo, executor)
	taskSvc.SetProfileHealthRepo(profileHealthRepo) // Chunk2：RunTask 启动门 + 人工恢复
	taskSvc.SetOutreachReceiptRepository(outreachReceiptRepo)
	sessionSvc := basvc.NewSessionService(sessionRepo, stepRepo, executor)
	sessionSvc.SetCommandLogRepository(cmdLogRepo) // D1（G1）：命令流审计查询
	sessionSvc.SetLLMPlanRepository(planRepo)      // I5：审计导出含 LLM 成本账
	// 批22（A6）：审计导出含裁剪摘要。漏这一行不会报错（读侧与 D1 同纪律），
	// 代价是裁过的会话导出来的包里 command_log 为空却说不出为什么为空。
	sessionSvc.SetAuditDigestRepository(digestRepo)
	cronSvc := basvc.NewCronService(cronRepo, taskRepo, taskSvc)
	// 任务删除/类型改走时回收其触发器：漏这一行不会编译报错，代价是进程里留下
	// 一个每分钟醒来、每次都拿到「任务不存在」却照样推进 last_run_at 的排程条目。
	taskSvc.SetTriggerRemover(cronSvc)

	// 失败自动重试装配：FeedbackService → TaskService.RunTaskWithRetry（进程级一次性注入）
	basvc.SetRetryRunner(taskSvc.RunTaskWithRetry)

	// MCP browser 工具执行器注入：tooluse.SetBrowserTaskRunner → TaskService.RunTaskWithRetry
	tooluse.SetBrowserTaskRunner(taskSvc.RunTaskWithRetry)

	// workflow browser_task 动作执行器注入：service.SetWorkflowBrowserTaskRunner → TaskService.RunTaskWithRetry
	wfsvc.SetWorkflowBrowserTaskRunner(taskSvc.RunTaskWithRetry)

	// Host 断连清理钩子：该用户所有 running session 置 failed。
	// 收口写在 SessionService 里而不是这里直接调仓储：钩子拿到的 ctx 无租户（见
	// service/session.go 的 FailRunningForUser），装配层不该自己决定用哪个 scope——
	// 那正是 saas 形态下这一刀被 fail-closed 的原因。
	registry.SetDisconnectHook(func(ctx context.Context, userID uint) {
		n, err := sessionSvc.FailRunningForUser(ctx, userID, "Host 掉线（Chrome 断开或扩展重载）")
		if err != nil {
			logger.Warnf("[BrowserHost] 断连清理失败 user=%d: %v", userID, err)
			return
		}
		if n > 0 {
			logger.Infof("[BrowserHost] 断连清理完成 user=%d failed_sessions=%d", userID, n)
		}
	})

	// --- Controller ---
	// registry 必须进控制器：交互执行要先问一句「Host 在不在」，
	// 否则离线点「执行」会拿到 200 + 一条稍后才失败的会话（批10 C 腿实测）。
	taskCtrl := bactrl.NewTaskController(taskSvc, registry)
	sessionCtrl := bactrl.NewSessionController(sessionSvc)
	cronCtrl := bactrl.NewCronController(cronSvc)
	hostCtrl := bactrl.NewHostController(registry, kvRepo)
	platformCtrl := bactrl.NewPlatformController()

	// --- 业务路由 ---
	ba := auth.Group("/browser-automation")

	// 任务
	ba.POST("/tasks", taskCtrl.Create)
	ba.GET("/tasks", taskCtrl.List)
	ba.GET("/tasks/:id", taskCtrl.Get)
	ba.PUT("/tasks/:id", taskCtrl.Update)
	ba.DELETE("/tasks/:id", taskCtrl.Delete)
	ba.POST("/tasks/:id/publish", taskCtrl.Publish)
	ba.POST("/tasks/:id/run", taskCtrl.Run) // 异步，立即返回 session_id
	ba.POST("/tasks/:id/pause", taskCtrl.Pause)
	ba.POST("/tasks/:id/resume", taskCtrl.Resume)
	ba.POST("/tasks/:id/archive", taskCtrl.Archive)
	ba.PUT("/tasks/:id/dependency", taskCtrl.SetDependency)

	// Session（查询 + 中断 + 写操作确认 + 审计命令流）
	ba.GET("/sessions", sessionCtrl.List)
	ba.GET("/sessions/:id", sessionCtrl.Get)
	ba.GET("/sessions/:id/steps", sessionCtrl.ListSteps)
	ba.GET("/sessions/:id/logs", sessionCtrl.ListLogs) // D1：command/event/judge 全链路还原
	ba.GET("/sessions/:id/export", sessionCtrl.Export) // I5：审计包单请求归并导出
	ba.GET("/tasks/:id/sessions", sessionCtrl.ListByTask)
	// Chunk5：触达回执（验收面：截图 + 帖子链接 + 文案快照）
	ba.GET("/tasks/:id/receipts", taskCtrl.ListReceipts)
	ba.POST("/sessions/:id/stop", sessionCtrl.Stop)
	// D7 放行读侧：先取「正在等批的是哪一步/哪份载荷」，再把哈希带回 confirm（批20 A5）。
	// 这道口不是便利贴：没有它，前端唯一的输入就是一个布尔，绑载荷就无从谈起。
	ba.GET("/sessions/:id/confirm-gate", sessionCtrl.ConfirmGate)
	ba.POST("/sessions/:id/confirm", sessionCtrl.Confirm) // D7：写操作人工确认放行（绑载荷）

	// Cron
	ba.GET("/cron", cronCtrl.List)
	ba.POST("/cron", cronCtrl.Create)
	ba.PUT("/cron/:id", cronCtrl.Update)
	ba.DELETE("/cron/:id", cronCtrl.Delete)
	ba.POST("/cron/:id/enable", cronCtrl.Enable)
	ba.POST("/cron/:id/disable", cronCtrl.Disable)

	// Host 状态：所有登录用户可读（普通用户只读自己，admin 全量——controller 内分流）
	ba.GET("/host/status", hostCtrl.GetStatus)

	// 平台注册表（L3）：前端平台选择器/能力矩阵/编排预设
	ba.GET("/platforms", platformCtrl.List)
	ba.GET("/platforms/:id/locators", platformCtrl.Locators)

	// 租户 admin 专用（操作租户内数据）
	baAdmin := ba.Group("")
	baAdmin.Use(middleware.AdminAuthMiddleware())
	baAdmin.POST("/profile/recover", taskCtrl.RecoverProfile) // Chunk2：主 Profile 熔断人工恢复

	// 平台运营方专用（操作实例级凭证/进程级状态）。
	// F-S058-01：Host token 是**实例级**通道凭证（KV 走平台配置，WS 握手发生在租户解析之前），
	// 轮换它等于换掉全实例唯一 Host 的归属。AdminAuthMiddleware 只判 role=="admin"，
	// SaaS 模式下租户 admin 也过——于是任何一个租户管理员都能重置平台 Host token 并拿到
	// 一条绑定别人身份的令牌。这条路由必须与 systemAdmin 同档：PlatformOperatorMiddleware。
	baPlatform := ba.Group("")
	baPlatform.Use(middleware.PlatformOperatorMiddleware())
	baPlatform.POST("/host/token/reset", hostCtrl.ResetToken)

	// --- Host WebSocket（双层防护：token + 本地回环 IP；fail-closed）---
	engine.GET("/api/browser/host-ws", bactrl.NewHostWSHandler(registry, kvRepo).Handle)

	// 进程启动后台任务：恢复已启用触发器 + 保证存在 Host token +
	// D4b 重试到期扫描（重启不丢挂起重试）+ G19 审计数据保留裁剪 +
	// 批8 任务快照对账（执行期被重启/终态写库失败留下的 running 僵尸任务，启动即收敛）
	ctx := context.Background()
	utils.SafeGo(ctx, "browser_automation.bootstrap", func(ctx context.Context) {
		basvc.EnsureHostTokenExists(ctx, kvRepo)
		cronSvc.RestoreAll(ctx)
		// 批9 归属门：只认领 Host 连接在本机的用户重试（连接是进程内状态，队列是库内共享）
		feedbackSvc.SetHostUsersProvider(registry.ConnectedUserIDs)
		feedbackSvc.StartRetryScanner(ctx)
		basvc.StartAuditRetention(ctx, cmdLogRepo, planRepo, func(ctx context.Context) int {
			return service.GlobalConfigParam().GetInt(ctx, "retention", "browser_audit_retention_days", basvc.AuditRetentionDaysFromEnv())
		})
		basvc.StartStaleTaskReconcile(ctx, taskRepo, sessionRepo)
	})
}
