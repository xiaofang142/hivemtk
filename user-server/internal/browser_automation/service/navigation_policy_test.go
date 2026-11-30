package service

// navigation_policy_test.go — F-S058-02 / T-P1-0112 回归锁。
//
// 被测的不变量只有一条：**任何一条通往 Chrome 的导航都先过目的地策略**。
//   - 创建/编辑/发布/执行四个入口对 task.url 与每个 open_tab target 同口径；
//   - 执行面在下发 open_tab 帧之前再复核一次（Brain 生成的 target 来自不可信页面）；
//   - cron 触发器没有自己的 URL，必须在创建/编辑时复核它挂载的任务；
//   - 唯一放行私网的出口是运维显式配置 BROWSER_ALLOW_PRIVATE_HOSTS。
//
// 用 IP 字面量与保留主机名做表驱动：这些判定不依赖 DNS，运行环境断网也能给出稳定结论。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/browser_automation/dto"
	"hivemtk-user/internal/browser_automation/model"
	barepo "hivemtk-user/internal/browser_automation/repository"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	navPolicyOwner    = uint(783311)
	navPolicyCronExpr = "0 0 1 1 *" // 每年 1 月 1 日：测试期间不会被真唤起
)

// navErrKind 把 ValidateNavigationURL 的返回值折成三类，便于表驱动断言
// 「拒绝的原因类别」而不去锁文案（文案会变，类别是契约）。
func navErrKind(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ErrPrivateDestination):
		return "private"
	case errors.Is(err, ErrInvalidURL):
		return "invalid"
	default:
		return "other: " + err.Error()
	}
}

// TestValidateNavigationURLPolicyMatrix 目的地策略的语法/保留段矩阵。
func TestValidateNavigationURLPolicyMatrix(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		// —— 合法公网 ——
		{"公网 https", "https://example.com/explore?x=1", "ok"},
		{"公网 http 端口", "http://example.com:8080/a/b", "ok"},
		{"公网 IP", "https://93.184.216.34/", "ok"},

		// —— 本机 / 私网 / 链路本地 / 元数据 ——
		{"环回 v4", "http://127.0.0.1:8204/health", "private"},
		{"环回 127/8", "http://127.9.9.9/", "private"},
		{"云元数据", "http://169.254.169.254/latest/meta-data/", "private"},
		{"链路本地", "http://169.254.1.1/", "private"},
		{"RFC1918 10/8", "http://10.1.2.3/x", "private"},
		{"RFC1918 172.16/12", "http://172.16.0.1/", "private"},
		{"RFC1918 192.168/16", "http://192.168.1.1/", "private"},
		{"CGNAT", "http://100.64.0.1/", "private"},
		{"未指定", "http://0.0.0.0:8200/", "private"},
		{"环回 v6", "http://[::1]:8200/", "private"},
		{"IPv4-mapped 环回", "http://[::ffff:127.0.0.1]/", "private"},
		{"IPv4-mapped 私网", "http://[::ffff:10.0.0.1]/", "private"},
		{"v6 唯一本地", "http://[fd00:ec2::254]/", "private"},
		{"v6 链路本地", "http://[fe80::1]/", "private"},

		// —— 主机名层面的保留段 ——
		{"localhost", "http://localhost:8204/", "private"},
		{"localhost 尾点", "http://localhost./", "private"},
		{"元数据主机名", "http://metadata.google.internal/", "private"},
		{"单标签主机名", "http://wiki/", "private"},
		{"私网后缀 .local", "http://printer.local/", "private"},
		{"私网后缀 .corp", "http://git.corp/", "private"},

		// —— inet_aton 数字歧义（浏览器与解析器可能各读各的）——
		{"十进制整数 IP", "http://2130706433/", "private"},
		{"八进制整数 IP", "http://017700000001/", "private"},
		{"十六进制整数 IP", "http://0x7f000001/", "private"},
		{"短写 127.1", "http://127.1/", "private"},
		{"混合短写 0x7f.1", "http://0x7f.1/", "private"},
		{"非法数字标签", "http://1.2.3.999/", "private"},
		{"超长数字", "http://999999999999/", "private"},
		{"尾点环回", "http://127.0.0.1./", "private"},

		// —— 语法/协议层 ——
		{"file 协议", "file:///etc/passwd", "invalid"},
		{"chrome 协议", "chrome://settings", "invalid"},
		{"javascript 协议", "javascript:alert(1)", "invalid"},
		{"无协议", "//example.com/x", "invalid"},
		{"空主机", "http:///path", "invalid"},
		{"空串", "   ", "invalid"},
		{"内嵌账号口令", "http://user:pass@example.com/", "invalid"},
		{"反斜杠主机", `http://example.com\127.0.0.1/`, "invalid"},
		{"控制字符", "http://example.com/\x00", "invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 每个用例都先清空白名单：判定必须由默认策略给出，不能借上一个用例的环境。
			t.Setenv(browserAllowPrivateHostsEnv, "")
			if got := navErrKind(ValidateNavigationURL(tc.raw)); got != tc.want {
				t.Fatalf("ValidateNavigationURL(%q) = %s, want %s", tc.raw, got, tc.want)
			}
		})
	}
}

// TestValidateNavigationURLAllowlist 运维白名单是唯一放行私网的出口，且只放行写明的目标。
func TestValidateNavigationURLAllowlist(t *testing.T) {
	cases := []struct {
		name    string
		allow   string
		raw     string
		wantErr bool
	}{
		{"精确 IP", "127.0.0.1", "http://127.0.0.1:8204/health", false},
		{"IP 带端口", "127.0.0.1:8204", "http://127.0.0.1:8204/health", false},
		{"CIDR", "10.0.0.0/8", "http://10.20.30.40/x", false},
		{"精确主机名", "localhost", "http://localhost:3000/", false},
		{"通配子域", "*.corp.example", "http://a.corp.example/", false},
		{"通配不匹配裸域", "*.corp.example", "http://corp.example/", false},
		{"白名单外仍拒绝", "127.0.0.1", "http://127.0.0.2/", true},
		{"元数据不受 IP 白名单放行", "10.0.0.0/8", "http://169.254.169.254/", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(browserAllowPrivateHostsEnv, tc.allow)
			err := ValidateNavigationURL(tc.raw)
			if tc.wantErr && err == nil {
				t.Fatalf("%s 下 %q 不该被放行", tc.allow, tc.raw)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("%s 下 %q 被误拒: %v", tc.allow, tc.raw, err)
			}
		})
	}
}

// TestTaskNavigationValidationCoversOpenTabTarget 创建面收口：task.url 与每个 open_tab target。
func TestTaskNavigationValidationCoversOpenTabTarget(t *testing.T) {
	cases := []struct {
		name      string
		url       string
		steps     string
		allow     string
		wantOK    bool
		wantParts []string
	}{
		{
			name:   "公网任务无编排",
			url:    "https://example.com/",
			wantOK: true,
		},
		{
			name:      "任务起始 URL 是环回",
			url:       "http://127.0.0.1:8204/",
			wantParts: []string{"起始 URL", "127.0.0.1"},
		},
		{
			name:      "open_tab target 是云元数据",
			url:       "https://example.com/",
			steps:     `[{"action":"open_tab","target":"http://169.254.169.254/latest/meta-data/"}]`,
			wantParts: []string{"第 1 步", "open_tab", "169.254.169.254"},
		},
		{
			name:      "open_tab target 是 file 协议",
			url:       "https://example.com/",
			steps:     `[{"action":"open_tab","target":"file:///etc/passwd"}]`,
			wantParts: []string{"第 1 步", "open_tab"},
		},
		{
			name:      "第 2 步 open_tab target 是内网",
			url:       "https://example.com/",
			steps:     `[{"action":"snapshot"},{"action":"open_tab","target":"http://10.0.0.5/admin"}]`,
			wantParts: []string{"第 2 步", "open_tab", "10.0.0.5"},
		},
		{
			name:   "open_tab 空 target 回退 task.url",
			url:    "https://example.com/",
			steps:  `[{"action":"open_tab"}]`,
			wantOK: true,
		},
		{
			name:   "公网 open_tab target",
			url:    "https://example.com/",
			steps:  `[{"action":"open_tab","target":"https://example.org/a"}]`,
			wantOK: true,
		},
		{
			// click 的 target 是选择器，不是导航面：不能因为文本里出现 http 就误拒。
			name:   "非 open_tab 的 target 不参与导航校验",
			url:    "https://example.com/",
			steps:  `[{"action":"click","target":"http://127.0.0.1"}]`,
			wantOK: true,
		},
		{
			name:      "编排 JSON 非法",
			url:       "https://example.com/",
			steps:     `[{"action":`,
			wantParts: []string{"steps JSON 解析失败"},
		},
		{
			name:   "白名单放行内网 open_tab",
			url:    "https://example.com/",
			steps:  `[{"action":"open_tab","target":"http://10.0.0.5/admin"}]`,
			allow:  "10.0.0.0/8",
			wantOK: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(browserAllowPrivateHostsEnv, tc.allow)
			task := &model.BrowserTask{Url: tc.url}
			if tc.steps != "" {
				task.Steps = datatypes.JSON(tc.steps)
			}
			err := validateTaskNavigation(task)
			if tc.wantOK {
				if err != nil {
					t.Fatalf("不该被拒: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("导航面非法却通过了校验")
			}
			var ii *InvalidInputError
			if !errors.As(err, &ii) {
				t.Fatalf("入口面错误必须是 InvalidInputError（controller 才能给 400），实得 %T: %v", err, err)
			}
			for _, part := range tc.wantParts {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("错误文案缺 %q，人无法定位到哪一项: %s", part, err.Error())
				}
			}
		})
	}
}

// newNavigationPolicySvcs 真实 DB 的 Task/Cron 服务（拒绝发生在写库之前，但正例要落库）。
func newNavigationPolicySvcs(t *testing.T) (*TaskService, *CronService, *gorm.DB, context.Context) {
	t.Helper()
	db := testutil.NewTestDB(t, &model.BrowserTask{}, &model.BrowserSession{}, &model.BrowserCronTrigger{})
	if db == nil {
		t.Fatal("测试库不可达：创建/编辑/触发器入口的拒绝结论无法判定（不 Skip）")
	}
	taskRepo := barepo.NewBrowserTaskRepositoryWithDB(db)
	cronSvc := NewCronService(barepo.NewBrowserCronTriggerRepositoryWithDB(db), taskRepo, nil)
	taskSvc := NewTaskService(taskRepo, barepo.NewBrowserSessionRepositoryWithDB(db), nil)
	taskSvc.SetTriggerRemover(cronSvc)
	return taskSvc, cronSvc, db, context.Background()
}

func clearNavigationPolicyRows(t *testing.T, db *gorm.DB, taskIDs ...uint) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		for _, id := range taskIDs {
			_ = db.WithContext(ctx).Unscoped().Delete(&model.BrowserCronTrigger{}, "task_id = ?", id)
			_ = db.WithContext(ctx).Unscoped().Delete(&model.BrowserTask{}, id)
		}
	})
}

// TestTaskCreateUpdateRejectsPrivateNavigation 创建/编辑入口都必须拒绝，并且库里的行不变。
func TestTaskCreateUpdateRejectsPrivateNavigation(t *testing.T) {
	t.Setenv(browserAllowPrivateHostsEnv, "")
	taskSvc, _, db, ctx := newNavigationPolicySvcs(t)

	// ① 创建：task.url 是环回 → 400 类错误，且没有落库。
	bad := &model.BrowserTask{
		Name: "nav-create-private", TaskType: "one_shot", Status: "draft",
		Url: "http://127.0.0.1:8204/", UserID: navPolicyOwner, Platform: "xiaohongshu", TimeoutSec: 120,
	}
	err := taskSvc.Create(ctx, navPolicyOwner, bad)
	if err == nil {
		t.Fatal("task.url 指向环回却被创建成功")
	}
	var ii *InvalidInputError
	if !errors.As(err, &ii) {
		t.Fatalf("创建面错误必须是 InvalidInputError，实得 %T: %v", err, err)
	}
	var count int64
	if e := db.WithContext(ctx).Model(&model.BrowserTask{}).Where("name = ?", "nav-create-private").Count(&count).Error; e != nil {
		t.Fatalf("回查创建结果失败: %v", e)
	}
	if count != 0 {
		t.Fatalf("被拒的创建仍然落库了 %d 行", count)
	}

	// ② 创建：task.url 公网但 open_tab target 是元数据 → 同样拒绝。
	badStep := &model.BrowserTask{
		Name: "nav-create-open-tab", TaskType: "one_shot", Status: "draft",
		Url: "https://example.com/", UserID: navPolicyOwner, Platform: "xiaohongshu", TimeoutSec: 120,
		Steps: datatypes.JSON(`[{"action":"open_tab","target":"http://169.254.169.254/latest/meta-data/"}]`),
	}
	if err := taskSvc.Create(ctx, navPolicyOwner, badStep); err == nil {
		t.Fatal("open_tab target 指向云元数据却被创建成功")
	} else if !strings.Contains(err.Error(), "open_tab") || !strings.Contains(err.Error(), "第 1 步") {
		t.Fatalf("错误文案没有点名哪一步的 open_tab: %v", err)
	}

	// ③ 编辑：先落一条公网任务，再把它改成内网 → 拒绝，且库里的 URL 保持公网。
	taskRepo := barepo.NewBrowserTaskRepositoryWithDB(db)
	seed := &model.BrowserTask{
		Name: "nav-update-private", TaskType: "one_shot", Status: "draft",
		Url: "https://example.com/", UserID: navPolicyOwner, Platform: "xiaohongshu", TimeoutSec: 120,
		Steps: datatypes.JSON(`[{"action":"open_tab"}]`),
	}
	if err := taskRepo.Create(ctx, seed); err != nil {
		t.Fatalf("种子任务落库失败: %v", err)
	}
	clearNavigationPolicyRows(t, db, seed.ID)

	if _, err := taskSvc.Update(ctx, seed.ID, navPolicyOwner, func(t *model.BrowserTask) error {
		t.Url = "http://169.254.169.254/latest/meta-data/"
		return nil
	}); err == nil {
		t.Fatal("编辑把 task.url 改成云元数据却成功了")
	} else if !errors.As(err, &ii) {
		t.Fatalf("编辑面错误必须是 InvalidInputError，实得 %T: %v", err, err)
	}
	var persisted model.BrowserTask
	if e := db.WithContext(ctx).First(&persisted, seed.ID).Error; e != nil {
		t.Fatalf("回读失败: %v", e)
	}
	if persisted.Url != "https://example.com/" {
		t.Fatalf("被拒的编辑污染了库: url=%q", persisted.Url)
	}

	// ④ 编辑：把 steps 里的 open_tab target 改成 file:// → 拒绝，库里的编排不变。
	if _, err := taskSvc.Update(ctx, seed.ID, navPolicyOwner, func(t *model.BrowserTask) error {
		t.Steps = datatypes.JSON(`[{"action":"open_tab","target":"file:///etc/passwd"}]`)
		return nil
	}); err == nil {
		t.Fatal("编辑把 open_tab target 改成 file:// 却成功了")
	}
	var afterSteps model.BrowserTask
	if e := db.WithContext(ctx).First(&afterSteps, seed.ID).Error; e != nil {
		t.Fatalf("回读失败: %v", e)
	}
	if strings.Contains(string(afterSteps.Steps), "file://") {
		t.Fatalf("被拒的编辑污染了编排: %s", string(afterSteps.Steps))
	}

	// ⑤ 正例：合法公网任务照常创建（策略不能把正常用法一起拦住）。
	okTask := &model.BrowserTask{
		Name: "nav-create-public", TaskType: "one_shot", Status: "draft",
		Url: "https://example.com/", UserID: navPolicyOwner, Platform: "xiaohongshu", TimeoutSec: 120,
	}
	if err := taskSvc.Create(ctx, navPolicyOwner, okTask); err != nil {
		t.Fatalf("合法公网任务被误拒: %v", err)
	}
	clearNavigationPolicyRows(t, db, okTask.ID)
}

// TestExecutorRefusesPrivateNavigationBeforeDispatch 执行面最后一道闸：未过策略就一帧都不发。
// 用零依赖的 Executor{}（hand 为 nil）证明：非法目标会在触碰 hand 之前返回——真发帧会 panic。
func TestExecutorRefusesPrivateNavigationBeforeDispatch(t *testing.T) {
	t.Setenv(browserAllowPrivateHostsEnv, "")
	exec := NewExecutor(NewHand(NewHostRegistry()), nil, nil, nil, nil)
	task := &model.BrowserTask{Url: "https://example.com/", UserID: navPolicyOwner}
	session := &model.BrowserSession{ID: 7, ChromeTabID: 3}

	// ① step.Target 是环回 → 拒绝，且文案说明「未下发任何帧」。
	seq := 0
	_, err := exec.dispatchStep(context.Background(), task, session,
		parsedStep{StepItem: dto.StepItem{Action: "open_tab", Target: "http://127.0.0.1:8204/health"}},
		&model.BrowserStep{}, &seq, nil)
	if err == nil {
		t.Fatal("executor 对环回 open_tab 没有报错")
	}
	if !errors.Is(err, ErrPrivateDestination) {
		t.Fatalf("executor 错误没有保留 ErrPrivateDestination（无法归因到策略）: %v", err)
	}
	if !strings.Contains(err.Error(), "未向扩展下发任何帧") {
		t.Fatalf("错误文案没有说明帧从未下发: %v", err)
	}
	if seq != 0 {
		t.Fatalf("被拒的导航推进了命令序号 seq=%d（说明已经准备发帧）", seq)
	}

	// ② step.Target 为空 → 回退 task.url，同样被拦（历史行/直改库的洞）。
	badTask := &model.BrowserTask{Url: "http://10.0.0.5/admin", UserID: navPolicyOwner}
	_, err = exec.dispatchStep(context.Background(), badTask, session,
		parsedStep{StepItem: dto.StepItem{Action: "open_tab"}}, &model.BrowserStep{}, &seq, nil)
	if err == nil || !errors.Is(err, ErrPrivateDestination) {
		t.Fatalf("task.url 回退路径未被策略拦住: %v", err)
	}

	// ③ 白名单放行后必须真的走到 Host 调用：无连接 → ErrHostOffline，而不是策略错误。
	t.Setenv(browserAllowPrivateHostsEnv, "127.0.0.1:8204")
	_, err = exec.dispatchStep(context.Background(), task, session,
		parsedStep{StepItem: dto.StepItem{Action: "open_tab", Target: "http://127.0.0.1:8204/health"}},
		&model.BrowserStep{}, &seq, nil)
	if errors.Is(err, ErrPrivateDestination) || strings.Contains(err.Error(), "导航目标未通过") {
		t.Fatalf("运维已显式放行，执行面仍按私网拒绝: %v", err)
	}
	if !errors.Is(err, ErrHostOffline) {
		t.Fatalf("放行后应走到 Host 调用（无连接 → ErrHostOffline），实得: %v", err)
	}
}

// TestCronTriggerRejectsPrivateNavigation 触发器没有自己的 URL：创建/编辑时复核挂载任务。
func TestCronTriggerRejectsPrivateNavigation(t *testing.T) {
	t.Setenv(browserAllowPrivateHostsEnv, "")
	_, cronSvc, db, ctx := newNavigationPolicySvcs(t)
	taskRepo := barepo.NewBrowserTaskRepositoryWithDB(db)
	cronRepo := barepo.NewBrowserCronTriggerRepositoryWithDB(db)

	// ① 创建触发器：任务的 task.url 已是内网 → 拒绝（不能把内网任务合法排上日程）。
	badTask := &model.BrowserTask{
		Name: "nav-cron-private", TaskType: "cron", Status: "ready",
		Url: "http://127.0.0.1:8204/", UserID: navPolicyOwner, Platform: "xiaohongshu", TimeoutSec: 120,
		Steps: datatypes.JSON(`[{"action":"open_tab"}]`),
	}
	if err := taskRepo.Create(ctx, badTask); err != nil {
		t.Fatalf("种子任务落库失败: %v", err)
	}
	clearNavigationPolicyRows(t, db, badTask.ID)
	if _, err := cronSvc.Create(ctx, navPolicyOwner, badTask.ID, navPolicyCronExpr, "", true); err == nil {
		t.Fatal("内网 URL 的任务被成功挂上定时触发器")
	} else {
		var ii *InvalidInputError
		if !errors.As(err, &ii) {
			t.Fatalf("触发器创建错误必须是 InvalidInputError（400），实得 %T: %v", err, err)
		}
	}

	// ② 编辑触发器：已有触发器指向内网任务（直改库形态）→ 拒绝推进。
	badTask2 := &model.BrowserTask{
		Name: "nav-cron-private-2", TaskType: "cron", Status: "ready",
		Url: "https://example.com/", UserID: navPolicyOwner, Platform: "xiaohongshu", TimeoutSec: 120,
		Steps: datatypes.JSON(`[{"action":"open_tab","target":"http://169.254.169.254/"}]`),
	}
	if err := taskRepo.Create(ctx, badTask2); err != nil {
		t.Fatalf("种子任务落库失败: %v", err)
	}
	clearNavigationPolicyRows(t, db, badTask2.ID)
	tr := &model.BrowserCronTrigger{TaskID: badTask2.ID, CronExpr: navPolicyCronExpr, Enabled: false}
	if err := cronRepo.Create(ctx, tr); err != nil {
		t.Fatalf("种子触发器落库失败: %v", err)
	}
	if _, err := cronSvc.Update(ctx, tr.ID, navPolicyOwner, "0 0 2 2 *", ""); err == nil {
		t.Fatal("编辑触发器时未复核任务的导航面（内网 open_tab target 被放行）")
	} else {
		var ii *InvalidInputError
		if !errors.As(err, &ii) {
			t.Fatalf("触发器编辑错误必须是 InvalidInputError（400），实得 %T: %v", err, err)
		}
	}
}

// TestValidateURLCompatEntry 兼容入口必须与策略同口径（旧调用点/外部包仍可能走 ValidateURL）。
func TestValidateURLCompatEntry(t *testing.T) {
	t.Setenv(browserAllowPrivateHostsEnv, "")
	if err := ValidateURL("http://169.254.169.254/"); !errors.Is(err, ErrPrivateDestination) {
		t.Fatalf("ValidateURL 未委托到导航策略: %v", err)
	}
	if err := ValidateURL("https://example.com/"); err != nil {
		t.Fatalf("公网 URL 被误拒: %v", err)
	}
}
