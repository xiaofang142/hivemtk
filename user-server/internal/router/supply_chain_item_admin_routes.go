package router

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSupplyChainItemAdminRoutes(auth *gin.RouterGroup, database *gorm.DB) {
	itemAdminService := service.NewSupplyChainItemAdminService(
		repository.NewSupplyChainItemRepositoryWithDB(database),
		&supplyChainManualItemAuthorizer{
			permission: service.NewCustomerPermissionService(),
			database:   database,
		},
		repository.NewSupplyChainMatchTaskStateRepositoryWithDB(database),
	)
	itemAdminController := controller.NewSupplyChainItemAdminController(itemAdminService)
	group := auth.Group("/supply-chain/items")
	group.POST("/manual", itemAdminController.CreateManual)
	group.POST("/:item_id/revisions", itemAdminController.AppendRevision)
	group.POST("/:item_id/status", itemAdminController.TransitionStatus)
}

type supplyChainManualItemAuthorizer struct {
	permission *service.CustomerPermissionService
	database   *gorm.DB
}

func (authorizer *supplyChainManualItemAuthorizer) AuthorizeSupplyChainManualItem(ctx context.Context, authorization service.SupplyChainManualItemAuthorization) (bool, error) {
	if authorizer == nil || authorizer.permission == nil || authorizer.database == nil || ctx == nil ||
		tenant.IsSystemScope(ctx) || authorization.TenantID == 0 || authorization.ActorUserID == 0 {
		return false, nil
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != authorization.TenantID {
		return false, nil
	}
	customerID := strings.TrimSpace(authorization.CustomerID)
	sourceAccountID := strings.TrimSpace(authorization.SourceAccountID)
	if itemID := strings.TrimSpace(authorization.ItemID); itemID != "" {
		var item model.SupplyChainItem
		err := authorizer.database.WithContext(ctx).
			Select("id", "tenant_id", "customer_id", "source_account_id").
			Where("tenant_id = ? AND id = ?", authorization.TenantID, itemID).
			First(&item).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if item.TenantID != authorization.TenantID {
			return false, nil
		}
		customerID = strings.TrimSpace(item.CustomerID)
		sourceAccountID = strings.TrimSpace(item.SourceAccountID)
	}
	if customerID == "" || sourceAccountID == "" {
		return false, nil
	}
	scope, err := authorizer.permission.ResolveSupplyChainObjectScope(ctx, authorization.ActorUserID)
	if err != nil {
		return false, err
	}
	if scope.UserID != authorization.ActorUserID ||
		(!scope.AllAccounts && !scope.RestrictedAccounts && len(scope.AccountRules) == 0) {
		return false, nil
	}
	if !supplyChainCustomerScopeAllowsAccount(scope, sourceAccountID) {
		return false, nil
	}
	customer, err := authorizer.permission.GetByIDScoped(ctx, scope, customerID)
	if err != nil {
		if errors.Is(err, service.ErrCRMCustomerForbidden) || errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if customer == nil || customer.TenantID != authorization.TenantID || customer.ID != customerID ||
		customer.MergedIntoID != "" || customer.DeletedAt.Valid {
		return false, nil
	}
	ownerUserID := uint(0)
	if customer.OwnerUserID != nil {
		ownerUserID = *customer.OwnerUserID
	}
	return authorizer.permission.AllowsWrite(scope, sourceAccountID, customer.Industry, ownerUserID), nil
}
