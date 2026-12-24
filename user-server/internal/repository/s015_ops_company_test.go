package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func newS015MessageHubRepo(t *testing.T) (*CSPlusOpsRepository, *gorm.DB, context.Context) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	return NewCSPlusOpsRepositoryWithDB(database), database, ctx
}

func seedS015FailedMessages(t *testing.T, database *gorm.DB, ctx context.Context, n int) []*model.MessageHub {
	t.Helper()
	base := time.Now().Add(-time.Hour)
	rows := make([]*model.MessageHub, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, &model.MessageHub{
			TenantID: 1, GroupCode: "telegram", MsgID: fmt.Sprintf("s015-m-%05d", i),
			Direction: "outbound", AccountID: "acc-1",
			ConversationID: fmt.Sprintf("s015-conv-%05d", i),
			MsgType:        "text", Status: "failed", SentAt: base,
		})
	}
	if err := database.WithContext(ctx).CreateInBatches(rows, 200).Error; err != nil {
		t.Fatalf("seed message_hub: %v", err)
	}
	return rows
}

// F-S015-03：GORM 的 UPDATE 不渲染 Limit，旧实现一条语句把整个 failed 积压翻成 pending。
func TestS015BatchRetryFailedCapsBatch(t *testing.T) {
	repo, database, ctx := newS015MessageHubRepo(t)
	rows := seedS015FailedMessages(t, database, ctx, 1200)

	n, err := repo.BatchRetryFailed(ctx)
	if err != nil {
		t.Fatalf("BatchRetryFailed: %v", err)
	}
	if n != 500 {
		t.Fatalf("单批必须恰好 500 行，实际 RowsAffected=%d", n)
	}
	var failed, pending int64
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("status = 'failed'").Count(&failed).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("status = 'pending'").Count(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if failed != 700 || pending != 500 {
		t.Fatalf("批次边界错误: failed=%d pending=%d（期望 700/500）", failed, pending)
	}
	// 批次必须按 id 升序取前 500，保证重复调用可以推进。
	var maxPendingID uint
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("status = 'pending'").
		Select("COALESCE(MAX(id),0)").Scan(&maxPendingID).Error; err != nil {
		t.Fatal(err)
	}
	if maxPendingID != rows[499].ID {
		t.Fatalf("批次未按 id 升序: maxPendingID=%d want=%d", maxPendingID, rows[499].ID)
	}
}

// F-S015-09：`ORDER BY updated_at` 解析到输出列别名（sent_at），既无 NULLS LAST
// 也不是"最近失败优先"。
func TestS015ListFailedMessagesSentinelsAndOrder(t *testing.T) {
	repo, database, ctx := newS015MessageHubRepo(t)
	now := time.Now()
	oldest := &model.MessageHub{TenantID: 1, GroupCode: "telegram", MsgID: "s015-oldest", Direction: "outbound",
		AccountID: "acc-1", ConversationID: "c-oldest", MsgType: "text", Status: "failed", SentAt: now.Add(-time.Hour)}
	newest := &model.MessageHub{TenantID: 1, GroupCode: "telegram", MsgID: "s015-newest", Direction: "outbound",
		AccountID: "acc-1", ConversationID: "c-newest", MsgType: "text", Status: "failed", SentAt: now.Add(-time.Minute)}
	middle := &model.MessageHub{TenantID: 1, GroupCode: "telegram", MsgID: "s015-middle", Direction: "outbound",
		AccountID: "acc-1", ConversationID: "c-middle", MsgType: "text", Status: "failed", SentAt: now.Add(-10 * time.Minute)}
	for _, row := range []*model.MessageHub{oldest, middle, newest} {
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed %s: %v", row.MsgID, err)
		}
	}
	// 生产库 sent_at 可空：NULL 在 DESC 下默认排最前，必须显式 NULLS LAST。
	if err := database.WithContext(ctx).Exec("UPDATE message_hub SET sent_at = NULL WHERE id = ?", oldest.ID).Error; err != nil {
		t.Fatalf("clear sent_at: %v", err)
	}

	rows, err := repo.ListFailedMessages(ctx, 10)
	if err != nil {
		t.Fatalf("ListFailedMessages: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("len=%d want=3", len(rows))
	}
	got := []string{rows[0].MsgID, rows[1].MsgID, rows[2].MsgID}
	want := []string{"s015-newest", "s015-middle", "s015-oldest"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("死信顺序=%v want=%v（NULL sent_at 必须排最后）", got, want)
		}
	}
}

// F-S015-11：DB 句柄缺失不能报告"0 条失败消息"这种健康的空队列。
func TestS015OpsStoreUnavailable(t *testing.T) {
	repo := NewCSPlusOpsRepositoryWithDB(nil)
	ctx := context.Background()
	if _, err := repo.CountFailedMessages(ctx); !errors.Is(err, ErrCSPlusOpsStoreUnavailable) {
		t.Fatalf("CountFailedMessages 未装配 DB 必须返回哨兵错误，实际 %v", err)
	}
	if _, err := repo.ListFailedMessages(ctx, 10); !errors.Is(err, ErrCSPlusOpsStoreUnavailable) {
		t.Fatalf("ListFailedMessages 未装配 DB 必须返回哨兵错误，实际 %v", err)
	}
	if _, err := repo.BatchRetryFailed(ctx); !errors.Is(err, ErrCSPlusOpsStoreUnavailable) {
		t.Fatalf("BatchRetryFailed 未装配 DB 必须返回哨兵错误，实际 %v", err)
	}
}

// F-S015-04：is_primary=false 必须能落库；请求体里的 deleted_at/created_by
// 不得经由整模型 Updates/Create 写入。
func TestS015CompanyRelationUpsertExplicitColumns(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Company{}, &model.CustomerCompanyRelation{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	if err := database.WithContext(ctx).Create(&model.Customer{
		TenantID: 1, ID: "cust-1", UnifiedID: "phone:cust-1", Name: "客户一",
	}).Error; err != nil {
		t.Fatalf("seed customer: %v", err)
	}
	repo := NewCompanyRepository()

	rel := &model.CustomerCompanyRelation{
		CustomerID: "cust-1", CompanyID: 1, RelationType: "primary",
		IsPrimary: true, Source: "portal", SourceRef: "ref-1",
	}
	if err := repo.UpsertRelation(ctx, rel); err != nil {
		t.Fatalf("首次 upsert: %v", err)
	}
	if rel.ID == 0 {
		t.Fatal("首次 upsert 必须回填主键")
	}

	demote := &model.CustomerCompanyRelation{
		CustomerID: "cust-1", CompanyID: 1, RelationType: "primary", IsPrimary: false,
	}
	if err := repo.UpsertRelation(ctx, demote); err != nil {
		t.Fatalf("降级 upsert: %v", err)
	}
	var got model.CustomerCompanyRelation
	if err := database.WithContext(ctx).Where("id = ?", rel.ID).First(&got).Error; err != nil {
		t.Fatalf("reload relation: %v", err)
	}
	if got.IsPrimary {
		t.Fatal("is_primary=false 必须落库（结构体 Updates 跳过零值是原缺陷）")
	}
	if got.Source != "portal" || got.SourceRef != "ref-1" {
		t.Fatalf("未传 source/source_ref 时不得清空历史值: source=%q ref=%q", got.Source, got.SourceRef)
	}

	// 插入路径：请求体整模型绑定，deleted_at/created_by/主键都必须被忽略。
	now := time.Now()
	uid := uint(42)
	evil := &model.CustomerCompanyRelation{
		ID: 123456, CustomerID: "cust-1", CompanyID: 2, RelationType: "secondary",
		IsPrimary: false, DeletedAt: &now, CreatedBy: &uid, UpdatedBy: &uid,
	}
	if err := repo.UpsertRelation(ctx, evil); err != nil {
		t.Fatalf("带审计列的 upsert: %v", err)
	}
	var inserted model.CustomerCompanyRelation
	if err := database.WithContext(ctx).Where("customer_id = ? AND company_id = ?", "cust-1", 2).First(&inserted).Error; err != nil {
		t.Fatalf("reload inserted relation: %v", err)
	}
	if inserted.DeletedAt != nil {
		t.Fatal("客户端传入的 deleted_at 不得让关系行直接软删")
	}
	if inserted.CreatedBy != nil || inserted.UpdatedBy != nil {
		t.Fatalf("created_by/updated_by 不得由请求体写入: %+v", inserted)
	}
	if inserted.ID == 123456 {
		t.Fatal("客户端传入的主键不得被采用")
	}

	// 更新路径同样不能写审计列。
	evil2 := &model.CustomerCompanyRelation{
		CustomerID: "cust-1", CompanyID: 2, RelationType: "secondary",
		IsPrimary: true, DeletedAt: &now, CreatedBy: &uid,
	}
	if err := repo.UpsertRelation(ctx, evil2); err != nil {
		t.Fatalf("更新路径 upsert: %v", err)
	}
	if err := database.WithContext(ctx).Where("id = ?", inserted.ID).First(&inserted).Error; err != nil {
		t.Fatalf("reload updated relation: %v", err)
	}
	if inserted.DeletedAt != nil || inserted.CreatedBy != nil {
		t.Fatalf("更新路径不得写 deleted_at/created_by: %+v", inserted)
	}
	if !inserted.IsPrimary {
		t.Fatal("更新路径必须能置 is_primary=true")
	}
}

// F-S015-07：公司列表按 updated_at 翻页，必须补 id 兜底。
func TestS015CompanyListOrderingStable(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Company{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	same := time.Now().Add(-time.Hour)
	for _, name := range []string{"A公司", "B公司", "C公司"} {
		if err := database.WithContext(ctx).Create(&model.Company{
			TenantID: 1, Name: name, UpdatedAt: same, CreatedAt: same,
		}).Error; err != nil {
			t.Fatalf("seed company %s: %v", name, err)
		}
	}
	items, total, err := NewCompanyRepository().List(ctx, "", 1, 10)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 3 || len(items) != 3 {
		t.Fatalf("total=%d len=%d", total, len(items))
	}
	for i := 1; i < len(items); i++ {
		if items[i-1].ID <= items[i].ID {
			t.Fatalf("updated_at 并列时必须按 id DESC 稳定排序: %d -> %d", items[i-1].ID, items[i].ID)
		}
	}
}
