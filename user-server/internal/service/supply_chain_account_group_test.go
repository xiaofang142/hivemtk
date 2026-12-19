package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type accountGroupRepositoryFake struct {
	group      *model.SupplyChainAccountNotificationGroup
	groups     []model.SupplyChainAccountNotificationGroup
	accountIDs []string
	reason     string
	members    []uint
	accounts   []model.SupplyChainAccountGroupSnapshot
	updateCall int
}

func (fake *accountGroupRepositoryFake) IsTenantAdmin(_ context.Context, _ uint, _ uint) (bool, error) {
	return true, nil
}

func (fake *accountGroupRepositoryFake) ListGroups(_ context.Context, _ uint) ([]model.SupplyChainAccountNotificationGroup, error) {
	return fake.groups, nil
}

func (fake *accountGroupRepositoryFake) FindGroup(_ context.Context, _ uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error) {
	if fake.group == nil || fake.group.GroupID != groupID {
		return nil, nil
	}
	return fake.group, nil
}

func (fake *accountGroupRepositoryFake) ReplaceMembers(_ context.Context, _ uint, group model.SupplyChainAccountNotificationGroup, accountIDs []string, members []uint, reason string) (*model.SupplyChainAccountNotificationGroup, error) {
	fake.updateCall++
	if group.GroupID == "" {
		group.GroupID = "server-generated-group"
	}
	fake.group = &group
	fake.members = append([]uint(nil), members...)
	fake.accounts = make([]model.SupplyChainAccountGroupSnapshot, len(members))
	for index, member := range members {
		fake.accounts[index] = model.SupplyChainAccountGroupSnapshot{EmployeeUserID: member, GroupVersion: group.Version, GroupID: group.GroupID}
	}
	fake.accountIDs = append([]string(nil), accountIDs...)
	fake.reason = reason
	return &group, nil
}

func TestSupplyChainAccountGroupService_ReplaceUsesServerVersionAndPersonnelIdentities(t *testing.T) {
	fake := &accountGroupRepositoryFake{group: &model.SupplyChainAccountNotificationGroup{ID: 1, TenantID: 7, GroupID: "group-server", Version: 4}}
	service := NewSupplyChainAccountGroupService(fake)
	ctx := tenant.WithTenantID(context.Background(), 7)
	result, err := service.Replace(ctx, 23, SupplyChainAccountGroupReplaceRequest{TenantID: 7, GroupID: "group-server", ChannelAccountIDs: []string{"31", "32", "33", "34", "35", "36"}, ExpectedVersion: 4, EmployeeUserIDs: []uint{41, 42}, Reason: "approved six-account group"})
	if err != nil {
		t.Fatal(err)
	}
	if result.GroupID != "group-server" || result.Version != 5 {
		t.Fatalf("group identity/version must come from persisted state: %+v", result)
	}
	if len(fake.accounts) != 2 || fake.accounts[0].EmployeeUserID != 41 || fake.accounts[0].GroupVersion != 5 || fake.accounts[0].GroupID != "group-server" {
		t.Fatalf("membership snapshot must be versioned against the new group version: %+v", fake.accounts)
	}
	if len(fake.accountIDs) != 6 || fake.accountIDs[0] != "31" || fake.accountIDs[5] != "36" {
		t.Fatalf("same server group must cover the exact six selected accounts: %+v", fake.accountIDs)
	}
	if fake.reason != "approved six-account group" {
		t.Fatalf("audit reason must reach persistence: got %q", fake.reason)
	}
}

func TestSupplyChainAccountGroupService_ReplaceRejectsUntrustedGroupIdentity(t *testing.T) {
	fake := &accountGroupRepositoryFake{group: &model.SupplyChainAccountNotificationGroup{TenantID: 7, GroupID: "group-server", Version: 4}}
	service := NewSupplyChainAccountGroupService(fake)
	_, err := service.Replace(tenant.WithTenantID(context.Background(), 7), 23, SupplyChainAccountGroupReplaceRequest{TenantID: 7, GroupID: "attacker-group", ChannelAccountIDs: []string{"31"}, ExpectedVersion: 4, EmployeeUserIDs: []uint{41}, Reason: "forged group"})
	if !errors.Is(err, ErrSupplyChainAccountGroupIdentityInvalid) || fake.updateCall != 0 {
		t.Fatalf("caller-supplied group identity must be rejected before persistence: err=%v writes=%d", err, fake.updateCall)
	}
}

func TestSupplyChainAccountGroupService_ReplaceRejectsStaleVersion(t *testing.T) {
	fake := &accountGroupRepositoryFake{group: &model.SupplyChainAccountNotificationGroup{TenantID: 7, GroupID: "group-server", Version: 5}}
	service := NewSupplyChainAccountGroupService(fake)
	_, err := service.Replace(tenant.WithTenantID(context.Background(), 7), 23, SupplyChainAccountGroupReplaceRequest{TenantID: 7, GroupID: "group-server", ChannelAccountIDs: []string{"31"}, ExpectedVersion: 4, EmployeeUserIDs: []uint{41}, Reason: "stale change"})
	if !errors.Is(err, ErrSupplyChainAccountGroupVersionConflict) || fake.updateCall != 0 {
		t.Fatalf("stale membership version must not be persisted: err=%v writes=%d", err, fake.updateCall)
	}
}

func TestSupplyChainAccountGroupService_ReplaceRejectsDuplicateEmployees(t *testing.T) {
	fake := &accountGroupRepositoryFake{group: &model.SupplyChainAccountNotificationGroup{TenantID: 7, GroupID: "group-server", Version: 4}}
	service := NewSupplyChainAccountGroupService(fake)
	_, err := service.Replace(tenant.WithTenantID(context.Background(), 7), 23, SupplyChainAccountGroupReplaceRequest{TenantID: 7, GroupID: "group-server", ChannelAccountIDs: []string{"31"}, ExpectedVersion: 4, EmployeeUserIDs: []uint{41, 41}, Reason: "duplicate members"})
	if !errors.Is(err, ErrSupplyChainAccountGroupEmployeeInvalid) || fake.updateCall != 0 {
		t.Fatalf("duplicate employee identities must be rejected: err=%v writes=%d", err, fake.updateCall)
	}
}

func TestSupplyChainAccountGroupService_ReplaceRequiresAuditReason(t *testing.T) {
	fake := &accountGroupRepositoryFake{group: &model.SupplyChainAccountNotificationGroup{TenantID: 7, GroupID: "group-server", Version: 4}}
	service := NewSupplyChainAccountGroupService(fake)
	_, err := service.Replace(tenant.WithTenantID(context.Background(), 7), 23, SupplyChainAccountGroupReplaceRequest{TenantID: 7, GroupID: "group-server", ChannelAccountIDs: []string{"31"}, ExpectedVersion: 4, EmployeeUserIDs: []uint{41}, Reason: ""})
	if !errors.Is(err, ErrSupplyChainAccountGroupReasonRequired) || fake.updateCall != 0 {
		t.Fatalf("membership changes must require an audit reason before persistence: err=%v writes=%d", err, fake.updateCall)
	}
}

func TestSupplyChainAccountGroupService_RejectsEmptyMembers(t *testing.T) {
	fake := &accountGroupRepositoryFake{}
	service := NewSupplyChainAccountGroupService(fake)
	_, err := service.Replace(tenant.WithTenantID(context.Background(), 7), 23, SupplyChainAccountGroupReplaceRequest{
		TenantID:          7,
		ChannelAccountIDs: []string{"31"},
		ExpectedVersion:   1,
		EmployeeUserIDs:   nil,
		Reason:            "remove all members",
	})
	if !errors.Is(err, ErrSupplyChainAccountGroupEmployeeInvalid) || fake.updateCall != 0 {
		t.Fatalf("an empty notification group must be rejected before persistence: err=%v writes=%d", err, fake.updateCall)
	}
}

func TestSupplyChainAccountGroupService_CreatesOneGroupForExplicitAccountSet(t *testing.T) {
	fake := &accountGroupRepositoryFake{}
	service := NewSupplyChainAccountGroupService(fake)
	result, err := service.Replace(tenant.WithTenantID(context.Background(), 7), 23, SupplyChainAccountGroupReplaceRequest{TenantID: 7, ChannelAccountIDs: []string{"36", "31", "32", "33", "34", "35"}, ExpectedVersion: 1, EmployeeUserIDs: []uint{41}, Reason: "configure six-account group"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Version != 1 || result.GroupID != "server-generated-group" || len(fake.accountIDs) != 6 || fake.accountIDs[0] != "31" {
		t.Fatalf("new group must use a server group ID at version one for the sorted account set: group=%+v accounts=%v", result, fake.accountIDs)
	}
}

func TestSupplyChainAccountGroupService_ListRequiresAdminAndTenantScope(t *testing.T) {
	fake := &accountGroupRepositoryFake{groups: []model.SupplyChainAccountNotificationGroup{{TenantID: 7, GroupID: "group-a"}}}
	svc := NewSupplyChainAccountGroupService(fake)
	ctx := tenant.OnlyTenant(context.Background(), 7)
	groups, err := svc.List(ctx, 23, 7)
	if err != nil {
		t.Fatalf("admin list must succeed: %v", err)
	}
	if len(groups) != 1 || groups[0].GroupID != "group-a" {
		t.Fatalf("unexpected groups: %+v", groups)
	}
	denied := tenant.OnlyTenant(context.Background(), 8)
	if _, err := svc.List(denied, 23, 7); !errors.Is(err, ErrSupplyChainMatchTenantScopeMismatch) {
		t.Fatalf("cross-tenant list must be rejected, got %v", err)
	}
}
