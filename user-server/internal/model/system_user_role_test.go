package model

import "testing"

// 深审计 D-16：系统用户角色校验必须认可 v3.1 三档，否则线索通知收件人
// （客服/员工）会被判成非法角色而拒绝投递。
func TestIsValidSystemUserRole_V31Roles(t *testing.T) {
	for _, role := range []string{SystemRoleCodeAdmin, SystemRoleCodeCustomerService, SystemRoleCodeStaff, SystemUserRoleUser} {
		if !IsValidSystemUserRole(role) {
			t.Errorf("角色 %q 应合法", role)
		}
	}
	for _, role := range []string{"", "viewer", "manager", "root"} {
		if IsValidSystemUserRole(role) {
			t.Errorf("角色 %q 不应合法", role)
		}
	}
}
