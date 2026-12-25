package cards

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func TestKuaishouCardStatsUseSameShanghaiBusinessDay(t *testing.T) {
	database := setupKuaishouCardStatsTestDB(t)
	cardID := seedKuaishouCard(t, database, "midnight")
	start := time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	for _, instant := range []time.Time{start.Add(-time.Microsecond), start, end.Add(-time.Microsecond), end} {
		view := model.KuaishouCardActivity{Platform: model.CardPlatformKuaishou, CardID: cardID, ActivityType: "view", CreatedAt: instant}
		if err := database.Create(&view).Error; err != nil {
			t.Fatal(err)
		}
	}
	stats := NewKuaishouCardStatsService(repository.NewKuaishouCardStatsRepository(database))
	ctx := context.Background()
	const day = "2026-12-01"
	card, err := stats.GetCardStats(ctx, &dto.KuaishouCardStatsRequest{CardID: cardID, StartDate: day, EndDate: day})
	if err != nil {
		t.Fatal(err)
	}
	overall, err := stats.GetOverallStats(ctx, &dto.KuaishouCardOverallStatsRequest{StartDate: day, EndDate: day})
	if err != nil {
		t.Fatal(err)
	}
	want := dto.DailyStat{Date: day, View: 2}
	if card.TotalViews != 2 || len(card.DailyStats) != 1 || card.DailyStats[0] != want {
		t.Errorf("card views=%d daily=%v", card.TotalViews, card.DailyStats)
	}
	if overall.TotalViews != 2 || len(overall.DailyStats) != 1 || overall.DailyStats[0] != want {
		t.Errorf("overall views=%d daily=%v", overall.TotalViews, overall.DailyStats)
	}
}
