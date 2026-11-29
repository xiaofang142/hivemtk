package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func clueDedupMigrationCtx() context.Context {
	return tenant.WithSystemScope(context.Background())
}

func dropClueDedupIndexForTest(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.WithContext(clueDedupMigrationCtx()).
		Exec("DROP INDEX IF EXISTS " + ClueDedupPartialUniqueIndexName).Error; err != nil {
		t.Fatalf("drop index before migration test: %v", err)
	}
}

func clueDedupIndexDef(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var def string
	if err := db.WithContext(clueDedupMigrationCtx()).Raw(`
		SELECT indexdef FROM pg_indexes
		WHERE tablename = 'clues' AND indexname = ?
	`, ClueDedupPartialUniqueIndexName).Scan(&def).Error; err != nil {
		t.Fatalf("read clue dedup index definition: %v", err)
	}
	return def
}

func seedClueForDedupIndex(t *testing.T, db *gorm.DB, tenantID uint, clueType int64, account, name string) *model.Clue {
	t.Helper()
	row := &model.Clue{TenantID: tenantID, Type: clueType, Account: account, Name: name}
	if err := db.WithContext(clueDedupMigrationCtx()).Create(row).Error; err != nil {
		t.Fatalf("seed clue tenant=%d account=%q: %v", tenantID, account, err)
	}
	return row
}

// TestClueDedupPartialUniqueMigrationCreatesIndex v3.118.0 的索引形状必须与
// 仓库侧 ON CONFLICT 的冲突目标逐列一致：部分索引（未软删 + 非空账号）。
func TestClueDedupPartialUniqueMigrationCreatesIndex(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Clue{})
	dropClueDedupIndexForTest(t, db)
	ctx := clueDedupMigrationCtx()

	// 租户内同键只能有一条：不同租户的同键必须各自成行。
	seedClueForDedupIndex(t, db, 11, 5, "same@example.com", "租户 11")
	seedClueForDedupIndex(t, db, 12, 5, "same@example.com", "租户 12")

	m := NewClueDedupPartialUniqueMigration(db)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("Up failed: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("second Up must be idempotent: %v", err)
	}

	def := clueDedupIndexDef(t, db)
	for _, want := range []string{
		"UNIQUE", "tenant_id", "type", "account",
		"WHERE", "deleted_at IS NULL", "account <> ''",
	} {
		if !strings.Contains(def, want) {
			t.Errorf("索引定义缺 %q：%s", want, def)
		}
	}

	// 租户内活行重复必须撞库级唯一（应用层竞态的最终兜底）。
	dup := &model.Clue{TenantID: 11, Type: 5, Account: "same@example.com", Name: "并发导入的另一侧"}
	if err := db.WithContext(ctx).Create(dup).Error; err == nil {
		t.Fatal("同租户同 (type, account) 的活行未被唯一索引拦下")
	}

	// 软删行不参与唯一性：删除后同一联系人可以重新导入（部分索引的核心语义）。
	rows := []model.Clue{}
	if err := db.WithContext(ctx).Where("tenant_id = ?", 11).Find(&rows).Error; err != nil {
		t.Fatalf("read tenant 11 clues: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("tenant 11 live rows = %d, want 1", len(rows))
	}
	if err := db.WithContext(ctx).Delete(&model.Clue{}, "id = ?", rows[0].ID).Error; err != nil {
		t.Fatalf("soft delete clue: %v", err)
	}
	if err := db.WithContext(ctx).Create(&model.Clue{
		TenantID: 11, Type: 5, Account: "same@example.com", Name: "重新导入",
	}).Error; err != nil {
		t.Fatalf("软删后重新导入同键失败（索引谓词漏了 deleted_at IS NULL）: %v", err)
	}

	// Down 只撤销本次实际新建的索引。
	if err := m.Down(ctx); err != nil {
		t.Fatalf("Down failed: %v", err)
	}
	if got := clueDedupIndexDef(t, db); got != "" {
		t.Errorf("Down 后索引仍存在：%s", got)
	}
	if err := m.Down(ctx); err != nil {
		t.Fatalf("second Down must be idempotent: %v", err)
	}
}

// TestClueDedupPartialUniqueMigrationFailsClosedOnDuplicates 存量重复不得被静默
// 删改：迁移只体检并报出前几条重复键，运维合并后重跑即可。
func TestClueDedupPartialUniqueMigrationFailsClosedOnDuplicates(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Clue{})
	dropClueDedupIndexForTest(t, db)
	ctx := clueDedupMigrationCtx()

	seedClueForDedupIndex(t, db, 21, 7, "dup@example.com", "历史重复 1")
	seedClueForDedupIndex(t, db, 21, 7, "dup@example.com", "历史重复 2")

	err := NewClueDedupPartialUniqueMigration(db).Up(ctx)
	if err == nil {
		t.Fatal("存量重复时 Up 必须 fail-closed，实际成功")
	}
	for _, want := range []string{"duplicate", "tenant_id=21", "dup@example.com"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误信息缺 %q（运维需要定位到具体键）：%v", want, err)
		}
	}
	if def := clueDedupIndexDef(t, db); def != "" {
		t.Errorf("重复数据未清理前不得建索引：%s", def)
	}
}
