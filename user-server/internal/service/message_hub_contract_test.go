package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

// 源码守卫：任何 `messageHubRepo.Create(ctx, hub)` 直落库前必须先调
// normalizeHubBeforePersist。
//
// 背景：直落库路径绕过了 persistMessage 的全部收敛（visibility 推导、msg_type
// 归一、direction 兜底、Extra 初始化）。线上实测抖音 55 条里 35 条
// visibility='unknown'——群聊上下文授权因此全部 fail-closed。
//
// 这条守卫防止「以后新加一个渠道又忘了收敛」——忘一次就是一批 visibility
// 永远 unknown 的消息，而且不会报错。
func TestSourceGuard_DirectHubPersistMustNormalize(t *testing.T) {
	files, err := filepath.Glob("webhook_channel_*.go")
	if err != nil {
		t.Fatal(err)
	}
	const createCall = "s.messageHubRepo.Create(ctx, hub)"
	const normalizer = "normalizeHubBeforePersist(hub)"

	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, rerr := os.ReadFile(f)
		if rerr != nil {
			t.Fatalf("读 %s 失败: %v", f, rerr)
		}
		body := string(src)
		creates := strings.Count(body, createCall)
		if creates == 0 {
			continue
		}
		normalizes := strings.Count(body, normalizer)
		if normalizes < creates {
			t.Errorf("%s: 直落库 %d 处，但 normalizeHubBeforePersist 只有 %d 处——"+
				"漏掉的那几处会写进 visibility=unknown 的消息",
				f, creates, normalizes)
		}
		checked += creates
	}

	if checked == 0 {
		t.Skip("当前没有直落库点；若确实全部改走统一管线，本守卫可删除")
	}
	t.Logf("已校验 %d 处直落库点均先收敛", checked)
}

// normalizeHubBeforePersist 的行为契约。
func TestNormalizeHubBeforePersist(t *testing.T) {
	t.Run("群消息推导 member + audience", func(t *testing.T) {
		hub := &model.MessageHub{
			GroupCode: "Douyin ", // 带空格大写，测归一
			AccountID: "12",
			SenderID:  "u1",
			IsGroup:   true,
			GroupID:   "g-100",
			MsgType:   "text",
		}
		normalizeHubBeforePersist(hub)

		if hub.GroupCode != "douyin" {
			t.Errorf("Platform 应归一为 douyin，实际 %q", hub.GroupCode)
		}
		if hub.Visibility != model.VisibilityMember {
			t.Errorf("群消息 visibility 应为 member，实际 %q", hub.Visibility)
		}
		if len(hub.AudienceJSON) != 1 || hub.AudienceJSON[0] != "g-100" {
			t.Errorf("audience 应为 [g-100]，实际 %v", hub.AudienceJSON)
		}
		if hub.Direction != "inbound" {
			t.Errorf("Direction 应兜底 inbound，实际 %q", hub.Direction)
		}
		if hub.Extra == nil {
			t.Error("Extra 不应为 nil（下游会直接下标赋值）")
		}
	})

	t.Run("群消息缺 GroupID 时不得声称 member", func(t *testing.T) {
		hub := &model.MessageHub{GroupCode: "douyin", IsGroup: true, SenderID: "u1"}
		normalizeHubBeforePersist(hub)
		if hub.Visibility != model.VisibilityUnknown {
			t.Errorf("GroupID 空的群消息无法证明 audience，应保持 unknown，实际 %q", hub.Visibility)
		}
	})

	t.Run("私聊推导 public（与 event 版同口径）", func(t *testing.T) {
		hub := &model.MessageHub{GroupCode: "feishu", SenderID: "peer-1"}
		normalizeHubBeforePersist(hub)
		if hub.Visibility != model.VisibilityPublic {
			t.Errorf("私聊 visibility 应为 public（不是 direct），实际 %q", hub.Visibility)
		}
		if len(hub.AudienceJSON) != 1 || hub.AudienceJSON[0] != "peer-1" {
			t.Errorf("audience 应为 [peer-1]，实际 %v", hub.AudienceJSON)
		}
	})

	t.Run("已有 visibility 不被覆盖", func(t *testing.T) {
		hub := &model.MessageHub{
			GroupCode:  "douyin",
			IsGroup:    true,
			GroupID:    "g-1",
			SenderID:   "u1",
			Visibility: model.VisibilityPublic, // 显式声明
		}
		normalizeHubBeforePersist(hub)
		if hub.Visibility != model.VisibilityPublic {
			t.Errorf("显式 visibility 不应被覆盖，实际 %q", hub.Visibility)
		}
	})

	t.Run("MsgType 归一为词表值", func(t *testing.T) {
		// 企微官方叫 voice，中台叫 audio
		hub := &model.MessageHub{GroupCode: "wecom", MsgType: "voice", SenderID: "u1"}
		normalizeHubBeforePersist(hub)
		if hub.MsgType == "voice" {
			t.Error("voice 应被归一为词表值（中台叫 audio）")
		}
	})

	t.Run("空 MsgType 兜底 text", func(t *testing.T) {
		hub := &model.MessageHub{GroupCode: "douyin", SenderID: "u1"}
		normalizeHubBeforePersist(hub)
		if hub.MsgType != model.MsgTypeText {
			t.Errorf("空 MsgType 应为 text，实际 %q", hub.MsgType)
		}
	})

	t.Run("nil 不 panic", func(t *testing.T) {
		normalizeHubBeforePersist(nil) // 不应 panic
	})
}
