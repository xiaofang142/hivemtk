package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

func ownershipFromSOV(t *testing.T, entries []SOVEntry) map[string]bool {
	t.Helper()
	encoded, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(encoded, &rows); err != nil {
		t.Fatal(err)
	}
	ownership := make(map[string]bool, len(rows))
	for _, row := range rows {
		own, ok := row["is_own"].(bool)
		if !ok {
			t.Fatalf("每条 SOV 必须返回明确的 is_own，实际 %s", encoded)
		}
		ownership[row["brand"].(string)] = own
	}
	return ownership
}

func TestShareOfVoice_ConfiguredBrandOwnership(t *testing.T) {
	svc := &GeoDecisionAnalyticsService{
		configRepo: &stubConfigRepo{cfg: &model.GeoConfig{BrandName: " Acme ", Competitors: "HiveMTK、Acme Pro、Acme、HiveMTK"}},
		probeRepo: &stubProbeRepo{runs: []*model.GeoProbeRun{
			probeRun("Acme HiveMTK Acme Pro", "comparison", "positive"),
		}},
	}
	entries, err := svc.GetShareOfVoice(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	ownership := ownershipFromSOV(t, entries)
	if len(entries) != 3 || !ownership["Acme"] || ownership["HiveMTK"] || ownership["Acme Pro"] {
		t.Fatalf("只有配置的精确品牌应归自有，实际 %+v ownership=%v", entries, ownership)
	}
	for _, entry := range entries {
		if entry.Mentions != 1 || entry.TotalMention != 3 {
			t.Fatalf("重复配置不得重复累计提及，实际 %+v", entry)
		}
	}
}

func TestShareOfVoice_CaseVariantsCountOnce(t *testing.T) {
	tests := []struct {
		name        string
		competitors string
		ownSOV      float64
		brandCount  int
	}{
		{name: "自有品牌大小写重复", competitors: "acme、ACME", ownSOV: 100, brandCount: 1},
		{name: "竞品大小写重复", competitors: "Other、other、 OTHER 、acme", ownSOV: 50, brandCount: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			probes := &windowedOwnershipProbes{stubProbeRepo: stubProbeRepo{runs: []*model.GeoProbeRun{probeRun("ACME other", "comparison", "positive")}}}
			svc := &GeoDecisionAnalyticsService{
				configRepo: &stubConfigRepo{cfg: &model.GeoConfig{BrandName: " Acme ", Competitors: test.competitors}},
				probeRepo:  probes,
			}
			now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
			reads := []struct {
				name string
				read func() ([]SOVEntry, error)
			}{
				{"recent", func() ([]SOVEntry, error) { return svc.GetShareOfVoice(context.Background(), "") }},
				{"window", func() ([]SOVEntry, error) {
					return svc.GetShareOfVoiceBetween(context.Background(), "", now.AddDate(0, 0, -30), now)
				}},
			}
			for _, read := range reads {
				t.Run(read.name, func(t *testing.T) {
					entries, err := read.read()
					if err != nil {
						t.Fatal(err)
					}
					if len(entries) != test.brandCount {
						t.Fatalf("同一匹配名称只能累计一次，实际 %+v", entries)
					}
					for _, entry := range entries {
						if entry.Mentions != 1 || entry.TotalMention != int64(test.brandCount) {
							t.Fatalf("大小写变体不得增加提及数或分母，实际 %+v", entry)
						}
						if entry.IsOwn && (entry.Brand != "Acme" || entry.SOV != test.ownSOV) {
							t.Fatalf("自有品牌保留配置显示名与正确占比，实际 %+v", entry)
						}
						if !entry.IsOwn && entry.Brand != "Other" {
							t.Fatalf("竞品保留首次配置的显示名，实际 %+v", entry)
						}
					}
					if !ownershipFromSOV(t, entries)["Acme"] {
						t.Fatalf("归一去重后自有品牌仍须明确归属，实际 %+v", entries)
					}
				})
			}
		})
	}
}

func TestShareOfVoice_UnconfiguredBrandNeverGuessesVendor(t *testing.T) {
	for _, cfg := range []*model.GeoConfig{nil, {}, {BrandName: " ", Competitors: "HiveMTK"}} {
		svc := &GeoDecisionAnalyticsService{
			configRepo: &stubConfigRepo{cfg: cfg},
			probeRepo:  &stubProbeRepo{runs: []*model.GeoProbeRun{probeRun("HiveMTK", "HiveMTK", "positive")}},
		}
		entries, err := svc.GetShareOfVoice(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if cfg == nil || cfg.Competitors == "" {
			if len(entries) != 0 {
				t.Fatalf("未配置品牌不得凭空统计厂商品牌，实际 %+v", entries)
			}
			continue
		}
		if ownershipFromSOV(t, entries)["HiveMTK"] {
			t.Fatalf("未配置自有品牌时显式竞品不得变成自有，实际 %+v", entries)
		}
	}
}

func TestShareOfVoice_ConfiguredOwnBrandWithZeroMentions(t *testing.T) {
	svc := &GeoDecisionAnalyticsService{
		configRepo: &stubConfigRepo{cfg: &model.GeoConfig{BrandName: "Acme", Competitors: "Other"}},
		probeRepo:  &stubProbeRepo{runs: []*model.GeoProbeRun{probeRun("Other", "Other", "neutral")}},
	}
	entries, err := svc.GetShareOfVoice(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !ownershipFromSOV(t, entries)["Acme"] {
		t.Fatalf("已配置但零提及仍必须保留自有归属，实际 %+v", entries)
	}
	for _, entry := range entries {
		if entry.Brand == "Acme" && (entry.Mentions != 0 || entry.SOV != 0) {
			t.Fatalf("自有品牌零提及必须如实为零，实际 %+v", entry)
		}
	}
}

func TestShareOfVoice_ConfigReadFailurePropagates(t *testing.T) {
	configFailure := errors.New("config unavailable")
	svc := &GeoDecisionAnalyticsService{configRepo: &stubConfigRepo{err: configFailure}}
	if _, err := svc.GetShareOfVoice(context.Background(), ""); !errors.Is(err, configFailure) {
		t.Fatalf("配置读取失败必须上抛，实际 %v", err)
	}
}

func TestShareOfVoice_MissingConfigRowIsUnconfigured(t *testing.T) {
	svc := &GeoDecisionAnalyticsService{configRepo: &stubConfigRepo{err: gorm.ErrRecordNotFound}}
	entries, err := svc.GetShareOfVoice(context.Background(), "")
	if err != nil || len(entries) != 0 {
		t.Fatalf("尚未创建租户品牌配置应为空归属列表，实际 rows=%v err=%v", entries, err)
	}
}

type tenantBrandConfig struct {
	stubConfigRepo
	tenantIDs []uint
}

func (r *tenantBrandConfig) Get(ctx context.Context) (*model.GeoConfig, error) {
	tenantID, _ := tenant.FromContext(ctx)
	r.tenantIDs = append(r.tenantIDs, tenantID)
	if tenantID == 7 {
		return &model.GeoConfig{BrandName: "Acme", Competitors: "Other"}, nil
	}
	return &model.GeoConfig{BrandName: "Other", Competitors: "Acme"}, nil
}

type windowedOwnershipProbes struct {
	stubProbeRepo
	windows [][2]time.Time
}

func (r *windowedOwnershipProbes) ListBetween(_ context.Context, since, until time.Time) ([]*model.GeoProbeRun, error) {
	r.windows = append(r.windows, [2]time.Time{since, until})
	return []*model.GeoProbeRun{probeRun("Acme Other", "comparison", "neutral")}, nil
}

func TestShareOfVoice_TrendWindowsUseTenantBrandOwnership(t *testing.T) {
	config := &tenantBrandConfig{}
	probes := &windowedOwnershipProbes{}
	svc := &GeoDecisionAnalyticsService{configRepo: config, probeRepo: probes}
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	windows := [][2]time.Time{{now.AddDate(0, 0, -30), now}, {now.AddDate(0, 0, -60), now.AddDate(0, 0, -30)}}
	for _, tenantID := range []uint{7, 8} {
		for _, window := range windows {
			entries, err := svc.GetShareOfVoiceBetween(tenant.WithTenantID(context.Background(), tenantID), "", window[0], window[1])
			if err != nil {
				t.Fatal(err)
			}
			ownership := ownershipFromSOV(t, entries)
			if ownership["Acme"] != (tenantID == 7) || ownership["Other"] != (tenantID == 8) {
				t.Fatalf("窗口归属必须来自当前租户配置，tenant=%d 实际 %v", tenantID, ownership)
			}
		}
	}
	for index, window := range probes.windows {
		if window != windows[index%2] || config.tenantIDs[index] != []uint{7, 7, 8, 8}[index] {
			t.Fatalf("窗口或租户上下文失真，windows=%v tenants=%v", probes.windows, config.tenantIDs)
		}
	}
}
