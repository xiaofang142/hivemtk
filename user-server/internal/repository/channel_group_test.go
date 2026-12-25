package repository

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/testutil"
)

func seedChannelGroupsForRepositoryTest(t *testing.T, database *gorm.DB) {
	t.Helper()
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 2},
		{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "disabled_group", Name: "Disabled", Enabled: false, SortOrder: 3},
	}
	for i := range groups {
		if err := database.WithContext(context.Background()).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed channel group %d: %v", i, err)
		}
	}
	if err := database.WithContext(context.Background()).Model(&model.ChannelGroup{}).
		Where("code = ?", "disabled_group").Update("enabled", false).Error; err != nil {
		t.Fatalf("disable channel group: %v", err)
	}
}

func TestChannelGroupRepositoryListsEnabledOrderedGroups(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{})
	seedChannelGroupsForRepositoryTest(t, database)
	context := context.Background()
	repository := NewChannelGroupRepositoryWithDB(database)

	group, err := repository.GetByCode(context, "sagex")
	if err != nil || group == nil || group.Name != "SageX" {
		t.Fatalf("GetByCode sagex: group=%+v err=%v", group, err)
	}
	missing, err := repository.GetByCode(context, "missing")
	if err != nil || missing != nil {
		t.Fatalf("GetByCode missing: group=%+v err=%v", missing, err)
	}
	enabled := true
	rows, err := repository.List(context, ChannelGroupListOptions{Enabled: &enabled})
	if err != nil || len(rows) != 2 || rows[0].Code != "telegram" || rows[1].Code != "sagex" {
		t.Fatalf("List enabled rows=%+v err=%v", rows, err)
	}
	rows, err = repository.List(context, ChannelGroupListOptions{Keyword: "sage"})
	if err != nil || len(rows) != 1 || rows[0].Code != "sagex" {
		t.Fatalf("List keyword rows=%+v err=%v", rows, err)
	}
}

func TestChannelAccountRepositorySupportsGroupCodeWithoutLegacyChannel(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	seedChannelGroupsForRepositoryTest(t, database)
	context := edition.WithContext(context.Background(), edition.TypeCustom)
	repository := NewChannelAccountRepositoryWithDB(database)

	account := model.ChannelAccount{
		TenantID: 7, GroupCode: "sagex", Name: "source account", Status: 1,
		IdentifyCode: "cid_group_only", DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := repository.Create(context, &account); err != nil {
		t.Fatalf("Create group account: %v", err)
	}
	if account.ID == 0 || account.GroupCode != "sagex" {
		t.Fatalf("created account=%+v", account)
	}
	rows, err := repository.List(context, ChannelAccountListOptions{TenantID: 7, GroupCode: "sagex"})
	if err != nil || len(rows) != 1 || rows[0].ID != account.ID {
		t.Fatalf("List by group rows=%+v err=%v", rows, err)
	}
	rows, err = repository.List(context, ChannelAccountListOptions{TenantID: 7, GroupCode: "telegram"})
	if err != nil || len(rows) != 0 {
		t.Fatalf("List other group rows=%+v err=%v", rows, err)
	}
	invalid := model.ChannelAccount{TenantID: 7, GroupCode: "disabled_group", Name: "disabled", Status: 1, DataScope: "{}"}
	if err := repository.Create(context, &invalid); !errors.Is(err, ErrChannelAccountChannelUnavailable) {
		t.Fatalf("Create disabled group error=%v", err)
	}
	if err := repository.Update(context, 7, account.ID, map[string]any{"group_code": "telegram"}); err != nil {
		t.Fatalf("Update group_code: %v", err)
	}
	stored, err := repository.GetByID(context, 7, account.ID)
	if err != nil || stored == nil || stored.GroupCode != "telegram" {
		t.Fatalf("stored account=%+v err=%v", stored, err)
	}
}

func TestChannelGroupStateRepositoryIsolatesTenantsAndSetsIdempotently(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SystemConfigKV{})
	context := edition.WithContext(context.Background(), edition.TypeCustom)
	repository := NewChannelGroupStateRepositoryWithDB(database)

	if !repository.Available() {
		t.Fatal("channel group state repository must be available")
	}
	if value, err := repository.Get(context, 7, "sagex"); err != nil || value != "" {
		t.Fatalf("unset group state: value=%q err=%v", value, err)
	}
	if err := repository.Set(context, 7, "SageX", "false"); err != nil {
		t.Fatalf("Set tenant 7: %v", err)
	}
	if err := repository.Set(context, 7, "sagex", "true"); err != nil {
		t.Fatalf("Set tenant 7 second value: %v", err)
	}
	if err := repository.Set(context, 8, "sagex", "false"); err != nil {
		t.Fatalf("Set tenant 8: %v", err)
	}
	value, err := repository.Get(context, 7, "sagex")
	if err != nil || value != "true" {
		t.Fatalf("tenant 7 state: value=%q err=%v", value, err)
	}
	value, err = repository.Get(context, 8, "sagex")
	if err != nil || value != "false" {
		t.Fatalf("tenant 8 state: value=%q err=%v", value, err)
	}
	if _, err := repository.Get(context, 7, " "); err == nil {
		t.Fatal("empty group code must be rejected")
	}
	if err := repository.Set(context, 0, "sagex", "true"); err == nil {
		t.Fatal("zero tenant must be rejected")
	}
	var count int64
	if err := database.Model(&model.SystemConfigKV{}).Count(&count).Error; err != nil {
		t.Fatalf("count state rows: %v", err)
	}
	if count != 2 {
		t.Fatalf("idempotent set must keep one row per tenant and group, got %d", count)
	}
}
