package middleware

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestInboxAccountPolicyRoutesHaveModuleOwners(t *testing.T) {
	cases := []struct {
		path  string
		owner string
	}{
		{"/api/channel-accounts", model.ModuleCore},
		{"/api/channel-accounts/42", model.ModuleCore},
		{"/api/channel-accounts/options", model.ModuleCore},
		{"/api/channel-accounts/42/authorization", model.ModuleCore},
		{"/api/inbox/conversations", model.ModuleInbox},
		{"/api/inbox/conversations/42/messages", model.ModuleInbox},
		{"/api/inbox/conversations/42/reply", model.ModuleInbox},
		{"/api/inbox/outbound-unknown/reconcile", model.ModuleInbox},
		{"/api/channel-accounts-other/42", ""},
		{"/api/inbox-other/conversations", ""},
	}
	for _, item := range cases {
		t.Run(item.path, func(t *testing.T) {
			if got := ModuleOwnerOf(item.path); got != item.owner {
				t.Fatalf("ModuleOwnerOf(%q)=%q, want %q", item.path, got, item.owner)
			}
		})
	}
}
