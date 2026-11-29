// v3_119_0_guard_sanction_active_unique_test.go v3.119.0 索引形状与存量收口。
package migrations

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/contentguard/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func guardSanctionMigrationCtx() context.Context {
	return tenant.WithSystemScope(context.Background())
}

func dropGuardSanctionActiveIndexForTest(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.WithContext(guardSanctionMigrationCtx()).
		Exec("DROP INDEX IF EXISTS " + GuardSanctionActiveUniqueIndexName).Error; err != nil {
		t.Fatalf("drop guard sanction active index: %v", err)
	}
}

func guardSanctionIndexDef(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var def string
	if err := db.WithContext(guardSanctionMigrationCtx()).Raw(`
		SELECT indexdef FROM pg_indexes
		WHERE tablename = 'guard_sanctions' AND indexname = ?
	`, GuardSanctionActiveUniqueIndexName).Scan(&def).Error; err != nil {
		t.Fatalf("read guard sanction index definition: %v", err)
	}
	return def
}

func seedGuardSanction(t *testing.T, db *gorm.DB, row *model.GuardSanction) *model.GuardSanction {
	t.Helper()
	if err := db.WithContext(guardSanctionMigrationCtx()).Create(row).Error; err != nil {
		t.Fatalf("seed guard sanction %+v: %v", row, err)
	}
	return row
}

func TestGuardSanctionActiveUniqueMigrationCreatesIndex(t *testing.T) {
	db := testutil.NewTestDB(t, &model.GuardSanction{})
	dropGuardSanctionActiveIndexForTest(t, db)
	ctx := guardSanctionMigrationCtx()

	// 不同租户的同主体必须各自成行（索引首列是 tenant_id）。
	seedGuardSanction(t, db, &model.GuardSanction{
		TenantID: 11, SubjectType: model.SubjectUser, SubjectID: "same",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelPermanent, Active: true,
	})
	seedGuardSanction(t, db, &model.GuardSanction{
		TenantID: 12, SubjectType: model.SubjectUser, SubjectID: "same",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelPermanent, Active: true,
	})

	m := NewGuardSanctionActiveUniqueMigration(db)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("Up failed: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("second Up must be idempotent: %v", err)
	}

	def := guardSanctionIndexDef(t, db)
	for _, want := range []string{
		"UNIQUE", "tenant_id", "subject_type", "subject_id", "WHERE", "active",
	} {
		if !strings.Contains(def, want) {
			t.Errorf("索引定义缺 %q：%s", want, def)
		}
	}

	// 同租户同主体第二条 active 必须撞库级唯一（应用层竞态的最终兜底）。
	if err := db.WithContext(ctx).Create(&model.GuardSanction{
		TenantID: 11, SubjectType: model.SubjectUser, SubjectID: "same",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelTemp, Active: true,
	}).Error; err == nil {
		t.Fatal("同租户同主体的第二条 active 未被唯一索引拦下")
	}

	// 已解除的行不参与唯一性（部分索引的核心语义）。
	if err := db.WithContext(ctx).Create(&model.GuardSanction{
		TenantID: 11, SubjectType: model.SubjectUser, SubjectID: "same",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelTemp, Active: false,
	}).Error; err != nil {
		t.Fatalf("已解除的历史行不应阻止插入：%v", err)
	}

	if err := m.Down(ctx); err != nil {
		t.Fatalf("Down failed: %v", err)
	}
	if got := guardSanctionIndexDef(t, db); got != "" {
		t.Errorf("Down 后索引仍存在：%s", got)
	}
}

func TestGuardSanctionActiveUniqueMigrationCollapsesDuplicates(t *testing.T) {
	db := testutil.NewTestDB(t, &model.GuardSanction{})
	dropGuardSanctionActiveIndexForTest(t, db)
	ctx := guardSanctionMigrationCtx()
	now := time.Now()

	expiredAt := now.Add(-time.Hour)
	expired := seedGuardSanction(t, db, &model.GuardSanction{
		TenantID: 21, SubjectType: model.SubjectUser, SubjectID: "expired",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelTemp,
		ExpiresAt: &expiredAt, Active: true,
	})

	soon := now.Add(time.Hour)
	later := now.Add(2 * time.Hour)
	weak := seedGuardSanction(t, db, &model.GuardSanction{
		TenantID: 21, SubjectType: model.SubjectUser, SubjectID: "dup",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelTemp,
		ExpiresAt: &soon, Active: true, Reason: "重复 1",
	})
	strong := seedGuardSanction(t, db, &model.GuardSanction{
		TenantID: 21, SubjectType: model.SubjectUser, SubjectID: "dup",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelPermanent,
		Active: true, Reason: "重复 2（永久，应保留）",
	})
	middle := seedGuardSanction(t, db, &model.GuardSanction{
		TenantID: 21, SubjectType: model.SubjectUser, SubjectID: "dup",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelTemp,
		ExpiresAt: &later, Active: true, Reason: "重复 3",
	})

	if err := NewGuardSanctionActiveUniqueMigration(db).Up(ctx); err != nil {
		t.Fatalf("Up failed: %v", err)
	}

	load := func(id uint64) model.GuardSanction {
		var row model.GuardSanction
		if err := db.WithContext(ctx).First(&row, id).Error; err != nil {
			t.Fatalf("load guard sanction %d: %v", id, err)
		}
		return row
	}

	if got := load(expired.ID); got.Active {
		t.Fatalf("过期未收口的行仍 active：%+v", got)
	}
	if got := load(strong.ID); !got.Active {
		t.Fatalf("最强的一条（永久）被错误解除：%+v", got)
	}
	for _, id := range []uint64{weak.ID, middle.ID} {
		got := load(id)
		if got.Active {
			t.Fatalf("重复行 %d 未合并解除：%+v", id, got)
		}
		if !strings.Contains(got.ReleaseReason, "重复处置合并") {
			t.Fatalf("重复行 %d 的解除原因 = %q，应写明合并", id, got.ReleaseReason)
		}
	}

	// 收口完成后，唯一索引必须能建起来并生效。
	var active int64
	if err := db.WithContext(ctx).Model(&model.GuardSanction{}).
		Where("tenant_id = ? AND subject_type = ? AND subject_id = ? AND active = ?",
			21, model.SubjectUser, "dup", true).Count(&active).Error; err != nil {
		t.Fatalf("count active duplicates: %v", err)
	}
	if active != 1 {
		t.Fatalf("合并后 active 行数 = %d，期望 1", active)
	}
}
