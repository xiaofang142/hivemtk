package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestCopyRecoveryPolicyMetadataPreservesGroupAndAuthorization(t *testing.T) {
	source := model.JSONMap{
		"ingress_entry":                      "gateway",
		"ctx.mentioned":                      true,
		"ctx.at_me":                          true,
		"ctx.group_ai_enabled":               true,
		"reply_authorization_checked":        true,
		"reply_authorization_account_id":     4,
		"reply_authorization_agent_id":       59,
		"reply_authorization_policy_version": 3,
		"unrelated":                          "ignore",
	}
	extra := model.JSONMap{"account_id": "4"}
	copyRecoveryPolicyMetadata(extra, source)
	for _, key := range []string{"ingress_entry", "ctx.mentioned", "ctx.at_me", "ctx.group_ai_enabled", "reply_authorization_checked", "reply_authorization_account_id", "reply_authorization_agent_id", "reply_authorization_policy_version"} {
		if _, ok := extra[key]; !ok {
			t.Fatalf("恢复事件缺少策略元数据 %s: %+v", key, extra)
		}
	}
	if _, ok := extra["unrelated"]; ok {
		t.Fatalf("恢复事件不应复制无关 Extra: %+v", extra)
	}
}
