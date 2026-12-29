package cards

import (
	"context"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

type stubDouyinStats struct{}

func (stubDouyinStats) GetCardStats(context.Context, *dto.DouyinCardStatsRequest) (*dto.DouyinCardStatsResponse, error) {
	return &dto.DouyinCardStatsResponse{CardID: 1, Title: "t"}, nil
}
func (stubDouyinStats) GetOverallStats(context.Context, *dto.DouyinCardOverallStatsRequest) (*dto.DouyinCardOverallStatsResponse, error) {
	return &dto.DouyinCardOverallStatsResponse{TotalCards: 1}, nil
}
func (stubDouyinStats) RecordActivity(context.Context, uint, uint, string, string, string, string) error {
	return nil
}

type stubXhsStats struct{}

func (stubXhsStats) GetCardStats(context.Context, *dto.XiaohongshuCardStatsRequest) (*dto.XiaohongshuCardStatsResponse, error) {
	return &dto.XiaohongshuCardStatsResponse{CardID: 2, Title: "x"}, nil
}
func (stubXhsStats) GetOverallStats(context.Context, *dto.XiaohongshuCardOverallStatsRequest) (*dto.XiaohongshuCardOverallStatsResponse, error) {
	return &dto.XiaohongshuCardOverallStatsResponse{TotalCards: 2}, nil
}
func (stubXhsStats) RecordActivity(context.Context, uint, uint, string, string, string, string) error {
	return nil
}

func TestCardStatsAdapters(t *testing.T) {
	ctx := context.Background()
	d := NewPlatformDouyinCardStatsAdapter(stubDouyinStats{})
	if d.Platform() != PlatformCardStatsDouyin {
		t.Fatalf("platform")
	}
	if _, err := d.GetCardStats(ctx, &dto.PlatformCardStatsRequest{CardID: 1}); err != nil {
		t.Fatalf("douyin get: %v", err)
	}
	if _, err := d.GetOverallStats(ctx, &dto.PlatformCardOverallStatsRequest{}); err != nil {
		t.Fatalf("douyin overall: %v", err)
	}
	if err := d.RecordActivity(ctx, 1, 2, "view", "u", "ip", "ua"); err != nil {
		t.Fatalf("douyin record: %v", err)
	}
	if _, err := d.GetCardStats(ctx, nil); err == nil {
		t.Fatalf("expected nil req error")
	}
	if _, err := d.GetOverallStats(ctx, nil); err == nil {
		t.Fatalf("expected nil req error")
	}

	x := NewPlatformXiaohongshuCardStatsAdapter(stubXhsStats{})
	if x.Platform() != PlatformCardStatsXiaohongshu {
		t.Fatalf("platform")
	}
	if _, err := x.GetCardStats(ctx, &dto.PlatformCardStatsRequest{CardID: 2}); err != nil {
		t.Fatalf("xhs get: %v", err)
	}
	if _, err := x.GetOverallStats(ctx, &dto.PlatformCardOverallStatsRequest{}); err != nil {
		t.Fatalf("xhs overall: %v", err)
	}
	if err := x.RecordActivity(ctx, 1, 2, "view", "u", "ip", "ua"); err != nil {
		t.Fatalf("xhs record: %v", err)
	}
	if _, err := x.GetCardStats(ctx, nil); err == nil {
		t.Fatalf("expected nil req error")
	}
	if _, err := x.GetOverallStats(ctx, nil); err == nil {
		t.Fatalf("expected nil req error")
	}
}

func TestNormalizeDateRange(t *testing.T) {
	start, end := normalizeDateRange("", "")
	if start == "" || end == "" {
		t.Fatalf("expected defaults")
	}
	start2, end2 := normalizeDateRange("2026-01-01", "2026-01-02")
	if start2 != "2026-01-01" || end2 != "2026-01-02" {
		t.Fatalf("unexpected passthrough: %s %s", start2, end2)
	}
}

type stubXianyuStats struct{}

func (stubXianyuStats) GetCardStats(context.Context, uint, string, string) (*dto.XianyuCardStatsResponse, error) {
	return &dto.XianyuCardStatsResponse{CardID: 3, Title: "y"}, nil
}
func (stubXianyuStats) GetOverallStats(context.Context, string, string) (*dto.XianyuCardOverallStatsResponse, error) {
	return &dto.XianyuCardOverallStatsResponse{TotalCards: 3}, nil
}
func (stubXianyuStats) GetCardStatsRaw(context.Context, uint, string, string) (*dto.CardStatsData, error) {
	return &dto.CardStatsData{}, nil
}
func (stubXianyuStats) GetOverallStatsRaw(context.Context, string, string) (*dto.OverallStatsData, error) {
	return &dto.OverallStatsData{}, nil
}
func (stubXianyuStats) RecordView(context.Context, uint, string, string, string) error  { return nil }
func (stubXianyuStats) RecordClick(context.Context, uint, string, string, string) error { return nil }
func (stubXianyuStats) RecordShare(context.Context, uint, string, string, string) error { return nil }

type stubTikTokStats struct{}

func (stubTikTokStats) Create(context.Context, *dto.TikTokCardCreateRequest) (*dto.TikTokCardResponse, error) {
	return nil, nil
}
func (stubTikTokStats) Update(context.Context, *dto.TikTokCardUpdateRequest) (*dto.TikTokCardResponse, error) {
	return nil, nil
}
func (stubTikTokStats) Delete(context.Context, uint) error { return nil }
func (stubTikTokStats) GetByID(context.Context, uint) (*dto.TikTokCardResponse, error) {
	return nil, nil
}
func (stubTikTokStats) GetCardModelByID(context.Context, uint) (*model.Card, error) { return nil, nil }
func (stubTikTokStats) GetList(context.Context, *dto.TikTokCardListRequest) (*dto.TikTokCardListResponse, error) {
	return nil, nil
}
func (stubTikTokStats) GenerateShortLink(context.Context, uint) (*dto.TikTokCardResponse, error) {
	return nil, nil
}
func (stubTikTokStats) StatsOverall(context.Context, ...dto.TikTokCardStatsRequest) (*dto.TikTokCardStatsOverallResponse, error) {
	return &dto.TikTokCardStatsOverallResponse{TotalCards: 1}, nil
}
func (stubTikTokStats) Stats(context.Context, uint, ...dto.TikTokCardStatsRequest) (*dto.TikTokCardStatsDetailResponse, error) {
	return &dto.TikTokCardStatsDetailResponse{CardID: 4, Title: "tt", ViewCount: 5, DailyStats: []dto.TikTokCardDailyStat{{Date: "2026-01-01", ViewCount: 2}}}, nil
}
func (stubTikTokStats) RecordView(context.Context, uint, string, string) error { return nil }

func TestMoreCardStatsAdapters(t *testing.T) {
	ctx := context.Background()
	y := NewPlatformXianyuCardStatsAdapter(stubXianyuStats{})
	if y.Platform() != PlatformCardStatsXianyu {
		t.Fatalf("platform")
	}
	if _, err := y.GetCardStats(ctx, &dto.PlatformCardStatsRequest{CardID: 3}); err != nil {
		t.Fatalf("xianyu get: %v", err)
	}
	if _, err := y.GetOverallStats(ctx, &dto.PlatformCardOverallStatsRequest{}); err != nil {
		t.Fatalf("xianyu overall: %v", err)
	}
	if err := y.RecordActivity(ctx, 1, 2, "view", "u", "ip", "ua"); err != nil {
		t.Fatalf("xianyu view: %v", err)
	}
	if err := y.RecordActivity(ctx, 1, 2, "click", "u", "ip", "ua"); err != nil {
		t.Fatalf("xianyu click: %v", err)
	}
	if err := y.RecordActivity(ctx, 1, 2, "share", "u", "ip", "ua"); err != nil {
		t.Fatalf("xianyu share: %v", err)
	}
	if err := y.RecordActivity(ctx, 1, 2, "other", "u", "ip", "ua"); err != nil {
		t.Fatalf("xianyu other: %v", err)
	}
	if _, err := y.GetCardStats(ctx, nil); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := y.GetOverallStats(ctx, nil); err == nil {
		t.Fatalf("expected error")
	}

	k := &kuaishouCardStatsAdapter{inner: &KuaishouCardStatsService{}}
	if k.Platform() != PlatformCardStatsKuaishou {
		t.Fatalf("platform")
	}
	if _, err := k.GetCardStats(ctx, nil); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := k.GetOverallStats(ctx, nil); err == nil {
		t.Fatalf("expected error")
	}

	tk := &tiktokCardStatsAdapter{inner: stubTikTokStats{}}
	if tk.Platform() != PlatformCardStatsTiktok {
		t.Fatalf("platform")
	}
	if _, err := tk.GetCardStats(ctx, &dto.PlatformCardStatsRequest{CardID: 4}); err != nil {
		t.Fatalf("tiktok get: %v", err)
	}
	if _, err := tk.GetOverallStats(ctx, &dto.PlatformCardOverallStatsRequest{}); err != nil {
		t.Fatalf("tiktok overall: %v", err)
	}
	if _, err := tk.GetCardStats(ctx, nil); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := tk.GetOverallStats(ctx, nil); err == nil {
		t.Fatalf("expected error")
	}
}
