package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/pkg/tracing"
)

type debounceTenantCall struct {
	tenantID      uint
	version       string
	content       string
	carrier       *tracing.Carrier
	claim         *replyMessageBatchClaim
	authorization *ReplyAuthorizationDecision
	canceled      bool
	system        bool
}

type debounceTenantTrigger struct{ calls chan debounceTenantCall }

func (s *debounceTenantTrigger) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption) {
	id, _ := tenant.FromContext(ctx)
	version, _ := edition.FromContext(ctx)
	var meta TriggerInboundMeta
	for _, option := range opts {
		option(&meta)
	}
	s.calls <- debounceTenantCall{
		tenantID: id, version: version, content: content, carrier: tracing.CarrierFromContext(ctx),
		canceled: ctx.Err() != nil, system: tenant.IsSystemScope(ctx),
		claim:         replyMessageBatchClaimFromContext(ctx),
		authorization: meta.ReplyAuthorization,
	}
}

func TestAIDebounceTenant_CallbackRetainsIsolatedScope(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	database := inboundfixture.NewTestDB(t, &model.AIAgent{}, &model.ChannelRouteRule{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
	system := tenant.WithSystemScope(context.Background())
	if err := database.WithContext(system).Model(&model.Channel{}).Create(map[string]any{
		"tenant_id": uint(0), "code": "telegram", "name": "共享 Telegram 模板", "type": "dm", "enabled": true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	var channel model.Channel
	if err := database.WithContext(system).Where("code = ? AND tenant_id = 0", "telegram").Take(&channel).Error; err != nil {
		t.Fatal(err)
	}
	mem := cache.NewMemoryCache()
	t.Cleanup(mem.Close)
	svc := NewInboxIngressService()
	svc.cache = mem
	trigger := &debounceTenantTrigger{calls: make(chan debounceTenantCall, 2)}
	svc.aiTrigger = trigger
	parents := make(map[uint]*tracing.Carrier)
	versions := map[uint]string{18: edition.TypeCustom, 19: edition.TypeOpensource}
	for _, id := range []uint{18, 19} {
		parent := &tracing.Carrier{TenantID: id, TraceID: "debounce-trace-" + string(rune('a'+id)), GroupCode: "telegram", AccountID: "acc-1", ConversationID: "shared-session-conv", MsgID: "first", Direction: "inbound", AnswerAttempt: 1}
		parents[id] = parent
		scope := edition.WithContext(tenant.OnlyTenant(context.Background(), id), versions[id])
		agent := model.AIAgent{ID: id, TenantID: id, AgentCode: fmt.Sprintf("debounce-tenant-%d", id), Name: "隔离回复测试", Persona: "处理本租户咨询", Status: 1}
		if err := database.WithContext(scope).Create(&agent).Error; err != nil {
			t.Fatal(err)
		}
		account := model.ChannelAccount{TenantID: id, GroupCode: "telegram", Name: "acc-1", IdentifyCode: fmt.Sprintf("cid_debounce_%d", id), DataScope: "{}", Status: 1,
			AutoReplyAgentID: &agent.ID, PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 2}
		if err := database.WithContext(scope).Create(&account).Error; err != nil {
			t.Fatal(err)
		}
		policy := model.AgentQualityPolicy{TenantID: id, GroupCode: "telegram", AccountID: account.ID, Module: "reply", AgentID: agent.ID, Mode: "enforce", Version: 1, IsCurrent: true}
		if err := database.WithContext(scope).Create(&policy).Error; err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(tracing.WithCarrier(scope, parent))
		fixture := &replyIngressFixture{ctx: ctx, database: database, svc: svc}
		first := debounceEvent("shared-session", "第一条", 1)
		first.GroupCode, first.Extra["account_namespace"] = "telegram", AccountNamespaceChannel
		second := debounceEvent("shared-session", "第二条", 1)
		second.GroupCode, second.Extra["account_namespace"] = "telegram", AccountNamespaceChannel
		triggerRegisteredDebounceEvent(t, fixture, first)
		triggerRegisteredDebounceEvent(t, fixture, second)
		cancel()
	}
	seen := make(map[uint]bool)
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for range 2 {
		select {
		case call := <-trigger.calls:
			if call.tenantID != 18 && call.tenantID != 19 {
				t.Fatalf("回调必须保留确定租户，实际%d", call.tenantID)
			}
			if seen[call.tenantID] {
				t.Fatal("同租户合并窗口不能重复触发")
			}
			seen[call.tenantID] = true
			if call.version != versions[call.tenantID] {
				t.Fatalf("租户 %d 的合并回调应保留版本 %q，实际 %q", call.tenantID, versions[call.tenantID], call.version)
			}
			if call.content != "第一条\n第二条" {
				t.Fatalf("必须只合并本租户两条消息，实际%q", call.content)
			}
			parent := parents[call.tenantID]
			if call.carrier == nil || call.carrier == parent || call.carrier.TraceID != parent.TraceID || call.carrier.TenantID != call.tenantID {
				gotTrace, gotTenant := "<nil>", uint(0)
				same := false
				if call.carrier != nil {
					gotTrace, gotTenant, same = call.carrier.TraceID, call.carrier.TenantID, call.carrier == parent
				}
				t.Fatalf("回调必须携带独立且同租户的追踪副本: tenant=%d trace=%q want_trace=%q got_tenant=%d same_ptr=%v",
					call.tenantID, gotTrace, parent.TraceID, gotTenant, same)
			}
			if call.canceled || call.system {
				t.Fatal("已入窗处理不继承请求取消或系统豁免")
			}
			if call.claim == nil || call.claim.batch == nil || call.claim.batch.TenantID != call.tenantID || len(call.claim.batch.MessageIDs) != 2 {
				t.Fatalf("回调必须认领本租户的两条持久来源，实际 %+v", call.claim)
			}
			if call.authorization == nil || !call.authorization.Enforced || !call.authorization.Allowed || call.authorization.TenantID != call.tenantID {
				t.Fatalf("回调必须经过本租户的强制回复授权，实际 %+v", call.authorization)
			}
		case <-deadline.C:
			t.Fatal("两个租户各自的合并回调应在窗口后执行")
		}
	}
}

func TestAIDebounceTenant_UnconfirmedScopeCannotTrigger(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	contexts := []struct {
		name string
		ctx  context.Context
	}{
		{name: "无上下文", ctx: nil},
		{name: "未绑定租户", ctx: context.Background()},
		{name: "系统豁免", ctx: tenant.WithSystemScope(tenant.OnlyTenant(context.Background(), 18))},
		{name: "追踪租户冲突", ctx: tracing.WithCarrier(tenant.OnlyTenant(context.Background(), 18), &tracing.Carrier{TenantID: 19})},
	}
	for _, tc := range contexts {
		t.Run(tc.name, func(t *testing.T) {
			svc, stub, session := newDebounceFixture(t, 0)
			svc.hubRepo = nil
			svc.triggerAIWithDebounce(tc.ctx, debounceEvent(session, "普通咨询", 0))
			if stub.count() != 0 {
				t.Fatal("租户归属不明确时不能触发AI，即使明确关闭合并窗")
			}
		})
	}
}
