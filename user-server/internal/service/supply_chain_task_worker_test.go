package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

const (
	supplyChainWorkerTenantID    uint = 781
	supplyChainWorkerAccountID        = "781"
	supplyChainWorkerGroupID          = "group-781"
	supplyChainWorkerScopeID          = "scope-781"
	supplyChainWorkerCustomerID       = "customer-23"
	supplyChainWorkerTaskContent      = "需要一百件合金部件，材质合金，价格面议，下月交付；还需要二十条短视频剪辑，预算三千元；本人可提供英语家教服务，每小时两百元。"
)

type supplyChainWorkerFixture struct {
	t        *testing.T
	db       *gorm.DB
	ctx      context.Context
	now      time.Time
	hub      model.MessageHub
	task     model.SupplyChainTask
	agent    model.SupplyChainAgent
	binding  model.SupplyChainAccountBinding
	scope    model.SupplyChainMatchScopeAuthorization
	group    model.SupplyChainAccountNotificationGroup
	taskID   string
	taskName string
}

func newSupplyChainWorkerFixture(t *testing.T, taskID string) *supplyChainWorkerFixture {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previousMode)
	})
	database := testutil.NewTestDB(t,
		&model.MessageHub{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAgentRevision{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{},
		&model.SupplyChainProjectionEvent{},
		&model.SupplyChainExtractionResult{},
	)
	if database == nil {
		t.Fatal("测试数据库不可用")
	}
	ctx := tenant.WithTenantID(context.Background(), supplyChainWorkerTenantID)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatalf("应用供应链迁移失败: %v", err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(ctx); err != nil {
		t.Fatalf("应用供应链账号通知组迁移失败: %v", err)
	}
	fixture := &supplyChainWorkerFixture{
		t: t, db: database, ctx: ctx,
		now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC), taskID: taskID,
	}
	fixture.seed()
	return fixture
}

func (fixture *supplyChainWorkerFixture) seed() {
	fixture.t.Helper()
	account := model.ChannelAccount{
		ID: 781, TenantID: supplyChainWorkerTenantID, Name: "synthetic-worker-account",
		Type: "dm", Status: 1, IdentifyCode: "synthetic-worker-identify-781",
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	fixture.mustCreate(&account)
	agent := model.SupplyChainAgent{
		TenantID: supplyChainWorkerTenantID, Name: "synthetic-worker-agent-" + fixture.taskID,
		Status: model.SupplyChainStatusActive, Version: 1, CreatedBy: 23,
	}
	fixture.mustCreate(&agent)
	fixture.agent = agent
	group := model.SupplyChainAccountNotificationGroup{
		TenantID: supplyChainWorkerTenantID, GroupID: supplyChainWorkerGroupID, Version: 1, CreatedBy: 23,
	}
	fixture.mustCreate(&group)
	fixture.group = group
	assignment := model.SupplyChainAccountGroupAssignment{
		TenantID: supplyChainWorkerTenantID, ChannelAccountID: supplyChainWorkerAccountID,
		GroupID: supplyChainWorkerGroupID, GroupVersion: group.Version,
	}
	fixture.mustCreate(&assignment)
	binding := model.SupplyChainAccountBinding{
		TenantID: supplyChainWorkerTenantID, ChannelAccountID: supplyChainWorkerAccountID,
		AgentID: agent.ID, AccountGroupID: supplyChainWorkerGroupID, AccountGroupVersion: group.Version,
		Enabled: true, Version: 1,
	}
	fixture.mustCreate(&binding)
	fixture.binding = binding
	expiresAt := fixture.now.Add(24 * time.Hour)
	scope := model.SupplyChainMatchScopeAuthorization{
		ID: supplyChainWorkerScopeID, TenantID: supplyChainWorkerTenantID, GrantedByUserID: 23,
		GrantedToGroupID: supplyChainWorkerGroupID, GroupVersion: group.Version,
		AccountIDsJSON: fmt.Sprintf(`[%q]`, supplyChainWorkerAccountID),
		Version:        1, Status: model.SupplyChainStatusActive, EffectiveAt: &fixture.now, ExpiresAt: &expiresAt,
	}
	fixture.mustCreate(&scope)
	fixture.scope = scope
	occurredAt := fixture.now.Add(-time.Minute)
	hub := model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: "synthetic", AccountID: supplyChainWorkerAccountID,
		ConversationID: "conversation-" + fixture.taskID, MsgID: "msg-" + fixture.taskID,
		Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: supplyChainWorkerCustomerID, SenderName: "合成客户",
		Content: supplyChainWorkerTaskContent, Visibility: "private",
		SentAt: occurredAt, OccurredAt: &occurredAt,
	}
	fixture.mustCreate(&hub)
	fixture.hub = hub
	task := model.SupplyChainTask{
		ID: fixture.taskID, TenantID: supplyChainWorkerTenantID, EventID: "event-" + fixture.taskID,
		SystemMessageID: uint64(hub.ID), ChannelAccountID: supplyChainWorkerAccountID,
		AgentID: agent.ID, AgentVersion: agent.Version, ConfigurationVersion: binding.Version,
		AuthorizationID: scope.ID, AuthorizationVersion: scope.Version,
		AccountGroupID: group.GroupID, AccountGroupVersion: group.Version,
		Status: model.SupplyChainStatusPending,
	}
	fixture.mustCreate(&task)
	fixture.task = task
}

func (fixture *supplyChainWorkerFixture) mustCreate(value any) {
	fixture.t.Helper()
	if err := fixture.db.WithContext(fixture.ctx).Create(value).Error; err != nil {
		fixture.t.Fatalf("创建测试数据 %T 失败: %v", value, err)
	}
}

func (fixture *supplyChainWorkerFixture) baseWriter() SupplyChainDraftWriter {
	return repository.NewSupplyChainDraftRepositoryWithDB(fixture.db)
}

func (fixture *supplyChainWorkerFixture) worker(model SupplyChainExtractionModel, writer SupplyChainDraftWriter, mutate func(*SupplyChainExtractionWorkerConfig)) *SupplyChainExtractionWorker {
	if writer == nil {
		writer = fixture.baseWriter()
	}
	config := SupplyChainExtractionWorkerConfig{
		Enabled: true, ModelVersion: "synthetic-model-v1",
		LeaseDuration: time.Minute, ModelTimeout: time.Second, MaxAttempts: 3,
		Now: func() time.Time { return fixture.now },
	}
	if mutate != nil {
		mutate(&config)
	}
	return NewSupplyChainExtractionWorker(SupplyChainExtractionWorkerDependencies{
		TaskRepository:   repository.NewSupplyChainTaskWorkerRepositoryWithDB(fixture.db),
		SourceAuthorizer: repository.NewSupplyChainExtractionSourceStoreWithDB(fixture.db),
		DraftWriter:      writer,
		Model:            model,
		Config:           config,
	})
}

func (fixture *supplyChainWorkerFixture) loadTask() model.SupplyChainTask {
	fixture.t.Helper()
	var task model.SupplyChainTask
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
		Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, fixture.taskID).First(&task).Error; err != nil {
		fixture.t.Fatalf("加载任务失败: %v", err)
	}
	return task
}

func (fixture *supplyChainWorkerFixture) countRows(value any, conditions string, args ...any) int64 {
	fixture.t.Helper()
	query := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).Model(value).Where("tenant_id = ?", supplyChainWorkerTenantID)
	if conditions != "" {
		query = query.Where(conditions, args...)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		fixture.t.Fatalf("统计 %T 失败: %v", value, err)
	}
	return count
}

type supplyChainWorkerModelStub struct {
	calls   int
	inputs  []SupplyChainExtractionModelInput
	outputs []SupplyChainExtractionModelOutput
	errs    []error
	block   bool
	onCall  func(context.Context, int)
}

func (stub *supplyChainWorkerModelStub) ExtractSupplyChainExtraction(ctx context.Context, input SupplyChainExtractionModelInput) (SupplyChainExtractionModelOutput, error) {
	stub.calls++
	stub.inputs = append(stub.inputs, input)
	if stub.onCall != nil {
		stub.onCall(ctx, stub.calls)
	}
	if stub.block {
		<-ctx.Done()
		return SupplyChainExtractionModelOutput{}, ctx.Err()
	}
	index := stub.calls - 1
	var output SupplyChainExtractionModelOutput
	if index < len(stub.outputs) {
		output = stub.outputs[index]
	}
	if len(input.Messages) > 0 {
		triggerRef := input.Messages[len(input.Messages)-1].Ref
		for itemIndex := range output.Buyers {
			for evidenceIndex := range output.Buyers[itemIndex].Evidence {
				if output.Buyers[itemIndex].Evidence[evidenceIndex].MessageRef == "" {
					output.Buyers[itemIndex].Evidence[evidenceIndex].MessageRef = triggerRef
				}
			}
		}
		for itemIndex := range output.Sellers {
			for evidenceIndex := range output.Sellers[itemIndex].Evidence {
				if output.Sellers[itemIndex].Evidence[evidenceIndex].MessageRef == "" {
					output.Sellers[itemIndex].Evidence[evidenceIndex].MessageRef = triggerRef
				}
			}
		}
	}
	var err error
	if index < len(stub.errs) {
		err = stub.errs[index]
	}
	return output, err
}

func workerModelEvidence(field, quote string) SupplyChainExtractionModelEvidence {
	return SupplyChainExtractionModelEvidence{Field: field, Quote: quote}
}

func workerModelItem(title, productType, description, price, timeWindow string, specifications []SupplyChainExtractionModelSpecification, evidence []SupplyChainExtractionModelEvidence) SupplyChainExtractionModelItem {
	return SupplyChainExtractionModelItem{
		Title: title, ProductServiceType: productType, Description: description,
		Specifications: specifications, Price: price, TimeWindow: timeWindow, Evidence: evidence,
	}
}

func workerBuyerAlloyItem() SupplyChainExtractionModelItem {
	return workerModelItem("合金部件采购", "合金部件", "需要一百件合金部件", "面议", "下月",
		[]SupplyChainExtractionModelSpecification{{Name: "材质", Value: "合金"}},
		[]SupplyChainExtractionModelEvidence{
			workerModelEvidence("title", "合金部件"),
			workerModelEvidence("product_service_type", "合金部件"),
			workerModelEvidence("description", "需要一百件合金部件"),
			workerModelEvidence("specifications.材质", "合金"),
			workerModelEvidence("price", "面议"),
			workerModelEvidence("time_window", "下月"),
		})
}

func workerBuyerVideoItem() SupplyChainExtractionModelItem {
	return workerModelItem("短视频剪辑", "短视频剪辑", "二十条短视频剪辑", "预算三千元", "",
		nil,
		[]SupplyChainExtractionModelEvidence{
			workerModelEvidence("title", "短视频剪辑"),
			workerModelEvidence("product_service_type", "短视频剪辑"),
			workerModelEvidence("description", "二十条短视频剪辑"),
			workerModelEvidence("price", "预算三千元"),
		})
}

func workerSellerEnglishItem() SupplyChainExtractionModelItem {
	return workerModelItem("英语家教服务", "英语家教", "提供英语家教服务", "每小时两百元", "",
		nil,
		[]SupplyChainExtractionModelEvidence{
			workerModelEvidence("title", "英语家教"),
			workerModelEvidence("product_service_type", "英语家教"),
			workerModelEvidence("description", "提供英语家教服务"),
			workerModelEvidence("price", "每小时两百元"),
		})
}

type supplyChainWorkerFailingWriter struct {
	base     SupplyChainDraftWriter
	failAt   int
	failed   bool
	calls    int
	failCode error
}

func (writer *supplyChainWorkerFailingWriter) SaveNormalizedSupplyChainDraft(ctx context.Context, tenantID uint, draft repository.SupplyChainDraftWrite) (*model.SupplyChainItem, error) {
	writer.calls++
	if !writer.failed && writer.calls == writer.failAt {
		writer.failed = true
		return nil, writer.failCode
	}
	return writer.base.SaveNormalizedSupplyChainDraft(ctx, tenantID, draft)
}

func (fixture *supplyChainWorkerFixture) setSourceContent(content string) {
	fixture.t.Helper()
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, fixture.hub.ID).Update("content", content).Error; err != nil {
		fixture.t.Fatal(err)
	}
	fixture.hub.Content = content
}

func (fixture *supplyChainWorkerFixture) loadItem(itemID string) (model.SupplyChainItem, model.SupplyChainItemRevision) {
	fixture.t.Helper()
	var item model.SupplyChainItem
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
		Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, itemID).First(&item).Error; err != nil {
		fixture.t.Fatal(err)
	}
	var revision model.SupplyChainItemRevision
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
		Where("tenant_id = ? AND item_id = ? AND revision = ?", supplyChainWorkerTenantID, itemID, item.CurrentRevision).First(&revision).Error; err != nil {
		fixture.t.Fatal(err)
	}
	return item, revision
}

func TestValidateSupplyChainTaskDraftEvidenceRequiresStructuredFields(t *testing.T) {
	occurredAt := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	source := &model.MessageHub{
		ID: 809, TenantID: 71, AccountID: "account-17", ConversationID: "conversation-4",
		GroupCode: "synthetic", SenderID: "customer-23", Direction: "inbound",
		Content: "需要100件合金部件，上海现场，偏好合金", SentAt: occurredAt, OccurredAt: &occurredAt,
	}
	baseDraft := SupplyChainNormalizedDraft{
		TaskID: "task-draft", Ordinal: 1, ModelVersion: "synthetic-model-v1", Role: model.SupplyChainRoleBuyer,
		Status: SupplyChainSemanticStatusReviewRequired, PrincipalType: SupplyChainSemanticPrincipalSelf,
		SystemMessageID: uint64(source.ID), SourceAccountID: source.AccountID, ConversationID: source.ConversationID,
		GroupCode: source.GroupCode, SenderID: source.SenderID,
		Title: "合金部件采购", ProductServiceType: "合金部件", Description: "需要100件合金部件",
		QuantityDelivery: map[string]string{"min_quantity": "100", "unit": "件"},
		LocationRemote:   map[string]string{"location": "上海", "delivery_mode": "onsite_required"},
		Constraints:      map[string]any{"preferences": []string{"合金"}},
		Evidence: []SupplyChainNormalizedFieldEvidence{
			{Field: "title", Quote: "合金部件", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
			{Field: "product_service_type", Quote: "合金部件", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
			{Field: "description", Quote: "需要100件合金部件", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
		},
	}
	contextMessages := []model.MessageHub{*source}
	if validateSupplyChainTaskDraftEvidence(baseDraft, source, contextMessages) {
		t.Fatalf("结构化字段缺少模型证据不得通过 task worker 校验")
	}
	completeDraft := baseDraft
	completeDraft.Evidence = append(append([]SupplyChainNormalizedFieldEvidence{}, baseDraft.Evidence...),
		SupplyChainNormalizedFieldEvidence{Field: "quantity_delivery", Quote: "100", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
		SupplyChainNormalizedFieldEvidence{Field: "location_remote", Quote: "上海", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
		SupplyChainNormalizedFieldEvidence{Field: "constraints", Quote: "合金", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
	)
	if !validateSupplyChainTaskDraftEvidence(completeDraft, source, contextMessages) {
		t.Fatalf("结构化字段补齐模型证据应通过 task worker 校验")
	}
	principalDraft := baseDraft
	principalDraft.QuantityDelivery = nil
	principalDraft.LocationRemote = nil
	principalDraft.Constraints = map[string]any{"principal_relation": "friend"}
	if !validateSupplyChainTaskDraftEvidence(principalDraft, source, contextMessages) {
		t.Fatalf("系统注入 principal_relation 不应要求 constraints 证据")
	}
}

func decodeSupplyChainWorkerJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var values map[string]any
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		t.Fatalf("解析持久化 JSON 失败: %v raw=%s", err, raw)
	}
	return values
}

func TestSupplyChainExtractionWorker_PersistsStructuredSemanticFactsAndActivatesSelfItem(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-structured")
	fixture.setSourceContent("我需要上海美业抖音信息流投放，预算人民币8000元/项目，2027年3月开始，上海线下，最低数量2个，偏好抖音。")
	item := SupplyChainExtractionModelItem{
		Title: "抖音信息流投放", ProductServiceType: "抖音信息流投放", Description: "上海美业抖音信息流投放",
		Price: "预算人民币8000元/项目",
		PriceFact: &SupplyChainExtractionModelPriceFact{
			Kind: "budget", Currency: "CNY", Amount: "8000", Unit: "元",
			BillingPeriod: "project", TaxIncluded: "included", RawExpression: "预算人民币8000元/项目",
		},
		TimeWindow:       "2027年3月",
		TimeWindowFact:   &SupplyChainExtractionModelTimeWindowFact{RawExpression: "2027年3月"},
		QuantityDelivery: &SupplyChainExtractionModelQuantityDelivery{MinQuantity: "2", MaxQuantity: "2"},
		LocationRemote:   &SupplyChainExtractionModelLocationRemote{Location: "上海", DeliveryMode: "onsite_required"},
		Constraints:      &SupplyChainExtractionModelConstraints{Preferences: []string{"抖音"}},
		Evidence: []SupplyChainExtractionModelEvidence{
			workerModelEvidence("title", "抖音信息流投放"),
			workerModelEvidence("product_service_type", "抖音信息流投放"),
			workerModelEvidence("description", "上海美业抖音信息流投放"),
			workerModelEvidence("price", "预算人民币8000元/项目"),
			workerModelEvidence("time_window", "2027年3月"),
			workerModelEvidence("quantity_delivery", "最低数量2个"),
			workerModelEvidence("location_remote", "上海线下"),
			workerModelEvidence("constraints", "偏好抖音"),
		},
	}
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{item}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, nil)
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete || result.ContractStatus != SupplyChainExtractionContractStatusSucceeded || result.ItemCount != 1 {
		t.Fatalf("结构化提取失败: result=%+v err=%v", result, err)
	}
	saved, revision := fixture.loadItem(result.ItemIDs[0])
	if saved.Status != model.SupplyChainStatusActive || saved.PrincipalType != SupplyChainSemanticPrincipalSelf || saved.CurrentRevision != 1 {
		t.Fatalf("明确本人当前需求应从 review_required 激活为 active: %+v", saved)
	}
	price := decodeSupplyChainWorkerJSON(t, revision.PriceJSON)
	for key, want := range map[string]any{
		"kind": "budget", "status": "quoted", "currency": "CNY", "amount": "8000",
		"min_amount": "8000", "max_amount": "8000", "unit": "元", "billing_period": "project",
		"billing_basis": "project", "tax_included": "included", "raw": "预算人民币8000元/项目",
	} {
		if price[key] != want {
			t.Fatalf("价格语义字段 %s=%v 期望 %v: %s", key, price[key], want, revision.PriceJSON)
		}
	}
	timeWindow := decodeSupplyChainWorkerJSON(t, revision.TimeWindowJSON)
	if timeWindow["raw"] != "2027年3月" || timeWindow["granularity"] != "month" {
		t.Fatalf("时间语义字段错误: %s", revision.TimeWindowJSON)
	}
	start, startErr := time.Parse(time.RFC3339, timeWindow["start"].(string))
	end, endErr := time.Parse(time.RFC3339, timeWindow["end"].(string))
	if startErr != nil || endErr != nil || start.Year() != 2027 || start.Month() != 3 || start.Day() != 1 || start.Hour() != 0 || start.Minute() != 0 ||
		end.Year() != 2027 || end.Month() != 4 || end.Day() != 1 || end.Hour() != 0 || end.Minute() != 0 ||
		timeWindow["timezone"] == "" {
		t.Fatalf("时间窗口起止解析错误: %s", revision.TimeWindowJSON)
	}
	quantity := decodeSupplyChainWorkerJSON(t, revision.QuantityDeliveryJSON)
	if quantity["min_quantity"] != "2" || quantity["max_quantity"] != "2" {
		t.Fatalf("数量交付字段未持久化: %s", revision.QuantityDeliveryJSON)
	}
	location := decodeSupplyChainWorkerJSON(t, revision.LocationRemoteJSON)
	if location["location"] != "上海" || location["delivery_mode"] != "onsite_required" {
		t.Fatalf("地点远程字段未持久化: %s", revision.LocationRemoteJSON)
	}
	constraints := decodeSupplyChainWorkerJSON(t, revision.ConstraintsJSON)
	preferences, ok := constraints["preferences"].([]any)
	if !ok || len(preferences) != 1 || preferences[0] != "抖音" {
		t.Fatalf("约束偏好未持久化: %s", revision.ConstraintsJSON)
	}
	if revision.StatusReason != "normalized_active" {
		t.Fatalf("修订状态原因错误: %+v", revision)
	}
}

func TestSupplyChainExtractionModelItemDraftFieldsNormalizesQuantityDelivery(t *testing.T) {
	occurredAt := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	source := &model.MessageHub{
		ID: 809, TenantID: 71, AccountID: "account-17", ConversationID: "conversation-4",
		GroupCode: "synthetic", SenderID: "customer-23", Direction: "inbound",
		Content: "需要20位达人", SentAt: occurredAt, OccurredAt: &occurredAt,
	}
	for _, test := range []struct {
		name             string
		quantityDelivery *SupplyChainExtractionModelQuantityDelivery
		want             map[string]string
	}{
		{
			name: "quantity_and_equal_range",
			quantityDelivery: &SupplyChainExtractionModelQuantityDelivery{
				Quantity: "20", MinQuantity: "20", MaxQuantity: "20", Unit: "位达人",
			},
			want: map[string]string{"quantity": "20", "unit": "位达人"},
		},
		{
			name: "quantity_with_conflicting_range",
			quantityDelivery: &SupplyChainExtractionModelQuantityDelivery{
				Quantity: "20", MinQuantity: "10", MaxQuantity: "30", Unit: "位达人",
			},
			want: map[string]string{"quantity": "20", "unit": "位达人"},
		},
		{
			name: "quantity_with_reversed_range_and_unknown",
			quantityDelivery: &SupplyChainExtractionModelQuantityDelivery{
				Quantity: "20", MinQuantity: "30", MaxQuantity: "10", Unit: "位达人", QuantityUnknown: true,
			},
			want: map[string]string{"quantity": "20", "unit": "位达人", "quantity_unknown": "true"},
		},
		{
			name: "range_only",
			quantityDelivery: &SupplyChainExtractionModelQuantityDelivery{
				MinQuantity: "2", MaxQuantity: "5", Unit: "件",
			},
			want: map[string]string{"min_quantity": "2", "max_quantity": "5", "unit": "件"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := SupplyChainExtractionModelItem{
				Title: "达人投放", ProductServiceType: "达人投放", Description: "需要20位达人",
				QuantityDelivery: test.quantityDelivery,
			}
			fields, failure := supplyChainModelItemDraftFields(model.SupplyChainRoleSeller, item, source)
			if failure != "" {
				t.Fatalf("数量交付归一不应失败: %s", failure)
			}
			if len(fields.QuantityDelivery) != len(test.want) {
				t.Fatalf("数量交付字段数量错误: %+v 期望 %+v", fields.QuantityDelivery, test.want)
			}
			for key, want := range test.want {
				if fields.QuantityDelivery[key] != want {
					t.Fatalf("数量交付字段 %s=%q 期望 %q: %+v", key, fields.QuantityDelivery[key], want, fields.QuantityDelivery)
				}
			}
		})
	}
	t.Run("empty_map", func(t *testing.T) {
		normalized, err := NormalizeSupplyChainQuantityDelivery(map[string]string{})
		if err != nil || normalized == nil || len(normalized) != 0 {
			t.Fatalf("空数量交付 map 应保持空结果: %+v err=%v", normalized, err)
		}
	})
	t.Run("empty_quantity_delivery", func(t *testing.T) {
		item := SupplyChainExtractionModelItem{
			Title: "达人投放", ProductServiceType: "达人投放", Description: "需要20位达人",
			QuantityDelivery: &SupplyChainExtractionModelQuantityDelivery{},
		}
		fields, failure := supplyChainModelItemDraftFields(model.SupplyChainRoleSeller, item, source)
		if failure != "" || fields.QuantityDelivery == nil || len(fields.QuantityDelivery) != 0 {
			t.Fatalf("空数量交付对象应保持空结果: %+v failure=%s", fields.QuantityDelivery, failure)
		}
	})
}

func TestSupplyChainExtractionWorker_PrefersExactQuantityOverRange(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-quantity-range")
	fixture.setSourceContent("需要20位达人做达人投放，预算面议，下月交付")
	item := SupplyChainExtractionModelItem{
		Title: "达人投放", ProductServiceType: "达人投放", Description: "需要20位达人",
		Price: "预算面议", TimeWindow: "下月",
		QuantityDelivery: &SupplyChainExtractionModelQuantityDelivery{
			Quantity: "20", MinQuantity: "20", MaxQuantity: "20", Unit: "位达人",
		},
		Evidence: []SupplyChainExtractionModelEvidence{
			workerModelEvidence("title", "达人投放"),
			workerModelEvidence("product_service_type", "达人投放"),
			workerModelEvidence("description", "需要20位达人"),
			workerModelEvidence("price", "预算面议"),
			workerModelEvidence("time_window", "下月交付"),
			workerModelEvidence("quantity_delivery", "20位达人"),
		},
	}
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{item}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, nil)
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete || result.ContractStatus != SupplyChainExtractionContractStatusSucceeded || result.ItemCount != 1 {
		t.Fatalf("数量与区间同时给出时提取不应失败: result=%+v err=%v", result, err)
	}
	_, revision := fixture.loadItem(result.ItemIDs[0])
	quantity := decodeSupplyChainWorkerJSON(t, revision.QuantityDeliveryJSON)
	if len(quantity) != 2 || quantity["quantity"] != "20" || quantity["unit"] != "位达人" {
		t.Fatalf("应保留精确数量与单位并忽略区间: %s", revision.QuantityDeliveryJSON)
	}
}

func TestSupplyChainExtractionWorker_BlocksThirdPartyNegativeResolvedAndCorrectionFromActivation(t *testing.T) {
	run := func(t *testing.T, taskID string, content string, role string, item SupplyChainExtractionModelItem, wantStatus string, wantPrincipal string, wantRelation string) model.SupplyChainItem {
		t.Helper()
		fixture := newSupplyChainWorkerFixture(t, taskID)
		fixture.setSourceContent(content)
		output := SupplyChainExtractionModelOutput{ModelVersion: "synthetic-model-v1"}
		if role == model.SupplyChainRoleBuyer {
			output.Buyers = []SupplyChainExtractionModelItem{item}
			output.Sellers = []SupplyChainExtractionModelItem{}
		} else {
			output.Buyers = []SupplyChainExtractionModelItem{}
			output.Sellers = []SupplyChainExtractionModelItem{item}
		}
		stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{output}}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete || result.ItemCount != 1 {
			t.Fatalf("语义提取失败: result=%+v err=%v", result, err)
		}
		saved, revision := fixture.loadItem(result.ItemIDs[0])
		if saved.Status != wantStatus || saved.PrincipalType != wantPrincipal {
			t.Fatalf("语义状态错误: item=%+v revision=%+v", saved, revision)
		}
		if wantRelation != "" {
			constraints := decodeSupplyChainWorkerJSON(t, revision.ConstraintsJSON)
			if constraints["principal_relation"] != wantRelation {
				t.Fatalf("主体关系未落地: %s", revision.ConstraintsJSON)
			}
		}
		return saved
	}
	t.Run("third party declared by model", func(t *testing.T) {
		item := SupplyChainExtractionModelItem{
			Title: "直播场地", ProductServiceType: "直播场地", Description: "有直播场地资源",
			Price: "价格我不知道", PrincipalType: "third_party", PrincipalRelation: "friend", UtteranceKind: "third_party_resource",
			Evidence: []SupplyChainExtractionModelEvidence{
				workerModelEvidence("title", "直播场地"), workerModelEvidence("product_service_type", "直播场地"),
				workerModelEvidence("description", "有直播场地资源"), workerModelEvidence("price", "价格我不知道"),
			},
		}
		run(t, "task-third-party-model", "有直播场地资源，价格我不知道", model.SupplyChainRoleSeller, item,
			SupplyChainSemanticStatusReviewRequired, SupplyChainSemanticPrincipalThirdParty, "friend")
	})
	t.Run("third party detected from text", func(t *testing.T) {
		item := SupplyChainExtractionModelItem{
			Title: "直播场地", ProductServiceType: "直播场地", Description: "朋友有直播场地",
			Price: "价格我不知道",
			Evidence: []SupplyChainExtractionModelEvidence{
				workerModelEvidence("title", "直播场地"), workerModelEvidence("product_service_type", "直播场地"),
				workerModelEvidence("description", "朋友有直播场地"), workerModelEvidence("price", "价格我不知道"),
			},
		}
		run(t, "task-third-party-text", "朋友有直播场地，价格我不知道，也没问能不能介绍", model.SupplyChainRoleSeller, item,
			SupplyChainSemanticStatusReviewRequired, SupplyChainSemanticPrincipalThirdParty, "friend")
	})
	t.Run("withdrawal", func(t *testing.T) {
		item := SupplyChainExtractionModelItem{
			Title: "短视频剪辑", ProductServiceType: "短视频剪辑", Description: "剪辑也不要了",
			Evidence: []SupplyChainExtractionModelEvidence{
				workerModelEvidence("title", "剪辑"), workerModelEvidence("product_service_type", "剪辑"),
				workerModelEvidence("description", "剪辑也不要了"),
			},
		}
		run(t, "task-withdrawal", "剪辑也不要了", model.SupplyChainRoleBuyer, item,
			SupplyChainSemanticStatusWithdrawn, SupplyChainSemanticPrincipalSelf, "")
	})
	t.Run("resolved", func(t *testing.T) {
		item := SupplyChainExtractionModelItem{
			Title: "投流", ProductServiceType: "投流", Description: "投流已经找到了",
			Evidence: []SupplyChainExtractionModelEvidence{
				workerModelEvidence("title", "投流"), workerModelEvidence("product_service_type", "投流"),
				workerModelEvidence("description", "投流已经找到了"),
			},
		}
		run(t, "task-resolved", "投流已经找到了", model.SupplyChainRoleBuyer, item,
			SupplyChainSemanticStatusFulfilled, SupplyChainSemanticPrincipalSelf, "")
	})
	t.Run("correction", func(t *testing.T) {
		item := SupplyChainExtractionModelItem{
			Title: "投流", ProductServiceType: "投流", Description: "刚才说错了", Price: "预算改成八千元",
			UtteranceKind: "correction",
			Evidence: []SupplyChainExtractionModelEvidence{
				workerModelEvidence("title", "投流"), workerModelEvidence("product_service_type", "投流"),
				workerModelEvidence("description", "刚才说错了"), workerModelEvidence("price", "预算改成八千元"),
			},
		}
		run(t, "task-correction", "刚才说错了，投流预算改成八千元", model.SupplyChainRoleBuyer, item,
			SupplyChainSemanticStatusReviewRequired, SupplyChainSemanticPrincipalSelf, "")
	})
}

func TestSupplyChainExtractionWorker_RejectsModelAuthorizationAndStatusOverrides(t *testing.T) {
	run := func(t *testing.T, taskID string, content string, role string, item SupplyChainExtractionModelItem, wantStatus string, wantPrincipal string, wantRelation string) model.SupplyChainItem {
		t.Helper()
		fixture := newSupplyChainWorkerFixture(t, taskID)
		fixture.setSourceContent(content)
		output := SupplyChainExtractionModelOutput{ModelVersion: "synthetic-model-v1"}
		if role == model.SupplyChainRoleBuyer {
			output.Buyers = []SupplyChainExtractionModelItem{item}
			output.Sellers = []SupplyChainExtractionModelItem{}
		} else {
			output.Buyers = []SupplyChainExtractionModelItem{}
			output.Sellers = []SupplyChainExtractionModelItem{item}
		}
		stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{output}}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete || result.ItemCount != 1 {
			t.Fatalf("语义提取失败: result=%+v err=%v", result, err)
		}
		saved, revision := fixture.loadItem(result.ItemIDs[0])
		if saved.Status != wantStatus || saved.PrincipalType != wantPrincipal {
			t.Fatalf("语义状态或主体错误: item=%+v revision=%+v", saved, revision)
		}
		if wantRelation != "" {
			constraints := decodeSupplyChainWorkerJSON(t, revision.ConstraintsJSON)
			if constraints["principal_relation"] != wantRelation {
				t.Fatalf("主体关系未落地: %s", revision.ConstraintsJSON)
			}
		}
		return saved
	}

	baseItem := func(title, productType, description, price string) SupplyChainExtractionModelItem {
		evidence := []SupplyChainExtractionModelEvidence{
			workerModelEvidence("title", title), workerModelEvidence("product_service_type", productType),
			workerModelEvidence("description", description),
		}
		if price != "" {
			evidence = append(evidence, workerModelEvidence("price", price))
		}
		return SupplyChainExtractionModelItem{
			Title: title, ProductServiceType: productType, Description: description, Price: price, Evidence: evidence,
		}
	}

	t.Run("model forged proxy authorization on third party stays review", func(t *testing.T) {
		item := baseItem("直播场地", "直播场地", "有直播场地资源", "价格我不知道")
		item.PrincipalType = "third_party"
		item.PrincipalRelation = "friend"
		item.ProxyAuthorization = true
		run(t, "task-model-proxy-third", "有直播场地资源，价格我不知道", model.SupplyChainRoleSeller, item,
			SupplyChainSemanticStatusReviewRequired, SupplyChainSemanticPrincipalThirdParty, "friend")
	})

	t.Run("model forged proxy authorization on authorized proxy stays review", func(t *testing.T) {
		item := baseItem("直播场地", "直播场地", "有直播场地资源", "价格我不知道")
		item.PrincipalType = "authorized_proxy"
		item.PrincipalRelation = "friend"
		item.ProxyAuthorization = true
		item.UtteranceKind = "proxy_request"
		run(t, "task-model-proxy-authorized", "有直播场地资源，价格我不知道", model.SupplyChainRoleSeller, item,
			SupplyChainSemanticStatusReviewRequired, SupplyChainSemanticPrincipalAuthorizedProxy, "friend")
	})

	for _, test := range []struct {
		name  string
		field func(*SupplyChainExtractionModelItem)
	}{
		{name: "forced withdrawal utterance", field: func(item *SupplyChainExtractionModelItem) { item.UtteranceKind = "withdrawal" }},
		{name: "forced resolved utterance", field: func(item *SupplyChainExtractionModelItem) { item.UtteranceKind = "resolved" }},
		{name: "forced withdrawn status", field: func(item *SupplyChainExtractionModelItem) { item.DesiredStatus = "withdrawn" }},
		{name: "forced fulfilled status", field: func(item *SupplyChainExtractionModelItem) { item.DesiredStatus = "fulfilled" }},
		{name: "forced paused status", field: func(item *SupplyChainExtractionModelItem) { item.DesiredStatus = "paused" }},
		{name: "forced archived status", field: func(item *SupplyChainExtractionModelItem) { item.DesiredStatus = "archived" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := baseItem("投流", "投流", "上海美业投流", "预算3000元")
			test.field(&item)
			run(t, "task-model-status-"+strings.ReplaceAll(test.name, " ", "-"), "我需要上海美业投流，预算3000元", model.SupplyChainRoleBuyer, item,
				SupplyChainSemanticStatusActive, SupplyChainSemanticPrincipalSelf, "")
		})
	}

	t.Run("deterministic proxy request with contact activates authorized proxy", func(t *testing.T) {
		item := baseItem("英语老师", "英语老师", "朋友托我找英语老师", "每小时两百元")
		run(t, "task-deterministic-proxy", "朋友托我找英语老师，可以直接联系我，每小时两百元", model.SupplyChainRoleBuyer, item,
			SupplyChainSemanticStatusActive, SupplyChainSemanticPrincipalAuthorizedProxy, "friend")
	})
}

func TestSupplyChainExtractionWorker_AmbiguousMultiItemWithdrawalStaysReviewRequired(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-ambiguous-withdraw")
	fixture.setSourceContent("剪辑也不要了，投流还需要")
	items := []SupplyChainExtractionModelItem{
		{
			Title: "短视频剪辑", ProductServiceType: "短视频剪辑", Description: "剪辑也不要了",
			Evidence: []SupplyChainExtractionModelEvidence{
				workerModelEvidence("title", "剪辑"), workerModelEvidence("product_service_type", "剪辑"),
				workerModelEvidence("description", "剪辑也不要了"),
			},
		},
		{
			Title: "投流", ProductServiceType: "投流", Description: "投流还需要",
			Evidence: []SupplyChainExtractionModelEvidence{
				workerModelEvidence("title", "投流"), workerModelEvidence("product_service_type", "投流"),
				workerModelEvidence("description", "投流还需要"),
			},
		},
	}
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: items, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, nil)
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete || result.ItemCount != 2 {
		t.Fatalf("多条目语义提取失败: result=%+v err=%v", result, err)
	}
	for _, itemID := range result.ItemIDs {
		saved, _ := fixture.loadItem(itemID)
		if saved.Status != SupplyChainSemanticStatusReviewRequired {
			t.Fatalf("范围不明确的多条目否定必须待复核: %+v", saved)
		}
	}
}

func TestSupplyChainExtractionWorker_ZeroItemsCompletesWithoutItems(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-zero")
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, nil)

	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil {
		t.Fatalf("零条有效结果是业务成功，不应报错: %v", err)
	}
	if result == nil || result.Status != model.SupplyChainStatusComplete || result.ContractStatus != SupplyChainExtractionContractStatusSucceeded || result.ItemCount != 0 || len(result.ItemIDs) != 0 ||
		result.FailureCode != "" || result.Attempts != 1 || result.Retryable {
		t.Fatalf("零条结果状态错误: %+v", result)
	}
	if stub.calls != 1 {
		t.Fatalf("应调用一次模型: %d", stub.calls)
	}
	task := fixture.loadTask()
	if task.Status != model.SupplyChainStatusComplete || task.Attempts != 1 || task.LeaseToken != "" || task.LeaseUntil != nil || task.FailureCode != "" {
		t.Fatalf("任务应按正式状态机完成并清除租约: %+v", task)
	}
	if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainItemRevision{}, "") != 0 ||
		fixture.countRows(&model.SupplyChainItemEvidence{}, "") != 0 || fixture.countRows(&model.SupplyChainTaskItem{}, "") != 0 {
		t.Fatal("零条结果不得伪造条目、修订、证据或任务映射")
	}
	if fixture.countRows(&model.SupplyChainExtractionResult{}, "task_id = ?", fixture.taskID) != 1 {
		t.Fatal("零条结果也应持久化抽取快照以稳定重试")
	}
}

func TestSupplyChainExtractionWorker_PersistsMultipleBuyerAndSellerItemsWithStableOrdinals(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-multi")
	historyOccurredAt := fixture.now.Add(-2 * time.Minute)
	history := model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: fixture.hub.GroupCode, AccountID: fixture.hub.AccountID,
		ConversationID: fixture.hub.ConversationID, MsgID: "msg-history-" + fixture.taskID,
		Direction: "inbound", Status: "received", MsgType: "text", SenderID: fixture.hub.SenderID,
		ReceiverID: "agent", Content: "之前确认需要一百件合金部件", Visibility: "private",
		SentAt: historyOccurredAt, OccurredAt: &historyOccurredAt,
	}
	fixture.mustCreate(&history)
	decoy := model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: "synthetic", AccountID: "other-account",
		ConversationID: "other-conversation", MsgID: "msg-decoy-" + fixture.taskID,
		Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: "other-customer", SenderName: "越权来源", Content: "越权来源内容不得传给模型",
		Visibility: "private", SentAt: fixture.now, OccurredAt: &fixture.now,
	}
	fixture.mustCreate(&decoy)
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1",
		Buyers:       []SupplyChainExtractionModelItem{workerBuyerAlloyItem(), workerBuyerVideoItem()},
		Sellers:      []SupplyChainExtractionModelItem{workerSellerEnglishItem()},
	}}}
	worker := fixture.worker(stub, nil, nil)

	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil {
		t.Fatalf("多条目提取失败: %v", err)
	}
	if result == nil || result.Status != model.SupplyChainStatusComplete || result.ItemCount != 3 || len(result.ItemIDs) != 3 || result.Attempts != 1 {
		t.Fatalf("多条目结果状态错误: %+v", result)
	}
	if stub.calls != 1 || len(stub.inputs) != 1 || len(stub.inputs[0].Messages) != 2 {
		t.Fatalf("模型必须收到冻结的同会话上下文: calls=%d inputs=%+v", stub.calls, stub.inputs)
	}
	inputMessages := stub.inputs[0].Messages
	if inputMessages[0].Content != history.Content || inputMessages[0].OccurredAt.After(inputMessages[1].OccurredAt) ||
		inputMessages[1].ID != uint64(fixture.hub.ID) || inputMessages[1].Ref != fmt.Sprintf("hub:%d", fixture.hub.ID) ||
		inputMessages[1].AuthorID != fixture.hub.SenderID || inputMessages[1].Content != fixture.hub.Content ||
		strings.Contains(inputMessages[0].Content, decoy.Content) || strings.Contains(inputMessages[1].Content, decoy.Content) {
		t.Fatalf("模型输入越权、顺序或身份错误: %+v", inputMessages)
	}
	var taskItems []model.SupplyChainTaskItem
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
		Where("tenant_id = ? AND task_id = ?", supplyChainWorkerTenantID, fixture.taskID).Order("ordinal ASC").Find(&taskItems).Error; err != nil {
		t.Fatal(err)
	}
	if len(taskItems) != 3 || taskItems[0].Ordinal != 1 || taskItems[1].Ordinal != 2 || taskItems[2].Ordinal != 3 {
		t.Fatalf("任务条目序号或数量错误: %+v", taskItems)
	}
	expectedRoles := []string{model.SupplyChainRoleBuyer, model.SupplyChainRoleBuyer, model.SupplyChainRoleSeller}
	for index, taskItem := range taskItems {
		if taskItem.ItemID != result.ItemIDs[index] {
			t.Fatalf("结果条目ID与任务映射不一致: %+v %+v", taskItem, result.ItemIDs)
		}
		var item model.SupplyChainItem
		if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
			Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, taskItem.ItemID).First(&item).Error; err != nil {
			t.Fatal(err)
		}
		if item.Role != expectedRoles[index] || item.Status != model.SupplyChainStatusActive || item.PrincipalType != SupplyChainSemanticPrincipalSelf || item.CurrentRevision != 1 ||
			item.CustomerID != supplyChainWorkerCustomerID || item.SourceAccountID != supplyChainWorkerAccountID {
			t.Fatalf("条目事实或角色错误 ordinal=%d item=%+v", taskItem.Ordinal, item)
		}
		var revisions []model.SupplyChainItemRevision
		if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
			Where("tenant_id = ? AND item_id = ?", supplyChainWorkerTenantID, item.ID).Find(&revisions).Error; err != nil || len(revisions) != 1 {
			t.Fatalf("期望每条目一条修订: %d err=%v", len(revisions), err)
		}
		if revisions[0].ExtractionTaskID != fixture.taskID || revisions[0].ModelVersion != "synthetic-model-v1" {
			t.Fatalf("修订未冻结任务与模型版本: %+v", revisions[0])
		}
		var evidence []model.SupplyChainItemEvidence
		if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
			Where("tenant_id = ? AND item_id = ?", supplyChainWorkerTenantID, item.ID).Find(&evidence).Error; err != nil || len(evidence) == 0 {
			t.Fatalf("缺少字面证据: %d err=%v", len(evidence), err)
		}
		for _, row := range evidence {
			if row.SourceType != "system_message" || row.SystemMessageID != uint64(fixture.hub.ID) ||
				row.ChannelAccountID != supplyChainWorkerAccountID || row.AuthorID != supplyChainWorkerCustomerID ||
				!strings.Contains(fixture.hub.Content, row.QuoteReference) {
				t.Fatalf("证据引用不真实或来源错误: %+v", row)
			}
		}
	}
	task := fixture.loadTask()
	if task.Status != model.SupplyChainStatusComplete || task.LeaseToken != "" || task.LeaseUntil != nil || task.FailureCode != "" {
		t.Fatalf("任务完成状态错误: %+v", task)
	}
}

func TestSupplyChainExtractionWorker_PersistsHistoricalEvidenceSource(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-historical-evidence")
	historyOccurredAt := fixture.now.Add(-2 * time.Minute)
	historicalContent := "历史确认：上海美业投流"
	history := model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: fixture.hub.GroupCode, AccountID: fixture.hub.AccountID,
		ConversationID: fixture.hub.ConversationID, MsgID: "msg-historical-evidence-" + fixture.taskID,
		Direction: "inbound", Status: "received", MsgType: "text", SenderID: fixture.hub.SenderID,
		ReceiverID: "agent", Content: historicalContent, Visibility: "private",
		SentAt: historyOccurredAt, OccurredAt: &historyOccurredAt,
	}
	fixture.mustCreate(&history)
	historicalRef := fmt.Sprintf("hub:%d", history.ID)
	item := SupplyChainExtractionModelItem{
		Title: "上海美业投流", ProductServiceType: "上海美业投流", Description: historicalContent,
		Evidence: []SupplyChainExtractionModelEvidence{
			{Field: "title", Quote: "上海美业投流", MessageRef: historicalRef},
			{Field: "product_service_type", Quote: "上海美业投流", MessageRef: historicalRef},
			{Field: "description", Quote: historicalContent, MessageRef: historicalRef},
		},
	}
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{item}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, nil)

	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete || result.ItemCount != 1 || len(result.ItemIDs) != 1 {
		t.Fatalf("历史证据应完成供应链抽取并生成条目: result=%+v err=%v", result, err)
	}
	if len(stub.inputs) != 1 || len(stub.inputs[0].Messages) != 2 || stub.inputs[0].Messages[0].ID != uint64(history.ID) || stub.inputs[0].Messages[1].ID != uint64(fixture.hub.ID) {
		t.Fatalf("模型输入必须保留按时间排序的历史和触发消息: %+v", stub.inputs)
	}
	var evidence []model.SupplyChainItemEvidence
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
		Where("tenant_id = ? AND item_id = ?", supplyChainWorkerTenantID, result.ItemIDs[0]).Find(&evidence).Error; err != nil {
		t.Fatal(err)
	}
	if len(evidence) != 3 {
		t.Fatalf("历史证据数量错误: %+v", evidence)
	}
	historyDigest := sha256.Sum256([]byte(historicalContent))
	expectedContentHash := hex.EncodeToString(historyDigest[:])
	for _, row := range evidence {
		if row.SourceType != "system_message" || row.SystemMessageID != uint64(history.ID) ||
			row.ChannelAccountID != history.AccountID || row.ConversationID != history.ConversationID ||
			row.AuthorID != history.SenderID || row.OccurredAt.IsZero() || !row.OccurredAt.Equal(historyOccurredAt) ||
			row.ContentHash != expectedContentHash || !strings.Contains(historicalContent, row.QuoteReference) {
			t.Fatalf("历史证据来源信息未完整保留: %+v", row)
		}
	}
}

func TestSupplyChainExtractionWorker_RejectsChangedFrozenSourceBeforeSavingResult(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-frozen-source-changed")
	historyOccurredAt := fixture.now.Add(-2 * time.Minute)
	historicalContent := "历史确认：上海美业投流"
	history := model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: fixture.hub.GroupCode, AccountID: fixture.hub.AccountID,
		ConversationID: fixture.hub.ConversationID, MsgID: "msg-frozen-source-changed-" + fixture.taskID,
		Direction: "inbound", Status: "received", MsgType: "text", SenderID: fixture.hub.SenderID,
		ReceiverID: "agent", Content: historicalContent, Visibility: "private",
		SentAt: historyOccurredAt, OccurredAt: &historyOccurredAt,
	}
	fixture.mustCreate(&history)
	historicalRef := fmt.Sprintf("hub:%d", history.ID)
	item := SupplyChainExtractionModelItem{
		Title: "上海美业投流", ProductServiceType: "上海美业投流", Description: historicalContent,
		Evidence: []SupplyChainExtractionModelEvidence{
			{Field: "title", Quote: "上海美业投流", MessageRef: historicalRef},
			{Field: "product_service_type", Quote: "上海美业投流", MessageRef: historicalRef},
			{Field: "description", Quote: historicalContent, MessageRef: historicalRef},
		},
	}
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{item}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	stub.onCall = func(_ context.Context, call int) {
		if call != 1 {
			return
		}
		recalledAt := fixture.now.Add(time.Second)
		if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, history.ID).
			Update("recalled_at", recalledAt).Error; err != nil {
			t.Fatalf("模型调用期间撤回历史来源失败: %v", err)
		}
	}
	worker := fixture.worker(stub, nil, nil)

	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != "cancelled" || result.FailureCode != SupplyChainExtractionFailureSourceUnavailable || result.Retryable {
		t.Fatalf("冻结来源在模型后被撤回时必须取消任务: result=%+v err=%v", result, err)
	}
	if fixture.countRows(&model.SupplyChainExtractionResult{}, "task_id = ?", fixture.taskID) != 0 ||
		fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainTaskItem{}, "") != 0 {
		t.Fatal("冻结来源变化后不得保存抽取结果或草稿")
	}
}

func TestSupplyChainExtractionWorker_RetryReusesPersistedExtractionAndOrdinals(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-retry")
	writer := &supplyChainWorkerFailingWriter{base: fixture.baseWriter(), failAt: 2, failCode: errors.New("transient persistence failure")}
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1",
		Buyers:       []SupplyChainExtractionModelItem{workerBuyerAlloyItem(), workerBuyerVideoItem()},
		Sellers:      []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, writer, nil)

	first, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil {
		t.Fatalf("首次部分持久化失败应返回可重试状态而不是崩溃: %v", err)
	}
	if first == nil || first.Status != model.SupplyChainStatusPending || first.FailureCode != SupplyChainExtractionFailurePersistenceFailed ||
		!first.Retryable || first.ItemCount != 1 || len(first.ItemIDs) != 1 || first.Attempts != 1 {
		t.Fatalf("首次部分持久化结果错误: %+v", first)
	}
	firstTask := fixture.loadTask()
	if firstTask.Status != model.SupplyChainStatusPending || firstTask.FailureCode != SupplyChainExtractionFailurePersistenceFailed ||
		firstTask.LeaseToken != "" || firstTask.LeaseUntil != nil || firstTask.Attempts != 1 {
		t.Fatalf("首次失败任务应待重试并清租约: %+v", firstTask)
	}
	var firstTaskItems []model.SupplyChainTaskItem
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
		Where("tenant_id = ? AND task_id = ?", supplyChainWorkerTenantID, fixture.taskID).Order("ordinal ASC").Find(&firstTaskItems).Error; err != nil {
		t.Fatal(err)
	}
	if len(firstTaskItems) != 1 || firstTaskItems[0].Ordinal != 1 || firstTaskItems[0].ItemID != first.ItemIDs[0] {
		t.Fatalf("首次持久化映射错误: %+v", firstTaskItems)
	}
	if fixture.countRows(&model.SupplyChainExtractionResult{}, "task_id = ?", fixture.taskID) != 1 ||
		fixture.countRows(&model.SupplyChainItem{}, "") != 1 || fixture.countRows(&model.SupplyChainItemRevision{}, "") != 1 {
		t.Fatal("首次失败前应已保存抽取快照和首条事实")
	}
	firstTaskSnapshot := fixture.loadTask()
	newerHistoryOccurredAt := fixture.now.Add(-30 * time.Second)
	fixture.mustCreate(&model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: fixture.hub.GroupCode, AccountID: fixture.hub.AccountID,
		ConversationID: fixture.hub.ConversationID, MsgID: "msg-retry-newer-" + fixture.taskID,
		Direction: "inbound", Status: "received", MsgType: "text", SenderID: fixture.hub.SenderID,
		ReceiverID: "agent", Content: "重试前新增的上下文", Visibility: "private",
		SentAt: newerHistoryOccurredAt, OccurredAt: &newerHistoryOccurredAt,
	})
	stub.outputs = []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1",
		Buyers:       []SupplyChainExtractionModelItem{},
		Sellers:      []SupplyChainExtractionModelItem{},
	}}

	second, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil {
		t.Fatalf("重试应完成剩余条目: %v", err)
	}
	if second == nil || second.Status != model.SupplyChainStatusComplete || second.ItemCount != 2 || len(second.ItemIDs) != 2 ||
		second.Attempts != 2 || !second.ReusedExtraction || second.ItemIDs[0] != first.ItemIDs[0] {
		t.Fatalf("重试结果未复用已持久化快照或序号: %+v", second)
	}
	if stub.calls != 1 {
		t.Fatalf("重试不得再次调用模型: calls=%d", stub.calls)
	}
	secondTaskSnapshot := fixture.loadTask()
	if secondTaskSnapshot.ContextSnapshotJSON != firstTaskSnapshot.ContextSnapshotJSON ||
		secondTaskSnapshot.ContextSnapshotHash != firstTaskSnapshot.ContextSnapshotHash ||
		secondTaskSnapshot.ContextMessageCount != firstTaskSnapshot.ContextMessageCount {
		t.Fatalf("重试不得因新历史扩大冻结上下文: first=%+v second=%+v", firstTaskSnapshot, secondTaskSnapshot)
	}
	var taskItems []model.SupplyChainTaskItem
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
		Where("tenant_id = ? AND task_id = ?", supplyChainWorkerTenantID, fixture.taskID).Order("ordinal ASC").Find(&taskItems).Error; err != nil {
		t.Fatal(err)
	}
	if len(taskItems) != 2 || taskItems[0].ItemID != first.ItemIDs[0] || taskItems[0].Ordinal != 1 || taskItems[1].Ordinal != 2 {
		t.Fatalf("重试后序号或条目ID发生变化: %+v", taskItems)
	}
	if fixture.countRows(&model.SupplyChainItem{}, "") != 2 || fixture.countRows(&model.SupplyChainItemRevision{}, "") != 2 ||
		fixture.countRows(&model.SupplyChainTaskItem{}, "") != 2 ||
		fixture.countRows(&model.SupplyChainExtractionResult{}, "task_id = ?", fixture.taskID) != 1 {
		t.Fatal("重试不得新增修订、任务映射或抽取快照")
	}
	task := fixture.loadTask()
	if task.Status != model.SupplyChainStatusComplete || task.Attempts != 2 || task.FailureCode != "" || task.LeaseToken != "" {
		t.Fatalf("重试完成后的任务状态错误: %+v", task)
	}
}

func TestSupplyChainExtractionWorker_RecordsTruncatedContextCoverage(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-truncated-context")
	olderOccurredAt := fixture.now.Add(-4 * time.Minute)
	newerOccurredAt := fixture.now.Add(-2 * time.Minute)
	fixture.mustCreate(&model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: fixture.hub.GroupCode, AccountID: fixture.hub.AccountID,
		ConversationID: fixture.hub.ConversationID, MsgID: "msg-truncated-older", Direction: "inbound",
		Status: "received", MsgType: "text", SenderID: fixture.hub.SenderID, ReceiverID: "agent",
		Content: "更早的一段历史", Visibility: "private", SentAt: olderOccurredAt, OccurredAt: &olderOccurredAt,
	})
	fixture.mustCreate(&model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: fixture.hub.GroupCode, AccountID: fixture.hub.AccountID,
		ConversationID: fixture.hub.ConversationID, MsgID: "msg-truncated-newer", Direction: "inbound",
		Status: "received", MsgType: "text", SenderID: fixture.hub.SenderID, ReceiverID: "agent",
		Content: "较新的历史消息", Visibility: "private", SentAt: newerOccurredAt, OccurredAt: &newerOccurredAt,
	})
	budget := len([]rune(fixture.hub.Content)) + len([]rune("较新的历史消息"))
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, func(config *SupplyChainExtractionWorkerConfig) {
		config.ContextCharacterBudget = budget
	})
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete || stub.calls != 1 {
		t.Fatalf("预算内最新历史应完成上下文冻结: result=%+v err=%v calls=%d", result, err, stub.calls)
	}
	task := fixture.loadTask()
	if task.ContextCoverage != "truncated" || !task.ContextTruncated || task.ContextMessageCount != 2 ||
		task.ContextUnprocessed != "messages_before_selected=1" {
		t.Fatalf("上下文覆盖信息必须精确记录未处理前缀: %+v", task)
	}
	if task.ContextStartAt == nil || !task.ContextStartAt.Equal(newerOccurredAt) || task.ContextEndAt == nil || !task.ContextEndAt.Equal(supplyChainSourceOccurredAt(&fixture.hub)) {
		t.Fatalf("上下文范围必须覆盖实际选中的历史和触发消息: %+v", task)
	}
	if len(stub.inputs) != 1 || len(stub.inputs[0].Messages) != 2 || stub.inputs[0].Messages[0].Content != "较新的历史消息" ||
		stub.inputs[0].Messages[1].ID != uint64(fixture.hub.ID) {
		t.Fatalf("模型只能收到按时间排序的连续上下文: %+v", stub.inputs)
	}
}

func TestSupplyChainExtractionWorker_CancelsWhenTriggerExceedsContextBudget(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-trigger-over-budget")
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, func(config *SupplyChainExtractionWorkerConfig) {
		config.ContextCharacterBudget = len([]rune(fixture.hub.Content)) - 1
	})
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != "cancelled" ||
		result.FailureCode != SupplyChainExtractionFailureContextUnavailable || result.Retryable || stub.calls != 0 {
		t.Fatalf("触发消息超预算必须取消且不得调用模型: result=%+v err=%v calls=%d", result, err, stub.calls)
	}
	if fixture.countRows(&model.SupplyChainExtractionResult{}, "task_id = ?", fixture.taskID) != 0 ||
		fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainTaskItem{}, "") != 0 {
		t.Fatal("触发消息超预算后不得保存抽取结果或事实")
	}
	task := fixture.loadTask()
	if task.Status != "cancelled" || task.FailureCode != SupplyChainExtractionFailureContextUnavailable ||
		task.ContextSnapshotJSON != "{}" || task.ContextMessageCount != 0 {
		t.Fatalf("超预算取消不得生成不完整快照: %+v", task)
	}
}

func TestSupplyChainExtractionWorker_CancelsOnRevokedChangedAndInvalidSource(t *testing.T) {
	t.Run("authorization revoked before claim", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-revoked")
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, supplyChainWorkerScopeID).
			Update("status", model.SupplyChainStatusRevoked).Error; err != nil {
			t.Fatal(err)
		}
		stub := &supplyChainWorkerModelStub{}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("撤权取消任务不应返回技术错误: %v", err)
		}
		if result == nil || result.Status == model.SupplyChainStatusRunning || result.FailureCode == "" || stub.calls != 0 {
			t.Fatalf("撤权后不得继续模型或执行: result=%+v calls=%d", result, stub.calls)
		}
		task := fixture.loadTask()
		if task.Status != "cancelled" || task.FailureCode != "authorization_revoked" || task.LeaseToken != "" || task.LeaseUntil != nil {
			t.Fatalf("撤权任务必须取消并清租约: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("撤权后不得落库或保存抽取快照")
		}
	})
	t.Run("binding version changed during model call", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-changed")
		stub := &supplyChainWorkerModelStub{
			outputs: []SupplyChainExtractionModelOutput{{ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{workerBuyerAlloyItem()}, Sellers: []SupplyChainExtractionModelItem{}}},
			onCall: func(context.Context, int) {
				if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
					Where("tenant_id = ? AND channel_account_id = ?", supplyChainWorkerTenantID, supplyChainWorkerAccountID).
					Update("version", gorm.Expr("version + 1")).Error; err != nil {
					t.Fatal(err)
				}
			},
		}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("版本变化取消任务不应返回技术错误: %v", err)
		}
		if result == nil || result.Status != "cancelled" || stub.calls != 1 {
			t.Fatalf("版本变化后应取消任务且不落库: result=%+v calls=%d", result, stub.calls)
		}
		task := fixture.loadTask()
		if task.Status != "cancelled" || task.FailureCode != "authorization_changed" || task.LeaseToken != "" || task.LeaseUntil != nil {
			t.Fatalf("版本变化任务必须取消并清租约: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("版本变化后不得保存事实或抽取快照")
		}
	})
	t.Run("source recalled before model", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-recalled")
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, fixture.hub.ID).
			Update("recalled_at", fixture.now).Error; err != nil {
			t.Fatal(err)
		}
		stub := &supplyChainWorkerModelStub{}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("来源失效取消任务不应返回技术错误: %v", err)
		}
		if result == nil || result.Status != "cancelled" || result.FailureCode != SupplyChainExtractionFailureSourceUnavailable || stub.calls != 0 {
			t.Fatalf("来源失效必须取消且不得调用模型: result=%+v calls=%d", result, stub.calls)
		}
		task := fixture.loadTask()
		if task.Status != "cancelled" || task.FailureCode != SupplyChainExtractionFailureSourceUnavailable || task.LeaseToken != "" || task.LeaseUntil != nil {
			t.Fatalf("来源失效任务必须取消并清租约: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("来源失效后不得保存事实或抽取快照")
		}
	})
}

func TestSupplyChainExtractionWorker_FailsClosedOnModelFailures(t *testing.T) {
	t.Run("unavailable retryable then success", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-unavailable")
		successOutput := SupplyChainExtractionModelOutput{ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{workerBuyerAlloyItem()}, Sellers: []SupplyChainExtractionModelItem{}}
		stub := &supplyChainWorkerModelStub{
			errs:    []error{errors.New("upstream unavailable"), nil},
			outputs: []SupplyChainExtractionModelOutput{successOutput, successOutput},
		}
		worker := fixture.worker(stub, nil, nil)
		first, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("模型不可用应记录可重试失败: %v", err)
		}
		if first == nil || first.Status != model.SupplyChainStatusPending || first.ContractStatus != SupplyChainExtractionContractStatusRetryableFail || first.FailureCode != SupplyChainExtractionFailureModelUnavailable ||
			!first.Retryable || first.ItemCount != 0 || first.Attempts != 1 {
			t.Fatalf("模型不可用结果错误: %+v", first)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusPending || task.FailureCode != SupplyChainExtractionFailureModelUnavailable ||
			task.LeaseToken != "" || task.LeaseUntil != nil || task.Attempts != 1 {
			t.Fatalf("模型不可用任务状态错误: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("模型不可用时不得伪造条目或保存快照")
		}
		second, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("模型恢复后重试应成功: %v", err)
		}
		if second == nil || second.Status != model.SupplyChainStatusComplete || second.ItemCount != 1 || second.Attempts != 2 || stub.calls != 2 {
			t.Fatalf("模型恢复重试结果错误: second=%+v calls=%d", second, stub.calls)
		}
	})
	t.Run("timeout retryable", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-timeout")
		stub := &supplyChainWorkerModelStub{block: true}
		worker := fixture.worker(stub, nil, func(config *SupplyChainExtractionWorkerConfig) {
			config.ModelTimeout = 20 * time.Millisecond
		})
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("模型超时应记录可重试失败: %v", err)
		}
		if result == nil || result.Status != model.SupplyChainStatusPending || result.FailureCode != SupplyChainExtractionFailureModelTimeout ||
			!result.Retryable || result.ItemCount != 0 || result.Attempts != 1 || stub.calls != 1 {
			t.Fatalf("模型超时结果错误: %+v", result)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusPending || task.FailureCode != SupplyChainExtractionFailureModelTimeout || task.LeaseToken != "" || task.LeaseUntil != nil {
			t.Fatalf("模型超时任务状态错误: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("模型超时不得伪造条目或保存快照")
		}
	})
	t.Run("invalid evidence terminal", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-evidence")
		badItem := workerBuyerAlloyItem()
		badItem.Evidence = append([]SupplyChainExtractionModelEvidence(nil), badItem.Evidence...)
		badItem.Evidence[0].Quote = "伪造原话不在来源消息"
		stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
			ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{badItem}, Sellers: []SupplyChainExtractionModelItem{},
		}}}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("证据非法应记录终态失败: %v", err)
		}
		if result == nil || result.Status != model.SupplyChainStatusFailed || result.FailureCode != SupplyChainExtractionFailureEvidenceInvalid ||
			result.Retryable || result.ItemCount != 0 || result.Attempts != 1 {
			t.Fatalf("非法证据结果错误: %+v", result)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusFailed || task.FailureCode != SupplyChainExtractionFailureEvidenceInvalid ||
			task.LeaseToken != "" || task.LeaseUntil != nil || task.Attempts != 1 {
			t.Fatalf("非法证据任务状态错误: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainTaskItem{}, "") != 0 ||
			fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("非法证据不得落库部分条目")
		}
	})
	t.Run("invalid structured output terminal", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-output-invalid")
		stub := &supplyChainWorkerModelStub{errs: []error{ErrSupplyChainExtractionModelOutputInvalid}}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("输出无效应记录终态失败: %v", err)
		}
		if result == nil || result.Status != model.SupplyChainStatusFailed || result.FailureCode != SupplyChainExtractionFailureModelOutputInvalid ||
			result.Retryable || result.ItemCount != 0 || stub.calls != 1 {
			t.Fatalf("输出无效结果错误: %+v", result)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusFailed || task.FailureCode != SupplyChainExtractionFailureModelOutputInvalid || task.LeaseToken != "" {
			t.Fatalf("输出无效任务状态错误: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("输出无效不得落库或保存快照")
		}
	})
	t.Run("max attempts makes retryable failure terminal", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-exhausted")
		stub := &supplyChainWorkerModelStub{errs: []error{errors.New("upstream unavailable")}}
		worker := fixture.worker(stub, nil, func(config *SupplyChainExtractionWorkerConfig) {
			config.MaxAttempts = 1
		})
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil {
			t.Fatalf("达到最大尝试应记录终态失败: %v", err)
		}
		if result == nil || result.Status != model.SupplyChainStatusFailed || result.ContractStatus != SupplyChainExtractionContractStatusFailed || result.FailureCode != SupplyChainExtractionFailureModelUnavailable ||
			result.Retryable || result.Attempts != 1 {
			t.Fatalf("达到最大尝试结果错误: %+v", result)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusFailed || task.FailureCode != SupplyChainExtractionFailureModelUnavailable || task.LeaseToken != "" {
			t.Fatalf("达到最大尝试任务状态错误: %+v", task)
		}
	})
}

func TestSupplyChainExtractionWorker_RejectsLeaseLossAndConcurrentClaimWithoutWrite(t *testing.T) {
	t.Run("lease lost during model execution", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-lease-loss")
		stub := &supplyChainWorkerModelStub{
			outputs: []SupplyChainExtractionModelOutput{{ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{workerBuyerAlloyItem()}, Sellers: []SupplyChainExtractionModelItem{}}},
			onCall: func(context.Context, int) {
				newLease := fixture.now.Add(time.Minute)
				if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).Model(&model.SupplyChainTask{}).
					Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, fixture.taskID).
					Updates(map[string]any{"status": model.SupplyChainStatusRunning, "lease_token": "other-owner-lease", "lease_until": &newLease}).Error; err != nil {
					t.Fatal(err)
				}
			},
		}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if !errors.Is(err, ErrSupplyChainExtractionLeaseLost) {
			t.Fatalf("租约丢失必须拒绝继续写入: result=%+v err=%v", result, err)
		}
		if result == nil || result.Status != SupplyChainExtractionWorkerStatusLeaseLost || result.ItemCount != 0 {
			t.Fatalf("租约丢失结果错误: %+v", result)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusRunning || task.LeaseToken != "other-owner-lease" || task.FailureCode != "" {
			t.Fatalf("租约丢失后不得覆盖其他执行者任务: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainTaskItem{}, "") != 0 ||
			fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("租约丢失后不得写入事实、任务映射或快照")
		}
	})
	t.Run("concurrent claim skips running task", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-concurrent")
		leaseUntil := fixture.now.Add(time.Minute)
		if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).Model(&model.SupplyChainTask{}).
			Where("tenant_id = ? AND id = ?", supplyChainWorkerTenantID, fixture.taskID).
			Updates(map[string]any{"status": model.SupplyChainStatusRunning, "attempts": 1, "lease_token": "active-lease", "lease_until": &leaseUntil}).Error; err != nil {
			t.Fatal(err)
		}
		stub := &supplyChainWorkerModelStub{}
		worker := fixture.worker(stub, nil, nil)
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if err != nil || result == nil || result.Status != SupplyChainExtractionWorkerStatusSkipped || stub.calls != 0 {
			t.Fatalf("并发领取运行中任务应跳过且不调用模型: result=%+v err=%v calls=%d", result, err, stub.calls)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusRunning || task.LeaseToken != "active-lease" || task.Attempts != 1 {
			t.Fatalf("并发跳过不得改动任务租约: %+v", task)
		}
		if fixture.countRows(&model.SupplyChainItem{}, "") != 0 || fixture.countRows(&model.SupplyChainExtractionResult{}, "") != 0 {
			t.Fatal("并发跳过不得写入")
		}
	})
}

func TestSupplyChainExtractionWorker_ProductionFailClosedAndDueBatch(t *testing.T) {
	t.Run("production constructor disabled without feature and model config", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-production-disabled")
		t.Setenv("SUPPLY_CHAIN_EXTRACTION_ENABLED", "")
		t.Setenv("SUPPLY_CHAIN_EXTRACTION_MODEL_VERSION", "")
		worker := NewProductionSupplyChainExtractionWorker(SupplyChainExtractionWorkerDependencies{
			TaskRepository:   repository.NewSupplyChainTaskWorkerRepositoryWithDB(fixture.db),
			SourceAuthorizer: repository.NewSupplyChainExtractionSourceStoreWithDB(fixture.db),
			DraftWriter:      repository.NewSupplyChainDraftRepositoryWithDB(fixture.db),
		})
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if !errors.Is(err, ErrSupplyChainExtractionWorkerDisabled) || result != nil {
			t.Fatalf("生产默认未启用必须 fail-closed 不执行: result=%+v err=%v", result, err)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusPending || task.Attempts != 0 || task.LeaseToken != "" {
			t.Fatalf("未启用时不得领取任务: %+v", task)
		}
	})
	t.Run("disabled injected worker does not call model", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-disabled")
		stub := &supplyChainWorkerModelStub{}
		worker := fixture.worker(stub, nil, func(config *SupplyChainExtractionWorkerConfig) {
			config.Enabled = false
		})
		result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
		if !errors.Is(err, ErrSupplyChainExtractionWorkerDisabled) || result != nil || stub.calls != 0 {
			t.Fatalf("功能未启用必须 fail-closed: result=%+v err=%v calls=%d", result, err, stub.calls)
		}
		task := fixture.loadTask()
		if task.Status != model.SupplyChainStatusPending || task.Attempts != 0 {
			t.Fatalf("未启用时不得领取任务: %+v", task)
		}
	})
	t.Run("due batch runs pending task once", func(t *testing.T) {
		fixture := newSupplyChainWorkerFixture(t, "task-batch")
		stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
			ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{workerBuyerAlloyItem()}, Sellers: []SupplyChainExtractionModelItem{},
		}}}
		worker := fixture.worker(stub, nil, nil)
		results, err := worker.RunSupplyChainExtractionWorkerOnce(fixture.ctx, supplyChainWorkerTenantID, 10)
		if err != nil {
			t.Fatalf("单轮批量执行失败: %v", err)
		}
		if len(results) != 1 || results[0] == nil || results[0].Status != model.SupplyChainStatusComplete || results[0].ItemCount != 1 || stub.calls != 1 {
			t.Fatalf("单轮批量结果错误: results=%+v calls=%d", results, stub.calls)
		}
	})
}

func TestSupplyChainExtractionWorker_VerifiedCorrectionAppendsRevisionOnLinkedItem(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-correct-base")
	fixture.setSourceContent("我需要上海美业抖音信息流投放，预算人民币8000元/项目。")
	baseItem := SupplyChainExtractionModelItem{
		Title: "抖音信息流投放", ProductServiceType: "抖音信息流投放", Description: "上海美业抖音信息流投放",
		Price: "预算人民币8000元/项目",
		PriceFact: &SupplyChainExtractionModelPriceFact{
			Kind: "budget", Currency: "CNY", Amount: "8000", Unit: "元",
			BillingPeriod: "project", TaxIncluded: "included", RawExpression: "预算人民币8000元/项目",
		},
		Evidence: []SupplyChainExtractionModelEvidence{
			workerModelEvidence("title", "抖音信息流投放"),
			workerModelEvidence("product_service_type", "抖音信息流投放"),
			workerModelEvidence("description", "上海美业抖音信息流投放"),
			workerModelEvidence("price", "预算人民币8000元/项目"),
		},
	}
	baseOutput := SupplyChainExtractionModelOutput{ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{baseItem}, Sellers: []SupplyChainExtractionModelItem{}}
	baseWorker := fixture.worker(&supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{baseOutput}}, nil, nil)
	baseResult, baseErr := baseWorker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if baseErr != nil || baseResult == nil || baseResult.Status != model.SupplyChainStatusComplete || len(baseResult.ItemIDs) != 1 {
		t.Fatalf("基础提取失败: result=%+v err=%v", baseResult, baseErr)
	}
	linkedItem, _ := fixture.loadItem(baseResult.ItemIDs[0])
	if linkedItem.CurrentRevision != 1 || linkedItem.Status != model.SupplyChainStatusActive {
		t.Fatalf("基础条目状态错误: %+v", linkedItem)
	}

	// 同库克隆第二条任务与消息行，避免新建 fixture 时清空已持久化条目
	occurredAt := fixture.now.Add(-time.Minute)
	correctionHub := model.MessageHub{
		TenantID: supplyChainWorkerTenantID, GroupCode: "synthetic", AccountID: supplyChainWorkerAccountID,
		ConversationID: "conversation-task-correct-fix", MsgID: "msg-task-correct-fix",
		Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: supplyChainWorkerCustomerID, SenderName: "合成客户",
		Content: "更正一下，预算改成人民币9000元/项目。", Visibility: "private",
		SentAt: occurredAt, OccurredAt: &occurredAt,
	}
	fixture.mustCreate(&correctionHub)
	correctionTask := model.SupplyChainTask{
		ID: "task-correct-fix", TenantID: supplyChainWorkerTenantID, EventID: "event-task-correct-fix",
		SystemMessageID: uint64(correctionHub.ID), ChannelAccountID: supplyChainWorkerAccountID,
		AgentID: fixture.agent.ID, AgentVersion: fixture.agent.Version, ConfigurationVersion: fixture.binding.Version,
		AuthorizationID: fixture.scope.ID, AuthorizationVersion: fixture.scope.Version,
		AccountGroupID: fixture.group.GroupID, AccountGroupVersion: fixture.group.Version,
		Status: model.SupplyChainStatusPending,
	}
	fixture.mustCreate(&correctionTask)
	correctedItem := baseItem
	correctedItem.Price = "预算人民币9000元/项目"
	correctedItem.PriceFact = &SupplyChainExtractionModelPriceFact{
		Kind: "budget", Currency: "CNY", Amount: "9000", Unit: "元",
		BillingPeriod: "project", TaxIncluded: "included", RawExpression: "预算人民币9000元/项目",
	}
	correctedItem.Evidence = []SupplyChainExtractionModelEvidence{
		workerModelEvidence("title", "预算改成人民币9000元/项目"),
		workerModelEvidence("product_service_type", "预算改成人民币9000元/项目"),
		workerModelEvidence("description", "预算改成人民币9000元/项目"),
		workerModelEvidence("price", "预算改成人民币9000元/项目"),
	}
	correctedItem.AssociationIntent = string(SupplyChainAssociationCorrectItem)
	correctedItem.LinkedItemID = linkedItem.ID
	correctedItem.ExpectedRevision = linkedItem.CurrentRevision
	correctionOutput := SupplyChainExtractionModelOutput{ModelVersion: "synthetic-model-v2", Buyers: []SupplyChainExtractionModelItem{correctedItem}, Sellers: []SupplyChainExtractionModelItem{}}
	correctionWorker := fixture.worker(&supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{correctionOutput}}, nil, nil)
	correctionResult, correctionErr := correctionWorker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, "task-correct-fix")
	if correctionErr != nil || correctionResult == nil || correctionResult.Status != model.SupplyChainStatusComplete || len(correctionResult.ItemIDs) != 1 {
		t.Fatalf("更正提取失败: result=%+v err=%v", correctionResult, correctionErr)
	}
	if correctionResult.ItemIDs[0] != linkedItem.ID {
		t.Fatalf("更正必须复用原条目: got=%s want=%s", correctionResult.ItemIDs[0], linkedItem.ID)
	}
	updatedItem, updatedRevision := fixture.loadItem(correctionResult.ItemIDs[0])
	if updatedItem.CurrentRevision != 2 {
		t.Fatalf("更正应推进修订号: %+v", updatedItem)
	}
	if updatedItem.Status != SupplyChainSemanticStatusReviewRequired || updatedRevision.StatusReason != "normalized_review_required" {
		t.Fatalf("更正条目必须人工复核: item=%+v revision=%+v", updatedItem, updatedRevision)
	}
	if updatedRevision.ExtractionTaskID != "task-correct-fix" || updatedRevision.ModelVersion != "synthetic-model-v2" {
		t.Fatalf("修订未记录来源任务与模型版本: %+v", updatedRevision)
	}
	price := decodeSupplyChainWorkerJSON(fixture.t, updatedRevision.PriceJSON)
	if price["amount"] != "9000" {
		t.Fatalf("更正价格未落地: %s", updatedRevision.PriceJSON)
	}
	var taskItems []model.SupplyChainTaskItem
	if err := fixture.db.WithContext(tenant.WithSystemScope(fixture.ctx)).
		Where("tenant_id = ? AND task_id = ?", supplyChainWorkerTenantID, "task-correct-fix").Find(&taskItems).Error; err != nil || len(taskItems) != 1 {
		t.Fatalf("任务条目映射错误: %v", err)
	}
	if taskItems[0].ItemID != linkedItem.ID {
		t.Fatalf("任务条目应映射到原条目: %+v", taskItems[0])
	}
	if fixture.countRows(&model.SupplyChainItem{}, "") != 1 {
		t.Fatalf("更正不应新建条目: %d", fixture.countRows(&model.SupplyChainItem{}, ""))
	}
}

func TestSupplyChainExtractionWorker_LoadsRevisionExtractionModelAndPrompt(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-runtime-model")
	revision := model.SupplyChainAgentRevision{
		TenantID: supplyChainWorkerTenantID, AgentID: fixture.agent.ID, Version: fixture.agent.Version,
		Name: fixture.agent.Name, Status: fixture.agent.Status, Description: "修订说明",
		ExtractionModel: "revision-model", BusinessPrompt: "仅提取合金部件", MatchingPrompt: "排序专用提示",
		MatchingConditionsJSON: "{}", RecallRankingJSON: "{}", ReviewPolicyJSON: "{}",
	}
	fixture.mustCreate(&revision)
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{workerBuyerAlloyItem()}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, nil)
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete {
		t.Fatalf("worker with revision config failed: result=%+v err=%v", result, err)
	}
	if len(stub.inputs) != 1 || stub.inputs[0].RequestModel != "revision-model" || stub.inputs[0].UserPrompt != "仅提取合金部件" {
		t.Fatalf("worker must pass revision extraction model and prompt to model input: %+v", stub.inputs)
	}
	if strings.Contains(stub.inputs[0].UserPrompt, "排序专用提示") {
		t.Fatalf("matching prompt must not enter extraction model input: %+v", stub.inputs)
	}
}

func TestSupplyChainExtractionWorker_LeavesRequestModelEmptyWithoutRevision(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-no-revision-model")
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Buyers: []SupplyChainExtractionModelItem{workerBuyerAlloyItem()}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, nil)
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete {
		t.Fatalf("worker without revision failed: result=%+v err=%v", result, err)
	}
	if len(stub.inputs) != 1 || stub.inputs[0].RequestModel != "" || stub.inputs[0].UserPrompt != "" {
		t.Fatalf("worker without revision must leave model empty for env fallback: %+v", stub.inputs)
	}
}

func TestSupplyChainExtractionWorker_PersistsActualModelTrace(t *testing.T) {
	fixture := newSupplyChainWorkerFixture(t, "task-model-trace")
	stub := &supplyChainWorkerModelStub{outputs: []SupplyChainExtractionModelOutput{{
		ModelVersion: "synthetic-model-v1", Provider: "merchant-sensenova-t18", ActualModel: "sensenova-6.8-flash-lite",
		RequestedModel: "qwen-plus", ModelFallbackReason: "requested_model_unavailable",
		Buyers: []SupplyChainExtractionModelItem{}, Sellers: []SupplyChainExtractionModelItem{},
	}}}
	worker := fixture.worker(stub, nil, nil)
	result, err := worker.RunSupplyChainExtractionTaskOnce(fixture.ctx, supplyChainWorkerTenantID, fixture.taskID)
	if err != nil || result == nil || result.Status != model.SupplyChainStatusComplete {
		t.Fatalf("模型追踪提取任务应完成: result=%+v err=%v", result, err)
	}
	if result.Provider != "merchant-sensenova-t18" || result.ActualModel != "sensenova-6.8-flash-lite" ||
		result.RequestedModel != "qwen-plus" || result.ModelFallbackReason != "requested_model_unavailable" {
		t.Fatalf("worker result must expose model trace: %+v", result)
	}
	var saved model.SupplyChainExtractionResult
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND task_id = ?", supplyChainWorkerTenantID, fixture.taskID).First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Provider != "merchant-sensenova-t18" || saved.ActualModel != "sensenova-6.8-flash-lite" ||
		saved.RequestedModel != "qwen-plus" || saved.ModelFallbackReason != "requested_model_unavailable" {
		t.Fatalf("persisted extraction result must keep actual model trace: %+v", saved)
	}
}

func TestSupplyChainExtractionWorkerLeaseCoversModelTimeout(t *testing.T) {
	worker := NewSupplyChainExtractionWorker(SupplyChainExtractionWorkerDependencies{
		Config: SupplyChainExtractionWorkerConfig{ModelTimeout: 10 * time.Minute, LeaseDuration: 5 * time.Minute},
	})
	if worker.leaseDuration <= worker.modelTimeout {
		t.Fatalf("租约必须覆盖模型超时，实际 lease=%s timeout=%s", worker.leaseDuration, worker.modelTimeout)
	}
}

func TestSupplyChainExtractionWorkerConfigFromEnvDefaults(t *testing.T) {
	t.Setenv("SUPPLY_CHAIN_EXTRACTION_LEASE_SECONDS", "")
	t.Setenv("SUPPLY_CHAIN_EXTRACTION_TIMEOUT_MS", "")
	config := SupplyChainExtractionWorkerConfigFromEnv()
	if config.LeaseDuration != 300*time.Second || config.ModelTimeout != 120*time.Second {
		t.Fatalf("默认租约与模型超时应覆盖真实提取耗时，实际 lease=%s timeout=%s", config.LeaseDuration, config.ModelTimeout)
	}
}
