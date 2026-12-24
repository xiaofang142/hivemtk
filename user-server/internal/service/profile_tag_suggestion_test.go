package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type profileTagSuggestionPermissionStub struct {
	scope BusinessAccountScope
}

func (stub profileTagSuggestionPermissionStub) Resolve(context.Context, uint) (BusinessAccountScope, error) {
	return stub.scope, nil
}

type profileTagSuggestionRepositoryStub struct {
	repository.ProfileTagEvidenceRepository
	suggestion        *model.ProfileTagSuggestion
	vocabularyVersion uint
	decisions         int
	decision          string
}

func (stub *profileTagSuggestionRepositoryStub) GetSuggestion(context.Context, uint) (*model.ProfileTagSuggestion, error) {
	return stub.suggestion, nil
}

func (stub *profileTagSuggestionRepositoryStub) CurrentVocabularyVersion(context.Context, uint) (uint, error) {
	return stub.vocabularyVersion, nil
}

func (stub *profileTagSuggestionRepositoryStub) DecideSuggestion(_ context.Context, _, _ uint, _, decision, _, _ string, _ uint, _ time.Time) (*model.ProfileTagSuggestion, error) {
	stub.decisions++
	stub.decision = decision
	return stub.suggestion, nil
}

func TestProfileTagSuggestionDecisionRequiresAccountWriteScope(t *testing.T) {
	ctx := tenant.OnlyTenant(t.Context(), 7)
	repo := &profileTagSuggestionRepositoryStub{
		suggestion:        &model.ProfileTagSuggestion{TenantID: 7, AccountID: 41, GroupCode: "qq", Status: "pending"},
		vocabularyVersion: 3,
	}
	service := NewProfileTagSuggestionServiceWithDependencies(repo, profileTagSuggestionPermissionStub{
		scope: BusinessAccountScope{Authorizations: []model.BusinessAccountAuthorization{{AccountID: "41", Scope: "read"}}},
	})
	_, err := service.Decide(ctx, 9, 41, 12, ProfileTagSuggestionDecision{Action: "reject", RequestID: "request-1", ExpectedVocabularyVersion: 3})
	if err != ErrProfileTagSuggestionForbidden || repo.decisions != 0 {
		t.Fatalf("只读账号不得审核建议，错误 %v，写入次数 %d", err, repo.decisions)
	}
}

func TestProfileTagSuggestionDecisionRejectsAccountPathMismatch(t *testing.T) {
	ctx := tenant.OnlyTenant(t.Context(), 7)
	repo := &profileTagSuggestionRepositoryStub{
		suggestion:        &model.ProfileTagSuggestion{TenantID: 7, AccountID: 41, GroupCode: "qq", Status: "pending"},
		vocabularyVersion: 3,
	}
	service := NewProfileTagSuggestionServiceWithDependencies(repo, profileTagSuggestionPermissionStub{
		scope: BusinessAccountScope{Authorizations: []model.BusinessAccountAuthorization{{AccountID: "41", Scope: "manage"}, {AccountID: "42", Scope: "manage"}}},
	})
	_, err := service.Decide(ctx, 9, 42, 12, ProfileTagSuggestionDecision{Action: "reject", RequestID: "request-1", ExpectedVocabularyVersion: 3})
	if err != repository.ErrProfileTagSuggestionNotFound || repo.decisions != 0 {
		t.Fatalf("其他账号下的建议不得通过路径 ID 审核，错误 %v，写入次数 %d", err, repo.decisions)
	}
}

func TestProfileTagSuggestionDecisionAllowsAuthorizedAccount(t *testing.T) {
	ctx := tenant.OnlyTenant(t.Context(), 7)
	repo := &profileTagSuggestionRepositoryStub{
		suggestion:        &model.ProfileTagSuggestion{TenantID: 7, AccountID: 41, GroupCode: "qq", Status: "pending"},
		vocabularyVersion: 3,
	}
	service := NewProfileTagSuggestionServiceWithDependencies(repo, profileTagSuggestionPermissionStub{
		scope: BusinessAccountScope{Authorizations: []model.BusinessAccountAuthorization{{AccountID: "41", Scope: "manage"}}},
	})
	_, err := service.Decide(ctx, 9, 41, 12, ProfileTagSuggestionDecision{Action: "reject", RequestID: "request-1", ExpectedVocabularyVersion: 3})
	if err != nil || repo.decisions != 1 || repo.decision != "reject" {
		t.Fatalf("有账号写权限的操作员应可审核，错误 %v，写入次数 %d，操作 %q", err, repo.decisions, repo.decision)
	}
}

func TestProfileTagSuggestionDecisionRejectsWriteWithoutManageScope(t *testing.T) {
	ctx := tenant.OnlyTenant(t.Context(), 7)
	repo := &profileTagSuggestionRepositoryStub{
		suggestion:        &model.ProfileTagSuggestion{TenantID: 7, AccountID: 41, GroupCode: "qq", Status: "pending"},
		vocabularyVersion: 3,
	}
	service := NewProfileTagSuggestionServiceWithDependencies(repo, profileTagSuggestionPermissionStub{
		scope: BusinessAccountScope{Authorizations: []model.BusinessAccountAuthorization{{AccountID: "41", Scope: "write"}}},
	})
	_, err := service.Decide(ctx, 9, 41, 12, ProfileTagSuggestionDecision{Action: "reject", RequestID: "request-1", ExpectedVocabularyVersion: 3})
	if err != ErrProfileTagSuggestionForbidden || repo.decisions != 0 {
		t.Fatalf("普通写权限不得审核建议，错误 %v，写入次数 %d", err, repo.decisions)
	}
}

func TestProfileTagSuggestionDecisionAllowsAdminScope(t *testing.T) {
	ctx := tenant.OnlyTenant(t.Context(), 7)
	repo := &profileTagSuggestionRepositoryStub{
		suggestion:        &model.ProfileTagSuggestion{TenantID: 7, AccountID: 41, GroupCode: "qq", Status: "pending"},
		vocabularyVersion: 3,
	}
	service := NewProfileTagSuggestionServiceWithDependencies(repo, profileTagSuggestionPermissionStub{scope: BusinessAccountScope{Role: model.SystemUserRoleAdmin, AllAccounts: true}})
	_, err := service.Decide(ctx, 9, 41, 12, ProfileTagSuggestionDecision{Action: "reject", RequestID: "request-1", ExpectedVocabularyVersion: 3})
	if err != nil || repo.decisions != 1 {
		t.Fatalf("管理员全账号范围应可审核，错误 %v，写入次数 %d", err, repo.decisions)
	}
}

func TestProfileTagSuggestionDecisionRejectsNonAdminAllDataScope(t *testing.T) {
	ctx := tenant.OnlyTenant(t.Context(), 7)
	repo := &profileTagSuggestionRepositoryStub{
		suggestion:        &model.ProfileTagSuggestion{TenantID: 7, AccountID: 41, GroupCode: "qq", Status: "pending"},
		vocabularyVersion: 3,
	}
	service := NewProfileTagSuggestionServiceWithDependencies(repo, profileTagSuggestionPermissionStub{
		scope: BusinessAccountScope{Role: "staff", DataScope: model.DataScopeAll, AllAccounts: true},
	})
	_, err := service.Decide(ctx, 9, 41, 12, ProfileTagSuggestionDecision{Action: "reject", RequestID: "request-1", ExpectedVocabularyVersion: 3})
	if err != ErrProfileTagSuggestionForbidden || repo.decisions != 0 {
		t.Fatalf("全量数据权限不得代替管理员角色或账号 manage 授权，错误 %v，写入次数 %d", err, repo.decisions)
	}
}
