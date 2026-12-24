package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestLeadGroupCustomerIdentity_FollowsSenderAcrossGroups(t *testing.T) {
	svc := &Service{custRepo: newFakeCustRepo()}
	ctx := tenant.WithTenantID(context.Background(), 7)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91}
	hub := &model.MessageHub{TenantID: 7, GroupCode: "qq", AccountID: "91", IsGroup: true,
		GroupID: "g-100", ConversationID: "g-100", SenderID: "buyer-1", SenderName: "张三"}

	first, err := svc.resolveLeadCycleCustomer(ctx, identity, hub)
	require.NoError(t, err)
	require.Equal(t, "张三", first.Name)
	require.Equal(t, "buyer-1", first.QQOpenID)
	require.NotContains(t, first.UnifiedID, "grp:")

	hub.GroupID, hub.ConversationID = "g-200", "g-200"
	sameSender, err := svc.resolveLeadCycleCustomer(ctx, identity, hub)
	require.NoError(t, err)
	require.Equal(t, first.ID, sameSender.ID)
	require.Equal(t, first.UnifiedID, sameSender.UnifiedID)

	hub.GroupID, hub.ConversationID = "g-100", "g-100"
	hub.SenderID, hub.SenderName = "buyer-2", "李四"
	otherSender, err := svc.resolveLeadCycleCustomer(ctx, identity, hub)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, otherSender.ID)
	require.NotEqual(t, first.UnifiedID, otherSender.UnifiedID)
	require.Equal(t, "buyer-2", otherSender.QQOpenID)
}
