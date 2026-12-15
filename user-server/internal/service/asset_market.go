package service

import (
	"context"
	"fmt"

	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/repository"
)

type AssetMarketService struct {
	platformClient repository.PlatformAPIClient
}

func NewAssetMarketService(pc repository.PlatformAPIClient) *AssetMarketService {
	return &AssetMarketService{platformClient: pc}
}

func (s *AssetMarketService) ListMarketAssets(ctx context.Context, assetType, industry string, page, size int) ([]map[string]any, int64, error) {
	list, total, err := s.platformClient.ListAssets(ctx, assetType, industry, page, size)
	if err != nil {
		return nil, 0, bizerr.Wrap(bizerr.CodePlatformUnavail, "获取市场列表失败", err)
	}
	return list, total, nil
}

func (s *AssetMarketService) GetMarketAssetDetail(ctx context.Context, assetID string) (map[string]any, error) {
	detail, err := s.platformClient.GetAssetDetail(ctx, assetID)
	if err != nil {
		return nil, bizerr.Wrap(bizerr.CodePlatformUnavail, "获取资产详情失败", err)
	}
	return detail, nil
}

// ResolveNumericAssetID 把平台列表下发的数字 id 反查成真实 asset_id。
// 平台 detail 只认 ast-* 字符串，数字 id 只在平台列表里出现（列表项的序号
// 字段）；分页遍历平台列表找 id 匹配的项取其 asset_id。查不到或平台异常
// 都返回空串，由调用方保持原值继续走 not found 兜底。
func (s *AssetMarketService) ResolveNumericAssetID(ctx context.Context, numericID string) string {
	const lookupPageSize = 100
	const maxLookupPages = 10
	for page := 1; page <= maxLookupPages; page++ {
		list, _, err := s.platformClient.ListAssets(ctx, "", "", page, lookupPageSize)
		if err != nil || len(list) == 0 {
			return ""
		}
		for _, item := range list {
			if fmt.Sprint(item["id"]) == numericID || fmt.Sprint(item["asset_id"]) == numericID {
				if assetID, _ := item["asset_id"].(string); assetID != "" {
					return assetID
				}
			}
		}
	}
	return ""
}

func (s *AssetMarketService) GetCredits(ctx context.Context) (map[string]any, error) {
	view, err := s.platformClient.GetCredits(ctx)
	if err != nil {
		return nil, bizerr.Wrap(bizerr.CodePlatformUnavail, "获取积分余额失败", err)
	}
	if view == nil {
		view = map[string]any{}
	}
	return view, nil
}

func (s *AssetMarketService) MyPurchases(ctx context.Context) ([]map[string]any, error) {
	list, err := s.platformClient.MyPurchases(ctx)
	if err != nil {
		return nil, bizerr.Wrap(bizerr.CodePlatformUnavail, "获取购买记录失败", err)
	}
	if list == nil {
		list = []map[string]any{}
	}
	return list, nil
}
