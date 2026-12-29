package repository

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestTenantConfigParamUpsertRejectsStaleVersionIncludingSecretRotation(t *testing.T) {
	db := testutil.NewTestDB(t, &model.TenantConfigParam{}, &model.TenantConfigParamAuditLog{}, &model.ConfigParam{})
	repo := NewTenantConfigParamRepository(db)
	ctx := tenant.OnlyTenant(context.Background(), 37)
	if err := db.Create(&model.ConfigParam{Group: "embedding", Key: "tenant_override", ValueType: "json", DefaultValue: ""}).Error; err != nil {
		t.Fatal(err)
	}

	if err := repo.UpsertOverrideIfVersion(ctx, 37, "embedding", "tenant_override", `{"api_key":"encrypted-a"}`, "", 1); err != nil {
		t.Fatal(err)
	}
	current := ConfigParamValueVersion(`{"api_key":"encrypted-a"}`)
	if err := repo.UpsertOverrideIfVersion(ctx, 37, "embedding", "tenant_override", `{"api_key":"encrypted-b"}`, current, 1); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertOverrideIfVersion(ctx, 37, "embedding", "tenant_override", `{"api_key":"encrypted-c"}`, current, 1); !errors.Is(err, ErrTenantConfigParamVersionConflict) {
		t.Fatalf("stale secret rotation must conflict, got %v", err)
	}
	stored, err := repo.GetByGroupKey(ctx, 37, "embedding", "tenant_override")
	if err != nil || stored.Value != `{"api_key":"encrypted-b"}` {
		t.Fatalf("stale write changed stored config: %+v, %v", stored, err)
	}
	logs, err := repo.AuditLogs(ctx, 37, 10)
	if err != nil || len(logs) != 2 {
		t.Fatalf("audit count=%d err=%v", len(logs), err)
	}
	for _, log := range logs {
		if log.NewValue == `{"api_key":"encrypted-b"}` && log.OldValue != `{"api_key":"encrypted-a"}` {
			t.Fatal("audit lost the locked prior value")
		}
	}
}

func TestTenantConfigParamConcurrentFirstWrite(t *testing.T) {
	database := testutil.NewTestDB(t, &model.TenantConfigParam{}, &model.TenantConfigParamAuditLog{}, &model.ConfigParam{})
	repo := NewTenantConfigParamRepository(database)
	ctx := tenant.OnlyTenant(context.Background(), 37)
	if err := database.Create(&model.ConfigParam{Group: "rerank", Key: "tenant_override", ValueType: "json", Value: `{"enabled":false}`}).Error; err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, raw := range []string{`{"model":"a"}`, `{"model":"b"}`} {
		go func() {
			<-start
			results <- repo.UpsertOverrideIfVersion(ctx, 37, "rerank", "tenant_override", raw, "", 1)
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrTenantConfigParamVersionConflict) {
		t.Fatalf("first writes: %v, %v", first, second)
	}
	logs, err := repo.AuditLogs(ctx, 37, 10)
	if err != nil || len(logs) != 1 || logs[0].OldValue != "" {
		t.Fatalf("first write audit count=%d err=%v", len(logs), err)
	}
}
