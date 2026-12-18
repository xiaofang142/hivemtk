package repository_test

import (
	"context"
	"encoding/json"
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
	createSupplyChainDraftTask(t, database, 71, "task-809", 809, "account-17")
	draft := repository.SupplyChainDraftWrite{
		TaskID: "task-809", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "account-17",
		ConversationID: "conversation-4", SystemMessageID: 809, Platform: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
		Title:      "合金部件采购", ProductServiceType: "合金部件", Description: "需要一百件合金部件",
		Specifications: map[string]string{"材质": "合金"}, Price: "面议", TimeWindow: "下月",
		Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}, {Field: "description", Quote: "需要一百件合金部件"}},
	}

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
		!sameJSON(revisions[0].PriceJSON, `{"raw":"面议"}`) || !sameJSON(revisions[0].TimeWindowJSON, `{"raw":"下月"}`) || !sameJSON(revisions[0].SpecificationsJSON, `{"材质":"合金"}`) ||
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
			evidenceRow.AuthorID != draft.SenderID || !evidenceRow.OccurredAt.Equal(draft.OccurredAt) || evidenceRow.ContentHash == "" {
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
	createSupplyChainDraftTask(t, database, 71, "task-809", 809, "account-17")
	draft := repository.SupplyChainDraftWrite{
		TaskID: "task-809", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "account-17",
		ConversationID: "conversation-4", SystemMessageID: 809, Platform: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: strings.Repeat("x", 241),
		ProductServiceType: "合金部件", Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
	}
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
	createSupplyChainDraftTask(t, database, 71, "task-retry", 811, "account-17")
	ctx := tenant.WithTenantID(context.Background(), 71)
	draft := repository.SupplyChainDraftWrite{
		TaskID: "task-retry", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "account-17",
		ConversationID: "conversation-4", SystemMessageID: 811, Platform: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
		Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
	}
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
	createSupplyChainDraftTask(t, database, 71, "task-multi", 812, "account-17")
	ctx := tenant.WithTenantID(context.Background(), 71)
	itemIDs := make(map[string]struct{}, 2)
	for _, ordinal := range []uint{1, 2} {
		draft := repository.SupplyChainDraftWrite{
			TaskID: "task-multi", Ordinal: ordinal, ModelVersion: "synthetic-model-v1",
			Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "account-17",
			ConversationID: "conversation-4", SystemMessageID: 812, Platform: "synthetic", SenderID: "customer-23",
			OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
			Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
		}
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
	draft := repository.SupplyChainDraftWrite{
		TaskID: "task-missing", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, CustomerID: "customer-23", SourceAccountID: "account-17",
		ConversationID: "conversation-4", SystemMessageID: 813, Platform: "synthetic", SenderID: "customer-23",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), Title: "合金部件采购", ProductServiceType: "合金部件",
		Description: "需要一百件合金部件", Evidence: []repository.SupplyChainEvidenceWrite{{Field: "title", Quote: "合金部件"}},
	}
	if _, err := draftRepository.SaveNormalizedSupplyChainDraft(ctx, 71, draft); err == nil {
		t.Fatal("不存在的提取任务必须拒绝持久化")
	}
	createSupplyChainDraftTask(t, database, 71, "task-mismatch", 814, "account-17")
	mismatch := draft
	mismatch.TaskID = "task-mismatch"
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

func createSupplyChainDraftTask(t *testing.T, database *gorm.DB, tenantID uint, taskID string, messageID uint64, accountID string) {
	t.Helper()
	ctx := tenant.WithSystemScope(context.Background())
	agent := model.SupplyChainAgent{TenantID: tenantID, Name: "agent-" + taskID, Status: model.SupplyChainStatusActive}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatalf("创建提取任务代理失败: %v", err)
	}
	binding := model.SupplyChainAccountBinding{TenantID: tenantID, ChannelAccountID: accountID, AgentID: agent.ID, Enabled: true, Version: 1}
	if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
		t.Fatalf("创建提取任务账号绑定失败: %v", err)
	}
	task := model.SupplyChainTask{ID: taskID, TenantID: tenantID, EventID: "event-" + taskID, SystemMessageID: messageID, ChannelAccountID: accountID, Status: model.SupplyChainStatusRunning}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatalf("创建提取任务失败: %v", err)
	}
}

func supplyChainDraftTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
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
