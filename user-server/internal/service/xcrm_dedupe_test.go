package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

func TestXCRM09CandidateIdentityFollowsSortedID(t *testing.T) {
	database := setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	customers := []model.Customer{
		{ID: "left", UnifiedID: "one-a", Name: "阿宁", Phone: "13800000000", Email: "one@example.test", SourceAccountID: "11", CreatedAt: time.Unix(100, 0)},
		{ID: "right", UnifiedID: "one-b", Name: "Mia", Phone: "13800000000", Email: "two@example.test", SourceAccountID: "22", CreatedAt: time.Unix(200, 0)},
		{ID: "hidden", UnifiedID: "one-c", Name: "不应出现", Phone: "13800000000", SourceAccountID: "33"},
	}
	if err := database.WithContext(ctx).Create(&customers).Error; err != nil {
		t.Fatal(err)
	}
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"11", "22"}}
	svc := NewCustomerDedupeService()
	pairs, err := svc.FindDuplicates(ctx, DedupeScanOptions{Scope: scope})
	if err != nil || len(pairs) != 1 || pairs[0].LeftID != "left" || pairs[0].LeftName != "阿宁" || pairs[0].RightName != "Mia" || pairs[0].Field != "phone" {
		t.Fatalf("编号、名称、命中标识必须来自同一候选对，实际=%+v 错误=%v", pairs, err)
	}
	if pairs[0].LeftAccountID != "11" || pairs[0].RightAccountID != "22" || !slices.Contains(pairs[0].Conflicts, "email") || pairs[0].Action != "review" {
		t.Fatalf("双方账号、冲突与人工复核标志错误=%+v", pairs)
	}
	pairs, err = svc.FindDuplicates(ctx, DedupeScanOptions{Scope: scope, SameAccountOnly: true})
	if err != nil || len(pairs) != 0 {
		t.Fatalf("同账号模式泄露跨账号候选=%+v 错误=%v", pairs, err)
	}
}

func TestXCRM09ResumeIncludesPairsAcrossFiveThousandCustomers(t *testing.T) {
	database := setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	customers := make([]model.Customer, 5001)
	for index := range customers {
		id := fmt.Sprintf("customer-%05d", index)
		customers[index] = model.Customer{ID: id, UnifiedID: id, Name: id, SourceAccountID: "11", CreatedAt: time.Unix(int64(index+100), 0)}
	}
	customers[0].Name = customers[5000].Name
	if err := database.WithContext(ctx).CreateInBatches(customers, 200).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCustomerDedupeService()
	opts := DedupeScanOptions{Scope: CustomerDataScope{UserID: 7, AllAccounts: true}, NameThreshold: 100}
	first, err := svc.Scan(ctx, opts)
	if err != nil || !first.HasMore || first.NextCursor == "" || first.Scanned != 5000 || first.VisibleTotal != 5001 || len(first.List) != 0 {
		t.Fatalf("首批须明确尚有 1 条未覆盖，实际=%+v 错误=%v", first, err)
	}
	opts.Cursor = first.NextCursor
	last, err := svc.Scan(ctx, opts)
	if err != nil || last.HasMore || last.Scanned != 5001 || len(last.List) != 1 || last.List[0].Action != "review" || last.List[0].LeftID != customers[0].ID || last.List[0].RightID != customers[5000].ID {
		t.Fatalf("续扫须找到第 1 和 5001 位客户，实际=%+v 错误=%v", last, err)
	}
}

func TestXCRM25EntityTypesArePreviewOnly(t *testing.T) {
	setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	first := createDedupeCustomer(t, "a", "相同客户", "11", "")
	second := createDedupeCustomer(t, "b", "相同客户", "11", "")
	hidden := createDedupeCustomer(t, "c", "越权", "33", "")
	contact := entityContactInfo(t, "13811110000", "")
	addContactForDedupe(ctx, t, "联系人", first.ID, contact)
	addSupplierForDedupe(ctx, t, "供应商", second.ID, contact)
	addProviderForDedupe(ctx, t, "服务商", first.ID, contact)
	addSupplierForDedupe(ctx, t, "越权供应商", hidden.ID, contact)
	svc := NewCustomerDedupeService()
	opts := DedupeScanOptions{Scope: CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"11"}}, EntityTypes: []string{"Company"}}
	if result, err := svc.Scan(ctx, opts); !errors.Is(err, ErrUnsupportedDedupeEntity) || result != nil {
		t.Fatalf("未知类型不能回落到客户候选，结果=%+v 错误=%v", result, err)
	}
	opts.EntityTypes = []string{"Contact", "Supplier", "ServiceProvider"}
	result, err := svc.Scan(ctx, opts)
	if err != nil || len(result.List) != 3 {
		t.Fatalf("仅应返回可见档案的三种跨角色组合，结果=%+v 错误=%v", result, err)
	}
	for _, pair := range result.List {
		if pair.CanMerge || pair.EntityType == pair.RightEntityType || pair.Field != "phone" || pair.Action != "review" || !slices.Contains(pair.Conflicts, "role") || pair.LeftAccountID != "11" || pair.RightAccountID != "11" {
			t.Fatalf("角色、依据、预览权限错误=%+v", pair)
		}
	}
}

func TestXCRM25ResumeInsideOneCustomerDetectsChangedProfiles(t *testing.T) {
	database := setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	parent := createDedupeCustomer(t, "profiles", "客户", "11", "")
	contacts := make([]model.Contact, 46)
	for i := range contacts {
		contacts[i] = model.Contact{CustomerID: parent.ID, Name: "张三", Role: "采购"}
	}
	if err := database.WithContext(ctx).Create(&contacts).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCustomerDedupeService()
	opts := DedupeScanOptions{Scope: CustomerDataScope{UserID: 7, AllAccounts: true}, EntityTypes: []string{DedupeEntityContact}}
	first, err := svc.Scan(ctx, opts)
	if err != nil || !first.HasMore || len(first.List) != 1000 || first.Scanned != 0 {
		t.Fatalf("候选上限时应保留档案内进度，错误=%v", err)
	}
	opts.Cursor = first.NextCursor
	last, err := svc.Scan(ctx, opts)
	if err != nil || last.HasMore || len(last.List) != 35 || last.Scanned != 1 {
		t.Fatalf("续扫应仅返回剩余组合，错误=%v", err)
	}
	pairs := make(map[[2]string]bool)
	for _, pair := range append(first.List, last.List...) {
		pairs[[2]string{pair.LeftID, pair.RightID}] = true
	}
	if len(pairs) != 1035 {
		t.Fatalf("续扫遗漏或重复候选，去重后共 %d 对", len(pairs))
	}
	if err := database.WithContext(ctx).Model(&contacts[0]).Update("name", "李四").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Scan(ctx, opts); !errors.Is(err, ErrDedupeScanChanged) {
		t.Fatalf("档案变化后不能复用半途游标，错误=%v", err)
	}
}

func TestXCRM10MergeRequiresWriteAndRollsBackSnapshotFailure(t *testing.T) {
	for _, fault := range []string{"viewer", "customer_merges", "customer_events"} {
		t.Run(fault, func(t *testing.T) {
			database := setupMultiEntityDedupeDB(t)
			ctx := tenant.WithTenantID(context.Background(), 1)
			primary, secondary := mergeSnapshotCustomers(t, ctx, "rollback", "13811111111", "")
			if err := database.WithContext(ctx).Model(secondary).Update("source_account_id", "acct-b").Error; err != nil {
				t.Fatal(err)
			}
			if err := database.WithContext(ctx).Create(&model.CustomerEvent{CustomerID: secondary.ID, EventType: model.EventTypeSignup}).Error; err != nil {
				t.Fatal(err)
			}
			scope := CustomerDataScope{UserID: 7, AllAccounts: true}
			failure := errors.New("模拟关联或快照写入失败")
			if fault == "viewer" {
				scope = CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acct-a", "acct-b"}, AccountRules: []CustomerAccountRule{{AccountID: "acct-a", Role: "writer"}, {AccountID: "acct-b", Role: "viewer"}}}
				failure = ErrCRMCustomerForbidden
			} else {
				callbacks := database.Callback().Update()
				operation := "gorm:update"
				if fault == "customer_merges" {
					callbacks = database.Callback().Create()
					operation = "gorm:create"
				}
				if err := callbacks.Before(operation).Register("xcrm:merge-failure", func(tx *gorm.DB) {
					if tx.Statement.Table == fault {
						tx.AddError(failure)
					}
				}); err != nil {
					t.Fatal(err)
				}
				defer callbacks.Remove("xcrm:merge-failure")
			}
			_, err := NewCustomerDedupeService().Merge(ctx, scope, primary.ID, secondary.ID, "伪造姓名", "", "")
			if !errors.Is(err, failure) {
				t.Fatalf("应拒绝未授权合并或返回注入的故障，实际=%v", err)
			}
			var savedPrimary, savedSecondary model.Customer
			if err := database.First(&savedPrimary, "id = ?", primary.ID).Error; err != nil || savedPrimary.Email != "" {
				t.Fatalf("主档不应被修改，邮箱=%q 错误=%v", savedPrimary.Email, err)
			}
			if err := database.First(&savedSecondary, "id = ?", secondary.ID).Error; err != nil || savedSecondary.MergedIntoID != "" {
				t.Fatalf("次档应可正常查询且未合并，错误=%v", err)
			}
			var event model.CustomerEvent
			if err := database.First(&event).Error; err != nil || event.CustomerID != secondary.ID {
				t.Fatalf("事件必须保留次档归属，事件=%+v 错误=%v", event, err)
			}
			for _, row := range []any{&model.CustomerMerge{}, &model.ContactConsentIdentityLink{}} {
				var count int64
				if err := database.Model(row).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("失败后残留 %T 数量=%d 错误=%v", row, count, err)
				}
			}
		})
	}
}
