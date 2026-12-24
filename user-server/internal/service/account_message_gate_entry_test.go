package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestAccountMessageGate_ModuleEntriesKeepScope(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	var seen []AccountMessageScope
	gate := &AccountMessageGate{resolve: func(_ context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
		seen = append(seen, scope)
		return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(9), LeadMiningAgentID: uintPtr(8),
			GroupReplyEnabled: true, PrivateLeadEnabled: true, GroupReplyMessageThreshold: 1, PrivateReplyMessageThreshold: 1,
			GroupLeadMessageThreshold: 20, PrivateLeadMessageThreshold: 2}, nil
	}}
	reply := &AutoReplyService{gate: gate}
	lead := &LeadDiscoveryService{gate: gate}
	scope := AccountMessageScope{Namespace: AccountNamespacePlatform, GroupCode: "qq", AccountID: "41", IsGroup: true}
	require.True(t, reply.Enabled(ctx, "qq", "41", scope))
	require.False(t, lead.Enabled(ctx, "qq", "41", scope))
	scope.IsGroup = false
	require.False(t, reply.Enabled(ctx, "qq", "41", scope))
	require.True(t, lead.Enabled(ctx, "qq", "41", scope))
	require.False(t, reply.Enabled(ctx, "qq", "41"))
	require.False(t, lead.Enabled(ctx, "qq", "41"))
	require.Len(t, seen, 4)
	require.True(t, seen[0].IsGroup)
	require.Equal(t, AccountNamespacePlatform, seen[0].Namespace)
}

func TestAccountMessageGate_IngressUsesConversationPolicy(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	var seen AccountMessageScope
	gate := &AccountMessageGate{resolve: func(_ context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
		seen = scope
		return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(9),
			GroupReplyEnabled: true, GroupReplyMessageThreshold: 1, PrivateReplyMessageThreshold: 1}, nil
	}}
	trigger := &fakeAITrigger{}
	svc := &InboxIngressService{aiTrigger: trigger, autoReplySvc: &AutoReplyService{gate: gate}}
	event := &model.MessageEvent{GroupCode: "qq", EventID: "event", SenderID: "customer", Content: "hello", IsGroup: true,
		Extra: map[string]any{"account_id": "41", "account_namespace": AccountNamespacePlatform}}
	svc.triggerAIForEvent(ctx, event)
	require.Equal(t, 1, trigger.called)
	require.Equal(t, AccountNamespacePlatform, seen.Namespace)
	require.True(t, seen.IsGroup)
	event.IsGroup = false
	svc.triggerAIForEvent(ctx, event)
	require.Equal(t, 1, trigger.called)
}

type policyPlatformMappings struct {
	repository.PlatformChannelAccountRepository
	err   error
	calls int
}

func (p *policyPlatformMappings) Synchronize(context.Context) error { p.calls++; return p.err }

func TestChannelAccountPolicy_ManageSynchronizesBeforeListing(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	repo, managed := seedManageAccounts()
	mappings := &policyPlatformMappings{}
	svc := &channelAccountManageService{repo: repo, mgmt: managed, platformMappings: mappings}
	_, _, err := svc.ListManaged(ctx, 1, dto.ChannelAccountListQuery{})
	require.NoError(t, err)
	require.Equal(t, 1, mappings.calls)
	mappings.err = errors.New("mapping unavailable")
	_, _, err = svc.ListManaged(ctx, 1, dto.ChannelAccountListQuery{})
	require.ErrorIs(t, err, mappings.err)
	_, _, err = svc.ListManaged(ctx, 2, dto.ChannelAccountListQuery{})
	require.Error(t, err)
	require.Equal(t, 2, mappings.calls)
}

func TestAccountMessageGate_WebhookEntriesRejectDisabledPolicy(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	for _, entry := range []string{"direct", "unified", "orchestrator", "queued"} {
		t.Run(entry, func(t *testing.T) {
			var seen []AccountMessageScope
			svc := &WebhookService{messageGate: &AccountMessageGate{resolve: func(_ context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
				seen = append(seen, scope)
				return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(9),
					GroupReplyMessageThreshold: 1, PrivateReplyMessageThreshold: 1}, nil
			}}}
			p := &ParsedPayload{Content: "hello", Extra: map[string]any{"account_namespace": AccountNamespacePlatform}}
			hub := &model.MessageHub{GroupCode: "qq", AccountID: "41", IsGroup: true, Extra: model.JSONMap{"account_namespace": AccountNamespacePlatform}}
			switch entry {
			case "direct":
				svc.triggerSalesEngine(ctx, ChannelQQ, "41", p, hub)
			case "unified":
				svc.TriggerInboundAI(ctx, "qq", "41", "", "customer", "hello", "", WithAccountNamespace(AccountNamespacePlatform), WithGroup("group", "group"))
			case "orchestrator":
				require.False(t, svc.triggerSmartOrchestrator(ctx, ChannelQQ, "41", p, hub))
			case "queued":
				svc.runAIGeneration(ctx, ChannelQQ, "41", p, hub, nil, nil)
			}
			require.Len(t, seen, 1)
			require.Equal(t, AccountNamespacePlatform, seen[0].Namespace)
			require.Equal(t, "41", seen[0].AccountID)
			require.True(t, seen[0].IsGroup)
		})
	}
}

func TestAccountMessageGate_BoundAgentUsesCanonicalDecision(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	want := &AgentContext{AgentID: 9, Name: "canonical"}
	agents := &AIAgentService{cache: map[agentCacheKey]*agentCacheEntry{
		{tenantID: 7, agentID: 9}: {ctx: want, expiresAt: time.Now().Add(time.Minute)},
	}}
	svc := &WebhookService{agentBindingSvc: &ChannelAgentBindingService{agentSvc: agents}, messageGate: &AccountMessageGate{
		resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
			return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(9),
				GroupReplyEnabled: true, GroupReplyMessageThreshold: 1, PrivateReplyMessageThreshold: 1}, nil
		},
	}}
	scope := AccountMessageScope{Namespace: AccountNamespacePlatform, GroupCode: "qq", AccountID: "41", IsGroup: true}
	verified, err := svc.accountReplyContext(ctx, scope)
	require.NoError(t, err)
	got, err := svc.loadAgentForChannel(verified, ChannelQQ, "41", "group")
	require.NoError(t, err)
	require.Same(t, want, got)
	hub := newInboundHubMessage("qq", "41", "group", "customer", "hello", "event", &TriggerInboundMeta{AccountNamespace: AccountNamespacePlatform, IsGroup: true})
	require.Equal(t, AccountNamespacePlatform, hub.Extra["account_namespace"])
}

func TestAccountMessageGate_ContextReuseRequiresCurrentTenant(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	var resolveCalls int
	svc := &WebhookService{messageGate: &AccountMessageGate{resolve: func(_ context.Context, _ AccountMessageScope) (*model.ChannelAccount, error) {
		resolveCalls++
		return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(9),
			GroupReplyEnabled: true, GroupReplyMessageThreshold: 1, PrivateReplyMessageThreshold: 1}, nil
	}}}
	scope := AccountMessageScope{Namespace: AccountNamespacePlatform, GroupCode: "qq", AccountID: "41", IsGroup: true}
	verified, err := svc.accountReplyContext(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, 1, resolveCalls)

	_, err = svc.accountReplyContextForEntry(tenant.WithTenantID(verified, 8), scope)
	require.Error(t, err)
	require.Equal(t, 2, resolveCalls)

	_, err = svc.accountReplyContextForEntry(tenant.WithSystemScope(verified), scope)
	require.Error(t, err)
	require.Equal(t, 2, resolveCalls)
}

func TestAccountMessageGate_DirectAdapterEstablishesNamespace(t *testing.T) {
	for _, tc := range []struct {
		channel   WebhookChannel
		namespace string
	}{
		{ChannelTelegram, AccountNamespacePlatform}, {ChannelDouyin, AccountNamespaceChannel},
	} {
		p := &ParsedPayload{Content: "hello"}
		hub := &model.MessageHub{GroupCode: string(tc.channel), AccountID: "41"}
		svc := &WebhookService{dispatchChannelFn: func(context.Context, WebhookChannel, string, *ParsedPayload, []byte, map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
			return hub, nil, nil
		}}
		event := &model.WebhookEvent{TenantID: 7, EventID: "event", GroupCode: string(tc.channel)}
		svc.handleJob(tenant.WithTenantID(context.Background(), 7), &webhookJob{event: event, payload: p, channel: tc.channel, account: "41"})
		require.True(t, event.Processed)
		require.Equal(t, tc.namespace, p.Extra["account_namespace"])
		require.Equal(t, tc.namespace, hub.Extra["account_namespace"])
	}
}

func TestAccountMessageGate_DirectAdapterRejectsConflictingNamespace(t *testing.T) {
	p := &ParsedPayload{Extra: map[string]any{"account_namespace": AccountNamespaceChannel}}
	hub := &model.MessageHub{GroupCode: "qq", AccountID: "41"}
	require.False(t, establishWebhookAccountNamespace(ChannelQQ, p, hub))
	p.Extra = nil
	hub.Extra = model.JSONMap{"account_namespace": AccountNamespaceChannel}
	require.False(t, establishWebhookAccountNamespace(ChannelQQ, p, hub))
}
