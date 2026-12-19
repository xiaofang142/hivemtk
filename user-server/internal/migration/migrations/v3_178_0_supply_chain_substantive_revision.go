package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainSubstantiveRevisionMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainSubstantiveRevisionMigration)(nil)

func NewSupplyChainSubstantiveRevisionMigration(database *gorm.DB) *SupplyChainSubstantiveRevisionMigration {
	return &SupplyChainSubstantiveRevisionMigration{db: database}
}

func (*SupplyChainSubstantiveRevisionMigration) Version() string { return "v3.178.0" }

func (*SupplyChainSubstantiveRevisionMigration) Name() string {
	return "供应链条目实质修订追踪"
}

func (*SupplyChainSubstantiveRevisionMigration) Description() string {
	return "为条目记录最近一次实质修订版本，非实质修订不再触发重复撮合与通知"
}

func (migration *SupplyChainSubstantiveRevisionMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain substantive revision migration unavailable")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	for _, statement := range []string{
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'supply_chain_items' AND column_name = 'substantive_revision') THEN ALTER TABLE supply_chain_items ADD COLUMN substantive_revision integer NOT NULL DEFAULT 0; END IF; END $$`,
		`CREATE INDEX IF NOT EXISTS idx_supply_chain_item_substantive_revision ON supply_chain_items (tenant_id, substantive_revision)`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'supply_chain_item_revisions' AND column_name = 'substantive_hash') THEN ALTER TABLE supply_chain_item_revisions ADD COLUMN substantive_hash varchar(64) NOT NULL DEFAULT ''; END IF; END $$`,
		`CREATE INDEX IF NOT EXISTS idx_supply_chain_revision_substantive_hash ON supply_chain_item_revisions (tenant_id, item_id, revision, substantive_hash)`,
		`DO $$ BEGIN UPDATE supply_chain_items item SET substantive_revision = item.current_revision WHERE item.substantive_revision = 0 AND EXISTS (SELECT 1 FROM supply_chain_item_revisions rev WHERE rev.tenant_id = item.tenant_id AND rev.item_id = item.id AND rev.revision = item.current_revision) AND NOT EXISTS (SELECT 1 FROM supply_chain_item_revisions other WHERE other.tenant_id = item.tenant_id AND other.item_id = item.id AND other.revision < item.current_revision AND other.substantive_hash <> '' AND other.substantive_hash <> (SELECT cur.substantive_hash FROM supply_chain_item_revisions cur WHERE cur.tenant_id = item.tenant_id AND cur.item_id = item.id AND cur.revision = item.current_revision)) AND item.current_revision > 1; END $$`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			return fmt.Errorf("apply supply-chain substantive revision statement: %w", err)
		}
	}
	return nil
}

func (*SupplyChainSubstantiveRevisionMigration) Down(context.Context) error {
	return nil
}
