package service

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestSupplyChainNotificationProjectionShowsFullViewWithBothCurrentAuthorizations(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-both",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
			{GroupID: "group-d", Version: 5, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
	}}

	views, err := ProjectSupplyChainNotification(input)
	if err != nil {
		t.Fatalf("双方当前授权有效时应生成通知投影，得到错误 %v", err)
	}
	if len(views) != 1 || views[0].Kind != SupplyChainNotificationFullView {
		t.Fatalf("双方有权成员应收到完整视图，得到 %#v", views)
	}
	if views[0].EventID != "event-1" || views[0].Buyer.CustomerName != "买方甲" || views[0].Seller.CustomerName != "卖方乙" ||
		views[0].Buyer.Sources[0].MessageID != "message-buyer" || views[0].Seller.Sources[0].Excerpt != "卖方原话" {
		t.Fatalf("完整视图应包含事件关联、双方经授权摘要和来源引用，得到 %#v", views[0])
	}
	if views[0].EventStatus != "notified" || views[0].EventViewLevel != "full" || views[0].TemplateVersion != 1 ||
		views[0].GroupVersion != 5 || views[0].PairID != "pair-1" || views[0].PairStatus != "notified" ||
		views[0].FitClass != "fit" || views[0].QualificationJSON != `{"hard":"pass"}` || views[0].PriceReason != "预算内" ||
		views[0].MatchScopeID != "scope-1" || views[0].MatchScopeVersion != 2 {
		t.Fatalf("完整视图应包含事件/配对元数据，得到 %#v", views[0])
	}
	buyerSource := views[0].Buyer.Sources[0]
	if buyerSource.EvidenceID != "evidence-buyer-1" || buyerSource.AccountID != "account-a" ||
		buyerSource.SourceType != "system_message" || buyerSource.AuthorID != "author-buyer" ||
		buyerSource.ContentHash != "hash-buyer-1" || buyerSource.SupportedField != "title" ||
		buyerSource.OccurredAt.IsZero() || buyerSource.Excerpt != "买方原话" ||
		views[0].Buyer.ItemStatus != "active" || views[0].Buyer.Historical {
		t.Fatalf("完整视图应保留来源字段和侧状态，得到 %#v", views[0].Buyer)
	}
}

func TestSupplyChainNotificationProjectionShowsFullViewWhenOneGroupCoversBothSides(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Baseline.BuyerGroupID = "group-shared"
	input.Baseline.SellerGroupID = "group-shared"
	input.Baseline.BuyerGroupVersion = 7
	input.Baseline.SellerGroupVersion = 7
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-shared-group",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-shared", Version: 7, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
	}}

	views, err := ProjectSupplyChainNotification(input)
	if err != nil {
		t.Fatalf("同一通知组同时覆盖双方账号时应允许完整投影，得到错误 %v", err)
	}
	if len(views) != 1 || views[0].Kind != SupplyChainNotificationFullView {
		t.Fatalf("共享账号组且具备双方对象和来源权限的成员应收到完整视图，得到 %#v", views)
	}
}

func TestSupplyChainNotificationProjectionRejectsOneGroupWithConflictingVersions(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Baseline.BuyerGroupID = "group-shared"
	input.Baseline.SellerGroupID = "group-shared"
	input.Baseline.BuyerGroupVersion = 7
	input.Baseline.SellerGroupVersion = 8
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-shared-group",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-shared", Version: 7, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
	}}

	views, err := ProjectSupplyChainNotification(input)
	if !errors.Is(err, ErrSupplyChainNotificationAuthorizationUnproven) || views != nil {
		t.Fatalf("同一通知组版本冲突时必须拒绝投影，得到 views=%#v error=%v", views, err)
	}
}

func TestSupplyChainNotificationProjectionKeepsSingleSideViewGeneric(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Recipients = []SupplyChainNotificationRecipientProof{
		{
			TenantID: 71, RecipientID: "employee-a",
			GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
				{GroupID: "group-a", Version: 3, Current: true},
			},
			Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
			Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{false}),
		},
		{
			TenantID: 71, RecipientID: "employee-d",
			GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
				{GroupID: "group-d", Version: 5, Current: true},
			},
			Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{false, false}),
			Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
		},
	}

	views, err := ProjectSupplyChainNotification(input)
	if err != nil {
		t.Fatalf("单侧当前组成员应得到安全待办，得到错误 %v", err)
	}
	if len(views) != 2 || views[0].Kind != SupplyChainNotificationSafeTaskView || views[1].Kind != SupplyChainNotificationSafeTaskView {
		t.Fatalf("单侧成员只能收到安全待办，得到 %#v", views)
	}
	if !reflect.DeepEqual(views[0].Task, views[1].Task) || views[0].Task != "有一条新的供需线索待处理" {
		t.Fatalf("单侧待办不得随匹配内容或对侧数据变化，得到 %#v", views)
	}
	for _, view := range views {
		if view.Buyer != nil || view.Seller != nil || view.MatchExists != nil || view.MatchCount != nil ||
			view.EventStatus != "" || view.EventViewLevel != "" || view.TemplateVersion != 0 || view.GroupVersion != 0 ||
			view.PairID != "" || view.PairStatus != "" || view.FitClass != "" || view.QualificationJSON != "" ||
			view.PriceReason != "" || view.MatchScopeID != "" || view.MatchScopeVersion != 0 {
			t.Fatalf("单侧待办不得暴露任一侧内容、元数据、匹配存在性或数量，得到 %#v", view)
		}
	}
}

func TestSupplyChainNotificationProjectionDoesNotTreatGroupMembershipAsSourceAccess(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-both-groups",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
			{GroupID: "group-d", Version: 5, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{false}),
	}}

	views, err := ProjectSupplyChainNotification(input)
	if err != nil {
		t.Fatalf("可证明单侧通知资格时应降级为安全待办，得到错误 %v", err)
	}
	if len(views) != 1 || views[0].Kind != SupplyChainNotificationSafeTaskView || views[0].Buyer != nil || views[0].Seller != nil {
		t.Fatalf("双组成员的身份不能替代逐来源权限，得到 %#v", views)
	}
}

func TestSupplyChainNotificationProjectionRequiresBothGroupsForFullView(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-one-group",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
	}}

	views, err := ProjectSupplyChainNotification(input)
	if err != nil {
		t.Fatalf("当前单组成员应收到安全待办，得到错误 %v", err)
	}
	if len(views) != 1 || views[0].Kind != SupplyChainNotificationSafeTaskView {
		t.Fatalf("仅一侧账号授权通知组成员不得收到完整视图，得到 %#v", views)
	}
}

func TestSupplyChainNotificationProjectionBindsSourceProofToExactSourceIdentity(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	buyerProof := supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true})
	buyerProof.Sources[0], buyerProof.Sources[1] = buyerProof.Sources[1], buyerProof.Sources[0]
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-both-groups",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
			{GroupID: "group-d", Version: 5, Current: true},
		},
		Buyer:  buyerProof,
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
	}}

	views, err := ProjectSupplyChainNotification(input)
	if err != nil {
		t.Fatalf("来源证明顺序不匹配时应降级而非输出完整视图，得到错误 %v", err)
	}
	if len(views) != 1 || views[0].Kind != SupplyChainNotificationSafeTaskView {
		t.Fatalf("来源证明必须绑定会话和消息身份，不能按序号串用，得到 %#v", views)
	}
}

func TestSupplyChainNotificationProjectionBindsSourceProofToExactAccountAndAuthor(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Buyer.Sources = []SupplyChainNotificationSourceSummary{
		{EvidenceID: "evidence-buyer-1", AccountID: "account-a", SourceType: "system_message", SessionID: "session-buyer", MessageID: "message-buyer", AuthorID: "author-buyer", Excerpt: "买方原话"},
		{EvidenceID: "evidence-buyer-2", AccountID: "account-a", SourceType: "system_message", SessionID: "session-buyer", MessageID: "message-buyer-2", AuthorID: "author-other", Excerpt: "买方补充"},
	}
	for index := range input.Buyer.Sources {
		input.Buyer.Sources[index].OccurredAt = time.Date(2026, 12, 18, 9, index, 0, 0, time.UTC)
		input.Buyer.Sources[index].ContentHash = "hash-buyer"
		input.Buyer.Sources[index].SupportedField = "title"
	}
	buyerProof := supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true})
	buyerProof.Sources[1].AuthorID = "author-swapped"
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-both-groups",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
			{GroupID: "group-d", Version: 5, Current: true},
		},
		Buyer:  buyerProof,
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
	}}

	views, err := ProjectSupplyChainNotification(input)
	if err != nil {
		t.Fatalf("来源作者证明不匹配时应降级为安全待办，得到错误 %v", err)
	}
	if len(views) != 1 || views[0].Kind != SupplyChainNotificationSafeTaskView {
		t.Fatalf("来源证明必须绑定账号、会话、消息和作者，不能只按消息匹配，得到 %#v", views)
	}
}

func TestSupplyChainNotificationProjectionAllowsHistoricalSideWithoutPriceInFullView(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Seller.Price = ""
	input.Seller.ItemStatus = "archived"
	input.Seller.Historical = true
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-both",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
			{GroupID: "group-d", Version: 5, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
	}}

	views, err := ProjectSupplyChainNotification(input)
	if err != nil {
		t.Fatalf("历史修订无价格时应允许完整投影，得到错误 %v", err)
	}
	if len(views) != 1 || views[0].Kind != SupplyChainNotificationFullView || views[0].Seller == nil ||
		views[0].Seller.Price != "" || views[0].Seller.ItemStatus != "archived" || !views[0].Seller.Historical {
		t.Fatalf("历史修订侧信息应保留且可读，得到 %#v", views)
	}
}

func TestSupplyChainNotificationProjectionRejectsCrossTenantInput(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Buyer.TenantID = input.Baseline.TenantID + 1
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: input.Baseline.TenantID, RecipientID: "employee-both",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
			{GroupID: "group-d", Version: 5, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{true}),
	}}
	views, err := ProjectSupplyChainNotification(input)
	if !errors.Is(err, ErrSupplyChainNotificationAuthorizationUnproven) || views != nil {
		t.Fatalf("跨租户侧摘要必须被拒绝，得到 views=%#v error=%v", views, err)
	}

	input = supplyChainNotificationProjectionFixture()
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: input.Baseline.TenantID + 1, RecipientID: "employee-wrong-tenant",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{false}),
	}}
	views, err = ProjectSupplyChainNotification(input)
	if !errors.Is(err, ErrSupplyChainNotificationAuthorizationUnproven) || views != nil {
		t.Fatalf("收件人租户不匹配必须被拒绝，得到 views=%#v error=%v", views, err)
	}
}

func TestSupplyChainNotificationProjectionRejectsDuplicateRecipients(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	recipient := SupplyChainNotificationRecipientProof{
		TenantID: 71, RecipientID: "employee-duplicate",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
		},
		Buyer:  supplyChainNotificationVisibilityProof(input.Buyer, []bool{true, true}),
		Seller: supplyChainNotificationVisibilityProof(input.Seller, []bool{false}),
	}
	input.Recipients = []SupplyChainNotificationRecipientProof{recipient, recipient}
	views, err := ProjectSupplyChainNotification(input)
	if !errors.Is(err, ErrSupplyChainNotificationAuthorizationUnproven) || views != nil {
		t.Fatalf("重复收件人证明必须被拒绝，得到 views=%#v error=%v", views, err)
	}
}

func TestSupplyChainNotificationProjectionRejectsUnprovableRecipientWithoutViews(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-revoked",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 2, Current: false},
		},
	}}

	views, err := ProjectSupplyChainNotification(input)
	if !errors.Is(err, ErrSupplyChainNotificationAuthorizationUnproven) || views != nil {
		t.Fatalf("无法证明当前组成员资格时必须整体拒绝且不返回视图，得到 views=%#v error=%v", views, err)
	}
}

func TestSupplyChainNotificationProjectionRejectsMissingProofInsteadOfGuessing(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	input.Recipients = []SupplyChainNotificationRecipientProof{{
		TenantID: 71, RecipientID: "employee-a",
		GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
			{GroupID: "group-a", Version: 3, Current: true},
		},
	}}

	views, err := ProjectSupplyChainNotification(input)
	if !errors.Is(err, ErrSupplyChainNotificationAuthorizationUnproven) || views != nil {
		t.Fatalf("单侧权限证明缺少可见性判据时必须拒绝而非猜测，得到 views=%#v error=%v", views, err)
	}
}

func TestSupplyChainNotificationProjectionRejectsMissingRecipientSet(t *testing.T) {
	input := supplyChainNotificationProjectionFixture()
	views, err := ProjectSupplyChainNotification(input)
	if !errors.Is(err, ErrSupplyChainNotificationAuthorizationUnproven) || views != nil {
		t.Fatalf("缺少显式收件人证明时必须拒绝且不返回视图，得到 views=%#v error=%v", views, err)
	}
}

func supplyChainNotificationProjectionFixture() SupplyChainNotificationProjectionInput {
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	return SupplyChainNotificationProjectionInput{
		Baseline:          SupplyChainNotificationBaseline{TenantID: 71, EventID: "event-1", BuyerGroupID: "group-a", BuyerGroupVersion: 3, SellerGroupID: "group-d", SellerGroupVersion: 5},
		EventStatus:       "notified",
		EventViewLevel:    "full",
		TemplateVersion:   1,
		GroupVersion:      5,
		PairID:            "pair-1",
		PairStatus:        "notified",
		FitClass:          "fit",
		QualificationJSON: `{"hard":"pass"}`,
		PriceReason:       "预算内",
		MatchScopeID:      "scope-1",
		MatchScopeVersion: 2,
		Buyer: SupplyChainNotificationSideSummary{
			TenantID: 71, CustomerID: "customer-buyer", CustomerName: "买方甲", Channel: "微信", AccountID: "account-a", AccountName: "买方账号", Role: "buyer", ItemID: "item-buyer", ItemName: "投流服务",
			Specification: "上海美业抖音", Price: "预算8000元/项目", TimeLocation: "12月21日上海", ItemStatus: "active",
			Sources: []SupplyChainNotificationSourceSummary{
				{EvidenceID: "evidence-buyer-1", AccountID: "account-a", SourceType: "system_message", SessionID: "session-buyer", MessageID: "message-buyer", AuthorID: "author-buyer", OccurredAt: occurred, ContentHash: "hash-buyer-1", SupportedField: "title", Excerpt: "买方原话"},
				{EvidenceID: "evidence-buyer-2", AccountID: "account-a", SourceType: "system_message", SessionID: "session-buyer", MessageID: "message-buyer-2", AuthorID: "author-buyer", OccurredAt: occurred.Add(time.Minute), ContentHash: "hash-buyer-2", SupportedField: "price", Excerpt: "买方补充"},
			},
		},
		Seller: SupplyChainNotificationSideSummary{
			TenantID: 71, CustomerID: "customer-seller", CustomerName: "卖方乙", Channel: "微信", AccountID: "account-d", AccountName: "卖方账号", Role: "seller", ItemID: "item-seller", ItemName: "投流服务",
			Specification: "上海美业抖音", Price: "报价7000元/项目", TimeLocation: "12月20日上海", ItemStatus: "paused",
			Historical: true,
			Sources:    []SupplyChainNotificationSourceSummary{{EvidenceID: "evidence-seller-1", AccountID: "account-d", SourceType: "system_message", SessionID: "session-seller", MessageID: "message-seller", AuthorID: "author-seller", OccurredAt: occurred, ContentHash: "hash-seller-1", SupportedField: "title", Excerpt: "卖方原话"}},
		},
	}
}

func supplyChainNotificationVisibilityProof(side SupplyChainNotificationSideSummary, visible []bool) SupplyChainNotificationObjectVisibilityProof {
	proof := SupplyChainNotificationObjectVisibilityProof{
		Proven:   true,
		TenantID: side.TenantID,
		Customer: visible != nil && len(visible) > 0 && supplyChainNotificationAnyTrue(visible),
		Item:     visible != nil && len(visible) > 0 && supplyChainNotificationAnyTrue(visible),
		Sources:  make([]SupplyChainNotificationSourceVisibilityProof, len(side.Sources)),
	}
	for index, source := range side.Sources {
		sourceVisible := index < len(visible) && visible[index]
		proof.Sources[index] = SupplyChainNotificationSourceVisibilityProof{
			EvidenceID:      source.EvidenceID,
			AccountID:       source.AccountID,
			SourceType:      source.SourceType,
			SessionID:       source.SessionID,
			MessageID:       source.MessageID,
			ExternalEventID: source.ExternalEventID,
			AuthorID:        source.AuthorID,
			Visible:         sourceVisible,
		}
	}
	return proof
}

func supplyChainNotificationAnyTrue(values []bool) bool {
	for _, value := range values {
		if value {
			return true
		}
	}
	return false
}
