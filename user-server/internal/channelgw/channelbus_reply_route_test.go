package channelgw

import (
	"context"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

func TestChannelBusReplyRoute_GatewayToDelivery(t *testing.T) {
	t.Cleanup(service.SetChannelAutoReplyPolicyForTest("", ""))
	pipeline, _, ingress, database, drain := cg06Setup(t, cg06Intent{})
	ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), cg06FixtureTenant), cg06Channel, cg06AccountA1)
	cg06SeedCanonicalAccounts(t, database, cg06FixtureTenant, cg06AccountA1)
	cg06SeedAgentAndBinding(t, database, ctx, 6101, cg06AccountA1)
	cg06SeedFAQ(t, database, ctx, 6101, cg06Question, cg06Answer)
	frame := cg06Frame("gateway-sagex-new", cg06ConvA, cg06CustA, cg06AccountA1, cg06Question)
	frame.SenderName = "测试客户"
	event := frame.ToEvent("http")
	event.Extra["ctx.sagex"] = true
	result, err := pipeline.IngestBatch(ctx, []*model.MessageEvent{event})
	if err != nil || len(result.PerEvent) != 1 || !result.PerEvent[0].QueuedForAI {
		t.Fatalf("新入站未进入回复批次：%+v, %v", result, err)
	}
	cg06WaitForAIResult(t, database, cg06ConvA)
	drain.Wait(t)
	rows := cg06HubRowsByConv(t, database, cg06ConvA)
	if len(rows) != 2 || rows[0].Extra["ctx.sagex"] != true || rows[1].Extra["delivery_route"] != "channelbus" {
		t.Fatalf("应保留入站来源并单独指定出站出口，记录数 %d", len(rows))
	}
	claimed, err := pipeline.ClaimOutbound(ctx, cg06Channel, cg06AccountA1, 1)
	if err != nil || len(claimed) != 1 || claimed[0].MsgID != rows[1].MsgID || claimed[0].Extra["target_name"] != frame.SenderName {
		t.Fatalf("应只领取对应客户的回复，条数 %d，错误 %v", len(claimed), err)
	}
	item := deliveredOutboundClaim(t, claimed[0])
	if err := ingress.CommitOutboundClaim(ctx, cg06Channel, cg06AccountA1, item.BridgeOutboundClaim); err != nil {
		t.Fatal(err)
	}
	acked, err := ingress.AckOutboundClaims(ctx, cg06Channel, cg06AccountA1, []dto.BridgeOutboundAckItem{item})
	if err != nil || acked.AffectedCount != 1 {
		t.Fatalf("发送确认未生效：%+v, %v", acked, err)
	}
}
