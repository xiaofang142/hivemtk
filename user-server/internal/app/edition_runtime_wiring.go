package app

import (
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/service"
)

func InitEditionRuntime() {
	edition.SetTenantResolver(service.NewTenantEditionService().Resolve)
}
