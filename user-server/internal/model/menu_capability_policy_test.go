package model

import (
	"reflect"
	"sort"
	"testing"
)

func TestChannelPolicySurvivesGeneratedCallGraphChanges(t *testing.T) {
	for _, path := range []string{"/api/channel-groups", "/api/channel-groups/sagex", "/api/channel-groups/options", "/api/channel-accounts", "/api/channel-accounts/42", "/api/channel-accounts/options", "/api/conversation-context"} {
		t.Run(path, func(t *testing.T) {
			keys := map[string]bool{}
			for _, rule := range MenuCapabilitySupplement {
				if MatchCapabilityPattern(rule.Pattern, path) {
					for _, key := range rule.MenuKeys {
						keys[key] = true
					}
				}
			}
			var actual []string
			for key := range keys {
				actual = append(actual, key)
			}
			sort.Strings(actual)
			if want := []string{"channelAccount", "channelIdentifyCode", "channelManage"}; !reflect.DeepEqual(actual, want) {
				t.Fatalf("渠道授权应保留三个既有菜单入口: actual=%v want=%v", actual, want)
			}
		})
	}
}
