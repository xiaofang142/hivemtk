package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLegacyBrandCardTablesMigrationCopiesAndDrops(t *testing.T) {
	database := testutil.NewTestDB(t)
	statements := []string{
		`CREATE TABLE douyin_cards (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, title varchar(255) NOT NULL,
			description varchar(500), image_url text, redirect_url text, short_link_id bigint,
			domain_pool_id bigint, tags varchar(255), view_count int, share_count int,
			is_active boolean, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE kuaishou_cards (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, title varchar(255) NOT NULL,
			description varchar(500), image_url text, redirect_url text, short_link_id bigint,
			domain_pool_id bigint, tags varchar(255), view_count int, like_count int, share_count int,
			is_active boolean, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE xiaohongshu_cards (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, title varchar(255) NOT NULL,
			description text, image_url text, redirect_url text, share_url text, short_link_id bigint,
			domain_pool_id bigint, tags varchar(255), view_count int, is_active boolean,
			created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE xianyu_cards (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, title varchar(255) NOT NULL,
			description varchar(500), image_url text, redirect_url text, short_link_id bigint,
			domain_pool_id bigint, tags varchar(255), view_count int, click_count int,
			like_count int, share_count int, is_active boolean, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE tiktok_cards (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, title varchar(255) NOT NULL,
			description varchar(500), image_url text, redirect_url text, short_link_id bigint,
			domain_pool_id bigint, tags varchar(255), view_count int, like_count int,
			share_count int, is_active boolean, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE douyin_card_activities (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, card_id bigint NOT NULL,
			user_id bigint, action varchar(20) NOT NULL, username varchar(100),
			ip_address varchar(45), user_agent varchar(500), created_at timestamptz
		)`,
		`CREATE TABLE kuaishou_card_activities (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, card_id bigint NOT NULL,
			user_id bigint, username varchar(100), activity_type varchar(20) NOT NULL,
			ip_address varchar(45), user_agent varchar(500), extra_data text, created_at timestamptz
		)`,
		`CREATE TABLE xiaohongshu_card_activities (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, card_id bigint NOT NULL,
			user_id bigint, username varchar(100), activity_type varchar(20) NOT NULL,
			content varchar(500), ip_address varchar(45), user_agent varchar(500),
			extra_data text, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE xianyu_card_activities (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, card_id bigint NOT NULL,
			activity_type varchar(50), ip varchar(45), user_agent varchar(500), referer varchar(500),
			country varchar(50), province varchar(50), city varchar(50), device_type varchar(20),
			os varchar(50), browser varchar(50), created_at timestamptz
		)`,
		`CREATE TABLE tiktok_card_activities (
			tenant_id bigint DEFAULT 1, id bigint PRIMARY KEY, card_id bigint NOT NULL,
			activity_type varchar(20), user_id varchar(128), ip_address varchar(128),
			user_agent varchar(500), platform varchar(50), created_at timestamptz
		)`,
	}
	for _, statement := range statements {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("create legacy table: %v", err)
		}
	}
	seeds := []string{
		`INSERT INTO douyin_cards (id, title, redirect_url, short_link_id, view_count, is_active, created_at) VALUES (10, 'd', 'https://d.example', 100, 7, true, now())`,
		`INSERT INTO kuaishou_cards (id, title, like_count, is_active, created_at) VALUES (20, 'k', 3, true, now())`,
		`INSERT INTO xiaohongshu_cards (id, title, share_url, is_active, created_at) VALUES (30, 'x', 'https://x.example/share', true, now())`,
		`INSERT INTO xianyu_cards (id, title, click_count, is_active, created_at) VALUES (40, 'y', 5, true, now())`,
		`INSERT INTO tiktok_cards (id, title, view_count, is_active, created_at) VALUES (50, 't', 9, true, now())`,
		`INSERT INTO douyin_card_activities (id, card_id, user_id, action, ip_address, created_at) VALUES (11, 10, 21, 'view', '10.0.0.1', now())`,
		`INSERT INTO kuaishou_card_activities (id, card_id, user_id, activity_type, extra_data, created_at) VALUES (22, 20, 23, 'view', '{"k":"v"}', now())`,
		`INSERT INTO xiaohongshu_card_activities (id, card_id, user_id, activity_type, content, created_at) VALUES (33, 30, 34, 'view', 'note', now())`,
		`INSERT INTO xianyu_card_activities (id, card_id, activity_type, ip, referer, created_at) VALUES (44, 40, 'view', '10.0.0.2', 'https://ref.example', now())`,
		`INSERT INTO tiktok_card_activities (id, card_id, activity_type, user_id, ip_address, created_at) VALUES (55, 50, 'view', 'ext-user', '10.0.0.3', now())`,
	}
	for _, statement := range seeds {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("seed legacy data: %v", err)
		}
	}

	m := NewLegacyBrandCardTablesMigration(database)
	ctx := context.Background()
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up second run: %v", err)
	}

	for _, table := range []string{"douyin_cards", "kuaishou_cards", "xiaohongshu_cards", "xianyu_cards", "tiktok_cards", "douyin_card_activities", "kuaishou_card_activities", "xiaohongshu_card_activities", "xianyu_card_activities", "tiktok_card_activities"} {
		if database.Migrator().HasTable(table) {
			t.Fatalf("legacy table %s remains after migration", table)
		}
	}

	var cards []model.Card
	if err := database.Order("platform ASC, id ASC").Find(&cards).Error; err != nil {
		t.Fatalf("query cards: %v", err)
	}
	if len(cards) != 5 {
		t.Fatalf("cards count=%d want 5", len(cards))
	}
	byPlatform := map[string]model.Card{}
	for _, card := range cards {
		byPlatform[card.Platform] = card
	}
	if byPlatform[model.CardPlatformDouyin].ID != 10 || byPlatform[model.CardPlatformDouyin].ShortLinkID != 100 || byPlatform[model.CardPlatformDouyin].ViewCount != 7 {
		t.Fatalf("douyin card mismatch: %#v", byPlatform[model.CardPlatformDouyin])
	}
	if byPlatform[model.CardPlatformKuaishou].LikeCount != 3 || byPlatform[model.CardPlatformKuaishou].ID != 20 {
		t.Fatalf("kuaishou card mismatch: %#v", byPlatform[model.CardPlatformKuaishou])
	}
	if byPlatform[model.CardPlatformXiaohongshu].ShareURL != "https://x.example/share" {
		t.Fatalf("xiaohongshu card mismatch: %#v", byPlatform[model.CardPlatformXiaohongshu])
	}
	if byPlatform[model.CardPlatformXianyu].ClickCount != 5 {
		t.Fatalf("xianyu card mismatch: %#v", byPlatform[model.CardPlatformXianyu])
	}
	if byPlatform[model.CardPlatformTiktok].ViewCount != 9 {
		t.Fatalf("tiktok card mismatch: %#v", byPlatform[model.CardPlatformTiktok])
	}

	var activities []model.CardActivity
	if err := database.Order("platform ASC, id ASC").Find(&activities).Error; err != nil {
		t.Fatalf("query activities: %v", err)
	}
	if len(activities) != 5 {
		t.Fatalf("activities count=%d want 5", len(activities))
	}
	activityByPlatform := map[string]model.CardActivity{}
	for _, activity := range activities {
		activityByPlatform[activity.Platform] = activity
	}
	if activityByPlatform[model.CardPlatformDouyin].ActivityType != "view" || activityByPlatform[model.CardPlatformDouyin].UserID != 21 || activityByPlatform[model.CardPlatformDouyin].IPAddress != "10.0.0.1" {
		t.Fatalf("douyin activity mismatch: %#v", activityByPlatform[model.CardPlatformDouyin])
	}
	if activityByPlatform[model.CardPlatformKuaishou].ExtraData != `{"k":"v"}` {
		t.Fatalf("kuaishou activity mismatch: %#v", activityByPlatform[model.CardPlatformKuaishou])
	}
	if activityByPlatform[model.CardPlatformXiaohongshu].Content != "note" {
		t.Fatalf("xiaohongshu activity mismatch: %#v", activityByPlatform[model.CardPlatformXiaohongshu])
	}
	if activityByPlatform[model.CardPlatformXianyu].IPAddress != "10.0.0.2" || activityByPlatform[model.CardPlatformXianyu].Referer != "https://ref.example" {
		t.Fatalf("xianyu activity mismatch: %#v", activityByPlatform[model.CardPlatformXianyu])
	}
	if activityByPlatform[model.CardPlatformTiktok].ExternalUserID != "ext-user" || activityByPlatform[model.CardPlatformTiktok].IPAddress != "10.0.0.3" {
		t.Fatalf("tiktok activity mismatch: %#v", activityByPlatform[model.CardPlatformTiktok])
	}

	if err := (*LegacyBrandCardTablesMigration)(nil).Up(ctx); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewLegacyBrandCardTablesMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewLegacyBrandCardTablesMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}

	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get(legacyBrandCardTablesVersion)
	if !ok {
		t.Fatalf("%s must be registered", legacyBrandCardTablesVersion)
	}
	if registered.Version() != legacyBrandCardTablesVersion || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("migration metadata invalid: %#v", registered)
	}
}
