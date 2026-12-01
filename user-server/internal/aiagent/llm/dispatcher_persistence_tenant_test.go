package llm

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// TestDispatcherPersistenceTenant_StaticGuards 静态判据：provider/route 的 upsert
// 与 delete 必须按 (tenant_id, ...) 定位。任何「按 name/scenario 跨租户覆盖或删除」
// 的回退都会在这里变红，不依赖测试库是否可用。
func TestDispatcherPersistenceTenant_StaticGuards(t *testing.T) {
	src := readLLMSource(t, "dispatcher_persistence.go")

	upsertProvider := funcBodyFromSource(t, src, "UpsertProviderToDBForTenant")
	for _, want := range []string{
		`Where("name = ? AND tenant_id <> ?", pc.Name, tenantID).Count(&others)`,
		"if others > 0 {",
		"拒绝跨租户覆盖",
		`Where("tenant_id = ? AND name = ?", tenantID, pc.Name)`,
		"row.TenantID = tenantID",
	} {
		if !strings.Contains(upsertProvider, want) {
			t.Errorf("UpsertProviderToDBForTenant 缺少租户保护片段: %s", want)
		}
	}

	upsertRoute := funcBodyFromSource(t, src, "UpsertRouteToDBForTenant")
	for _, want := range []string{
		`Where("scenario = ? AND tenant_id <> ?", string(r.Scenario), tenantID).Count(&others)`,
		"if others > 0 {",
		`Where("tenant_id = ? AND scenario = ?", tenantID, string(r.Scenario))`,
		"TenantID:  tenantID,",
	} {
		if !strings.Contains(upsertRoute, want) {
			t.Errorf("UpsertRouteToDBForTenant 缺少租户保护片段: %s", want)
		}
	}

	deleteProvider := funcBodyFromSource(t, src, "DeleteProviderFromDBForTenant")
	if !strings.Contains(deleteProvider, `Where("tenant_id = ? AND name = ?", tenantID, name)`) {
		t.Error("DeleteProviderFromDBForTenant 删除必须带 tenant_id 谓词")
	}
	deleteRoute := funcBodyFromSource(t, src, "DeleteRouteFromDBForTenant")
	if !strings.Contains(deleteRoute, `Where("tenant_id = ? AND scenario = ?", tenantID, string(scenario))`) {
		t.Error("DeleteRouteFromDBForTenant 删除必须带 tenant_id 谓词")
	}

	// 不得存在裸 Where("name = ?", ...).Delete / Where("scenario = ?", ...).Delete。
	compact := strings.Join(strings.Fields(src), " ")
	bareDelete := regexp.MustCompile(`Where\("(?:name|scenario) = \?"[^)]*\) *\.? *Delete\(`)
	if bareDelete.MatchString(compact) {
		t.Error("发现无租户谓词的裸删除（Where(name/scenario).Delete）")
	}
}

// TestDispatcherPersistenceTenant_CrossTenantWriteAndDelete 在真实测试库上钉死
// F-S069-05：tenant 8 不能覆盖/删除 tenant 7 的同名 provider。
// 本地缺测试库配置/实例不可达时按 testutil helper 口径如实 SKIP，不伪造凭据。
func TestDispatcherPersistenceTenant_CrossTenantWriteAndDelete(t *testing.T) {
	if os.Getenv("POSTGRES_TEST_DSN") == "" &&
		os.Getenv("POSTGRES_TEST_PASSWORD") == "" && os.Getenv("POSTGRES_PASSWORD") == "" {
		t.Skip("测试库口令未配置（POSTGRES_TEST_PASSWORD / POSTGRES_PASSWORD），DB 用例按设计 SKIP")
	}
	database := testutil.NewTestDBOrSkip(t, &model.LLMProvider{}, &model.LLMRoutingRule{})

	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	setAuditDB(database)
	t.Cleanup(func() { setAuditDB(nil) })

	const name = "cross-tenant-shared-name"
	sysCtx := tenant.WithSystemScope(context.Background())
	if err := database.WithContext(sysCtx).Create(&model.LLMProvider{
		TenantID: 7, Name: name, Model: "seed-model", APIType: "openai", Enabled: true,
	}).Error; err != nil {
		t.Fatalf("seed tenant 7 provider 失败: %v", err)
	}

	d := newDispatcherBase(nil)
	pc := ProviderConfig{Name: name, Model: "tenant8-model", APIType: "openai", Enabled: true, QualityScore: 0.5}

	// 同名行属于 tenant 7：tenant 8 写入必须被拒绝。
	if err := d.UpsertProviderToDBForTenant(pc, 8); err == nil {
		t.Fatal("跨租户同名 upsert 必须报错，不能覆盖 tenant 7 的行")
	}
	var tenant7 model.LLMProvider
	if err := database.WithContext(sysCtx).
		Where("tenant_id = ? AND name = ?", 7, name).First(&tenant7).Error; err != nil {
		t.Fatalf("tenant 7 行应仍存在: %v", err)
	}
	if tenant7.TenantID != 7 || tenant7.Model != "seed-model" {
		t.Fatalf("tenant 7 行被跨租户改写: %+v", tenant7)
	}
	var tenant8Count int64
	if err := database.WithContext(sysCtx).Model(&model.LLMProvider{}).
		Where("tenant_id = ? AND name = ?", 8, name).Count(&tenant8Count).Error; err != nil {
		t.Fatal(err)
	}
	if tenant8Count != 0 {
		t.Fatalf("跨租户 upsert 不应新建 tenant 8 行，实际 %d 行", tenant8Count)
	}

	// tenant 8 删除也不能碰到 tenant 7 的行。
	if err := d.DeleteProviderFromDBForTenant(name, 8); err != nil {
		t.Fatalf("tenant 8 删除失败: %v", err)
	}
	var afterDelete int64
	if err := database.WithContext(sysCtx).Model(&model.LLMProvider{}).
		Where("tenant_id = ? AND name = ?", 7, name).Count(&afterDelete).Error; err != nil {
		t.Fatal(err)
	}
	if afterDelete != 1 {
		t.Fatalf("跨租户删除误删 tenant 7 行，实际剩 %d 行", afterDelete)
	}

	// 正向对照：本租户可以写入并删除自己的独占名称。
	pc.Name = "tenant8-owned-provider"
	if err := d.UpsertProviderToDBForTenant(pc, 8); err != nil {
		t.Fatalf("tenant 8 写自己的行应成功: %v", err)
	}
	var own model.LLMProvider
	if err := database.WithContext(sysCtx).Where("tenant_id = ? AND name = ?", 8, pc.Name).First(&own).Error; err != nil {
		t.Fatalf("tenant 8 自有行应存在: %v", err)
	}
	if own.Model != pc.Model {
		t.Fatalf("tenant 8 自有行模型=%q，期望 %q", own.Model, pc.Model)
	}
	if err := d.DeleteProviderFromDBForTenant(pc.Name, 8); err != nil {
		t.Fatalf("tenant 8 删自己的行应成功: %v", err)
	}
	if err := database.WithContext(sysCtx).Model(&model.LLMProvider{}).Where("tenant_id = ? AND name = ?", 8, pc.Name).Count(&tenant8Count).Error; err != nil {
		t.Fatal(err)
	}
	if tenant8Count != 0 {
		t.Fatalf("tenant 8 自有行删除后仍剩 %d 行", tenant8Count)
	}
}
