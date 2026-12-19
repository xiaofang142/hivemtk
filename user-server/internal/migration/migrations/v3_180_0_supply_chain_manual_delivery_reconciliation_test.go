package migrations

import (
	"context"
	"sync"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm/schema"
)

func TestSupplyChainManualDeliveryReconciliationMigrationAddsVerificationReference(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 912180)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainManualDeliveryReconciliationMigration(database)
	for range 2 {
		if err := migration.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !database.Migrator().HasColumn(&model.SupplyChainOutboxDeliveryHistory{}, "VerificationReference") {
		t.Fatal("manual verification reference column missing")
	}
	parsed, err := schema.Parse(&model.SupplyChainOutboxDeliveryHistory{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	field := parsed.LookUpField("VerificationReference")
	if field == nil || field.DBName != "verification_reference" {
		t.Fatalf("verification reference model mapping invalid: %+v", field)
	}
	var acceptsManualOutcome bool
	if err := database.Raw(`SELECT EXISTS (
		SELECT 1 FROM pg_constraint
		WHERE conrelid = 'supply_chain_outbox_delivery_history'::regclass
		AND conname = 'ck_supply_chain_delivery_history_outcome'
		AND pg_get_constraintdef(oid) LIKE '%manual-delivered%'
		AND pg_get_constraintdef(oid) LIKE '%manual-failed%'
	)`).Scan(&acceptsManualOutcome).Error; err != nil {
		t.Fatal(err)
	}
	if !acceptsManualOutcome {
		t.Fatal("manual disposition outcomes are not permitted by the history constraint")
	}
}
