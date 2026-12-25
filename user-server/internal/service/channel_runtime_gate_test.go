package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func TestChannelRowStatusGate_UsesAccountAndGroupState(t *testing.T) {
	ctx := context.Background()
	accounts := &memAccountRepo{rows: []model.ChannelAccount{
		{ID: 10, TenantID: 1, GroupCode: "telegram", Name: "a", IdentifyCode: "cid_a", Status: 1},
	}}
	group := &model.ChannelGroup{Code: "telegram", Enabled: true}
	gate := &channelRowStatusGate{accounts: accounts, groups: &resolverGroupRepoStub{group: group}}
	got, err := gate.RequireRunnable(ctx, 1, 10)
	if err != nil || got == nil || got.AccountID != 10 || got.TenantID != 1 || got.GroupCode != "telegram" || got.IdentifyCode != "cid_a" {
		t.Fatalf("启用的分组与账号应放行，got=%+v err=%v", got, err)
	}
	group.Enabled = false
	if _, err := gate.RequireRunnable(ctx, 1, 10); !errors.Is(err, ErrChannelDisabled) {
		t.Fatalf("分组停用必须拒绝，err=%v", err)
	}
	group.Enabled = true
	accounts.rows[0].Status = 0
	if _, err := gate.RequireRunnable(ctx, 1, 10); !errors.Is(err, ErrChannelAccountDisabled) {
		t.Fatalf("账号停用必须拒绝，err=%v", err)
	}
	accounts.rows[0].Status = 1
	if _, err := gate.RequireRunnable(ctx, 0, 10); !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("缺租户必须拒绝，err=%v", err)
	}
	if _, err := gate.RequireRunnable(ctx, 1, 0); !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("缺账号必须拒绝，err=%v", err)
	}
	storeErr := errors.New("group repo down")
	gate.groups = &resolverGroupRepoStub{err: storeErr}
	if _, err := gate.RequireRunnable(ctx, 1, 10); !errors.Is(err, storeErr) {
		t.Fatalf("分组查询故障必须上抛，err=%v", err)
	}
	gate.groups = &resolverGroupRepoStub{group: &model.ChannelGroup{Code: "telegram", Enabled: true}}
	accounts.err = errors.New("account repo down")
	if _, err := gate.RequireRunnable(ctx, 1, 10); err == nil {
		t.Fatalf("账号查询故障必须上抛")
	}
}

type stubRunnableGate struct {
	reject map[uint]error
	errAll error
	calls  []uint
}

func (g *stubRunnableGate) RequireRunnable(_ context.Context, tenantID, accountID uint) (*ResolvedChannelAccount, error) {
	g.calls = append(g.calls, accountID)
	if g.errAll != nil {
		return nil, g.errAll
	}
	if e, ok := g.reject[accountID]; ok {
		return nil, e
	}
	return &ResolvedChannelAccount{TenantID: tenantID, AccountID: accountID, GroupCode: "telegram"}, nil
}

func TestChannelDispatch_RuntimeGateEnforcedAtPick(t *testing.T) {
	ctx := context.Background()
	accRepo := &pagingAccountRepo{rows: []model.ChannelAccount{
		{TenantID: 1, ID: 1, GroupCode: "telegram", Name: "a", Status: 1},
		{TenantID: 1, ID: 2, GroupCode: "telegram", Name: "b", Status: 1},
	}}
	gate := &stubRunnableGate{reject: map[uint]error{1: ErrChannelAccountDisabled}}
	svc := NewChannelDispatchServiceWithGate(nil, &dispatchConversationRepoStub{}, accRepo, gate)

	for i := 0; i < 6; i++ {
		got, err := svc.PickAccount(ctx, DispatchPickInput{TenantID: 1, Channel: "telegram"})
		if err != nil || got.AccountID != 2 {
			t.Fatalf("停用账号不得参与均衡，第 %d 轮 got=%+v err=%v", i, got, err)
		}
	}

	gate.errAll = ErrChannelDisabled
	if got, err := svc.PickAccount(ctx, DispatchPickInput{TenantID: 1, Channel: "telegram"}); err == nil {
		t.Fatalf("分组停用必须拒绝选号，got=%+v", got)
	}

	gate.errAll = nil
	sticky := NewChannelDispatchServiceWithGate(nil, &dispatchConversationRepoStub{
		conv: &model.InboxConversation{TenantID: 1, GroupCode: "telegram", AccountID: "1", ConversationID: "conv-1"},
	}, accRepo, gate)
	if got, err := sticky.PickAccount(ctx, DispatchPickInput{TenantID: 1, Channel: "telegram", ConversationID: "conv-1"}); err == nil {
		t.Fatalf("粘停用的账号必须拒绝、不得换号，got=%+v", got)
	}
	if got, err := sticky.PickAccount(ctx, DispatchPickInput{TenantID: 1, Channel: "telegram", PreferredAccountID: 1}); err == nil {
		t.Fatalf("preferred 停用的账号必须拒绝、不得换号，got=%+v", got)
	}
}

func TestChannelDispatch_ExplicitOutboundUsesGate(t *testing.T) {
	previous := BridgeOutboxChannels()
	SetBridgeOutboxChannels(append(append([]string{}, previous...), "telegram"))
	t.Cleanup(func() {
		if len(previous) > 0 {
			SetBridgeOutboxChannels(previous)
		}
	})

	ctx := context.Background()
	accRepo := &memAccountRepo{rows: []model.ChannelAccount{
		{ID: 9, TenantID: 1, GroupCode: "telegram", Name: "a", Status: 1},
	}, nextID: 10}
	gate := &stubRunnableGate{errAll: ErrChannelDisabled}
	svc := NewChannelDispatchServiceWithGate(
		&resolverGroupRepoStub{group: &model.ChannelGroup{Code: "telegram", Enabled: true}},
		&dispatchConversationRepoStub{},
		accRepo,
		gate,
	)

	if _, err := svc.ResolveExplicitOutboundAccount(ctx, 1, "telegram", "9"); err == nil {
		t.Fatalf("显式账号也必须过启停闸门，闸门拒绝时应拒绝")
	}
}

func TestChannelInbound_SelfAndGroupRolesReachBusinessGate(t *testing.T) {
	ctx := context.Background()
	accRepo := &memAccountRepo{rows: []model.ChannelAccount{
		{ID: 10, TenantID: 1, GroupCode: "telegram", Name: "a", IdentifyCode: "cid_a", Status: 1},
	}, nextID: 11}
	resolver := NewChannelIdentityResolver(NewChannelAccountResolverWithRepos(accRepo, nil))
	archive := &memInboundArchive{seen: map[string]bool{}}
	trigger := &memInboundTrigger{}
	o := NewChannelInboundOrchestrator(archive, resolver, trigger)

	out, err := o.DeliverAndArchive(ctx, &model.InboundMessage{
		EventID: "e-self", Source: "webhook", GroupCode: "telegram", TenantID: 1,
		AccountRef: "10", SenderID: "stable-self", SelfPlatformID: "stable-self", Timestamp: 100,
	})
	if err != nil || out.IdentityRole != "self" || out.Automation != "triggered" || trigger.calls != 1 {
		t.Fatalf("稳定 self ID 应判自己并触发，out=%+v err=%v calls=%d", out, err, trigger.calls)
	}

	out, err = o.DeliverAndArchive(ctx, &model.InboundMessage{
		EventID: "e-customer", Source: "webhook", GroupCode: "telegram", TenantID: 1,
		AccountRef: "10", SenderID: "u1", SelfPlatformID: "stable-self", IsGroup: true,
		MemberRoles: []model.InboundMemberRole{{PlatformUserID: "u1", Role: "customer"}}, Timestamp: 110,
	})
	if err != nil || out.IdentityRole != "customer" || out.Automation != "triggered" || trigger.calls != 2 {
		t.Fatalf("群成员角色应进入识别并触发，out=%+v err=%v calls=%d", out, err, trigger.calls)
	}

	out, err = o.DeliverAndArchive(ctx, &model.InboundMessage{
		EventID: "e-unknown", Source: "webhook", GroupCode: "telegram", TenantID: 1,
		AccountRef: "10", SenderID: "u-unknown", SelfPlatformID: "stable-self", IsGroup: true, Timestamp: 120,
	})
	if err != nil || out.Automation != "skipped_unknown" || trigger.calls != 2 {
		t.Fatalf("unknown 必须跳过业务，out=%+v err=%v calls=%d", out, err, trigger.calls)
	}
}

type memChannelArchiveStore struct {
	rows          map[string]*model.MessageHub
	last          *model.MessageHub
	err           error
	tenantsSeen   []uint
	createdTenant uint
}

func (s *memChannelArchiveStore) GetByMsgID(ctx context.Context, msgID string) (*model.MessageHub, error) {
	if tid, ok := tenant.FromContext(ctx); ok {
		s.tenantsSeen = append(s.tenantsSeen, tid)
	}
	if s.err != nil {
		return nil, s.err
	}
	if row := s.rows[msgID]; row != nil {
		return row, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *memChannelArchiveStore) GetLastInboundByConversation(ctx context.Context, _ string) (*model.MessageHub, error) {
	if tid, ok := tenant.FromContext(ctx); ok {
		s.tenantsSeen = append(s.tenantsSeen, tid)
	}
	if s.err != nil {
		return nil, s.err
	}
	if s.last == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return s.last, nil
}

func (s *memChannelArchiveStore) Create(ctx context.Context, hub *model.MessageHub) error {
	if tid, ok := tenant.FromContext(ctx); ok {
		s.createdTenant = tid
	}
	if s.err != nil {
		return s.err
	}
	if s.rows == nil {
		s.rows = map[string]*model.MessageHub{}
	}
	s.rows[hub.MsgID] = hub
	return nil
}

func TestChannelInboundArchive_RealStoreSeam(t *testing.T) {
	ctx := context.Background()
	store := &memChannelArchiveStore{rows: map[string]*model.MessageHub{}}
	adapter := NewInboundArchiveWithStore(store)

	if ok, err := adapter.Exists(ctx, 42, "missing"); err != nil || ok {
		t.Fatalf("未命中应为 false/nil，ok=%v err=%v", ok, err)
	}
	hub := &model.MessageHub{TenantID: 42, MsgID: "e1", GroupCode: "telegram", Direction: "inbound", SentAt: time.UnixMilli(1234)}
	if err := adapter.Archive(ctx, hub); err != nil {
		t.Fatalf("归档失败: %v", err)
	}
	if store.createdTenant != 42 {
		t.Fatalf("归档必须带事件租户上下文，got=%d", store.createdTenant)
	}
	if ok, err := adapter.Exists(ctx, 42, "e1"); err != nil || !ok {
		t.Fatalf("已归档事件应命中，ok=%v err=%v", ok, err)
	}
	store.last = hub
	ts, err := adapter.LastTimestamp(ctx, 42, "conv-1")
	if err != nil || ts != 1234 {
		t.Fatalf("最后时间戳应取同源 SentAt，ts=%d err=%v", ts, err)
	}

	store.err = errors.New("db down")
	if _, err := adapter.Exists(ctx, 42, "e-x"); err == nil {
		t.Fatalf("查重故障必须上抛")
	}
	for _, seen := range store.tenantsSeen {
		if seen != 42 {
			t.Fatalf("所有仓储读必须带租户上下文，got=%d", seen)
		}
	}
}

func TestChannelInbound_ArchiveSentAtFromEnvelopeMilli(t *testing.T) {
	ctx := context.Background()
	archive := &memInboundArchive{seen: map[string]bool{}}
	o := NewChannelInboundOrchestrator(archive, nil, nil)
	_, err := o.DeliverAndArchive(ctx, &model.InboundMessage{
		EventID: "e-ts", Source: "webhook", GroupCode: "telegram", TenantID: 1,
		ConversationID: "c1", SenderID: "u1", Timestamp: 1700000000000,
	})
	if err != nil || len(archive.rows) != 1 {
		t.Fatalf("归档应成功，err=%v rows=%d", err, len(archive.rows))
	}
	if got := archive.rows[0].SentAt.UnixMilli(); got != 1700000000000 {
		t.Fatalf("SentAt 应等于信封 UnixMilli，got=%d", got)
	}
}

func TestChannelDispatch_ExplicitOutboundOffModeDefaultsTenant(t *testing.T) {
	previousChannels := BridgeOutboxChannels()
	SetBridgeOutboxChannels(append(append([]string{}, previousChannels...), "telegram"))
	t.Cleanup(func() {
		if len(previousChannels) > 0 {
			SetBridgeOutboxChannels(previousChannels)
		}
	})
	previousMode := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	tenant.SetMode(tenant.ModeOff)

	ctx := context.Background()
	accRepo := &memAccountRepo{rows: []model.ChannelAccount{
		{ID: 9, TenantID: 1, GroupCode: "telegram", Name: "a", Status: 1},
	}, nextID: 10}
	svc := NewChannelDispatchServiceWithRepos(repository.NewChannelGroupRepositoryWithDB(nil), &dispatchConversationRepoStub{}, accRepo)

	got, err := svc.ResolveExplicitOutboundAccount(ctx, 0, "telegram", "9")
	if err != nil || got != "9" {
		t.Fatalf("off 模式缺租户应按默认租户解析出账号，got=%q err=%v", got, err)
	}

	tenant.SetMode(tenant.ModeOn)
	if _, err := svc.ResolveExplicitOutboundAccount(context.Background(), 0, "telegram", "9"); err == nil {
		t.Fatal("on 模式缺租户必须显式失败，不能回落到默认租户")
	}
}
