package repository

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

// F-S015-01：五种实体类型都必须可检索。company 走 customer_company_relations，
// 早期投影 `companies.customer_id`（列不存在）让 entity_types=company 恒报 42703。
func TestS015CRMCrossSearchAllEntityTypes(t *testing.T) {
	database, ctx := setupCRMCrossSearchTestDB(t)
	seedCrossCustomer(t, database, ctx, "c-in", "客户甲", "acc-a", "教育")
	seedCrossContact(t, database, ctx, "联系人甲", "c-in")

	company := &model.Company{TenantID: 1, Name: "公司甲", Industry: "教育", Source: "import", SourceRef: "co-ref"}
	if err := database.WithContext(ctx).Create(company).Error; err != nil {
		t.Fatalf("seed company: %v", err)
	}
	if err := database.WithContext(ctx).Create(&model.CustomerCompanyRelation{
		TenantID: 1, CustomerID: "c-in", CompanyID: company.ID,
		RelationType: "primary", IsPrimary: true, Source: "import",
	}).Error; err != nil {
		t.Fatalf("seed company relation: %v", err)
	}
	if err := database.WithContext(ctx).Create(&model.Supplier{TenantID: 1, Name: "供应商甲", CustomerID: "c-in"}).Error; err != nil {
		t.Fatalf("seed supplier: %v", err)
	}
	if err := database.WithContext(ctx).Create(&model.ServiceProvider{TenantID: 1, Name: "服务商甲", CustomerID: "c-in"}).Error; err != nil {
		t.Fatalf("seed service provider: %v", err)
	}

	wantCompanyID := strconv.FormatInt(company.ID, 10)

	repo := NewCRMCrossSearchRepository()
	filter := func(entityType string) CRMCrossSearchFilter {
		return CRMCrossSearchFilter{
			EntityType: entityType,
			CustomerScopeFilter: CustomerScopeFilter{
				RestrictedAccounts: true, SourceAccountIDs: []string{"acc-a"},
			},
		}
	}

	for _, et := range []string{"customer", "contact", "supplier", "service_provider", "company"} {
		t.Run(et, func(t *testing.T) {
			items, total, err := repo.ListScoped(ctx, filter(et))
			if err != nil {
				t.Fatalf("ListScoped(%s) 必须成功（companies 没有 customer_id 列，投影不能直接取它）: %v", et, err)
			}
			if total != 1 || len(items) != 1 {
				t.Fatalf("ListScoped(%s) total=%d items=%+v，期望恰好 1 条", et, total, items)
			}
			item := items[0]
			if item.ID == "" || item.Name == "" {
				t.Fatalf("ListScoped(%s) 行缺少 id/name: %+v", et, item)
			}
			if et == "company" && item.ID != wantCompanyID {
				t.Fatalf("company id=%q want=%q", item.ID, wantCompanyID)
			}
			// customer 是自关联（没有 customer_id 字段）；其余类型的代表客户必须回填。
			if et != "customer" && item.CustomerID != "c-in" {
				t.Fatalf("ListScoped(%s) 代表客户回查错误: %+v", et, item)
			}
			// 来源账号与行业都从「代表客户」回查：company 也必须带出，不能靠逐行 N+1。
			if item.Industry != "教育" || item.SourceAccountID != "acc-a" {
				t.Fatalf("ListScoped(%s) 行业/来源账号回查错误: %+v", et, item)
			}
		})
	}

	// company 的全量聚合走的是另一条 join，必须与 ListScoped 同口径可用。
	counts, err := repo.CountIndustryAccount(ctx, filter("company"))
	if err != nil {
		t.Fatalf("CountIndustryAccount(company): %v", err)
	}
	if len(counts) != 1 || counts[0].Industry != "教育" || counts[0].SourceAccountID != "acc-a" || counts[0].Count != 1 {
		t.Fatalf("CountIndustryAccount(company) 错误: %+v", counts)
	}
}

// F-S015-01：DB 原始错误（含表名/列名/SQLSTATE）不能透给客户端。
// CRM360Service 会把 err.Error() 原样写进 PerType[i].Error 返回前端。
func TestS015CRMCrossSearchRawDBErrorIsOpaque(t *testing.T) {
	cause := errors.New(`ERROR: column companies.customer_id does not exist (SQLSTATE 42703)`)
	err := crossSearchQueryErr(cause)
	if err == nil {
		t.Fatal("crossSearchQueryErr(nil) 之外必须返回错误")
	}
	msg := err.Error()
	for _, leak := range []string{"42703", "companies", "customer_id", "SQLSTATE"} {
		if strings.Contains(msg, leak) {
			t.Fatalf("对外错误泄漏了数据库细节 %q: %s", leak, msg)
		}
	}
	if msg != errCrossSearchQueryFailed.Error() {
		t.Fatalf("对外错误必须是固定文案，实际 %q", msg)
	}
	if !errors.Is(err, cause) {
		t.Fatal("包装后必须仍可用 errors.Is 取回底层错误（日志/诊断依赖）")
	}
	if crossSearchQueryErr(nil) != nil {
		t.Fatal("nil 错误不能被包装成非 nil")
	}
}
