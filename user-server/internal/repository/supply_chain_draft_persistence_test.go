package repository_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainDraftRepository_SavesItemRevisionAndEvidenceAtomically(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	createSupplyChainDraftTask(t, database, 71, "task-809", 809, "17")
	draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-809", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 809, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
		Title:      "合金部件采购", ProductServiceType: "合金部件", Description: "需要一百件合金部件",
		Specifications: map[string]string{"材质": "合金"}, Price: "面议", TimeWindow: "下月",
		Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}, {Field: "description", Quote: "需要一百件合金部件"}},
	})

	item, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft)
	if err != nil {
		t.Fatalf("保存材料草稿失败: %v", err)
	}
	if item.TenantID != 71 || item.CustomerID != "customer-23" || item.Role != model.SupplyChainRoleBuyer || item.Status != "review_required" || item.CurrentRevision != 1 {
		t.Fatalf("材料主项事实或复核状态错误: %+v", item)
	}
	var revisions []model.SupplyChainItemRevision
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND item_id = ?", 71, item.ID).Find(&revisions).Error; err != nil || len(revisions) != 1 {
		t.Fatalf("期望一条修订记录，数量=%d err=%v", len(revisions), err)
	}
	if revisions[0].Title != draft.Title || revisions[0].ProductServiceType != draft.ProductServiceType || revisions[0].Description != draft.Description ||
		!sameJSON(revisions[0].PriceJSON, `{"raw":"面议","kind":"negotiable","status":"negotiable","tax_included":"unknown"}`) ||
		!sameJSON(revisions[0].TimeWindowJSON, `{"raw":"下月","unknown":true}`) || !sameJSON(revisions[0].SpecificationsJSON, `{"材质":"合金"}`) ||
		!sameJSON(revisions[0].QuantityDeliveryJSON, `{}`) || !sameJSON(revisions[0].LocationRemoteJSON, `{}`) || revisions[0].ContentHash == "" ||
		revisions[0].ExtractionTaskID != draft.TaskID || revisions[0].ModelVersion != draft.ModelVersion || revisions[0].StatusReason != "normalized_review_required" || revisions[0].ManualSource != "" {
		t.Fatalf("修订记录未保留材料事实或正式来源元数据: %+v", revisions[0])
	}
	var evidence []model.SupplyChainItemEvidence
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND item_id = ?", 71, item.ID).Find(&evidence).Error; err != nil || len(evidence) != len(draft.Evidence) {
		t.Fatalf("期望完整保留字段证据，数量=%d err=%v", len(evidence), err)
	}
	for _, evidenceRow := range evidence {
		if evidenceRow.ItemRevision != 1 || evidenceRow.SourceType != "system_message" || evidenceRow.ChannelAccountID != draft.SourceAccountID ||
			evidenceRow.ConversationID != draft.ConversationID || evidenceRow.SystemMessageID != draft.SystemMessageID ||
			evidenceRow.AuthorID != draft.SenderID || !evidenceRow.OccurredAt.Equal(draft.OccurredAt) || evidenceRow.ContentHash == "" ||
			evidenceRow.ExternalEventID != "" {
			t.Fatalf("证据来源身份或时间未保留: %+v", evidenceRow)
		}
	}
	invalidEvidence := evidence[0]
	invalidEvidence.ID = "invalid-taxonomy-" + item.ID
	invalidEvidence.SourceType = "message_hub"
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Create(&invalidEvidence).Error; err == nil {
		t.Fatal("供应链迁移 CHECK 必须拒绝非正式来源类型 message_hub")
	}
	var facts []model.SupplyChainKnowledgeFact
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND item_id = ?", 71, item.ID).Find(&facts).Error; err != nil || len(facts) != len(draft.Evidence) {
		t.Fatalf("期望每条证据对应一条客户知识事实，数量=%d err=%v", len(facts), err)
	}
	for _, fact := range facts {
		if fact.ItemRevision != 1 || fact.CustomerID != draft.CustomerID || fact.SourceType != "system_message" || fact.Value == "" {
			t.Fatalf("客户知识事实未保留来源与修订关联: %+v", fact)
		}
	}
	var projectionEvents []model.SupplyChainProjectionEvent
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND status = ?", 71, "pending").Find(&projectionEvents).Error; err != nil || len(projectionEvents) != 2 {
		t.Fatalf("期望同一事务生成条目索引和画像投影待办，数量=%d err=%v", len(projectionEvents), err)
	}
	eventKinds := map[string]bool{}
	for _, event := range projectionEvents {
		if event.AggregateRevision != 1 || event.EventKey == "" {
			t.Fatalf("投影事件缺少修订或幂等键: %+v", event)
		}
		eventKinds[event.Kind] = true
	}
	if !eventKinds["item_index"] || !eventKinds["customer_profile"] {
		t.Fatalf("投影事件类型不完整: %+v", projectionEvents)
	}
}

func TestSupplyChainDraftRepository_PersistsStructuredSemanticFields(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	createSupplyChainDraftTask(t, database, 71, "task-semantic", 820, "17")
	priceJSON := `{"kind":"budget","status":"quoted","currency":"CNY","amount":"8000","min_amount":"8000","max_amount":"8000","unit":"元","billing_period":"project","billing_basis":"project","tax_included":"included","raw":"预算人民币8000元/项目"}`
	timeJSON := `{"raw":"下月","start":"2027-01-01T00:00:00Z","end":"2027-02-01T00:00:00Z","granularity":"month","timezone":"UTC"}`
	draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-semantic", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Status: "active", StatusReason: "normalized_active", PrincipalType: "self",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 820, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
		Title:      "抖音投放", ProductServiceType: "信息流投放", Description: "上海美业抖音信息流投放",
		Price: "预算人民币8000元/项目", PriceJSON: priceJSON,
		TimeWindow: "下月", TimeWindowJSON: timeJSON,
		QuantityDelivery: map[string]string{"min_quantity": "2", "max_quantity": "2"},
		LocationRemote:   map[string]string{"location": "上海", "delivery_mode": "onsite_required"},
		Constraints:      map[string]any{"preferences": []string{"抖音"}},
		Evidence: []repository.SupplyChainEvidenceWrite{
			{Field: "title", Quote: "抖音投放"}, {Field: "product_service_type", Quote: "信息流投放"},
			{Field: "description", Quote: "抖音"}, {Field: "price", Quote: "预算人民币8000元/项目"},
			{Field: "time_window", Quote: "下月"},
		},
	})
	item, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft)
	if err != nil {
		t.Fatalf("保存结构化草稿失败: %v", err)
	}
	if item.Status != "active" || item.PrincipalType != "self" || item.CurrentRevision != 1 {
		t.Fatalf("结构化条目状态或主体错误: %+v", item)
	}
	var revision model.SupplyChainItemRevision
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND item_id = ?", 71, item.ID).First(&revision).Error; err != nil {
		t.Fatal(err)
	}
	if !sameJSON(revision.PriceJSON, priceJSON) || !sameJSON(revision.TimeWindowJSON, timeJSON) ||
		!sameJSON(revision.QuantityDeliveryJSON, `{"min_quantity":"2","max_quantity":"2"}`) ||
		!sameJSON(revision.LocationRemoteJSON, `{"location":"上海","delivery_mode":"onsite_required"}`) ||
		!sameJSON(revision.ConstraintsJSON, `{"preferences":["抖音"]}`) ||
		revision.StatusReason != "normalized_active" {
		t.Fatalf("结构化语义字段未保留: %+v", revision)
	}
}

func sameJSON(left, right string) bool {
	var leftValue any
	var rightValue any
	return json.Unmarshal([]byte(left), &leftValue) == nil && json.Unmarshal([]byte(right), &rightValue) == nil &&
		jsonEqual(leftValue, rightValue)
}

func jsonEqual(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftJSON) == string(rightJSON)
}

func TestSupplyChainDraftRepository_SeparatesEvidenceProvenanceBranches(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	createSupplyChainDraftTask(t, database, 71, "task-provenance", 821, "17")
	draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-provenance", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 821, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
		Description: "需要一百件合金部件", Price: "面议",
		Evidence: []repository.SupplyChainEvidenceWrite{
			{Field: "title", Quote: "合金部件"},
			{Field: "price", Quote: "面议", SourceType: "external_event", ExternalEventID: "external-event-821"},
			{Field: "description", Quote: "需要一百件合金部件", SourceType: "manual", ManualRecordID: "manual-821", AuthorID: "operator-7"},
		},
	})
	item, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft)
	if err != nil {
		t.Fatalf("多来源证据草稿保存失败: %v", err)
	}
	var rows []model.SupplyChainItemEvidence
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND item_id = ?", 71, item.ID).Find(&rows).Error; err != nil || len(rows) != 3 {
		t.Fatalf("证据行数量错误: %d err=%v", len(rows), err)
	}
	for _, row := range rows {
		switch row.SupportedField {
		case "title":
			if row.SourceType != "system_message" || row.ExternalEventID != "" || row.SystemMessageID != 821 || row.ChannelAccountID != "17" || row.ConversationID != "conversation-4" {
				t.Fatalf("系统消息证据不得混用外部事件标识: %+v", row)
			}
		case "price":
			if row.SourceType != "external_event" || row.ExternalEventID != "external-event-821" || row.SystemMessageID != 0 {
				t.Fatalf("外部事件证据分支错误: %+v", row)
			}
		case "description":
			if row.SourceType != "manual" || row.SystemMessageID != 0 || row.ExternalEventID != "" || row.AuthorID != "operator-7" {
				t.Fatalf("人工证据不得伪造系统消息关联: %+v", row)
			}
		default:
			t.Fatalf("未预期证据字段: %+v", row)
		}
	}
}

func TestSupplyChainDraftRepository_RejectsSystemScopeAndTenantMismatch(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	for _, ctx := range []context.Context{
		tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 71)),
		tenant.WithTenantID(context.Background(), 72),
		context.Background(),
	} {
		if _, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, repository.SupplyChainDraftWrite{}); err == nil {
			t.Fatal("SystemScope、跨租户和缺租户上下文均必须拒绝")
		}
	}
}

func TestSupplyChainDraftRepository_RollsBackItemWhenRevisionFails(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	createSupplyChainDraftTask(t, database, 71, "task-809", 809, "17")
	draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-809", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 809, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: strings.Repeat("x", 241),
		ProductServiceType: "合金部件", Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
	})
	if _, err := draftRepository.SaveNormalizedSupplyChainDraft(tenant.WithTenantID(context.Background(), 71), 71, draft); err == nil {
		t.Fatal("超长修订标题应触发数据库约束并回滚事务")
	}
	var itemCount, revisionCount, evidenceCount, taskItemCount, knowledgeFactCount, projectionEventCount int64
	systemContext := tenant.WithSystemScope(context.Background())
	if err := database.WithContext(systemContext).Model(&model.SupplyChainItem{}).Where("tenant_id = ?", 71).Count(&itemCount).Error; err != nil {
		t.Fatalf("回查材料主项失败: %v", err)
	}
	if err := database.WithContext(systemContext).Model(&model.SupplyChainItemRevision{}).Where("tenant_id = ?", 71).Count(&revisionCount).Error; err != nil {
		t.Fatalf("回查材料修订失败: %v", err)
	}
	if err := database.WithContext(systemContext).Model(&model.SupplyChainItemEvidence{}).Where("tenant_id = ?", 71).Count(&evidenceCount).Error; err != nil {
		t.Fatalf("回查材料证据失败: %v", err)
	}
	if err := database.WithContext(systemContext).Model(&model.SupplyChainTaskItem{}).Where("tenant_id = ?", 71).Count(&taskItemCount).Error; err != nil {
		t.Fatalf("回查任务条目映射失败: %v", err)
	}
	if err := database.WithContext(systemContext).Model(&model.SupplyChainKnowledgeFact{}).Where("tenant_id = ?", 71).Count(&knowledgeFactCount).Error; err != nil {
		t.Fatalf("回查客户知识事实失败: %v", err)
	}
	if err := database.WithContext(systemContext).Model(&model.SupplyChainProjectionEvent{}).Where("tenant_id = ?", 71).Count(&projectionEventCount).Error; err != nil {
		t.Fatalf("回查投影事件失败: %v", err)
	}
	if itemCount != 0 || revisionCount != 0 || evidenceCount != 0 || taskItemCount != 0 || knowledgeFactCount != 0 || projectionEventCount != 0 {
		t.Fatalf("失败事务遗留部分数据: item=%d revision=%d evidence=%d task_item=%d knowledge=%d projection=%d", itemCount, revisionCount, evidenceCount, taskItemCount, knowledgeFactCount, projectionEventCount)
	}
}

func TestSupplyChainDraftRepository_RetryReturnsExistingItemWithoutNewRevision(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	createSupplyChainDraftTask(t, database, 71, "task-retry", 811, "17")
	ctx := tenant.WithTenantID(context.Background(), 71)
	draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-retry", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 811, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
		Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
	})
	first, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft)
	if err != nil {
		t.Fatalf("首次保存失败: %v", err)
	}
	retry := draft
	retry.Title = "重试不得覆盖既有条目"
	second, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, retry)
	if err != nil {
		t.Fatalf("任务重试返回既有条目失败: %v", err)
	}
	if first.ID != second.ID || second.CurrentRevision != 1 {
		t.Fatalf("同任务同序号重试必须返回同一稳定条目: first=%+v second=%+v", first, second)
	}
	systemContext := tenant.WithSystemScope(context.Background())
	for _, check := range []struct {
		name  string
		model any
		want  int64
	}{
		{name: "item", model: &model.SupplyChainItem{}, want: 1},
		{name: "revision", model: &model.SupplyChainItemRevision{}, want: 1},
		{name: "evidence", model: &model.SupplyChainItemEvidence{}, want: 1},
		{name: "knowledge_fact", model: &model.SupplyChainKnowledgeFact{}, want: 1},
		{name: "projection_event", model: &model.SupplyChainProjectionEvent{}, want: 2},
		{name: "task_item", model: &model.SupplyChainTaskItem{}, want: 1},
	} {
		var count int64
		if err := database.WithContext(systemContext).Model(check.model).Where("tenant_id = ?", 71).Count(&count).Error; err != nil || count != check.want {
			t.Fatalf("重试后 %s 数量=%d 期望=%d err=%v", check.name, count, check.want, err)
		}
	}
	var revision model.SupplyChainItemRevision
	if err := database.WithContext(systemContext).Where("tenant_id = ? AND item_id = ?", 71, first.ID).First(&revision).Error; err != nil || revision.Title != "合金部件采购" {
		t.Fatalf("重试不得改写已有修订: %+v err=%v", revision, err)
	}
}

func TestSupplyChainDraftRepository_AllowsMultipleSameRoleItemsForOneTask(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	createSupplyChainDraftTask(t, database, 71, "task-multi", 812, "17")
	ctx := tenant.WithTenantID(context.Background(), 71)
	itemIDs := make(map[string]struct{}, 2)
	for _, ordinal := range []uint{1, 2} {
		draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
			TaskID: "task-multi", Ordinal: ordinal, ModelVersion: "synthetic-model-v1",
			Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
			ConversationID: "conversation-4", SystemMessageID: 812, GroupCode: "synthetic", SenderID: "customer-23",
			OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
			Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
		})
		item, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft)
		if err != nil {
			t.Fatalf("同任务多个同角色条目保存失败 ordinal=%d: %v", ordinal, err)
		}
		itemIDs[item.ID] = struct{}{}
	}
	if len(itemIDs) != 2 {
		t.Fatalf("同一消息的多个同角色条目不得被合并: %d", len(itemIDs))
	}
	systemContext := tenant.WithSystemScope(context.Background())
	var revisionCount, evidenceCount, taskItemCount int64
	for _, check := range []struct {
		name  string
		model any
		count *int64
	}{
		{name: "revision", model: &model.SupplyChainItemRevision{}, count: &revisionCount},
		{name: "evidence", model: &model.SupplyChainItemEvidence{}, count: &evidenceCount},
		{name: "task_item", model: &model.SupplyChainTaskItem{}, count: &taskItemCount},
	} {
		if err := database.WithContext(systemContext).Model(check.model).Where("tenant_id = ?", 71).Count(check.count).Error; err != nil {
			t.Fatalf("回查 %s 数量失败: %v", check.name, err)
		}
	}
	if revisionCount != 2 || evidenceCount != 2 || taskItemCount != 2 {
		t.Fatalf("多个条目必须各有独立修订、证据和任务映射: revision=%d evidence=%d task_item=%d", revisionCount, evidenceCount, taskItemCount)
	}
}

func TestSupplyChainDraftRepository_RejectsMissingOrMismatchedTask(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-missing", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 913, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
		Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
	})
	if _, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft); err == nil {
		t.Fatal("不存在的提取任务必须拒绝持久化")
	}
	createSupplyChainDraftTask(t, database, 71, "task-mismatch", 814, "17")
	mismatch := supplyChainDraftWithLease(draft)
	mismatch.TaskID = "task-mismatch"
	mismatch.LeaseToken = supplyChainDraftTestLeaseToken(mismatch.TaskID)
	if _, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, mismatch); err == nil {
		t.Fatal("任务来源消息与草稿不一致必须拒绝持久化")
	}
	systemContext := tenant.WithSystemScope(context.Background())
	var itemCount, taskItemCount int64
	if err := database.WithContext(systemContext).Model(&model.SupplyChainItem{}).Where("tenant_id = ?", 71).Count(&itemCount).Error; err != nil {
		t.Fatalf("回查条目失败: %v", err)
	}
	if err := database.WithContext(systemContext).Model(&model.SupplyChainTaskItem{}).Where("tenant_id = ?", 71).Count(&taskItemCount).Error; err != nil {
		t.Fatalf("回查任务映射失败: %v", err)
	}
	if itemCount != 0 || taskItemCount != 0 {
		t.Fatalf("非法任务写入不得留下部分数据: item=%d task_item=%d", itemCount, taskItemCount)
	}
}

func TestSupplyChainDraftRepository_RejectsLeaseChangeExpiryAndAuthorizationChangeWithoutWrites(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	for _, test := range []struct {
		name   string
		mutate func(*gorm.DB, uint, repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite
	}{
		{
			name: "lease token changed",
			mutate: func(database *gorm.DB, tenantID uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.SupplyChainTask{}).
					Where("tenant_id = ? AND id = ?", tenantID, draft.TaskID).Update("lease_token", "other-owner").Error; err != nil {
					t.Fatal(err)
				}
				return draft
			},
		},
		{
			name: "lease expired",
			mutate: func(_ *gorm.DB, _ uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				draft.LeaseCheckedAt = supplyChainDraftTestNow().Add(2 * time.Hour)
				return draft
			},
		},
		{
			name: "task not running",
			mutate: func(database *gorm.DB, tenantID uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.SupplyChainTask{}).
					Where("tenant_id = ? AND id = ?", tenantID, draft.TaskID).Update("status", model.SupplyChainStatusComplete).Error; err != nil {
					t.Fatal(err)
				}
				return draft
			},
		},
		{
			name: "binding version changed",
			mutate: func(database *gorm.DB, tenantID uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.SupplyChainAccountBinding{}).
					Where("tenant_id = ? AND channel_account_id = ?", tenantID, draft.SourceAccountID).Update("version", gorm.Expr("version + 1")).Error; err != nil {
					t.Fatal(err)
				}
				return draft
			},
		},
		{
			name: "authorization revoked",
			mutate: func(database *gorm.DB, tenantID uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.SupplyChainMatchScopeAuthorization{}).
					Where("tenant_id = ? AND id = ?", tenantID, "scope-"+draft.TaskID).Update("status", model.SupplyChainStatusRevoked).Error; err != nil {
					t.Fatal(err)
				}
				return draft
			},
		},
		{
			name: "group version changed",
			mutate: func(database *gorm.DB, tenantID uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.SupplyChainAccountNotificationGroup{}).
					Where("tenant_id = ? AND group_id = ?", tenantID, "group-"+draft.TaskID).Update("version", gorm.Expr("version + 1")).Error; err != nil {
					t.Fatal(err)
				}
				return draft
			},
		},
		{
			name: "source message recalled",
			mutate: func(database *gorm.DB, tenantID uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.MessageHub{}).
					Where("tenant_id = ? AND id = ?", tenantID, draft.SystemMessageID).Update("recalled_at", supplyChainDraftTestNow()).Error; err != nil {
					t.Fatal(err)
				}
				return draft
			},
		},
		{
			name: "draft expected configuration mismatch",
			mutate: func(_ *gorm.DB, _ uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				draft.ConfigurationVersion = 2
				return draft
			},
		},
		{
			name: "draft expected authorization mismatch",
			mutate: func(_ *gorm.DB, _ uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				draft.AuthorizationID = "other-scope"
				return draft
			},
		},
		{
			name: "draft expected agent version mismatch",
			mutate: func(_ *gorm.DB, _ uint, draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
				draft.AgentVersion = 2
				return draft
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			database := supplyChainDraftTestDatabase(t)
			draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
			ctx := tenant.WithTenantID(context.Background(), 71)
			createSupplyChainDraftTask(t, database, 71, "task-guard", 830, "17")
			draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
				TaskID: "task-guard", Ordinal: 1, ModelVersion: "synthetic-model-v1",
				Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
				ConversationID: "conversation-4", SystemMessageID: 830, GroupCode: "synthetic", SenderID: "customer-23",
				OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
				Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
			})
			draft = test.mutate(database, 71, draft)
			if _, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft); err == nil {
				t.Fatal("失效的租约、来源或授权必须拒绝持久化")
			}
			systemContext := tenant.WithSystemScope(context.Background())
			for _, check := range []struct {
				name  string
				model any
			}{
				{name: "item", model: &model.SupplyChainItem{}},
				{name: "revision", model: &model.SupplyChainItemRevision{}},
				{name: "evidence", model: &model.SupplyChainItemEvidence{}},
				{name: "task_item", model: &model.SupplyChainTaskItem{}},
				{name: "knowledge_fact", model: &model.SupplyChainKnowledgeFact{}},
				{name: "projection_event", model: &model.SupplyChainProjectionEvent{}},
			} {
				var count int64
				if err := database.WithContext(systemContext).Model(check.model).Where("tenant_id = ?", 71).Count(&count).Error; err != nil {
					t.Fatalf("回查 %s 失败: %v", check.name, err)
				}
				if count != 0 {
					t.Fatalf("校验失败不得写入部分数据: %s=%d", check.name, count)
				}
			}
		})
	}
}

func TestSupplyChainDraftRepository_PersistsWithForeignKeysEnforced(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	sqlDatabase, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDatabase.SetMaxOpenConns(1)
	sqlDatabase.SetMaxIdleConns(1)
	if err := database.Exec("SET session_replication_role = 'origin'").Error; err != nil {
		t.Fatal(err)
	}
	createSupplyChainDraftTask(t, database, 71, "task-origin", 815, "17")
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	draft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-origin", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 815, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
		Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
	})
	if _, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft); err != nil {
		t.Fatalf("生产外键模式下合法草稿必须原子持久化: %v", err)
	}
	systemContext := tenant.WithSystemScope(context.Background())
	for _, check := range []struct {
		name  string
		value any
	}{
		{name: "item", value: &model.SupplyChainItem{}},
		{name: "revision", value: &model.SupplyChainItemRevision{}},
		{name: "evidence", value: &model.SupplyChainItemEvidence{}},
		{name: "task_item", value: &model.SupplyChainTaskItem{}},
	} {
		var count int64
		if err := database.WithContext(systemContext).Model(check.value).Where("tenant_id = ?", 71).Count(&count).Error; err != nil {
			t.Fatalf("回查 %s 失败: %v", check.name, err)
		}
		if count != 1 {
			t.Fatalf("生产外键模式下 %s 数量错误: %d", check.name, count)
		}
	}
}

func supplyChainDraftTestNow() time.Time {
	return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
}

func supplyChainDraftTestLeaseToken(taskID string) string {
	return "lease-" + taskID
}

func supplyChainDraftWithLease(draft repository.SupplyChainDraftWrite) repository.SupplyChainDraftWrite {
	draft.LeaseToken = supplyChainDraftTestLeaseToken(draft.TaskID)
	draft.LeaseCheckedAt = supplyChainDraftTestNow()
	return draft
}

func createSupplyChainDraftTask(t *testing.T, database *gorm.DB, tenantID uint, taskID string, messageID uint64, accountID string) {
	t.Helper()
	ctx := tenant.WithSystemScope(context.Background())
	var accountIDValue uint
	if _, scanErr := fmt.Sscanf(accountID, "%d", &accountIDValue); scanErr != nil || accountIDValue == 0 {
		t.Fatalf("解析合成账号失败: %s", accountID)
	}
	account := model.ChannelAccount{
		ID: accountIDValue, TenantID: tenantID, Name: "account-" + accountID, Type: "dm", Status: 1,
		IdentifyCode: "identify-" + taskID, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatalf("创建渠道账号失败: %v", err)
	}
	agent := model.SupplyChainAgent{TenantID: tenantID, Name: "agent-" + taskID, Status: model.SupplyChainStatusActive, Version: 1}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatalf("创建提取任务代理失败: %v", err)
	}
	group := model.SupplyChainAccountNotificationGroup{TenantID: tenantID, GroupID: "group-" + taskID, Version: 1, CreatedBy: 1}
	if err := database.WithContext(ctx).Create(&group).Error; err != nil {
		t.Fatalf("创建账号通知组失败: %v", err)
	}
	assignment := model.SupplyChainAccountGroupAssignment{
		TenantID: tenantID, ChannelAccountID: accountID, GroupID: group.GroupID, GroupVersion: group.Version,
	}
	if err := database.WithContext(ctx).Create(&assignment).Error; err != nil {
		t.Fatalf("创建账号分组映射失败: %v", err)
	}
	binding := model.SupplyChainAccountBinding{
		TenantID: tenantID, ChannelAccountID: accountID, AgentID: agent.ID,
		AccountGroupID: group.GroupID, AccountGroupVersion: group.Version, Enabled: true, Version: 1,
	}
	if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
		t.Fatalf("创建提取任务账号绑定失败: %v", err)
	}
	scope := model.SupplyChainMatchScopeAuthorization{
		ID: "scope-" + taskID, TenantID: tenantID, GrantedByUserID: 1,
		GrantedToGroupID: group.GroupID, GroupVersion: group.Version,
		AccountIDsJSON: fmt.Sprintf(`[%q]`, accountID), Version: 1, Status: model.SupplyChainStatusActive,
	}
	if err := database.WithContext(ctx).Create(&scope).Error; err != nil {
		t.Fatalf("创建撮合范围授权失败: %v", err)
	}
	occurredAt := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	hub := model.MessageHub{
		ID: uint(messageID), TenantID: tenantID, GroupCode: "synthetic", AccountID: accountID,
		ConversationID: "conversation-4", MsgID: "msg-" + taskID, Direction: "inbound",
		Status: "received", MsgType: "text", SenderID: "customer-23", SenderName: "合成客户",
		Content:    "合金部件 需要一百件合金部件 材质合金 面议 下月 抖音投放 信息流投放 预算人民币8000元/项目 上海",
		Visibility: "private", SentAt: occurredAt, OccurredAt: &occurredAt,
	}
	if err := database.WithContext(ctx).Create(&hub).Error; err != nil {
		t.Fatalf("创建来源消息失败: %v", err)
	}
	leaseUntil := supplyChainDraftTestNow().Add(time.Hour)
	task := model.SupplyChainTask{
		ID: taskID, TenantID: tenantID, EventID: "event-" + taskID, SystemMessageID: messageID,
		ChannelAccountID: accountID, AgentID: agent.ID, AgentVersion: agent.Version, ConfigurationVersion: binding.Version,
		AuthorizationID: scope.ID, AuthorizationVersion: scope.Version,
		AccountGroupID: group.GroupID, AccountGroupVersion: group.Version,
		Status: model.SupplyChainStatusRunning, Attempts: 1,
		LeaseToken: supplyChainDraftTestLeaseToken(taskID), LeaseUntil: &leaseUntil,
	}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatalf("创建提取任务失败: %v", err)
	}
}

func supplyChainDraftTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.MessageHub{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{},
		&model.SupplyChainProjectionEvent{},
	)
	if database == nil {
		t.Fatal("测试数据库不可用")
	}
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 71)); err != nil {
		t.Fatalf("应用供应链正式迁移失败: %v", err)
	}
	return database
}

func TestSupplyChainDraftRepository_AppendsVerifiedCorrectionRevisionOnLinkedItem(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 71)

	createSupplyChainDraftTask(t, database, 71, "task-811", 911, "17")
	correctionTaskDraft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-811", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 911, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		Title:      "合金部件采购", ProductServiceType: "合金部件", Description: "需要一百二十件合金部件",
		Evidence: []repository.SupplyChainEvidenceWrite{
			{Field: "title", Quote: "合金部件"}, {Field: "description", Quote: "需要一百二十件合金部件"},
		},
	})
	created, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, correctionTaskDraft)
	if err != nil {
		t.Fatalf("保存原始材料草稿失败: %v", err)
	}

	createSupplyChainCorrectionTaskRows(t, database, 71, "task-812", 912)
	correctedDraft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-812", Ordinal: 1, ModelVersion: "synthetic-model-v2",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 912, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC),
		Title:      "合金部件采购", ProductServiceType: "合金部件", Description: "需要一百五十件合金部件",
		AssociationAction: "correct_item", LinkedItemID: created.ID, ExpectedRevision: 1,
		Status: "review_required", StatusReason: "normalized_review_required",
		Evidence: []repository.SupplyChainEvidenceWrite{
			{Field: "title", Quote: "合金部件"}, {Field: "description", Quote: "需要一百五十件合金部件"},
		},
	})
	corrected, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, correctedDraft)
	if err != nil {
		t.Fatalf("保存更正草稿失败: %v", err)
	}
	if corrected.ID != created.ID {
		t.Fatalf("更正必须写回既有项，期望 %s 实际 %s", created.ID, corrected.ID)
	}
	if corrected.CurrentRevision != 2 {
		t.Fatalf("更正后修订版本期望 2 实际 %d", corrected.CurrentRevision)
	}
	var revisions []model.SupplyChainItemRevision
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND item_id = ?", 71, created.ID).Order("revision ASC").Find(&revisions).Error; err != nil || len(revisions) != 2 {
		t.Fatalf("期望两条修订记录，数量=%d err=%v", len(revisions), err)
	}
	if revisions[1].Revision != 2 || revisions[1].ExtractionTaskID != "task-812" || revisions[1].ModelVersion != "synthetic-model-v2" {
		t.Fatalf("更正修订元数据错误: %+v", revisions[1])
	}
	var taskItems []model.SupplyChainTaskItem
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND item_id = ?", 71, created.ID).Find(&taskItems).Error; err != nil || len(taskItems) != 2 {
		t.Fatalf("期望两条任务项映射，数量=%d err=%v", len(taskItems), err)
	}

	createSupplyChainCorrectionTaskRows(t, database, 71, "task-813", 913)
	mismatchedDraft := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-813", Ordinal: 1, ModelVersion: "synthetic-model-v2",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 913, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
		Title:      "合金部件采购", ProductServiceType: "合金部件", Description: "需要一百六十件合金部件",
		AssociationAction: "correct_item", LinkedItemID: created.ID, ExpectedRevision: 1,
		Status: "review_required", StatusReason: "normalized_review_required",
		Evidence: []repository.SupplyChainEvidenceWrite{
			{Field: "title", Quote: "合金部件"}, {Field: "description", Quote: "需要一百六十件合金部件"},
		},
	})
	if _, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, mismatchedDraft); err == nil {
		t.Fatalf("过期期望修订必须被拒绝")
	}
	var revisionCount int64
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Model(&model.SupplyChainItemRevision{}).
		Where("tenant_id = ? AND item_id = ?", 71, created.ID).Count(&revisionCount).Error; err != nil || revisionCount != 2 {
		t.Fatalf("拒绝后不得新增修订，数量=%d err=%v", revisionCount, err)
	}
}

func createSupplyChainCorrectionTaskRows(t *testing.T, database *gorm.DB, tenantID uint, taskID string, messageID uint64) {
	t.Helper()
	ctx := tenant.WithSystemScope(context.Background())
	var base model.SupplyChainTask
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, "task-811").First(&base).Error; err != nil {
		t.Fatalf("读取基准提取任务失败: %v", err)
	}
	var hubBase model.MessageHub
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, uint(911)).First(&hubBase).Error; err != nil {
		t.Fatalf("读取基准来源消息失败: %v", err)
	}
	occurredAt := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	hub := hubBase
	hub.ID = uint(messageID)
	hub.MsgID = "msg-" + taskID
	hub.SentAt = occurredAt
	hub.OccurredAt = &occurredAt
	if err := database.WithContext(ctx).Create(&hub).Error; err != nil {
		t.Fatalf("创建更正来源消息失败: %v", err)
	}
	leaseUntil := supplyChainDraftTestNow().Add(time.Hour)
	task := base
	task.ID = taskID
	task.EventID = "event-" + taskID
	task.SystemMessageID = messageID
	task.LeaseToken = supplyChainDraftTestLeaseToken(taskID)
	task.LeaseUntil = &leaseUntil
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatalf("创建更正提取任务失败: %v", err)
	}
}

func TestSupplyChainDraftRepository_ContinuePreservesUnspecifiedPriorFields(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := supplyChainDraftTestDatabase(t)
	draftRepository := repository.NewSupplyChainDraftRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	createSupplyChainDraftTask(t, database, 71, "task-811", 911, "17")
	priceJSON := `{"kind":"budget","status":"quoted","currency":"CNY","amount":"260","min_amount":"260","max_amount":"260","unit":"次","billing_period":"session","billing_basis":"session","tax_included":"unknown","raw":"每次预算260元"}`
	base := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-811", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 911, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Status: "active", StatusReason: "normalized_active",
		Title: "上海浦东钢琴调音上门服务", ProductServiceType: "钢琴调音上门服务", Description: "每次预算260元，周末上门",
		Specifications: map[string]string{"服务类型": "钢琴调音"}, Price: "每次预算260元", PriceJSON: priceJSON,
		Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}, {Field: "description", Quote: "需要一百件合金部件"}},
	})
	created, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, base)
	if err != nil {
		t.Fatalf("保存基础条目失败: %v", err)
	}
	createSupplyChainCorrectionTaskRows(t, database, 71, "task-continue-812", 912)
	continuation := supplyChainDraftWithLease(repository.SupplyChainDraftWrite{
		TaskID: "task-continue-812", Ordinal: 1, ModelVersion: "synthetic-model-v2",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "17",
		ConversationID: "conversation-4", SystemMessageID: 912, GroupCode: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC), Status: "active", StatusReason: "normalized_active",
		Title: "上海浦东钢琴调音上门服务", ProductServiceType: "钢琴调音上门服务", Description: "周末可以上门",
		Specifications:    map[string]string{"服务时间": "周末"},
		AssociationAction: "continue_item", LinkedItemID: created.ID, ExpectedRevision: 1,
		Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}, {Field: "description", Quote: "需要一百件合金部件"}},
	})
	updated, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, continuation)
	if err != nil {
		t.Fatalf("保存续写条目失败: %v", err)
	}
	if updated.ID != created.ID || updated.CurrentRevision != 2 {
		t.Fatalf("续写必须复用原条目: %+v", updated)
	}
	var revision model.SupplyChainItemRevision
	if err := database.WithContext(tenant.WithSystemScope(ctx)).Where("tenant_id = ? AND item_id = ? AND revision = 2", 71, created.ID).First(&revision).Error; err != nil {
		t.Fatalf("读取续写修订失败: %v", err)
	}
	if !sameJSON(revision.PriceJSON, priceJSON) {
		t.Fatalf("续写未提供价格时必须保留旧价格: %s", revision.PriceJSON)
	}
	if !sameJSON(revision.SpecificationsJSON, `{"服务类型":"钢琴调音","服务时间":"周末"}`) {
		t.Fatalf("续写规格应合并而非清空旧规格: %s", revision.SpecificationsJSON)
	}
}
