package service

import (
	"encoding/json"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"

	"github.com/stretchr/testify/require"
)

func TestWebhookAIResult_QuietHoursIsDeferredWithoutBridgeEnqueue(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		quiet  bool
		result HandleResult
	}{
		{"answer", true, HandleResult{AIReplied: true, Reply: "合成答复", SessionID: "quiet-session"}},
		{"handoff", true, HandleResult{Transferred: true, TransferNotice: "合成转接通知", SessionID: "quiet-session"}},
		{"queued", false, HandleResult{AIReplied: true, Reply: "合成正常答复", SessionID: "normal-session"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			useLegacyBridgeFixture(t)
			t.Cleanup(DisableAIQuietHoursForTest(false))
			database := outboundParityDB(t)
			require.NoError(t, database.AutoMigrate(&model.MessageTrace{}))
			service := newOutboundParityService(t, database)
			storeAIReplyQuietHoursFn(func(time.Time) bool { return scenario.quiet })
			service.ingressSvc.cache = newIsolatedCacheForTest(t)
			sender := &lifecycleSenderStub{result: &OutboundResult{Queued: true}}
			service.senders[ChannelDouyin] = sender
			account := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, "douyin", "quiet-trace")
			source := outboundParitySource(tenant.DefaultTenantID, ChannelDouyin, account, "quiet-trace-"+scenario.name)
			source.IsGroup, source.GroupID = false, ""
			ctx := outboundParityContext(t, tenant.DefaultTenantID, ChannelDouyin, account)
			carrier := tracing.NewCarrier(source.Platform, account, source.ConversationID)
			carrier.TenantID, carrier.MsgID = source.TenantID, source.MsgID
			ctx = tracing.WithCarrier(ctx, carrier)
			require.NoError(t, database.WithContext(ctx).Create(&model.MessageTrace{
				TenantID: source.TenantID, TraceID: carrier.TraceID, Channel: source.Platform, AccountID: account,
				ConversationID: source.ConversationID, MsgID: source.MsgID, Direction: "inbound", Node: tracing.NodeIngest,
			}).Error)
			event := "quiet-decision-" + scenario.name
			releaseReplyClaimForTest(t, event)
			service.deliverAIResult(ctx, webhookReplyRequest{channel: ChannelDouyin, accountID: account, hub: source,
				payload: &ParsedPayload{EventID: event, Sender: source.SenderID, ChatID: source.ConversationID}}, &scenario.result, nil)
			var tasks int64
			require.NoError(t, database.Model(&model.DelayedOutboundReply{}).Where("kind = ?", model.DelayedKindQuietHours).Count(&tasks).Error)
			if scenario.quiet {
				require.Zero(t, sender.calls)
				require.EqualValues(t, 1, tasks)
			} else {
				require.EqualValues(t, 1, sender.calls)
				require.Zero(t, tasks)
			}
			var decision model.MessageTrace
			require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND node = ? AND trace_id = ?", source.TenantID, tracing.NodeAIResult, carrier.TraceID).Take(&decision).Error)
			require.Equal(t, source.MsgID, decision.MsgID)
			var output map[string]any
			require.NoError(t, json.Unmarshal([]byte(decision.Output), &output))
			require.Equal(t, tracing.StatusOk, decision.Status)
			require.Equal(t, true, output["send_accepted"])
			require.Equal(t, !scenario.quiet, output["enqueued"])
			require.Equal(t, scenario.quiet, output["quiet_hours_deferred"])
			require.Equal(t, false, output["platform_delivery_confirmed"])
		})
	}
}
