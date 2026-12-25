package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestLeadDiscovery_UsesVerifiedCanonicalAccountAndGroupContext(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ConversationContext{}, &model.ChannelGroup{}, &model.ChannelAccount{})
	ctx := tenant.OnlyTenant(context.Background(), 701)
	repo := repository.NewConversationContextRepositoryWithDB(database)
	queue := make(chan *model.MessageHub, 2)
	mining := &Service{queue: queue, channelResolver: NewChannelAccountResolverWithRepos(
		repository.NewChannelAccountRepositoryWithDB(database), repository.NewChannelGroupRepositoryWithDB(database))}
	calls := 0
	svc := &LeadDiscoveryService{mining: mining, gate: trustedAnalysisGate(true, &calls),
		ctxSvc: NewConversationContextServiceWithRepo(repo)}
	for index, sender := range []string{"member-A", "member-B"} {
		hub := &model.MessageHub{ID: uint(index + 1), TenantID: 701, GroupCode: "qq", AccountID: "41",
			ConversationID: sender + "-conversation", SenderID: sender, IsGroup: true, GroupID: "group-7",
			Direction: "inbound", Content: "需要设备", MsgType: "text", MsgID: sender,
			Extra: model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_eligible": true, "analysis_account_id": "91"}}
		svc.Process(ctx, hub)
		select {
		case queued := <-queue:
			if queued == nil || queued.ID != hub.ID {
				t.Fatal("应将持久化消息引用交给发掘队列")
			}
		default:
			t.Fatal("已核实开启的账号消息应进入发掘队列")
		}
	}
	if calls != 2 {
		t.Fatalf("每条消息应只解析一次策略，实际 %d", calls)
	}
	rows, err := repo.List(ctx, 91, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("规范账号91的群上下文应合并为一行，实际 %+v err=%v", rows, err)
	}
	if rows[0].ExternalConversationID != leadHistoryConversationID(&model.MessageHub{GroupCode: "qq", IsGroup: true, GroupID: "group-7"}) ||
		rows[0].MemberRoles["member-A"] != "member" || rows[0].MemberRoles["member-B"] != "member" {
		t.Fatalf("共享上下文应以群ID聚合成员，实际 %+v", rows[0])
	}
	if len(rows[0].Tags) != 1 || rows[0].Tags[0] != "note:lead_mining:线索发现链路已介入" {
		t.Fatalf("群上下文备注应幂等保存，实际 %+v", rows[0].Tags)
	}
	if rows, err := repo.List(ctx, 41, 10); err != nil || len(rows) != 0 {
		t.Fatalf("外部数值账号41不得作为规范账号写入，实际 %+v err=%v", rows, err)
	}
}

func TestLeadDiscovery_NilMiningDoesNotResolveFallback(t *testing.T) {
	calls := 0
	svc := &LeadDiscoveryService{gate: &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		calls++
		return nil, ErrChannelIdentityUnresolved
	}}}
	svc.Process(tenant.OnlyTenant(context.Background(), 701), &model.MessageHub{
		GroupCode: "qq", AccountID: "41", ConversationID: "peer-7",
		Extra: model.JSONMap{"account_namespace": AccountNamespacePlatform},
	})
	if calls != 0 {
		t.Fatalf("未装配发掘服务时不得构造回落服务或查询账号，实际解析%d次", calls)
	}
}
