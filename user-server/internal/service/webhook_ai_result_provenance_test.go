package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type aiResultProvenanceCache struct {
	*cache.MemoryCache
}

func newAIResultProvenanceCache(t *testing.T) *aiResultProvenanceCache {
	t.Helper()
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	return &aiResultProvenanceCache{MemoryCache: memory}
}

func (*aiResultProvenanceCache) Get(context.Context, string) (string, error) {
	return "false", nil
}

func (*aiResultProvenanceCache) Delete(context.Context, string) error {
	return nil
}

func aiResultProvenanceFixture(t *testing.T, database *gorm.DB, base context.Context, namespace string, group bool) (context.Context, webhookReplyRequest, *replyMessageBatchClaim, *AccountMessageGate) {
	t.Helper()
	canonical := seedCanonicalBridgeOutboundAccount(t, database, c01TenantA, "douyin", "ai-result-provenance")
	canonicalID, err := strconv.ParseUint(canonical, 10, 64)
	if err != nil {
		t.Fatalf("canonical 账号 ID 必须是数字：%v", err)
	}
	accountID := canonical
	if namespace == AccountNamespacePlatform {
		accountID = "platform-provenance-account"
	}
	ctx := tenant.WithTenantID(base, c01TenantA)
	conversationID := "ai-result-provenance-conversation"
	traceID := tracing.GenerateTraceID()
	hubs := make([]model.MessageHub, 3)
	for index := range hubs {
		hubs[index] = model.MessageHub{TenantID: c01TenantA, GroupCode: "douyin", AccountID: accountID,
			ConversationID: conversationID, TraceID: traceID, MsgID: fmt.Sprintf("ai-result-provenance-%d", index),
			Direction: "inbound", MsgType: "text", SenderID: "synthetic-customer", Content: "合成私密触发正文",
			SentAt: time.Now(), IsGroup: group, Extra: model.JSONMap{"account_namespace": namespace, "secret": "synthetic-extra-secret"}}
		if group {
			hubs[index].GroupID = hubs[index].ConversationID
		}
		if err := database.WithContext(ctx).Create(&hubs[index]).Error; err != nil {
			t.Fatalf("写入合成入站消息失败：%v", err)
		}
	}
	identity := repository.ReplyMessageBatchIdentity{CanonicalAccountID: uint(canonicalID), GroupCode: "douyin",
		Namespace: namespace, AccountID: accountID, ConversationID: hubs[2].ConversationID, IsGroup: group}
	batches := repository.NewReplyMessageBatchRepositoryWithDB(database)
	for index := 0; index < 2; index++ {
		if err := batches.Register(ctx, identity, int64(hubs[index].ID)); err != nil {
			t.Fatalf("注册合成计数消息失败：%v", err)
		}
	}
	batch, err := batches.Claim(ctx, identity, 2, time.Minute)
	if err != nil || batch == nil || len(batch.MessageIDs) != 2 {
		t.Fatalf("必须真实认领两条计数消息：batch=%+v err=%v", batch, err)
	}
	if slicesContainProvenanceID(batch.MessageIDs, strconv.FormatUint(uint64(hubs[2].ID), 10)) {
		t.Fatal("本夹具要求生成消息不属于批次计数消息")
	}
	claim := &replyMessageBatchClaim{repository: batches, identity: identity, batch: batch}
	agentID := uint(701)
	account := &model.ChannelAccount{ID: uint(canonicalID), TenantID: c01TenantA, Status: 1, AutoReplyAgentID: &agentID,
		PrivateReplyEnabled: true, GroupReplyEnabled: true, PrivateReplyMessageThreshold: 2, GroupReplyMessageThreshold: 2}
	scope := AccountMessageScope{Namespace: namespace, GroupCode: "douyin", AccountID: accountID,
		CanonicalAccountID: uint(canonicalID), ConversationID: hubs[2].ConversationID, IsGroup: group}
	ctx = context.WithValue(ctx, accountReplyContextKey{}, accountReplyPolicy{scope: scope,
		decision: AccountMessageDecision{Account: account, Enabled: true, Threshold: 2, AgentID: agentID}})
	ctx = context.WithValue(ctx, replyMessageBatchClaimContextKey{}, claim)
	turn := tracing.BusinessTurnID(c01TenantA, "douyin", accountID, hubs[2].ConversationID, hubs[2].MsgID)
	ctx = tracing.WithCarrier(ctx, &tracing.Carrier{TenantID: c01TenantA, TraceID: hubs[2].TraceID, TurnID: turn,
		GroupCode: "douyin", AccountID: accountID, ConversationID: hubs[2].ConversationID, MsgID: hubs[2].MsgID, Direction: "inbound"})
	req := webhookReplyRequest{channel: ChannelDouyin, accountID: accountID, hub: &hubs[2],
		payload: &ParsedPayload{EventID: "ai-result-provenance-event", ChatID: hubs[2].ConversationID, Sender: hubs[2].SenderID,
			Content: "合成私密 payload 正文", Extra: map[string]any{"account_namespace": namespace, "selected_rule_snapshot": "untrusted-current-rule"}},
		incoming: &IncomingContext{GroupCode: "douyin", AccountID: accountID, ConversationID: hubs[2].ConversationID,
			MessageID: hubs[2].MsgID, Content: "合成私密 incoming 触发正文"},
		agent: &AgentContext{AgentID: agentID, SystemPrompt: "synthetic-private-prompt", Persona: "synthetic-private-persona",
			FAQEntryIDs: []string{"current-faq-not-selected"}, SOPIDs: []string{"current-sop-not-selected"}}}
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return account, nil }}
	return ctx, req, claim, gate
}

func slicesContainProvenanceID(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func aiResultProvenanceRows(t *testing.T, database *gorm.DB, ctx context.Context, expected int) []model.MessageTrace {
	t.Helper()
	var rows []model.MessageTrace
	if err := database.WithContext(ctx).Where("tenant_id = ? AND node = ?", c01TenantA, tracing.NodeAIResult).Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("读取真实 ai_result trace 失败：%v", err)
	}
	if len(rows) != expected {
		t.Fatalf("预期 %d 条 ai_result trace，实际 %d", expected, len(rows))
	}
	return rows
}

func assertAIResultProvenance(t *testing.T, row model.MessageTrace, ctx context.Context, req webhookReplyRequest, claim *replyMessageBatchClaim) map[string]any {
	t.Helper()
	var input map[string]json.RawMessage
	if err := json.Unmarshal([]byte(row.Input), &input); err != nil {
		t.Fatalf("来源输入必须是完整 JSON：%v", err)
	}
	var provenance map[string]any
	if len(input) != 1 || json.Unmarshal(input["provenance"], &provenance) != nil || provenance == nil {
		t.Fatalf("必须保存独立白名单 provenance，实际 %q", row.Input)
	}
	ids := make([]any, len(claim.batch.MessageIDs))
	for index, id := range claim.batch.MessageIDs {
		ids[index] = id
	}
	digest := sha256.Sum256([]byte(req.incoming.Content))
	want := map[string]any{
		"version": float64(1), "tenant_id": float64(c01TenantA), "canonical_account_id": float64(claim.identity.CanonicalAccountID),
		"namespace": claim.identity.Namespace, "platform": req.hub.GroupCode, "account_id": req.accountID,
		"conversation_id": claim.identity.ConversationID, "is_group": claim.identity.IsGroup,
		"scope_id": claim.batch.ScopeID, "batch_id": claim.batch.BatchID, "batch_capture": "captured",
		"counted_hub_ids": ids, "generation_hub_id": float64(req.hub.ID), "generation_msg_id": req.hub.MsgID,
		"generation_capture": "captured", "agent_id": float64(req.agent.AgentID), "agent_id_source": "generation_request",
		"trigger_hash_sha256": hex.EncodeToString(digest[:]), "trigger_hash_source": "incoming.content",
		"rule_evidence": map[string]any{"availability": "not_captured", "reason": "selected_rule_snapshot_unavailable"},
	}
	if !reflect.DeepEqual(provenance, want) {
		t.Fatalf("计数批次和生成来源必须分别准确关联且严格使用白名单：\n实际=%+v\n预期=%+v", provenance, want)
	}
	carrier := tracing.CarrierFromContext(ctx)
	if row.TenantID != c01TenantA || row.TurnID != carrier.TurnID || row.TraceID != carrier.TraceID ||
		row.MsgID != req.hub.MsgID || row.AccountID != req.accountID || row.ConversationID != req.hub.ConversationID || !row.DurationMeasured {
		t.Fatalf("真实 trace 必须保留载体、生成消息与计时：%+v", row)
	}
	for _, private := range []string{req.incoming.Content, req.payload.Content, req.hub.Content, req.agent.SystemPrompt,
		req.agent.Persona, "synthetic-extra-secret", "untrusted-current-rule", "current-faq-not-selected", "current-sop-not-selected", claim.batch.LeaseToken} {
		if private != "" && strings.Contains(row.Input+row.Output+row.Error+row.Abnormal, private) {
			t.Fatal("ai_result 不得保存原文、prompt、任意 Extra、租约或当前配置冒充的规则")
		}
	}
	return provenance
}

func TestWebhookAIResultProvenance_CountedMessagesDifferFromGeneration(t *testing.T) {
	for _, scenario := range []struct {
		name, namespace, outcome string
		group                    bool
		result                   *HandleResult
	}{
		{name: "channel_no_reply", namespace: AccountNamespaceChannel, outcome: "no_reply", result: &HandleResult{AIReplied: true, Reply: "NO_REPLY"}},
		{name: "platform_no_answer", namespace: AccountNamespacePlatform, outcome: "no_answer", result: &HandleResult{}},
		{name: "private_handoff", namespace: AccountNamespaceChannel, outcome: "handoff", result: &HandleResult{Transferred: true}},
		{name: "group_privacy_blocked", namespace: AccountNamespaceChannel, group: true, outcome: "group_privacy_blocked", result: &HandleResult{Transferred: true}},
		{name: "lock_unconfirmed", namespace: AccountNamespaceChannel, outcome: "lock_unconfirmed", result: &HandleResult{AIReplied: true, Reply: "合成锁前答案"}},
		{name: "nil_result", namespace: AccountNamespaceChannel, outcome: "nil_result"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageTrace{}, &model.MessageHub{}, &model.ChannelGroup{}, &model.ChannelAccount{},
				&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
			ctx, req, claim, gate := aiResultProvenanceFixture(t, database, context.Background(), scenario.namespace, scenario.group)
			service := &WebhookService{ingressSvc: &InboxIngressService{}, messageGate: gate}
			service.deliverAIResult(ctx, req, scenario.result, nil)
			row := aiResultProvenanceRows(t, database, ctx, 1)[0]
			assertAIResultProvenance(t, row, ctx, req, claim)
			var output map[string]any
			if err := json.Unmarshal([]byte(row.Output), &output); err != nil {
				t.Fatalf("结果输出必须是 JSON：%v", err)
			}
			if output["outcome"] != scenario.outcome || output["send_accepted"] != false || output["enqueued"] != false ||
				output["platform_delivery_confirmed"] != false || row.AnswerAttempt != 1 {
				t.Fatalf("来源证据不得改变决策与交付语义：%+v", output)
			}
		})
	}
}

func TestWebhookAIResultProvenance_GenerationFailedUsesSameEvidence(t *testing.T) {
	service, base := newBridgeSentTestService(t)
	t.Cleanup(func() { service.Stop(base) })
	database := service.eventRepo.GetDB()
	ctx, req, claim, gate := aiResultProvenanceFixture(t, database, base, AccountNamespaceChannel, false)
	service.messageGate = gate
	service.ingressSvc.cache = newAIResultProvenanceCache(t)
	reply := "合成已送达的重复答案"
	if err := database.WithContext(ctx).Create(&model.MessageHub{TenantID: c01TenantA, GroupCode: req.hub.GroupCode, AccountID: req.accountID,
		ConversationID: req.hub.ConversationID, Direction: "outbound", Status: "delivered", MsgType: "text", Content: reply,
		MsgID: ContentHashMsgID(string(req.channel), req.hub.ConversationID, reply), SentAt: time.Now()}).Error; err != nil {
		t.Fatalf("写入重复判定夹具失败：%v", err)
	}
	regenerations := 0
	service.deliverAIResult(ctx, req, &HandleResult{SessionID: "ai-result-provenance-session", AIReplied: true, Reply: reply},
		func(rerun context.Context, incoming *IncomingContext, agent *AgentContext) (*HandleResult, error) {
			regenerations++
			if tracing.CarrierFromContext(rerun).AnswerAttempt != 2 || !incoming.NoFastpath || agent != req.agent || replyMessageBatchClaimFromContext(rerun) != claim {
				t.Fatal("必须从真实 duplicate 路径进入同批次的第二次生成")
			}
			return nil, errors.New("synthetic-generation-failure")
		})
	if regenerations != 1 {
		t.Fatalf("必须真实执行一次重生成，实际 %d", regenerations)
	}
	rows := aiResultProvenanceRows(t, database, ctx, 2)
	for index, row := range rows {
		assertAIResultProvenance(t, row, ctx, req, claim)
		var output map[string]any
		if err := json.Unmarshal([]byte(row.Output), &output); err != nil {
			t.Fatal(err)
		}
		want := []string{"duplicate_reply", "generation_failed"}[index]
		if output["outcome"] != want || output["send_accepted"] != false || output["enqueued"] != false ||
			output["platform_delivery_confirmed"] != false || row.AnswerAttempt != index+1 {
			t.Fatalf("失败重生成不能伪称受理或平台送达：%+v attempt=%d", output, row.AnswerAttempt)
		}
	}
	if rows[0].Input != rows[1].Input || claim.consumed.Load() {
		t.Fatal("两次生成必须保留同一来源证据且失败不得消费批次")
	}
}

func TestWebhookAIResultProvenance_AcceptedIsNotPlatformDelivery(t *testing.T) {
	service, base := newBridgeSentTestService(t)
	t.Cleanup(func() { service.Stop(base) })
	database := service.eventRepo.GetDB()
	ctx, req, claim, gate := aiResultProvenanceFixture(t, database, base, AccountNamespaceChannel, false)
	service.messageGate = gate
	service.ingressSvc.cache = newAIResultProvenanceCache(t)
	seedCanonicalAccountReplyPolicy(t, database, c01TenantA, req.accountID, req.agent.AgentID)
	useLegacyBridgeFixture(t)
	carrier := tracing.CarrierFromContext(ctx)
	if carrier == nil || carrier.TraceID == "" || carrier.TraceID != req.hub.TraceID {
		t.Fatalf("入站 hub 与生成载体必须共享已持久化追踪：carrier=%+v hub_trace=%q", carrier, req.hub.TraceID)
	}
	expectedCarrier := *carrier
	ctx = localBridgeSubmitContextCustomEdition(t, ctx, req.hub.GroupCode, req.accountID, "text")
	if actualCarrier := tracing.CarrierFromContext(ctx); actualCarrier == nil || *actualCarrier != expectedCarrier {
		t.Fatalf("桥接授权上下文必须保留生成前载体：实际=%+v 预期=%+v", actualCarrier, expectedCarrier)
	}
	releaseReplyClaimForTest(t, req.payload.EventID)
	service.deliverAIResult(ctx, req, &HandleResult{SessionID: "ai-result-provenance-accepted", AIReplied: true, Reply: "合成待出库答案"}, nil)
	row := aiResultProvenanceRows(t, database, ctx, 1)[0]
	assertAIResultProvenance(t, row, ctx, req, claim)
	var output map[string]any
	if err := json.Unmarshal([]byte(row.Output), &output); err != nil {
		t.Fatal(err)
	}
	if output["outcome"] != "answer_accepted" || output["send_accepted"] != true || output["enqueued"] != true || output["platform_delivery_confirmed"] != false {
		t.Fatalf("本地桥接入队不等于平台送达：%+v", output)
	}
	var outbound []model.MessageHub
	if err := database.WithContext(ctx).Where("tenant_id = ? AND direction = ? AND conversation_id = ?", c01TenantA, "outbound", req.hub.ConversationID).Find(&outbound).Error; err != nil {
		t.Fatal(err)
	}
	if len(outbound) != 1 || outbound[0].Status != "pending" || outbound[0].TraceID != expectedCarrier.TraceID || !claim.consumed.Load() {
		t.Fatalf("必须真实写入一个 pending 出站并消费计数批次：rows=%+v consumed=%t", outbound, claim.consumed.Load())
	}
}

func TestWebhookAIResultProvenance_MismatchedBatchIsNotAttributed(t *testing.T) {
	for _, mismatch := range []string{"tenant", "namespace", "account", "conversation", "group"} {
		t.Run(mismatch, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageTrace{}, &model.MessageHub{}, &model.ChannelGroup{}, &model.ChannelAccount{},
				&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
			ctx, req, claim, gate := aiResultProvenanceFixture(t, database, context.Background(), AccountNamespaceChannel, false)
			switch mismatch {
			case "tenant":
				claim.batch.TenantID++
			case "namespace":
				claim.identity.Namespace = AccountNamespacePlatform
			case "account":
				claim.identity.AccountID = "another-account"
			case "conversation":
				claim.identity.ConversationID = "another-conversation"
			case "group":
				claim.identity.IsGroup = true
			}
			service := &WebhookService{ingressSvc: &InboxIngressService{}, messageGate: gate}
			service.deliverAIResult(ctx, req, nil, nil)
			row := aiResultProvenanceRows(t, database, ctx, 1)[0]
			var input struct {
				Provenance map[string]any `json:"provenance"`
			}
			if err := json.Unmarshal([]byte(row.Input), &input); err != nil {
				t.Fatal(err)
			}
			if input.Provenance["batch_capture"] != "scope_mismatch" || input.Provenance["batch_id"] != "" ||
				input.Provenance["scope_id"] != "" || !reflect.DeepEqual(input.Provenance["counted_hub_ids"], []any{}) {
				t.Fatalf("不得把其他范围的计数批次归给本次生成：%+v", input.Provenance)
			}
		})
	}
}

func TestWebhookAIResultProvenance_MissingEvidenceIsExplicit(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageTrace{})
	ctx := tracing.WithCarrier(tenant.WithTenantID(context.Background(), c01TenantA), &tracing.Carrier{
		TenantID: c01TenantA, TraceID: "missing-provenance", GroupCode: "douyin", AccountID: "73", ConversationID: "missing-provenance-conversation"})
	service := &WebhookService{}
	service.deliverAIResult(ctx, webhookReplyRequest{payload: &ParsedPayload{EventID: "missing-provenance"}}, nil, nil)
	row := aiResultProvenanceRows(t, database, ctx, 1)[0]
	var input struct {
		Provenance map[string]any `json:"provenance"`
	}
	if err := json.Unmarshal([]byte(row.Input), &input); err != nil {
		t.Fatal(err)
	}
	for key, expected := range map[string]any{"batch_capture": "not_captured", "generation_capture": "not_captured",
		"batch_id": "", "scope_id": "", "generation_hub_id": float64(0), "canonical_account_id": float64(0),
		"agent_id": float64(0), "agent_id_source": "not_captured", "trigger_hash_sha256": "", "trigger_hash_source": "not_captured"} {
		if input.Provenance[key] != expected {
			t.Fatalf("缺失来源必须明确标记，%s 实际=%v 预期=%v", key, input.Provenance[key], expected)
		}
	}
}

type aiResultProvenanceSkipStore struct {
	repository.ReplyMessageBatchRepository
	skipError error
	skipCalls int
	tenantID  uint
	identity  repository.ReplyMessageBatchIdentity
	batchID   string
	lease     string
}

func (store *aiResultProvenanceSkipStore) Skip(ctx context.Context, identity repository.ReplyMessageBatchIdentity, batchID, lease string) error {
	store.skipCalls++
	store.tenantID, _ = tenant.FromContext(ctx)
	store.identity, store.batchID, store.lease = identity, batchID, lease
	return store.skipError
}

type aiResultProvenanceRecoveryResolver struct {
	AIReplyRecoveryRecorder
	calls                                int
	tenantID                             uint
	platform, account, conversation, msg string
}

func (resolver *aiResultProvenanceRecoveryResolver) MarkOriginDelivered(ctx context.Context, platform, account, conversation, msg string, now time.Time) (int64, error) {
	resolver.calls++
	resolver.tenantID, _ = tenant.FromContext(ctx)
	resolver.platform, resolver.account, resolver.conversation, resolver.msg = platform, account, conversation, msg
	return 1, nil
}

func TestWebhookAIResultProvenance_TerminalSkipFailureDoesNotCompleteRecovery(t *testing.T) {
	for _, failSkip := range []bool{true, false} {
		t.Run(fmt.Sprintf("skip_failure_%t", failSkip), func(t *testing.T) {
			store := &aiResultProvenanceSkipStore{}
			if failSkip {
				store.skipError = errors.New("synthetic-skip-failure")
			}
			resolver := &aiResultProvenanceRecoveryResolver{}
			claim := &replyMessageBatchClaim{repository: store, identity: repository.ReplyMessageBatchIdentity{
				CanonicalAccountID: 73, GroupCode: "douyin", Namespace: AccountNamespaceChannel, AccountID: "73", ConversationID: "terminal-conversation"},
				batch: &model.ReplyMessageBatch{TenantID: c01TenantA, BatchID: "terminal-batch", LeaseToken: "synthetic-private-lease"}}
			ctx := context.WithValue(tenant.WithTenantID(context.Background(), c01TenantA), replyMessageBatchClaimContextKey{}, claim)
			service := &WebhookService{ingressSvc: &InboxIngressService{replyRecovery: resolver}}
			req := webhookReplyRequest{hub: &model.MessageHub{TenantID: c01TenantA, GroupCode: "douyin", AccountID: "73",
				ConversationID: "terminal-conversation", MsgID: "terminal-origin"}}
			service.resolveTerminalAIReply(ctx, req, "no_reply")
			if store.skipCalls != 1 || store.tenantID != c01TenantA || store.identity != claim.identity ||
				store.batchID != claim.batch.BatchID || store.lease != claim.batch.LeaseToken {
				t.Fatal("必须在准确租户和租约范围真实调用一次 Skip")
			}
			if failSkip {
				if resolver.calls != 0 || claim.consumed.Load() || claim.released.Load() {
					t.Fatalf("Skip 失败不得标补偿完成或推进 claim flags，实际 MarkOriginDelivered=%d consumed=%t released=%t", resolver.calls, claim.consumed.Load(), claim.released.Load())
				}
			} else if resolver.calls != 1 || !claim.consumed.Load() || !claim.released.Load() || resolver.tenantID != c01TenantA ||
				resolver.platform != "douyin" || resolver.account != "73" || resolver.conversation != "terminal-conversation" || resolver.msg != "terminal-origin" {
				t.Fatal("Skip 成功对照必须继续按准确租户和来源收口")
			}
		})
	}
}
