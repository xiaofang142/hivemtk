package toolidentity

import "testing"

func TestCallerIdentityIsScopedToTheDerivedContext(t *testing.T) {
	root := t.Context()
	parent := WithCallerID(root, "profile")
	delegate := WithCallerID(parent, "lead")
	cleared := WithCallerID(delegate, "")
	if CallerID(root) != "" || CallerID(parent) != "profile" || CallerID(delegate) != "lead" || CallerID(cleared) != "" {
		t.Fatal("调用方身份越过了上下文边界")
	}
}
