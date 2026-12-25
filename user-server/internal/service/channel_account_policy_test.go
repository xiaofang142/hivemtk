package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

type policyAccountRepository struct {
	repository.ChannelAccountRepository
	account *model.ChannelAccount
	updates map[string]any
}

type policyLeadAgentStore struct{}

func (policyLeadAgentStore) WithBindingAgents(ctx context.Context, ids []uint, save func(context.Context, []model.AIAgent) error) error {
	if len(ids) != 1 || ids[0] != 51 {
		return errors.New("应只查询线索智能体 51")
	}
	return save(ctx, []model.AIAgent{{ID: 51, TenantID: 7, Status: 1, AgentType: string(model.AgentTypeLeadMining)}})
}

func (r *policyAccountRepository) Available() bool { return true }

func (r *policyAccountRepository) Create(_ context.Context, account *model.ChannelAccount) error {
	account.ID = 41
	r.account = account
	return nil
}

func (r *policyAccountRepository) GetByID(_ context.Context, tenantID, id uint) (*model.ChannelAccount, error) {
	if r.account != nil && r.account.TenantID == tenantID && r.account.ID == id {
		return r.account, nil
	}
	return nil, nil
}

func (r *policyAccountRepository) Update(_ context.Context, _, _ uint, updates map[string]any) error {
	r.updates = updates
	return nil
}

func policyJSON(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(data, &fields))
	return fields
}

func TestChannelAccountPolicy_CreateDefaultsAndReadback(t *testing.T) {
	repo := &policyAccountRepository{}
	svc := &channelAccountService{repo: repo, groups: fixedAccountGroupStub{code: "custom"}}
	option, err := svc.Create(context.Background(), 7, &dto.ChannelAccountSave{GroupCode: "custom", Name: "account"})
	require.NoError(t, err)
	detail, err := svc.GetDetail(context.Background(), 7, option.ID)
	require.NoError(t, err)
	for _, value := range []any{repo.account, option, detail} {
		fields := policyJSON(t, value)
		for _, key := range []string{"group_reply_enabled", "group_lead_enabled", "private_reply_enabled", "private_lead_enabled"} {
			require.Contains(t, fields, key)
			require.Equal(t, false, fields[key], key)
		}
		require.Equal(t, float64(20), fields["group_reply_message_threshold"])
		require.Equal(t, float64(2), fields["private_reply_message_threshold"])
		require.Equal(t, float64(20), fields["group_lead_message_threshold"])
		require.Equal(t, float64(2), fields["private_lead_message_threshold"])
	}
}

func TestChannelAccountPolicy_UpdatePreservesOmittedAndWritesFalse(t *testing.T) {
	repo := &policyAccountRepository{account: &model.ChannelAccount{ID: 41, TenantID: 7}}
	svc := &channelAccountService{repo: repo, groups: fixedAccountGroupStub{code: "sagex"}, agents: policyLeadAgentStore{}}
	ctx := tenant.WithTenantID(context.Background(), 7)
	var input dto.ChannelAccountSave
	require.NoError(t, json.Unmarshal([]byte(`{"group_code":"sagex","name":"account","group_reply_enabled":false,"group_reply_message_threshold":4,"group_lead_enabled":true,"lead_mining_agent_id":51,"group_lead_message_threshold":37,"private_reply_message_threshold":7,"private_lead_message_threshold":5}`), &input))
	require.NoError(t, svc.Update(ctx, 7, 41, &input))
	require.Equal(t, false, repo.updates["group_reply_enabled"])
	require.Equal(t, 4, repo.updates["group_reply_message_threshold"])
	require.Equal(t, true, repo.updates["group_lead_enabled"])
	require.Equal(t, 37, repo.updates["group_lead_message_threshold"])
	require.Equal(t, 7, repo.updates["private_reply_message_threshold"])
	require.Equal(t, 5, repo.updates["private_lead_message_threshold"])
	require.NotContains(t, repo.updates, "private_reply_enabled")
	require.NotContains(t, repo.updates, "private_lead_enabled")
	var omitted dto.ChannelAccountSave
	require.NoError(t, json.Unmarshal([]byte(`{"group_code":"sagex","name":"account"}`), &omitted))
	require.NoError(t, svc.Update(ctx, 7, 41, &omitted))
	require.NotContains(t, repo.updates, "group_reply_message_threshold")
	require.NotContains(t, repo.updates, "private_reply_message_threshold")
}

func TestChannelAccountPolicy_RejectsInvalidThresholds(t *testing.T) {
	for _, raw := range []string{
		`{"group_code":"sagex","name":"account","group_lead_message_threshold":0}`,
		`{"group_code":"sagex","name":"account","private_lead_message_threshold":-1}`,
		`{"group_code":"sagex","name":"account","group_lead_message_threshold":10001}`,
		`{"group_code":"sagex","name":"account","group_reply_message_threshold":0}`,
		`{"group_code":"sagex","name":"account","private_reply_message_threshold":10001}`,
	} {
		t.Run(raw, func(t *testing.T) {
			var input dto.ChannelAccountSave
			require.NoError(t, json.Unmarshal([]byte(raw), &input))
			require.True(t, errors.Is(validateChannelAccountSave(&input), ErrChannelAccountInvalid))
		})
	}
}

func TestChannelAccountPolicy_ManagedUpdateUsesSamePolicy(t *testing.T) {
	repo := &policyAccountRepository{account: &model.ChannelAccount{ID: 41, TenantID: 7, LeadMiningAgentID: ptrUint(51)}}
	svc := &channelAccountManageService{repo: repo, agents: policyLeadAgentStore{}}
	ctx := tenant.WithTenantID(context.Background(), 7)
	var input ChannelAccountManagedSave
	require.NoError(t, json.Unmarshal([]byte(`{"GroupReplyEnabled":false,"GroupReplyMessageThreshold":3,"PrivateReplyMessageThreshold":6,"PrivateLeadEnabled":true,"PrivateLeadMessageThreshold":9}`), &input))
	require.NoError(t, svc.UpdateManaged(ctx, 7, 41, &input))
	require.Equal(t, false, repo.updates["group_reply_enabled"])
	require.Equal(t, 3, repo.updates["group_reply_message_threshold"])
	require.Equal(t, 6, repo.updates["private_reply_message_threshold"])
	require.Equal(t, true, repo.updates["private_lead_enabled"])
	require.Equal(t, 9, repo.updates["private_lead_message_threshold"])
	require.NotContains(t, repo.updates, "group_lead_message_threshold")
	require.NoError(t, json.Unmarshal([]byte(`{"PrivateLeadMessageThreshold":0}`), &input))
	require.ErrorIs(t, svc.UpdateManaged(ctx, 7, 41, &input), ErrChannelAccountInvalid)
}

type policyMappedPlatformAccounts struct {
	repository.PlatformChannelAccountRepository
	mapped bool
}

func (f policyMappedPlatformAccounts) ChannelAccountMapped(context.Context, uint) (bool, error) {
	return f.mapped, nil
}

func TestChannelAccountPolicy_PlatformLinkedAccountProtection(t *testing.T) {
	repo := &policyAccountRepository{account: &model.ChannelAccount{ID: 41, TenantID: 7}}
	svc := &channelAccountService{repo: repo, groups: fixedAccountGroupStub{code: "custom"}, platformMappings: policyMappedPlatformAccounts{mapped: true}}
	ctx := tenant.WithTenantID(context.Background(), 7)
	require.ErrorIs(t, svc.Delete(ctx, 7, 41), ErrChannelAccountInvalid)
	require.ErrorIs(t, svc.Update(ctx, 7, 41, &dto.ChannelAccountSave{GroupCode: "custom", Name: "account"}), ErrChannelAccountInvalid)
	managed := &channelAccountManageService{repo: repo, groups: fixedAccountGroupStub{code: "custom"}, platformMappings: policyMappedPlatformAccounts{mapped: true}}
	require.ErrorIs(t, managed.UpdateManaged(ctx, 7, 41, &ChannelAccountManagedSave{GroupCode: validationStrPtr("custom")}), ErrChannelAccountInvalid)
}
