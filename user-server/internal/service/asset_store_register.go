package service

import (
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
)

func init() {
	db.RegisterExtraModels(
		&model.AssetListing{},
		&model.AssetVersion{},
		&model.AssetReport{},
		&model.AssetRating{},
		&model.ExtensionUsageMonthly{},
	)
}
