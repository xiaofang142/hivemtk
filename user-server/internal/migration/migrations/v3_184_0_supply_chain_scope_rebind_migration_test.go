package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainOwnerScopeRebindMigrationRebindsPairsAndTasksToActiveAutoScope(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainTask{},
	)
	for _, binding := range []model.SupplyChainAccountBinding{
		{TenantID: 18, ChannelAccountID: "23", AgentID: 1, Enabled: true, Version: 1, AccountGroupID: "auto-tenant-18", AccountGroupVersion: 1},
		{TenantID: 19, ChannelAccountID: "31", AgentID: 1, Enabled: true, Version: 1, AccountGroupID: "auto-tenant-19", AccountGroupVersion: 1},
	} {
		if err := database.Create(&binding).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	for _, scope := range []model.SupplyChainMatchScopeAuthorization{
		{ID: "old-scope-18", TenantID: 18, GrantedByUserID: 1, GrantedToGroupID: "old-group", GroupVersion: 1, AccountIDsJSON: `["23"]`, Version: 2, Status: model.SupplyChainStatusRevoked, EffectiveAt: &now},
		{ID: "auto-scope-18", TenantID: 18, GrantedByUserID: 1, GrantedToGroupID: "auto-tenant-18", GroupVersion: 1, AccountIDsJSON: `["23"]`, Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &now},
		{ID: "old-scope-19", TenantID: 19, GrantedByUserID: 1, GrantedToGroupID: "old-group", GroupVersion: 1, AccountIDsJSON: `["31"]`, Version: 2, Status: model.SupplyChainStatusRevoked, EffectiveAt: &now},
	} {
		if err := database.Create(&scope).Error; err != nil {
			t.Fatal(err)
		}
	}
	oldScope18 := "old-scope-18"
	oldVersion := uint(1)
	oldScope19 := "old-scope-19"
	pair18 := model.SupplyChainMatchPair{ID: "pair-18", TenantID: 18, BuyerItemID: "buyer-18", BuyerRevision: 1, SellerItemID: "seller-18", SellerRevision: 1, MatchScopeID: &oldScope18, MatchScopeVersion: &oldVersion, FitClass: "pending", QualificationJSON: "{}", Status: "notified"}
	pair19 := model.SupplyChainMatchPair{ID: "pair-19", TenantID: 19, BuyerItemID: "buyer-19", BuyerRevision: 1, SellerItemID: "seller-19", SellerRevision: 1, MatchScopeID: &oldScope19, MatchScopeVersion: &oldVersion, FitClass: "pending", QualificationJSON: "{}", Status: "notified"}
	for _, pair := range []*model.SupplyChainMatchPair{&pair18, &pair19} {
		if err := database.Create(pair).Error; err != nil {
			t.Fatal(err)
		}
	}
	task18 := model.SupplyChainTask{ID: "task-18", TenantID: 18, EventID: "event-18", SystemMessageID: 1, ChannelAccountID: "23", AgentID: 1, AgentVersion: 1, ConfigurationVersion: 1, AuthorizationID: "old-scope-18", AuthorizationVersion: 1, AccountGroupID: "old-group", AccountGroupVersion: 1, Status: "completed"}
	task19 := model.SupplyChainTask{ID: "task-19", TenantID: 19, EventID: "event-19", SystemMessageID: 2, ChannelAccountID: "31", AgentID: 1, AgentVersion: 1, ConfigurationVersion: 1, AuthorizationID: "old-scope-19", AuthorizationVersion: 1, AccountGroupID: "old-group", AccountGroupVersion: 1, Status: "completed"}
	for _, task := range []*model.SupplyChainTask{&task18, &task19} {
		if err := database.Create(task).Error; err != nil {
			t.Fatal(err)
		}
	}
	migration := NewSupplyChainOwnerScopeRebindMigration(database)
	if err := migration.Up(tenant.WithSystemScope(context.Background())); err != nil {
		t.Fatal(err)
	}
	var updatedPair18 model.SupplyChainMatchPair
	if err := database.Where("tenant_id = ? AND id = ?", 18, "pair-18").First(&updatedPair18).Error; err != nil {
		t.Fatal(err)
	}
	if updatedPair18.MatchScopeID == nil || *updatedPair18.MatchScopeID != "auto-scope-18" || updatedPair18.MatchScopeVersion == nil || *updatedPair18.MatchScopeVersion != 1 {
		t.Fatalf("pair must rebind to active auto scope: %+v", updatedPair18)
	}
	var updatedTask18 model.SupplyChainTask
	if err := database.Where("tenant_id = ? AND id = ?", 18, "task-18").First(&updatedTask18).Error; err != nil {
		t.Fatal(err)
	}
	if updatedTask18.AccountGroupID != "auto-tenant-18" || updatedTask18.AccountGroupVersion != 1 || updatedTask18.AuthorizationID != "auto-scope-18" || updatedTask18.AuthorizationVersion != 1 {
		t.Fatalf("task must rebind to active auto group and scope: %+v", updatedTask18)
	}
	var untouchedPair19 model.SupplyChainMatchPair
	if err := database.Where("tenant_id = ? AND id = ?", 19, "pair-19").First(&untouchedPair19).Error; err != nil {
		t.Fatal(err)
	}
	if untouchedPair19.MatchScopeID == nil || *untouchedPair19.MatchScopeID != "old-scope-19" || untouchedPair19.MatchScopeVersion == nil || *untouchedPair19.MatchScopeVersion != 1 {
		t.Fatalf("tenant without active auto scope must remain untouched: %+v", untouchedPair19)
	}
	var untouchedTask19 model.SupplyChainTask
	if err := database.Where("tenant_id = ? AND id = ?", 19, "task-19").First(&untouchedTask19).Error; err != nil {
		t.Fatal(err)
	}
	if untouchedTask19.AuthorizationID != "old-scope-19" || untouchedTask19.AccountGroupID != "old-group" {
		t.Fatalf("tenant without active auto scope task must remain untouched: %+v", untouchedTask19)
	}
	if err := migration.Up(tenant.WithSystemScope(context.Background())); err != nil {
		t.Fatalf("migration must be idempotent: %v", err)
	}
}
