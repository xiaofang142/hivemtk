package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

type channelAccountUpdateRecorder struct {
	memAccountRepo
	updates map[string]any
}

func (r *channelAccountUpdateRecorder) Update(_ context.Context, _, _ uint, updates map[string]any) error {
	r.updates = updates
	return nil
}

type fixedAccountGroupStub struct{ code string }

func (f fixedAccountGroupStub) List(context.Context, uint, string, *bool) ([]dto.ChannelGroupOption, error) {
	return nil, nil
}
func (f fixedAccountGroupStub) GetByCode(context.Context, string) (*dto.ChannelGroupOption, error) {
	return &dto.ChannelGroupOption{GroupCode: f.code}, nil
}
func (f fixedAccountGroupStub) GetByCodeForTenant(context.Context, uint, string) (*dto.ChannelGroupOption, error) {
	return &dto.ChannelGroupOption{GroupCode: f.code}, nil
}
func (f fixedAccountGroupStub) ResolveAccountGroup(context.Context, uint, string) (string, error) {
	return f.code, nil
}
func (f fixedAccountGroupStub) IsEnabledForTenant(context.Context, uint, string) (bool, error) {
	return true, nil
}
func (f fixedAccountGroupStub) SetTenantEnabledByCode(context.Context, uint, string, bool) error {
	return nil
}
func (f fixedAccountGroupStub) Create(context.Context, *dto.ChannelGroupSave) (*dto.ChannelGroupOption, error) {
	return &dto.ChannelGroupOption{GroupCode: f.code}, nil
}
func (f fixedAccountGroupStub) Update(context.Context, string, *dto.ChannelGroupSave) (*dto.ChannelGroupOption, error) {
	return &dto.ChannelGroupOption{GroupCode: f.code}, nil
}
func (f fixedAccountGroupStub) Delete(context.Context, string) error { return nil }

func TestChannelAccountUpdate_OmittedTypePreservesLegacyValue(t *testing.T) {
	repo := &channelAccountUpdateRecorder{memAccountRepo: memAccountRepo{rows: []model.ChannelAccount{{ID: 1, TenantID: 18, GroupCode: "custom", Name: "业务账号", Type: "group"}}}}
	svc := &channelAccountService{repo: repo, groups: fixedAccountGroupStub{code: "custom"}}
	if err := svc.Update(context.Background(), 18, 1, &dto.ChannelAccountSave{GroupCode: "custom", Name: "业务账号"}); err != nil {
		t.Fatal(err)
	}
	if _, changed := repo.updates["type"]; changed {
		t.Fatalf("新表单省略旧类型字段时不得覆盖历史兼容值：%v", repo.updates["type"])
	}
}
