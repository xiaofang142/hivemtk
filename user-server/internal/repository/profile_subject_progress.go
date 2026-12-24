package repository

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ProfileSubjectProgressRepository struct {
	database *gorm.DB
}

func NewProfileSubjectProgressRepository() *ProfileSubjectProgressRepository {
	return NewProfileSubjectProgressRepositoryWithDB(nil)
}

func NewProfileSubjectProgressRepositoryWithDB(database *gorm.DB) *ProfileSubjectProgressRepository {
	if database == nil {
		database = dbutil.GetDB()
	}
	return &ProfileSubjectProgressRepository{database: database}
}

func (r *ProfileSubjectProgressRepository) db() *gorm.DB {
	if r != nil && r.database != nil {
		return r.database
	}
	return nil
}

func lockProfileSubjectProgress(tx *gorm.DB, tenantID uint, batch *model.ProfileBatch, now time.Time) (*model.ProfileSubjectProgress, error) {
	if tenantID == 0 || batch == nil || batch.SubjectKey == "" {
		return nil, ErrCustomerProfileTaskStoreUnavailable
	}
	var progress model.ProfileSubjectProgress
	err := tx.Where("tenant_id = ? AND stream_key = ?", tenantID, batch.SubjectKey).First(&progress).Error
	if err == gorm.ErrRecordNotFound {
		progress = model.ProfileSubjectProgress{
			TenantID: tenantID, StreamKey: batch.SubjectKey, GroupCode: batch.GroupCode,
			AccountRef: batch.AccountRef, IsGroup: batch.IsGroup, GroupID: batch.GroupID,
			ConversationID: batch.ConversationID, SenderID: batch.SenderID,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "stream_key"}},
			DoNothing: true,
		}).Create(&progress).Error; err != nil {
			return nil, err
		}
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND stream_key = ?", tenantID, batch.SubjectKey).
		First(&progress).Error; err != nil {
		return nil, err
	}
	return &progress, nil
}

func settleProfileSubjectProgress(tx *gorm.DB, tenantID uint, batch *model.ProfileBatch, maxHubID uint, now time.Time) error {
	progress, err := lockProfileSubjectProgress(tx, tenantID, batch, now)
	if err != nil {
		return err
	}
	if maxHubID <= progress.LastSettledHubID {
		return nil
	}
	return tx.Model(&model.ProfileSubjectProgress{}).
		Where("tenant_id = ? AND id = ?", tenantID, progress.ID).
		Updates(map[string]any{
			"last_settled_hub_id": maxHubID,
			"last_settled_at":     now,
			"updated_at":          now,
		}).Error
}

func (r *ProfileSubjectProgressRepository) Get(ctx context.Context, streamKey string) (*model.ProfileSubjectProgress, error) {
	database := r.db()
	if database == nil {
		return nil, ErrCustomerProfileTaskStoreUnavailable
	}
	tenantID, err := customerProfileTaskTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var progress model.ProfileSubjectProgress
	err = database.WithContext(ctx).Where("tenant_id = ? AND stream_key = ?", tenantID, streamKey).First(&progress).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &progress, nil
}
