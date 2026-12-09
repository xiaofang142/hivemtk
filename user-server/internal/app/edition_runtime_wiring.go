package app

import (
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/service"
)

func InitEditionRuntime() {
	svc := service.NewTenantEditionService()
	service.SetGlobalTenantEdition(svc)
	edition.SetTenantResolver(svc.Resolve)
}
