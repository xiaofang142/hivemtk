package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readServiceSource 读 service 包内的源码文件。
func readServiceSource(t *testing.T, name string) (string, error) {
	t.Helper()
	b, err := os.ReadFile(name)
	return string(b), err
}

// readAnySource 按相对 service 包的路径读源码。
func readAnySource(t *testing.T, rel string) (string, error) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", rel))
	return string(b), err
}

// 源码守卫：落库不得回落 "default"。
//
// 背景：persistMessage 与 persistHistoryMessage 曾写 `accountID := "default"`，
// 链路漏填 account_id 时消息会静默落进一个叫 default 的假账号——查不出归属，
// 也无法用识别码解析回真实账号。走 MessageEvent 的三条链路都已显式提供，
// 这个回落是纯兜底，按「不允许其他任何逻辑」必须去掉。
func TestSourceGuard_NoDefaultAccountFallback(t *testing.T) {
	src, err := readServiceSource(t, "inbox_ingress_persist.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(src, `accountID := "default"`) {
		t.Error(`inbox_ingress_persist.go 仍有 accountID := "default" 回落：漏填会静默写假账号`)
	}
	// 正向断言：必须有拒绝分支，否则「移除回落」可能只是把默认值换了个名字
	if !strings.Contains(src, "event missing account_id") {
		t.Error("缺少「未提供 account_id」的拒绝分支")
	}
	// 两条路径都要处理：实时落库拒绝、历史落库跳过
	if n := strings.Count(src, "禁止回落 default"); n < 2 {
		t.Errorf("应有两处移除说明（实时+历史），实际 %d 处", n)
	}
}

// 源码守卫：走 MessageEvent 的三条链路必须显式提供 account_id。
//
// **Webhook 不在其中**：它不构造 MessageEvent，而是直接 `hubRepo.Create(hub)`
// 把 model.MessageHub 落库（AccountID 来自回调 URL 的路径参数）。
// 把它列进来是误判——它压根不经过 persistMessage 的 account_id 取值逻辑。
//
// 这条守卫防止「移除回落」之后某条链路变成永远落不了库：
// 只要有链路不写 Extra["account_id"]，改成报错后它就会静默丢消息。
func TestSourceGuard_MessageEventChannelsProvideAccountID(t *testing.T) {
	targets := map[string]string{
		"bridge/handler_http.go":  "Bridge",
		"service/sagex_upload.go": "SageX",
		"service/chat_visitor.go": "WebEmbed",
	}
	for path, name := range targets {
		src, err := readAnySource(t, path)
		if err != nil {
			t.Errorf("%s: 读文件失败: %v", name, err)
			continue
		}
		if !strings.Contains(src, `"account_id"`) {
			t.Errorf("%s 链路未写 Extra[account_id]：去掉 default 回落后它会丢消息", name)
		}
	}

	// 反向守卫：Webhook 确实走直落路径（说明它不依赖 MessageEvent 的 account_id 契约）
	wh, err := readAnySource(t, "service/webhook_channel_telegram.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(wh, "messageHubRepo.Create(") {
		t.Error("Webhook 渠道未直接落 message_hub：若改走 MessageEvent 则必须补写 Extra[account_id]")
	}
}
