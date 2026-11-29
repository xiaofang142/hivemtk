package app

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestMain 测试包级环境预设：
// REACH_DISABLE_QUIET_HOURS=true 禁用触达 quiet hours 守卫（22:00-8:00 CST），
// 否则夜间跑 E2E 触达测试时所有发送被延迟入队导致断言失败（时间依赖 flaky）。
func TestMain(m *testing.M) {
	os.Setenv("REACH_DISABLE_QUIET_HOURS", "true")
	code := m.Run()
	// F-S040-02：本包多个用例直接调 NewReachToolDepsWithAdapter，每个测试库都会
	// 起一个持久 quiet 延迟队列派发器；不在退出前停掉，DB cleanup 之后它们会每秒
	// 刷 "[R-4] ... sql: database is closed"。这里统一收口（生产侧见 main.go）。
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	StopReachQuietDispatchers(stopCtx)
	cancel()
	os.Exit(code)
}
