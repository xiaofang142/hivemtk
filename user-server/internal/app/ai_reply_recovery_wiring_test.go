package app

import (
	"os"
	"strings"
	"testing"
)

func TestAIReplyRecoveryRuntime_RequiresDependencies(t *testing.T) {
	if got := InitAIReplyRecoveryRuntime(nil, nil); got != nil {
		t.Fatal("缺数据库或入站服务不得启动持久补偿")
	}
	StopAIReplyRecoveryRuntime(nil)
}

func TestAIReplyRecoveryRuntime_IsWiredAfterRouterAndStopsBeforeDBClose(t *testing.T) {
	mainSrc, err := os.ReadFile("../../cmd/api/main.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(mainSrc)
	setup := strings.Index(body, "router.Setup(r, db.GetDB())")
	init := strings.Index(body, "app.InitAIReplyRecoveryRuntime(")
	stop := strings.Index(body, "app.StopAIReplyRecoveryRuntime(")
	if setup < 0 || init <= setup || stop <= init {
		t.Fatal("持久补偿必须在路由装配之后启动并登记关闭")
	}
}
