package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestLeadIdentity_UnknownChannelStable(t *testing.T) {
	a := leadMiningUnifiedIDFor("sms", "acct-1", "+8613800000000")
	b := leadMiningUnifiedIDFor("sms", "acct-1", "+8613800000000")
	if a == "" || a != b {
		t.Fatalf("未知渠道身份键必须稳定，实际 a=%q b=%q", a, b)
	}
	c := leadMiningUnifiedIDFor("sms", "acct-2", "+8613800000000")
	if c == a {
		t.Fatalf("不同账号的身份键不得碰撞：a=%q c=%q", a, c)
	}
}

func TestLeadIdentity_PersonalWechatRequiresTenantScope(t *testing.T) {
	require.Equal(t, "qq:member", leadMiningUnifiedIDFor("qq", "acct-1", "member"))
	require.Empty(t, leadMiningUnifiedIDFor("personal_wx", "acct-1", "wxid-1"))
	ctx := tenant.OnlyTenant(t.Context(), 7)
	first, err := newPersonalWechatIdentity(ctx, 7, "personal_wx", "acct-1", "wxid-1")
	require.NoError(t, err)
	require.NotEmpty(t, first.unifiedID)
	second, err := newPersonalWechatIdentity(ctx, 7, "wx_personal", "acct-1w", "xid-1")
	require.NoError(t, err)
	require.NotEqual(t, first.unifiedID, second.unifiedID)
}

func TestLeadIdentity_ResolveCustomerStableAndSourceAccount(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	db := testutil.NewTestDB(t, &model.Customer{})
	if db == nil {
		t.Fatal("真实 PostgreSQL 测试库不可达：客户身份归一不能跳过")
	}
	repo := repository.NewCustomerRepository()
	svc := &Service{custRepo: repo}
	ctx := tenant.WithTenantID(context.Background(), 6601)
	hub := &model.MessageHub{TenantID: 6601, GroupCode: "sms", AccountID: "acct-1", SenderID: "+8613800000000", SenderName: "张三", ConversationID: "conv-1", MsgID: "msg-1"}
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91}
	c1, err := svc.resolveLeadCycleCustomer(ctx, identity, hub)
	require.NoError(t, err)
	c2, err := svc.resolveLeadCycleCustomer(ctx, identity, hub)
	require.NoError(t, err)
	require.Equal(t, c1.ID, c2.ID)
	require.Equal(t, "acct-1", c1.SourceAccountID)
	require.Equal(t, "conv-1", c1.SourceConversationID)
	require.Equal(t, "msg-1", c1.SourceMessageID)
	hub.AccountID = "acct-1-renamed"
	alias, err := svc.resolveLeadCycleCustomer(ctx, identity, hub)
	require.NoError(t, err)
	require.Equal(t, c1.ID, alias.ID)
	require.Equal(t, "acct-1", alias.SourceAccountID)
	hub.AccountID = "acct-2"
	identity.CanonicalAccountID = 92
	c3, err := svc.resolveLeadCycleCustomer(ctx, identity, hub)
	require.NoError(t, err)
	require.NotEqual(t, c1.ID, c3.ID)
	require.NotEqual(t, c1.UnifiedID, c3.UnifiedID)
	require.Equal(t, "acct-2", c3.SourceAccountID)
}
