package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CustomerTagAssignmentRepository interface {
	GetByCustomerAndTag(ctx context.Context, customerID, tag string) (*model.CustomerTagAssignment, error)
	ListByCustomerID(ctx context.Context, customerID string) ([]*model.CustomerTagAssignment, error)
	Create(ctx context.Context, assignment *model.CustomerTagAssignment) error
	DeleteByCustomerAndTag(ctx context.Context, customerID, tag string) error
	Upsert(ctx context.Context, assignment *model.CustomerTagAssignment) error
	ListCustomerIDsByTag(ctx context.Context, tag string, limit int) ([]string, int64, error)
}

type customerTagAssignmentRepository struct {
	db *gorm.DB
}

func NewCustomerTagAssignmentRepository() CustomerTagAssignmentRepository {
	return &customerTagAssignmentRepository{}
}

func NewCustomerTagAssignmentRepositoryWithDB(database *gorm.DB) CustomerTagAssignmentRepository {
	return &customerTagAssignmentRepository{db: database}
}

func assignmentDB() (*gorm.DB, error) {
	database := _db.GetDB()
	if database == nil {
		return nil, gorm.ErrInvalidDB
	}
	return database, nil
}

func (r *customerTagAssignmentRepository) database(ctx context.Context) (*gorm.DB, error) {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return nil, gorm.ErrInvalidData
	}
	if tx, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx), nil
	}
	if r.db != nil {
		return r.db.WithContext(ctx), nil
	}
	database, err := assignmentDB()
	if err != nil {
		return nil, err
	}
	return database.WithContext(ctx), nil
}

func (r *customerTagAssignmentRepository) GetByCustomerAndTag(ctx context.Context, customerID, tag string) (*model.CustomerTagAssignment, error) {
	database, err := r.database(ctx)
	if err != nil {
		return nil, err
	}
	var assignment model.CustomerTagAssignment
	if err := database.First(&assignment, "tenant_id = ? AND customer_id = ? AND lower(tag) = lower(?)", tenant.WriteTenantID(ctx), customerID, strings.TrimSpace(tag)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &assignment, nil
}

func (r *customerTagAssignmentRepository) ListByCustomerID(ctx context.Context, customerID string) ([]*model.CustomerTagAssignment, error) {
	database, err := r.database(ctx)
	if err != nil {
		return nil, err
	}
	var assignments []*model.CustomerTagAssignment
	if err := database.
		Where("tenant_id = ? AND customer_id = ?", tenant.WriteTenantID(ctx), customerID).
		Order("created_at, id").
		Find(&assignments).Error; err != nil {
		return nil, err
	}
	return assignments, nil
}

func (r *customerTagAssignmentRepository) Create(ctx context.Context, assignment *model.CustomerTagAssignment) error {
	database, err := r.database(ctx)
	if err != nil {
		return err
	}
	if err := prepareCRMTagAssignment(ctx, assignment); err != nil {
		return err
	}
	return database.Create(assignment).Error
}

func (r *customerTagAssignmentRepository) DeleteByCustomerAndTag(ctx context.Context, customerID, tag string) error {
	database, err := r.database(ctx)
	if err != nil {
		return err
	}
	return database.Delete(&model.CustomerTagAssignment{}, "tenant_id = ? AND customer_id = ? AND lower(tag) = lower(?)", tenant.WriteTenantID(ctx), customerID, strings.TrimSpace(tag)).Error
}

func (r *customerTagAssignmentRepository) Upsert(ctx context.Context, assignment *model.CustomerTagAssignment) error {
	database, err := r.database(ctx)
	if err != nil {
		return err
	}
	if err := prepareCRMTagAssignment(ctx, assignment); err != nil {
		return err
	}
	return database.Transaction(func(tx *gorm.DB) error {
		if assignment.Source == "import" {
			return upsertImportedCRMTag(ctx, tx, assignment)
		}
		return upsertCRMTagAssignment(tx, assignment)
	})
}

func prepareCRMTagAssignment(ctx context.Context, assignment *model.CustomerTagAssignment) error {
	tid := tenant.WriteTenantID(ctx)
	if assignment == nil || assignment.CustomerID == "" || (assignment.TenantID != 0 && assignment.TenantID != tid) {
		return gorm.ErrInvalidData
	}
	assignment.TenantID = tid
	assignment.Tag = strings.TrimSpace(assignment.Tag)
	if assignment.Tag == "" {
		return gorm.ErrInvalidData
	}
	assignment.Sources = CRMTagSources(assignment)
	return nil
}

func upsertCRMTagAssignment(tx *gorm.DB, assignment *model.CustomerTagAssignment) error {
	lookup := func() *gorm.DB {
		return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND customer_id = ? AND lower(tag) = lower(?)", assignment.TenantID, assignment.CustomerID, assignment.Tag)
	}
	var current model.CustomerTagAssignment
	if err := lookup().First(&current).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		created := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "customer_id"}, {Name: "tag"}}, DoNothing: true}).Create(assignment)
		if created.Error != nil || created.RowsAffected > 0 {
			return created.Error
		}
		if err := lookup().First(&current).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	MergeCRMTagAssignment(&current, assignment)
	return saveCRMTagAssignment(tx, &current)
}

func (r *customerTagAssignmentRepository) ListCustomerIDsByTag(ctx context.Context, tag string, limit int) ([]string, int64, error) {
	database, err := r.database(ctx)
	if err != nil {
		return nil, 0, err
	}
	if limit < 1 {
		limit = 100
	}
	var total int64
	match := func() *gorm.DB {
		return database.Model(&model.CustomerTagAssignment{}).Where("tenant_id = ? AND lower(tag) = lower(?)", tenant.WriteTenantID(ctx), strings.TrimSpace(tag))
	}
	if err := match().Distinct("customer_id").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var ids []string
	if err := match().Group("customer_id").
		Order("MAX(created_at) DESC, MAX(id) DESC").
		Limit(limit).
		Pluck("customer_id", &ids).Error; err != nil {
		return nil, 0, err
	}
	return ids, total, nil
}
