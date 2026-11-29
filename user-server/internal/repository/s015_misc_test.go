package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// newS015DryRunDB 构造只生成 SQL、不连库的句柄（沿用包内既有契约测试写法）。
func newS015DryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	database, err := gorm.Open(
		postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=8217 user=contract dbname=contract sslmode=disable"}),
		&gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run db: %v", err)
	}
	return database
}

func useS015GlobalDB(t *testing.T, database *gorm.DB) {
	t.Helper()
	prev := db.GetDB()
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(prev) })
}

// F-S015-05：标签分段查询用 json.Marshal 生成 @> 右操作数。
// 旧实现只转义 '"' 和 '\'，标签含换行/制表符时 PG 以 22P02 拒掉整条查询。
func TestS015CustomerTagSegmentJSONEscaping(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{})
	useS015GlobalDB(t, database)
	ctx := tenant.WithTenantID(context.Background(), 1)

	tag := "a\nb\t\"c\"\\d"
	rawTags, err := json.Marshal([]string{tag})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.Customer{
		TenantID: 1, ID: "c-tag", UnifiedID: "phone:c-tag", Name: "标签客户", Tags: string(rawTags),
	}).Error; err != nil {
		t.Fatalf("seed customer: %v", err)
	}

	rows, total, err := NewCustomerRepository().SearchByFilter(ctx, CustomerSearchFilter{Tag: tag})
	if err != nil {
		t.Fatalf("标签含控制字符时查询不得失败（22P02）: %v", err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != "c-tag" {
		t.Fatalf("分段结果错误: total=%d rows=%+v", total, rows)
	}
}

// F-S015-07：同秒批量导入的客户按 created_at 翻页时不得重复/漏行。
func TestS015CustomerListPaginationStable(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{})
	useS015GlobalDB(t, database)
	ctx := tenant.WithTenantID(context.Background(), 1)

	same := time.Now().Add(-time.Hour)
	for i := 0; i < 40; i++ {
		if err := database.WithContext(ctx).Create(&model.Customer{
			TenantID: 1, ID: fmt.Sprintf("s015-c-%02d", i),
			UnifiedID: fmt.Sprintf("phone:s015-%02d", i), Name: fmt.Sprintf("客户%02d", i),
			CreatedAt: same,
		}).Error; err != nil {
			t.Fatalf("seed customer %d: %v", i, err)
		}
	}
	repo := NewCustomerRepository()
	seen := map[string]bool{}
	for page := 1; page <= 4; page++ {
		rows, total, err := repo.List(ctx, page, 10, "")
		if err != nil {
			t.Fatalf("List(page=%d): %v", page, err)
		}
		if total != 40 {
			t.Fatalf("total=%d want=40", total)
		}
		if len(rows) != 10 {
			t.Fatalf("page %d len=%d want=10", page, len(rows))
		}
		for _, row := range rows {
			if seen[row.ID] {
				t.Fatalf("第 %d 页重复返回 %s（created_at 并列且无 id 兜底）", page, row.ID)
			}
			seen[row.ID] = true
		}
	}
	if len(seen) != 40 {
		t.Fatalf("四页并集=%d want=40", len(seen))
	}
}

// F-S015-07：其余 offset 列表的并列排序兜底。
func TestS015OffsetListingsOrderingTiebreak(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	same := time.Now().Add(-time.Hour)

	t.Run("customer_rfm", func(t *testing.T) {
		database := testutil.NewTestDB(t, &model.CustomerRFM{})
		for i := 0; i < 3; i++ {
			if err := database.WithContext(ctx).Create(&model.CustomerRFM{
				TenantID: 1, CustomerID: fmt.Sprintf("s015-rfm-%d", i),
				CompositeScore: 50, MonetaryTotal: 100, Segment: "loyal", ComputedAt: same,
			}).Error; err != nil {
				t.Fatal(err)
			}
		}
		rows, total, err := NewCustomerRFMRepositoryWithDB(database).ListBySegment(ctx, "", 1, 10)
		if err != nil || total != 3 {
			t.Fatalf("ListBySegment: total=%d err=%v", total, err)
		}
		for i := 1; i < len(rows); i++ {
			if rows[i-1].ID <= rows[i].ID {
				t.Fatalf("并列分数必须按 id DESC 兜底: %d -> %d", rows[i-1].ID, rows[i].ID)
			}
		}
	})

	t.Run("customer_tag_assignment", func(t *testing.T) {
		database := testutil.NewTestDB(t, &model.CustomerTagAssignment{})
		for i, id := range []string{"s015-a", "s015-b", "s015-c"} {
			if err := database.WithContext(ctx).Create(&model.CustomerTagAssignment{
				TenantID: 1, ID: id, CustomerID: fmt.Sprintf("cust-%d", i), Tag: "vip", CreatedAt: same,
			}).Error; err != nil {
				t.Fatal(err)
			}
		}
		ids, total, err := NewCustomerTagAssignmentRepositoryWithDB(database).ListCustomerIDsByTag(ctx, "vip", 2)
		if err != nil || total != 3 {
			t.Fatalf("ListCustomerIDsByTag: total=%d err=%v", total, err)
		}
		// Pluck("customer_id")：assignment id s015-c/s015-b 分别对应 cust-2/cust-1。
		if len(ids) != 2 || ids[0] != "cust-2" || ids[1] != "cust-1" {
			t.Fatalf("并列打标时间必须按 assignment id DESC 取前 N，实际 %v", ids)
		}
	})

	t.Run("customer_import_job", func(t *testing.T) {
		database := testutil.NewTestDB(t, &model.CustomerImportJob{})
		useS015GlobalDB(t, database)
		for i := 0; i < 2; i++ {
			if err := database.WithContext(ctx).Create(&model.CustomerImportJob{
				TenantID: 1, JobID: fmt.Sprintf("job-%d", i), CreatedAt: same,
			}).Error; err != nil {
				t.Fatal(err)
			}
		}
		rows, total, err := NewCustomerImportJobRepository().List(ctx, 1, 10)
		if err != nil || total != 2 {
			t.Fatalf("import job List: total=%d err=%v", total, err)
		}
		if rows[0].ID <= rows[1].ID {
			t.Fatalf("同秒创建的导入任务必须按 id DESC 排序: %d -> %d", rows[0].ID, rows[1].ID)
		}
	})

	t.Run("config_param_audit", func(t *testing.T) {
		database := testutil.NewTestDB(t, &model.ConfigParamAuditLog{})
		for i := 0; i < 2; i++ {
			if err := database.WithContext(ctx).Create(&model.ConfigParamAuditLog{
				ParamKey: fmt.Sprintf("k-%d", i), Action: "update", CreatedAt: same,
			}).Error; err != nil {
				t.Fatal(err)
			}
		}
		logs, err := NewConfigParamRepository(database).AuditLogs(ctx, 10)
		if err != nil || len(logs) != 2 {
			t.Fatalf("AuditLogs: len=%d err=%v", len(logs), err)
		}
		if logs[0].ID <= logs[1].ID {
			t.Fatalf("同秒审计日志必须按 id DESC 排序: %d -> %d", logs[0].ID, logs[1].ID)
		}
	})
}

// F-S015-08：on 模式无租户绑定时必须 fail-closed，不能回落 1 号租户。
func TestS015CustomIntentFailsClosedWithoutTenant(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	repo := NewCustomIntentRepositoryWithDB(newS015DryRunDB(t))
	ctx := context.Background()
	if _, err := repo.ListEnabled(ctx); err == nil {
		t.Fatal("on 模式无租户绑定：ListEnabled 必须报错而不是读默认租户")
	}
	if _, _, err := repo.List(ctx, 1, 10); err == nil {
		t.Fatal("on 模式无租户绑定：List 必须报错")
	}
	if _, err := repo.GetByType(ctx, "greeting"); err == nil {
		t.Fatal("on 模式无租户绑定：GetByType 必须报错")
	}
	if err := repo.Create(ctx, &model.CustomIntent{Type: "greeting"}); err == nil {
		t.Fatal("on 模式无租户绑定：Create 必须报错")
	}
	// 有绑定则正常（DryRun 不执行 SQL）。
	if _, err := repo.ListEnabled(tenant.WithTenantID(ctx, 3)); err != nil {
		t.Fatalf("显式绑定租户后必须可用: %v", err)
	}
	// off 模式（单租户）仍回落默认租户，单租户部署不受影响。
	tenant.SetMode(tenant.ModeOff)
	if _, err := repo.ListEnabled(ctx); err != nil {
		t.Fatalf("off 模式无绑定必须回落默认租户: %v", err)
	}
}

// F-S015-13：重新打标只带 confidence 时不得清空历史 category/source。
func TestS015TagAssignmentUpsertPreservesCategory(t *testing.T) {
	database := testutil.NewTestDB(t, &model.CustomerTagAssignment{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	repo := NewCustomerTagAssignmentRepositoryWithDB(database)

	if err := repo.Upsert(ctx, &model.CustomerTagAssignment{
		TenantID: 1, CustomerID: "c1", Tag: "vip", Category: "behavior", Source: "rule", Confidence: 0.4,
	}); err != nil {
		t.Fatalf("首次 upsert: %v", err)
	}
	if err := repo.Upsert(ctx, &model.CustomerTagAssignment{
		TenantID: 1, CustomerID: "c1", Tag: "vip", Category: "", Source: "", Confidence: 0.9,
	}); err != nil {
		t.Fatalf("二次 upsert: %v", err)
	}
	got, err := repo.GetByCustomerAndTag(ctx, "c1", "vip")
	if err != nil || got == nil {
		t.Fatalf("GetByCustomerAndTag: %v %+v", err, got)
	}
	if got.Category != "behavior" || got.Source != "rule" {
		t.Fatalf("空 category/source 不得覆盖历史值: %+v", got)
	}
	if got.Confidence != 0.9 {
		t.Fatalf("confidence 必须取更大值，实际 %v", got.Confidence)
	}
}

// F-S015-14：整组重置必须与单条重置一样记录 updated_by。
func TestS015BulkResetStampsUpdatedBy(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ConfigParam{}, &model.ConfigParamAuditLog{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	oldActor := uint(5)
	if err := database.WithContext(ctx).Create(&model.ConfigParam{
		Group: "session", Key: "active_ttl", Name: "活跃 TTL", ValueType: "int",
		Value: "86400", DefaultValue: "172800", UpdatedBy: oldActor,
	}).Error; err != nil {
		t.Fatalf("seed config param: %v", err)
	}
	repo := NewConfigParamRepository(database)
	if err := repo.BulkResetGroup(ctx, "session", 77); err != nil {
		t.Fatalf("BulkResetGroup: %v", err)
	}
	var got model.ConfigParam
	if err := database.WithContext(ctx).Where("param_group = ? AND key = ?", "session", "active_ttl").First(&got).Error; err != nil {
		t.Fatalf("reload param: %v", err)
	}
	if got.Value != "172800" {
		t.Fatalf("Value=%q want 默认值", got.Value)
	}
	if got.UpdatedBy != 77 {
		t.Fatalf("整组重置后 updated_by=%d，必须指向本次 actor 77", got.UpdatedBy)
	}
	var logs []model.ConfigParamAuditLog
	if err := database.WithContext(ctx).Where("param_group = ? AND action = ?", "session", "bulk_reset").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].ActorID != 77 {
		t.Fatalf("bulk_reset 审计缺失或 actor 不对: %+v", logs)
	}
}

// F-S015-16：差评列表的会话 join 必须带租户谓词。
// 同一 session_id 若在两个租户各有一条会话，无租户谓词的 join 会把行数翻倍/串名。
func TestS015CSATNegativeJoinTenantScoped(t *testing.T) {
	database := testutil.NewTestDB(t, &model.CSATSurvey{}, &model.CustomerSession{})
	useS015GlobalDB(t, database)
	ctx1 := tenant.WithTenantID(context.Background(), 1)
	ctx2 := tenant.WithTenantID(context.Background(), 2)
	responded := time.Now().Add(-time.Minute)

	if err := database.WithContext(ctx1).Create(&model.CustomerSession{
		TenantID: 1, SessionID: "s015-shared", AgentName: "Agent-1", UserName: "User-1",
	}).Error; err != nil {
		t.Fatalf("seed tenant1 session: %v", err)
	}
	if err := database.WithContext(ctx2).Create(&model.CustomerSession{
		TenantID: 2, SessionID: "s015-shared", AgentName: "Agent-2", UserName: "User-2",
	}).Error; err != nil {
		t.Fatalf("seed tenant2 session: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := database.WithContext(ctx1).Create(&model.CSATSurvey{
			TenantID: 1, SessionID: fmt.Sprintf("s015-shared-%d", i), Score: 1,
			Status: model.CSATStatusResponded, RespondedAt: &responded,
		}).Error; err != nil {
			t.Fatalf("seed survey: %v", err)
		}
	}
	// 第一条调查单复用跨租户同名 session_id，直接检验 join 谓词。
	if err := database.WithContext(ctx1).Exec("UPDATE csat_surveys SET session_id = ? WHERE session_id = ?", "s015-shared", "s015-shared-0").Error; err != nil {
		t.Fatalf("rename survey session: %v", err)
	}

	rows, err := NewCSATSurveyRepository().ListNegative(ctx1, 2, 10)
	if err != nil {
		t.Fatalf("ListNegative: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("差评行数=%d want=2（无租户谓词的 join 会因跨租户同名 session_id 翻倍）", len(rows))
	}
	matched := 0
	for _, row := range rows {
		if row.AgentName == "Agent-2" || row.UserName == "User-2" {
			t.Fatalf("渲染了其它租户的坐席/客户名: %+v", row)
		}
		if row.SessionID == "s015-shared" {
			matched++
			if row.AgentName != "Agent-1" || row.UserName != "User-1" {
				t.Fatalf("同租户会话 join 未命中: %+v", row)
			}
		}
	}
	if matched != 1 {
		t.Fatalf("跨租户同名 session_id 命中 %d 次，期望 1 次", matched)
	}
	if rows[0].ID <= rows[1].ID {
		t.Fatalf("responded_at 并列时必须按 id DESC 兜底: %d -> %d", rows[0].ID, rows[1].ID)
	}
}

// F-S015-17：身份图 BFS 必须有层数上界，超界失败而不是把整张连通图拉进内存。
func TestS015ConsentBFSBounded(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ContactConsentIdentityLink{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	repo := NewContactConsentRepository(database)

	for i := 0; i < 2; i++ {
		if err := database.WithContext(ctx).Create(&model.ContactConsentIdentityLink{
			TenantID: 1, LeftOneID: fmt.Sprintf("short-n%d", i), RightOneID: fmt.Sprintf("short-n%d", i+1),
		}).Error; err != nil {
			t.Fatalf("seed short link: %v", err)
		}
	}
	ids, err := repo.LinkedOneIDs(ctx, "short-n0")
	if err != nil {
		t.Fatalf("短链遍历不得失败: %v", err)
	}
	if len(ids) != 3 {
		t.Fatalf("短链身份数=%d want=3 (%v)", len(ids), ids)
	}

	for i := 0; i < 8; i++ {
		if err := database.WithContext(ctx).Create(&model.ContactConsentIdentityLink{
			TenantID: 1, LeftOneID: fmt.Sprintf("long-n%d", i), RightOneID: fmt.Sprintf("long-n%d", i+1),
		}).Error; err != nil {
			t.Fatalf("seed long link %d: %v", i, err)
		}
	}
	if _, err := repo.LinkedOneIDs(ctx, "long-n0"); !errors.Is(err, errConsentLinkGraphTooLarge) {
		t.Fatalf("超深身份图必须返回有界错误（fail-closed），实际 %v", err)
	}
}

// F-S015-10（其余写入点）：删除/任务状态更新命中 0 行必须报不存在。
func TestS015DeleteAndJobStatusReportMissingRow(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Contact{}, &model.CustomerImportJob{}, &model.RecoveryQueue{})
	useS015GlobalDB(t, database)
	ctx := tenant.WithTenantID(context.Background(), 1)

	if err := NewContactRepository().Delete(ctx, 999999); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("contact Delete 未命中必须返回 ErrRecordNotFound，实际 %v", err)
	}
	if err := NewCustomerImportJobRepository().UpdateStatus(ctx, "no-such-job", "done", 0, 0, 0, 0, 0, ""); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("import job UpdateStatus 未命中必须返回 ErrRecordNotFound，实际 %v", err)
	}
	if err := NewRecoveryQueueRepositoryWithDB(database).Delete(ctx, 999999); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("recovery queue Delete 未命中必须返回 ErrRecordNotFound，实际 %v", err)
	}
}
