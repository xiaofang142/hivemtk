package service

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

// visitorAccountKey 是 web_embed 身份统一的关键接线点。
//
// 断言三件事：
//  1. 有 linked_account_id 时返回十进制串（channel_accounts.id）
//  2. 缺失时**报错**，不回落 chat_channels.channel_id（UUID）
//  3. 返回的键与 chat_channels.channel_id 不同——两者是不同 ID 空间
func TestVisitorAccountKey(t *testing.T) {
	svc := &VisitorChatService{}
	linked := uint(42)

	t.Run("有账号时返回数字ID", func(t *testing.T) {
		ch := &model.ChatChannel{
			ChannelID:       "0f2b1c3d-aaaa-bbbb-cccc-1234567890ab",
			LinkedAccountID: &linked,
		}
		got, err := svc.visitorAccountKey(context.Background(), ch)
		if err != nil {
			t.Fatalf("不应报错: %v", err)
		}
		if got != "42" {
			t.Errorf("应返回 channel_accounts.id=42，实际 %q", got)
		}
		if got == ch.ChannelID {
			t.Error("返回了 UUID，说明仍在用 chat_channels.channel_id 做身份键")
		}
	})

	t.Run("缺账号时报错不回落", func(t *testing.T) {
		ch := &model.ChatChannel{ChannelID: "0f2b1c3d-aaaa-bbbb-cccc-1234567890ab"}
		_, err := svc.visitorAccountKey(context.Background(), ch)
		if err == nil {
			t.Fatal("缺 linked_account_id 必须报错：回落 UUID 会让「没跑迁移」伪装成一切正常")
		}
		if !strings.Contains(err.Error(), "linked_account_id") {
			t.Errorf("错误信息应点名 linked_account_id，实际: %v", err)
		}
	})

	t.Run("nil 渠道报错", func(t *testing.T) {
		if _, err := svc.visitorAccountKey(context.Background(), nil); err == nil {
			t.Fatal("nil 渠道必须报错")
		}
	})

	t.Run("零值账号视为缺失", func(t *testing.T) {
		zero := uint(0)
		ch := &model.ChatChannel{ChannelID: "uuid", LinkedAccountID: &zero}
		if _, err := svc.visitorAccountKey(context.Background(), ch); err == nil {
			t.Fatal("linked_account_id=0 必须视为缺失（否则会写 account_id=\"0\"）")
		}
	})
}
