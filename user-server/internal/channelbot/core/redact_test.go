package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"strings"
	"testing"
)

const (
	tgTestToken  = "123456789:AAHtest-token-_value"
	tgTestURL    = "https://api.telegram.org/bot" + tgTestToken + "/sendMessage"
	tgTestFile   = "https://api.telegram.org/file/bot" + tgTestToken + "/documents/file_1.pdf"
	wecomTestURL = "https://qyapi.weixin.qq.com/cgi-bin/kf/sync_msg?access_token=SECRET-wecom-token&cursor=abc"
)

func TestRedactURL(t *testing.T) {
	cases := []struct {
		name        string
		in          string
		mustNotHave []string
		mustHave    []string
		wantSame    bool
	}{
		{
			name:        "telegram bot token in path",
			in:          tgTestURL,
			mustNotHave: []string{tgTestToken},
			mustHave:    []string{"https://api.telegram.org/", "/botREDACTED/sendMessage"},
		},
		{
			name:        "telegram file download path",
			in:          tgTestFile,
			mustNotHave: []string{tgTestToken},
			mustHave:    []string{"/file/botREDACTED/documents/file_1.pdf"},
		},
		{
			name:        "wecom access_token in query",
			in:          wecomTestURL,
			mustNotHave: []string{"SECRET-wecom-token"},
			mustHave:    []string{"access_token=REDACTED", "cursor=abc"},
		},
		{
			name:        "multiple sensitive query keys",
			in:          "https://example.com/cb?token=tok-123456&client_secret=cs-123456&api_key=ak-123456&limit=5",
			mustNotHave: []string{"tok-123456", "cs-123456", "ak-123456"},
			mustHave:    []string{"token=REDACTED", "client_secret=REDACTED", "api_key=REDACTED", "limit=5"},
		},
		{
			name:        "userinfo password",
			in:          "https://bot:pass-123456@example.com/hook",
			mustNotHave: []string{"pass-123456"},
			mustHave:    []string{"bot:REDACTED@example.com"},
		},
		{
			name:     "no secret is returned verbatim",
			in:       "https://slack.com/api/chat.postMessage?limit=1",
			wantSame: true,
		},
		{
			name:     "empty stays empty",
			in:       "",
			wantSame: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactURL(tc.in)
			if tc.wantSame && got != tc.in {
				t.Fatalf("RedactURL(%q) 改动了无秘密 URL: %q", tc.in, got)
			}
			for _, secret := range tc.mustNotHave {
				if strings.Contains(got, secret) {
					t.Errorf("RedactURL(%q) 泄漏 %q: %q", tc.in, secret, got)
				}
			}
			for _, want := range tc.mustHave {
				if !strings.Contains(got, want) {
					t.Errorf("RedactURL(%q) 缺少诊断信息 %q: %q", tc.in, want, got)
				}
			}
			if again := RedactURL(got); again != got {
				t.Errorf("RedactURL 不幂等: first=%q second=%q", got, again)
			}
		})
	}
}

func TestRedactText(t *testing.T) {
	// 前置条件：标准库 *url.Error 的消息确实会带完整 URL（含 token）。
	if !strings.Contains(fmt.Sprintf("%v", &neturl.Error{Op: "Post", URL: tgTestURL}), tgTestToken) {
		t.Fatal("前置条件不成立：url.Error 的消息应包含原始 token")
	}

	got := RedactText(fmt.Sprintf("%v", &neturl.Error{
		Op:  "Post",
		URL: tgTestURL,
		Err: errors.New("dial tcp 149.154.167.220:443: i/o timeout"),
	}))
	if strings.Contains(got, tgTestToken) {
		t.Errorf("RedactText 泄漏 bot token: %q", got)
	}
	for _, want := range []string{"Post", "api.telegram.org", "/botREDACTED/sendMessage", "i/o timeout"} {
		if !strings.Contains(got, want) {
			t.Errorf("RedactText 丢了诊断信息 %q: %q", want, got)
		}
	}

	encodedQuery := `Post "https://qyapi.weixin.qq.com/cgi-bin/kf/sync_msg?access_token=abc%2Fdef%3Dghi&cursor=1": EOF`
	got = RedactText(encodedQuery)
	if strings.Contains(got, "abc%2Fdef%3Dghi") {
		t.Errorf("RedactText 泄漏 URL 编码后的 access_token: %q", got)
	}
	if !strings.Contains(got, "access_token=REDACTED") || !strings.Contains(got, "cursor=1") {
		t.Errorf("RedactText 应保留键名与非敏感参数: %q", got)
	}

	// 普通路径里的 /bot 前缀不是凭证，不能被误伤（否则日志可读性被无谓破坏）。
	plain := "GET https://example.com/bottom/navigation 404"
	if got := RedactText(plain); got != plain {
		t.Errorf("RedactText 误伤普通路径: in=%q out=%q", plain, got)
	}
}

func TestRedactErrorPreservesChainAndIdentity(t *testing.T) {
	sentinel := errors.New("sentinel transport error")
	urlErr := &neturl.Error{Op: "Post", URL: tgTestURL, Err: fmt.Errorf("dial: %w", sentinel)}

	got := RedactError(urlErr)
	if got == nil {
		t.Fatal("非 nil 错误不应返回 nil")
	}
	if strings.Contains(got.Error(), tgTestToken) {
		t.Errorf("RedactError 泄漏 bot token: %q", got.Error())
	}
	if !strings.Contains(got.Error(), "api.telegram.org") || !strings.Contains(got.Error(), "dial") {
		t.Errorf("RedactError 丢了诊断信息: %q", got.Error())
	}
	if !errors.Is(got, sentinel) {
		t.Error("脱敏包装后 errors.Is 失效（底层错误链断了）")
	}
	var back *neturl.Error
	if !errors.As(got, &back) {
		t.Error("脱敏包装后 errors.As 失效（*url.Error 分类不可用）")
	}
	if back != urlErr {
		t.Error("errors.As 应拿回原始 *url.Error")
	}
	if again := RedactError(got); again != got {
		t.Errorf("RedactError 不幂等：重复包装 %T", again)
	}

	// 无秘密时原样返回（调用方常用指针/错误文本判等，不该被无谓换壳）。
	clean := errors.New("plain failure")
	if got := RedactError(clean); got != clean {
		t.Errorf("无秘密错误应原样返回，得到 %v", got)
	}
	if got := RedactError(nil); got != nil {
		t.Errorf("nil 应原样返回，得到 %v", got)
	}
}

func TestRedactErrorBareSecretAndWeComQuery(t *testing.T) {
	// 少数上游只把 token 本身放进消息（不带 URL）——已知 rawURL 时也要能抹掉。
	bare := fmt.Errorf("tg send: %s", tgTestToken)
	got := RedactError(bare, tgTestURL)
	if strings.Contains(got.Error(), tgTestToken) {
		t.Errorf("裸 token 未被脱敏: %q", got.Error())
	}
	if !strings.Contains(got.Error(), "tg send:") {
		t.Errorf("裸 token 脱敏不应吞掉上下文: %q", got.Error())
	}

	wecom := fmt.Errorf("wecom sync: %w", &neturl.Error{Op: "Post", URL: wecomTestURL, Err: errors.New("EOF")})
	got = RedactError(wecom)
	if strings.Contains(got.Error(), "SECRET-wecom-token") {
		t.Errorf("企业微信 access_token 未被脱敏: %q", got.Error())
	}
	if !strings.Contains(got.Error(), "access_token=REDACTED") || !strings.Contains(got.Error(), "cursor=abc") {
		t.Errorf("脱敏应保留 query 键名与非敏感值: %q", got.Error())
	}
}

func TestDoJSONRedactsTransportErrorsAtBoundary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	base := srv.URL
	srv.Close() // 端口已关：一定会得到传输层 *url.Error

	bc := NewBaseClient(WithBaseURL(base))
	cases := []struct {
		name   string
		target string
		secret string
	}{
		{"telegram path token", base + "/bot" + tgTestToken + "/sendMessage", tgTestToken},
		{"wecom query token", base + "/cgi-bin/kf/sync_msg?access_token=SECRET-wecom-token", "SECRET-wecom-token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := bc.DoJSON(context.Background(), http.MethodPost, tc.target, nil, nil)
			if err == nil {
				t.Fatal("期望传输层错误")
			}
			if strings.Contains(err.Error(), tc.secret) {
				t.Fatalf("DoJSON 错误串泄漏凭证: %q", err.Error())
			}
			if !strings.Contains(err.Error(), "core: do request") {
				t.Errorf("DoJSON 应保留错误边界上下文: %q", err.Error())
			}
			if !strings.Contains(err.Error(), base) {
				t.Errorf("DoJSON 应保留目标 host 便于定位: %q", err.Error())
			}
			var ue *neturl.Error
			if !errors.As(err, &ue) {
				t.Errorf("DoJSON 脱敏后应保留 *url.Error 链: %q", err.Error())
			}

			// 旧实现的泄漏证据：同样错误按修复前的写法格式化，token 必然出现。
			// 这条断言把缺陷形态钉在测试里，防止有人把 RedactError 从边界上挪走。
			legacy := fmt.Errorf("core: do request: %w", ue)
			if !strings.Contains(legacy.Error(), tc.secret) {
				t.Fatalf("前置条件不成立：旧写法应泄漏凭证，得到 %q", legacy.Error())
			}
		})
	}
}

func TestDoJSONRedactsInvalidRequestURL(t *testing.T) {
	// URL 解析失败的错误文本同样包含原始 URL（http.NewRequest 会回显）。
	target := "http://127.0.0.1:1/bot" + tgTestToken + "/send%zz"
	bc := NewBaseClient()
	_, _, err := bc.DoJSON(context.Background(), http.MethodPost, target, nil, nil)
	if err == nil {
		t.Fatal("非法 URL 应报错")
	}
	if strings.Contains(err.Error(), tgTestToken) {
		t.Errorf("new request 错误串泄漏 bot token: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "core: new request") {
		t.Errorf("应保留 core: new request 上下文: %q", err.Error())
	}
}
