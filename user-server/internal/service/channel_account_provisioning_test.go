package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestValidateChannelAccountProvisioningRejectsPlatformAccountChannels(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{})
	ctx := edition.WithContext(tenant.OnlyTenant(context.Background(), 1), edition.TypeCustom)
	channels := NewChannelMasterService()
	for _, scenario := range []struct {
		code string
		want error
	}{
		{code: "telegram", want: errPlatformAccountIdentity},
		{code: "feishu", want: errPlatformAccountIdentity},
		{code: "wecom", want: errWeComManagedIdentity},
		{code: "wecomcs", want: errWeComManagedIdentity},
		{code: "wecom_listener", want: nil},
		{code: "douyin", want: nil},
	} {
		t.Run(scenario.code, func(t *testing.T) {
			channel := model.Channel{TenantID: 1, Code: scenario.code, Name: scenario.code, Enabled: true}
			if err := database.Create(&channel).Error; err != nil {
				t.Fatalf("创建渠道失败：%v", err)
			}
			err := validateChannelAccountProvisioning(ctx, channels, 1, channel.ID)
			if scenario.want == nil && err != nil {
				t.Fatalf("普通渠道应允许创建渠道账号，实际 %v", err)
			}
			if scenario.want != nil && !errors.Is(err, scenario.want) {
				t.Fatalf("平台渠道 %s 应拒绝通用创建，期望 %v 实际 %v", scenario.code, scenario.want, err)
			}
		})
	}
}
