package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const legacyBrandCardTablesVersion = "v3.210.0"

type LegacyBrandCardTablesMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*LegacyBrandCardTablesMigration)(nil)

func NewLegacyBrandCardTablesMigration(db *gorm.DB) *LegacyBrandCardTablesMigration {
	return &LegacyBrandCardTablesMigration{db: db}
}

func (*LegacyBrandCardTablesMigration) Version() string { return legacyBrandCardTablesVersion }

func (*LegacyBrandCardTablesMigration) Name() string {
	return "旧品牌卡片表收敛为通用卡片模型"
}

func (*LegacyBrandCardTablesMigration) Description() string {
	return "迁移五平台品牌卡片与活动数据到 cards/card_activities，再删除旧品牌卡片表"
}

type legacyCardTableSpec struct {
	platform string
	table    string
}

type legacyCardActivityTableSpec struct {
	platform       string
	table          string
	actionColumn   string
	ipColumn       string
	tiktokUserID   bool
	hasContent     bool
	hasExtraData   bool
	hasXianyuTrace bool
}

var legacyCardTables = []legacyCardTableSpec{
	{platform: model.CardPlatformDouyin, table: "douyin_cards"},
	{platform: model.CardPlatformKuaishou, table: "kuaishou_cards"},
	{platform: model.CardPlatformXiaohongshu, table: "xiaohongshu_cards"},
	{platform: model.CardPlatformXianyu, table: "xianyu_cards"},
	{platform: model.CardPlatformTiktok, table: "tiktok_cards"},
}

var legacyCardActivityTables = []legacyCardActivityTableSpec{
	{platform: model.CardPlatformDouyin, table: "douyin_card_activities", actionColumn: "action", ipColumn: "ip_address"},
	{platform: model.CardPlatformKuaishou, table: "kuaishou_card_activities", actionColumn: "activity_type", ipColumn: "ip_address", hasExtraData: true},
	{platform: model.CardPlatformXiaohongshu, table: "xiaohongshu_card_activities", actionColumn: "activity_type", ipColumn: "ip_address", hasContent: true, hasExtraData: true},
	{platform: model.CardPlatformXianyu, table: "xianyu_card_activities", actionColumn: "activity_type", ipColumn: "ip", hasXianyuTrace: true},
	{platform: model.CardPlatformTiktok, table: "tiktok_card_activities", actionColumn: "activity_type", ipColumn: "ip_address", tiktokUserID: true},
}

func (m *LegacyBrandCardTablesMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("legacy brand card tables migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&model.Card{}, &model.CardActivity{}); err != nil {
			return fmt.Errorf("ensure generic card tables: %w", err)
		}
		for _, spec := range legacyCardTables {
			if err := migrateLegacyCardTable(tx, spec); err != nil {
				return err
			}
		}
		for _, spec := range legacyCardActivityTables {
			if err := migrateLegacyCardActivityTable(tx, spec); err != nil {
				return err
			}
		}
		for _, spec := range legacyCardActivityTables {
			if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent(spec.table)).Error; err != nil {
				return fmt.Errorf("drop legacy card activity table %s: %w", spec.table, err)
			}
		}
		for _, spec := range legacyCardTables {
			if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent(spec.table)).Error; err != nil {
				return fmt.Errorf("drop legacy card table %s: %w", spec.table, err)
			}
		}
		return nil
	})
}

func (*LegacyBrandCardTablesMigration) Down(context.Context) error { return nil }

func legacyCardColumnExpr(tx *gorm.DB, table, column, fallback string) string {
	if tx.Migrator().HasColumn(table, column) {
		return "COALESCE(" + quoteIdent(column) + ", " + fallback + ")"
	}
	return fallback
}

func legacyCardUpdatedAtExpr(tx *gorm.DB, table string) string {
	if tx.Migrator().HasColumn(table, "updated_at") {
		return "COALESCE(" + quoteIdent("updated_at") + ", now())"
	}
	if tx.Migrator().HasColumn(table, "created_at") {
		return "COALESCE(" + quoteIdent("created_at") + ", now())"
	}
	return "now()"
}

func migrateLegacyCardTable(tx *gorm.DB, spec legacyCardTableSpec) error {
	if !tx.Migrator().HasTable(spec.table) {
		return nil
	}
	textColumn := func(column string) string {
		return legacyCardColumnExpr(tx, spec.table, column, "''")
	}
	intColumn := func(column string) string {
		return legacyCardColumnExpr(tx, spec.table, column, "0")
	}
	statement := fmt.Sprintf(`INSERT INTO cards (
		platform, id, tenant_id, title, description, image_url, redirect_url, share_url,
		short_link_id, domain_pool_id, tags, view_count, click_count, like_count, share_count,
		is_active, created_at, updated_at
	)
	SELECT ?, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s
	FROM %s
	ON CONFLICT (platform, id) DO NOTHING`,
		quoteIdent("id"),
		legacyCardColumnExpr(tx, spec.table, "tenant_id", "1"),
		textColumn("title"),
		textColumn("description"),
		textColumn("image_url"),
		textColumn("redirect_url"),
		textColumn("share_url"),
		intColumn("short_link_id"),
		intColumn("domain_pool_id"),
		textColumn("tags"),
		intColumn("view_count"),
		intColumn("click_count"),
		intColumn("like_count"),
		intColumn("share_count"),
		legacyCardColumnExpr(tx, spec.table, "is_active", "false"),
		legacyCardColumnExpr(tx, spec.table, "created_at", "now()"),
		legacyCardUpdatedAtExpr(tx, spec.table),
		quoteIdent(spec.table),
	)
	if err := tx.Exec(statement, spec.platform).Error; err != nil {
		return fmt.Errorf("copy legacy card table %s: %w", spec.table, err)
	}
	return nil
}

func migrateLegacyCardActivityTable(tx *gorm.DB, spec legacyCardActivityTableSpec) error {
	if !tx.Migrator().HasTable(spec.table) {
		return nil
	}
	textColumn := func(column string) string {
		return legacyCardColumnExpr(tx, spec.table, column, "''")
	}
	activityType := legacyCardColumnExpr(tx, spec.table, spec.actionColumn, "''")
	if spec.actionColumn != "activity_type" && tx.Migrator().HasColumn(spec.table, "activity_type") {
		activityType = legacyCardColumnExpr(tx, spec.table, "activity_type", "''")
	}
	userID := legacyCardColumnExpr(tx, spec.table, "user_id", "0")
	externalUserID := "''"
	if spec.tiktokUserID {
		userID = "0"
		externalUserID = legacyCardColumnExpr(tx, spec.table, "user_id", "''")
	}
	content := "''"
	if spec.hasContent {
		content = textColumn("content")
	}
	extraData := "''"
	if spec.hasExtraData {
		extraData = textColumn("extra_data")
	}
	referer := "''"
	country := "''"
	province := "''"
	city := "''"
	deviceType := "''"
	osName := "''"
	browser := "''"
	if spec.hasXianyuTrace {
		referer = textColumn("referer")
		country = textColumn("country")
		province = textColumn("province")
		city = textColumn("city")
		deviceType = textColumn("device_type")
		osName = textColumn("os")
		browser = textColumn("browser")
	}
	statement := fmt.Sprintf(`INSERT INTO card_activities (
		platform, id, tenant_id, card_id, user_id, external_user_id, username, activity_type,
		content, ip_address, user_agent, referer, country, province, city, device_type,
		os, browser, extra_data, created_at, updated_at
	)
	SELECT ?, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s
	FROM %s
	ON CONFLICT (platform, id) DO NOTHING`,
		quoteIdent("id"),
		legacyCardColumnExpr(tx, spec.table, "tenant_id", "1"),
		legacyCardColumnExpr(tx, spec.table, "card_id", "0"),
		userID,
		externalUserID,
		textColumn("username"),
		activityType,
		content,
		legacyCardColumnExpr(tx, spec.table, spec.ipColumn, "''"),
		textColumn("user_agent"),
		referer,
		country,
		province,
		city,
		deviceType,
		osName,
		browser,
		extraData,
		legacyCardColumnExpr(tx, spec.table, "created_at", "now()"),
		legacyCardUpdatedAtExpr(tx, spec.table),
		quoteIdent(spec.table),
	)
	if err := tx.Exec(statement, spec.platform).Error; err != nil {
		return fmt.Errorf("copy legacy card activity table %s: %w", spec.table, err)
	}
	return nil
}
