package service

import "testing"

func TestProjectSupplyChainQueryCustomerTargetUsesNoVisibleMatchHintWhenOnlyFilteredOrHistorical(t *testing.T) {
	t.Run("filtered out", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
		input.Target = &SupplyChainQueryTarget{CustomerID: "customer-jia"}
		input.Filters = SupplyChainQueryFilters{Keyword: "不存在的关键词"}
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatalf("customer target filter should not fail: %v", err)
		}
		if projection.Status != SupplyChainQueryStatusNoVisibleMatch || projection.Hint != SupplyChainQueryHintNoVisibleItems ||
			projection.Buyer.TotalItems != 0 || projection.Seller.TotalItems != 0 {
			t.Fatalf("filtered customer target should return safe no-visible hint: %+v", projection)
		}
	})
	t.Run("historical only", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
		input.Target = &SupplyChainQueryTarget{CustomerID: "customer-jia"}
		for index := range input.Items {
			if input.Items[index].CustomerID == "customer-jia" {
				input.Items[index].Historical = true
			}
		}
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatalf("historical customer target should not fail: %v", err)
		}
		if projection.Status != SupplyChainQueryStatusNoVisibleMatch || projection.Hint != SupplyChainQueryHintNoVisibleItems ||
			projection.Buyer.TotalItems != 0 {
			t.Fatalf("historical-only customer target should return safe no-visible hint: %+v", projection)
		}
	})
	t.Run("denied customer proof remains restricted", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
		input.Target = &SupplyChainQueryTarget{CustomerID: "customer-jia"}
		for index := range input.Proofs.Customers {
			if input.Proofs.Customers[index].CustomerID == "customer-jia" {
				input.Proofs.Customers[index].Allowed = false
			}
		}
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatalf("denied customer target should not fail: %v", err)
		}
		if projection.Status != SupplyChainQueryStatusRestricted || projection.Coverage != SupplyChainQueryCoverageRestricted ||
			projection.Hint != "" || projection.Buyer.TotalItems != 0 {
			t.Fatalf("denied customer proof must stay restricted: %+v", projection)
		}
	})
	t.Run("denied item account proof remains restricted", func(t *testing.T) {
		input := supplyChainQueryBaseInput(SupplyChainQuerySurfaceCustomer360)
		input.Target = &SupplyChainQueryTarget{CustomerID: "customer-jia"}
		for index := range input.Proofs.Accounts {
			if input.Proofs.Accounts[index].AccountID == "account-a" {
				input.Proofs.Accounts[index].Allowed = false
			}
		}
		projection, err := ProjectSupplyChainQuery(input)
		if err != nil {
			t.Fatalf("denied account target should not fail: %v", err)
		}
		if projection.Status != SupplyChainQueryStatusRestricted || projection.Coverage != SupplyChainQueryCoverageRestricted ||
			projection.Hint != "" || projection.Buyer.TotalItems != 0 {
			t.Fatalf("denied item account proof must stay restricted: %+v", projection)
		}
	})
}

func TestBuildSupplyChainCustomerTagsDeduplicatesAndCarriesEvidenceTraceability(t *testing.T) {
	items := []SupplyChainQueryProjectedItem{
		{
			SupplyChainQueryProjectedSide: SupplyChainQueryProjectedSide{
				ItemID: "item-buyer", CustomerID: "customer-jia", Role: SupplyChainQueryRoleBuyer,
				SourceAccountID: "account-a", Title: "上海投流需求", ProductServiceType: "投流",
				ItemRevision: 3, Specification: "投流", Price: "预算8000", PriceMin: "6000", PriceMax: "8000",
				Currency: "CNY", Unit: "项目", Location: "上海",
				Evidence: []SupplyChainQueryProjectedEvidence{
					{EvidenceID: "ev-1", SourceType: "system_message", Excerpt: "需要上海投流，预算8000"},
					{EvidenceID: "ev-2", SourceType: "system_message", Excerpt: "其他证据"},
				},
			},
		},
		{
			SupplyChainQueryProjectedSide: SupplyChainQueryProjectedSide{
				ItemID: "item-seller", CustomerID: "customer-yi", Role: SupplyChainQueryRoleSeller,
				SourceAccountID: "account-b", Title: "投流报价", ProductServiceType: "投流",
				ItemRevision: 2, Price: "报价7000", Location: "上海",
				Evidence: []SupplyChainQueryProjectedEvidence{
					{EvidenceID: "ev-3", SourceType: "manual", Excerpt: "人工录入报价"},
				},
			},
		},
		{
			SupplyChainQueryProjectedSide: SupplyChainQueryProjectedSide{
				ItemID: "item-without-evidence", CustomerID: "customer-jia", Role: SupplyChainQueryRoleBuyer,
				Title: "无证据条目不生成标签",
			},
		},
	}
	result := BuildSupplyChainCustomerTags("customer-jia", items)
	if result.CustomerID != "customer-jia" || result.Total != len(result.Items) || result.Total == 0 {
		t.Fatalf("tag result envelope mismatch: %+v", result)
	}
	seen := map[string]SupplyChainCustomerTag{}
	for _, item := range result.Items {
		if item.EvidenceID == "" || item.SourceType == "" || item.Excerpt == "" || item.ItemID == "" ||
			item.ItemRevision == 0 || item.Role == "" || item.Tag == "" {
			t.Fatalf("tag must be traceable to item evidence: %+v", item)
		}
		if item.ItemID == "item-without-evidence" {
			t.Fatalf("item without evidence must not emit tags: %+v", item)
		}
		key := item.Tag + "|" + item.ItemID + "|" + item.EvidenceID
		if _, exists := seen[key]; exists {
			t.Fatalf("duplicate tag emitted: %+v", item)
		}
		seen[key] = item
	}
	product := seen["投流|item-buyer|ev-1"]
	if product.Category != "product_service" || product.ItemRevision != 3 || product.Role != SupplyChainQueryRoleBuyer ||
		product.SourceType != "system_message" || product.Excerpt != "需要上海投流，预算8000" {
		t.Fatalf("product tag traceability mismatch: %+v", product)
	}
	if _, duplicateCategory := seen["投流|item-buyer|ev-1"]; !duplicateCategory {
		t.Fatal("expected deduplicated product tag")
	}
	if len(seen) != result.Total {
		t.Fatalf("seen count must match total: %d != %d", len(seen), result.Total)
	}
	for index := 1; index < len(result.Items); index++ {
		prev, current := result.Items[index-1], result.Items[index]
		if prev.Tag > current.Tag ||
			(prev.Tag == current.Tag && prev.ItemID > current.ItemID) ||
			(prev.Tag == current.Tag && prev.ItemID == current.ItemID && prev.EvidenceID > current.EvidenceID) {
			t.Fatalf("tags must be stably sorted: %+v then %+v", prev, current)
		}
	}
	for index := 1; index < len(result.Items); index++ {
		if result.Items[index-1].Tag == result.Items[index].Tag &&
			result.Items[index-1].ItemID == result.Items[index].ItemID &&
			result.Items[index-1].EvidenceID == result.Items[index].EvidenceID {
			t.Fatalf("duplicate tag key remained: %+v", result.Items[index])
		}
	}
	roleTags := 0
	for _, item := range result.Items {
		if item.Category == "role" && item.Tag == "需求方" && item.ItemID == "item-buyer" {
			roleTags++
		}
	}
	if roleTags != 1 {
		t.Fatalf("role tag must appear once per item evidence: %d", roleTags)
	}
	price := seen["CNY 6000-8000/项目|item-buyer|ev-1"]
	if price.Category != "price" {
		t.Fatalf("structured price summary tag missing: %+v", result.Items)
	}
}

func TestBuildSupplyChainCustomerTagsReturnsEmptySliceForNoVisibleItems(t *testing.T) {
	result := BuildSupplyChainCustomerTags("customer-empty", nil)
	if result.CustomerID != "customer-empty" || result.Items == nil || len(result.Items) != 0 || result.Total != 0 {
		t.Fatalf("empty inventory must return empty array: %+v", result)
	}
}

func TestBuildSupplyChainCustomerTagsSelectsEvidenceBySupportedField(t *testing.T) {
	items := []SupplyChainQueryProjectedItem{{
		SupplyChainQueryProjectedSide: SupplyChainQueryProjectedSide{
			ItemID: "item-multi", CustomerID: "customer-jia", Role: SupplyChainQueryRoleBuyer,
			SourceAccountID: "account-a", Title: "上海英语家教需求", ProductServiceType: "家教服务",
			ItemRevision: 1, Specification: "小学英语", Location: "上海浦东", Price: "预算260元",
			PriceMin: "260", PriceMax: "260", Currency: "CNY", Unit: "小时",
			Evidence: []SupplyChainQueryProjectedEvidence{
				{EvidenceID: "ev-title", SourceType: "system_message", SupportedField: "title", Excerpt: "需要上海英语家教"},
				{EvidenceID: "ev-price", SourceType: "system_message", SupportedField: "price", Excerpt: "预算260元每小时", SessionID: "sess-price", MessageID: "msg-price", AuthorID: "author-price", AuthorName: "家长林"},
				{EvidenceID: "ev-location", SourceType: "system_message", SupportedField: "location_remote", Excerpt: "上海浦东线下", SessionID: "sess-loc", MessageID: "msg-loc"},
				{EvidenceID: "ev-spec", SourceType: "system_message", SupportedField: "specifications.科目", Excerpt: "小学英语", SessionID: "sess-spec", MessageID: "msg-spec"},
			},
		},
	}}
	result := BuildSupplyChainCustomerTags("customer-jia", items)
	byCategory := map[string]SupplyChainCustomerTag{}
	for _, item := range result.Items {
		byCategory[item.Category] = item
	}
	if byCategory["price"].EvidenceID != "ev-price" || byCategory["price"].MessageID != "msg-price" || byCategory["price"].AuthorName != "家长林" {
		t.Fatalf("price tag must use price evidence: %+v", byCategory["price"])
	}
	if byCategory["location"].EvidenceID != "ev-location" {
		t.Fatalf("location tag must use location evidence: %+v", byCategory["location"])
	}
	if byCategory["specification"].EvidenceID != "ev-spec" {
		t.Fatalf("specification tag must use specification evidence: %+v", byCategory["specification"])
	}
	if byCategory["title"].EvidenceID != "ev-title" {
		t.Fatalf("title tag must use title evidence: %+v", byCategory["title"])
	}
}
