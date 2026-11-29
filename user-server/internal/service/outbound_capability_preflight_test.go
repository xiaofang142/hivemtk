package service

import (
	"errors"
	"testing"

	bizerr "hivemtk-user/internal/domain/errors"
)

func TestValidateBridgeOutboundCapabilityPreflight(t *testing.T) {
	// 六渠道统一接待后，personal_wx/weibo/xhs 都登记了静态 bridge 发送格
	// （Experimental 只影响放行证据，不影响配置期是否存在能力格）。
	for _, ch := range []string{"douyin", "douyin_web", "douyin_shop", "personal_wx", "xhs", "weibo"} {
		if err := ValidateBridgeOutboundCapabilityPreflight(ch, "10"); err != nil {
			t.Errorf("%s 应已登记 message.text.send/bridge 能力格，实际=%v", ch, err)
		}
	}
	for _, ch := range []string{"", "unknown_channel_x"} {
		err := ValidateBridgeOutboundCapabilityPreflight(ch, "10")
		if err == nil {
			t.Errorf("%q 无静态桥接发送格，应 fail fast", ch)
			continue
		}
		var be *bizerr.BizError
		if !errors.As(err, &be) || be.Code != bizerr.CodeParamInvalid {
			t.Errorf("%q 期望 CodeParamInvalid，实际=%v", ch, err)
		}
	}
}
