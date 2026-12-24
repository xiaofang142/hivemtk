package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestXCRM19AccountAloneCannotIdentifyBuyer(t *testing.T) {
	sessions := []*model.CustomerSession{{AccountID: "store", GroupCode: "telegram", UserID: "77", OneID: "person"}}
	orders := map[string][]*model.Order{"store": {
		{ID: "other", AccountID: "store", TgID: 88, Price: "900"},
		{ID: "missing", AccountID: "store", Price: "100"},
		{ID: "mine", AccountID: "store", TgID: 77, Price: "30"},
	}}
	result := (&Customer360Service{}).buildOrderInfoFromMap(sessions, orders)
	if result.TotalOrders != 1 || result.TotalAmount != 30 || result.LastOrderID != "mine" {
		t.Fatalf("同店不同买家或缺买家标识的订单混入汇总：%+v", result)
	}
}

func TestXCRM19RejectNameOnlyLookup(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ExternalOrder{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	if err := database.Create(&model.ExternalOrder{OrderID: "not-mine", GroupCode: "tiktok", UserName: "Alex"}).Error; err != nil {
		t.Fatal(err)
	}
	orders, err := repository.NewExternalOrderRepository().GetByCustomer(ctx, "", "Alex")
	if err != nil || len(orders) != 0 {
		t.Fatalf("只有姓名不能返回其他买家的订单：%v %v", orders, err)
	}
}

func TestXCRM18RepeatedConversionKeepsOneOpportunity(t *testing.T) {
	converter, _, clues, database := newConvertServiceWithDB(t, []string{"sales"})
	ctx := tenant.WithTenantID(context.Background(), 1)
	clue := &model.Clue{CustomerID: "buyer", OneID: "identity", SourceAccountID: "shop"}
	if err := clues.Create(ctx, clue); err != nil {
		t.Fatal(err)
	}
	input := convInput()
	input.ClueID, input.CustomerID, input.OneID = clue.ID, clue.CustomerID, clue.OneID
	first, err := converter.ConvertFromClue(ctx, input)
	if err != nil || !first.Created || first.Opportunity == nil {
		t.Fatalf("首次转化失败：%+v %v", first, err)
	}
	second, err := converter.ConvertFromClue(ctx, input)
	if err != nil || second.Created || second.Opportunity == nil || first.Opportunity.ID != second.Opportunity.ID {
		t.Fatalf("重复转化未返回相同商机：%+v %v", second, err)
	}
	var count int64
	if err := database.Model(&model.Opportunity{}).Where("tenant_id = ? AND clue_id = ?", 1, clue.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("线索应只转化为一条商机：%d %v", count, err)
	}
}

func TestXCRM18OpportunityAssociations(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Clue{}, &model.Opportunity{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	buyer := model.Customer{ID: "buyer", UnifiedID: "identity", SourceAccountID: "shop", SourceChannel: "tiktok"}
	other := model.Customer{ID: "other", UnifiedID: "other-identity", SourceAccountID: "private", SourceChannel: "tiktok"}
	clue := model.Clue{CustomerID: buyer.ID, OneID: buyer.UnifiedID, SourceAccountID: buyer.SourceAccountID, SourceChannel: buyer.SourceChannel}
	for _, row := range []any{&buyer, &other, &clue} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, opportunity := range []model.Opportunity{
		{ID: "direct", CustomerID: buyer.ID}, {ID: "clue", ClueID: clue.ID}, {ID: "one", OneID: buyer.UnifiedID},
		{ID: "conflict", CustomerID: buyer.ID, OneID: other.UnifiedID}, {ID: "missing", CustomerID: buyer.ID, ClueID: "gone"},
		{ID: "unknown", OneID: "unmatched"}, {ID: "empty"}, {ID: "private", CustomerID: other.ID},
		{ID: "cross-tenant", TenantID: 2, CustomerID: buyer.ID},
	} {
		opportunity.Code = opportunity.ID
		if err := database.Create(&opportunity).Error; err != nil {
			t.Fatal(err)
		}
	}
	admin := CustomerDataScope{AllAccounts: true, UserID: 1}
	page, err := CustomerOpportunities(ctx, admin, buyer.ID, false, 1, 50)
	if err != nil || page.Total != 3 || len(page.List) != 3 || len(page.Pending) != 2 {
		t.Fatalf("三条唯一关联，两条待核：%+v %v", page, err)
	}
	for _, row := range page.List {
		if row.CustomerID != buyer.ID || row.SourceAccountID != "shop" || row.MatchBasis == "" || (row.ID == "clue" && row.ClueID != clue.ID) {
			t.Fatalf("商机缺少回查依据：%+v", row)
		}
	}
	for _, row := range page.Pending {
		if row.Reason == "" || row.CustomerID != "" || (row.ID != "conflict" && row.ID != "missing") {
			t.Fatalf("冲突和断链不得展示为已确认：%+v", row)
		}
	}
	unmatched, err := CustomerOpportunities(ctx, admin, "", true, 1, 50)
	if err != nil || unmatched.Total != 0 || len(unmatched.Pending) != 2 {
		t.Fatalf("无匹配记录应单独待核：%+v %v", unmatched, err)
	}
	restricted := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"shop"}}
	visible, err := CustomerOpportunities(ctx, restricted, buyer.ID, false, 1, 50)
	if err != nil || visible.Total != 3 || visible.PendingCount != 1 || visible.Pending[0].ID != "missing" || visible.Pending[0].Reason != "missing_clue" {
		t.Fatalf("受限员工只能看到本账号的商机和断链原因：%+v %v", visible, err)
	}
	if _, err := CustomerOpportunities(ctx, restricted, "", true, 1, 50); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("受限员工不应能查看无归属记录：%v", err)
	}
	if _, err := CustomerOpportunities(ctx, restricted, other.ID, false, 1, 50); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("不应读取其他账号：%v", err)
	}
}

func TestXCRM19ScopedOrdersPage(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.CustomerChannel{}, &model.CustomerSession{}, &model.ExternalOrder{}, &model.Order{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	buyer := model.Customer{ID: "buyer", UnifiedID: "one", SourceChannel: "tiktok", SourceAccountID: "shop-a", Name: "Alex"}
	for _, row := range []any{
		&buyer,
		&model.CustomerChannel{OneID: buyer.UnifiedID, GroupCode: "tiktok", AccountID: "shop-a", ChannelUserID: "user-1"},
		&model.CustomerChannel{OneID: "other", GroupCode: "tiktok", AccountID: "shop-a", ChannelUserID: "user-2"},
		&model.CustomerChannel{OneID: "another", GroupCode: "tiktok", AccountID: "shop-b", ChannelUserID: "user-1"},
	} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 55; i++ {
		order := model.ExternalOrder{OrderID: fmt.Sprintf("order-%02d", i), GroupCode: "tiktok", SourceAccountID: "shop-a", UserID: "user-1", UserName: "Alex", TotalAmount: 100}
		switch i {
		case 51:
			order.UserID = ""
		case 52:
			order.UserID = "user-2"
		case 53:
			order.SourceAccountID = "shop-b"
		case 54:
			order.TenantID = 2
		}
		if err := database.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
	}
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"shop-a"}}
	first, err := CustomerOrders(ctx, scope, buyer.ID, 1, 50)
	if err != nil || first.Total != 51 || len(first.List) != 50 || first.PendingCount != 1 {
		t.Fatalf("订单范围或待核计数不符：%+v %v", first, err)
	}
	second, err := CustomerOrders(ctx, scope, buyer.ID, 2, 50)
	if err != nil || len(second.List) != 1 || second.Total != 51 {
		t.Fatalf("第 51 条未能继续查：%+v %v", second, err)
	}
	seen := make(map[string]bool)
	for _, order := range append(first.List, second.List...) {
		if order.SourceAccountID != "shop-a" || order.MatchBasis == "" || seen[order.OrderID] || order.OrderID > "order-50" {
			t.Fatalf("跨店、跨租户、同名或重复订单：%+v", order)
		}
		seen[order.OrderID] = true
	}
	scope.AccountIDs = nil
	if _, err := CustomerOrders(ctx, scope, buyer.ID, 1, 50); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("撤权后旧链接应拒绝：%v", err)
	}
}

func TestXCRM18MergedCommerceRetainsSourceAccount(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Clue{}, &model.Opportunity{}, &model.CustomerChannel{}, &model.ExternalOrder{}, &model.Order{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	primary := model.Customer{TenantID: 1, ID: "a", UnifiedID: "identity-a", SourceAccountID: "shop-a", SourceChannel: "tiktok"}
	secondary := model.Customer{TenantID: 1, ID: "b", UnifiedID: "identity-b", SourceAccountID: "shop-b", SourceChannel: "tiktok"}
	if err := repository.SaveCRMOrigins(ctx, &primary, &secondary); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&primary).Error; err != nil {
		t.Fatal(err)
	}
	clue := model.Clue{CustomerID: primary.ID, OneID: primary.UnifiedID, SourceAccountID: secondary.SourceAccountID, SourceChannel: secondary.SourceChannel}
	if err := database.Create(&clue).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.Opportunity{ID: "from-clue", Code: "from-clue", ClueID: clue.ID}).Error; err != nil {
		t.Fatal(err)
	}
	for _, origin := range []model.Customer{primary, secondary} {
		for _, row := range []any{
			&model.Opportunity{ID: origin.ID, Code: origin.ID, CustomerID: origin.ID, OneID: origin.UnifiedID},
			&model.Opportunity{ID: "moved-" + origin.ID, Code: "moved-" + origin.ID, CustomerID: primary.ID, OneID: origin.UnifiedID},
			&model.CustomerChannel{GroupCode: "tiktok", AccountID: origin.SourceAccountID, ChannelUserID: origin.ID, OneID: primary.UnifiedID},
			&model.ExternalOrder{OrderID: origin.ID, GroupCode: "tiktok", SourceAccountID: origin.SourceAccountID, UserID: origin.ID},
		} {
			if err := database.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, origin := range []model.Customer{primary, secondary} {
		scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{origin.SourceAccountID}}
		opportunities, err := CustomerOpportunities(ctx, scope, primary.ID, false, 1, 50)
		want := 2
		if origin.ID == secondary.ID {
			want++
		}
		if err != nil || opportunities.Total != want || opportunities.PendingCount != 0 {
			t.Fatalf("合并商机没有按来源可见：%+v %v", opportunities, err)
		}
		for _, item := range opportunities.List {
			if item.SourceAccountID != origin.SourceAccountID || item.CustomerID != primary.ID {
				t.Fatalf("商机来源账号串档：%+v", item)
			}
		}
		orders, err := CustomerOrders(ctx, scope, primary.ID, 1, 50)
		if err != nil || orders.Total != 1 || orders.List[0].OrderID != origin.ID || orders.PendingCount != 0 {
			t.Fatalf("迁移后的绑定应回到原账号：%+v %v", orders, err)
		}
	}
}

func TestXCRM19WebhookBuyerCannotMoveShops(t *testing.T) {
	service := setupIntegrationService(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	if _, err := service.UpsertOrderFromWebhook(ctx, "tiktok", "store-order", "paid", map[string]any{"source_account_id": "one", "user_id": "buyer"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpsertOrderFromWebhook(ctx, "tiktok", "store-order", "shipped", map[string]any{"source_account_id": "two", "user_id": "buyer"}); err == nil {
		t.Fatal("不同来源账号不能覆盖原订单")
	}
	if _, err := service.UpsertOrderFromWebhook(ctx, "tiktok", "store-order", "shipped", map[string]any{"account_id": "one", "user_id": "another"}); err == nil {
		t.Fatal("同店其他买家不能覆盖原订单")
	}
	if _, err := service.UpsertOrderFromWebhook(ctx, "tiktok", "store-order", "completed", nil); err != nil {
		t.Fatal(err)
	}
	order, err := service.orderRepo.GetByOrderID(ctx, "tiktok", "store-order")
	if err != nil || order == nil || order.SourceAccountID != "one" || order.UserID != "buyer" || order.Status != "completed" {
		t.Fatalf("状态更新后应保留原买家绑定：%+v %v", order, err)
	}
	stale := *order
	stale.SourceAccountID, stale.UserID = "", ""
	if err := service.orderRepo.Update(ctx, &stale); err == nil {
		t.Fatal("较早读到的无绑定快照不能清除已经确认的买家")
	}
	stored, err := service.orderRepo.GetByOrderID(ctx, "tiktok", "store-order")
	if err != nil || stored == nil || stored.SourceAccountID != "one" || stored.UserID != "buyer" || stored.Status != "completed" {
		t.Fatalf("旧请求被拒后原绑定必须保留：%+v %v", stored, err)
	}
}

func TestXCRM18SourceEvidenceDisambiguatesSharedCustomerID(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Clue{}, &model.Opportunity{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	buyer := model.Customer{TenantID: 1, ID: "buyer", UnifiedID: "shared", SourceAccountID: "shop-a", SourceChannel: "tiktok"}
	second := buyer
	second.SourceAccountID = "shop-b"
	origins, err := json.Marshal([]model.Customer{buyer, second})
	if err != nil {
		t.Fatal(err)
	}
	buyer.CRMOrigins = string(origins)
	clue := model.Clue{CustomerID: buyer.ID, OneID: buyer.UnifiedID, SourceAccountID: buyer.SourceAccountID, SourceChannel: buyer.SourceChannel}
	for _, row := range []any{&buyer, &clue} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []model.Opportunity{
		{ID: "ambiguous", Code: "ambiguous", CustomerID: buyer.ID},
		{ID: "from-a", Code: "from-a", ClueID: clue.ID, OneID: buyer.UnifiedID},
	} {
		if err := database.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	page, err := CustomerOpportunities(ctx, CustomerDataScope{UserID: 1, AllAccounts: true}, buyer.ID, false, 1, 50)
	if err != nil || page.Total != 1 || page.List[0].ID != "from-a" || page.List[0].SourceAccountID != "shop-a" || page.PendingCount != 1 || page.Pending[0].ID != "ambiguous" || page.Pending[0].Reason != "source_conflict" {
		t.Fatalf("同主档多账号时应按线索来源区分，缺来源的不能猜：%+v %v", page, err)
	}
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"shop-b"}}
	page, err = CustomerOpportunities(ctx, scope, buyer.ID, false, 1, 50)
	if err != nil || page.Total != 0 || page.PendingCount != 0 {
		t.Fatalf("账号 B 不应看到 A 或无归属商机：%+v %v", page, err)
	}
}

func TestXCRM19VerifiedSessionOrdersAndEmptyState(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.CustomerChannel{}, &model.CustomerSession{}, &model.ExternalOrder{}, &model.Order{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	buyer := model.Customer{ID: "buyer", UnifiedID: "one", SourceChannel: "telegram", SourceAccountID: "shop"}
	session := model.CustomerSession{SessionID: "session", AccountID: "shop", GroupCode: "telegram", UserID: "77", OneID: buyer.UnifiedID}
	for _, row := range []any{&buyer, &session} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"shop"}}
	empty, err := CustomerOrders(ctx, scope, buyer.ID, 1, 50)
	if err != nil || empty.Total != 0 || empty.PendingCount != 0 || empty.Reason != "" {
		t.Errorf("买家已明确且没有订单时应返回空状态：%+v %v", empty, err)
	}
	mine := model.Order{AccountID: "shop", TgID: 77, Price: "10.50"}
	for _, row := range []any{&mine, &model.Order{AccountID: "shop", TgID: 88}, &model.Order{AccountID: "other", TgID: 77}, &model.Order{TenantID: 2, AccountID: "shop", TgID: 77}} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	page, err := CustomerOrders(ctx, scope, buyer.ID, 1, 50)
	if err != nil || page.Total != 1 || page.List[0].OrderID != mine.ID || page.List[0].MatchBasis != "telegram_user" || page.List[0].SourceAccountID != "shop" {
		t.Errorf("会话绑定的订单应可回查：%+v %v", page, err)
	}
	orders := repository.NewOrderRepositoryWithDB(database)
	view := &Customer360Service{orderRepo: orders}
	summary, err := view.assembleOrderInfo(ctx, []*model.CustomerSession{&session})
	if err != nil || summary.TotalOrders != 1 || summary.TotalAmount != 10.50 || summary.LastOrderID != mine.ID {
		t.Fatalf("360 汇总与订单页不一致：%+v %v", summary, err)
	}
	if count := orders.CountByUnifiedID(ctx, buyer.UnifiedID); count != 1 {
		t.Errorf("同一买家汇总应只含本人订单，得到 %d", count)
	}
	if err := database.Create(&model.CustomerSession{SessionID: "ambiguous", AccountID: "shop", GroupCode: "telegram", UserID: "77", OneID: "other"}).Error; err != nil {
		t.Fatal(err)
	}
	page, err = CustomerOrders(ctx, scope, buyer.ID, 1, 50)
	if err != nil || page.Total != 0 || page.Reason != "unverified_buyer" || orders.CountByUnifiedID(ctx, buyer.UnifiedID) != 0 {
		t.Fatalf("一个平台买家对应不同客户时必须待核：%+v %v", page, err)
	}
	summary, err = view.assembleOrderInfo(ctx, []*model.CustomerSession{&session})
	if err != nil || summary.TotalOrders != 0 || summary.TotalAmount != 0 {
		t.Fatalf("360 汇总不能计入有冲突的买家：%+v %v", summary, err)
	}
}

func TestXCRM18CommerceRequiresExplicitTenant(t *testing.T) {
	testutil.NewTestDB(t, &model.Customer{}, &model.Opportunity{})
	for _, ctx := range []context.Context{context.Background(), tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 1))} {
		scope := CustomerDataScope{UserID: 1, AllAccounts: true}
		if _, err := CustomerOpportunities(ctx, scope, "", true, 1, 50); !errors.Is(err, errCustomer360TenantRequired) {
			t.Errorf("未绑定租户不能查询未关联商机：%v", err)
		}
		if _, err := CustomerOrders(ctx, scope, "buyer", 1, 50); !errors.Is(err, errCustomer360TenantRequired) {
			t.Errorf("未绑定租户不能查询客户订单：%v", err)
		}
	}
}
