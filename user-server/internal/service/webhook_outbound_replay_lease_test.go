package service

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
)

func TestReplayLease_InvalidExecutionCannotCreateOutbound(t *testing.T) {
	for _, tc := range []struct {
		name         string
		changeStored func(*DelayedOutboundReply)
		changeCopy   func(*DelayedOutboundReply)
	}{
		{name: "合法租约"},
		{name: "过期令牌", changeCopy: func(r *DelayedOutboundReply) { r.ClaimToken = "obsolete" }},
		{name: "过期租约", changeStored: func(r *DelayedOutboundReply) { past := time.Now().Add(-time.Minute); r.LeaseUntil = &past }},
		{name: "缺期限", changeStored: func(r *DelayedOutboundReply) { r.LeaseUntil = nil }},
		{name: "缺认领时间", changeStored: func(r *DelayedOutboundReply) { r.ClaimedAt = nil }},
		{name: "未认领记录", changeStored: func(r *DelayedOutboundReply) { r.Status = model.DelayedStatusPending }},
		{name: "缺令牌", changeCopy: func(r *DelayedOutboundReply) { r.ClaimToken = "" }},
		{name: "已终态", changeStored: func(r *DelayedOutboundReply) { r.Status = model.DelayedStatusSent }},
		{name: "跨租户副本", changeCopy: func(r *DelayedOutboundReply) { r.TenantID = 19 }},
		{name: "错误账号", changeCopy: func(r *DelayedOutboundReply) { r.AccountID = "other-account" }},
		{name: "错误渠道", changeCopy: func(r *DelayedOutboundReply) { r.Platform = "xiaohongshu" }},
		{name: "错误会话", changeCopy: func(r *DelayedOutboundReply) { r.ConversationID = "other-conversation" }},
		{name: "错误发送者", changeCopy: func(r *DelayedOutboundReply) { r.SenderID = "other-customer" }},
		{name: "陈旧载荷", changeCopy: func(r *DelayedOutboundReply) { r.Content = "陈旧副本，不应发送" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := claimDelayedReplyForTest(t, ChannelDouyin, model.DelayedKindQuietHours)
			database, ctx := fixture.database, fixture.ctx
			stored, snapshot := *fixture.claim, *fixture.claim
			if tc.changeStored != nil {
				tc.changeStored(&stored)
				result := database.WithContext(ctx).Model(&stored).Select("status", "claimed_at", "lease_until").Updates(&stored)
				if result.Error != nil || result.RowsAffected != 1 {
					t.Fatalf("未能更新认领状态，行数 %d，错误 %v", result.RowsAffected, result.Error)
				}
			}
			if tc.changeCopy != nil {
				tc.changeCopy(&snapshot)
			}
			fixture.service.replayDelayedOutbound(ctx, &snapshot)
			var out []model.MessageHub
			if err := database.WithContext(ctx).Where("direction = ?", "outbound").Find(&out).Error; err != nil {
				t.Fatal(err)
			}
			if len(out) != 1 || out[0].ID != fixture.outbound.ID || out[0].Content != stored.Content {
				t.Fatal("重放只能复用原出站及正文")
			}
			got := fixture.storedTask(t)
			if tc.changeStored == nil && tc.changeCopy == nil {
				if fixture.sender.calls != 1 || fixture.sender.content[0] != stored.Content || quietHoursHeld(&out[0]) || got.Status != model.DelayedStatusSent {
					t.Fatalf("有效租约应交接原正文一次，实际状态 %s，调用 %d", got.Status, fixture.sender.calls)
				}
			} else {
				if fixture.sender.calls != 0 || !quietHoursHeld(&out[0]) || out[0].Status != OutboundStatusPending {
					t.Fatal("无效执行不得发送或解除隔离")
				}
				if got.Status != stored.Status || got.ClaimToken != stored.ClaimToken || got.Attempts != stored.Attempts || got.SentAt != nil {
					t.Fatal("拒绝旧执行不得改写当前持有者或终态")
				}
			}
			var retries int64
			if err := database.WithContext(ctx).Model(&DelayedOutboundReply{}).Where("kind = ?", model.DelayedKindSendRetry).Count(&retries).Error; err != nil {
				t.Fatal(err)
			}
			if retries != 0 {
				t.Fatal("拒绝租约不得启动新的自动重试")
			}
		})
	}
}

func TestReplayLease_ReadMustRemainValidAtExecution(t *testing.T) {
	for _, fault := range []bool{false, true} {
		name := "查询期间租约到期"
		if fault {
			name = "租约查询故障"
		}
		t.Run(name, func(t *testing.T) {
			fixture := claimDelayedReplyForTest(t, ChannelDouyin, model.DelayedKindQuietHours)
			database, ctx, rec := fixture.database, fixture.ctx, fixture.claim
			calls := 0
			callbackName := "test:replay-lease-read"
			if err := database.Callback().Query().After("gorm:query").Register(callbackName, func(tx *gorm.DB) {
				current, ok := tx.Statement.Dest.(*model.DelayedOutboundReply)
				if !ok || tx.RowsAffected != 1 || current.ID != rec.ID || current.ClaimToken != rec.ClaimToken {
					return
				}
				calls++
				if fault {
					tx.AddError(errors.New("合成读取故障"))
					return
				}
				expired := time.Now().Add(-time.Nanosecond)
				current.LeaseUntil = &expired
			}); err != nil {
				t.Fatal(err)
			}
			fixture.service.replayDelayedOutbound(ctx, rec)
			if err := database.Callback().Query().Remove(callbackName); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("必须实际经过一次租约查询：%d", calls)
			}
			var count int64
			if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("direction = ?", "outbound").Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			row := readOutboundParityRow(t, database, ChannelDouyin, rec.CorrelationID)
			if count != 1 || row.ID != fixture.outbound.ID || !quietHoursHeld(row) || fixture.sender.calls != 0 {
				t.Fatal("读取失败或返回时失效的租约应保留原隔离行且不发送")
			}
			var stored DelayedOutboundReply
			if err := database.WithContext(ctx).First(&stored, rec.ID).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Status != model.DelayedStatusSending || stored.SentAt != nil || stored.Attempts != 0 {
				t.Fatal("拒绝执行不得改写任务或追加预算")
			}
		})
	}
}
