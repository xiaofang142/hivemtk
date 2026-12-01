package service

import (
	"errors"
	"fmt"
	neturl "net/url"
	"os"
	"strings"
	"testing"
)

const (
	svcRedactTGToken = "987654321:AAFservice-layer-token-value"
	svcRedactTGURL   = "https://api.telegram.org/bot" + svcRedactTGToken + "/sendMessage"
)

func TestRedactChannelErrTelegramToken(t *testing.T) {
	inner := &neturl.Error{
		Op:  "Post",
		URL: svcRedactTGURL,
		Err: errors.New("dial tcp 149.154.167.220:443: i/o timeout"),
	}
	// service 层实际拿到的往往还是被上游再包过一层的错误（sendSingle/callMethod）。
	wrapped := fmt.Errorf("tg send: %w", inner)

	got := redactChannelErr(wrapped)
	if got == nil {
		t.Fatal("非 nil 错误不应返回 nil")
	}
	if strings.Contains(got.Error(), svcRedactTGToken) {
		t.Fatalf("service 日志入口泄漏 bot token: %q", got.Error())
	}
	for _, want := range []string{"api.telegram.org", "/botREDACTED/sendMessage", "i/o timeout", "tg send:"} {
		if !strings.Contains(got.Error(), want) {
			t.Errorf("脱敏后丢了诊断信息 %q: %q", want, got.Error())
		}
	}
	// 脱敏不能改变错误归类：底层 *url.Error 仍应可被 errors.As 找到。
	var ue *neturl.Error
	if !errors.As(got, &ue) {
		t.Errorf("脱敏后错误链断裂: %q", got.Error())
	}
}

func TestRedactChannelErrWeComQuery(t *testing.T) {
	raw := "https://qyapi.weixin.qq.com/cgi-bin/kf/send_msg?access_token=SECRET-wecom&debug=1"
	err := &neturl.Error{Op: "Post", URL: raw, Err: errors.New("EOF")}
	got := redactChannelErr(err)
	if strings.Contains(got.Error(), "SECRET-wecom") {
		t.Fatalf("service 日志入口泄漏 access_token: %q", got.Error())
	}
	if !strings.Contains(got.Error(), "access_token=REDACTED") || !strings.Contains(got.Error(), "debug=1") {
		t.Errorf("脱敏应保留键名与非敏感参数: %q", got.Error())
	}
}

func TestRedactChannelErrNoSecretUnchanged(t *testing.T) {
	plain := errors.New("db connection reset")
	if got := redactChannelErr(plain); got != plain {
		t.Errorf("无秘密错误应原样返回，得到 %v", got)
	}
	if got := redactChannelErr(nil); got != nil {
		t.Errorf("nil 应原样返回，得到 %v", got)
	}
	// 纯文本形式的错误串（没有 *url.Error）也要被文本规则兜住。
	text := fmt.Errorf("tg send: %s", svcRedactTGToken)
	if got := redactChannelErr(text); strings.Contains(got.Error(), svcRedactTGToken) {
		t.Errorf("裸 token 文本未被脱敏: %q", got.Error())
	}
}

// TestServiceChannelLogsUseRedactChannelErr 是审计建议的 grep 门禁：这些日志点直接
// 记录渠道客户端返回的错误（*url.Error 会带 bot token），必须经过 redactChannelErr。
// 用源码断言而不是运行时日志捕获，是因为这些支路都要求真实仓储/客户端装配；
// 而漏掉一处的风险正好是"新增/改写日志语句时忘了脱敏"，源码门禁最贴近这个风险。
func TestServiceChannelLogsUseRedactChannelErr(t *testing.T) {
	files := []string{
		"telegram_gate.go",
		"telegram_media.go",
		"telegram_lead_outreach.go",
	}
	markers := map[string][]string{
		"telegram_gate.go": {
			"私聊引导未达（用户尚未与 Bot 交互，属预期）",
			"禁言失败（已入补偿队列，清扫器将重试）",
			"群内验证提示发送失败（已入补偿队列，清扫器将补发）",
			"放行失败",
			"approve 失败（可能已加入）",
			"私聊回复失败",
			"特权发言人判定失败（getChatMember 打不通，继续按未验证处理）",
			"补偿禁言失败",
			"补偿提示发送失败",
			"decline 超时申请失败",
			"踢出超时成员失败",
			"解除拉黑失败（仍为拉黑状态，用户无法再次加入）",
		},
		"telegram_media.go": {
			"媒体下载失败（占位符保留）",
		},
		"telegram_lead_outreach.go": {
			"私信发送失败",
		},
	}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", name, err)
		}
		src := string(data)
		for _, marker := range markers[name] {
			assertLogLineRedacted(t, name, src, marker)
		}
	}
}

// assertLogLineRedacted 找到包含 marker 的日志语句（可能跨行），断言其参数经过
// redactChannelErr。语句起点取 marker 之前最近的 "logger."，终点取其后下一条
// logger 调用之前，避免把下一条语句的脱敏误算到本条的账上。
func assertLogLineRedacted(t *testing.T, file, src, marker string) {
	t.Helper()
	idx := strings.Index(src, marker)
	if idx < 0 {
		t.Fatalf("%s 中找不到日志文案 %q（文案被改？请同步更新门禁列表）", file, marker)
	}
	start := strings.LastIndex(src[:idx], "logger.")
	if start < 0 {
		t.Fatalf("%s 中 %q 前找不到 logger. 调用", file, marker)
	}
	end := len(src)
	if next := strings.Index(src[start+len("logger."):], "logger."); next >= 0 {
		end = start + len("logger.") + next
	}
	stmt := src[start:end]
	if !strings.Contains(stmt, "redactChannelErr(") {
		t.Errorf("%s 的日志 %q 未经 redactChannelErr 脱敏，渠道错误可能带 token 落盘", file, marker)
	}
}
