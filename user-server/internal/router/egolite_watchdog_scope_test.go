package router

import (
	"os"
	"strings"
	"testing"
)

// F-S061-02 回归（静态判据）：看门狗/留存后台循环是全租户扫描，必须在
// tenant.WithSystemScope(ctx) 内执行，且错误不得被 `_, _` 丢弃。
// 扫描周期与流程保持原样，这里只钉作用域与错误出声两条语义。

func TestEgoWatchdogUsesSystemScope(t *testing.T) {
	src, err := os.ReadFile("egolite_routes.go")
	if err != nil {
		t.Fatalf("读 egelite_routes.go 失败: %v", err)
	}
	text := string(src)
	start := strings.Index(text, `utils.SafeGo(context.Background(), "egolite.watchdog"`)
	if start < 0 {
		t.Fatal("找不到 watchdog 长驻循环起点")
	}
	end := strings.Index(text[start:], "eg := auth.Group(\"/egolite\")")
	if end < 0 {
		t.Fatal("找不到 watchdog 段终点")
	}
	seg := text[start : start+end]

	for _, forbidden := range []string{
		"_, _ = execSvc.WatchdogSweep",
		"_, _ = sessionSvc.WatchdogSweep",
	} {
		if strings.Contains(seg, forbidden) {
			t.Fatalf("watchdog 段不该丢弃错误: %q", forbidden)
		}
	}
	for _, required := range []string{
		"tenant.WithSystemScope(ctx)",
		"execSvc.WatchdogSweep(ctx)",
		"sessionSvc.WatchdogSweep(ctx)",
		"egolite.RetentionSweep(tctx, gormDB, days)",
		"logger.Warnf",
	} {
		if !strings.Contains(seg, required) {
			t.Fatalf("watchdog 段缺少 %q", required)
		}
	}
}
