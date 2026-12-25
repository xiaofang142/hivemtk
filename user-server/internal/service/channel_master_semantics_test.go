package service

import (
	"context"
	"encoding/json"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

func TestChannelOption_PreservesRemark(t *testing.T) {
	view := toChannelOption(&model.ChannelGroup{ID: 1, Name: "QQ", Code: "qq", Remark: "业务账号接入"}, true)
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil || got["remark"] != "业务账号接入" {
		t.Fatalf("列表回填不得丢失渠道备注：%s err=%v", raw, err)
	}
}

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
func (f fixedAccountGroupStub) ListOptions(context.Context, uint, dto.ChannelListQuery) ([]dto.ChannelOption, error) {
	return nil, nil
}
func (f fixedAccountGroupStub) GetOption(context.Context, uint, uint) (*dto.ChannelOption, error) {
	return nil, nil
}
func (f fixedAccountGroupStub) ResolveAccountGroup(context.Context, uint, string, uint) (string, error) {
	return f.code, nil
}
func (f fixedAccountGroupStub) IsEnabledForTenant(context.Context, uint, string) (bool, error) {
	return true, nil
}
func (f fixedAccountGroupStub) SetTenantEnabled(context.Context, uint, uint, bool) error { return nil }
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

func TestNormalizeServiceGroupCode_LegacyPlatformsMapToCanonicalGroups(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"sagex", "sagex"},
		{" SageX ", "sagex"},
		{"douyin", "sagex"},
		{model.ChannelQQ, "sagex"},
		{model.ChannelPersonalWX, "sagex"},
		{"telegram", "telegram"},
		{"wecom", "wecom"},
		{"custom", "custom"},
		{"unknown_group", "unknown_group"},
		{"", ""},
	} {
		if got := normalizeServiceGroupCode(tc.input); got != tc.want {
			t.Fatalf("normalizeServiceGroupCode(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
