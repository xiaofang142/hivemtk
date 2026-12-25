package service

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type ambiguousIdentifyAccountRepo struct {
	repository.ChannelAccountRepository
	listCalls int
}

type legacyMissAccountRepo struct {
	repository.ChannelAccountRepository
}

type namedAccountRepo struct {
	repository.ChannelAccountRepository
	account model.ChannelAccount
	rows    []model.ChannelAccount
}

type resolverGroupRepoStub struct {
	repository.ChannelGroupRepository
	group *model.ChannelGroup
	err   error
}

func (r *resolverGroupRepoStub) Available() bool { return true }
func (r *resolverGroupRepoStub) GetByCode(context.Context, string) (*model.ChannelGroup, error) {
	return r.group, r.err
}

func (r *legacyMissAccountRepo) Available() bool { return true }
func (r *legacyMissAccountRepo) GetByIdentifyCode(context.Context, string) (*model.ChannelAccount, error) {
	return nil, nil
}
func (r *legacyMissAccountRepo) GetByID(context.Context, uint, uint) (*model.ChannelAccount, error) {
	return nil, nil
}
func (r *legacyMissAccountRepo) List(context.Context, repository.ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	return nil, nil
}

func (r *namedAccountRepo) Available() bool { return true }
func (r *namedAccountRepo) GetByIdentifyCode(context.Context, string) (*model.ChannelAccount, error) {
	return nil, nil
}
func (r *namedAccountRepo) List(context.Context, repository.ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	if r.rows != nil {
		return r.rows, nil
	}
	return []model.ChannelAccount{r.account}, nil
}

func (r *ambiguousIdentifyAccountRepo) Available() bool { return true }
func (r *ambiguousIdentifyAccountRepo) GetByIdentifyCode(context.Context, string) (*model.ChannelAccount, error) {
	return nil, repository.ErrAmbiguousIdentifyCode
}
func (r *ambiguousIdentifyAccountRepo) List(context.Context, repository.ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	r.listCalls++
	return []model.ChannelAccount{{ID: 10, TenantID: 1, Name: "cid_ambiguous"}}, nil
}

func TestChannelAccountResolver_ResolveByAccountRefDoesNotFallbackAfterAmbiguousIdentifyCode(t *testing.T) {
	repo := &ambiguousIdentifyAccountRepo{}
	resolver := NewChannelAccountResolverWithRepos(repo, nil)
	ctx := tenant.WithTenantID(context.Background(), 1)

	_, err := resolver.ResolveByAccountRef(ctx, "", "cid_ambiguous")
	if !errors.Is(err, ErrChannelIdentityAmbiguous) {
		t.Fatalf("识别码歧义必须原样拒绝，实际 err=%v", err)
	}
	if repo.listCalls != 0 {
		t.Fatalf("识别码歧义后不得继续账号名回退，List 调用次数=%d", repo.listCalls)
	}
}

func TestChannelAccountResolver_ResolveByAccountRefClassifiesOnlyHealthyMissAsLegacy(t *testing.T) {
	resolver := NewChannelAccountResolverWithRepos(&legacyMissAccountRepo{}, nil)
	ctx := tenant.WithTenantID(context.Background(), 1)

	_, err := resolver.ResolveByAccountRef(ctx, "", "legacy-external-name")
	if !errors.Is(err, ErrChannelIdentityLegacyUnmatched) {
		t.Fatalf("健康查询确认无匹配必须返回 legacy miss，实际 err=%v", err)
	}
}

func TestChannelAccountResolver_ResolveByAccountRefIncompleteSearchDoesNotClaimLegacyMiss(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	rows := make([]model.ChannelAccount, 50)
	for i := range rows {
		rows[i] = model.ChannelAccount{ID: uint(i + 1), TenantID: 1, Name: "other-account"}
	}
	resolver := NewChannelAccountResolverWithRepos(&namedAccountRepo{rows: rows}, nil)
	if _, err := resolver.ResolveByAccountRef(ctx, "", "name"); !errors.Is(err, ErrChannelIdentityUnresolved) {
		t.Fatalf("满页查询不能证明无匹配账号，实际 err=%v", err)
	}
}

func TestChannelAccountResolver_ResolveByAccountRefDoesNotTreatChannelMismatchAsLegacyMiss(t *testing.T) {
	accountRepo := &namedAccountRepo{account: model.ChannelAccount{
		ID: 10, TenantID: 1, GroupCode: "sagex", Name: "store-account", Status: 1,
	}}
	resolver := NewChannelAccountResolverWithRepos(accountRepo, nil)
	ctx := tenant.WithTenantID(context.Background(), 1)

	_, err := resolver.ResolveByAccountRef(ctx, "telegram", "store-account")
	if !errors.Is(err, ErrChannelIdentityUnresolved) {
		t.Fatalf("命中账号但渠道不符必须标记为身份不确定，不能作为legacy未命中放行，实际 err=%v", err)
	}
}

func TestChannelAccountResolver_ResolveByAccountRefGroupStoreFailureIsNotLegacyMiss(t *testing.T) {
	accountRepo := &namedAccountRepo{account: model.ChannelAccount{
		ID: 10, TenantID: 1, GroupCode: "telegram", Name: "store-account", Status: 1,
	}}
	resolver := NewChannelAccountResolverWithRepos(accountRepo, nil)
	storeErr := errors.New("group store down")
	resolver.groupRepo = &resolverGroupRepoStub{err: storeErr}
	ctx := tenant.WithTenantID(context.Background(), 1)

	_, err := resolver.ResolveByAccountRef(ctx, "telegram", "store-account")
	if !errors.Is(err, storeErr) {
		t.Fatalf("分组仓储不可用必须保留故障，不得判为legacy未命中，实际 err=%v", err)
	}
}

func TestChannelAccountResolver_ResolveByAccountRefRejectsMissingTenantInMultiTenantMode(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	resolver := NewChannelAccountResolverWithRepos(&legacyMissAccountRepo{}, nil)
	_, err := resolver.ResolveByAccountRef(context.Background(), "", "999")
	if !errors.Is(err, ErrChannelTenantUnresolved) {
		t.Fatalf("多租户模式缺少租户必须拒绝，实际 err=%v", err)
	}
}

func TestChannelAccountResolver_ResolveTrustedConflictRejects(t *testing.T) {
	ctx := customEditionTestCtx()
	accA := model.ChannelAccount{ID: 10, TenantID: 1, GroupCode: "telegram", Name: "a", IdentifyCode: "cid_a", Status: 1}
	accB := model.ChannelAccount{ID: 11, TenantID: 1, GroupCode: "telegram", Name: "b", Status: 1}
	accRepo := &memAccountRepo{rows: []model.ChannelAccount{accA, accB}, nextID: 12}
	r := NewChannelAccountResolverWithRepos(accRepo, nil)

	if _, err := r.ResolveTrusted(ctx, "", "telegram", ""); err == nil {
		t.Fatalf("空识别码必须拒绝")
	}
	if _, err := r.ResolveTrusted(ctx, "cid_a", "qq", ""); err == nil {
		t.Fatalf("识别码渠道与请求渠道冲突必须拒绝")
	}
	if _, err := r.ResolveTrusted(ctx, "cid_a", "telegram", "11"); err == nil {
		t.Fatalf("显式账号引用冲突必须拒绝")
	}
	r.groupRepo = &resolverGroupRepoStub{group: &model.ChannelGroup{Code: "telegram", Enabled: false}}
	if _, err := r.ResolveTrusted(ctx, "cid_a", "telegram", "10"); !errors.Is(err, ErrChannelIdentityInvalid) {
		t.Fatalf("分组停用必须拒绝，err=%v", err)
	}
}

func TestChannelIdentity_StableSelfAndUnknown(t *testing.T) {
	ctx := context.Background()
	acc := &model.ChannelAccount{ID: 10, TenantID: 1, Type: "dm", IdentifyCode: "cid_a", SelfIdentifyName: "显示名"}
	accRepo := &memAccountRepo{rows: []model.ChannelAccount{*acc}, nextID: 11}
	r := &ChannelAccountResolver{accountRepo: accRepo}
	ir := NewChannelIdentityResolver(r)

	got, err := ir.IdentifySpeaker(ctx, 1, 10, "dm", "stable-self-1", "stable-self-1", nil)
	if err != nil || !got.Self || got.Role != "self" {
		t.Fatalf("稳定 self ID 应判自己，got=%+v err=%v", got, err)
	}
	got, err = ir.IdentifySpeaker(ctx, 1, 10, "dm", "cid_a", "display-name", nil)
	if err != nil || got.Self || got.Role != "unknown" || !IsUnknownIdentity(got) {
		t.Fatalf("识别码/显示名不得当 self，got=%+v err=%v", got, err)
	}
	members := []GroupMemberRole{{PlatformUserID: "u1", Role: "customer"}, {PlatformUserID: "u1", Role: "agent"}}
	if _, err := ir.IdentifySpeaker(ctx, 1, 10, "group", "u1", "self-id", members); err == nil {
		t.Fatalf("同一成员角色冲突必须拒绝")
	}
	got, err = ir.IdentifySpeaker(ctx, 1, 10, "group", "u2", "self-id", []GroupMemberRole{{PlatformUserID: "u2", Role: "customer"}})
	if err != nil || got.Self || got.Role != "customer" {
		t.Fatalf("群成员角色应生效，got=%+v err=%v", got, err)
	}
}

type memInboundArchive struct {
	seen    map[string]bool
	last    int64
	rows    []*model.MessageHub
	failErr error
}

func (m *memInboundArchive) Available() bool { return true }
func (m *memInboundArchive) Exists(_ context.Context, _ uint, event string) (bool, error) {
	return m.seen[event], m.failErr
}
func (m *memInboundArchive) LastTimestamp(context.Context, uint, string) (int64, error) {
	return m.last, m.failErr
}
func (m *memInboundArchive) Archive(_ context.Context, hub *model.MessageHub) error {
	if m.failErr != nil {
		return m.failErr
	}
	if m.seen[hub.MsgID] {
		return ErrInboundDuplicate
	}
	m.seen[hub.MsgID] = true
	m.rows = append(m.rows, hub)
	return nil
}

type memInboundTrigger struct{ calls int }

func (m *memInboundTrigger) Trigger(context.Context, *model.MessageHub, *ChannelIdentity) (string, error) {
	m.calls++
	return "triggered", nil
}

func TestChannelInbound_ReplayOutOfOrderAndPersistFailure(t *testing.T) {
	ctx := context.Background()
	archive := &memInboundArchive{seen: map[string]bool{}}
	trigger := &memInboundTrigger{}
	o := NewChannelInboundOrchestrator(archive, nil, trigger)
	base := &model.InboundMessage{EventID: "e1", Source: "webhook", GroupCode: "telegram", TenantID: 1, ConversationID: "c1", SenderID: "u1", Content: "hi", Timestamp: 100}
	out, err := o.DeliverAndArchive(ctx, base)
	if err != nil || out.Status != "archived" || out.Automation != "skipped_unknown" || trigger.calls != 0 {
		t.Fatalf("无身份应归档但跳过业务，out=%+v err=%v calls=%d", out, err, trigger.calls)
	}
	out, err = o.DeliverAndArchive(ctx, base)
	if !errors.Is(err, ErrInboundDuplicate) || out.Status != "duplicate" || trigger.calls != 0 {
		t.Fatalf("重放必须显式拒绝，out=%+v err=%v", out, err)
	}
	archive.last = 200
	out, err = o.DeliverAndArchive(ctx, &model.InboundMessage{EventID: "e2", Source: "webhook", TenantID: 1, ConversationID: "c1", Timestamp: 150})
	if !errors.Is(err, ErrInboundOutOfOrder) || out.Status != "out_of_order" {
		t.Fatalf("乱序必须显式标记，out=%+v err=%v", out, err)
	}
	archive.failErr = errors.New("db down")
	out, err = o.DeliverAndArchive(ctx, &model.InboundMessage{EventID: "e3", Source: "webhook", TenantID: 1})
	if !errors.Is(err, ErrInboundPersistFailed) || out.Status != "persist_failed" {
		t.Fatalf("持久化失败必须显式返回，out=%+v err=%v", out, err)
	}
}

type pagingAccountRepo struct {
	repository.ChannelAccountRepository
	rows       []model.ChannelAccount
	listCalled int
}

func (p *pagingAccountRepo) Available() bool { return true }
func (p *pagingAccountRepo) GetByID(_ context.Context, tid, id uint) (*model.ChannelAccount, error) {
	for i := range p.rows {
		if p.rows[i].TenantID == tid && p.rows[i].ID == id {
			c := p.rows[i]
			return &c, nil
		}
	}
	return nil, nil
}
func (p *pagingAccountRepo) List(_ context.Context, opts repository.ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	p.listCalled++
	var out []model.ChannelAccount
	for _, r := range p.rows {
		if r.TenantID != opts.TenantID || r.GroupCode != opts.GroupCode || r.Status != 1 {
			continue
		}
		out = append(out, r)
	}
	start, end := opts.Offset, opts.Offset+opts.Limit
	if start > len(out) {
		start = len(out)
	}
	if end > len(out) || opts.Limit <= 0 {
		end = len(out)
	}
	return out[start:end], nil
}

func TestChannelDispatch_StickyChannelAndPagination(t *testing.T) {
	ctx := context.Background()
	rows := []model.ChannelAccount{
		{TenantID: 1, ID: 1, GroupCode: "telegram", Name: "a", Status: 1},
		{TenantID: 1, ID: 2, GroupCode: "wecom", Name: "b", Status: 1},
	}
	accRepo := &pagingAccountRepo{rows: rows}
	conv := &dispatchConversationRepoStub{conv: &model.InboxConversation{TenantID: 1, GroupCode: "telegram", AccountID: "2", ConversationID: "conv-1"}}
	svc := NewChannelDispatchServiceWithRepos(nil, conv, accRepo)

	got, err := svc.PickAccount(ctx, DispatchPickInput{TenantID: 1, Channel: "telegram", ConversationID: "conv-1"})
	if err == nil {
		t.Fatalf("跨渠道粘性记录必须拒绝，got=%+v", got)
	}
	rows = rows[:1]
	for i := 3; i <= 602; i++ {
		rows = append(rows, model.ChannelAccount{TenantID: 1, ID: uint(i), GroupCode: "telegram", Name: "acc" + strconv.Itoa(i), Status: 1})
	}
	accRepo = &pagingAccountRepo{rows: rows}
	svc = NewChannelDispatchServiceWithRepos(nil, &dispatchConversationRepoStub{}, accRepo)
	picked := map[uint]bool{}
	for i := 0; i < 20; i++ {
		got, err = svc.PickAccount(ctx, DispatchPickInput{TenantID: 1, Channel: "telegram"})
		if err != nil {
			t.Fatalf("选号失败: %v", err)
		}
		picked[got.AccountID] = true
	}
	if accRepo.listCalled < 2 {
		t.Fatalf("超过 500 候选应触发分页，实际调用次数=%d", accRepo.listCalled)
	}
	var sawLast bool
	for i := 0; i < 700; i++ {
		got, err = svc.PickAccount(ctx, DispatchPickInput{TenantID: 1, Channel: "telegram"})
		if err != nil {
			t.Fatalf("选号失败: %v", err)
		}
		if got.AccountID == 602 {
			sawLast = true
			break
		}
	}
	if !sawLast || len(picked) < 2 {
		t.Fatalf("分页后应覆盖全部候选，sawLast=%v picked=%d", sawLast, len(picked))
	}
}
