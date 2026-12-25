package repository

import (
	"context"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

func cardRecordQuery(db *gorm.DB, platform string) *gorm.DB {
	return db.Model(&model.Card{}).Where("platform = ?", platform)
}

func cardActivityRecordQuery(db *gorm.DB, platform string) *gorm.DB {
	return db.Model(&model.CardActivity{}).Where("platform = ?", platform)
}

func findCardRecord(ctx context.Context, db *gorm.DB, platform string, id uint) (*model.Card, error) {
	var card model.Card
	if err := cardRecordQuery(db.WithContext(ctx), platform).Where("id = ?", id).First(&card).Error; err != nil {
		return nil, err
	}
	return &card, nil
}
