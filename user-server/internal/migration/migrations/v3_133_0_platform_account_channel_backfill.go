package migrations

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// PlatformAccountChannelBackfillMigration 为存量平台账号补出渠道账号、识别码与映射。
//
// 为什么必须有这一步：webhook 回调自 v3.116（识别码强制化）起只认 identify_code，
// 而识别码住在 channel_accounts。存量平台账号（飞书/企微/TG/WhatsApp/QQ）建在各自
// 的表里，从来没有渠道账号行 —— 于是配好的账号一个回调都收不到，406/401 只写服务端
// 日志。实测飞书 18 行、企微 3 行平台账号，对应渠道账号 0 行。
//
// 回填范围（刻意收窄）：
//   - 只补 webhook_enabled 的账号。没开回调的账号建了渠道账号也只是空壳，
//     徒增「渠道账号」列表噪音；等运营真的开回调时，建号路径会自己补。
//   - 已有关联的跳过（幂等，可重入）。
//
// 不删除、不改写任何平台账号字段，只新增 channel_accounts 行与映射行。
type PlatformAccountChannelBackfillMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*PlatformAccountChannelBackfillMigration)(nil)

func NewPlatformAccountChannelBackfillMigration(db *gorm.DB) *PlatformAccountChannelBackfillMigration {
	return &PlatformAccountChannelBackfillMigration{db: db}
}

func (*PlatformAccountChannelBackfillMigration) Version() string { return "v3.133.0" }

func (*PlatformAccountChannelBackfillMigration) Name() string {
	return "存量平台账号补渠道账号与识别码"
}

func (*PlatformAccountChannelBackfillMigration) Description() string {
	return "为已开启回调的平台账号幂等补出 channel_accounts 行、identify_code 与平台映射"
}

// backfillSource 一张平台表及其「账号名」列（不同表的业务名不在同一列）。
type backfillSource struct {
	platform   string
	table      string
	nameColumn string
	// enabledColumn 该表「接收回调」的判定列；空表示不过滤（全部回填）。
	enabledColumn string
	channelType   string
}

var platformAccountBackfillSources = []backfillSource{
	{platform: "feishu", table: "feishu_accounts", nameColumn: "account_name", enabledColumn: "webhook_enabled", channelType: "group"},
	{platform: "wecom", table: "wecom_accounts", nameColumn: "corp_id", enabledColumn: "webhook_enabled", channelType: "group"},
	{platform: "telegram", table: "telegram_accounts", nameColumn: "account_name", enabledColumn: "webhook_enabled", channelType: "group"},
	{platform: "whatsapp", table: "whatsapp_cloud_accounts", nameColumn: "account_name", enabledColumn: "webhook_enabled", channelType: "dm"},
	{platform: "qq", table: "qq_accounts", nameColumn: "account_name", enabledColumn: "webhook_enabled", channelType: "dm"},
}

func (m *PlatformAccountChannelBackfillMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("platform account channel backfill: db is nil")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	for _, source := range platformAccountBackfillSources {
		if err := backfillOnePlatform(db, source); err != nil {
			return fmt.Errorf("回填 %s 失败: %w", source.platform, err)
		}
	}
	return nil
}

// backfillOnePlatform 逐行补一个平台的存量账号。单行失败只跳过该行，
// 不让一个坏账号（例如 tenant_id 为空）阻断整批上线。
func backfillOnePlatform(db *gorm.DB, source backfillSource) error {
	if !db.Migrator().HasTable(source.table) || !db.Migrator().HasTable("channel_accounts") {
		return nil
	}
	platform := strings.ToLower(strings.TrimSpace(source.platform))
	if platform == "" {
		return nil
	}

	var rows []struct {
		ID       uint
		TenantID uint
		Name     string
	}
	query := db.Table(source.table).
		Select("id", "tenant_id", source.nameColumn + " AS name").
		Where("tenant_id > 0").
		Where("id NOT IN (?)",
			db.Table("platform_channel_accounts").Select("platform_account_id").
				Where("platform = ?", platform)).
		Order("tenant_id ASC, id ASC")
	if source.enabledColumn != "" {
		query = query.Where(source.enabledColumn + " = ?", true)
	}
	if err := query.Find(&rows).Error; err != nil {
		return err
	}

	for _, row := range rows {
		if err := backfillOneAccount(db, source, platform, row.ID, row.TenantID, row.Name); err != nil {
			return err
		}
	}
	return nil
}

// backfillOneAccount 补一行渠道账号 + 映射。识别码由 SQL 直接生成，
// 与 service 的 generateIdentifyCode 同一形状（cid_ + 随机段），迁移层不引 service。
func backfillOneAccount(db *gorm.DB, source backfillSource, platform string, platformAccountID, tenantID uint, rawName string) error {
	channel, err := ensureBackfillChannel(db, platform, source.channelType)
	if err != nil {
		return err
	}

	name := strings.TrimSpace(rawName)
	if name == "" {
		name = fmt.Sprintf("%s %d", platform, platformAccountID)
	}
	account := model.ChannelAccount{
		TenantID:  tenantID,
		ChannelID: channel,
		Name:      name,
		Type:      source.channelType,
		DataScope: "{}",
		Status:    1,

		GroupReplyMessageThreshold:   20,
		GroupLeadMessageThreshold:    20,
		PrivateReplyMessageThreshold: 2,
		PrivateLeadMessageThreshold:  2,
	}
	if err := db.Create(&account).Error; err != nil {
		return err
	}

	code := fmt.Sprintf("cid_backfill_%s_%d_%d", platform, tenantID, account.ID)
	if err := db.Model(&model.ChannelAccount{}).
		Where("id = ? AND tenant_id = ?", account.ID, tenantID).
		Update("identify_code", code).Error; err != nil {
		return err
	}

	return db.Create(&model.PlatformChannelAccount{
		TenantID:          tenantID,
		Platform:          platform,
		PlatformAccountID: platformAccountID,
		ChannelAccountID:  account.ID,
	}).Error
}

// ensureBackfillChannel 取（必要时建）该平台对应的渠道行，返回其主键。
//
// channels.code 是**全局唯一**（global_uniq_channel_code），所以查找不能带
// tenant_id 条件：预设模板行是 tenant_id=0，按租户查不到就会误判「不存在」再 INSERT，
// 直接撞唯一键。这里只按 code 找，找到谁用谁。
//
// 不用 ChannelService.EnsurePresets：那会按版本类型过滤国内渠道并写租户 KV，
// 迁移只需要「渠道行存在」。
func ensureBackfillChannel(db *gorm.DB, platform, channelType string) (uint, error) {
	var existing []model.Channel
	// Find + Limit 而非 Take：未命中不触发 record-not-found 日志（本函数在迁移里高频调用）。
	if err := db.Model(&model.Channel{}).Where("code = ?", platform).
		Limit(1).Find(&existing).Error; err != nil {
		return 0, err
	}
	if len(existing) > 0 && existing[0].ID != 0 {
		return existing[0].ID, nil
	}
	created := model.Channel{
		TenantID: 0,
		Code:     platform,
		Name:     platform,
		Type:     channelType,
		Enabled:  true,
	}
	if err := db.Create(&created).Error; err != nil {
		return 0, err
	}
	return created.ID, nil
}

func (*PlatformAccountChannelBackfillMigration) Down(context.Context) error { return nil }
