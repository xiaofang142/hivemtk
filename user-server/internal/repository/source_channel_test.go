package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func sourceChannelStatsTotal(t *testing.T, stats map[string]any, channel string) int64 {
	t.Helper()
	rows, ok := stats["by_channel"].([]map[string]any)
	if !ok {
		t.Fatalf("by_channel has unexpected type %T", stats["by_channel"])
	}
	for _, row := range rows {
		if row["source_channel"] == channel {
			total, ok := row["total"].(int64)
			if !ok {
				t.Fatalf("by_channel total has unexpected type %T", row["total"])
			}
			return total
		}
	}
	return 0
}

func TestClueSourceChannelFilterAndStatsGroupedByCanonicalGroup(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Clue{})
	repo := NewClueRepositoryWithDB(database)
	ctx := context.Background()
	seeds := []struct {
		id      string
		channel string
	}{
		{id: "r-xhs", channel: "xhs"},
		{id: "r-douyin", channel: "douyin"},
		{id: "r-qq", channel: "qq"},
		{id: "r-wechat", channel: "wechat"},
		{id: "r-wecom", channel: "wecom"},
		{id: "r-custom", channel: "custom"},
		{id: "r-empty", channel: ""},
	}
	for _, seed := range seeds {
		row := &model.Clue{ID: seed.id, TenantID: 1, SourceID: seed.id, Name: seed.id, SourceChannel: seed.channel}
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("seed clue %s: %v", seed.id, err)
		}
		if seed.channel == "xhs" {
			if err := database.Exec("UPDATE clues SET source_channel = ? WHERE id = ?", seed.channel, seed.id).Error; err != nil {
				t.Fatalf("seed legacy raw source channel: %v", err)
			}
		}
	}
	cases := []struct {
		filter string
		want   int
	}{
		{filter: "sagex", want: 3},
		{filter: "xhs", want: 3},
		{filter: "xiaohongshu", want: 3},
		{filter: "douyin", want: 3},
		{filter: "wechat_official", want: 1},
		{filter: "weixin", want: 1},
		{filter: "wechat", want: 1},
		{filter: "wecom_cs", want: 1},
		{filter: "wecomcs", want: 0},
		{filter: "custom", want: 1},
	}
	for _, tc := range cases {
		list, total, err := repo.ListWithQuery(ctx, ClueQuery{SourceChannel: tc.filter}, 1, 20)
		if err != nil {
			t.Fatalf("ListWithQuery(%q): %v", tc.filter, err)
		}
		if total != int64(tc.want) || len(list) != tc.want {
			t.Fatalf("ListWithQuery(%q) total=%d len=%d want %d", tc.filter, total, len(list), tc.want)
		}
	}
	stats, err := repo.GetLeadMiningStats(ctx)
	if err != nil {
		t.Fatalf("GetLeadMiningStats: %v", err)
	}
	for channel, want := range map[string]int64{
		"sagex": 3, "wechat_official": 1, "wecom": 1, "custom": 1, "unknown": 1,
	} {
		if got := sourceChannelStatsTotal(t, stats, channel); got != want {
			t.Fatalf("by_channel[%s]=%d want %d (stats=%v)", channel, got, want, stats["by_channel"])
		}
	}
	if got := sourceChannelStatsTotal(t, stats, "xhs"); got != 0 {
		t.Fatalf("raw alias bucket must be merged into canonical group, got %d", got)
	}
}
