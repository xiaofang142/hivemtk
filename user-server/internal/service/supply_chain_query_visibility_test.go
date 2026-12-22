package service

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func supplyChainQuerySurfaces() []string {
	return []string{
		SupplyChainQuerySurfaceSearch,
		SupplyChainQuerySurfaceCustomer360,
		SupplyChainQuerySurfaceChat,
		SupplyChainQuerySurfaceAssistant,
	}
}

func supplyChainQueryBaseInput(surface string) SupplyChainQueryInput {
	return SupplyChainQueryInput{
		Surface: surface,
		Viewer: SupplyChainQueryViewerScope{
			TenantID:   71,
			UserID:     1001,
			AccountIDs: []string{"account-a", "account-b", "account-c"},
		},
		Proofs: SupplyChainQueryPermissionProofs{
			Tenant: SupplyChainQueryTenantPermissionProof{TenantID: 71, Current: true},
			Accounts: []SupplyChainQueryAccountPermissionProof{
				{TenantID: 71, ViewerUserID: 1001, AccountID: "account-a", Current: true, Allowed: true},
				{TenantID: 71, ViewerUserID: 1001, AccountID: "account-b", Current: true, Allowed: true},
				{TenantID: 71, ViewerUserID: 1001, AccountID: "account-c", Current: true, Allowed: true},
			},
			Customers: []SupplyChainQueryCustomerPermissionProof{
				{TenantID: 71, ViewerUserID: 1001, CustomerID: "customer-jia", Current: true, Allowed: true},
				{TenantID: 71, ViewerUserID: 1001, CustomerID: "customer-yi", Current: true, Allowed: true},
				{TenantID: 71, ViewerUserID: 1001, CustomerID: "customer-bing", Current: true, Allowed: true},
			},
			Sources: []SupplyChainQuerySourcePermissionProof{
				supplyChainQuerySourceProof("account-a", "session-buyer-1", "message-buyer-1-1", "author-buyer-1", true),
				supplyChainQuerySourceProof("account-b", "session-buyer-1", "message-buyer-1-2", "author-buyer-1", true),
				supplyChainQuerySourceProof("account-b", "session-buyer-2", "message-buyer-2-1", "author-buyer-2", true),
				supplyChainQuerySourceProof("account-c", "session-buyer-3", "message-buyer-3-1", "author-buyer-3", true),
				supplyChainQuerySourceProof("account-b", "session-seller-1", "message-seller-1-1", "author-seller-1", true),
			},
		},
		Items: []SupplyChainQueryItem{
			{
				TenantID: 71, ItemID: "item-buyer-1", CustomerID: "customer-jia", CustomerName: "买方甲",
				Role: SupplyChainQueryRoleBuyer, SourceAccountID: "account-a", Title: "抖音投流", Specification: "上海美业", Price: "预算8000", Location: "上海",
				PriceMin: "6000", PriceMax: "8000", Currency: "CNY", Unit: "项目",
				ValidFrom: supplyChainQueryTime("2026-01-01"), ValidUntil: supplyChainQueryTime("2026-12-31"),
				Evidence: []SupplyChainQueryEvidence{
					supplyChainQueryEvidence("account-a", "session-buyer-1", "message-buyer-1-1", "author-buyer-1", "需要上海投流"),
					supplyChainQueryEvidence("account-b", "session-buyer-1", "message-buyer-1-2", "author-buyer-1", "买方预算八千原话"),
				},
			},
			{
				TenantID: 71, ItemID: "item-buyer-2", CustomerID: "customer-jia", CustomerName: "买方甲",
				Role: SupplyChainQueryRoleBuyer, SourceAccountID: "account-b", Title: "剪辑服务", Price: "预算2800",
				Evidence: []SupplyChainQueryEvidence{
					supplyChainQueryEvidence("account-b", "session-buyer-2", "message-buyer-2-1", "author-buyer-2", "需要短视频剪辑"),
				},
			},
			{
				TenantID: 71, ItemID: "item-buyer-3", CustomerID: "customer-bing", CustomerName: "买方丙",
				Role: SupplyChainQueryRoleBuyer, SourceAccountID: "account-c", Title: "英语家教", Price: "预算300每小时",
				Evidence: []SupplyChainQueryEvidence{
					supplyChainQueryEvidence("account-c", "session-buyer-3", "message-buyer-3-1", "author-buyer-3", "找线上英语家教"),
				},
			},
			{
				TenantID: 71, ItemID: "item-seller-1", CustomerID: "customer-yi", CustomerName: "卖方乙",
				Role: SupplyChainQueryRoleSeller, SourceAccountID: "account-b", Title: "投流报价", Specification: "上海美业", Price: "报价7000", Location: "上海",
				PriceMin: "7000", PriceMax: "7000", Currency: "CNY", Unit: "项目",
				ValidFrom: supplyChainQueryTime("2026-01-01"), ValidUntil: supplyChainQueryTime("2026-12-31"),
				Evidence: []SupplyChainQueryEvidence{
					supplyChainQueryEvidence("account-b", "session-seller-1", "message-seller-1-1", "author-seller-1", "卖方报价原话"),
				},
			},
			{
				TenantID: 71, ItemID: "item-buyer-hidden", CustomerID: "customer-ding", CustomerName: "隐藏买方丁",
				Role: SupplyChainQueryRoleBuyer, SourceAccountID: "account-d", Title: "隐藏需求", Price: "隐藏预算",
				Evidence: []SupplyChainQueryEvidence{
					supplyChainQueryEvidence("account-d", "session-buyer-hidden", "message-buyer-hidden-1", "author-buyer-hidden", "隐藏买方原话"),
				},
			},
			{
				TenantID: 71, ItemID: "item-seller-hidden", CustomerID: "customer-wu", CustomerName: "隐藏卖方戊",
				Role: SupplyChainQueryRoleSeller, SourceAccountID: "account-e", Title: "隐藏资源", Specification: "隐藏规格", Price: "隐藏报价",
				Evidence: []SupplyChainQueryEvidence{
					supplyChainQueryEvidence("account-e", "session-seller-hidden", "message-seller-hidden-1", "author-seller-hidden", "隐藏卖方原话"),
				},
			},
		},
		Pairs: []SupplyChainQueryPair{
			{TenantID: 71, PairID: "pair-visible", BuyerItemID: "item-buyer-1", SellerItemID: "item-seller-1"},
			{TenantID: 71, PairID: "pair-hidden-counterpart", BuyerItemID: "item-buyer-1", SellerItemID: "item-seller-hidden"},
			{TenantID: 71, PairID: "pair-hidden-buyer", BuyerItemID: "item-buyer-hidden", SellerItemID: "item-seller-1"},
		},
		Pagination: SupplyChainQueryPagination{
			BuyerPage:      1,
			BuyerPageSize:  10,
			SellerPage:     1,
			SellerPageSize: 10,
		},
	}
}

func supplyChainQuerySourceProof(accountID, sessionID, messageID, authorID string, allowed bool) SupplyChainQuerySourcePermissionProof {
	return SupplyChainQuerySourcePermissionProof{
		TenantID: 71, ViewerUserID: 1001, AccountID: accountID,
		SessionID: sessionID, MessageID: messageID, AuthorID: authorID,
		Current: true, Allowed: allowed,
	}
}

func supplyChainQueryEvidence(accountID, sessionID, messageID, authorID, excerpt string) SupplyChainQueryEvidence {
	return SupplyChainQueryEvidence{
		TenantID: 71, SourceAccountID: accountID,
		SessionID: sessionID, MessageID: messageID, AuthorID: authorID, Excerpt: excerpt,
	}
}

func supplyChainQueryTime(value string) *time.Time {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return &parsed
}

func supplyChainQueryFindProjectedItem(t *testing.T, items []SupplyChainQueryProjectedItem, itemID string) SupplyChainQueryProjectedItem {
	t.Helper()
	for _, item := range items {
		if item.ItemID == itemID {
			return item
		}
	}
	t.Fatalf("未找到条目 %s，现有条目 %#v", itemID, items)
	return SupplyChainQueryProjectedItem{}
}

func supplyChainQueryAssertNoText(t *testing.T, projection *SupplyChainQueryProjection, fragments ...string) {
	t.Helper()
	rendered := fmt.Sprintf("%#v", *projection)
	for _, fragment := range fragments {
		if strings.Contains(rendered, fragment) {
			t.Fatalf("投影不得包含隐藏内容 %q，得到 %s", fragment, rendered)
		}
	}
}

func TestProjectSupplyChainQueryProjectsVisibleItemsEvidenceAndMatchesAcrossSurfaces(t *testing.T) {
	for _, surface := range supplyChainQuerySurfaces() {
		t.Run(surface, func(t *testing.T) {
			projection, err := ProjectSupplyChainQuery(supplyChainQueryBaseInput(surface))
			if err != nil {
				t.Fatalf("有效权限投影不应失败，得到 %v", err)
			}
			if projection.Status != SupplyChainQueryStatusMatched || projection.TaskStatus != SupplyChainQueryTaskStatusNone {
				t.Fatalf("存在可见条目时应为已匹配且无后台任务，得到 %#v", projection)
			}
			if projection.Buyer.TotalItems != 3 || projection.Buyer.TotalCustomers != 2 || len(projection.Buyer.Items) != 3 {
				t.Fatalf("买方列表应仅统计可见条目和去重客户，得到 %#v", projection.Buyer)
			}
			if projection.Seller.TotalItems != 1 || projection.Seller.TotalCustomers != 1 || len(projection.Seller.Items) != 1 {
				t.Fatalf("卖方列表应仅统计可见条目和去重客户，得到 %#v", projection.Seller)
			}
			for _, item := range projection.Buyer.Items {
				if item.Role != SupplyChainQueryRoleBuyer {
					t.Fatalf("买方列表不得混入非买方条目，得到 %#v", item)
				}
			}
			for _, item := range projection.Seller.Items {
				if item.Role != SupplyChainQueryRoleSeller {
					t.Fatalf("卖方列表不得混入非卖方条目，得到 %#v", item)
				}
			}
			buyer := supplyChainQueryFindProjectedItem(t, projection.Buyer.Items, "item-buyer-1")
			if len(buyer.Evidence) != 2 || buyer.Evidence[0].Excerpt != "需要上海投流" || buyer.Evidence[1].Excerpt != "买方预算八千原话" {
				t.Fatalf("有权条目的全部来源证据应返回，得到 %#v", buyer.Evidence)
			}
			if len(buyer.Matches) != 1 || buyer.VisibleMatchCount != 1 || buyer.Matches[0].PairID != "pair-visible" ||
				buyer.Matches[0].Counterpart.ItemID != "item-seller-1" || buyer.Matches[0].Counterpart.CustomerName != "卖方乙" ||
				len(buyer.Matches[0].Counterpart.Evidence) != 1 || buyer.Matches[0].Counterpart.Evidence[0].Excerpt != "卖方报价原话" {
				t.Fatalf("双方可见时买方应看到完整匹配和对侧证据，得到 %#v", buyer.Matches)
			}
			seller := supplyChainQueryFindProjectedItem(t, projection.Seller.Items, "item-seller-1")
			if len(seller.Matches) != 1 || seller.VisibleMatchCount != 1 || seller.Matches[0].PairID != "pair-visible" ||
				seller.Matches[0].Counterpart.ItemID != "item-buyer-1" {
				t.Fatalf("双方可见时卖方应看到完整匹配，得到 %#v", seller.Matches)
			}
			supplyChainQueryAssertNoText(t, projection,
				"item-buyer-hidden", "隐藏买方丁", "customer-ding", "隐藏需求", "隐藏预算", "隐藏买方原话",
				"item-seller-hidden", "隐藏卖方戊", "customer-wu", "隐藏资源", "隐藏规格", "隐藏报价", "隐藏卖方原话",
				"pair-hidden-counterpart", "pair-hidden-buyer")
		})
	}
}

func supplyChainQuerySingleSidedInput(includePair bool) SupplyChainQueryInput {
	input := SupplyChainQueryInput{
		Surface: SupplyChainQuerySurfaceSearch,
		Viewer: SupplyChainQueryViewerScope{
			TenantID:   71,
			UserID:     1001,
			AccountIDs: []string{"account-a"},
		},
		Proofs: SupplyChainQueryPermissionProofs{
			Tenant: SupplyChainQueryTenantPermissionProof{TenantID: 71, Current: true},
			Accounts: []SupplyChainQueryAccountPermissionProof{
				{TenantID: 71, ViewerUserID: 1001, AccountID: "account-a", Current: true, Allowed: true},
			},
			Customers: []SupplyChainQueryCustomerPermissionProof{
				{TenantID: 71, ViewerUserID: 1001, CustomerID: "customer-jia", Current: true, Allowed: true},
			},
			Sources: []SupplyChainQuerySourcePermissionProof{
				supplyChainQuerySourceProof("account-a", "session-buyer-1", "message-buyer-1-1", "author-buyer-1", true),
			},
		},
		Items: []SupplyChainQueryItem{
			{
				TenantID: 71, ItemID: "item-buyer-1", CustomerID: "customer-jia", CustomerName: "买方甲",
				Role: SupplyChainQueryRoleBuyer, SourceAccountID: "account-a", Title: "抖音投流", Price: "预算8000",
				Evidence: []SupplyChainQueryEvidence{
					supplyChainQueryEvidence("account-a", "session-buyer-1", "message-buyer-1-1", "author-buyer-1", "需要上海投流"),
				},
			},
			{
				TenantID: 71, ItemID: "item-seller-hidden", CustomerID: "customer-ding", CustomerName: "对侧隐藏卖方",
				Role: SupplyChainQueryRoleSeller, SourceAccountID: "account-d", Title: "对侧隐藏资源", Specification: "对侧隐藏规格", Price: "对侧隐藏报价",
				Evidence: []SupplyChainQueryEvidence{
					supplyChainQueryEvidence("account-d", "session-seller-hidden", "message-seller-hidden-1", "author-seller-hidden", "对侧隐藏原话"),
				},
			},
		},
		Pagination: SupplyChainQueryPagination{
			BuyerPage:      1,
			BuyerPageSize:  10,
			SellerPage:     1,
			SellerPageSize: 10,
		},
	}
	if includePair {
		input.Pairs = []SupplyChainQueryPair{
			{TenantID: 71, PairID: "pair-single-side", BuyerItemID: "item-buyer-1", SellerItemID: "item-seller-hidden"},
		}
	}
	return input
}

func TestProjectSupplyChainQuerySingleSidedItemDoesNotRevealCounterpartExistence(t *testing.T) {
	withPair, err := ProjectSupplyChainQuery(supplyChainQuerySingleSidedInput(true))
	if err != nil {
		t.Fatalf("单侧可见条目投影不应失败，得到 %v", err)
	}
	withoutPair, err := ProjectSupplyChainQuery(supplyChainQuerySingleSidedInput(false))
	if err != nil {
		t.Fatalf("无配对投影不应失败，得到 %v", err)
	}
	if !reflect.DeepEqual(withPair, withoutPair) {
		t.Fatalf("隐藏对侧配对不得改变任何投影、状态或计数，有配对=%#v 无配对=%#v", withPair, withoutPair)
	}
	if withPair.Buyer.TotalItems != 1 || len(withPair.Buyer.Items) != 1 || withPair.Seller.TotalItems != 0 || len(withPair.Seller.Items) != 0 {
		t.Fatalf("单侧可见时只返回可见侧列表，得到 %#v", withPair)
	}
	item := withPair.Buyer.Items[0]
	if len(item.Matches) != 0 || item.VisibleMatchCount != 0 || item.SourceRestricted {
		t.Fatalf("单侧条目不得暴露隐藏匹配数量或存在性，得到 %#v", item)
	}
	supplyChainQueryAssertNoText(t, withPair,
		"item-seller-hidden", "对侧隐藏卖方", "customer-ding", "对侧隐藏资源", "对侧隐藏规格", "对侧隐藏报价", "对侧隐藏原话", "pair-single-side")
}

func TestProjectSupplyChainQuerySingleSidedSellerDoesNotRevealBuyerCounterpart(t *testing.T) {
	input := supplyChainQuerySingleSidedInput(true)
	input.Viewer.AccountIDs = []string{"account-d"}
	input.Proofs = SupplyChainQueryPermissionProofs{
		Tenant: SupplyChainQueryTenantPermissionProof{TenantID: 71, Current: true},
		Accounts: []SupplyChainQueryAccountPermissionProof{
			{TenantID: 71, ViewerUserID: 1001, AccountID: "account-d", Current: true, Allowed: true},
		},
		Customers: []SupplyChainQueryCustomerPermissionProof{
			{TenantID: 71, ViewerUserID: 1001, CustomerID: "customer-ding", Current: true, Allowed: true},
		},
		Sources: []SupplyChainQuerySourcePermissionProof{
			supplyChainQuerySourceProof("account-d", "session-seller-hidden", "message-seller-hidden-1", "author-seller-hidden", true),
		},
	}
	sellerOnly, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("对称单侧投影不应失败，得到 %v", err)
	}
	if sellerOnly.Buyer.TotalItems != 0 || sellerOnly.Seller.TotalItems != 1 || len(sellerOnly.Seller.Items) != 1 {
		t.Fatalf("卖方单侧视图只应返回卖方列表，得到 %#v", sellerOnly)
	}
	if len(sellerOnly.Seller.Items[0].Matches) != 0 || sellerOnly.Seller.Items[0].VisibleMatchCount != 0 {
		t.Fatalf("卖方单侧视图不得暴露买方对侧匹配，得到 %#v", sellerOnly.Seller.Items[0])
	}
	supplyChainQueryAssertNoText(t, sellerOnly,
		"item-buyer-1", "买方甲", "customer-jia", "抖音投流", "预算8000", "需要上海投流", "pair-single-side")
}

func TestProjectSupplyChainQueryProjectsManualEvidenceWithoutSystemMessageProof(t *testing.T) {
	input := supplyChainQuerySingleSidedInput(false)
	input.Items[0].Evidence = []SupplyChainQueryEvidence{{
		TenantID: 71, EvidenceID: "manual-evidence-1", SourceType: "manual",
		SourceAccountID: "account-a", SessionID: "manual", MessageID: "manual:manual-evidence-1",
		AuthorID: "operator-1", Excerpt: "人工录入，无系统消息：需要上海投流",
	}}
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("manual evidence projection failed: %v", err)
	}
	item := supplyChainQueryFindProjectedItem(t, projection.Buyer.Items, "item-buyer-1")
	if item.SourceRestricted || len(item.Evidence) != 1 || item.Evidence[0].EvidenceID != "manual-evidence-1" ||
		item.Evidence[0].SourceType != "manual" || item.Evidence[0].MessageID != "manual:manual-evidence-1" {
		t.Fatalf("manual evidence must be visible with evidence_id: %+v", item)
	}
}

func TestProjectSupplyChainQueryRejectsInvalidScopeProofsAndForgedRanges(t *testing.T) {
	testCases := []struct {
		name   string
		mutate func(*SupplyChainQueryInput)
		want   error
	}{
		{"missing viewer tenant", func(input *SupplyChainQueryInput) { input.Viewer.TenantID = 0 }, ErrSupplyChainQueryScopeInvalid},
		{"missing viewer user", func(input *SupplyChainQueryInput) { input.Viewer.UserID = 0 }, ErrSupplyChainQueryScopeInvalid},
		{"missing viewer accounts", func(input *SupplyChainQueryInput) { input.Viewer.AccountIDs = nil }, ErrSupplyChainQueryScopeInvalid},
		{"duplicate viewer accounts", func(input *SupplyChainQueryInput) {
			input.Viewer.AccountIDs = append(input.Viewer.AccountIDs, "account-a")
		}, ErrSupplyChainQueryScopeInvalid},
		{"historical filter without scope permission", func(input *SupplyChainQueryInput) { input.IncludeHistorical = true }, ErrSupplyChainQueryScopeInvalid},
		{"stale tenant proof", func(input *SupplyChainQueryInput) { input.Proofs.Tenant.Current = false }, ErrSupplyChainQueryProofInvalid},
		{"wrong tenant proof", func(input *SupplyChainQueryInput) { input.Proofs.Tenant.TenantID = 72 }, ErrSupplyChainQueryProofInvalid},
		{"account proof other viewer", func(input *SupplyChainQueryInput) { input.Proofs.Accounts[0].ViewerUserID = 2002 }, ErrSupplyChainQueryProofInvalid},
		{"account proof other tenant", func(input *SupplyChainQueryInput) { input.Proofs.Accounts[0].TenantID = 72 }, ErrSupplyChainQueryProofInvalid},
		{"customer proof other viewer", func(input *SupplyChainQueryInput) { input.Proofs.Customers[0].ViewerUserID = 2002 }, ErrSupplyChainQueryProofInvalid},
		{"customer proof other tenant", func(input *SupplyChainQueryInput) { input.Proofs.Customers[0].TenantID = 72 }, ErrSupplyChainQueryProofInvalid},
		{"source proof other viewer", func(input *SupplyChainQueryInput) { input.Proofs.Sources[0].ViewerUserID = 2002 }, ErrSupplyChainQueryProofInvalid},
		{"source proof other tenant", func(input *SupplyChainQueryInput) { input.Proofs.Sources[0].TenantID = 72 }, ErrSupplyChainQueryProofInvalid},
		{"source proof missing author", func(input *SupplyChainQueryInput) { input.Proofs.Sources[0].AuthorID = "" }, ErrSupplyChainQueryProofInvalid},
		{"duplicate account proof", func(input *SupplyChainQueryInput) {
			input.Proofs.Accounts = append(input.Proofs.Accounts, input.Proofs.Accounts[0])
		}, ErrSupplyChainQueryProofInvalid},
		{"duplicate customer proof", func(input *SupplyChainQueryInput) {
			input.Proofs.Customers = append(input.Proofs.Customers, input.Proofs.Customers[0])
		}, ErrSupplyChainQueryProofInvalid},
		{"duplicate source proof", func(input *SupplyChainQueryInput) {
			input.Proofs.Sources = append(input.Proofs.Sources, input.Proofs.Sources[0])
		}, ErrSupplyChainQueryProofInvalid},
		{"forged allowed account outside viewer scope", func(input *SupplyChainQueryInput) {
			input.Proofs.Accounts = append(input.Proofs.Accounts, SupplyChainQueryAccountPermissionProof{
				TenantID: 71, ViewerUserID: 1001, AccountID: "account-d", Current: true, Allowed: true,
			})
		}, ErrSupplyChainQueryProofInvalid},
		{"forged allowed source outside viewer scope", func(input *SupplyChainQueryInput) {
			input.Proofs.Sources = append(input.Proofs.Sources, supplyChainQuerySourceProof("account-d", "session-x", "message-x", "author-x", true))
		}, ErrSupplyChainQueryProofInvalid},
		{"cross tenant item", func(input *SupplyChainQueryInput) { input.Items[0].TenantID = 72 }, ErrSupplyChainQueryInputInvalid},
		{"cross tenant evidence", func(input *SupplyChainQueryInput) { input.Items[0].Evidence[0].TenantID = 72 }, ErrSupplyChainQueryInputInvalid},
		{"cross tenant pair", func(input *SupplyChainQueryInput) { input.Pairs[0].TenantID = 72 }, ErrSupplyChainQueryInputInvalid},
		{"duplicate item", func(input *SupplyChainQueryInput) { input.Items = append(input.Items, input.Items[0]) }, ErrSupplyChainQueryInputInvalid},
		{"duplicate pair", func(input *SupplyChainQueryInput) { input.Pairs = append(input.Pairs, input.Pairs[0]) }, ErrSupplyChainQueryInputInvalid},
		{"pair missing item", func(input *SupplyChainQueryInput) { input.Pairs[0].BuyerItemID = "item-missing" }, ErrSupplyChainQueryInputInvalid},
		{"pair wrong side role", func(input *SupplyChainQueryInput) {
			input.Pairs[0].BuyerItemID = "item-seller-1"
			input.Pairs[0].SellerItemID = "item-seller-1"
		}, ErrSupplyChainQueryInputInvalid},
		{"unknown surface", func(input *SupplyChainQueryInput) { input.Surface = "export_unknown" }, ErrSupplyChainQueryInputInvalid},
		{"invalid buyer page", func(input *SupplyChainQueryInput) { input.Pagination.BuyerPage = 0 }, ErrSupplyChainQueryInputInvalid},
		{"invalid seller page size", func(input *SupplyChainQueryInput) { input.Pagination.SellerPageSize = 0 }, ErrSupplyChainQueryInputInvalid},
		{"task other tenant", func(input *SupplyChainQueryInput) {
			input.Task = SupplyChainQueryTaskState{TenantID: 72, Status: SupplyChainQueryTaskStatusCompleted}
		}, ErrSupplyChainQueryInputInvalid},
		{"task unknown status", func(input *SupplyChainQueryInput) {
			input.Task = SupplyChainQueryTaskState{TenantID: 71, Status: "mystery"}
		}, ErrSupplyChainQueryInputInvalid},
		{"partial source target", func(input *SupplyChainQueryInput) {
			input.Target = &SupplyChainQueryTarget{SessionID: "session-buyer-1"}
		}, ErrSupplyChainQueryInputInvalid},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
			testCase.mutate(&input)
			projection, err := ProjectSupplyChainQuery(input)
			if !errors.Is(err, testCase.want) || projection != nil {
				t.Fatalf("应失败关闭并返回 %v，得到 projection=%#v error=%v", testCase.want, projection, err)
			}
		})
	}
}

func TestProjectSupplyChainQueryFiltersItemsByExplicitObjectAndSourceACL(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
	input.Proofs.Accounts[1].Allowed = false
	input.Proofs.Customers[2].Allowed = false
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("合法证据集合不应导致投影失败，得到 %v", err)
	}
	if projection.Status != SupplyChainQueryStatusMatched {
		t.Fatalf("仍有可见条目时应为已匹配状态，得到 %#v", projection)
	}
	if projection.Buyer.TotalItems != 1 || projection.Buyer.TotalCustomers != 1 || projection.Seller.TotalItems != 0 || projection.Seller.TotalCustomers != 0 {
		t.Fatalf("账号或客户 ACL 未通过的条目不得进入计数，得到 buyer=%#v seller=%#v", projection.Buyer, projection.Seller)
	}
	buyer := supplyChainQueryFindProjectedItem(t, projection.Buyer.Items, "item-buyer-1")
	if len(buyer.Evidence) != 1 || buyer.Evidence[0].SessionID != "session-buyer-1" || !buyer.SourceRestricted {
		t.Fatalf("来源 ACL 未通过的证据必须隐藏且标记受限，得到 %#v", buyer)
	}
	if len(buyer.Matches) != 0 || buyer.VisibleMatchCount != 0 {
		t.Fatalf("对侧不可见时不得保留匹配，得到 %#v", buyer.Matches)
	}
	supplyChainQueryAssertNoText(t, projection,
		"item-buyer-2", "item-buyer-3", "item-seller-1", "买方预算八千原话", "需要短视频剪辑", "找线上英语家教", "卖方报价原话",
		"item-buyer-hidden", "隐藏买方丁", "item-seller-hidden", "隐藏卖方戊")
}

func TestProjectSupplyChainQueryFailsClosedWhenExplicitProofsAreMissing(t *testing.T) {
	objectCases := []struct {
		name   string
		mutate func(*SupplyChainQueryInput)
	}{
		{"missing account proof", func(input *SupplyChainQueryInput) {
			input.Proofs.Accounts = input.Proofs.Accounts[1:]
		}},
		{"missing customer proof", func(input *SupplyChainQueryInput) {
			input.Proofs.Customers = input.Proofs.Customers[1:]
		}},
	}
	for _, testCase := range objectCases {
		t.Run(testCase.name, func(t *testing.T) {
			input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
			testCase.mutate(&input)
			input.Target = &SupplyChainQueryTarget{ItemID: "item-buyer-1"}
			projection, err := ProjectSupplyChainQuery(input)
			if err != nil {
				t.Fatalf("缺少证明应按拒绝处理而非输入错误，得到 %v", err)
			}
			if projection.Status != SupplyChainQueryStatusRestricted || projection.Buyer.TotalItems != 0 {
				t.Fatalf("缺少显式对象证明时目标必须受限且无条目，得到 %#v", projection)
			}
			supplyChainQueryAssertNoText(t, projection, "item-buyer-1", "买方甲", "需要上海投流")
		})
	}
	t.Run("missing source proof", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
		input.Proofs.Sources = input.Proofs.Sources[1:]
		input.Target = &SupplyChainQueryTarget{ItemID: "item-buyer-1"}
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatalf("缺少来源证明不应作为输入错误，得到 %v", err)
		}
		buyer := supplyChainQueryFindProjectedItem(t, projection.Buyer.Items, "item-buyer-1")
		if len(buyer.Evidence) != 1 || buyer.Evidence[0].MessageID != "message-buyer-1-2" || !buyer.SourceRestricted {
			t.Fatalf("缺少来源证明时只应返回其余有权证据，得到 %#v", buyer)
		}
		sourceInput := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
		sourceInput.Proofs.Sources = sourceInput.Proofs.Sources[1:]
		sourceInput.Target = &SupplyChainQueryTarget{SessionID: "session-buyer-1", MessageID: "message-buyer-1-1"}
		sourceProjection, sourceErr := ProjectSupplyChainQuery(sourceInput)
		if sourceErr != nil || sourceProjection.Status != SupplyChainQueryStatusRestricted {
			t.Fatalf("缺少来源证明时来源目标必须受限，得到 projection=%#v error=%v", sourceProjection, sourceErr)
		}
	})
}

func TestProjectSupplyChainQueryReturnsNoVisibleMatchWhenAllItemsLackPermission(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Proofs.Accounts = []SupplyChainQueryAccountPermissionProof{
		{TenantID: 71, ViewerUserID: 1001, AccountID: "account-a", Current: true, Allowed: false},
		{TenantID: 71, ViewerUserID: 1001, AccountID: "account-b", Current: true, Allowed: true},
		{TenantID: 71, ViewerUserID: 1001, AccountID: "account-c", Current: true, Allowed: true},
	}
	input.Proofs.Customers = nil
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("拒绝全部条目不应作为输入错误，得到 %v", err)
	}
	if projection.Status != SupplyChainQueryStatusNoVisibleMatch {
		t.Fatalf("无可见匹配必须与处理中或失败区分，得到 %#v", projection)
	}
	if projection.Buyer.TotalItems != 0 || projection.Buyer.TotalCustomers != 0 || len(projection.Buyer.Items) != 0 ||
		projection.Seller.TotalItems != 0 || projection.Seller.TotalCustomers != 0 || len(projection.Seller.Items) != 0 {
		t.Fatalf("无权限条目不得影响分页或计数，得到 %#v", projection)
	}
	supplyChainQueryAssertNoText(t, projection, "买方甲", "卖方乙", "买方丙", "隐藏", "item-buyer-1", "item-seller-1")
}

func TestProjectSupplyChainQueryBindsSourceProofToExactAccountSessionMessageAndAuthor(t *testing.T) {
	testCases := []struct {
		name   string
		mutate func(*SupplyChainQuerySourcePermissionProof)
	}{
		{"account", func(proof *SupplyChainQuerySourcePermissionProof) { proof.AccountID = "account-a" }},
		{"session", func(proof *SupplyChainQuerySourcePermissionProof) { proof.SessionID = "session-other" }},
		{"message", func(proof *SupplyChainQuerySourcePermissionProof) { proof.MessageID = "message-other" }},
		{"author", func(proof *SupplyChainQuerySourcePermissionProof) { proof.AuthorID = "author-other" }},
		{"stale", func(proof *SupplyChainQuerySourcePermissionProof) { proof.Current = false }},
		{"denied", func(proof *SupplyChainQuerySourcePermissionProof) { proof.Allowed = false }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceChat)
			proof := input.Proofs.Sources[1]
			testCase.mutate(&proof)
			input.Proofs.Sources[1] = proof
			input.Pairs = nil
			projection, err := ProjectSupplyChainQuery(input)
			if err != nil {
				t.Fatalf("来源证明不匹配应按拒绝证据处理，得到 %v", err)
			}
			buyer := supplyChainQueryFindProjectedItem(t, projection.Buyer.Items, "item-buyer-1")
			if len(buyer.Evidence) != 1 || buyer.Evidence[0].MessageID != "message-buyer-1-1" || !buyer.SourceRestricted {
				t.Fatalf("来源证明必须绑定账号、会话、消息和作者，得到 %#v", buyer)
			}
			if strings.Contains(fmt.Sprintf("%#v", buyer), "买方预算八千原话") {
				t.Fatalf("被拒绝来源的原话不得泄露，得到 %#v", buyer)
			}
		})
	}
}

func TestProjectSupplyChainQueryWithholdsEvidenceWhenAllSourcesAreRestricted(t *testing.T) {
	input := supplyChainQuerySingleSidedInput(false)
	input.Proofs.Sources[0].Allowed = false
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("来源受限不应导致投影失败，得到 %v", err)
	}
	if projection.Status != SupplyChainQueryStatusMatched || projection.Buyer.TotalItems != 1 {
		t.Fatalf("对象权限有效但来源受限时条目仍可按对象 ACL 投影，得到 %#v", projection)
	}
	item := projection.Buyer.Items[0]
	if len(item.Evidence) != 0 || !item.SourceRestricted {
		t.Fatalf("全部来源受限时不得返回任何证据并标记受限，得到 %#v", item)
	}
	supplyChainQueryAssertNoText(t, projection, "需要上海投流", "message-buyer-1-1")
}

func TestProjectSupplyChainQueryHandlesBuyerAndSellerPaginationWithoutWidening(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Pagination = SupplyChainQueryPagination{
		BuyerPage: 1, BuyerPageSize: 2,
		SellerPage: 1, SellerPageSize: 1,
	}
	firstPage, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("分页投影不应失败，得到 %v", err)
	}
	if firstPage.Buyer.TotalItems != 3 || firstPage.Buyer.TotalCustomers != 2 || len(firstPage.Buyer.Items) != 2 || !firstPage.Buyer.HasMore ||
		firstPage.Buyer.Page != 1 || firstPage.Buyer.PageSize != 2 || firstPage.Buyer.Role != SupplyChainQueryRoleBuyer {
		t.Fatalf("买方第一页计数与分页信息不正确，得到 %#v", firstPage.Buyer)
	}
	if firstPage.Seller.TotalItems != 1 || firstPage.Seller.TotalCustomers != 1 || len(firstPage.Seller.Items) != 1 || firstPage.Seller.HasMore ||
		firstPage.Seller.Role != SupplyChainQueryRoleSeller {
		t.Fatalf("卖方第一页计数与分页信息不正确，得到 %#v", firstPage.Seller)
	}
	input.Pagination.BuyerPage = 2
	secondPage, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("买方第二页投影不应失败，得到 %v", err)
	}
	if secondPage.Buyer.TotalItems != 3 || secondPage.Buyer.TotalCustomers != 2 || len(secondPage.Buyer.Items) != 1 || secondPage.Buyer.HasMore {
		t.Fatalf("买方第二页仍须使用过滤后的全量可见计数，得到 %#v", secondPage.Buyer)
	}
	seen := map[string]bool{}
	for _, item := range append(append([]SupplyChainQueryProjectedItem{}, firstPage.Buyer.Items...), secondPage.Buyer.Items...) {
		seen[item.ItemID] = true
	}
	for _, itemID := range []string{"item-buyer-1", "item-buyer-2", "item-buyer-3"} {
		if !seen[itemID] {
			t.Fatalf("买方分页应覆盖全部可见条目 %s，得到 %#v", itemID, seen)
		}
	}
	if len(seen) != 3 {
		t.Fatalf("买方分页不得包含隐藏条目，得到 %#v", seen)
	}
	input.Pagination.SellerPage = 2
	sellerSecondPage, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("卖方第二页投影不应失败，得到 %v", err)
	}
	if sellerSecondPage.Seller.TotalItems != 1 || sellerSecondPage.Seller.TotalCustomers != 1 || len(sellerSecondPage.Seller.Items) != 0 || sellerSecondPage.Seller.HasMore {
		t.Fatalf("卖方第二页应保留过滤后的总数且无越界条目，得到 %#v", sellerSecondPage.Seller)
	}
	supplyChainQueryAssertNoText(t, secondPage, "item-buyer-hidden", "item-seller-hidden", "隐藏买方丁", "隐藏卖方戊")
}

func TestProjectSupplyChainQueryFiltersVisibleItemsBeforeTotalsAndPagination(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Pagination = SupplyChainQueryPagination{
		BuyerPage: 1, BuyerPageSize: 1, SellerPage: 1, SellerPageSize: 1,
	}
	input.Filters = SupplyChainQueryFilters{Keyword: "投流", Specification: "上海", Price: "8000"}

	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("合法搜索筛选不应失败，得到 %v", err)
	}
	if projection.Buyer.TotalItems != 1 || projection.Buyer.TotalCustomers != 1 || len(projection.Buyer.Items) != 1 || projection.Buyer.HasMore {
		t.Fatalf("计数和分页应基于 ACL 可见且匹配筛选的买方条目，得到 %#v", projection.Buyer)
	}
	if projection.Seller.TotalItems != 0 || projection.Seller.TotalCustomers != 0 || len(projection.Seller.Items) != 0 {
		t.Fatalf("价格筛选应独立排除不符合的卖方条目，得到 %#v", projection.Seller)
	}
	if projection.Buyer.Items[0].ItemID != "item-buyer-1" {
		t.Fatalf("筛选应命中可见且价格符合的买方条目，买方=%#v", projection.Buyer.Items)
	}
	for _, item := range append(projection.Buyer.Items, projection.Seller.Items...) {
		if item.ItemID == "item-buyer-hidden" || item.ItemID == "item-seller-hidden" {
			t.Fatalf("无权条目不得通过筛选改变结果或计数，得到 %#v", item)
		}
	}
}

func TestProjectSupplyChainQueryKeepsVisibleCounterpartMatchWhenFilterHitsOneSide(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Filters = SupplyChainQueryFilters{Keyword: "抖音"}
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("关键词命中单侧时不应失败: %v", err)
	}
	if projection.Buyer.TotalItems != 1 || projection.Buyer.Items[0].ItemID != "item-buyer-1" {
		t.Fatalf("买方列表应只保留命中关键词的条目: %#v", projection.Buyer)
	}
	if projection.Seller.TotalItems != 0 {
		t.Fatalf("卖方列表应排除未命中关键词的条目: %#v", projection.Seller)
	}
	buyer := projection.Buyer.Items[0]
	if buyer.VisibleMatchCount != 1 || len(buyer.Matches) != 1 || buyer.Matches[0].PairID != "pair-visible" || buyer.Matches[0].Counterpart.ItemID != "item-seller-1" {
		t.Fatalf("命中条目的可见匹配不得因对侧未命中关键词而丢失: %#v", buyer.Matches)
	}
}

func TestProjectSupplyChainQueryDoesNotSearchRestrictedEvidence(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Proofs.Sources[1].Allowed = false
	input.Filters = SupplyChainQueryFilters{Keyword: "预算八千原话"}

	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("来源受限的搜索不应失败，得到 %v", err)
	}
	if projection.Buyer.TotalItems != 0 || projection.Buyer.TotalCustomers != 0 || len(projection.Buyer.Items) != 0 {
		t.Fatalf("无权证据不得通过关键词筛选暴露条目存在性，得到 %#v", projection.Buyer)
	}
}

func TestProjectSupplyChainQueryRejectsOversizedPaginationWithoutPanic(t *testing.T) {
	cases := []struct {
		name       string
		buyerPage  int
		buyerSize  int
		sellerPage int
		sellerSize int
	}{
		{"max int page", math.MaxInt, 10, 1, 10},
		{"max int page size", 1, math.MaxInt, 1, 10},
		{"oversized page", SupplyChainQueryMaxPage + 1, 10, 1, 10},
		{"oversized seller page", 1, 10, SupplyChainQueryMaxPage + 1, 10},
		{"oversized page size", 1, SupplyChainQueryMaxPageSize + 1, 1, 10},
		{"oversized seller page size", 1, 10, 1, SupplyChainQueryMaxPageSize + 1},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
			input.Pagination = SupplyChainQueryPagination{
				BuyerPage: testCase.buyerPage, BuyerPageSize: testCase.buyerSize,
				SellerPage: testCase.sellerPage, SellerPageSize: testCase.sellerSize,
			}
			projection, err := ProjectSupplyChainQuery(input)
			if !errors.Is(err, ErrSupplyChainQueryInputInvalid) || projection != nil {
				t.Fatalf("超限分页必须拒绝：projection=%#v error=%v", projection, err)
			}
		})
	}
	t.Run("build page clamps max int", func(t *testing.T) {
		items := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
		projection, err := ProjectSupplyChainQuery(items)
		if err != nil {
			t.Fatal(err)
		}
		page := supplyChainQueryBuildPage(SupplyChainQueryRoleBuyer, projection.Buyer.Items, math.MaxInt, math.MaxInt)
		if len(page.Items) != 0 || page.HasMore || page.TotalItems != 3 {
			t.Fatalf("极大页码必须夹紧且不 panic：%#v", page)
		}
	})
}

func TestProjectSupplyChainQueryDistinguishesFilterNoMatchFromRestrictedTarget(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	target := SupplyChainQueryTarget{ItemID: "item-buyer-1"}
	input.Target = &target
	input.Filters = SupplyChainQueryFilters{Keyword: "不存在的关键词"}
	filtered, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("目标存在但筛选无命中不应失败：%v", err)
	}
	if filtered.Status != SupplyChainQueryStatusNoVisibleMatch || filtered.Buyer.TotalItems != 0 || filtered.Seller.TotalItems != 0 {
		t.Fatalf("筛选无命中必须返回 no_visible_match：%#v", filtered)
	}
	restrictedInput := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	hiddenTarget := SupplyChainQueryTarget{ItemID: "item-buyer-hidden"}
	restrictedInput.Target = &hiddenTarget
	restricted, err := ProjectSupplyChainQuery(restrictedInput)
	if err != nil {
		t.Fatalf("无权目标不应失败：%v", err)
	}
	if restricted.Status != SupplyChainQueryStatusRestricted || restricted.Coverage != SupplyChainQueryCoverageRestricted {
		t.Fatalf("target 无命中必须返回 restricted：%#v", restricted)
	}
}

func TestProjectSupplyChainQuerySetsSearchModeCoverageAndTruncation(t *testing.T) {
	t.Run("keyword structured mode on customer360", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
		input.SearchMode = SupplyChainQuerySearchModeKeywordStructured
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatal(err)
		}
		if projection.Coverage != SupplyChainQueryCoverageKeywordStructuredOnly || projection.Truncated {
			t.Fatalf("keyword_structured 模式必须影响覆盖语义：coverage=%q truncated=%v", projection.Coverage, projection.Truncated)
		}
	})
	t.Run("unknown search mode rejected", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
		input.SearchMode = "semantic"
		if projection, err := ProjectSupplyChainQuery(input); !errors.Is(err, ErrSupplyChainQueryInputInvalid) || projection != nil {
			t.Fatalf("未知检索模式必须拒绝：projection=%#v error=%v", projection, err)
		}
	})
	t.Run("source restriction marks partial and truncated", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
		input.Proofs.Sources[1].Allowed = false
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatal(err)
		}
		if projection.Coverage != SupplyChainQueryCoveragePartial || !projection.Truncated {
			t.Fatalf("来源受限必须标记 partial/truncated：coverage=%q truncated=%v", projection.Coverage, projection.Truncated)
		}
	})
	t.Run("pagination marks truncated", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
		input.Pagination = SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 1, SellerPage: 1, SellerPageSize: 1}
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatal(err)
		}
		if projection.Coverage != SupplyChainQueryCoveragePartial || !projection.Truncated || !projection.Buyer.HasMore {
			t.Fatalf("分页截断必须标记 truncated：%#v", projection)
		}
	})
	t.Run("input truncation preserved", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
		input.Truncated = true
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatal(err)
		}
		if !projection.Truncated || projection.Coverage != SupplyChainQueryCoveragePartial {
			t.Fatalf("数据源截断必须保留：coverage=%q truncated=%v", projection.Coverage, projection.Truncated)
		}
	})
}

func TestProjectSupplyChainQueryReportsKeywordOnlyCoverage(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Filters = SupplyChainQueryFilters{Keyword: "投流"}

	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("关键词搜索不应失败，得到 %v", err)
	}
	if projection.Coverage != "keyword_structured_only" || projection.Truncated {
		t.Fatalf("无语义检索器时应明确报告关键词和结构化覆盖，得到 coverage=%q truncated=%v", projection.Coverage, projection.Truncated)
	}
}

func TestProjectSupplyChainQueryFiltersByValidityOverlap(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Filters = SupplyChainQueryFilters{ValidFrom: "2027-01-01"}

	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("合法有效期筛选不应失败，得到 %v", err)
	}
	if projection.Buyer.TotalItems != 0 || projection.Seller.TotalItems != 0 {
		t.Fatalf("已结束的供需条目不应与筛选有效期重叠，得到 buyer=%d seller=%d", projection.Buyer.TotalItems, projection.Seller.TotalItems)
	}
}

func TestProjectSupplyChainQueryIncludesItemsStartingOnValidityEndDate(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	validFrom := time.Date(2026, 12, 31, 10, 30, 0, 0, time.UTC)
	input.Items[0].ValidFrom = &validFrom
	input.Filters = SupplyChainQueryFilters{ValidUntil: "2026-12-31"}

	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("合法有效期筛选不应失败，得到 %v", err)
	}
	if projection.Buyer.TotalItems != 1 {
		t.Fatalf("有效期按日闭区间匹配时，同日开始的条目应保留，得到 %d 项", projection.Buyer.TotalItems)
	}
}

func TestProjectSupplyChainQueryFiltersByStructuredPriceIntervalCurrencyAndUnit(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Filters = SupplyChainQueryFilters{PriceMin: "7500", PriceMax: "8500", Currency: "CNY", Unit: "项目"}
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("有效结构化价格筛选不应失败：%v", err)
	}
	if projection.Buyer.TotalItems != 1 || projection.Buyer.Items[0].ItemID != "item-buyer-1" || projection.Seller.TotalItems != 0 {
		t.Fatalf("价格范围、币种和单位应按真实数值区间匹配：买方=%#v 卖方=%#v", projection.Buyer, projection.Seller)
	}
}

func TestProjectSupplyChainQueryFiltersByCurrencyWithoutRequiringAmount(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Items[0].PriceMin = ""
	input.Items[0].PriceMax = ""
	input.Filters = SupplyChainQueryFilters{Currency: " cNy "}
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("币种筛选不应要求价格区间：%v", err)
	}
	if projection.Buyer.TotalItems != 1 || projection.Seller.TotalItems != 1 {
		t.Fatalf("仅筛选已知币种时应保留币种匹配项：buyer=%d seller=%d", projection.Buyer.TotalItems, projection.Seller.TotalItems)
	}
}

func TestProjectSupplyChainQueryRejectsInvalidStructuredPriceRange(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Filters = SupplyChainQueryFilters{PriceMin: "9000", PriceMax: "8000"}
	if _, err := ProjectSupplyChainQuery(input); !errors.Is(err, ErrSupplyChainQueryInputInvalid) {
		t.Fatalf("反向结构化价格范围应拒绝，得到 %v", err)
	}
}

func TestProjectSupplyChainQueryRequiresExplicitHistoricalPermissionAndStillAppliesACL(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Items[2].Historical = true
	activeOnly, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("默认历史过滤不应失败，得到 %v", err)
	}
	if activeOnly.Buyer.TotalItems != 2 || activeOnly.Buyer.TotalCustomers != 1 {
		t.Fatalf("默认只返回当前有效条目，得到 %#v", activeOnly.Buyer)
	}
	input.Viewer.IncludeHistorical = true
	requestedActiveOnly, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("有历史权限但未请求历史不应失败，得到 %v", err)
	}
	if requestedActiveOnly.Buyer.TotalItems != 2 {
		t.Fatalf("未请求历史时仍只返回当前有效条目，得到 %#v", requestedActiveOnly.Buyer)
	}
	input.IncludeHistorical = true
	withHistory, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("显式授权查看历史时应包含历史条目，得到 %v", err)
	}
	if withHistory.Buyer.TotalItems != 3 || withHistory.Buyer.TotalCustomers != 2 {
		t.Fatalf("历史筛选应受显式授权且继续排除无权条目，得到 %#v", withHistory.Buyer)
	}
	historyItem := supplyChainQueryFindProjectedItem(t, withHistory.Buyer.Items, "item-buyer-3")
	if !historyItem.Historical {
		t.Fatalf("授权历史条目应保留历史标记，得到 %#v", historyItem)
	}
	supplyChainQueryAssertNoText(t, withHistory, "item-buyer-hidden", "item-seller-hidden")
}

func supplyChainQueryHiddenOnlyInput(task SupplyChainQueryTaskState) SupplyChainQueryInput {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceAssistant)
	input.Items = []SupplyChainQueryItem{
		{
			TenantID: 71, ItemID: "item-buyer-hidden", CustomerID: "customer-ding", CustomerName: "隐藏买方丁",
			Role: SupplyChainQueryRoleBuyer, SourceAccountID: "account-d", Title: "隐藏需求", Price: "隐藏预算",
			Evidence: []SupplyChainQueryEvidence{
				supplyChainQueryEvidence("account-d", "session-buyer-hidden", "message-buyer-hidden-1", "author-buyer-hidden", "隐藏买方原话"),
			},
		},
	}
	input.Pairs = nil
	input.Task = task
	return input
}

func TestProjectSupplyChainQueryDistinguishesNoVisibleMatchProcessingAndFailure(t *testing.T) {
	testCases := []struct {
		name           string
		task           SupplyChainQueryTaskState
		wantStatus     string
		wantTaskStatus string
	}{
		{"no task", SupplyChainQueryTaskState{}, SupplyChainQueryStatusNoVisibleMatch, SupplyChainQueryTaskStatusNone},
		{"completed", SupplyChainQueryTaskState{TenantID: 71, Status: SupplyChainQueryTaskStatusCompleted}, SupplyChainQueryStatusNoVisibleMatch, SupplyChainQueryTaskStatusCompleted},
		{"pending", SupplyChainQueryTaskState{TenantID: 71, Status: SupplyChainQueryTaskStatusPending}, SupplyChainQueryStatusProcessing, SupplyChainQueryTaskStatusPending},
		{"running", SupplyChainQueryTaskState{TenantID: 71, Status: SupplyChainQueryTaskStatusRunning}, SupplyChainQueryStatusProcessing, SupplyChainQueryTaskStatusRunning},
		{"failed", SupplyChainQueryTaskState{TenantID: 71, Status: SupplyChainQueryTaskStatusFailed}, SupplyChainQueryStatusFailed, SupplyChainQueryTaskStatusFailed},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projection, err := ProjectSupplyChainQuery(supplyChainQueryHiddenOnlyInput(testCase.task))
			if err != nil {
				t.Fatalf("状态投影不应失败，得到 %v", err)
			}
			if projection.Status != testCase.wantStatus || projection.TaskStatus != testCase.wantTaskStatus {
				t.Fatalf("期望状态 %s/%s，得到 %#v", testCase.wantStatus, testCase.wantTaskStatus, projection)
			}
			if projection.Buyer.TotalItems != 0 || projection.Seller.TotalItems != 0 || len(projection.Buyer.Items) != 0 || len(projection.Seller.Items) != 0 {
				t.Fatalf("隐藏条目不得进入任何状态的分页，得到 %#v", projection)
			}
			supplyChainQueryAssertNoText(t, projection, "item-buyer-hidden", "隐藏买方丁", "customer-ding", "隐藏需求", "隐藏预算", "隐藏买方原话")
		})
	}
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	input.Task = SupplyChainQueryTaskState{TenantID: 71, Status: SupplyChainQueryTaskStatusRunning}
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("有可见结果且后台处理中的投影不应失败，得到 %v", err)
	}
	if projection.Status != SupplyChainQueryStatusMatched || projection.TaskStatus != SupplyChainQueryTaskStatusRunning {
		t.Fatalf("可见结果与后台任务状态应分别呈现，得到 %#v", projection)
	}
}

func TestProjectSupplyChainQueryReturnsRestrictedWithoutLeakingDeniedTargets(t *testing.T) {
	testCases := []struct {
		name   string
		target SupplyChainQueryTarget
	}{
		{"hidden buyer item", SupplyChainQueryTarget{ItemID: "item-buyer-hidden"}},
		{"hidden seller item", SupplyChainQueryTarget{ItemID: "item-seller-hidden"}},
		{"hidden customer", SupplyChainQueryTarget{CustomerID: "customer-ding"}},
		{"hidden source", SupplyChainQueryTarget{SessionID: "session-seller-hidden", MessageID: "message-seller-hidden-1"}},
		{"missing item", SupplyChainQueryTarget{ItemID: "item-not-present"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
			target := testCase.target
			input.Target = &target
			input.Task = SupplyChainQueryTaskState{TenantID: 71, Status: SupplyChainQueryTaskStatusCompleted}
			projection, err := ProjectSupplyChainQuery(input)
			if err != nil {
				t.Fatalf("无权目标应返回受限投影而非错误，得到 %v", err)
			}
			if projection.Status != SupplyChainQueryStatusRestricted {
				t.Fatalf("无权或不存在目标必须呈现受限且不区分存在性，得到 %#v", projection)
			}
			if projection.Buyer.TotalItems != 0 || projection.Buyer.TotalCustomers != 0 || projection.Seller.TotalItems != 0 ||
				projection.Seller.TotalCustomers != 0 || len(projection.Buyer.Items) != 0 || len(projection.Seller.Items) != 0 {
				t.Fatalf("受限投影不得返回任何条目或计数，得到 %#v", projection)
			}
			supplyChainQueryAssertNoText(t, projection,
				"item-buyer-1", "买方甲", "item-seller-1", "卖方乙", "item-buyer-hidden", "隐藏买方丁",
				"item-seller-hidden", "隐藏卖方戊", "customer-ding", "隐藏需求", "隐藏资源", "隐藏买方原话", "隐藏卖方原话")
		})
	}
}

func TestProjectSupplyChainQueryProjectsAuthorizedTargetsOnly(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
	target := SupplyChainQueryTarget{ItemID: "item-buyer-1"}
	input.Target = &target
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("有权目标投影不应失败，得到 %v", err)
	}
	if projection.Status != SupplyChainQueryStatusMatched || projection.Buyer.TotalItems != 1 || projection.Seller.TotalItems != 0 {
		t.Fatalf("有权条目目标只返回该条目，得到 %#v", projection)
	}
	item := supplyChainQueryFindProjectedItem(t, projection.Buyer.Items, "item-buyer-1")
	if len(item.Matches) != 1 || item.Matches[0].PairID != "pair-visible" {
		t.Fatalf("目标条目仍应展示已通过双方 ACL 的匹配，得到 %#v", item)
	}
	sourceInput := supplyChainQueryBaseInput(SupplyChainQuerySurfaceChat)
	sourceTarget := SupplyChainQueryTarget{SessionID: "session-buyer-1", MessageID: "message-buyer-1-1"}
	sourceInput.Target = &sourceTarget
	sourceProjection, err := ProjectSupplyChainQuery(sourceInput)
	if err != nil {
		t.Fatalf("有权来源目标投影不应失败，得到 %v", err)
	}
	if sourceProjection.Status != SupplyChainQueryStatusMatched || sourceProjection.Buyer.TotalItems != 1 {
		t.Fatalf("有权来源目标应返回关联条目，得到 %#v", sourceProjection)
	}
	customerTarget := SupplyChainQueryTarget{CustomerID: "customer-jia"}
	customerInput := supplyChainQueryBaseInput(SupplyChainQuerySurfaceSearch)
	customerInput.Target = &customerTarget
	customerProjection, err := ProjectSupplyChainQuery(customerInput)
	if err != nil {
		t.Fatalf("有权客户目标投影不应失败，得到 %v", err)
	}
	if customerProjection.Status != SupplyChainQueryStatusMatched || customerProjection.Buyer.TotalItems != 2 ||
		customerProjection.Buyer.TotalCustomers != 1 || customerProjection.Seller.TotalItems != 0 {
		t.Fatalf("客户目标只应返回该客户可见条目，得到 %#v", customerProjection)
	}
}

func TestProjectSupplyChainQueryTargetSourceRequiresSourceACL(t *testing.T) {
	input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceChat)
	input.Proofs.Sources[1].Allowed = false
	target := SupplyChainQueryTarget{SessionID: "session-buyer-1", MessageID: "message-buyer-1-2"}
	input.Target = &target
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("无权来源目标应返回受限投影，得到 %v", err)
	}
	if projection.Status != SupplyChainQueryStatusRestricted || projection.Buyer.TotalItems != 0 || projection.Seller.TotalItems != 0 {
		t.Fatalf("来源 ACL 未通过时目标必须受限且无数据，得到 %#v", projection)
	}
	supplyChainQueryAssertNoText(t, projection, "买方预算八千原话", "message-buyer-1-2", "item-buyer-1", "买方甲")
}
