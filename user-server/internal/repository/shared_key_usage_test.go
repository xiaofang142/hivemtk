package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSharedKeyUsageCountsOnlySuccessfulOperatorCallsByShanghaiDay(t *testing.T) {
	ctx := tenant.WithSystemScope(context.Background())
	database := testutil.NewTestDB(t, &model.Tenant{}, &model.LLMProvider{}, &model.LLMRoutingLog{}).WithContext(ctx)
	start := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	if err := database.Create(&[]model.Tenant{{ID: 17, Code: "alpha"}, {ID: 18, Code: "beta"}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&[]model.LLMProvider{
		{TenantID: 1, Name: "shared", Source: "self", APIKey: "fixture", Model: "chat", BaseURL: "https://example.org", CreatedAt: start},
		{TenantID: 17, Name: "own", Source: "self", APIKey: "fixture", Model: "chat", BaseURL: "https://example.org", CreatedAt: start},
		{TenantID: 1, Name: "proxy", Source: "platform", APIKey: "fixture", Model: "chat", BaseURL: "https://example.org", CreatedAt: start},
		{TenantID: 1, Name: "no-key", Source: "self", Model: "chat", BaseURL: "https://example.org", CreatedAt: start},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Exec(`INSERT INTO llm_routing_logs (tenant_id, provider, model, base_url, scenario, created_at, success, from_cache, prompt_tokens, completion_tokens, total_tokens)
		SELECT tenant_id, provider, 'chat', endpoint, 'test', ?::timestamptz + seconds * interval '1 second', success, cached, 12, 3, 15
		FROM (VALUES (17,'shared','https://example.org',0,true,false), (17,'shared','https://example.org',1,true,false),
		(18,'shared','https://example.org',2,true,false), (17,'own','https://example.org',3,true,false),
		(17,'proxy','https://example.org',4,true,false), (17,'no-key','https://example.org',5,true,false),
		(17,'shared','https://example.org',6,false,false), (17,'shared','https://example.org',7,true,true),
		(17,'shared','https://old.example.org',8,true,false), (17,'shared','https://example.org',-1,true,false),
		(17,'shared','https://example.org',60,true,false)) AS samples(tenant_id,provider,endpoint,seconds,success,cached)`, start).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewSharedKeyUsageRepository(database)
	if _, err := repo.Daily(context.Background(), start, start.Add(time.Minute)); err == nil {
		t.Fatal("cross-tenant report allowed without system scope")
	}
	rows, err := repo.Daily(ctx, start.Add(-time.Hour), start.Add(time.Minute))
	if err != nil || len(rows) != 2 {
		t.Fatalf("daily rows = %+v, err = %v", rows, err)
	}
	if rows[0].StatDate != "2026-12-11" || rows[0].TenantCode != "alpha" || rows[0].Calls != 2 || rows[0].PromptTokens != 24 || rows[0].CompletionTokens != 6 || rows[1].TenantCode != "beta" || rows[1].Calls != 1 {
		t.Fatalf("wrong ownership or date: %+v", rows)
	}
}
