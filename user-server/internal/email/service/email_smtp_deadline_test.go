// email_smtp_deadline_test.go F-S053-03：SMTP 对话必须有 deadline，
// 对端接上 TCP 后不说话时 deliver 必须在下限时间内失败，而不是永久占住排水槽位。
package email

import (
	"context"
	"net"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/mail"
)

func TestDialSMTPWithDeadlineStalledBanner(t *testing.T) {
	// 回环目标默认被 SSRF 闸门拒绝；这条用例只测 deadline，显式放行本机。
	t.Setenv(mail.EnvAllowLoopbackSMTP, "true")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("启动测试监听失败: %v", err)
	}
	defer func() { _ = ln.Close() }()

	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, derr := dialSMTPWithDeadline(ctx, &model.EmailSmtp{Server: "127.0.0.1", Port: port})
	elapsed := time.Since(start)

	if derr == nil {
		t.Fatal("对端只接受 TCP、不返回 SMTP banner 时必须超时失败")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("等待 %v 才失败，deadline 未生效（期望约 300ms）", elapsed)
	}

	select {
	case c := <-accepted:
		_ = c.Close()
	case <-time.After(time.Second):
	}
}
