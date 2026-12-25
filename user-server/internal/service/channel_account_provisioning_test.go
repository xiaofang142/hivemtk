package service

import (
	"errors"
	"testing"
)

func TestValidateChannelGroupProvisioningRejectsPlatformAccountGroups(t *testing.T) {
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
			err := validateChannelGroupProvisioning(scenario.code)
			if scenario.want == nil && err != nil {
				t.Fatalf("普通分组应允许创建渠道账号，实际 %v", err)
			}
			if scenario.want != nil && !errors.Is(err, scenario.want) {
				t.Fatalf("平台分组 %s 应拒绝通用创建，期望 %v 实际 %v", scenario.code, scenario.want, err)
			}
		})
	}
}
