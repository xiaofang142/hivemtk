package migrations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func TestSupplyChainMigration_RegistersAfterCurrentHead(t *testing.T) {
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, exists := registry.Get("v3.166.0")
	if _, matches := registered.(*SupplyChainMigration); !exists || !matches {
		t.Fatalf("供应链迁移应注册为 v3.166.0，实际 exists=%t migration=%T", exists, registered)
	}
	previous, previousExists := registry.Get("v3.165.0")
	if _, matches := previous.(*ModelDispatchEvidenceMigration); !previousExists || !matches {
		t.Fatalf("现有 v3.165.0 迁移必须保留，实际 exists=%t migration=%T", previousExists, previous)
	}
	groupMigration, groupExists := registry.Get("v3.167.0")
	if _, matches := groupMigration.(*SupplyChainAccountGroupsMigration); !groupExists || !matches {
		t.Fatalf("账号通知组迁移应注册为 v3.167.0，实际 exists=%t migration=%T", groupExists, groupMigration)
	}
}

func TestSupplyChainMigration_CreatesTenantScopedTablesIdempotently(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainTask{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainRecommendationContribution{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainEmployeeAction{},
		&model.SupplyChainTraceEvent{},
	)
	ctx := tenant.WithTenantID(t.Context(), 912003)
	migration := NewSupplyChainMigration(database)
	for range 2 {
		if err := migration.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Down(ctx); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{
		"supply_chain_agents",
		"supply_chain_account_bindings",
		"supply_chain_match_scope_authorizations",
		"supply_chain_match_scope_audit_events",
		"supply_chain_items",
		"supply_chain_item_revisions",
		"supply_chain_item_evidence",
		"supply_chain_tasks",
		"supply_chain_match_pairs",
		"supply_chain_recommendation_contributions",
		"supply_chain_notification_events",
		"supply_chain_notification_recipients",
		"supply_chain_outbox_deliveries",
		"supply_chain_employee_actions",
		"supply_chain_trace_events",
	} {
		if !database.Migrator().HasTable(table) {
			t.Errorf("迁移回退不得删除审计与业务表 %s", table)
		}
	}
}

func TestSupplyChainMigration_RejectsNilDatabase(t *testing.T) {
	var migration *SupplyChainMigration
	if err := migration.Up(context.Background()); err == nil {
		t.Fatal("nil migration 必须拒绝执行")
	}
	if err := NewSupplyChainMigration(nil).Up(context.Background()); err == nil {
		t.Fatal("nil database 必须拒绝执行")
	}
}

func TestSupplyChainMigration_EnforcesTenantAndStatusConstraints(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912003)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	var constraints []struct {
		Name string
	}
	if err := database.Raw("SELECT conname AS name FROM pg_constraint WHERE connamespace = current_schema()::regnamespace AND conrelid IN (SELECT oid FROM pg_class WHERE relname LIKE 'supply_chain_%')").Scan(&constraints).Error; err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool, len(constraints))
	for _, constraint := range constraints {
		names[constraint.Name] = true
	}
	for _, name := range []string{
		"fk_supply_chain_binding_agent_tenant",
		"fk_supply_chain_scope_audit_authorization_tenant",
		"fk_supply_chain_revision_item_tenant",
		"fk_supply_chain_evidence_revision_tenant",
		"fk_supply_chain_pair_buyer_revision_tenant",
		"fk_supply_chain_pair_seller_revision_tenant",
		"fk_supply_chain_outbox_recipient_tenant",
		"fk_supply_chain_delivery_history_delivery_tenant",
		"fk_supply_chain_delivery_history_recipient_tenant",
		"ck_supply_chain_delivery_history_status",
		"ck_supply_chain_delivery_history_outcome",
		"fk_supply_chain_employee_action_notification_tenant",
		"fk_supply_chain_employee_action_pair_tenant",
		"ck_supply_chain_agent_status",
		"ck_supply_chain_scope_status",
		"ck_supply_chain_outbox_status",
		"ck_supply_chain_evidence_provenance",
		"ck_supply_chain_item_role",
		"ck_supply_chain_item_status",
		"ck_supply_chain_task_status",
		"ck_supply_chain_pair_status",
		"ck_supply_chain_notification_status",
		"ck_supply_chain_notification_view_level",
		"ck_supply_chain_scope_audit_action",
		"ck_supply_chain_employee_action",
		"ck_supply_chain_trace_state",
		"ck_supply_chain_config_audit_entity",
	} {
		if !names[name] {
			t.Errorf("缺少供应链约束 %s", name)
		}
	}
	var privateViewError error
	viewTransaction := database.Begin()
	if viewTransaction.Error != nil {
		t.Fatal(viewTransaction.Error)
	}
	if err := viewTransaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
		t.Fatal(err)
	}
	privateViewError = viewTransaction.Exec("INSERT INTO supply_chain_notification_events (id, tenant_id, pair_id, channel_account_id, view_level) VALUES ('private-view', 77, 'pair', 'account', 'full_record')").Error
	viewTransaction.Rollback()
	if privateViewError == nil {
		t.Fatal("供应链通知只能持久化安全任务视图")
	}
	var idempotencyIndex string
	if err := database.Raw("SELECT indexname FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?", "uq_supply_chain_outbox_idempotency").Scan(&idempotencyIndex).Error; err != nil {
		t.Fatal(err)
	}
	if idempotencyIndex == "" {
		t.Fatal("幂等键必须在租户范围内唯一")
	}
	delivery := model.SupplyChainOutboxDelivery{TenantID: 88, RecipientID: 1, IdempotencyKey: "tenant-88-delivery", Status: "pending"}
	if err := database.Create(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	duplicateDelivery := model.SupplyChainOutboxDelivery{TenantID: 88, RecipientID: 2, IdempotencyKey: delivery.IdempotencyKey, Status: "pending"}
	if err := database.Create(&duplicateDelivery).Error; err == nil {
		t.Fatal("同租户的投递幂等键不得重复")
	}
	invalidDelivery := model.SupplyChainOutboxDelivery{TenantID: 88, RecipientID: 3, IdempotencyKey: "invalid-status", Status: "fake_delivered"}
	statusTransaction := database.Begin()
	if statusTransaction.Error != nil {
		t.Fatal(statusTransaction.Error)
	}
	defer statusTransaction.Rollback()
	if err := statusTransaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
		t.Fatal(err)
	}
	if err := statusTransaction.Create(&invalidDelivery).Error; err == nil {
		t.Fatal("不明确送达状态不得冒充已送达")
	}
	var auditTrigger string
	if err := database.Raw("SELECT tgname FROM pg_trigger WHERE tgname = ? AND NOT tgisinternal", "tr_supply_chain_scope_audit_immutable").Scan(&auditTrigger).Error; err != nil {
		t.Fatal(err)
	}
	if auditTrigger == "" {
		t.Fatal("授权审计表必须有不可变触发器")
	}
	agent := model.SupplyChainAgent{TenantID: 11, Name: "tenant-agent"}
	if err := database.Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	if agent.ID == 0 {
		t.Fatal("测试智能体必须获得数据库主键")
	}
	var agentTenant uint
	if err := database.Raw("SELECT tenant_id FROM supply_chain_agents WHERE id = ?", agent.ID).Scan(&agentTenant).Error; err != nil {
		t.Fatal(err)
	}
	if agentTenant != 11 {
		t.Fatalf("智能体租户期望 11，实际 %d", agentTenant)
	}
	transaction := database.Begin()
	if transaction.Error != nil {
		t.Fatal(transaction.Error)
	}
	defer transaction.Rollback()
	if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
		t.Fatal(err)
	}
	if err := transaction.Exec("INSERT INTO supply_chain_account_bindings (tenant_id, channel_account_id, agent_id) VALUES (?, ?, ?)", 12, "account-12", agent.ID).Error; err == nil {
		t.Fatal("绑定不得引用其他租户的智能体")
	}
}

func TestSupplyChainMigration_KeepsAuthorizationDisabledAndUnknownDeliveryTerminal(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912004)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	var authorization model.SupplyChainMatchScopeAuthorization
	authorization.ID = "scope-disabled-default"
	authorization.TenantID = 912004
	authorization.GrantedByUserID = 17
	authorization.GrantedToGroupID = "group-1"
	if err := database.WithContext(ctx).Create(&authorization).Error; err != nil {
		t.Fatal(err)
	}
	if authorization.Status != model.SupplyChainStatusDisabled {
		t.Fatalf("授权默认必须关闭，实际状态 %q", authorization.Status)
	}
	audit := model.SupplyChainMatchScopeAuditEvent{ID: "scope-event-1", TenantID: 912004, AuthorizationID: authorization.ID, ActorUserID: 17, Action: "grant", Reason: "admin-approved"}
	if err := database.WithContext(ctx).Create(&audit).Error; err != nil {
		t.Fatal(err)
	}
	transaction := database.Begin()
	if transaction.Error != nil {
		t.Fatal(transaction.Error)
	}
	defer transaction.Rollback()
	if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
		t.Fatal(err)
	}
	if err := transaction.Model(&audit).Update("reason", "rewritten").Error; err == nil {
		t.Fatal("授权审计事件不得更新")
	}
	var status string
	if err := database.Raw("SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = ?", "ck_supply_chain_outbox_status").Scan(&status).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, model.SupplyChainDeliveryUnknown) {
		t.Fatalf("投递状态约束必须保留未知终态，实际定义 %q", status)
	}
}

func TestSupplyChainMigrationAllowsMultipleItemsForOneCustomer(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912005)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	items := []model.SupplyChainItem{
		{ID: "buyer-item", TenantID: 912005, CustomerID: "customer-1", Role: model.SupplyChainRoleBuyer},
		{ID: "seller-item", TenantID: 912005, CustomerID: "customer-1", Role: model.SupplyChainRoleSeller},
	}
	if err := database.WithContext(ctx).Create(&items).Error; err != nil {
		t.Fatalf("同一客户的买方和卖方事实应可分别保存: %v", err)
	}
}

func TestSupplyChainMigrationEnforcesEmployeeActionTenantReferences(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912009)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	buyerItem := model.SupplyChainItem{ID: "employee-action-buyer-item", TenantID: 912009, CustomerID: "customer-buyer", Role: model.SupplyChainRoleBuyer}
	sellerItem := model.SupplyChainItem{ID: "employee-action-seller-item", TenantID: 912009, CustomerID: "customer-seller", Role: model.SupplyChainRoleSeller}
	if err := database.WithContext(ctx).Create(&buyerItem).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&sellerItem).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: 912009, ItemID: buyerItem.ID, Revision: 1},
		{TenantID: 912009, ItemID: sellerItem.ID, Revision: 1},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	pair := model.SupplyChainMatchPair{ID: "employee-action-pair", TenantID: 912009, BuyerItemID: buyerItem.ID, BuyerRevision: 1, SellerItemID: sellerItem.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	notification := model.SupplyChainNotificationEvent{ID: "employee-action-notification", TenantID: 912009, PairID: pair.ID, ChannelAccountID: "employee-action-account", ViewLevel: "safe_task"}
	if err := database.WithContext(ctx).Create(&notification).Error; err != nil {
		t.Fatal(err)
	}
	validAction := model.SupplyChainEmployeeAction{ID: "employee-action-valid", TenantID: 912009, NotificationID: notification.ID, ActorUserID: 23, Action: "accepted", PairID: pair.ID}
	if err := database.WithContext(ctx).Create(&validAction).Error; err != nil {
		t.Fatalf("关联当前通知和配对的员工动作应可持久化: %v", err)
	}
	orphanNotification := model.SupplyChainEmployeeAction{ID: "employee-action-orphan-notification", TenantID: 912009, NotificationID: "missing-notification", ActorUserID: 23, Action: "accepted", PairID: pair.ID}
	supplyChainAssertReferenceRejected(t, database, &orphanNotification, "员工动作不得引用不存在的通知")
	crossTenantNotification := model.SupplyChainEmployeeAction{ID: "employee-action-cross-notification", TenantID: 912010, NotificationID: notification.ID, ActorUserID: 23, Action: "accepted", PairID: pair.ID}
	supplyChainAssertReferenceRejected(t, database, &crossTenantNotification, "员工动作不得引用其他租户的通知")
	orphanPair := model.SupplyChainEmployeeAction{ID: "employee-action-orphan-pair", TenantID: 912009, NotificationID: notification.ID, ActorUserID: 24, Action: "accepted", PairID: "missing-pair"}
	supplyChainAssertReferenceRejected(t, database, &orphanPair, "员工动作不得引用不存在的配对")
	crossTenantPair := model.SupplyChainEmployeeAction{ID: "employee-action-cross-pair", TenantID: 912010, NotificationID: notification.ID, ActorUserID: 24, Action: "accepted", PairID: pair.ID}
	supplyChainAssertReferenceRejected(t, database, &crossTenantPair, "员工动作不得引用其他租户的配对")
}

func TestSupplyChainMigrationEnforcesTaskItemTenantReferences(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912011)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	agent := model.SupplyChainAgent{TenantID: 912011, Name: "task-item-agent", Status: model.SupplyChainStatusActive}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	binding := model.SupplyChainAccountBinding{TenantID: 912011, ChannelAccountID: "task-item-account", AgentID: agent.ID, Enabled: true, Version: 1}
	if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
		t.Fatal(err)
	}
	task := model.SupplyChainTask{ID: "task-item-task", TenantID: 912011, EventID: "task-item-event", SystemMessageID: 912011, ChannelAccountID: binding.ChannelAccountID, Status: model.SupplyChainStatusRunning}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	item := model.SupplyChainItem{ID: "task-item-item", TenantID: 912011, CustomerID: "task-item-customer", Role: model.SupplyChainRoleBuyer}
	if err := database.WithContext(ctx).Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	validMapping := model.SupplyChainTaskItem{TenantID: 912011, TaskID: task.ID, Ordinal: 1, ItemID: item.ID}
	if err := database.WithContext(ctx).Create(&validMapping).Error; err != nil {
		t.Fatalf("任务条目映射应可持久化: %v", err)
	}
	zeroOrdinal := model.SupplyChainTaskItem{TenantID: 912011, TaskID: task.ID, Ordinal: 0, ItemID: "task-item-other"}
	supplyChainAssertReferenceRejected(t, database, &zeroOrdinal, "任务条目序号必须大于零")
	orphanTask := model.SupplyChainTaskItem{TenantID: 912011, TaskID: "missing-task", Ordinal: 2, ItemID: item.ID}
	supplyChainAssertReferenceRejected(t, database, &orphanTask, "任务条目映射不得引用不存在的任务")
	orphanItem := model.SupplyChainTaskItem{TenantID: 912011, TaskID: task.ID, Ordinal: 2, ItemID: "missing-item"}
	supplyChainAssertReferenceRejected(t, database, &orphanItem, "任务条目映射不得引用不存在的条目")
	crossTenantTask := model.SupplyChainTaskItem{TenantID: 912012, TaskID: task.ID, Ordinal: 2, ItemID: item.ID}
	supplyChainAssertReferenceRejected(t, database, &crossTenantTask, "任务条目映射不得引用其他租户的任务")
	secondTask := model.SupplyChainTask{ID: "task-item-task-2", TenantID: 912011, EventID: "task-item-event-2", SystemMessageID: 912012, ChannelAccountID: binding.ChannelAccountID, Status: model.SupplyChainStatusRunning}
	if err := database.WithContext(ctx).Create(&secondTask).Error; err != nil {
		t.Fatal(err)
	}
	sameItemSecondTask := model.SupplyChainTaskItem{TenantID: 912011, TaskID: secondTask.ID, Ordinal: 1, ItemID: item.ID}
	if err := database.WithContext(ctx).Create(&sameItemSecondTask).Error; err != nil {
		t.Fatalf("同一稳定条目应可由多个提取任务修订关联: %v", err)
	}
	var identityIndexCount int64
	if err := database.Raw("SELECT COUNT(*) FROM pg_class WHERE relname = 'uq_supply_chain_task_item_identity'").Scan(&identityIndexCount).Error; err != nil {
		t.Fatal(err)
	}
	if identityIndexCount != 0 {
		t.Fatal("过窄的任务条目身份唯一索引必须移除")
	}
}

func TestSupplyChainMigrationEnforcesConfigAuditEntityAndImmutability(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912013)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	valid := model.SupplyChainConfigAudit{
		TenantID: 912013, EntityType: "agent", EntityID: "agent-1", ActorUserID: 23,
		Action: "create_agent", Reason: "approved", NewVersion: 1, DetailJSON: "{}",
	}
	if err := database.WithContext(ctx).Create(&valid).Error; err != nil {
		t.Fatalf("有效配置审计应可持久化: %v", err)
	}
	invalidEntity := model.SupplyChainConfigAudit{
		TenantID: 912013, EntityType: "channel", EntityID: "channel-1", ActorUserID: 23,
		Action: "create_agent", Reason: "approved", NewVersion: 1, DetailJSON: "{}",
	}
	supplyChainAssertReferenceRejected(t, database, &invalidEntity, "配置审计实体类型只能为 agent 或 binding")
	updateTransaction := database.WithContext(ctx).Begin()
	if updateTransaction.Error != nil {
		t.Fatal(updateTransaction.Error)
	}
	if err := updateTransaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
		t.Fatal(err)
	}
	if err := updateTransaction.Model(&model.SupplyChainConfigAudit{}).Where("id = ?", valid.ID).Update("reason", "tampered").Error; err == nil {
		t.Fatal("配置审计不得被修改")
	}
	updateTransaction.Rollback()
	deleteTransaction := database.WithContext(ctx).Begin()
	if deleteTransaction.Error != nil {
		t.Fatal(deleteTransaction.Error)
	}
	if err := deleteTransaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
		t.Fatal(err)
	}
	if err := deleteTransaction.Where("id = ?", valid.ID).Delete(&model.SupplyChainConfigAudit{}).Error; err == nil {
		t.Fatal("配置审计不得被删除")
	}
	deleteTransaction.Rollback()
}

func TestSupplyChainMigrationAllowsEveryFormalItemStatus(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912006)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	statuses := []string{"review_required", "active", "paused", "fulfilled", "withdrawn", "expired", "archived"}
	for index, status := range statuses {
		item := model.SupplyChainItem{
			ID: "status-item-" + status, TenantID: 912006, CustomerID: "customer-1",
			Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-1", Status: status,
		}
		if err := database.WithContext(ctx).Create(&item).Error; err != nil {
			t.Fatalf("正式条目状态 %q 应可持久化（用例 %d）: %v", status, index, err)
		}
	}
}

func TestSupplyChainMigrationAllowsFormalEmployeeActionEventsAndRepeats(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912014)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	buyerItem := model.SupplyChainItem{ID: "formal-action-buyer", TenantID: 912014, CustomerID: "customer-buyer", Role: model.SupplyChainRoleBuyer}
	if err := database.WithContext(ctx).Create(&buyerItem).Error; err != nil {
		t.Fatal(err)
	}
	sellerItem := model.SupplyChainItem{ID: "formal-action-seller", TenantID: 912014, CustomerID: "customer-seller", Role: model.SupplyChainRoleSeller}
	if err := database.WithContext(ctx).Create(&sellerItem).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: 912014, ItemID: buyerItem.ID, Revision: 1},
		{TenantID: 912014, ItemID: sellerItem.ID, Revision: 1},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	pair := model.SupplyChainMatchPair{ID: "formal-action-pair", TenantID: 912014, BuyerItemID: buyerItem.ID, BuyerRevision: 1, SellerItemID: sellerItem.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	notification := model.SupplyChainNotificationEvent{ID: "formal-action-notification", TenantID: 912014, PairID: pair.ID, ChannelAccountID: "formal-action-account", ViewLevel: "safe_task"}
	if err := database.WithContext(ctx).Create(&notification).Error; err != nil {
		t.Fatal(err)
	}
	actions := []string{"opened", "read", "source_clicked", "evidence_accessed", "claimed", "qualified", "contacted", "dismissed", "resolved", "reopened"}
	for index, action := range actions {
		row := model.SupplyChainEmployeeAction{
			ID: "formal-action-" + action, TenantID: 912014, NotificationID: notification.ID,
			ActorUserID: 23, Action: action, PairID: pair.ID, CustomerID: "customer-buyer",
			BeforeState: "unassigned", AfterState: "unassigned",
		}
		if index == 0 {
			row.ID = "formal-action-duplicate-1"
		}
		if err := database.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatalf("正式员工事件 %q 应可持久化: %v", action, err)
		}
	}
	repeated := model.SupplyChainEmployeeAction{ID: "formal-action-duplicate-2", TenantID: 912014, NotificationID: notification.ID, ActorUserID: 23, Action: "opened", PairID: pair.ID}
	if err := database.WithContext(ctx).Create(&repeated).Error; err != nil {
		t.Fatalf("同一员工可重复产生合法动作事件: %v", err)
	}
	invalid := model.SupplyChainEmployeeAction{ID: "formal-action-invalid", TenantID: 912014, NotificationID: notification.ID, ActorUserID: 23, Action: "auto_replayed", PairID: pair.ID}
	supplyChainAssertReferenceRejected(t, database, &invalid, "未定义员工动作枚举应被拒绝")
}

func TestSupplyChainMigrationEnforcesOutboxDeliveryHistoryConstraintsAndImmutability(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912016)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	buyer := model.SupplyChainItem{ID: "history-buyer", TenantID: 912016, CustomerID: "history-customer-buyer", Role: model.SupplyChainRoleBuyer}
	seller := model.SupplyChainItem{ID: "history-seller", TenantID: 912016, CustomerID: "history-customer-seller", Role: model.SupplyChainRoleSeller}
	if err := database.WithContext(ctx).Create(&buyer).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&seller).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: 912016, ItemID: buyer.ID, Revision: 1},
		{TenantID: 912016, ItemID: seller.ID, Revision: 1},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	pair := model.SupplyChainMatchPair{ID: "history-pair", TenantID: 912016, BuyerItemID: buyer.ID, BuyerRevision: 1, SellerItemID: seller.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	notification := model.SupplyChainNotificationEvent{ID: "history-notification", TenantID: 912016, PairID: pair.ID, ChannelAccountID: "history-account", ViewLevel: "safe_task"}
	if err := database.WithContext(ctx).Create(&notification).Error; err != nil {
		t.Fatal(err)
	}
	recipient := model.SupplyChainNotificationRecipient{TenantID: 912016, NotificationID: notification.ID, EmployeeUserID: 31, ChannelIdentity: "history-identity", IdentityVersion: 1}
	if err := database.WithContext(ctx).Create(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	delivery := model.SupplyChainOutboxDelivery{TenantID: 912016, RecipientID: recipient.ID, IdempotencyKey: "history-key", Status: "unknown"}
	if err := database.WithContext(ctx).Create(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	history := model.SupplyChainOutboxDeliveryHistory{
		TenantID: 912016, DeliveryID: delivery.ID, RecipientID: recipient.ID,
		AttemptKey: "history-attempt", Outcome: "timeout", PreviousStatus: "sent", NextStatus: "unknown",
		Attempts: 1, FailureCode: "delivery_outcome_timeout", AuditAction: "delivery_manual_reconciliation_required",
		OccurredAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
	}
	if err := database.WithContext(ctx).Create(&history).Error; err != nil {
		t.Fatal(err)
	}
	invalidOutcome := model.SupplyChainOutboxDeliveryHistory{
		TenantID: 912016, DeliveryID: delivery.ID, RecipientID: recipient.ID,
		Outcome: "auto_replay", PreviousStatus: "unknown", NextStatus: "pending",
		AuditAction: "delivery_sent", OccurredAt: time.Date(2026, 12, 18, 9, 1, 0, 0, time.UTC),
	}
	supplyChainAssertReferenceRejected(t, database, &invalidOutcome, "未知投递结果应被拒绝")
	crossTenant := model.SupplyChainOutboxDeliveryHistory{
		TenantID: 912017, DeliveryID: delivery.ID, RecipientID: recipient.ID,
		Outcome: "accepted", PreviousStatus: "pending", NextStatus: "sent",
		AuditAction: "delivery_sent", OccurredAt: time.Date(2026, 12, 18, 9, 2, 0, 0, time.UTC),
	}
	supplyChainAssertReferenceRejected(t, database, &crossTenant, "投递历史不得跨租户引用投递")
	mutationError := database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
			return err
		}
		return transaction.Model(&model.SupplyChainOutboxDeliveryHistory{}).Where("id = ?", history.ID).Update("reason", "tampered").Error
	})
	if mutationError == nil {
		t.Fatal("投递历史不可修改")
	}
}

func TestSupplyChainMigration_RejectsBindingAgentZeroAndCrossTenantReferences(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912021)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	var validated bool
	if err := database.Raw("SELECT convalidated FROM pg_constraint WHERE conname = ? AND conrelid = 'supply_chain_account_bindings'::regclass", "fk_supply_chain_binding_agent_tenant").Scan(&validated).Error; err != nil {
		t.Fatal(err)
	}
	if !validated {
		t.Fatal("binding agent foreign key must be validated")
	}
	agent := model.SupplyChainAgent{TenantID: 912021, Name: "binding-fk-agent", Status: model.SupplyChainStatusActive}
	if err := database.Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	var binding model.SupplyChainAccountBinding
	if err := database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
			return err
		}
		binding = model.SupplyChainAccountBinding{TenantID: 912021, ChannelAccountID: "binding-fk-account", AgentID: agent.ID, Version: 1}
		return transaction.Create(&binding).Error
	}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		agentID uint64
	}{
		{name: "zero agent id", agentID: 0},
		{name: "missing agent", agentID: agent.ID + 2000},
	}
	for _, test := range cases {
		err := database.Transaction(func(transaction *gorm.DB) error {
			if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
				return err
			}
			return transaction.Exec("UPDATE supply_chain_account_bindings SET agent_id = ? WHERE tenant_id = ? AND id = ?", test.agentID, 912021, binding.ID).Error
		})
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) || postgresError.Code != "23503" {
			t.Fatalf("%s update must violate binding agent foreign key with 23503, got %v", test.name, err)
		}
	}
	crossTenantError := database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
			return err
		}
		return transaction.Exec("INSERT INTO supply_chain_account_bindings (tenant_id, channel_account_id, agent_id) VALUES (?, ?, ?)", 912022, "binding-fk-cross-account", agent.ID).Error
	})
	var postgresError *pgconn.PgError
	if !errors.As(crossTenantError, &postgresError) || postgresError.Code != "23503" {
		t.Fatalf("cross-tenant binding insert must violate foreign key with 23503, got %v", crossTenantError)
	}
	var stored model.SupplyChainAccountBinding
	if err := database.Where("tenant_id = ? AND id = ?", 912021, binding.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.AgentID != agent.ID {
		t.Fatalf("rejected binding updates must leave agent id intact, got %d", stored.AgentID)
	}
}

func TestSupplyChainMigrationAllowsMultipleRevisionsForOneItem(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912007)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	item := model.SupplyChainItem{ID: "revision-item", TenantID: 912007, CustomerID: "customer-1", Role: model.SupplyChainRoleBuyer}
	if err := database.WithContext(ctx).Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	for _, revisionNumber := range []uint{1, 2} {
		revision := model.SupplyChainItemRevision{TenantID: 912007, ItemID: item.ID, Revision: revisionNumber}
		if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
			t.Fatalf("同一稳定条目应允许修订 %d，实际错误：%v", revisionNumber, err)
		}
	}
}

func TestSupplyChainMigrationEnforcesNotificationTemplateConstraintsAndImmutableReleases(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912015)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	revision := model.SupplyChainNotificationTemplateRevision{ID: "template-revision-1", TenantID: 912015, TemplateKey: "wecom", Version: 1, Title: "合成标题", Body: "合成正文", VariableSchemaJSON: `{}`, SensitivityPolicy: "safe_task", Status: "active", CreatedBy: 23}
	if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
		t.Fatal(err)
	}
	release := model.SupplyChainNotificationTemplateRelease{ID: "template-release-1", TenantID: 912015, TemplateKey: "wecom", Action: "publish", ToVersion: 1, ActorUserID: 23}
	if err := database.WithContext(ctx).Create(&release).Error; err != nil {
		t.Fatal(err)
	}
	invalidKey := model.SupplyChainNotificationTemplateRevision{ID: "template-revision-invalid-key", TenantID: 912015, TemplateKey: "sms", Version: 1, Title: "合成标题", Body: "合成正文", VariableSchemaJSON: `{}`, SensitivityPolicy: "safe_task", CreatedBy: 23}
	supplyChainAssertReferenceRejected(t, database, &invalidKey, "未知通知模板渠道应被拒绝")
	invalidAction := model.SupplyChainNotificationTemplateRelease{ID: "template-release-invalid", TenantID: 912015, TemplateKey: "wecom", Action: "replay", ActorUserID: 23}
	supplyChainAssertReferenceRejected(t, database, &invalidAction, "未知通知模板发布动作应被拒绝")
	mutationError := database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec("SET LOCAL session_replication_role = 'origin'").Error; err != nil {
			return err
		}
		return transaction.Model(&model.SupplyChainNotificationTemplateRelease{}).Where("id = ?", release.ID).Update("reason", "tampered").Error
	})
	if mutationError == nil {
		t.Fatal("通知模板发布历史不可修改")
	}
}

func TestSupplyChainAuthorizationIntegrityMigrationFreezesVersionsAndActiveScopes(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 912020)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	agent := model.SupplyChainAgent{TenantID: 912020, Name: "integrity-agent", Status: model.SupplyChainStatusActive, Version: 3}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	task := model.SupplyChainTask{ID: "integrity-task", TenantID: 912020, EventID: "integrity-event", SystemMessageID: 1, ChannelAccountID: "41", AgentID: agent.ID, Status: model.SupplyChainStatusPending}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	for _, scope := range []model.SupplyChainMatchScopeAuthorization{
		{ID: "integrity-scope-old", TenantID: 912020, GrantedByUserID: 23, GrantedToGroupID: "integrity-group", GroupVersion: 1, AccountIDsJSON: `["41"]`, Version: 1, Status: model.SupplyChainStatusActive},
		{ID: "integrity-scope-new", TenantID: 912020, GrantedByUserID: 23, GrantedToGroupID: "integrity-group", GroupVersion: 1, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusActive},
	} {
		if err := database.WithContext(ctx).Create(&scope).Error; err != nil {
			t.Fatal(err)
		}
	}
	migration := NewSupplyChainAuthorizationIntegrityMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("授权完整性迁移应可重复执行: %v", err)
	}
	var storedTask model.SupplyChainTask
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 912020, task.ID).First(&storedTask).Error; err != nil {
		t.Fatal(err)
	}
	if storedTask.AgentVersion != 3 {
		t.Fatalf("历史任务应回填冻结的智能体版本 3，实际 %d", storedTask.AgentVersion)
	}
	var activeCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND granted_to_group_id = ? AND status = ?", 912020, "integrity-group", model.SupplyChainStatusActive).
		Count(&activeCount).Error; err != nil {
		t.Fatal(err)
	}
	if activeCount != 1 {
		t.Fatalf("同一通知组迁移后只能保留一个 active scope，实际 %d", activeCount)
	}
	duplicateActive := model.SupplyChainMatchScopeAuthorization{ID: "integrity-scope-duplicate", TenantID: 912020, GrantedByUserID: 23, GrantedToGroupID: "integrity-group", GroupVersion: 1, AccountIDsJSON: `["41"]`, Version: 1, Status: model.SupplyChainStatusActive}
	if err := database.WithContext(ctx).Create(&duplicateActive).Error; err == nil {
		t.Fatal("数据库必须阻止同一通知组出现第二个 active scope")
	}
	validRevision := model.SupplyChainAgentRevision{TenantID: 912020, AgentID: agent.ID, Version: 1, Name: "integrity-agent", Status: model.SupplyChainStatusActive, CreatedBy: 23}
	if err := database.WithContext(ctx).Create(&validRevision).Error; err != nil {
		t.Fatalf("智能体修订快照应可持久化: %v", err)
	}
	crossTenantRevision := model.SupplyChainAgentRevision{TenantID: 912021, AgentID: agent.ID, Version: 1, Name: "cross-tenant-agent", Status: model.SupplyChainStatusActive, CreatedBy: 23}
	supplyChainAssertReferenceRejected(t, database, &crossTenantRevision, "智能体修订不得跨租户引用定义")
	for _, entityType := range []string{"scope", "group"} {
		audit := model.SupplyChainConfigAudit{TenantID: 912020, EntityType: entityType, EntityID: "integrity-" + entityType, ActorUserID: 23, Action: "reject_request", Reason: "forbidden", DetailJSON: `{"outcome":"rejected","code":"forbidden"}`}
		if err := database.WithContext(ctx).Create(&audit).Error; err != nil {
			t.Fatalf("拒绝审计应记录 %s: %v", entityType, err)
		}
	}
}
