package service

import (
	"context"
	"fmt"

	"hivemtk-user/internal/pkg/tenant"
)

func tenantScopeID(ctx context.Context) uint {
	if id, ok := tenant.FromContext(ctx); ok {
		return id
	}
	if !tenant.IsMultiTenant() {
		return tenant.DefaultTenantID
	}
	return 0
}

func tenantScopedKey(ctx context.Context, key string) string {
	return fmt.Sprintf("t%d|%s", tenantScopeID(ctx), key)
}
