package service

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestOfficeHoursEditingRejectsUnreadableConfig(t *testing.T) {
	storageFailure := errors.New("unavailable")
	if _, err := officeHoursForEditing("", storageFailure); !errors.Is(err, storageFailure) {
		t.Fatalf("expected storage failure, got %v", err)
	}
	for _, raw := range []string{
		`{`, `null`, `{}`, `{"enabled":false}`, `{"enabled":true,"daily_ranges":[["09:00"]],"away_message":"later"}`,
		`{"enabled":false,"daily_ranges":[["09:00","24:30"]],"away_message":"later"}`,
		`{"enabled":true,"away_message":"later"}`,
		`{"enabled":true,"daily_ranges":[["09:00","18:00","19:00"]],"away_message":"later"}`,
	} {
		if _, err := officeHoursForEditing(raw, nil); err == nil {
			t.Errorf("accepted malformed office hours %s", raw)
		}
	}
}

func TestOfficeHoursEditingPreservesLegacyNilRanges(t *testing.T) {
	stored, err := json.Marshal(OfficeHoursConfig{Enabled: true, AwayMessage: "later"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := officeHoursForEditing(string(stored), nil)
	if err != nil || !cfg.Enabled || cfg.AwayMessage != "later" || !reflect.DeepEqual(cfg.DailyRanges, DefaultOfficeHoursConfig().DailyRanges) {
		t.Fatalf("lost legacy settings: %+v, %v", cfg, err)
	}
}

func TestOfficeHoursWriteRequiresUsablePeriodsAndMessage(t *testing.T) {
	for _, raw := range []string{
		`{}`, `{"enabled":true,"daily_ranges":null,"away_message":"later"}`,
		`{"enabled":true,"daily_ranges":[],"away_message":"later"}`,
		`{"daily_ranges":[["09:00","18:00"]],"away_message":"later"}`,
		`{"enabled":true,"daily_ranges":[["09:00","18:00"]],"away_message":" "}`,
		`{"enabled":true,"daily_ranges":[["09:00","18:00","19:00"]],"away_message":"later"}`,
		`{"enabled":true,"daily_ranges":[["18:00","09:00"]],"away_message":"later"}`,
		`{"enabled":true,"daily_ranges":[["09:00","25:00"]],"away_message":"later"}`,
	} {
		var cfg OfficeHoursConfig
		if err := json.Unmarshal([]byte(raw), &cfg); err == nil {
			t.Errorf("accepted invalid update %s", raw)
		}
	}
	var cfg OfficeHoursConfig
	err := json.Unmarshal([]byte(`{"enabled":false,"daily_ranges":[["08:15","17:45"]],"away_message":"later"}`), &cfg)
	if err != nil || cfg.Enabled || cfg.AwayMessage != "later" || !reflect.DeepEqual(cfg.DailyRanges, [][2]string{{"08:15", "17:45"}}) {
		t.Fatalf("invalid update round trip: %+v, %v", cfg, err)
	}
}

func TestOfficeHoursEditingReturnsEffectiveConfig(t *testing.T) {
	for _, raw := range []string{"", `{"enabled":false,"daily_ranges":[],"away_message":"   "}`} {
		cfg, err := officeHoursForEditing(raw, nil)
		if err != nil || !reflect.DeepEqual(cfg, DefaultOfficeHoursConfig()) {
			t.Errorf("unexpected default: %+v, %v", cfg, err)
		}
	}
	cfg, err := officeHoursForEditing(`{"enabled":true,"daily_ranges":[["08:15","17:45"]],"away_message":"later"}`, nil)
	if err != nil || !cfg.Enabled || cfg.AwayMessage != "later" || !reflect.DeepEqual(cfg.DailyRanges, [][2]string{{"08:15", "17:45"}}) {
		t.Fatalf("unexpected stored hours: %+v, %v", cfg, err)
	}
}

func TestReportDeliveryUsesBusinessDatesAndManualOverride(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 5, 0, 0, time.UTC)
	earlierToday := now.Add(-5 * time.Minute)
	sameBusinessDay := now.Add(-7 * time.Hour)
	yesterday := now.Add(-9 * time.Hour)
	sixDaysAgo := now.AddDate(0, 0, -6)
	sevenDaysAgo := now.AddDate(0, 0, -7).Add(15 * time.Minute)
	future := now.AddDate(0, 0, 1)
	for _, test := range []struct {
		schedule string
		lastSent *time.Time
		due      bool
	}{
		{"daily", nil, true}, {"daily", &earlierToday, false}, {"daily", &sameBusinessDay, false},
		{"daily", &yesterday, true}, {"daily", &future, false}, {"weekly", nil, true},
		{"weekly", &sixDaysAgo, false}, {"weekly", &sevenDaysAgo, true}, {"weekly", &future, false},
	} {
		sub := model.ReportSubscription{Enabled: true, Schedule: test.schedule, LastSent: test.lastSent}
		if got := reportDeliveryDue(sub, now, false); got != test.due {
			t.Errorf("%s last sent %v: due = %v, want %v", test.schedule, test.lastSent, got, test.due)
		}
		if !reportDeliveryDue(sub, now, true) {
			t.Errorf("manual delivery skipped for %s", test.schedule)
		}
		sub.Enabled = false
		if reportDeliveryDue(sub, now, true) || reportDeliveryDue(sub, now, false) {
			t.Error("disabled subscription selected")
		}
	}
}
