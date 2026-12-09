package main

import (
	"os"
	"strings"
	"testing"
)

// TestPlatformConfigLoadedBeforeInitSync 启动顺序：config.LoadPlatform 必须先于 platform.InitSync。
//
// InitSync 会用 SafeGo 拉起商户注册协程，注册请求要读 config.PlatformCfg；
// 先跑 InitSync 等于每次启动都让首个注册撞上「平台配置未初始化」，
// 而且协程读该全局变量与 LoadPlatform 写它构成数据竞争。
func TestPlatformConfigLoadedBeforeInitSync(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)
	load := strings.Index(s, "config.LoadPlatform(")
	initSync := strings.Index(s, "platform.InitSync()")
	if load < 0 || initSync < 0 {
		t.Fatalf("启动序列口径已失效: LoadPlatform offset=%d, InitSync offset=%d", load, initSync)
	}
	if load > initSync {
		t.Errorf("InitSync(偏移 %d) 早于 LoadPlatform(偏移 %d)，商户注册永远拿不到平台配置", initSync, load)
	}
}

// TestPlatformAssemblyBehindEnabledGuard 平台集成（商户注册/资产市场/模块下发）
// 的装配必须收在 config.PlatformEnabled() 开关后面（2026-09-21 起平台端是可选
// 本地组件，默认关闭）。
//
// 判据是偏移量先后：开关判定必须出现在 LoadPlatform / InitSync 之前。若有人把
// 这两步挪回开关外（或删掉开关），默认关态下就会重新出现"启动即朝平台发请求"。
// 心跳刻意不在此列：它没有开关，必须无条件启动，断言见
// TestHeartbeatStartsOutsidePlatformGuard。
func TestPlatformAssemblyBehindEnabledGuard(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)
	guard := strings.Index(s, "config.PlatformEnabled()")
	if guard < 0 {
		t.Fatal("main.go 里已找不到 config.PlatformEnabled() 判定：平台集成开关被摘掉了")
	}
	for _, step := range []struct {
		name  string
		probe string
	}{
		{"config.LoadPlatform", "config.LoadPlatform("},
		{"platform.InitSync", "platform.InitSync()"},
	} {
		at := strings.Index(s, step.probe)
		if at < 0 {
			t.Errorf("%s 已从 main.go 消失（%s）", step.name, step.probe)
			continue
		}
		if at < guard {
			t.Errorf("%s(偏移 %d) 早于开关判定(偏移 %d)，关态下它仍会执行", step.name, at, guard)
		}
	}
}

// platformGuardEnd 返回 main.go 中 `if !config.PlatformEnabled() {…} else {…}`
// 整条语句的结束偏移（末尾的 `}`）。花括号配对，而不是"晚于某个调用"：
// 调用落在 else 分支里时偏移同样更大，却正是要拦的形态。
func platformGuardEnd(t *testing.T, s string) int {
	t.Helper()
	guard := strings.Index(s, "if !config.PlatformEnabled() {")
	if guard < 0 {
		t.Fatal("main.go 里已找不到平台开关的 if 语句，结束位置无从计算")
	}
	depth := 0
	for i := guard + len("if !config.PlatformEnabled()"); i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth > 0 {
				continue
			}
			// depth 归零有两种：`if {…} else {…}` 的中途，和整条语句的结尾。
			// 只有紧跟 else 时才是前者，必须继续往下配对。
			if rest := strings.TrimLeft(s[i+1:], " \t\n\r"); strings.HasPrefix(rest, "else") {
				continue
			}
			return i
		}
	}
	t.Fatal("平台开关的 if/else 花括号未配对，判据本身失效")
	return -1
}

// TestHeartbeatStartsOutsidePlatformGuard 心跳是官方发行版的固定行为：
// PLATFORM_ENABLED 只控制商户注册/市场/模块下发，不控制心跳。
//
// 若有人把 StartHeartbeat 挪回开关内，默认关态下平台就再也收不到这台部署，
// 而日志里只会有一行"平台集成关闭"，看上去一切正常。
func TestHeartbeatStartsOutsidePlatformGuard(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)
	const call = "platform.StartHeartbeat("
	if n := strings.Count(s, call); n != 1 {
		t.Fatalf("StartHeartbeat 应只启动一次，实际 %d 次", n)
	}
	end := platformGuardEnd(t, s)
	if at := strings.Index(s, call); at < end {
		t.Errorf("StartHeartbeat(偏移 %d) 落在平台开关语句内部(结束于 %d)：关态下心跳不会启动", at, end)
	}
}

// TestInstallStatusInitOutsidePlatformGuard 安装态检查器必须在开关**之外**无条件装配。
//
// 这条比"先后顺序"更要紧：InitGuard 中间件拿的是全局单例，
// nil 时的行为是 c.Next() 直接放行（见 init_guard.go）。也就是说，一旦有人把
// InitInstallStatus 顺手塞进 else 分支，默认关态下整个系统就变成
// "未初始化也照样放行所有 API"——把最该拦的那道门拆了，且不会有任何报错。
// 判据用花括号配对算出 if/else 整条语句的结束位置，而不是"晚于 StartHeartbeat"：
// 放在 else 分支里 StartHeartbeat 之后，偏移同样更大，却正是本条要拦的形态。
func TestInstallStatusInitOutsidePlatformGuard(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)

	init := strings.Index(s, "middleware.InitInstallStatus()")
	if init < 0 {
		t.Fatal("main.go 里没有 middleware.InitInstallStatus()：安装态检查器未装配")
	}
	if n := strings.Count(s, "middleware.InitInstallStatus("); n != 1 {
		t.Fatalf("InitInstallStatus 应只装配一次，实际 %d 次", n)
	}
	if strings.Contains(s, "InitLicenseChecker") {
		t.Error("main.go 仍引用 InitLicenseChecker：授权时代的检查器应已改名")
	}

	end := platformGuardEnd(t, s)
	if init < end {
		t.Errorf("InitInstallStatus(偏移 %d) 落在平台开关语句内部(结束于 %d)：关态下安装态检查器会是 nil，InitGuard 会放行全部 API", init, end)
	}
}

// TestTelegramPollingStoppedOnShutdown Telegram polling 必须登记进优雅关停。
//
// 不登记的话故障形态是"重启后 Telegram 一条都不进、再重启一次才恢复"：polling 用
// DB 行锁（telegram_accounts.polling_owner + 60s 心跳陈旧窗口）保证同一个 bot 只有一台在
// getUpdates。进程被 SIGTERM 带走时协程直接消失，锁仍写着这个已死进程；新实例若在
// 那 60s 窗口内启动，TryAcquirePollingLock 判不过，日志只留一行"锁被其他实例持有"
// 就整轮不起 polling —— 编译与其余用例全都看不出来。
//
// 三条判据各拦一种漏法：
//   - 整行消失 / 出现两次（多装一台会在关停时互相等 done）；
//   - 装了但不在 defer 上（serveHTTP 返回后直接退出，语句根本不执行）；
//   - 登记点排在持久层 Close 之前 ⇒ LIFO 下它后执行，释放语句已经进不了库。
func TestTelegramPollingStoppedOnShutdown(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)

	const call = "service.StopAllTelegramPolling()"
	if n := strings.Count(s, call); n != 1 {
		t.Fatalf("main.go 里 service.StopAllTelegramPolling() 出现 %d 次，期望 1 次", n)
	}
	if !strings.Contains(s, "defer "+call) {
		t.Errorf("StopAllTelegramPolling 不在 defer 上：优雅关停时不会被执行，锁留在已死进程名下")
	}
	stop := strings.Index(s, call)
	closePersistence := strings.Index(s, "app.CloseToolAuditPersistence()")
	if closePersistence < 0 {
		t.Fatal("main.go 里已找不到 app.CloseToolAuditPersistence()，先后判据失去参照物")
	}
	if stop < closePersistence {
		t.Errorf("polling 停止(偏移 %d)登记在持久层 Close(偏移 %d)之前 ⇒ LIFO 下它后执行，"+
			"释放锁的 UPDATE 撞上已关闭的持久层", stop, closePersistence)
	}
}

// TestCollectionJobMountedAfterRouterSetup 催收腿必须装进启动路径，而且必须排在
// router.Setup **之后**。
//
// 两件事各有各的红法，所以同一格里都判：
//   - 没装配（第一处 Fatal）：`CollectionJob` 的全部判据只在 service 包的假件上跑过，
//     生产里一条逾期单都不会被催。这一种破坏编译照过、全套用例照绿 —— 判定 A 的原文形状，
//     所以启动路径上有没有这一行必须单独成为一条断言，而不是靠台账（台账也是这一族，
//     但台账跑在 CI 的另一步，用例这一层也得有一份）。
//   - 装配但排在 router.Setup 之前：不 panic、不报错，只留一条"依赖未成立 ⇒ 不装门"的告警。
//     于是催收提醒这条**对客户外发**的路径静默地不受审批约束，而账单页与日志都一切正常。
//     顺序在这里是功能的一部分，不是可挪动的细节（与挽回 worker 那一条同一学费）。
func TestCollectionJobMountedAfterRouterSetup(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)

	const mount = "app.InitCollectionRuntime("
	init := strings.Index(s, mount)
	if init < 0 {
		t.Fatal("main.go 里没有 app.InitCollectionRuntime ⇒ 催收腿不在启动路径上：" +
			"逾期应收不会被提醒、不会升级人工，而这件事在编译与用例面上全都看不出来")
	}
	if n := strings.Count(s, mount); n != 1 {
		t.Fatalf("催收腿装配应只发生一次，实际 %d 次（多装一台就多一台在扫同一批逾期单）", n)
	}
	setup := strings.Index(s, "router.Setup(r")
	if setup < 0 {
		t.Fatal("main.go 里已找不到 router.Setup(r：本条判据的参照物消失了")
	}
	if init < setup {
		t.Errorf("催收腿装配(偏移 %d)早于 router.Setup(偏移 %d) ⇒ AttachReachGate 拿不到 W-1 的 checker，"+
			"这条外发路径不受审批约束，而日志里只有一行告警", init, setup)
	}

	// 返回的那一台必须被 Stop：off 档下 InitCollectionRuntime 也会返回实例，
	// defer 只在非 nil 时挂，所以"没挂 Stop"是一种独立的漏法（关停时协程还在发）。
	if n := strings.Count(s, "collectionJob.Stop(context.Background())"); n != 1 {
		t.Errorf("collectionJob.Stop 出现 %d 次，期望 1 ⇒ 优雅关停时这一台还在跑下一轮", n)
	}
}

// TestGateSweeperPairedOnShutdown TG 群门控的 TTL 清扫器必须"启动在路由装配里、
// 停止登记在优雅关停里"，两半都要有人守着。
//
// 漏掉 Stop 的那一种不会报错也不会红：cron_job_leases 里那一行仍写着已经死掉的进程，
// 下一个实例要等租约陈旧窗口（3 分钟）才敢接手，期间超时未验证的入群者无人清理，
// 而群里那段"请点链接验证"的提示也不再补发 —— 表现正是这个模块最初被报的故障。
// 漏掉 Start 更直接：清扫器整条链路不存在，只有台账在长。
func TestGateSweeperPairedOnShutdown(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)

	const stop = "service.StopGateSweeper(context.Background())"
	if n := strings.Count(s, stop); n != 1 {
		t.Fatalf("main.go 里 %s 出现 %d 次，期望 1 次", stop, n)
	}
	if !strings.Contains(s, "defer "+stop) {
		t.Errorf("门控清扫器停止不在 defer 上：serveHTTP 返回后这句根本不执行，租约留在已死进程名下")
	}
	closePersistence := strings.Index(s, "app.CloseToolAuditPersistence()")
	if closePersistence < 0 {
		t.Fatal("main.go 里已找不到 app.CloseToolAuditPersistence()，先后判据失去参照物")
	}
	if idx := strings.Index(s, stop); idx < closePersistence {
		t.Errorf("门控清扫器停止(偏移 %d)登记在持久层 Close(偏移 %d)之前 ⇒ LIFO 下它后执行，"+
			"释放租约的 UPDATE 撞上已关闭的持久层", idx, closePersistence)
	}

	rs, err := os.ReadFile("../../internal/router/router.go")
	if err != nil {
		t.Fatalf("读取 router.go: %v", err)
	}
	if n := strings.Count(string(rs), "service.StartGateSweeper("); n != 1 {
		t.Fatalf("router.go 里 service.StartGateSweeper( 出现 %d 次，期望 1 次（0 次=清扫器根本不起，2 次=两台在扫同一批台账）", n)
	}
}

// TestComplianceAuditLoggerWiredAfterDB 合规审计落库器必须真的装进启动路径，且晚于 db.InitDB、
// 配对 Stop。
//
// 漏装的那一种编译照过、用例照绿：触达侧 recordComplianceDecision / LogComplianceReminder
// 全是 nil-safe 退路（只打 WARN），reach_compliance_log 从此一行不落 —— 模型、仓储、
// 刷盘协程在代码里齐全，唯独这条腿是死的。这正是 2026-10-24 gorm-todo 登记
// 「InitComplianceAuditLogger 全仓零装配」的形态，本条防它复发。三条判据各拦一种漏法：
//   - 整行消失/装两次（sync.Once 挡重入但两处调用说明口径漂移）；
//   - 装了但早于 db.InitDB（repository.GetDB 返回 nil ⇒ 永久退化成"只 WARN 不落库"的那一路）；
//   - 没登记 Stop（关停时缓冲里未刷盘的合规行直接丢）。
func TestComplianceAuditLoggerWiredAfterDB(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)

	const call = "service.InitComplianceAuditLogger()"
	if n := strings.Count(s, call); n != 1 {
		t.Fatalf("main.go 里 %s 出现 %d 次，期望 1 次（0 次=合规审计整条腿是死的）", call, n)
	}
	if !strings.Contains(s, "defer complianceAudit.Stop()") {
		t.Error("main.go 里没有 defer complianceAudit.Stop()：优雅关停时缓冲中未刷盘的合规行直接丢失")
	}
	initDB := strings.Index(s, "db.InitDB()")
	if initDB < 0 {
		t.Fatal("main.go 里已找不到 db.InitDB()，先后判据失去参照物")
	}
	if at := strings.Index(s, call); at < initDB {
		t.Errorf("合规审计装配(偏移 %d)早于 db.InitDB(偏移 %d) ⇒ GetDB 返回 nil，永久退化为只 WARN 不落库", at, initDB)
	}
}

// TestModuleSyncGateReadyBeforeServing（MD-02）同步闸就绪才服务请求：WaitFirstSync 必须
// 显式落在 StartModuleSync 之后、router.Setup 与 serveHTTP 之前。
//
// 首轮同步本身在 StartModuleSync 内是同步执行的，但"同步执行过"与"调用点上显式等过"
// 是两回事：前者靠读注释才能知道，后者是代码里的硬工序。把显式等待钉在偏移量上，
// 谁把 serveHTTP 挪到 WaitFirstSync 之前（或者删掉这行）都会当场红 —— 那等于让
// 模块闸在「本地表还没首轮镜像」的状态下就开始判请求。
func TestModuleSyncGateReadyBeforeServing(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)

	syncStart := strings.Index(s, "service.StartModuleSync(")
	waitFirst := strings.Index(s, "moduleSync.WaitFirstSync()")
	setup := strings.Index(s, "router.Setup(r")
	serve := strings.Index(s, "serveHTTP(")
	if syncStart < 0 || waitFirst < 0 || setup < 0 || serve < 0 {
		t.Fatalf("启动链判据失效：StartModuleSync=%d WaitFirstSync=%d router.Setup=%d serveHTTP=%d",
			syncStart, waitFirst, setup, serve)
	}
	if waitFirst < syncStart {
		t.Errorf("WaitFirstSync(偏移 %d) 早于 StartModuleSync(偏移 %d)，等的是一个还没起的首轮", waitFirst, syncStart)
	}
	if setup < waitFirst {
		t.Errorf("router.Setup(偏移 %d) 早于 WaitFirstSync(偏移 %d) ⇒ 模块闸装上时首轮镜像可能还没落地", setup, waitFirst)
	}
	if serve < waitFirst {
		t.Errorf("serveHTTP(偏移 %d) 早于 WaitFirstSync(偏移 %d) ⇒ 同步闸未就绪就开始服务请求", serve, waitFirst)
	}
}

// TestWorkerAssemblyRefusalKeptInMain（MD-02）main 对两个外发 Worker 的装配必须保留
// nil 返回分支：缺必需审批依赖时 wiring 层拒启返回 nil，main 据此跳过 Stop。
// 分支被改成「无条件 defer Stop」会让拒启后的 nil 句柄在关停时 panic；
// 分支被删掉则拒启形同虚设（nil 也照常 defer，Stop 的 nil-safe 只掩盖问题）。
func TestWorkerAssemblyRefusalKeptInMain(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)

	for _, want := range []string{
		"if recoveryWorker := app.InitRecoveryWorker(db.GetDB()); recoveryWorker != nil {",
		"if collectionJob := app.InitCollectionRuntime(db.GetDB()); collectionJob != nil {",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("main.go 里已找不到 %q ⇒ 拒启返回 nil 的分支契约被破坏", want)
		}
	}
}

// TestSecretFilesLoadedBeforeDBAndRedis（F-S113-01）/run/secrets 的密钥文件加载与
// MASTER_KEY 校验必须早于**任何** DB/Redis 连接、AutoMigrate 与 seed。
//
// 本条拦的是「顺序即安全」的那类漏法：把 LoadFiles 挪回 db.InitDB 之后，挂载
// POSTGRES_PASSWORD.txt 的部署会在连库时 panic（文件明明挂上了），REDIS_PASSWORD
// 则静默丢失；MASTER_KEY 的 fail-fast 若晚于 AutoMigrate/SeedConfigParams，
// 「拒绝启动」发生在 schema 与种子已写进生产库之后。判据沿用本文件既有的偏移量
// 门写法，每步探针必须唯一，避免误命中函数定义或注释。
func TestSecretFilesLoadedBeforeDBAndRedis(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("读取 main.go: %v", err)
	}
	s := string(src)

	// LoadFiles 本体收在 secrets_boot.go 的 loadSecretFiles 里（便于单测与复用），
	// main.go 只保留调用点；两处一起判，删掉任一半都会红。
	helper, err := os.ReadFile("secrets_boot.go")
	if err != nil {
		t.Fatalf("读取 secrets_boot.go: %v", err)
	}
	if n := strings.Count(string(helper), "secrets.LoadFiles(dir)"); n != 1 {
		t.Fatalf("secrets_boot.go 里 secrets.LoadFiles(dir) 出现 %d 次，期望 1 次（密钥文件通道装配失效）", n)
	}

	steps := []struct {
		name  string
		probe string
	}{
		{"loadSecretFiles", "loadSecretFiles(secretsDir)"},
		{"secrets.InitFromEnv", "secrets.InitFromEnv()"},
		{"config.ReloadAppConfig", "config.ReloadAppConfig()"},
		{"requireDatabasePassword", "requireDatabasePassword(secretsDir)"},
		{"buildRedisClient", "redisClient := buildRedisClient()"},
		{"db.InitDB", "db.InitDB()"},
		{"db.AutoMigrate", "db.AutoMigrate()"},
		{"service.SeedConfigParams", "service.SeedConfigParams("},
	}
	prevAt, prevName := -1, ""
	for _, st := range steps {
		if n := strings.Count(s, st.probe); n != 1 {
			t.Fatalf("%s 探针在 main.go 中出现 %d 次，期望 1 次（启动顺序判据失效）", st.name, n)
		}
		at := strings.Index(s, st.probe)
		if prevAt >= 0 && at < prevAt {
			t.Errorf("%s(偏移 %d) 早于 %s(偏移 %d)：密钥文件必须在连接/schema 变更之前加载并校验",
				st.name, at, prevName, prevAt)
		}
		prevAt, prevName = at, st.name
	}
}

// TestNoStartupErrorRecommendsGinModeDebug（F-S113-02）启动错误提示不得再把
// GIN_MODE=debug 当作缺 MASTER_KEY 的降级开关。此前生产拒绝启动的那行日志恰好
// 教运维开 debug，而 debug 会同时启用伪造的商户 OAuth provider / capability
// 校验器并打印 SQL 参数——照着提示操作等于关掉治理并把凭据写进日志。
func TestNoStartupErrorRecommendsGinModeDebug(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("读取 cmd/api 目录: %v", err)
	}
	banned := []string{
		"GIN_MODE=debug 可临时降级",
		"设置 APP_ENV=development 或 GIN_MODE=debug",
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("读取 %s: %v", name, err)
		}
		for _, bad := range banned {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s 仍在启动错误提示里推荐 %q", name, bad)
			}
		}
	}
}
