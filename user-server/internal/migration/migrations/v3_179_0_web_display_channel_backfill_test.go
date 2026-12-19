package migrations

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestWebDisplayChannelBackfillMigrationCreatesMissingBindings(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.ChatChannel{})
	ctx := tenant.WithTenantID(t.Context(), 912175)
	web := model.Channel{Code: "web", Name: "Web Widget", Type: "dm", Enabled: true}
	embed := model.Channel{Code: "web_embed", Name: "Web Embed", Type: "dm", Enabled: true}
	other := model.Channel{Code: "other_test_912175", Name: "Other", Type: "dm", Enabled: true}
	for _, channel := range []*model.Channel{&web, &embed, &other} {
		if err := database.Create(channel).Error; err != nil {
			t.Fatal(err)
		}
	}
	webAccount := model.ChannelAccount{TenantID: 912175, ChannelID: web.ID, Name: "Web Account", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "code-web-912175"}
	embedAccount := model.ChannelAccount{TenantID: 912175, ChannelID: embed.ID, Name: "Embed Account", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "code-embed-912175"}
	otherAccount := model.ChannelAccount{TenantID: 912175, ChannelID: other.ID, Name: "Other Account", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "code-other-912175"}
	for _, account := range []*model.ChannelAccount{&webAccount, &embedAccount, &otherAccount} {
		if err := database.Create(account).Error; err != nil {
			t.Fatal(err)
		}
	}
	existing := model.ChatChannel{TenantID: 912175, ChannelID: "existing-display-912175", ChannelName: "Existing", AppKey: "existing-app-key-912175", AppSecretHash: "hash", LinkedAccountID: &embedAccount.ID, Status: model.ChatChannelStatusActive}
	if err := database.Create(&existing).Error; err != nil {
		t.Fatal(err)
	}
	migration := NewWebDisplayChannelBackfillMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("回填迁移应可重复执行: %v", err)
	}
	var rows []model.ChatChannel
	if err := database.Where("tenant_id = ?", 912175).Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("chat_channels rows=%d want=2", len(rows))
	}
	linked := map[uint]bool{}
	for _, row := range rows {
		if row.LinkedAccountID != nil {
			linked[*row.LinkedAccountID] = true
		}
	}
	if !linked[webAccount.ID] || !linked[embedAccount.ID] || linked[otherAccount.ID] {
		t.Fatalf("unexpected linked accounts: %+v", linked)
	}
}
