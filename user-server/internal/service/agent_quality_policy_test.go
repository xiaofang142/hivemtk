package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestAgentQualityPolicyVersionAndScope(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.MessageHub{}, &model.AgentQualityPolicy{}).WithContext(ctx)
	channel := model.Channel{TenantID: 7, Code: "test", Name: "test", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	agentID := uint(63)
	account := model.ChannelAccount{TenantID: 7, ChannelID: channel.ID, Status: 1, GroupLeadEnabled: true, LeadMiningAgentID: &agentID, DataScope: "{}"}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	policyService := NewAgentQualityPolicyService(repository.NewAgentQualityPolicyRepository(database), func(_ context.Context, userID uint) (CustomerDataScope, error) {
		return CustomerDataScope{UserID: userID, AllAccounts: userID == 1}, nil
	})
	change := AgentQualityPolicyChange{Module: "lead", AgentID: agentID, Mode: "observe"}
	for _, invalid := range []context.Context{context.Background(), tenant.WithSystemScope(ctx), tenant.OnlyTenant(ctx, 8)} {
		if _, err := policyService.Update(invalid, 1, account.ID, change); err == nil {
			t.Fatal("允许写入未核实的租户")
		}
	}
	if _, err := policyService.Update(ctx, 2, account.ID, change); err == nil {
		t.Fatal("允许写入未授权账号")
	}
	change.AgentID++
	if _, err := policyService.Update(ctx, 1, account.ID, change); err == nil {
		t.Fatal("接受错误绑定")
	}
	change.AgentID = agentID
	for version := uint(1); version <= 3; version++ {
		policy, err := policyService.Update(ctx, 1, account.ID, change)
		if err != nil || policy.Version != version || policy.MinScore != 50 || policy.ValiditySeconds != 86400 {
			t.Fatalf("版本 %d: %+v %v", version, policy, err)
		}
		change.ExpectedVersion = version
	}
	change.Mode = "paused"
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := policyService.Update(ctx, 1, account.ID, change)
			results <- err
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrAgentQualityConflict) {
		t.Fatalf("并发更新: %v / %v", first, second)
	}
	current, err := policyService.Get(ctx, 1, account.ID, "lead")
	if err != nil || current.Version != 4 || current.Mode != "paused" {
		t.Fatalf("当前策略: %+v %v", current, err)
	}
	change.ExpectedVersion, change.Mode = 4, "observe"
	if _, err := policyService.Update(ctx, 1, account.ID, change); !errors.Is(err, ErrAgentQualityInvalid) {
		t.Fatalf("暂停后回到旧路径: %v", err)
	}
}

func TestAgentQualityReceiptWatermarkAndFrozenEligibility(t *testing.T) {
	cutover := time.Unix(1700000000, 0).UTC()
	agentID := uint(63)
	account := &model.ChannelAccount{ID: 42, TenantID: 7, Status: 1, LeadMiningAgentID: &agentID, GroupLeadEnabled: true}
	policy := model.AgentQualityPolicy{TenantID: 7, Platform: "test", AccountID: 42, Module: "lead", Version: 3, AgentID: agentID, Mode: "enforce", CutoverAt: &cutover, MaxHubID: 500}
	for _, sample := range []struct {
		offset                       int
		id                           uint
		history                      bool
		mode, partition, eligibility string
	}{
		{-1, 501, false, "enforce", "history", "eligible"},
		{0, 500, false, "enforce", "history", "eligible"},
		{0, 501, false, "enforce", "fresh", "eligible"},
		{1, 502, true, "enforce", "history", "excluded"},
		{60, 503, false, "paused", "review", "eligible"},
	} {
		policy.Mode = sample.mode
		hub := &model.MessageHub{ID: sample.id, TenantID: 7, Platform: "test", AccountID: "42", IsGroup: true, GroupID: "group", SenderID: "author", ConversationID: "group", Direction: "inbound", Content: "test", CreatedAt: cutover.Add(time.Duration(sample.offset) * time.Second), Extra: model.JSONMap{"analysis_eligible": true, "analysis_account_id": "42"}}
		receipt := agentQualityReceipt(hub, account, policy, sample.history)
		if receipt.Partition != sample.partition || receipt.Eligibility != sample.eligibility || receipt.PolicyVersion != 3 || !receipt.ReceivedAt.Equal(hub.CreatedAt) || receipt.FirstCompletedAt != nil {
			t.Fatalf("%+v: %+v", sample, receipt)
		}
		hub.BridgeLeadEligible, hub.Extra = true, nil
		if agentQualityReceipt(hub, account, policy, false).Eligibility == "eligible" {
			t.Fatal("桥接触达标记不能证明线索资格")
		}
	}
}
