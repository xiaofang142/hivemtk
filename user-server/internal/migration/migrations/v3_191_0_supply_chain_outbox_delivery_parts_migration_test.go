package migrations

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainOutboxDeliveryPartsMigrationIsIdempotentAndConstrained(t *testing.T) {
	database := testutil.NewTestDB(t)
	tenantID := uint(912191)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := NewSupplyChainMigration(database).Up(tenant.WithSystemScope(ctx)); err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainOutboxDeliveryPartsMigration(database)
	for attempt := range 2 {
		if err := migration.Up(ctx); err != nil {
			t.Fatalf("migration Up attempt %d: %v", attempt+1, err)
		}
	}
	if !database.Migrator().HasTable(&model.SupplyChainOutboxDeliveryPart{}) {
		t.Fatal("delivery parts table missing")
	}
	var renderModeColumn, partIndexColumn bool
	if err := database.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_notification_template_revisions' AND column_name = 'render_mode')`).Scan(&renderModeColumn).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_outbox_delivery_history' AND column_name = 'part_index')`).Scan(&partIndexColumn).Error; err != nil {
		t.Fatal(err)
	}
	if !renderModeColumn || !partIndexColumn {
		t.Fatalf("migration columns missing: render_mode=%t part_index=%t", renderModeColumn, partIndexColumn)
	}
	revision := model.SupplyChainNotificationTemplateRevision{
		ID: "parts-migration-revision", TenantID: tenantID, TemplateKey: "wecom", Version: 1,
		Title: "标题", Body: "正文 {{ detail_url }}", VariableSchemaJSON: `[]`,
		SensitivityPolicy: "full_lead", Status: "draft", CreatedBy: 9,
	}
	if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
		t.Fatalf("create revision with default render mode: %v", err)
	}
	var loaded model.SupplyChainNotificationTemplateRevision
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, revision.ID).First(&loaded).Error; err != nil {
		t.Fatal(err)
	}
	if loaded.RenderMode != "single" {
		t.Fatalf("default render mode=%q, want single", loaded.RenderMode)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND id = ?", tenantID, revision.ID).Update("render_mode", "broken").Error; err == nil {
		t.Fatal("invalid render mode must be rejected")
	}
	buyer := model.SupplyChainItem{ID: "parts-buyer", TenantID: tenantID, CustomerID: "parts-customer-buyer", Role: model.SupplyChainRoleBuyer}
	seller := model.SupplyChainItem{ID: "parts-seller", TenantID: tenantID, CustomerID: "parts-customer-seller", Role: model.SupplyChainRoleSeller}
	for _, item := range []*model.SupplyChainItem{&buyer, &seller} {
		if err := database.WithContext(ctx).Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, revisionRow := range []model.SupplyChainItemRevision{
		{TenantID: tenantID, ItemID: buyer.ID, Revision: 1},
		{TenantID: tenantID, ItemID: seller.ID, Revision: 1},
	} {
		if err := database.WithContext(ctx).Create(&revisionRow).Error; err != nil {
			t.Fatal(err)
		}
	}
	pair := model.SupplyChainMatchPair{ID: "parts-pair", TenantID: tenantID, BuyerItemID: buyer.ID, BuyerRevision: 1, SellerItemID: seller.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	event := model.SupplyChainNotificationEvent{ID: "parts-event", TenantID: tenantID, PairID: pair.ID, ChannelAccountID: "parts-account", GroupCode: "wecom", GroupVersion: 1, ViewLevel: "safe_task", TemplateVersion: 1, Status: "pending"}
	if err := database.WithContext(ctx).Create(&event).Error; err != nil {
		t.Fatal(err)
	}
	recipient := model.SupplyChainNotificationRecipient{TenantID: tenantID, NotificationID: event.ID, EmployeeUserID: 31, ChannelIdentity: "parts-identity", IdentityVersion: 1}
	if err := database.WithContext(ctx).Create(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	delivery := model.SupplyChainOutboxDelivery{TenantID: tenantID, RecipientID: recipient.ID, IdempotencyKey: "parts-key", Status: "pending"}
	if err := database.WithContext(ctx).Create(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	part := model.SupplyChainOutboxDeliveryPart{
		TenantID: tenantID, DeliveryID: delivery.ID, PartIndex: 1, PartCount: 2,
		IdempotencyKey: "parts-key:part:1", Status: "pending", ContentHash: "hash", ContentRuneLength: 10, ContentByteLength: 20, TemplateVersion: 1, RenderMode: "multipart",
	}
	if err := database.WithContext(ctx).Create(&part).Error; err != nil {
		t.Fatalf("create delivery part: %v", err)
	}
	duplicate := part
	duplicate.ID = 0
	if err := database.WithContext(ctx).Create(&duplicate).Error; err == nil {
		t.Fatal("duplicate part index must be rejected")
	}
	invalid := model.SupplyChainOutboxDeliveryPart{
		TenantID: tenantID, DeliveryID: delivery.ID, PartIndex: 3, PartCount: 2,
		IdempotencyKey: "parts-key:part:3", Status: "pending",
	}
	if err := database.WithContext(ctx).Create(&invalid).Error; err == nil {
		t.Fatal("part index beyond part count must be rejected")
	}
	history := model.SupplyChainOutboxDeliveryHistory{
		TenantID: tenantID, DeliveryID: delivery.ID, PartIndex: 1, RecipientID: recipient.ID,
		AttemptKey: "parts-attempt", Outcome: "accepted", PreviousStatus: "pending", NextStatus: "sent",
		Attempts: 1, AuditAction: "delivery_sent", OccurredAt: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
	}
	if err := database.WithContext(ctx).Create(&history).Error; err != nil {
		t.Fatalf("create part history: %v", err)
	}
	var nilMigration *SupplyChainOutboxDeliveryPartsMigration
	if err := nilMigration.Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewSupplyChainOutboxDeliveryPartsMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil database must fail closed")
	}
	var _ error = migration.Down(ctx)
	if !errors.Is(migration.Down(ctx), nil) {
		t.Fatal("Down must be a no-op")
	}
}
