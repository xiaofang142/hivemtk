package service

import (
	"context"

	"hivemtk-user/internal/pkg/tenant"
)

func outboundFixtureContext() context.Context {
	return tenant.WithTenantID(context.Background(), tenant.DefaultTenantID)
}
