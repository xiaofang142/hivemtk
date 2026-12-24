package repository_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type supplyChainReadonlyTraceFixture struct {
	database       *gorm.DB
	context        context.Context
	tenantID       uint
	hubID          uint64
	hubMessageID   string
	eventID        string
	taskID         string
	itemID         string
	pairID         string
	notificationID string
	deliveryID     uint64
	historyID      uint64
	recipientID    uint64
}

func createSupplyChainReadonlyTraceRows(t *testing.T, database *gorm.DB, ctx context.Context, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("create trace fixture row %T: %v", row, err)
		}
	}
}

func newSupplyChainReadonlyTraceFixture(t *testing.T) supplyChainReadonlyTraceFixture {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	const tenantID uint = 71
	ctx := tenant.OnlyTenant(context.Background(), tenantID)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.MessageHub{},
		&model.MessageTrace{},
		&model.OperationLog{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{},
		&model.SupplyChainProjectionEvent{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainRecommendationContribution{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainOutboxDeliveryHistory{},
		&model.SupplyChainEmployeeAction{},
		&model.SupplyChainTraceEvent{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainNotificationTemplateRevision{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRelease{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	fixture := supplyChainReadonlyTraceFixture{
		database:       database,
		context:        ctx,
		tenantID:       tenantID,
		hubMessageID:   "msg-71",
		eventID:        "event-71",
		taskID:         "task-71",
		itemID:         "item-71",
		pairID:         "pair-71",
		notificationID: "notification-71",
	}
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	admin := model.SystemUser{TenantID: tenantID, Username: "trace-fixture-admin-71", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &admin)
	agent := model.SupplyChainAgent{TenantID: tenantID, Name: "trace-agent-71", Status: model.SupplyChainStatusActive, Version: 1}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &agent)
	group := model.SupplyChainAccountNotificationGroup{TenantID: tenantID, GroupID: "group-71", Version: 4, CreatedBy: admin.ID}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &group)
	scope := model.SupplyChainMatchScopeAuthorization{
		ID: "scope-71", TenantID: tenantID, GrantedByUserID: admin.ID, GrantedToGroupID: "group-71",
		GroupVersion: 4, AccountIDsJSON: `["acc-71"]`, Version: 3, Status: model.SupplyChainStatusActive,
		EffectiveAt: &now, AuditCorrelationID: "scope-corr-71",
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &scope)
	binding := model.SupplyChainAccountBinding{
		TenantID: tenantID, ChannelAccountID: "acc-71", AgentID: agent.ID,
		AccountGroupID: "group-71", AccountGroupVersion: 4, Enabled: true, Version: 2,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &binding)
	accounts := []model.SupplyChainAccountGroupAssignment{
		{TenantID: tenantID, ChannelAccountID: "acc-71", GroupID: "group-71", GroupVersion: 4},
		{TenantID: tenantID, ChannelAccountID: "acc-72", GroupID: "group-71", GroupVersion: 4},
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &accounts[0], &accounts[1])

	hub := model.MessageHub{
		TenantID: tenantID, GroupCode: "feishu", MsgID: fixture.hubMessageID, AccountID: "acc-71",
		ConversationID: "conv-71", Direction: "inbound", Status: "received", MsgType: "text",
		Content: "secret-hub-content-71", SenderID: "secret-sender-71", SenderName: "secret-sender-name-71",
		TraceID: "trace-71", SentAt: now,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &hub)
	fixture.hubID = uint64(hub.ID)

	decoyCtx := tenant.OnlyTenant(context.Background(), 72)
	decoyHub := model.MessageHub{
		TenantID: 72, GroupCode: "wecom", MsgID: fixture.hubMessageID, AccountID: "acc-92",
		ConversationID: "conv-92", Direction: "inbound", Status: "received", MsgType: "text",
		Content: "secret-cross-tenant-content-72", SentAt: now,
	}
	createSupplyChainReadonlyTraceRows(t, database, decoyCtx, &decoyHub)

	buyerItem := model.SupplyChainItem{
		ID: fixture.itemID, TenantID: tenantID, CustomerID: "customer-secret-71",
		Role: model.SupplyChainRoleBuyer, SourceAccountID: "acc-71", PrincipalType: "self",
		Status: model.SupplyChainStatusActive, CurrentRevision: 2,
	}
	sellerItem := model.SupplyChainItem{
		ID: "item-72", TenantID: tenantID, CustomerID: "customer-secret-72",
		Role: model.SupplyChainRoleSeller, SourceAccountID: "acc-72", PrincipalType: "self",
		Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &buyerItem, &sellerItem)
	revisions := []model.SupplyChainItemRevision{
		{
			TenantID: tenantID, ItemID: buyerItem.ID, Revision: 1, Title: "secret-title-71",
			Description: "secret-description-71", SpecificationsJSON: "{}", QuantityDeliveryJSON: "{}",
			LocationRemoteJSON: "{}", PriceJSON: `{"secret":"secret-price-json-71"}`, TimeWindowJSON: "{}",
			ConstraintsJSON: "{}", ContentHash: "hash-rev-1-71",
		},
		{
			TenantID: tenantID, ItemID: buyerItem.ID, Revision: 2, Title: "secret-title-71",
			Description: "secret-description-71", SpecificationsJSON: "{}", QuantityDeliveryJSON: "{}",
			LocationRemoteJSON: "{}", PriceJSON: "{}", TimeWindowJSON: "{}", ConstraintsJSON: "{}",
			ExtractionTaskID: fixture.taskID, ModelVersion: "model-71", ContentHash: "hash-rev-2-71",
		},
		{
			TenantID: tenantID, ItemID: sellerItem.ID, Revision: 1, Title: "secret-title-72",
			SpecificationsJSON: "{}", QuantityDeliveryJSON: "{}", LocationRemoteJSON: "{}",
			PriceJSON: "{}", TimeWindowJSON: "{}", ConstraintsJSON: "{}", ContentHash: "hash-rev-1-72",
		},
	}
	for index := range revisions {
		createSupplyChainReadonlyTraceRows(t, database, ctx, &revisions[index])
	}
	evidence := model.SupplyChainItemEvidence{
		ID: "evidence-71", TenantID: tenantID, ItemID: buyerItem.ID, ItemRevision: 2,
		SourceType: "system_message", ChannelAccountID: "acc-71", ConversationID: "conv-71",
		SystemMessageID: fixture.hubID, AuthorID: "secret-author-71", SupportedField: "title",
		QuoteReference: "secret-quote-71", ContentHash: "hash-evidence-71", OccurredAt: now,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &evidence)
	task := model.SupplyChainTask{
		ID: fixture.taskID, TenantID: tenantID, EventID: fixture.eventID, SystemMessageID: fixture.hubID,
		ChannelAccountID: "acc-71", AgentID: agent.ID, ConfigurationVersion: 2,
		AuthorizationID: "scope-71", AuthorizationVersion: 3, AccountGroupID: "group-71", AccountGroupVersion: 4,
		Status: model.SupplyChainStatusComplete, Attempts: 1, LeaseToken: "secret-lease-token-71",
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &task)
	taskItem := model.SupplyChainTaskItem{TenantID: tenantID, TaskID: task.ID, Ordinal: 1, ItemID: buyerItem.ID}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &taskItem)
	scopeVersion := uint(3)
	pair := model.SupplyChainMatchPair{
		ID: fixture.pairID, TenantID: tenantID, BuyerItemID: buyerItem.ID, BuyerRevision: 2,
		SellerItemID: sellerItem.ID, SellerRevision: 1, MatchScopeID: &scope.ID, MatchScopeVersion: &scopeVersion,
		FitClass: "fit", QualificationJSON: `{"secret":"secret-qualification-71"}`, PriceReason: "secret-price-reason-71",
		Status: "notified",
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &pair)
	notification := model.SupplyChainNotificationEvent{
		ID: fixture.notificationID, TenantID: tenantID, PairID: pair.ID, ChannelAccountID: "acc-71",
		GroupVersion: 4, ViewLevel: "safe_task", TemplateVersion: 2, Status: "pending",
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &notification)
	recipient := model.SupplyChainNotificationRecipient{
		TenantID: tenantID, NotificationID: notification.ID, EmployeeUserID: 501,
		ChannelIdentity: "secret-channel-identity-71", IdentityVersion: 5,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &recipient)
	fixture.recipientID = recipient.ID
	delivery := model.SupplyChainOutboxDelivery{
		TenantID: tenantID, RecipientID: recipient.ID, IdempotencyKey: "secret-idempotency-key-71",
		Status: "pending", AttemptCount: 0, LastAttemptKey: "secret-attempt-key-71",
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &delivery)
	fixture.deliveryID = delivery.ID
	history := model.SupplyChainOutboxDeliveryHistory{
		TenantID: tenantID, DeliveryID: delivery.ID, RecipientID: recipient.ID,
		AttemptKey: "secret-history-attempt-key-71", Outcome: "accepted", PreviousStatus: "pending",
		NextStatus: "pending", Attempts: 0, AuditAction: "dispatch_planned", Reason: "secret-history-reason-71",
		ActorUserID: 601, OccurredAt: now,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &history)
	fixture.historyID = history.ID
	employeeAction := model.SupplyChainEmployeeAction{
		ID: "action-71", TenantID: tenantID, NotificationID: notification.ID, ActorUserID: 501,
		Action: "opened", PairID: pair.ID, CustomerID: "customer-secret-71", EvidenceID: evidence.ID,
		Reason: "secret-action-reason-71", OccurredAt: now,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &employeeAction)
	traceEvent := model.SupplyChainTraceEvent{
		ID: "trace-event-71", TenantID: tenantID, CorrelationID: fixture.eventID, TaskID: task.ID,
		Node: "extract", State: "completed", FailureCode: "", ElapsedMS: 12, CreatedAt: now,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &traceEvent)

	scopeAudit := model.SupplyChainMatchScopeAuditEvent{
		ID: "scope-audit-71", TenantID: tenantID, AuthorizationID: scope.ID, GroupID: "group-71",
		AccountIDsJSON: `["acc-71"]`, ActorUserID: 701, Action: "grant", Reason: "secret-scope-reason-71",
		ScopeVersion: 3, GroupVersion: 4, AuditCorrelationID: "scope-corr-71", OccurredAt: now,
	}
	groupAudit := model.SupplyChainAccountGroupAudit{
		TenantID: tenantID, GroupID: "group-71", ActorUserID: 701, Action: "create",
		Reason: "secret-group-reason-71", AccountIDsJSON: `["acc-71","acc-72"]`,
		OldMemberIDsJSON: `[]`, NewMemberIDsJSON: `[501]`, OldGroupVersion: 0, NewGroupVersion: 4,
	}
	configAudit := model.SupplyChainConfigAudit{
		TenantID: tenantID, EntityType: "agent", EntityID: strconv.FormatUint(uint64(agent.ID), 10),
		ActorUserID: 701, Action: "update_agent", Reason: "secret-config-reason-71", OldVersion: 1, NewVersion: 2,
		DetailJSON: `{"secret":"secret-detail-71"}`,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &scopeAudit, &groupAudit, &configAudit)
	snapshot := model.SupplyChainAccountGroupSnapshot{
		TenantID: tenantID, ChannelAccountID: "acc-71", GroupID: "group-71", GroupVersion: 4,
		EmployeeUserID: 501, ChannelIdentity: "secret-snapshot-identity-71", IdentitySource: "feishu",
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &snapshot)
	templateRevision := model.SupplyChainNotificationTemplateRevision{
		ID: "template-revision-71", TenantID: tenantID, TemplateKey: "feishu", Version: 2,
		Title: "secret-template-title-71", Body: "secret-template-body-71", VariableSchemaJSON: "{}",
		SensitivityPolicy: "safe_task", Status: "active", CreatedBy: 701,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &templateRevision)
	templateRelease := model.SupplyChainNotificationTemplateRelease{
		ID: "template-release-71", TenantID: tenantID, TemplateKey: "feishu", Action: "publish",
		FromVersion: 1, ToVersion: 2, ActorUserID: 701, Reason: "secret-release-reason-71",
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &templateRelease)
	operationLog := model.OperationLog{
		TenantID: tenantID, UserID: 701, Username: "secret-op-username-71", Action: "trace_review",
		Module: "supply_chain", Resource: "task", ResourceID: fixture.taskID,
		Detail: "secret-op-detail-71", IP: "secret-ip-71", UserAgent: "secret-ua-71",
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &operationLog)
	messageTrace := model.MessageTrace{
		TenantID: tenantID, TraceID: "trace-71", ConversationID: "conv-71", AccountID: "acc-71",
		GroupCode: "feishu", Node: "dispatch", NodeOrder: 1, Direction: "inbound", MsgID: fixture.hubMessageID,
		Input: "secret-trace-input-71", Output: "secret-trace-output-71", Expected: "secret-expected-71",
		Status: "ok", Abnormal: "secret-abnormal-71", Error: "secret-error-71", DurationMs: 15, CreatedAt: now,
	}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &messageTrace)

	decoyAgent := model.SupplyChainAgent{TenantID: 72, Name: "trace-agent-72", Status: model.SupplyChainStatusActive, Version: 1}
	createSupplyChainReadonlyTraceRows(t, database, decoyCtx, &decoyAgent)
	decoyBinding := model.SupplyChainAccountBinding{
		TenantID: 72, ChannelAccountID: "acc-92", AgentID: decoyAgent.ID,
		AccountGroupID: "group-72", AccountGroupVersion: 1, Enabled: false, Version: 1,
	}
	decoyTask := model.SupplyChainTask{
		ID: "task-72", TenantID: 72, EventID: fixture.eventID, SystemMessageID: uint64(decoyHub.ID),
		ChannelAccountID: "acc-92", AgentID: decoyAgent.ID, ConfigurationVersion: 1,
		AuthorizationID: "scope-72", AuthorizationVersion: 1, AccountGroupID: "group-72", AccountGroupVersion: 1,
		Status: model.SupplyChainStatusComplete,
	}
	decoyItem := model.SupplyChainItem{
		ID: "item-82", TenantID: 72, CustomerID: "customer-cross-72", Role: model.SupplyChainRoleBuyer,
		Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	}
	createSupplyChainReadonlyTraceRows(t, database, decoyCtx, &decoyBinding, &decoyTask, &decoyItem)
	decoyTaskItem := model.SupplyChainTaskItem{TenantID: 72, TaskID: decoyTask.ID, Ordinal: 1, ItemID: decoyItem.ID}
	decoyRevision := model.SupplyChainItemRevision{
		TenantID: 72, ItemID: decoyItem.ID, Revision: 1, Title: "secret-cross-tenant-title-72",
		SpecificationsJSON: "{}", QuantityDeliveryJSON: "{}", LocationRemoteJSON: "{}",
		PriceJSON: "{}", TimeWindowJSON: "{}", ConstraintsJSON: "{}",
	}
	createSupplyChainReadonlyTraceRows(t, database, decoyCtx, &decoyTaskItem, &decoyRevision)
	decoyOperation := model.OperationLog{
		TenantID: 72, UserID: 702, Username: "secret-cross-tenant-op-user-72", Action: "secret-cross-tenant-op-72",
		Module: "supply_chain", Resource: "task", ResourceID: fixture.taskID,
	}
	decoyTrace := model.MessageTrace{
		TenantID: 72, TraceID: "trace-72", ConversationID: "conv-92", AccountID: "acc-92",
		GroupCode: "wecom", Node: "dispatch", MsgID: fixture.hubMessageID, Status: "ok", CreatedAt: now,
	}
	createSupplyChainReadonlyTraceRows(t, database, decoyCtx, &decoyOperation, &decoyTrace)
	return fixture
}

func assertSupplyChainReadonlyTraceSnapshot(t *testing.T, snapshot *repository.SupplyChainReadonlyTraceSnapshot, fixture supplyChainReadonlyTraceFixture) {
	t.Helper()
	if snapshot == nil {
		t.Fatal("expected trace snapshot")
	}
	if len(snapshot.Tasks) != 1 || snapshot.Tasks[0].ID != fixture.taskID || snapshot.Tasks[0].EventID != fixture.eventID ||
		snapshot.Tasks[0].HubID != fixture.hubID || snapshot.Tasks[0].AuthorizationID != "scope-71" ||
		snapshot.Tasks[0].AccountGroupID != "group-71" || snapshot.Tasks[0].Status != model.SupplyChainStatusComplete {
		t.Fatalf("unexpected tasks: %+v", snapshot.Tasks)
	}
	if len(snapshot.MessageHubs) != 1 || uint64(snapshot.MessageHubs[0].ID) != fixture.hubID ||
		snapshot.MessageHubs[0].MsgID != fixture.hubMessageID || snapshot.MessageHubs[0].ConversationID != "conv-71" ||
		snapshot.MessageHubs[0].TraceID != "trace-71" {
		t.Fatalf("unexpected message hubs: %+v", snapshot.MessageHubs)
	}
	if len(snapshot.Items) != 2 {
		t.Fatalf("expected both pair items, got %+v", snapshot.Items)
	}
	buyer := snapshot.Items[0]
	if buyer.ID != fixture.itemID || buyer.Role != model.SupplyChainRoleBuyer || buyer.CurrentRevision != 2 || len(buyer.Revisions) != 2 || len(buyer.Evidence) != 1 {
		t.Fatalf("unexpected buyer item: %+v", buyer)
	}
	if buyer.Revisions[1].Revision != 2 || buyer.Revisions[1].ExtractionTaskID != fixture.taskID ||
		buyer.Evidence[0].ID != "evidence-71" || buyer.Evidence[0].SupportedField != "title" ||
		buyer.Evidence[0].SystemMessageID != fixture.hubID {
		t.Fatalf("unexpected revisions or evidence: revisions=%+v evidence=%+v", buyer.Revisions, buyer.Evidence)
	}
	if len(snapshot.Pairs) != 1 || snapshot.Pairs[0].ID != fixture.pairID || snapshot.Pairs[0].BuyerItemID != fixture.itemID ||
		snapshot.Pairs[0].SellerItemID != "item-72" || snapshot.Pairs[0].MatchScopeID == nil || *snapshot.Pairs[0].MatchScopeID != "scope-71" ||
		snapshot.Pairs[0].Status != "notified" {
		t.Fatalf("unexpected pairs: %+v", snapshot.Pairs)
	}
	if len(snapshot.Notifications) != 1 || snapshot.Notifications[0].ID != fixture.notificationID ||
		snapshot.Notifications[0].Status != "pending" || snapshot.Notifications[0].TemplateVersion != 2 {
		t.Fatalf("unexpected notifications: %+v", snapshot.Notifications)
	}
	notification := snapshot.Notifications[0]
	if len(notification.Recipients) != 1 || notification.Recipients[0].EmployeeUserID != 501 ||
		!notification.Recipients[0].HasChannelIdentity || notification.Recipients[0].IdentityVersion != 5 {
		t.Fatalf("unexpected recipients: %+v", notification.Recipients)
	}
	if len(notification.Deliveries) != 1 || notification.Deliveries[0].ID != fixture.deliveryID ||
		notification.Deliveries[0].Status != "pending" || notification.Deliveries[0].AttemptCount != 0 ||
		notification.Deliveries[0].LastAttemptAt != nil {
		t.Fatalf("pending outbox must stay visible as pending fact: %+v", notification.Deliveries)
	}
	if len(notification.History) != 1 || notification.History[0].ID != fixture.historyID ||
		notification.History[0].Outcome != "accepted" || notification.History[0].NextStatus != "pending" {
		t.Fatalf("unexpected delivery history: %+v", notification.History)
	}
	if len(snapshot.GroupMembers) != 1 || snapshot.GroupMembers[0].EmployeeUserID != 501 ||
		snapshot.GroupMembers[0].GroupID != "group-71" || snapshot.GroupMembers[0].GroupVersion != 4 ||
		!snapshot.GroupMembers[0].HasChannelIdentity {
		t.Fatalf("unexpected group members: %+v", snapshot.GroupMembers)
	}
	if len(snapshot.EmployeeActions) != 1 || snapshot.EmployeeActions[0].ID != "action-71" ||
		snapshot.EmployeeActions[0].Action != "opened" || snapshot.EmployeeActions[0].EvidenceID != "evidence-71" {
		t.Fatalf("unexpected employee actions: %+v", snapshot.EmployeeActions)
	}
	if len(snapshot.TraceEvents) != 1 || snapshot.TraceEvents[0].ID != "trace-event-71" || snapshot.TraceEvents[0].Node != "extract" {
		t.Fatalf("unexpected trace events: %+v", snapshot.TraceEvents)
	}
	if len(snapshot.MessageTraces) != 1 || snapshot.MessageTraces[0].MsgID != fixture.hubMessageID ||
		snapshot.MessageTraces[0].Node != "dispatch" || snapshot.MessageTraces[0].DurationMs != 15 {
		t.Fatalf("unexpected message traces: %+v", snapshot.MessageTraces)
	}
	categories := map[string]bool{}
	for _, audit := range snapshot.Audits {
		categories[audit.Category] = true
	}
	for _, category := range []string{"scope", "group", "config", "template", "operation"} {
		if !categories[category] {
			t.Fatalf("missing %s audit in %+v", category, snapshot.Audits)
		}
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	serialized := string(raw)
	for _, forbidden := range []string{
		"secret-hub-content-71", "secret-sender-71", "secret-sender-name-71",
		"customer-secret-71", "customer-secret-72", "secret-title-71", "secret-description-71",
		"secret-price-json-71", "secret-author-71", "secret-quote-71", "secret-lease-token-71",
		"secret-qualification-71", "secret-price-reason-71", "secret-channel-identity-71",
		"secret-idempotency-key-71", "secret-attempt-key-71", "secret-history-attempt-key-71",
		"secret-history-reason-71", "secret-action-reason-71", "secret-scope-reason-71",
		"secret-group-reason-71", "secret-config-reason-71", "secret-detail-71",
		"secret-snapshot-identity-71", "secret-template-title-71", "secret-template-body-71",
		"secret-release-reason-71", "secret-op-username-71", "secret-op-detail-71", "secret-ip-71",
		"secret-ua-71", "secret-trace-input-71", "secret-trace-output-71", "secret-expected-71",
		"secret-abnormal-71", "secret-error-71", "secret-cross-tenant-content-72",
		"secret-cross-tenant-title-72", "secret-cross-tenant-op-user-72", "secret-cross-tenant-op-72",
		"task-72", "item-82", "conv-92", "acc-92",
	} {
		if strings.Contains(serialized, forbidden) {
			t.Fatalf("trace snapshot leaked forbidden value %q: %s", forbidden, serialized)
		}
	}
}

func TestSupplyChainReadonlyTraceRepositoryResolvesEveryAnchorWithoutMutatingPendingOutbox(t *testing.T) {
	fixture := newSupplyChainReadonlyTraceFixture(t)
	traceRepository := repository.NewSupplyChainReadonlyTraceRepositoryWithDB(fixture.database)
	var beforeDelivery model.SupplyChainOutboxDelivery
	if err := fixture.database.WithContext(fixture.context).First(&beforeDelivery, "tenant_id = ? AND id = ?", fixture.tenantID, fixture.deliveryID).Error; err != nil {
		t.Fatal(err)
	}
	anchors := []struct {
		name   string
		anchor repository.SupplyChainReadonlyTraceAnchor
	}{
		{name: "event_id", anchor: repository.SupplyChainReadonlyTraceAnchor{EventID: fixture.eventID}},
		{name: "msg_id", anchor: repository.SupplyChainReadonlyTraceAnchor{MsgID: fixture.hubMessageID}},
		{name: "hub_id", anchor: repository.SupplyChainReadonlyTraceAnchor{HubID: fixture.hubID}},
		{name: "task_id", anchor: repository.SupplyChainReadonlyTraceAnchor{TaskID: fixture.taskID}},
		{name: "item_id", anchor: repository.SupplyChainReadonlyTraceAnchor{ItemID: fixture.itemID}},
		{name: "pair_id", anchor: repository.SupplyChainReadonlyTraceAnchor{PairID: fixture.pairID}},
		{name: "notification_id", anchor: repository.SupplyChainReadonlyTraceAnchor{NotificationID: fixture.notificationID}},
	}
	for _, scenario := range anchors {
		t.Run(scenario.name, func(t *testing.T) {
			snapshot, err := traceRepository.LoadSupplyChainReadonlyTrace(fixture.context, fixture.tenantID, scenario.anchor)
			if err != nil {
				t.Fatalf("load trace by %s: %v", scenario.name, err)
			}
			assertSupplyChainReadonlyTraceSnapshot(t, snapshot, fixture)
		})
	}
	var afterDelivery model.SupplyChainOutboxDelivery
	if err := fixture.database.WithContext(fixture.context).First(&afterDelivery, "tenant_id = ? AND id = ?", fixture.tenantID, fixture.deliveryID).Error; err != nil {
		t.Fatal(err)
	}
	if afterDelivery.Status != "pending" || afterDelivery.AttemptCount != 0 || afterDelivery.LastAttemptAt != nil ||
		afterDelivery.LastAttemptKey != beforeDelivery.LastAttemptKey || !afterDelivery.UpdatedAt.Equal(beforeDelivery.UpdatedAt) {
		t.Fatalf("readonly trace must not claim or mutate outbox: before=%+v after=%+v", beforeDelivery, afterDelivery)
	}
	var historyCount int64
	if err := fixture.database.WithContext(fixture.context).Model(&model.SupplyChainOutboxDeliveryHistory{}).
		Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, fixture.deliveryID).Count(&historyCount).Error; err != nil {
		t.Fatal(err)
	}
	if historyCount != 1 {
		t.Fatalf("readonly trace must not append delivery history, got %d", historyCount)
	}
}

func TestSupplyChainReadonlyTraceRepositoryRejectsInvalidContextAnchorAndCrossTenantData(t *testing.T) {
	fixture := newSupplyChainReadonlyTraceFixture(t)
	traceRepository := repository.NewSupplyChainReadonlyTraceRepositoryWithDB(fixture.database)
	validAnchor := repository.SupplyChainReadonlyTraceAnchor{TaskID: fixture.taskID}
	tests := []struct {
		name   string
		runner func() (*repository.SupplyChainReadonlyTraceSnapshot, error)
		want   error
	}{
		{
			name: "missing tenant context",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(context.Background(), fixture.tenantID, validAnchor)
			},
			want: repository.ErrSupplyChainReadonlyTraceUnavailable,
		},
		{
			name: "system scope",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(tenant.WithSystemScope(fixture.context), fixture.tenantID, validAnchor)
			},
			want: repository.ErrSupplyChainReadonlyTraceUnavailable,
		},
		{
			name: "cross tenant context",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(tenant.WithTenantID(context.Background(), 72), fixture.tenantID, validAnchor)
			},
			want: repository.ErrSupplyChainReadonlyTraceUnavailable,
		},
		{
			name: "zero tenant",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(fixture.context, 0, validAnchor)
			},
			want: repository.ErrSupplyChainReadonlyTraceUnavailable,
		},
		{
			name: "empty anchor",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(fixture.context, fixture.tenantID, repository.SupplyChainReadonlyTraceAnchor{})
			},
			want: repository.ErrSupplyChainReadonlyTraceInvalidAnchor,
		},
		{
			name: "whitespace anchor",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(fixture.context, fixture.tenantID, repository.SupplyChainReadonlyTraceAnchor{EventID: "   "})
			},
			want: repository.ErrSupplyChainReadonlyTraceInvalidAnchor,
		},
		{
			name: "unknown task",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(fixture.context, fixture.tenantID, repository.SupplyChainReadonlyTraceAnchor{TaskID: "missing-task"})
			},
			want: repository.ErrSupplyChainReadonlyTraceNotFound,
		},
		{
			name: "cross tenant task id",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(fixture.context, fixture.tenantID, repository.SupplyChainReadonlyTraceAnchor{TaskID: "task-72"})
			},
			want: repository.ErrSupplyChainReadonlyTraceNotFound,
		},
		{
			name: "cross tenant notification id",
			runner: func() (*repository.SupplyChainReadonlyTraceSnapshot, error) {
				return traceRepository.LoadSupplyChainReadonlyTrace(fixture.context, fixture.tenantID, repository.SupplyChainReadonlyTraceAnchor{NotificationID: "notification-72"})
			},
			want: repository.ErrSupplyChainReadonlyTraceNotFound,
		},
	}
	for _, scenario := range tests {
		t.Run(scenario.name, func(t *testing.T) {
			snapshot, err := scenario.runner()
			if !errors.Is(err, scenario.want) || snapshot != nil {
				t.Fatalf("want %v, got snapshot=%+v err=%v", scenario.want, snapshot, err)
			}
		})
	}
	nilRepository := repository.NewSupplyChainReadonlyTraceRepositoryWithDB(nil)
	if _, err := nilRepository.LoadSupplyChainReadonlyTrace(fixture.context, fixture.tenantID, validAnchor); !errors.Is(err, repository.ErrSupplyChainReadonlyTraceUnavailable) {
		t.Fatalf("nil database must fail closed, got %v", err)
	}
	decoyOnly, err := traceRepository.LoadSupplyChainReadonlyTrace(tenant.WithTenantID(context.Background(), 72), 72, repository.SupplyChainReadonlyTraceAnchor{TaskID: "task-72"})
	if err != nil {
		t.Fatalf("tenant 72 trace should load only tenant 72 fixture: %v", err)
	}
	if len(decoyOnly.Tasks) != 1 || decoyOnly.Tasks[0].ID != "task-72" || len(decoyOnly.Items) != 1 || decoyOnly.Items[0].ID != "item-82" {
		t.Fatalf("unexpected cross-tenant isolation snapshot: %+v", decoyOnly)
	}
	if len(decoyOnly.Notifications) != 0 || len(decoyOnly.Pairs) != 0 {
		t.Fatalf("tenant 72 must not see tenant 71 related records: %+v", decoyOnly)
	}
}

func TestSupplyChainTraceRoleAuthorizerChecksAdminOrNamedObserverWithinTenant(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	ctx := tenant.WithTenantID(context.Background(), 71)
	database := testutil.NewTestDB(t, &model.SystemUser{})
	admin := model.SystemUser{TenantID: 71, Username: "trace-admin-71", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	observer := model.SystemUser{TenantID: 71, Username: "trace-observer-71", Password: "test-password", Role: repository.SupplyChainTraceObserverRole, Status: 1, Enabled: true}
	staff := model.SystemUser{TenantID: 71, Username: "trace-staff-71", Password: "test-password", Role: model.SystemRoleCodeStaff, Status: 1, Enabled: true}
	disabledObserver := model.SystemUser{TenantID: 71, Username: "trace-disabled-observer-71", Password: "test-password", Role: repository.SupplyChainTraceObserverRole, Status: 0, Enabled: false}
	otherTenantAdmin := model.SystemUser{TenantID: 72, Username: "trace-other-admin-72", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	createSupplyChainReadonlyTraceRows(t, database, ctx, &admin, &observer, &staff, &disabledObserver)
	if err := database.WithContext(ctx).Model(&model.SystemUser{}).
		Where("tenant_id = ? AND id = ?", 71, disabledObserver.ID).
		Updates(map[string]any{"status": 0, "enabled": false}).Error; err != nil {
		t.Fatal(err)
	}
	createSupplyChainReadonlyTraceRows(t, database, tenant.OnlyTenant(context.Background(), 72), &otherTenantAdmin)
	authorizer := repository.NewSupplyChainTraceRoleAuthorizerWithDB(database)
	for _, scenario := range []struct {
		name       string
		requestCtx context.Context
		tenantID   uint
		userID     uint
		want       bool
		wantError  bool
	}{
		{name: "admin", requestCtx: ctx, tenantID: 71, userID: admin.ID, want: true},
		{name: "non-admin observer role rejected", requestCtx: ctx, tenantID: 71, userID: observer.ID, want: false},
		{name: "staff", requestCtx: ctx, tenantID: 71, userID: staff.ID, want: false},
		{name: "disabled observer", requestCtx: ctx, tenantID: 71, userID: disabledObserver.ID, want: false},
		{name: "cross tenant admin", requestCtx: ctx, tenantID: 71, userID: otherTenantAdmin.ID, want: false},
		{name: "zero user", requestCtx: ctx, tenantID: 71, userID: 0, want: false, wantError: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			allowed, err := authorizer.AuthorizeSupplyChainTrace(scenario.requestCtx, scenario.tenantID, scenario.userID)
			if scenario.wantError {
				if !errors.Is(err, repository.ErrSupplyChainReadonlyTraceUnavailable) || allowed {
					t.Fatalf("want fail-closed error, allowed=%t err=%v", allowed, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected authorizer error: %v", err)
			}
			if allowed != scenario.want {
				t.Fatalf("want allowed=%t, got %t", scenario.want, allowed)
			}
		})
	}
	for _, invalidContext := range []context.Context{
		context.Background(),
		tenant.WithSystemScope(ctx),
		tenant.WithTenantID(context.Background(), 72),
	} {
		if allowed, err := authorizer.AuthorizeSupplyChainTrace(invalidContext, 71, admin.ID); !errors.Is(err, repository.ErrSupplyChainReadonlyTraceUnavailable) || allowed {
			t.Fatalf("invalid context must fail closed, allowed=%t err=%v", allowed, err)
		}
	}
	nilAuthorizer := repository.NewSupplyChainTraceRoleAuthorizerWithDB(nil)
	if allowed, err := nilAuthorizer.AuthorizeSupplyChainTrace(ctx, 71, admin.ID); !errors.Is(err, repository.ErrSupplyChainReadonlyTraceUnavailable) || allowed {
		t.Fatalf("nil database authorizer must fail closed, allowed=%t err=%v", allowed, err)
	}
}
