package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func frozenResolverFixture(t *testing.T, group bool) (context.Context, LeadReactTask, *LeadJudgeContext) {
	t.Helper()
	ctx, identity, policy, snapshot := leadAnalysisContextFixture(4, group)
	scope := &leadHistoryScope{MessageHubHistoryScope: repository.MessageHubHistoryScope{GroupCode: identity.GroupCode,
		AccountIDs: []string{identity.AccountID}, IsGroup: group}, tenantID: 7, accountID: 91, channelID: 3, sourceRef: identity.AccountID}
	ctx = context.WithValue(ctx, leadHistoryScopeKey{}, scope)
	jctx, current, err := buildLeadAnalysisContext(ctx, "resolver-frozen", identity, policy, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	task, err := buildLeadAnalysisReactTask(ctx, current, jctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, task, jctx
}

func frozenResolverRead(t *testing.T, ctx context.Context, task LeadReactTask, jctx *LeadJudgeContext, read func(context.Context, LeadReactTask, string) (string, error)) (string, error) {
	t.Helper()
	dispatcher, _ := newFrozenJudgeDispatcher(t, nil, "stop")
	var result string
	var readErr error
	leadReactHookMu.Lock()
	leadReactHook = func(bound context.Context, _ *LeadJudgeContext) ([]string, bool) {
		result, readErr = read(bound, task, "")
		return []string{result}, readErr != nil
	}
	leadReactHookMu.Unlock()
	_, err := (&leadReactDispatcherJudge{dispatcher: dispatcher}).JudgeWithContext(withLeadReactTask(ctx, task), jctx)
	if readErr != nil {
		return "", readErr
	}
	return result, err
}

func frozenHistoryRecord(t *testing.T, id string, group bool, mutate func(*repository.LeadAnalysisIdentity, *model.LeadAnalysisSnapshot, *context.Context)) model.LeadMiningJudgement {
	t.Helper()
	ctx, identity, policy, snapshot := leadAnalysisContextFixture(4, group)
	if mutate != nil {
		mutate(&identity, &snapshot, &ctx)
	}
	tid, _ := tenant.FromContext(ctx)
	for i := range snapshot.Messages {
		row := &snapshot.Messages[i]
		row.TenantID, row.GroupCode, row.AccountID, row.IsGroup = tid, identity.GroupCode, identity.AccountID, identity.IsGroup
		row.Extra["account_namespace"] = identity.Namespace
		row.Extra["analysis_account_id"] = fmt.Sprint(identity.CanonicalAccountID)
		if identity.IsGroup {
			row.GroupID = identity.ConversationID
		} else {
			row.ConversationID, row.GroupID = identity.ConversationID, ""
		}
	}
	jctx, current, err := buildLeadAnalysisContext(ctx, id, identity, policy, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(jctx)
	if err != nil {
		t.Fatal(err)
	}
	return model.LeadMiningJudgement{TenantID: tid, JudgementID: id, GroupCode: identity.GroupCode, AccountID: identity.AccountID,
		ChannelAccountID: identity.CanonicalAccountID, ConversationID: current.ConversationID, IsGroup: identity.IsGroup,
		GroupID: current.GroupID, SenderID: current.SenderID, Summary: id, Reason: id, ContextJSON: string(encoded), EvidenceComplete: true}
}

func TestFrozenReactResolver_HistoricalScopeUsesNamespaceCanonicalAndConversation(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	for _, group := range []bool{false, true} {
		t.Run(fmt.Sprintf("group=%t", group), func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.LeadMiningJudgement{}, &model.CustomerSession{})
			if database == nil {
				t.Fatal("真实 PostgreSQL 测试库不可达")
			}
			ctx, task, jctx := frozenResolverFixture(t, group)
			type change = func(*repository.LeadAnalysisIdentity, *model.LeadAnalysisSnapshot, *context.Context)
			cases := []struct {
				id     string
				mutate change
			}{
				{"allowed-history", nil},
				{"foreign-namespace", func(i *repository.LeadAnalysisIdentity, _ *model.LeadAnalysisSnapshot, _ *context.Context) {
					i.Namespace = AccountNamespaceChannel
				}},
				{"foreign-canonical", func(i *repository.LeadAnalysisIdentity, _ *model.LeadAnalysisSnapshot, _ *context.Context) {
					i.CanonicalAccountID = 92
				}},
				{"numeric-account-collision", func(i *repository.LeadAnalysisIdentity, _ *model.LeadAnalysisSnapshot, _ *context.Context) {
					i.CanonicalAccountID, i.AccountID = 92, "91"
				}},
				{"foreign-platform", func(i *repository.LeadAnalysisIdentity, _ *model.LeadAnalysisSnapshot, _ *context.Context) {
					i.GroupCode = "telegram"
				}},
				{"foreign-conversation", func(i *repository.LeadAnalysisIdentity, _ *model.LeadAnalysisSnapshot, _ *context.Context) {
					i.ConversationID = "other-conversation"
				}},
				{"foreign-kind", func(i *repository.LeadAnalysisIdentity, _ *model.LeadAnalysisSnapshot, _ *context.Context) {
					i.IsGroup = !group
				}},
				{"foreign-tenant", func(_ *repository.LeadAnalysisIdentity, _ *model.LeadAnalysisSnapshot, c *context.Context) {
					*c = tenant.WithTenantID(*c, 8)
				}},
			}
			rows := make([]model.LeadMiningJudgement, 0, len(cases))
			for _, tc := range cases {
				rows = append(rows, frozenHistoryRecord(t, tc.id, group, tc.mutate))
			}
			for _, field := range []string{"namespace", "canonical", "account", "tenant", "conversation", "kind", "empty", "malformed"} {
				row := frozenHistoryRecord(t, "invalid-proof-"+field, group, nil)
				var stored LeadJudgeContext
				if err := json.Unmarshal([]byte(row.ContextJSON), &stored); err != nil {
					t.Fatal(err)
				}
				switch field {
				case "namespace":
					stored.Evidence.Messages[0].Extra["account_namespace"] = AccountNamespaceChannel
				case "canonical":
					stored.Evidence.Messages[0].Extra["analysis_account_id"] = "92"
				case "account":
					stored.Evidence.Messages[0].AccountID = "91"
				case "tenant":
					stored.Evidence.Messages[0].TenantID = 8
				case "conversation":
					stored.Evidence.Messages[0].ConversationID, stored.Evidence.Messages[0].GroupID = "other", "other"
				case "kind":
					stored.Evidence.Messages[0].IsGroup = !group
				case "empty":
					stored.Evidence.Messages = nil
				}
				encoded, err := json.Marshal(stored)
				if err != nil {
					t.Fatal(err)
				}
				row.ContextJSON = string(encoded)
				if field == "malformed" {
					var payload map[string]any
					if err := json.Unmarshal(encoded, &payload); err != nil {
						t.Fatal(err)
					}
					payload["Evidence"].(map[string]any)["Messages"] = "invalid"
					encoded, err = json.Marshal(payload)
					if err != nil {
						t.Fatal(err)
					}
					row.ContextJSON = string(encoded)
				}
				rows = append(rows, row)
			}
			rows = append(rows, model.LeadMiningJudgement{TenantID: 7, JudgementID: "unproven-legacy", GroupCode: task.GroupCode,
				AccountID: task.SourceRef, ChannelAccountID: task.CanonicalAccountID, ConversationID: task.ConversationID,
				IsGroup: group, GroupID: task.GroupID, SenderID: task.SenderID, Summary: "unproven-legacy"})
			if err := database.WithContext(tenant.WithSystemScope(ctx)).Create(&rows).Error; err != nil {
				t.Fatal(err)
			}
			resolver, err := NewLeadReactResolver(repository.NewLeadMiningJudgementRepositoryWithDB(database), repository.NewCustomerSessionRepositoryWithDB(database))
			if err != nil {
				t.Fatal(err)
			}
			result, err := frozenResolverRead(t, ctx, task, jctx, resolver.HistoricalLeads)
			if err != nil {
				t.Fatalf("授权冻结历史应可读取: %v", err)
			}
			var response struct {
				Items []struct {
					ID string `json:"judgement_id"`
				} `json:"items"`
			}
			if err := json.Unmarshal([]byte(result), &response); err != nil {
				t.Fatal(err)
			}
			if len(response.Items) != 1 || response.Items[0].ID != "allowed-history" {
				t.Fatalf("冻结历史只可包含精确 namespace/canonical/会话的记录，实际=%s", result)
			}
		})
	}
}

func TestFrozenReactResolver_RejectsMissingBindingAndAlteredTask(t *testing.T) {
	database := testutil.NewTestDB(t, &model.LeadMiningJudgement{}, &model.CustomerSession{})
	judgements := repository.NewLeadMiningJudgementRepositoryWithDB(database)
	sessions := repository.NewCustomerSessionRepositoryWithDB(database)
	resolver, err := NewLeadReactResolver(judgements, sessions)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"unbound", "canonical", "source", "tenant", "group_code", "conversation", "kind", "sender", "raw", "view", "cancelled", "legacy-store"} {
		t.Run(field, func(t *testing.T) {
			ctx, task, jctx := frozenResolverFixture(t, true)
			if field != "unbound" {
				ctx, err = bindLeadReactFrozenHistory(ctx, jctx)
				if err != nil {
					t.Fatal(err)
				}
			}
			candidate := resolver
			switch field {
			case "canonical":
				task.CanonicalAccountID, task.AccountIDs = 92, []string{"92", "41"}
			case "source":
				task.SourceRef = "91"
			case "tenant":
				task.TenantID = 8
			case "group_code":
				task.GroupCode = "telegram"
			case "conversation":
				task.GroupID = "other"
			case "kind":
				task.IsGroup = false
			case "sender":
				task.SenderID = "other"
			case "raw":
				task.RawFallback, task.CanonicalAccountID, task.ChannelID, task.AccountIDs = true, 0, 0, []string{"41"}
			case "view":
				task.ContextView = nil
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			case "legacy-store":
				candidate, err = NewLeadReactResolver(struct{ leadReactJudgementStore }{judgements}, struct{ leadReactSessionStore }{sessions})
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, read := range []func(context.Context, LeadReactTask, string) (string, error){candidate.HistoricalLeads, candidate.Customer360} {
				result, err := read(ctx, task, "")
				if err == nil || result != "" {
					t.Fatalf("缺少可信冻结绑定或任务被修改时必须拒绝且不返回数据，字段=%s 结果=%s 错误=%v", field, result, err)
				}
				if field == "cancelled" && !errors.Is(err, context.Canceled) {
					t.Fatalf("取消必须保留原始取消错误，实际=%v", err)
				}
			}
		})
	}
}

func TestFrozenReactResolver_ChunkAndMergeKeepOriginalNamespace(t *testing.T) {
	database := testutil.NewTestDB(t, &model.LeadMiningJudgement{}, &model.CustomerSession{})
	rows := []model.LeadMiningJudgement{frozenHistoryRecord(t, "allowed-history", true, nil), frozenHistoryRecord(t, "foreign-namespace", true,
		func(identity *repository.LeadAnalysisIdentity, _ *model.LeadAnalysisSnapshot, _ *context.Context) {
			identity.Namespace = AccountNamespaceChannel
		})}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	resolver, err := NewLeadReactResolver(repository.NewLeadMiningJudgementRepositoryWithDB(database), repository.NewCustomerSessionRepositoryWithDB(database))
	if err != nil {
		t.Fatal(err)
	}
	dispatcher, capture := newFrozenJudgeDispatcher(t, nil, "stop")
	svc, _, ctx, jctx, current := leadAnalysisBudgetFixture(t, 25)
	svc.judge = &leadReactDispatcherJudge{dispatcher: dispatcher}
	chunks, merges := 0, 0
	leadReactHookMu.Lock()
	leadReactHook = func(bound context.Context, chunk *LeadJudgeContext) ([]string, bool) {
		task, ok := leadReactTaskFromContext(bound)
		if !ok {
			t.Fatal("冻结任务丢失")
		}
		if chunk.ContextView.Current.SourceMetadata["account_namespace"] != "" {
			t.Fatal("用例必须覆盖不带 namespace 的合成游标")
		}
		result, err := resolver.HistoricalLeads(bound, task, "")
		if err != nil || !strings.Contains(result, "allowed-history") || strings.Contains(result, "foreign-namespace") {
			t.Fatalf("分块及汇总必须从原始证据恢复唯一 namespace，结果=%s 错误=%v", result, err)
		}
		if chunk.Conversation != nil {
			merges++
		} else {
			chunks++
		}
		return nil, false
	}
	leadReactHookMu.Unlock()
	if _, err := svc.judgeLeadAnalysisContext(ctx, &model.LeadMiningConfig{}, jctx, current,
		LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000, MaxMessages: 3, MaxChunks: 32}); err != nil {
		t.Fatal(err)
	}
	if chunks < 2 || merges != chunks-1 || len(capture.snapshot()) != chunks+merges {
		t.Fatalf("必须实际执行全部分块和汇总，分块=%d 汇总=%d 请求=%d", chunks, merges, len(capture.snapshot()))
	}
	t.Logf("真实 PostgreSQL 隔离覆盖 %d 个分块、%d 次汇总及 %d 个代理请求", chunks, merges, len(capture.snapshot()))
}

func TestFrozenReactResolver_CustomerSessionsRequireUnambiguousMessageProof(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	for _, group := range []bool{false, true} {
		t.Run(fmt.Sprintf("group=%t", group), func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.LeadMiningJudgement{}, &model.CustomerSession{}, &model.SessionMessage{}, &model.MessageHub{})
			if database == nil {
				t.Fatal("真实 PostgreSQL 测试库不可达")
			}
			ctx, task, jctx := frozenResolverFixture(t, group)
			system := database.WithContext(tenant.WithSystemScope(ctx))
			for _, name := range []string{"allowed", "namespace", "canonical", "numeric", "conversation", "kind", "group_code", "tenant", "unlinked", "ambiguous", "mixed"} {
				tid, account, channel := uint(7), "41", task.GroupCode
				if name == "tenant" {
					tid = 8
				}
				if name == "numeric" {
					account = "91"
				}
				if name == "group_code" {
					channel = "telegram"
				}
				count := 1
				if name == "allowed" {
					count = 12
				}
				for n := 0; n < count; n++ {
					id := fmt.Sprintf("%s-%d", name, n)
					session := model.CustomerSession{TenantID: tid, SessionID: id, GroupCode: string(channel), AccountID: account,
						UserID: task.SenderID, UserName: name, Status: model.SessionStatusWaiting, MessageCount: 1}
					if name == "allowed" {
						session.Status = model.SessionStatusResolved
					}
					message := model.SessionMessage{TenantID: tid, SessionID: id, CorrelationID: id, SenderID: task.SenderID, SenderType: "user"}
					hub := model.MessageHub{TenantID: tid, GroupCode: channel, AccountID: account, MsgID: id, Direction: "inbound", MsgType: "text",
						SenderID: task.SenderID, ConversationID: task.ConversationID, IsGroup: group, GroupID: task.GroupID, Visibility: "public",
						Extra: model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_account_id": "91", "correlation_id": id}}
					switch name {
					case "namespace":
						hub.Extra["account_namespace"] = AccountNamespaceChannel
					case "canonical", "numeric":
						hub.Extra["analysis_account_id"] = "92"
					case "conversation":
						hub.ConversationID, hub.GroupID = "other", ""
						if group {
							hub.GroupID = "other"
						}
					case "kind":
						hub.IsGroup = !group
					}
					if err := system.Create(&session).Error; err != nil {
						t.Fatal(err)
					}
					if err := system.Create(&message).Error; err != nil {
						t.Fatal(err)
					}
					if name == "unlinked" {
						continue
					}
					if err := system.Create(&hub).Error; err != nil {
						t.Fatal(err)
					}
					if name == "ambiguous" || name == "mixed" {
						hub.ID, hub.MsgID = 0, id+"-foreign"
						hub.Extra["account_namespace"] = AccountNamespaceChannel
						if name == "mixed" {
							hub.Extra["correlation_id"] = id + "-foreign"
							message.ID, message.CorrelationID = 0, id+"-foreign"
							if err := system.Create(&message).Error; err != nil {
								t.Fatal(err)
							}
						}
						if err := system.Create(&hub).Error; err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			resolver, err := NewLeadReactResolver(repository.NewLeadMiningJudgementRepositoryWithDB(database), repository.NewCustomerSessionRepositoryWithDB(database))
			if err != nil {
				t.Fatal(err)
			}
			result, err := frozenResolverRead(t, ctx, task, jctx, resolver.Customer360)
			if err != nil {
				t.Fatalf("有权威消息证明的冻结会话应可读取: %v", err)
			}
			var response struct {
				Total    int              `json:"session_count"`
				Statuses map[string]int   `json:"status_counts"`
				Recent   []map[string]any `json:"recent_sessions"`
			}
			if err := json.Unmarshal([]byte(result), &response); err != nil {
				t.Fatal(err)
			}
			if response.Total != 12 || response.Statuses["resolved"] != 12 || len(response.Statuses) != 1 || len(response.Recent) != 10 {
				t.Fatalf("列表、总数和状态必须共用冻结范围，期望12条且最近10条，实际=%s", result)
			}
			for _, item := range response.Recent {
				if id, _ := item["session_id"].(string); !strings.HasPrefix(id, "allowed-") {
					t.Fatalf("无归属、歧义或跨范围会话不得进入摘要: %s", result)
				}
			}
		})
	}
}
