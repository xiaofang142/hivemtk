package app

import (
	"os"
	"strings"
	"testing"
)

func TestVisitorIngressOutboxRuntime_RequiresDependencies(t *testing.T) {
	if got := InitVisitorIngressOutboxRuntime(nil, nil); got != nil {
		t.Fatal("缺数据库或入站服务不得启动后台重试")
	}
	StopVisitorIngressOutboxRuntime(nil)
}

func TestVisitorIngressOutboxRuntime_IsWiredAfterRouterAndStopsBeforeDBClose(t *testing.T) {
	mainSrc, err := os.ReadFile("../../cmd/api/main.go")
	if err != nil {
		t.Fatal(err)
	}
	chatSrc, err := os.ReadFile("../router/chat_routes.go")
	if err != nil {
		t.Fatal(err)
	}
	chat := string(chatSrc)
	if !strings.Contains(chat, "SetIngressOutbox(") || !strings.Contains(chat, "NewVisitorIngressOutboxRepository(") {
		t.Fatal("公开聊天路由必须注入持久 outbox")
	}
	body := string(mainSrc)
	setup := strings.Index(body, "router.Setup(r, db.GetDB())")
	init := strings.Index(body, "app.InitVisitorIngressOutboxRuntime(")
	stop := strings.Index(body, "app.StopVisitorIngressOutboxRuntime(")
	if setup < 0 || init <= setup || stop <= init {
		t.Fatal("持久重试必须在路由装配之后启动并登记关闭")
	}
}
