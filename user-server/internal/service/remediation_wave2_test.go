package service

import "testing"

func TestGroupOutputPrivacyGuard_CaseInsensitiveFactAndFormattedPhone(t *testing.T) {
	guard := NewGroupOutputPrivacyGuard()
	policy := GroupOutputPolicy{PrivateFacts: []string{"保密报价方案"}}
	if decision := guard.Check("这里提到保密报价方案", policy); decision.Allowed {
		t.Fatal("私密事实匹配应不区分大小写并拦截")
	}
	policy = GroupOutputPolicy{PrivateFacts: []string{"Secret Plan"}}
	if decision := guard.Check("conversation mentions secret plan", policy); decision.Allowed {
		t.Fatal("英文私密事实应不区分大小写拦截")
	}
	if decision := guard.Check("联系电话 +86 138-0013-8000", GroupOutputPolicy{}); decision.Allowed {
		t.Fatal("带国家码/分隔符手机号应拦截")
	}
}
