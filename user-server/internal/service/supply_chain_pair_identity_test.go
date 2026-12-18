package service

import "testing"

func TestNormalizeSupplyChainPairIdentity_IsIndependentOfInputDirection(t *testing.T) {
	buyer := SupplyChainPairItemIdentity{TenantID: 71, ItemID: "buyer-item", Role: "buyer", Revision: 3}
	seller := SupplyChainPairItemIdentity{TenantID: 71, ItemID: "seller-item", Role: "seller", Revision: 8}

	buyerFirst, err := NormalizeSupplyChainPairIdentity(buyer, seller)
	if err != nil {
		t.Fatalf("正向输入应生成规范配对身份，实际错误：%v", err)
	}
	sellerFirst, err := NormalizeSupplyChainPairIdentity(seller, buyer)
	if err != nil {
		t.Fatalf("反向输入应生成规范配对身份，实际错误：%v", err)
	}
	if buyerFirst != sellerFirst {
		t.Fatalf("反向输入的规范身份应相同，正向为 %+v，反向为 %+v", buyerFirst, sellerFirst)
	}
	if buyerFirst.TenantID != 71 || buyerFirst.BuyerItemID != "buyer-item" || buyerFirst.BuyerRevision != 3 || buyerFirst.SellerItemID != "seller-item" || buyerFirst.SellerRevision != 8 || buyerFirst.ID == "" {
		t.Fatalf("规范身份应按角色保留租户、条目和修订，实际为 %+v", buyerFirst)
	}
}

func TestNormalizeSupplyChainPairIdentity_RejectsInvalidItems(t *testing.T) {
	validBuyer := SupplyChainPairItemIdentity{TenantID: 71, ItemID: "buyer-item", Role: "buyer", Revision: 3}
	validSeller := SupplyChainPairItemIdentity{TenantID: 71, ItemID: "seller-item", Role: "seller", Revision: 8}
	tests := []struct {
		name   string
		first  SupplyChainPairItemIdentity
		second SupplyChainPairItemIdentity
	}{
		{name: "missing tenant", first: SupplyChainPairItemIdentity{ItemID: "buyer-item", Role: "buyer", Revision: 1}, second: validSeller},
		{name: "missing item", first: SupplyChainPairItemIdentity{TenantID: 71, Role: "buyer", Revision: 1}, second: validSeller},
		{name: "cross tenant", first: validBuyer, second: SupplyChainPairItemIdentity{TenantID: 72, ItemID: "seller-item", Role: "seller", Revision: 1}},
		{name: "invalid role", first: SupplyChainPairItemIdentity{TenantID: 71, ItemID: "buyer-item", Role: "supplier", Revision: 1}, second: validSeller},
		{name: "same role", first: validBuyer, second: SupplyChainPairItemIdentity{TenantID: 71, ItemID: "seller-item", Role: "buyer", Revision: 1}},
		{name: "self pairing", first: validBuyer, second: SupplyChainPairItemIdentity{TenantID: 71, ItemID: "buyer-item", Role: "seller", Revision: 1}},
		{name: "zero revision", first: SupplyChainPairItemIdentity{TenantID: 71, ItemID: "buyer-item", Role: "buyer"}, second: validSeller},
		{name: "negative revision", first: SupplyChainPairItemIdentity{TenantID: 71, ItemID: "buyer-item", Role: "buyer", Revision: -1}, second: validSeller},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NormalizeSupplyChainPairIdentity(test.first, test.second); err == nil {
				t.Fatalf("非法配对输入应被拒绝")
			}
		})
	}
}

func TestNormalizeSupplyChainPairIdentity_ChangesWhenRevisionChanges(t *testing.T) {
	buyer := SupplyChainPairItemIdentity{TenantID: 71, ItemID: "buyer-item", Role: "buyer", Revision: 3}
	seller := SupplyChainPairItemIdentity{TenantID: 71, ItemID: "seller-item", Role: "seller", Revision: 8}
	initial, err := NormalizeSupplyChainPairIdentity(buyer, seller)
	if err != nil {
		t.Fatalf("有效配对应生成规范身份，实际错误：%v", err)
	}
	buyer.Revision++
	updated, err := NormalizeSupplyChainPairIdentity(buyer, seller)
	if err != nil {
		t.Fatalf("有效修订应生成规范身份，实际错误：%v", err)
	}
	if initial.ID == updated.ID {
		t.Fatalf("买方修订变化后配对身份应变化，初始值与更新值均为 %q", initial.ID)
	}
}
