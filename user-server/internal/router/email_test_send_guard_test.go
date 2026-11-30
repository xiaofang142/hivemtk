package router

// F-S034-02 的路由档位锁（BFLA）：`POST /api/email/test-send` 会以租户 SMTP 域
// 发出**任意 HTML 邮件**。若挂回登录级 doReg，任意登录用户（不只是管理员）都能
// 经这个前端兼容别名滥用发信通道，故必须钉在 doRegAdmin 上。
//
// 这里沿用仓内「读源码 + 字符串/正则判据」的守卫风格（见
// browser_host_token_route_test.go / geo_routes_shape_test.go）：这条别名装配
// 需要真 DB 与完整控制器，起整条引擎的代价远大于本用例要锁的事实——唯一判据
// 就是注册行用的注册函数。用 `doReg\(` 而非 `doReg` 做子串，避免 doRegAdmin
// 的前缀把登录级注册误判成不存在。
//
// 控制器侧还有收件人上限/退订检查/按操作者限流（见 EmailGapController.TestSend），
// 但那是第二道门；本用例锁的是第一道门——路由档位。

import (
	"os"
	"regexp"
	"testing"
)

func TestEmailTestSendGuardIsAdminTier(t *testing.T) {
	b, err := os.ReadFile("frontend_aliases.go")
	if err != nil {
		t.Fatalf("读 frontend_aliases.go 失败，档位锁失效即视同红: %v", err)
	}
	src := string(b)

	adminReg := regexp.MustCompile(`doRegAdmin\(\s*"POST"\s*,\s*"/email/test-send"`)
	if got := len(adminReg.FindAllStringIndex(src, -1)); got != 1 {
		t.Errorf("POST /email/test-send 应有且仅有一条 doRegAdmin 注册，实际 %d 条（F-S034-02：任意登录用户可用租户 SMTP 发任意 HTML 邮件）", got)
	}

	// doRegAdmin 不会被下面这条命中：`doReg` 后必须紧跟 `(`。
	loginReg := regexp.MustCompile(`doReg\(\s*"POST"\s*,\s*"/email/test-send"`)
	if loc := loginReg.FindStringIndex(src); loc != nil {
		t.Errorf("frontend_aliases.go 出现登录级 doReg(\"POST\", \"/email/test-send\") 注册：任意登录用户可用租户 SMTP 发任意 HTML 邮件（F-S034-02）")
	}
}
