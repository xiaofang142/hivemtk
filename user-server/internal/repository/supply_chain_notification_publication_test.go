package repository_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type supplyChainPublicationFixture struct {
	tenantID             uint
	buyerItemID          string
	sellerItemID         string
	buyerCustomerID      string
	sellerCustomerID     string
	buyerAccountID       string
	sellerAccountID      string
	groupID              string
	groupVersion         uint
	buyerBindingVersion  uint
	sellerBindingVersion uint
	buyerEmployeeID      uint
	sellerEmployeeID     uint
	bothEmployeeID       uint
	buyerNotificationID  string
	sellerNotificationID string
	scopeID              string
	scopeVersion         uint
	pairID               string
	materialEventID      string
	buyerConversationID  string
	sellerConversationID string
	buyerMessageID       uint64
	sellerMessageID      uint64
}

func TestSupplyChainNotificationPublicationCreatesCanonicalStateAtomically(t *testing.T) {
	database, ctx, fixture := newSupplyChainPublicationFixture(t)
	write := fixture.buyerWrite()
	result, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
	if err != nil {
		t.Fatalf("publish supply-chain notification: %v", err)
	}
	if result == nil || result.Pair.ID != fixture.pairID || result.Pair.BuyerItemID != fixture.buyerItemID || result.Pair.SellerItemID != fixture.sellerItemID ||
		result.Pair.BuyerRevision != 1 || result.Pair.SellerRevision != 1 || result.Pair.MatchScopeID == nil || *result.Pair.MatchScopeID != fixture.scopeID ||
		result.Pair.MatchScopeVersion == nil || *result.Pair.MatchScopeVersion != fixture.scopeVersion || result.Pair.Status != "notified" {
		t.Fatalf("unexpected stored pair: %+v", result)
	}
	if len(result.Contributions) != 2 || !containsSupplyChainContribution(result.Contributions, fixture.buyerCustomerID, "buyer") ||
		!containsSupplyChainContribution(result.Contributions, fixture.sellerCustomerID, "seller") {
		t.Fatalf("expected one buyer and one seller contribution, got %+v", result.Contributions)
	}
	if len(result.Notifications) != 1 {
		t.Fatalf("expected one notification event, got %+v", result.Notifications)
	}
	notification := result.Notifications[0]
	if notification.Event.ID != fixture.buyerNotificationID || notification.Event.PairID != fixture.pairID || notification.Event.ChannelAccountID != fixture.buyerAccountID ||
		notification.Event.GroupVersion != fixture.groupVersion || notification.Event.TemplateVersion != 2 || notification.Event.ViewLevel != "safe_task" || notification.Event.Status != "pending" {
		t.Fatalf("unexpected notification event: %+v", notification.Event)
	}
	if len(notification.Recipients) != 2 {
		t.Fatalf("expected two recipients, got %+v", notification.Recipients)
	}
	both := supplyChainPublicationRecipientResult(notification.Recipients, fixture.bothEmployeeID)
	buyerOnly := supplyChainPublicationRecipientResult(notification.Recipients, fixture.buyerEmployeeID)
	if both.Projection.Kind != "full" || both.Projection.Buyer == nil || both.Projection.Seller == nil ||
		both.Projection.Buyer.ItemID != fixture.buyerItemID || both.Projection.Seller.ItemID != fixture.sellerItemID ||
		both.Projection.Buyer.CustomerID != fixture.buyerCustomerID || both.Projection.Seller.CustomerID != fixture.sellerCustomerID {
		t.Fatalf("both-side recipient should receive full projection, got %+v", both.Projection)
	}
	if buyerOnly.Projection.Kind != "safe_task" || buyerOnly.Projection.Buyer != nil || buyerOnly.Projection.Seller != nil ||
		buyerOnly.Projection.Task != "有一条新的供需线索待处理" {
		t.Fatalf("single-side recipient must receive only safe task projection, got %+v", buyerOnly.Projection)
	}
	if buyerOnly.Recipient.ChannelIdentity != "wecom-buyer-91" || buyerOnly.Recipient.IdentityVersion != 1 ||
		buyerOnly.Outbox.Status != "pending" || buyerOnly.Outbox.IdempotencyKey == "" ||
		buyerOnly.Outbox.IdempotencyKey == both.Outbox.IdempotencyKey || buyerOnly.Outbox.AttemptCount != 0 {
		t.Fatalf("unexpected recipient or outbox state: %+v", buyerOnly)
	}
	var pairCount, contributionCount, notificationCount, recipientCount, outboxCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchPair{}).Where("tenant_id = ?", fixture.tenantID).Count(&pairCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainRecommendationContribution{}).Where("tenant_id = ?", fixture.tenantID).Count(&contributionCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationEvent{}).Where("tenant_id = ?", fixture.tenantID).Count(&notificationCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationRecipient{}).Where("tenant_id = ?", fixture.tenantID).Count(&recipientCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainOutboxDelivery{}).Where("tenant_id = ?", fixture.tenantID).Count(&outboxCount).Error; err != nil {
		t.Fatal(err)
	}
	if pairCount != 1 || contributionCount != 2 || notificationCount != 1 || recipientCount != 2 || outboxCount != 2 {
		t.Fatalf("unexpected persisted counts pair=%d contribution=%d notification=%d recipient=%d outbox=%d", pairCount, contributionCount, notificationCount, recipientCount, outboxCount)
	}
}

func TestSupplyChainNotificationPublicationIsIdempotentAcrossRetriesAndSides(t *testing.T) {
	database, ctx, fixture := newSupplyChainPublicationFixture(t)
	repositoryInstance := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database)
	buyerWrite := fixture.buyerWrite()
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, buyerWrite); err != nil {
		t.Fatalf("first buyer publish: %v", err)
	}
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, buyerWrite); err != nil {
		t.Fatalf("repeated buyer publish: %v", err)
	}
	sellerWrite := fixture.sellerWrite()
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, sellerWrite); err != nil {
		t.Fatalf("seller side publish: %v", err)
	}
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, sellerWrite); err != nil {
		t.Fatalf("repeated seller publish: %v", err)
	}
	var pairCount, contributionCount, notificationCount, recipientCount, outboxCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchPair{}).Where("tenant_id = ?", fixture.tenantID).Count(&pairCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainRecommendationContribution{}).Where("tenant_id = ?", fixture.tenantID).Count(&contributionCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationEvent{}).Where("tenant_id = ?", fixture.tenantID).Count(&notificationCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationRecipient{}).Where("tenant_id = ?", fixture.tenantID).Count(&recipientCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainOutboxDelivery{}).Where("tenant_id = ?", fixture.tenantID).Count(&outboxCount).Error; err != nil {
		t.Fatal(err)
	}
	if pairCount != 1 || contributionCount != 2 || notificationCount != 2 || recipientCount != 4 || outboxCount != 4 {
		t.Fatalf("idempotency failed pair=%d contribution=%d notification=%d recipient=%d outbox=%d", pairCount, contributionCount, notificationCount, recipientCount, outboxCount)
	}
	var contributions []model.SupplyChainRecommendationContribution
	if err := database.WithContext(ctx).Where("tenant_id = ? AND pair_id = ?", fixture.tenantID, fixture.pairID).Order("id ASC").Find(&contributions).Error; err != nil {
		t.Fatal(err)
	}
	if len(contributions) != 2 || contributions[0].Role != "buyer" || contributions[0].CustomerID != fixture.buyerCustomerID ||
		contributions[1].Role != "seller" || contributions[1].CustomerID != fixture.sellerCustomerID {
		t.Fatalf("contributions must remain canonical and unduplicated: %+v", contributions)
	}
	var outboxes []model.SupplyChainOutboxDelivery
	if err := database.WithContext(ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&outboxes).Error; err != nil {
		t.Fatal(err)
	}
	for index, outbox := range outboxes {
		if outbox.Status != "pending" || outbox.IdempotencyKey == "" {
			t.Fatalf("outbox %d must be pending with idempotency key: %+v", index, outbox)
		}
		for other := 0; other < index; other++ {
			if outboxes[other].IdempotencyKey == outbox.IdempotencyKey {
				t.Fatalf("duplicate outbox idempotency key: %+v", outboxes)
			}
		}
	}
}

func TestSupplyChainNotificationPublicationSingleSideProjectionHidesCounterpart(t *testing.T) {
	database, ctx, fixture := newSupplyChainPublicationFixture(t)
	buyerWrite := fixture.buyerWrite()
	buyerWrite.Notifications[0].Recipients[1].SellerVisibility = repository.SupplyChainNotificationVisibilityProof{
		TenantID: fixture.tenantID, Current: true, Proven: true, Customer: true, Item: true,
	}
	result, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, buyerWrite)
	if err != nil {
		t.Fatalf("publish buyer notification: %v", err)
	}
	buyerOnly := supplyChainPublicationRecipientResult(result.Notifications[0].Recipients, fixture.buyerEmployeeID)
	if buyerOnly.Projection.Kind != "safe_task" || buyerOnly.Projection.Buyer != nil || buyerOnly.Projection.Seller != nil {
		t.Fatalf("buyer-only group member must not receive full projection: %+v", buyerOnly.Projection)
	}
	encoded, err := json.Marshal(buyerOnly.Projection)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{fixture.sellerCustomerID, fixture.sellerItemID, fixture.buyerCustomerID, fixture.buyerItemID} {
		if containsString(string(encoded), forbidden) {
			t.Fatalf("safe task projection leaked %q: %s", forbidden, encoded)
		}
	}
	sellerWrite := fixture.sellerWrite()
	sellerResult, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, sellerWrite)
	if err != nil {
		t.Fatalf("publish seller notification: %v", err)
	}
	sellerOnly := supplyChainPublicationRecipientResult(sellerResult.Notifications[0].Recipients, fixture.sellerEmployeeID)
	if sellerOnly.Projection.Kind != "safe_task" || sellerOnly.Projection.Buyer != nil || sellerOnly.Projection.Seller != nil {
		t.Fatalf("seller-only group member must not receive full projection: %+v", sellerOnly.Projection)
	}
	encoded, err = json.Marshal(sellerOnly.Projection)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{fixture.buyerCustomerID, fixture.buyerItemID, fixture.sellerCustomerID, fixture.sellerItemID} {
		if containsString(string(encoded), forbidden) {
			t.Fatalf("seller safe task projection leaked %q: %s", forbidden, encoded)
		}
	}
}

func TestSupplyChainNotificationPublicationRejectsUnavailableContextAndInvalidInput(t *testing.T) {
	database, ctx, fixture := newSupplyChainPublicationFixture(t)
	repositoryInstance := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database)
	write := fixture.buyerWrite()

	if _, err := repositoryInstance.PublishSupplyChainNotification(context.Background(), write); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationUnavailable) {
		t.Fatalf("missing tenant context must fail closed, got %v", err)
	}
	if _, err := repositoryInstance.PublishSupplyChainNotification(tenant.WithSystemScope(ctx), write); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationUnavailable) {
		t.Fatalf("system scope must fail closed, got %v", err)
	}
	if _, err := repositoryInstance.PublishSupplyChainNotification(tenant.WithTenantID(context.Background(), fixture.tenantID+1), write); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationUnavailable) {
		t.Fatalf("mismatched tenant context must fail closed, got %v", err)
	}

	wrongPair := write
	wrongPair.PairID = "fabricated-pair"
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, wrongPair); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
		t.Fatalf("non-canonical pair ID must be rejected, got %v", err)
	}
	missingEvent := write
	missingEvent.MaterialEventID = ""
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, missingEvent); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
		t.Fatalf("missing material event ID must be rejected, got %v", err)
	}
	emptyNotifications := write
	emptyNotifications.Notifications = nil
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, emptyNotifications); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
		t.Fatalf("publication without notification events must be rejected, got %v", err)
	}
	duplicateRecipient := write
	duplicateRecipient.Notifications = append([]repository.SupplyChainNotificationEventWrite(nil), write.Notifications...)
	duplicateRecipient.Notifications[0].Recipients = append([]repository.SupplyChainNotificationRecipientWrite(nil), write.Notifications[0].Recipients...)
	duplicateRecipient.Notifications[0].Recipients[1] = duplicateRecipient.Notifications[0].Recipients[0]
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, duplicateRecipient); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
		t.Fatalf("duplicate recipient must be rejected, got %v", err)
	}
	crossTenantProof := write
	crossTenantProof.BuyerProof.TenantID = fixture.tenantID + 1
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, crossTenantProof); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
		t.Fatalf("cross-tenant side proof must be rejected, got %v", err)
	}
	staleProof := write
	staleProof.BuyerProof.Current = false
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, staleProof); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
		t.Fatalf("non-current side proof must be rejected, got %v", err)
	}
	invalidVisibility := write
	invalidVisibility.Notifications = append([]repository.SupplyChainNotificationEventWrite(nil), write.Notifications...)
	invalidVisibility.Notifications[0].Recipients = append([]repository.SupplyChainNotificationRecipientWrite(nil), write.Notifications[0].Recipients...)
	invalidVisibility.Notifications[0].Recipients[0].SellerVisibility.TenantID = fixture.tenantID + 1
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, invalidVisibility); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
		t.Fatalf("cross-tenant visibility proof must be rejected, got %v", err)
	}
	assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
}

func TestSupplyChainNotificationPublicationRejectsStaleCurrentAuthorization(t *testing.T) {
	t.Run("binding version", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.SupplyChainAccountBinding{}).
			Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, fixture.buyerAccountID).
			Update("version", gorm.Expr("version + 1")).Error; err != nil {
			t.Fatal(err)
		}
		write := fixture.buyerWrite()
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("stale binding version must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("disabled binding", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.SupplyChainAccountBinding{}).
			Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, fixture.sellerAccountID).
			Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
		write := fixture.buyerWrite()
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("disabled binding must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("group version", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.SupplyChainAccountNotificationGroup{}).
			Where("tenant_id = ? AND group_id = ?", fixture.tenantID, fixture.groupID).
			Update("version", fixture.groupVersion+1).Error; err != nil {
			t.Fatal(err)
		}
		write := fixture.buyerWrite()
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("stale group version must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("scope revoked", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
			Updates(map[string]any{"status": model.SupplyChainStatusRevoked, "version": fixture.scopeVersion + 1}).Error; err != nil {
			t.Fatal(err)
		}
		write := fixture.buyerWrite()
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("revoked scope must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("missing assignment", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		if err := database.WithContext(ctx).Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, fixture.sellerAccountID).
			Delete(&model.SupplyChainAccountGroupAssignment{}).Error; err != nil {
			t.Fatal(err)
		}
		write := fixture.buyerWrite()
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("missing group assignment must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("cross tenant item", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		foreignContext := tenant.OnlyTenant(context.Background(), fixture.tenantID+1)
		foreignItem := model.SupplyChainItem{ID: "publication-foreign-item-92", TenantID: fixture.tenantID + 1, CustomerID: fixture.buyerCustomerID, Role: model.SupplyChainRoleBuyer, SourceAccountID: fixture.buyerAccountID, PrincipalType: "unknown", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
		if err := database.WithContext(foreignContext).Create(&foreignItem).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(foreignContext).Create(&model.SupplyChainItemRevision{TenantID: fixture.tenantID + 1, ItemID: foreignItem.ID, Revision: 1, Title: "foreign buyer demand", ProductServiceType: "service", Description: "foreign"}).Error; err != nil {
			t.Fatal(err)
		}
		write := fixture.buyerWrite()
		write.BuyerItemID = foreignItem.ID
		write.PairID = supplyChainPublicationPairID(fixture.tenantID, foreignItem.ID, 1, fixture.sellerItemID, 1)
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("cross-tenant item must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("stale item revision", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerItemID).
			Update("current_revision", 2).Error; err != nil {
			t.Fatal(err)
		}
		write := fixture.buyerWrite()
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("stale item revision must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
}

func TestSupplyChainNotificationPublicationRejectsUnprovenRecipientMembership(t *testing.T) {
	t.Run("recipient not in snapshot", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		if err := database.WithContext(ctx).Where("tenant_id = ? AND channel_account_id = ? AND employee_user_id = ?",
			fixture.tenantID, fixture.buyerAccountID, fixture.buyerEmployeeID).Delete(&model.SupplyChainAccountGroupSnapshot{}).Error; err != nil {
			t.Fatal(err)
		}
		write := fixture.buyerWrite()
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("recipient without snapshot membership must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("channel identity mismatch", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		write := fixture.buyerWrite()
		write.Notifications[0].Recipients[0].ChannelIdentity = "forged-identity"
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("channel identity mismatch must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("event account outside pair", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		write := fixture.buyerWrite()
		write.Notifications[0].ChannelAccountID = "foreign-account"
		if _, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
			t.Fatalf("notification account outside pair must be invalid, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
}

func TestSupplyChainNotificationPublicationRejectsConflictingOutboxIdempotencyKey(t *testing.T) {
	database, ctx, fixture := newSupplyChainPublicationFixture(t)
	write := fixture.buyerWrite()
	write.Notifications[0].Recipients[1].OutboxIdempotencyKey = write.Notifications[0].Recipients[0].OutboxIdempotencyKey
	if _, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid) {
		t.Fatalf("duplicate outbox idempotency key within publication must be invalid, got %v", err)
	}
	assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
}

func newSupplyChainPublicationFixture(t *testing.T) (*gorm.DB, context.Context, supplyChainPublicationFixture) {
	t.Helper()
	return newSupplyChainPublicationFixtureWithAccounts(t, "publication-buyer-account-91", "publication-seller-account-91")
}

func newSupplyChainPublicationFixtureWithAccounts(t *testing.T, buyerAccountID, sellerAccountID string) (*gorm.DB, context.Context, supplyChainPublicationFixture) {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	const tenantID uint = 91
	ctx := tenant.OnlyTenant(context.Background(), tenantID)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.EmployeeNotifyPreference{},
		&model.ChannelAccount{},
		&model.Customer{},
		&model.MessageHub{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainRecommendationContribution{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainEmployeeAction{},
		&model.SupplyChainTraceEvent{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	fixture := supplyChainPublicationFixture{
		tenantID:             tenantID,
		buyerItemID:          "publication-buyer-item-91",
		sellerItemID:         "publication-seller-item-91",
		buyerCustomerID:      "publication-buyer-customer-91",
		sellerCustomerID:     "publication-seller-customer-91",
		buyerAccountID:       buyerAccountID,
		sellerAccountID:      sellerAccountID,
		groupID:              "publication-group-91",
		groupVersion:         4,
		buyerBindingVersion:  7,
		sellerBindingVersion: 8,
		buyerNotificationID:  "publication-notification-buyer-91",
		sellerNotificationID: "publication-notification-seller-91",
		scopeID:              "publication-scope-91",
		scopeVersion:         2,
		materialEventID:      "publication-material-event-91",
		buyerConversationID:  "publication-buyer-conversation-91",
		sellerConversationID: "publication-seller-conversation-91",
		buyerMessageID:       9101,
		sellerMessageID:      9102,
	}
	fixture.pairID = supplyChainPublicationPairID(tenantID, fixture.buyerItemID, 1, fixture.sellerItemID, 1)
	buyerEmployee := model.SystemUser{TenantID: tenantID, Username: "publication-buyer-employee-91", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "wecom-buyer-91"}}
	sellerEmployee := model.SystemUser{TenantID: tenantID, Username: "publication-seller-employee-91", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "wecom-seller-91"}}
	bothEmployee := model.SystemUser{TenantID: tenantID, Username: "publication-both-employee-91", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "wecom-both-91"}}
	for _, employee := range []*model.SystemUser{&buyerEmployee, &sellerEmployee, &bothEmployee} {
		if err := database.WithContext(ctx).Create(employee).Error; err != nil {
			t.Fatal(err)
		}
	}
	fixture.buyerEmployeeID = buyerEmployee.ID
	fixture.sellerEmployeeID = sellerEmployee.ID
	fixture.bothEmployeeID = bothEmployee.ID
	agent := model.SupplyChainAgent{TenantID: tenantID, Name: "publication-agent-91", Status: model.SupplyChainStatusActive, Version: 1}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	group := model.SupplyChainAccountNotificationGroup{TenantID: tenantID, GroupID: fixture.groupID, Version: fixture.groupVersion, CreatedBy: buyerEmployee.ID}
	if err := database.WithContext(ctx).Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	bindings := []model.SupplyChainAccountBinding{
		{TenantID: tenantID, ChannelAccountID: fixture.buyerAccountID, AgentID: agent.ID, AccountGroupID: fixture.groupID, AccountGroupVersion: fixture.groupVersion, Enabled: true, Version: fixture.buyerBindingVersion},
		{TenantID: tenantID, ChannelAccountID: fixture.sellerAccountID, AgentID: agent.ID, AccountGroupID: fixture.groupID, AccountGroupVersion: fixture.groupVersion, Enabled: true, Version: fixture.sellerBindingVersion},
	}
	if err := database.WithContext(ctx).Create(&bindings).Error; err != nil {
		t.Fatal(err)
	}
	assignments := []model.SupplyChainAccountGroupAssignment{
		{TenantID: tenantID, ChannelAccountID: fixture.buyerAccountID, GroupID: fixture.groupID, GroupVersion: fixture.groupVersion},
		{TenantID: tenantID, ChannelAccountID: fixture.sellerAccountID, GroupID: fixture.groupID, GroupVersion: fixture.groupVersion},
	}
	if err := database.WithContext(ctx).Create(&assignments).Error; err != nil {
		t.Fatal(err)
	}
	snapshots := []model.SupplyChainAccountGroupSnapshot{
		{TenantID: tenantID, ChannelAccountID: fixture.buyerAccountID, GroupID: fixture.groupID, GroupVersion: fixture.groupVersion, EmployeeUserID: buyerEmployee.ID, ChannelIdentity: "wecom-buyer-91", IdentitySource: "wecom"},
		{TenantID: tenantID, ChannelAccountID: fixture.buyerAccountID, GroupID: fixture.groupID, GroupVersion: fixture.groupVersion, EmployeeUserID: bothEmployee.ID, ChannelIdentity: "wecom-both-91", IdentitySource: "wecom"},
		{TenantID: tenantID, ChannelAccountID: fixture.sellerAccountID, GroupID: fixture.groupID, GroupVersion: fixture.groupVersion, EmployeeUserID: sellerEmployee.ID, ChannelIdentity: "wecom-seller-91", IdentitySource: "wecom"},
		{TenantID: tenantID, ChannelAccountID: fixture.sellerAccountID, GroupID: fixture.groupID, GroupVersion: fixture.groupVersion, EmployeeUserID: bothEmployee.ID, ChannelIdentity: "wecom-both-91", IdentitySource: "wecom"},
	}
	if err := database.WithContext(ctx).Create(&snapshots).Error; err != nil {
		t.Fatal(err)
	}
	buyerItem := model.SupplyChainItem{ID: fixture.buyerItemID, TenantID: tenantID, CustomerID: fixture.buyerCustomerID, Role: model.SupplyChainRoleBuyer, SourceAccountID: fixture.buyerAccountID, PrincipalType: "unknown", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	sellerItem := model.SupplyChainItem{ID: fixture.sellerItemID, TenantID: tenantID, CustomerID: fixture.sellerCustomerID, Role: model.SupplyChainRoleSeller, SourceAccountID: fixture.sellerAccountID, PrincipalType: "unknown", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	if err := database.WithContext(ctx).Create(&buyerItem).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&sellerItem).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: tenantID, ItemID: fixture.buyerItemID, Revision: 1, Title: "buyer demand", ProductServiceType: "service", Description: "synthetic buyer demand"},
		{TenantID: tenantID, ItemID: fixture.sellerItemID, Revision: 1, Title: "seller resource", ProductServiceType: "service", Description: "synthetic seller resource"},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	evidences := []model.SupplyChainItemEvidence{
		{
			ID: "publication-buyer-evidence-91", TenantID: tenantID, ItemID: fixture.buyerItemID, ItemRevision: 1,
			SourceType: "system_message", ChannelAccountID: fixture.buyerAccountID, ConversationID: fixture.buyerConversationID,
			SystemMessageID: fixture.buyerMessageID, AuthorID: fixture.buyerCustomerID, SupportedField: "description", QuoteReference: "buyer quote", ContentHash: "buyer-hash",
		},
		{
			ID: "publication-seller-evidence-91", TenantID: tenantID, ItemID: fixture.sellerItemID, ItemRevision: 1,
			SourceType: "system_message", ChannelAccountID: fixture.sellerAccountID, ConversationID: fixture.sellerConversationID,
			SystemMessageID: fixture.sellerMessageID, AuthorID: fixture.sellerCustomerID, SupportedField: "description", QuoteReference: "seller quote", ContentHash: "seller-hash",
		},
	}
	if err := database.WithContext(ctx).Create(&evidences).Error; err != nil {
		t.Fatal(err)
	}
	occurred := time.Now().UTC().Add(-time.Hour)
	hubs := []model.MessageHub{
		{
			ID: uint(fixture.buyerMessageID), TenantID: tenantID, GroupCode: "wechat",
			AccountID: fixture.buyerAccountID, ConversationID: fixture.buyerConversationID,
			MsgID: "publication-buyer-msg-91", Direction: "inbound", MsgType: "text",
			SenderID: fixture.buyerCustomerID, Content: "buyer source message", SentAt: occurred,
		},
		{
			ID: uint(fixture.sellerMessageID), TenantID: tenantID, GroupCode: "wechat",
			AccountID: fixture.sellerAccountID, ConversationID: fixture.sellerConversationID,
			MsgID: "publication-seller-msg-91", Direction: "inbound", MsgType: "text",
			SenderID: fixture.sellerCustomerID, Content: "seller source message", SentAt: occurred,
		},
	}
	if err := database.WithContext(ctx).Create(&hubs).Error; err != nil {
		t.Fatal(err)
	}
	effective := time.Now().UTC().Add(-time.Hour)
	expires := time.Now().UTC().Add(time.Hour)
	scope := model.SupplyChainMatchScopeAuthorization{
		ID: fixture.scopeID, TenantID: tenantID, GrantedByUserID: buyerEmployee.ID,
		GrantedToGroupID: fixture.groupID, GroupVersion: fixture.groupVersion,
		AccountIDsJSON: `["` + fixture.buyerAccountID + `","` + fixture.sellerAccountID + `"]`,
		Version:        fixture.scopeVersion, Status: model.SupplyChainStatusActive,
		EffectiveAt: &effective, ExpiresAt: &expires,
	}
	if err := database.WithContext(ctx).Create(&scope).Error; err != nil {
		t.Fatal(err)
	}
	return database, ctx, fixture
}

func (fixture supplyChainPublicationFixture) baseWrite() repository.SupplyChainNotificationPublicationWrite {
	return repository.SupplyChainNotificationPublicationWrite{
		TenantID:          fixture.tenantID,
		PairID:            fixture.pairID,
		BuyerItemID:       fixture.buyerItemID,
		BuyerRevision:     1,
		SellerItemID:      fixture.sellerItemID,
		SellerRevision:    1,
		MatchScopeID:      fixture.scopeID,
		MatchScopeVersion: fixture.scopeVersion,
		MaterialEventID:   fixture.materialEventID,
		BuyerProof: repository.SupplyChainNotificationSideProof{
			TenantID: fixture.tenantID, AccountID: fixture.buyerAccountID, GroupID: fixture.groupID,
			GroupVersion: fixture.groupVersion, BindingVersion: fixture.buyerBindingVersion, Current: true,
		},
		SellerProof: repository.SupplyChainNotificationSideProof{
			TenantID: fixture.tenantID, AccountID: fixture.sellerAccountID, GroupID: fixture.groupID,
			GroupVersion: fixture.groupVersion, BindingVersion: fixture.sellerBindingVersion, Current: true,
		},
	}
}

func (fixture supplyChainPublicationFixture) buyerWrite() repository.SupplyChainNotificationPublicationWrite {
	write := fixture.baseWrite()
	write.Notifications = []repository.SupplyChainNotificationEventWrite{{
		NotificationID: fixture.buyerNotificationID, ChannelAccountID: fixture.buyerAccountID,
		GroupID: fixture.groupID, GroupVersion: fixture.groupVersion, TemplateVersion: 2, GroupCode: "wecom",
		Recipients: []repository.SupplyChainNotificationRecipientWrite{
			{
				EmployeeUserID: fixture.bothEmployeeID, ChannelIdentity: "wecom-both-91", IdentityVersion: 1,
				OutboxIdempotencyKey: "outbox-91-buyer-both",
				BuyerVisibility:      fixture.buyerVisibilityProof(),
				SellerVisibility:     fixture.sellerVisibilityProof(),
			},
			{
				EmployeeUserID: fixture.buyerEmployeeID, ChannelIdentity: "wecom-buyer-91", IdentityVersion: 1,
				BuyerVisibility:  fixture.buyerVisibilityProof(),
				SellerVisibility: repository.SupplyChainNotificationVisibilityProof{TenantID: fixture.tenantID, Current: true, Proven: true, Customer: false, Item: false},
			},
		},
	}}
	return write
}

func (fixture supplyChainPublicationFixture) sellerWrite() repository.SupplyChainNotificationPublicationWrite {
	write := fixture.baseWrite()
	write.Notifications = []repository.SupplyChainNotificationEventWrite{{
		NotificationID: fixture.sellerNotificationID, ChannelAccountID: fixture.sellerAccountID,
		GroupID: fixture.groupID, GroupVersion: fixture.groupVersion, TemplateVersion: 2, GroupCode: "wecom",
		Recipients: []repository.SupplyChainNotificationRecipientWrite{
			{
				EmployeeUserID: fixture.bothEmployeeID, ChannelIdentity: "wecom-both-91", IdentityVersion: 1,
				OutboxIdempotencyKey: "outbox-91-seller-both",
				BuyerVisibility:      fixture.buyerVisibilityProof(),
				SellerVisibility:     fixture.sellerVisibilityProof(),
			},
			{
				EmployeeUserID: fixture.sellerEmployeeID, ChannelIdentity: "wecom-seller-91", IdentityVersion: 1,
				OutboxIdempotencyKey: "outbox-91-seller-only",
				BuyerVisibility:      repository.SupplyChainNotificationVisibilityProof{TenantID: fixture.tenantID, Current: true, Proven: true, Customer: false, Item: false},
				SellerVisibility:     fixture.sellerVisibilityProof(),
			},
		},
	}}
	return write
}

func (fixture supplyChainPublicationFixture) buyerVisibilityProof() repository.SupplyChainNotificationVisibilityProof {
	return repository.SupplyChainNotificationVisibilityProof{
		TenantID: fixture.tenantID, Current: true, Proven: true, Customer: true, Item: true,
		Sources: []repository.SupplyChainNotificationSourceVisibilityProof{
			{EvidenceID: "publication-buyer-evidence-91", AccountID: fixture.buyerAccountID, SourceType: "system_message", SessionID: fixture.buyerConversationID, MessageID: "9101", AuthorID: fixture.buyerCustomerID, Visible: true},
		},
	}
}

func (fixture supplyChainPublicationFixture) sellerVisibilityProof() repository.SupplyChainNotificationVisibilityProof {
	return repository.SupplyChainNotificationVisibilityProof{
		TenantID: fixture.tenantID, Current: true, Proven: true, Customer: true, Item: true,
		Sources: []repository.SupplyChainNotificationSourceVisibilityProof{
			{EvidenceID: "publication-seller-evidence-91", AccountID: fixture.sellerAccountID, SourceType: "system_message", SessionID: fixture.sellerConversationID, MessageID: "9102", AuthorID: fixture.sellerCustomerID, Visible: true},
		},
	}
}

func TestSupplyChainNotificationPublicationRespectsVisibleRevision(t *testing.T) {
	database, ctx, fixture := newSupplyChainPublicationFixture(t)
	for _, itemID := range []string{fixture.buyerItemID, fixture.sellerItemID} {
		if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, itemID).
			Updates(map[string]any{"current_revision": 2, "substantive_revision": 1}).Error; err != nil {
			t.Fatal(err)
		}
		revision := model.SupplyChainItemRevision{
			TenantID: fixture.tenantID, ItemID: itemID, Revision: 2,
			Title: "non-substantive revision", ProductServiceType: "service", Description: "non-substantive revision",
		}
		if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
			t.Fatal(err)
		}
	}
	repositoryInstance := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database)
	result, err := repositoryInstance.PublishSupplyChainNotification(ctx, fixture.buyerWrite())
	if err != nil {
		t.Fatalf("publish pinned to visible revision: %v", err)
	}
	if result.Pair.BuyerRevision != 1 || result.Pair.SellerRevision != 1 {
		t.Fatalf("published pair must pin visible revision one: %+v", result.Pair)
	}
	both := supplyChainPublicationRecipientResult(result.Notifications[0].Recipients, fixture.bothEmployeeID)
	if both.Projection.Kind != "full" {
		t.Fatalf("visible revision one sources must keep full projection: %+v", both.Projection)
	}
	nonVisibleWrite := fixture.buyerWrite()
	nonVisibleWrite.BuyerRevision = 2
	nonVisibleWrite.PairID = supplyChainPublicationPairID(fixture.tenantID, fixture.buyerItemID, 2, fixture.sellerItemID, 1)
	if _, err := repositoryInstance.PublishSupplyChainNotification(ctx, nonVisibleWrite); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
		t.Fatalf("publish pinned to non-visible current revision must conflict, got %v", err)
	}
	assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 1, 2, 1, 2, 2)
}

func TestSupplyChainNotificationPublicationRequiresEverySourceProofForFullView(t *testing.T) {
	database, ctx, fixture := newSupplyChainPublicationFixture(t)
	write := fixture.buyerWrite()
	write.Notifications[0].Recipients[0].SellerVisibility.Sources[0].Visible = false
	result, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, write)
	if err != nil {
		t.Fatalf("publish with restricted source proof: %v", err)
	}
	both := supplyChainPublicationRecipientResult(result.Notifications[0].Recipients, fixture.bothEmployeeID)
	if both.Projection.Kind != "safe_task" || both.Projection.Buyer != nil || both.Projection.Seller != nil {
		t.Fatalf("restricted source proof must not produce full projection: %+v", both.Projection)
	}
	encoded, err := json.Marshal(both.Projection)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{fixture.sellerCustomerID, fixture.sellerItemID, fixture.buyerCustomerID, fixture.buyerItemID} {
		if containsString(string(encoded), forbidden) {
			t.Fatalf("restricted source projection leaked %q: %s", forbidden, encoded)
		}
	}
	missingSources := fixture.buyerWrite()
	missingSources.Notifications[0].Recipients[0].SellerVisibility.Sources = nil
	missingResult, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, missingSources)
	if err == nil {
		for _, recipient := range missingResult.Notifications[0].Recipients {
			if recipient.Recipient.EmployeeUserID == fixture.bothEmployeeID && recipient.Projection.Kind == "full" {
				t.Fatalf("missing source proofs must not produce full projection: %+v", recipient.Projection)
			}
		}
	}
}

func TestSupplyChainNotificationPublicationAutoOwnerChecksCurrentMembershipAndSources(t *testing.T) {
	t.Run("current owner and source publishes full", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainAutoPublicationFixture(t)
		result, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, fixture.buyerWrite())
		if err != nil {
			t.Fatalf("publish auto owner notification: %v", err)
		}
		both := supplyChainPublicationRecipientResult(result.Notifications[0].Recipients, fixture.bothEmployeeID)
		if both.Projection.Kind != repository.SupplyChainNotificationPublicationViewFull || both.Projection.Buyer == nil || both.Projection.Seller == nil {
			t.Fatalf("current auto owner with current source must receive full projection: %+v", both.Projection)
		}
	})
	t.Run("owner removed rejects", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainAutoPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.ChannelAccount{}).
			Where("tenant_id = ? AND id IN ?", fixture.tenantID, []uint{9301, 9302}).
			Update("owner_user_ids", model.JSONStrings{strconv.FormatUint(uint64(fixture.sellerEmployeeID), 10)}).Error; err != nil {
			t.Fatal(err)
		}
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, fixture.buyerWrite())
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("removed owner must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("disabled account rejects", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainAutoPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.ChannelAccount{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, 9301).
			Update("status", 0).Error; err != nil {
			t.Fatal(err)
		}
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, fixture.buyerWrite())
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("disabled owner account must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("disabled binding rejects", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainAutoPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.SupplyChainAccountBinding{}).
			Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, "9301").
			Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, fixture.buyerWrite())
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("disabled owner binding must conflict, got %v", err)
		}
		assertSupplyChainPublicationRowCounts(t, ctx, database, fixture.tenantID, 0, 0, 0, 0, 0)
	})
	t.Run("recalled source degrades to safe task", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainAutoPublicationFixture(t)
		if err := database.WithContext(ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerMessageID).
			Update("recalled_at", time.Now().UTC()).Error; err != nil {
			t.Fatal(err)
		}
		result, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, fixture.buyerWrite())
		if err != nil {
			t.Fatalf("recalled source should degrade without writing full: %v", err)
		}
		for _, recipient := range result.Notifications[0].Recipients {
			if recipient.Projection.Kind != repository.SupplyChainNotificationPublicationViewSafeTask ||
				recipient.Projection.Buyer != nil || recipient.Projection.Seller != nil {
				t.Fatalf("recalled source must degrade projection to safe task: %+v", recipient.Projection)
			}
		}
	})
}

func newSupplyChainAutoPublicationFixture(t *testing.T) (*gorm.DB, context.Context, supplyChainPublicationFixture) {
	t.Helper()
	database, ctx, fixture := newSupplyChainPublicationFixtureWithAccounts(t, "9301", "9302")
	ownerIDs := model.JSONStrings{
		strconv.FormatUint(uint64(fixture.bothEmployeeID), 10),
		strconv.FormatUint(uint64(fixture.buyerEmployeeID), 10),
		strconv.FormatUint(uint64(fixture.sellerEmployeeID), 10),
	}
	accounts := []model.ChannelAccount{
		{TenantID: fixture.tenantID, ID: 9301, Name: "auto buyer account", IdentifyCode: "auto-buyer-account-91", Status: 1, DataScope: "{}", OwnerUserIDs: ownerIDs},
		{TenantID: fixture.tenantID, ID: 9302, Name: "auto seller account", IdentifyCode: "auto-seller-account-91", Status: 1, DataScope: "{}", OwnerUserIDs: ownerIDs},
	}
	if err := database.WithContext(ctx).Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	autoGroupID := repository.SupplyChainAutoGroupID(fixture.tenantID)
	if err := database.WithContext(ctx).Model(&model.SupplyChainAccountNotificationGroup{}).
		Where("tenant_id = ? AND group_id = ?", fixture.tenantID, fixture.groupID).
		Update("group_id", autoGroupID).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainAccountBinding{}).
		Where("tenant_id = ?", fixture.tenantID).
		Update("account_group_id", autoGroupID).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainAccountGroupAssignment{}).
		Where("tenant_id = ?", fixture.tenantID).
		Update("group_id", autoGroupID).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
		Update("granted_to_group_id", autoGroupID).Error; err != nil {
		t.Fatal(err)
	}
	fixture.groupID = autoGroupID
	return database, ctx, fixture
}

func supplyChainPublicationPairID(tenantID uint, buyerItemID string, buyerRevision uint, sellerItemID string, sellerRevision uint) string {
	canonical, err := json.Marshal(struct {
		TenantID       uint
		BuyerItemID    string
		BuyerRevision  uint
		SellerItemID   string
		SellerRevision uint
	}{tenantID, buyerItemID, buyerRevision, sellerItemID, sellerRevision})
	if err != nil {
		panic(err)
	}
	hash := sha256.Sum256(canonical)
	return hex.EncodeToString(hash[:])
}

func containsSupplyChainContribution(contributions []model.SupplyChainRecommendationContribution, customerID, role string) bool {
	for _, contribution := range contributions {
		if contribution.CustomerID == customerID && contribution.Role == role {
			return true
		}
	}
	return false
}

func supplyChainPublicationRecipientResult(recipients []repository.SupplyChainNotificationPublicationRecipientResult, employeeUserID uint) repository.SupplyChainNotificationPublicationRecipientResult {
	for _, recipient := range recipients {
		if recipient.Recipient.EmployeeUserID == employeeUserID {
			return recipient
		}
	}
	return repository.SupplyChainNotificationPublicationRecipientResult{}
}

func containsString(value, substring string) bool {
	if substring == "" {
		return false
	}
	for index := 0; index+len(substring) <= len(value); index++ {
		if value[index:index+len(substring)] == substring {
			return true
		}
	}
	return false
}

func assertSupplyChainPublicationRowCounts(t *testing.T, ctx context.Context, database *gorm.DB, tenantID uint, pairs, contributions, notifications, recipients, outboxes int64) {
	t.Helper()
	var pairCount, contributionCount, notificationCount, recipientCount, outboxCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchPair{}).Where("tenant_id = ?", tenantID).Count(&pairCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainRecommendationContribution{}).Where("tenant_id = ?", tenantID).Count(&contributionCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationEvent{}).Where("tenant_id = ?", tenantID).Count(&notificationCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainNotificationRecipient{}).Where("tenant_id = ?", tenantID).Count(&recipientCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainOutboxDelivery{}).Where("tenant_id = ?", tenantID).Count(&outboxCount).Error; err != nil {
		t.Fatal(err)
	}
	if pairCount != pairs || contributionCount != contributions || notificationCount != notifications || recipientCount != recipients || outboxCount != outboxes {
		t.Fatalf("row counts pair=%d contribution=%d notification=%d recipient=%d outbox=%d, want %d/%d/%d/%d/%d",
			pairCount, contributionCount, notificationCount, recipientCount, outboxCount, pairs, contributions, notifications, recipients, outboxes)
	}
}

func TestSupplyChainNotificationPublicationCanonicalizesMergedCustomerAndRejectsDeleted(t *testing.T) {
	t.Run("merged customer publication uses canonical identity", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		primary := model.Customer{TenantID: fixture.tenantID, ID: "publication-merged-primary-91", UnifiedID: "publication:merged:primary:91", Name: "合并主客户", SourceAccountID: fixture.buyerAccountID}
		if err := database.WithContext(ctx).Create(&primary).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Create(&model.Customer{
			TenantID: fixture.tenantID, ID: fixture.buyerCustomerID, UnifiedID: "publication:buyer:merged:91", Name: "合并副客户", SourceAccountID: fixture.buyerAccountID, MergedIntoID: primary.ID,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).Delete(&model.Customer{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Create(&model.Customer{
			TenantID: fixture.tenantID, ID: fixture.sellerCustomerID, UnifiedID: "publication:seller:91", Name: "卖方客户", SourceAccountID: fixture.sellerAccountID,
		}).Error; err != nil {
			t.Fatal(err)
		}
		result, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, fixture.buyerWrite())
		if err != nil {
			t.Fatalf("publish merged customer supply-chain notification: %v", err)
		}
		if !containsSupplyChainContribution(result.Contributions, primary.ID, "buyer") ||
			!containsSupplyChainContribution(result.Contributions, fixture.sellerCustomerID, "seller") {
			t.Fatalf("publication contributions must use canonical customer, got %+v", result.Contributions)
		}
		recipient := supplyChainPublicationRecipientResult(result.Notifications[0].Recipients, fixture.bothEmployeeID)
		if recipient.Projection.Buyer == nil || recipient.Projection.Buyer.CustomerID != primary.ID {
			t.Fatalf("publication projection must use canonical customer, got %+v", recipient.Projection)
		}
	})
	t.Run("deleted customer publication is rejected", func(t *testing.T) {
		database, ctx, fixture := newSupplyChainPublicationFixture(t)
		if err := database.WithContext(ctx).Create(&model.Customer{
			TenantID: fixture.tenantID, ID: fixture.buyerCustomerID, UnifiedID: "publication:buyer:deleted:91", Name: "已删除买方", SourceAccountID: fixture.buyerAccountID,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).Delete(&model.Customer{}).Error; err != nil {
			t.Fatal(err)
		}
		_, err := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database).PublishSupplyChainNotification(ctx, fixture.buyerWrite())
		if !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
			t.Fatalf("deleted customer publication must fail closed, got %v", err)
		}
	})
}
