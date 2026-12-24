package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func followupTestSource(id uint, content, conversation string) model.MessageHub {
	occurred := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	return model.MessageHub{
		ID: id, TenantID: 18, GroupCode: "personal_wx", AccountID: "47",
		ConversationID: conversation, SenderID: "customer-1", SenderName: "测试客户",
		Direction: "inbound", Content: content, SentAt: occurred, OccurredAt: &occurred,
	}
}

func followupModelItem(title, description, price string, quote string, refs ...string) SupplyChainExtractionModelItem {
	ev := func(field, q, ref string) SupplyChainExtractionModelEvidence {
		return SupplyChainExtractionModelEvidence{Field: field, Quote: q, MessageRef: ref}
	}
	ref := refs[0]
	item := SupplyChainExtractionModelItem{
		Title: title, ProductServiceType: title, Description: description, UtteranceKind: "active_need",
		AssociationIntent: "create_new",
		Evidence: []SupplyChainExtractionModelEvidence{
			ev("title", title, ref), ev("product_service_type", title, ref), ev("description", quote, ref),
		},
	}
	if price != "" {
		item.Price = price
		item.Evidence = append(item.Evidence, ev("price", price, ref))
	}
	for _, extra := range refs[1:] {
		if price != "" {
			item.Evidence = append(item.Evidence, ev("price", price, extra))
		}
	}
	return item
}

func TestSupplyChainAssociationTitleAndTopicMatching(t *testing.T) {
	if !supplyChainTitleMatches("上海美业短视频剪辑", "上海美业短视频剪辑20条") {
		t.Fatal("short and detailed clip titles should match")
	}
	if supplyChainTitleMatches("上海美业抖音信息流投放", "上海美业短视频剪辑") {
		t.Fatal("distinct services must not match")
	}
	if !supplyChainTitleMatches("上海浦东小学英语一对一家教（价格更正）", "上海浦东小学英语一对一家教") {
		t.Fatal("correction suffix must not block title match")
	}
	if !supplyChainSourceTopicTitleMatch("刚才剪辑预算说错了，改成2800元", "上海美业短视频剪辑20条") {
		t.Fatal("clip correction clause should target clip item")
	}
	if supplyChainSourceTopicTitleMatch("刚才剪辑预算说错了，改成2800元", "上海美业抖音信息流投放") {
		t.Fatal("clip correction clause must not target flow item")
	}
	if !supplyChainSourceTopicTitleMatch("抖音投流已经找到了，剪辑还要", "上海美业抖音信息流投放") {
		t.Fatal("resolved clause should target flow item")
	}
	if supplyChainSourceTopicTitleMatch("抖音投流已经找到了，剪辑还要", "上海美业短视频剪辑20条") {
		t.Fatal("resolved clause must not target unrelated clip item")
	}
	if !supplyChainSourceAddsNewItem("另外还需要20条短视频剪辑") || supplyChainSourceAddsNewItem("孩子小学五年级，需要英语，每次2小时") {
		t.Fatal("new item markers must distinguish additional items from continuation details")
	}
}

func TestBuildSupplyChainTaskDraftsLinksFollowupWithoutModelIDs(t *testing.T) {
	ctx := context.Background()
	task := &model.SupplyChainTask{ID: "task-followup", TenantID: 18, SystemMessageID: 2, ChannelAccountID: "47"}
	old := followupTestSource(1, "提供上海浦东小学英语一对一家教，每周六上午，每次2小时，每小时240元。", "conv-1")
	correction := followupTestSource(2, "刚才上海浦东小学英语一对一家教报价写错了，改成每小时250元。", "conv-1")
	oldRef := "hub:1"
	newRef := "hub:2"
	existing := []SupplyChainExistingSemanticItem{{
		ItemID: "item-teacher", TenantID: 18, CustomerID: "customer-1", Role: model.SupplyChainRoleSeller,
		SourceAccountID: "47", Title: "上海浦东小学英语一对一家教", CurrentRevision: 1, Status: "active", ConversationID: "conv-1",
	}}
	oldItem := followupModelItem("上海浦东小学英语一对一家教", old.Content, "每小时240元", old.Content, oldRef)
	corrected := followupModelItem("上海浦东小学英语一对一家教", correction.Content, "每小时250元", correction.Content, newRef)
	drafts, failure := buildSupplyChainTaskDrafts(ctx, task, &correction, []model.MessageHub{old, correction}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{oldItem, corrected}}, existing)
	if failure != "" || len(drafts) != 1 {
		t.Fatalf("follow-up correction should keep only corrected draft: failure=%q drafts=%d", failure, len(drafts))
	}
	if drafts[0].AssociationAction != SupplyChainAssociationActionCorrectItem || drafts[0].LinkedItemID != "item-teacher" ||
		drafts[0].ExpectedRevision != 1 || drafts[0].Status != SupplyChainSemanticStatusReviewRequired {
		t.Fatalf("correction draft not linked safely: %+v", drafts[0])
	}

	continueSource := followupTestSource(2, "孩子小学五年级，需要英语，每次2小时，预算每小时260元，想找上海浦东小学英语一对一家教。", "conv-1")
	continueItem := followupModelItem("上海浦东小学英语一对一家教", continueSource.Content, "每小时260元", continueSource.Content, newRef)
	continueItem.AssociationIntent = "add_linked_item"
	drafts, failure = buildSupplyChainTaskDrafts(ctx, task, &continueSource, []model.MessageHub{old, continueSource}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{continueItem}}, existing)
	if failure != "" || len(drafts) != 1 {
		t.Fatalf("continuation draft failed: failure=%q drafts=%d", failure, len(drafts))
	}
	priceOnlySource := followupTestSource(2, "刚才价格写错了，改成每小时250元。", "conv-1")
	priceOnlyItem := SupplyChainExtractionModelItem{
		Title: "上海浦东小学英语一对一家教", ProductServiceType: "上海浦东小学英语一对一家教",
		Description: priceOnlySource.Content, Price: "每小时250元", AssociationIntent: "correct_item",
		Evidence: []SupplyChainExtractionModelEvidence{
			{Field: "title", Quote: "上海浦东小学英语一对一家教", MessageRef: "hub:1"},
			{Field: "product_service_type", Quote: "上海浦东小学英语一对一家教", MessageRef: "hub:1"},
			{Field: "description", Quote: priceOnlySource.Content, MessageRef: "hub:2"},
			{Field: "price", Quote: "每小时250元", MessageRef: "hub:2"},
		},
	}
	priceDrafts, priceFailure := buildSupplyChainTaskDrafts(ctx, task, &priceOnlySource, []model.MessageHub{old, priceOnlySource}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{priceOnlyItem}}, existing)
	if priceFailure != "" || len(priceDrafts) != 1 || priceDrafts[0].AssociationAction != SupplyChainAssociationActionCorrectItem ||
		priceDrafts[0].LinkedItemID != "item-teacher" || priceDrafts[0].ExpectedRevision != 1 ||
		priceDrafts[0].Status != SupplyChainSemanticStatusReviewRequired {
		t.Fatalf("generic price correction in single-item conversation must link review target: failure=%q drafts=%+v", priceFailure, priceDrafts)
	}
	if drafts[0].AssociationAction != SupplyChainAssociationActionContinueItem || drafts[0].LinkedItemID != "item-teacher" ||
		drafts[0].ExpectedRevision != 1 || drafts[0].Status != SupplyChainSemanticStatusActive {
		t.Fatalf("continuation draft not linked: %+v", drafts[0])
	}
	modelReviewItem := continueItem
	modelReviewItem.DesiredStatus = SupplyChainSemanticStatusReviewRequired
	modelReviewDrafts, modelReviewFailure := buildSupplyChainTaskDrafts(ctx, task, &continueSource, []model.MessageHub{old, continueSource}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{modelReviewItem}}, existing)
	if modelReviewFailure != "" || len(modelReviewDrafts) != 1 || modelReviewDrafts[0].Status != SupplyChainSemanticStatusReviewRequired {
		t.Fatalf("model review_required on continuation must not be activated: failure=%q drafts=%+v", modelReviewFailure, modelReviewDrafts)
	}
	reviewExisting := []SupplyChainExistingSemanticItem{existing[0]}
	reviewExisting[0].Status = SupplyChainSemanticStatusReviewRequired
	reviewDrafts, reviewFailure := buildSupplyChainTaskDrafts(ctx, task, &continueSource, []model.MessageHub{old, continueSource}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{continueItem}}, reviewExisting)
	if reviewFailure != "" || len(reviewDrafts) != 1 || reviewDrafts[0].Status != SupplyChainSemanticStatusReviewRequired ||
		reviewDrafts[0].AssociationAction != SupplyChainAssociationActionContinueItem {
		t.Fatalf("continuation of review item must stay review_required: failure=%q drafts=%+v", reviewFailure, reviewDrafts)
	}

	resolvedSource := followupTestSource(2, "抖音投流已经找到了，剪辑还要。", "conv-2")
	flowOld := followupTestSource(1, "我需要上海美业抖音信息流投放，预算5000元。", "conv-2")
	clipOld := followupTestSource(3, "另外需要上海美业短视频剪辑20条。", "conv-2")
	resolvedExisting := []SupplyChainExistingSemanticItem{
		{ItemID: "item-flow", TenantID: 18, CustomerID: "customer-1", Role: model.SupplyChainRoleBuyer, SourceAccountID: "47", Title: "上海美业抖音信息流投放", CurrentRevision: 2, Status: "active", ConversationID: "conv-2"},
		{ItemID: "item-clip", TenantID: 18, CustomerID: "customer-1", Role: model.SupplyChainRoleBuyer, SourceAccountID: "47", Title: "上海美业短视频剪辑20条", CurrentRevision: 2, Status: "active", ConversationID: "conv-2"},
	}
	flowDraft := followupModelItem("上海美业抖音信息流投放", flowOld.Content, "", flowOld.Content, "hub:1")
	clipDraft := followupModelItem("上海美业短视频剪辑20条", clipOld.Content, "", clipOld.Content, "hub:3")
	drafts, failure = buildSupplyChainTaskDrafts(ctx, task, &resolvedSource, []model.MessageHub{flowOld, resolvedSource, clipOld}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{flowDraft, clipDraft}, Sellers: []SupplyChainExtractionModelItem{}}, resolvedExisting)
	if failure != "" || len(drafts) != 1 {
		t.Fatalf("resolved follow-up should only update affected item: failure=%q drafts=%d", failure, len(drafts))
	}
	if drafts[0].LinkedItemID != "item-flow" || drafts[0].AssociationAction != SupplyChainAssociationActionCorrectItem ||
		drafts[0].Status != SupplyChainSemanticStatusFulfilled {
		t.Fatalf("resolved target wrong: %+v", drafts[0])
	}
}

func TestBuildSupplyChainTaskDraftsResolvesSingleConversationItemFromHistoryEcho(t *testing.T) {
	ctx := context.Background()
	task := &model.SupplyChainTask{ID: "task-resolve-single", TenantID: 18, SystemMessageID: 2, ChannelAccountID: "47"}
	old := followupTestSource(1, "带孩子找上海浦东初中数学一对一家教，每周六上午。", "conv-tutor")
	existing := []SupplyChainExistingSemanticItem{{
		ItemID: "item-tutor", TenantID: 18, CustomerID: "customer-1", Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "47", Title: "找上海浦东初中数学一对一家教", CurrentRevision: 2, Status: "active", ConversationID: "conv-tutor",
	}}
	cases := []struct {
		name   string
		text   string
		status string
	}{
		{name: "resolved", text: "数学老师已经找到了。", status: SupplyChainSemanticStatusFulfilled},
		{name: "withdrawn", text: "数学老师不需要了。", status: SupplyChainSemanticStatusWithdrawn},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := followupTestSource(2, tc.text, "conv-tutor")
			staleItem := followupModelItem("找上海浦东初中数学一对一家教", old.Content, "", old.Content, "hub:1")
			drafts, failure := buildSupplyChainTaskDrafts(ctx, task, &source, []model.MessageHub{old, source}, "model-v1",
				supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{staleItem}, Sellers: []SupplyChainExtractionModelItem{}}, existing)
			if failure != "" || len(drafts) != 1 {
				t.Fatalf("single conversation resolution failed: failure=%q drafts=%d", failure, len(drafts))
			}
			if drafts[0].LinkedItemID != "item-tutor" || drafts[0].AssociationAction != SupplyChainAssociationActionCorrectItem ||
				drafts[0].ExpectedRevision != 2 || drafts[0].Status != tc.status {
				t.Fatalf("resolution draft wrong: %+v", drafts[0])
			}
		})
	}
	ambiguous := []SupplyChainExistingSemanticItem{
		existing[0],
		{ItemID: "item-english", TenantID: 18, CustomerID: "customer-1", Role: model.SupplyChainRoleBuyer, SourceAccountID: "47", Title: "找上海浦东初中英语一对一家教", CurrentRevision: 1, Status: "active", ConversationID: "conv-tutor"},
	}
	ambiguousSource := followupTestSource(2, "老师已经找到了。", "conv-tutor")
	staleItem := followupModelItem("找上海浦东初中数学一对一家教", old.Content, "", old.Content, "hub:1")
	drafts, failure := buildSupplyChainTaskDrafts(ctx, task, &ambiguousSource, []model.MessageHub{old, ambiguousSource}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{staleItem}, Sellers: []SupplyChainExtractionModelItem{}}, ambiguous)
	if failure != "" {
		t.Fatalf("ambiguous resolution should fail closed without build failure: %q", failure)
	}
	for _, draft := range drafts {
		if draft.Status == SupplyChainSemanticStatusFulfilled || draft.AssociationAction == SupplyChainAssociationActionCorrectItem {
			t.Fatalf("ambiguous resolution must not update an item: %+v", draft)
		}
	}
}

func TestBuildSupplyChainTaskDraftsContinuesUniqueConversationItemWithRelatedTitle(t *testing.T) {
	ctx := context.Background()
	task := &model.SupplyChainTask{ID: "task-continue-related", TenantID: 18, SystemMessageID: 2, ChannelAccountID: "47"}
	old := followupTestSource(1, "给孩子找上海浦东初中数学一对一家教，每周六上午。", "conv-tutor-related")
	source := followupTestSource(2, "孩子初二，需要上海浦东数学一对一家教，每次2小时，预算每小时220元，12月27日开始。", "conv-tutor-related")
	existing := []SupplyChainExistingSemanticItem{{
		ItemID: "item-tutor", TenantID: 18, CustomerID: "customer-1", Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "47", Title: "找上海浦东初中数学一对一家教", CurrentRevision: 1, Status: "active", ConversationID: "conv-tutor-related",
	}}
	item := followupModelItem("上海浦东初二数学一对一家教需求", source.Content, "每小时220元", source.Content, "hub:2")
	item.Evidence[0].Quote = "上海浦东数学一对一家教"
	item.Evidence[1].Quote = "上海浦东数学一对一家教"
	drafts, failure := buildSupplyChainTaskDrafts(ctx, task, &source, []model.MessageHub{old, source}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{item}, Sellers: []SupplyChainExtractionModelItem{}}, existing)
	if failure != "" || len(drafts) != 1 {
		t.Fatalf("related continuation failed: failure=%q drafts=%d", failure, len(drafts))
	}
	if drafts[0].LinkedItemID != "item-tutor" || drafts[0].ExpectedRevision != 1 ||
		drafts[0].AssociationAction != SupplyChainAssociationActionContinueItem || drafts[0].Status != SupplyChainSemanticStatusActive {
		t.Fatalf("related continuation not linked: %+v", drafts[0])
	}

	unrelatedSource := followupTestSource(2, "需要上海浦东钟表维修上门服务，每次320元，周末可以上门。", "conv-tutor-related")
	unrelatedItem := followupModelItem("上海浦东钟表维修上门服务", unrelatedSource.Content, "每次320元", unrelatedSource.Content, "hub:2")
	unrelatedDrafts, unrelatedFailure := buildSupplyChainTaskDrafts(ctx, task, &unrelatedSource, []model.MessageHub{old, unrelatedSource}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{unrelatedItem}, Sellers: []SupplyChainExtractionModelItem{}}, existing)
	if unrelatedFailure != "" || len(unrelatedDrafts) != 1 {
		t.Fatalf("unrelated new demand failed: failure=%q drafts=%d", unrelatedFailure, len(unrelatedDrafts))
	}
	if unrelatedDrafts[0].LinkedItemID != "" || unrelatedDrafts[0].AssociationAction == SupplyChainAssociationActionContinueItem ||
		unrelatedDrafts[0].AssociationAction == SupplyChainAssociationActionCorrectItem {
		t.Fatalf("unrelated new demand must not link to tutoring item: %+v", unrelatedDrafts[0])
	}

	additionalSource := followupTestSource(2, "另外再找上海浦东初二数学一对一家教，预算每小时230元。", "conv-tutor-related")
	additionalItem := followupModelItem("上海浦东初二数学一对一家教需求", additionalSource.Content, "每小时230元", additionalSource.Content, "hub:2")
	additionalItem.Evidence[0].Quote = "上海浦东初二数学一对一家教"
	additionalItem.Evidence[1].Quote = "上海浦东初二数学一对一家教"
	additionalDrafts, additionalFailure := buildSupplyChainTaskDrafts(ctx, task, &additionalSource, []model.MessageHub{old, additionalSource}, "model-v1",
		supplyChainExtractionResultPayload{Buyers: []SupplyChainExtractionModelItem{additionalItem}, Sellers: []SupplyChainExtractionModelItem{}}, existing)
	if additionalFailure != "" || len(additionalDrafts) != 1 {
		t.Fatalf("additional demand failed: failure=%q drafts=%d", additionalFailure, len(additionalDrafts))
	}
	if additionalDrafts[0].LinkedItemID != "" || additionalDrafts[0].AssociationAction == SupplyChainAssociationActionContinueItem ||
		additionalDrafts[0].AssociationAction == SupplyChainAssociationActionCorrectItem {
		t.Fatalf("explicit additional item must not continue existing tutoring item: %+v", additionalDrafts[0])
	}
}
