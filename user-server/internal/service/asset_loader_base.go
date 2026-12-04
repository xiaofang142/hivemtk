package service

import (
	"context"
	"encoding/json"
	"log/slog"

	"hivemtk-user/internal/repository"
)

var assetLoaderRepo *repository.AssetLoaderRepository

func BindAssetLoaderRepository(repo *repository.AssetLoaderRepository) {
	assetLoaderRepo = repo
}

func LoadAssetFromDB(ctx context.Context, assetType, assetID string) ([]byte, bool) {
	if assetLoaderRepo == nil {
		return nil, false
	}
	return assetLoaderRepo.LoadAssetData(ctx, assetType, assetID)
}

func ListAssetsFromDB(ctx context.Context, assetType string) ([]struct {
	AssetID string
	Name    string
	Data    json.RawMessage
}, error) {
	if assetLoaderRepo == nil {
		return nil, nil
	}
	rows, err := assetLoaderRepo.ListActiveAssetsByType(ctx, assetType)
	out := make([]struct {
		AssetID string
		Name    string
		Data    json.RawMessage
	}, len(rows))
	for i, r := range rows {
		out[i] = struct {
			AssetID string
			Name    string
			Data    json.RawMessage
		}{AssetID: r.AssetID, Name: r.Name, Data: r.Data}
	}
	if err != nil {
		slog.Warn("ListAssetsFromDB error", "asset_type", assetType, "error", err.Error())
	}
	return out, err
}
