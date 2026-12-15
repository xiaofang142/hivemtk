package app

import "hivemtk-user/internal/pkg/edition"

func InitEditionRuntime() {
	edition.SetTenantResolver(nil)
	edition.SetLocalSettingResolver(nil)
}
