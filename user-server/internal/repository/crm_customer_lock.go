package repository

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm/clause"
)

func LockCRMCustomer(ctx context.Context, id string) (*model.Customer, error) {
	var customer model.Customer
	err := dbFromCtx(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ?", tenant.WriteTenantID(ctx), id).First(&customer).Error
	if err != nil {
		return nil, err
	}
	return &customer, nil
}
