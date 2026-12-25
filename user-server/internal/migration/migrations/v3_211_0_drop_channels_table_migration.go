package migrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const dropChannelsTableVersion = "v3.211.0"
const legacyChannelDuplicateAuditKind = "legacy_channel_duplicate"

type DropChannelsTableMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*DropChannelsTableMigration)(nil)

func NewDropChannelsTableMigration(db *gorm.DB) *DropChannelsTableMigration {
	return &DropChannelsTableMigration{db: db}
}

func (*DropChannelsTableMigration) Version() string { return dropChannelsTableVersion }

func (*DropChannelsTableMigration) Name() string {
	return "删除旧渠道品牌目录表并迁移残余数据"
}

func (*DropChannelsTableMigration) Description() string {
	return "保留旧 channels 自定义渠道为 channel_groups 分组，回填 channel_accounts 残余 group_code 与租户启用配置，删除 channels 表及 channel_accounts.channel_id 旧列"
}

func (m *DropChannelsTableMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("drop channels table migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	if err := m.db.WithContext(systemCtx).AutoMigrate(&model.ChannelGroup{}); err != nil {
		return fmt.Errorf("ensure channel_groups: %w", err)
	}
	return m.db.WithContext(systemCtx).Transaction(func(tx *gorm.DB) error {
		if err := ensureGlobalChannelGroupCatalog(tx); err != nil {
			return err
		}
		if err := seedInitialChannelGroups(tx); err != nil {
			return err
		}
		channelGroupCodes, duplicateAudits, err := migrateLegacyChannels(tx)
		if err != nil {
			return err
		}
		if err := backfillLegacyChannelAccounts(tx, channelGroupCodes); err != nil {
			return err
		}
		if err := migrateLegacyChannelPresetStates(tx); err != nil {
			return err
		}
		if err := tx.Exec("DROP TABLE IF EXISTS " + quoteIdent("channels") + " CASCADE").Error; err != nil {
			return fmt.Errorf("drop channels table: %w", err)
		}
		if err := tx.Exec("DROP SEQUENCE IF EXISTS channels_id_seq CASCADE").Error; err != nil {
			return fmt.Errorf("drop channels sequence: %w", err)
		}
		if tx.Migrator().HasTable("channel_migration_audits") {
			if err := tx.Exec(`DELETE FROM channel_migration_audits
				WHERE (artifact_name = 'channels' OR artifact_name LIKE 'channels.%'
				   OR artifact_name LIKE 'channel_accounts.channel_id%')
				  AND artifact_kind <> ?`, legacyChannelDuplicateAuditKind).Error; err != nil {
				return fmt.Errorf("clean channel migration audits: %w", err)
			}
		}
		return recordLegacyChannelDuplicateAudits(tx, duplicateAudits)
	})
}

func (*DropChannelsTableMigration) Down(context.Context) error { return nil }

type legacyChannelRow struct {
	ID        uint
	TenantID  uint
	Code      string
	Name      string
	Remark    string
	Enabled   bool
	Type      string
	SortOrder int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type legacyChannelDuplicateAudit struct {
	Code string
	Rows []legacyChannelRow
}

func loadLegacyChannelRows(tx *gorm.DB) ([]legacyChannelRow, error) {
	columns, err := adapterTableColumns(tx, "channels")
	if err != nil {
		return nil, err
	}
	if _, ok := columns["id"]; !ok {
		return nil, nil
	}
	if _, ok := columns["code"]; !ok {
		return nil, nil
	}
	expr := func(column, present, missing string) string {
		if _, ok := columns[column]; ok {
			return present
		}
		return missing
	}
	query := fmt.Sprintf(`SELECT
		COALESCE(%s::bigint, 0) AS id,
		%s AS tenant_id,
		COALESCE(%s::text, '') AS code,
		%s AS name,
		%s AS remark,
		%s AS enabled,
		%s AS type,
		%s AS sort_order,
		%s AS created_at,
		%s AS updated_at
	FROM channels
	ORDER BY COALESCE(%s::bigint, 0) ASC`,
		quoteIdent("id"),
		expr("tenant_id", fmt.Sprintf(`COALESCE(%s::bigint, 0)`, quoteIdent("tenant_id")), "0"),
		quoteIdent("code"),
		expr("name", fmt.Sprintf(`COALESCE(%s::text, '')`, quoteIdent("name")), "''"),
		expr("remark", fmt.Sprintf(`COALESCE(%s::text, '')`, quoteIdent("remark")), "''"),
		expr("enabled", fmt.Sprintf(`COALESCE(%s, true)`, quoteIdent("enabled")), "true"),
		expr("type", fmt.Sprintf(`COALESCE(%s::text, '')`, quoteIdent("type")), "''"),
		expr("sort_order", fmt.Sprintf(`COALESCE(%s::int, 0)`, quoteIdent("sort_order")), "0"),
		expr("created_at", fmt.Sprintf(`COALESCE(%s, now())`, quoteIdent("created_at")), "now()"),
		expr("updated_at", fmt.Sprintf(`COALESCE(%s, now())`, quoteIdent("updated_at")), "now()"),
		quoteIdent("id"),
	)
	var rows []legacyChannelRow
	if err := tx.Raw(query).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list legacy channels: %w", err)
	}
	return rows, nil
}

func legacyChannelRepresentative(rows []legacyChannelRow) legacyChannelRow {
	representative := rows[0]
	for _, row := range rows[1:] {
		if row.TenantID == 0 && representative.TenantID != 0 {
			representative = row
			continue
		}
		if row.TenantID == representative.TenantID && row.ID < representative.ID {
			representative = row
		}
	}
	return representative
}

func migrateLegacyChannels(tx *gorm.DB) (map[uint]string, []legacyChannelDuplicateAudit, error) {
	channelGroupCodes := make(map[uint]string)
	if !tx.Migrator().HasTable("channels") {
		return channelGroupCodes, nil, nil
	}
	rows, err := loadLegacyChannelRows(tx)
	if err != nil {
		return nil, nil, err
	}
	knownCodes, err := loadChannelGroupCodeSet(tx)
	if err != nil {
		return nil, nil, err
	}
	customRowsByCode := make(map[string][]legacyChannelRow)
	for _, row := range rows {
		normalized := strings.ToLower(strings.TrimSpace(row.Code))
		groupCode, resolved := resolveLegacyChannelRowGroupCode(row.Code)
		if groupCode == "" {
			groupCode = channelgroup.CodeCustom
		}
		channelGroupCodes[row.ID] = groupCode
		if normalized != "" && !resolved {
			customRowsByCode[groupCode] = append(customRowsByCode[groupCode], row)
		}
	}
	customCodes := make([]string, 0, len(customRowsByCode))
	for code := range customRowsByCode {
		customCodes = append(customCodes, code)
	}
	sort.Strings(customCodes)
	var duplicateAudits []legacyChannelDuplicateAudit
	for _, code := range customCodes {
		candidates := customRowsByCode[code]
		if len(candidates) > 1 {
			duplicateAudits = append(duplicateAudits, legacyChannelDuplicateAudit{Code: code, Rows: candidates})
		}
		if knownCodes[code] {
			continue
		}
		representative := legacyChannelRepresentative(candidates)
		name := representative.Name
		if strings.TrimSpace(name) == "" {
			name = code
		}
		capabilities := model.JSONMap{"webhook": true}
		if channelType := strings.ToLower(strings.TrimSpace(representative.Type)); channelType != "" {
			capabilities["legacy_channel_type"] = channelType
		}
		transports := model.JSONStrings{"http"}
		transportsRaw, err := json.Marshal(transports)
		if err != nil {
			return nil, nil, fmt.Errorf("encode legacy channel transports %s: %w", code, err)
		}
		capabilitiesRaw, err := json.Marshal(capabilities)
		if err != nil {
			return nil, nil, fmt.Errorf("encode legacy channel capabilities %s: %w", code, err)
		}
		if err := tx.Exec(`INSERT INTO channel_groups
			(tenant_id, code, name, direction, outbound_path, mine_mode, transports, capabilities, experimental, enabled, sort_order, remark, created_at, updated_at)
			VALUES (0, ?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, false, ?, ?, ?, ?, ?)
			ON CONFLICT (code) DO NOTHING`,
			code, name, channelgroup.DirectionBoth, channelgroup.OutboundPathDirectAPI, channelgroup.MineModeDirect,
			string(transportsRaw), string(capabilitiesRaw), representative.Enabled, representative.SortOrder,
			representative.Remark, representative.CreatedAt, representative.UpdatedAt).Error; err != nil {
			return nil, nil, fmt.Errorf("migrate legacy channel %s to channel_groups: %w", code, err)
		}
		knownCodes[code] = true
	}
	return channelGroupCodes, duplicateAudits, nil
}

func recordLegacyChannelDuplicateAudits(tx *gorm.DB, duplicates []legacyChannelDuplicateAudit) error {
	if len(duplicates) == 0 {
		return nil
	}
	if err := ensureChannelMigrationAuditTable(tx); err != nil {
		return err
	}
	for _, duplicate := range duplicates {
		sources := make([]map[string]any, 0, len(duplicate.Rows))
		for _, row := range duplicate.Rows {
			sources = append(sources, map[string]any{
				"channel_id": row.ID,
				"tenant_id":  row.TenantID,
				"code":       row.Code,
			})
		}
		payload, err := json.Marshal(map[string]any{
			"group_code":   duplicate.Code,
			"source_count": len(duplicate.Rows),
			"sources":      sources,
		})
		if err != nil {
			return fmt.Errorf("encode legacy channel duplicate audit %s: %w", duplicate.Code, err)
		}
		if err := tx.Exec(`INSERT INTO channel_migration_audits
			(migration_version, artifact_kind, artifact_name, details, recorded_at)
			VALUES (?, ?, ?, ?::jsonb, now())
			ON CONFLICT (migration_version, artifact_kind, artifact_name)
			DO UPDATE SET details = EXCLUDED.details, recorded_at = now()`,
			dropChannelsTableVersion, legacyChannelDuplicateAuditKind, duplicate.Code, string(payload)).Error; err != nil {
			return fmt.Errorf("record legacy channel duplicate audit %s: %w", duplicate.Code, err)
		}
	}
	return nil
}

type channelAccountBackfillRow struct {
	ID        uint
	TenantID  uint
	ChannelID uint
	GroupCode string
}

func backfillLegacyChannelAccounts(tx *gorm.DB, legacyChannelGroupCodes map[uint]string) error {
	if !tx.Migrator().HasTable("channel_accounts") {
		return nil
	}
	hasChannelID := tx.Migrator().HasColumn("channel_accounts", "channel_id")
	if hasChannelID && len(legacyChannelGroupCodes) > 0 {
		var accounts []channelAccountBackfillRow
		if err := tx.Table("channel_accounts").
			Select("id, tenant_id, COALESCE(channel_id, 0) AS channel_id, COALESCE(group_code, '') AS group_code").
			Where("COALESCE(group_code, '') = '' OR LOWER(BTRIM(group_code)) = ?", channelgroup.CodeCustom).
			Order("id ASC").Scan(&accounts).Error; err != nil {
			return fmt.Errorf("list legacy channel accounts: %w", err)
		}
		for _, account := range accounts {
			groupCode, ok := legacyChannelGroupCodes[account.ChannelID]
			if !ok || groupCode == "" {
				continue
			}
			current := strings.ToLower(strings.TrimSpace(account.GroupCode))
			if current == groupCode {
				continue
			}
			if current != "" && current != channelgroup.CodeCustom {
				continue
			}
			if err := tx.Table("channel_accounts").
				Where("id = ? AND tenant_id = ? AND (COALESCE(group_code, '') = '' OR LOWER(BTRIM(group_code)) = ?)",
					account.ID, account.TenantID, channelgroup.CodeCustom).
				Update("group_code", groupCode).Error; err != nil {
				return fmt.Errorf("backfill channel account %d group_code: %w", account.ID, err)
			}
		}
	}
	if err := tx.Exec(`UPDATE channel_accounts SET group_code = ? WHERE group_code = '' OR group_code IS NULL`, channelgroup.CodeCustom).Error; err != nil {
		return fmt.Errorf("default empty group_code: %w", err)
	}
	knownCodes, err := loadChannelGroupCodeSet(tx)
	if err != nil {
		return err
	}
	var rows []channelAccountBackfillRow
	if err := tx.Table("channel_accounts").
		Select("id, tenant_id, COALESCE(group_code, '') AS group_code").
		Order("id ASC").Scan(&rows).Error; err != nil {
		return fmt.Errorf("list channel account group codes: %w", err)
	}
	seen := make(map[string]bool)
	for _, row := range rows {
		if row.GroupCode == "" || seen[row.GroupCode] {
			continue
		}
		seen[row.GroupCode] = true
		normalized := resolveChannelGroupCodeForMigration(row.GroupCode, knownCodes)
		if normalized == row.GroupCode {
			continue
		}
		if err := tx.Table("channel_accounts").
			Where("group_code = ?", row.GroupCode).
			Update("group_code", normalized).Error; err != nil {
			return fmt.Errorf("normalize channel account group_code %q: %w", row.GroupCode, err)
		}
	}
	if hasChannelID {
		if err := tx.Exec("ALTER TABLE channel_accounts DROP COLUMN IF EXISTS channel_id").Error; err != nil {
			return fmt.Errorf("drop channel_accounts.channel_id: %w", err)
		}
	}
	return nil
}

func migrateLegacyChannelPresetStates(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("system_config_kv") {
		return nil
	}
	type presetRow struct {
		TenantID uint
		Key      string
		Value    string
	}
	var rows []presetRow
	if err := tx.Table("system_config_kv").
		Select("tenant_id, key, value").
		Where("key LIKE ?", "channel_preset:%").
		Order("tenant_id ASC, key ASC").
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("list legacy channel preset states: %w", err)
	}
	groupStates := make(map[string]bool)
	keys := make(map[string]bool)
	for _, row := range rows {
		code := strings.TrimSpace(strings.TrimPrefix(row.Key, "channel_preset:"))
		if code == "" {
			continue
		}
		groupCode, ok := channelgroup.ResolveLegacyChannelGroupCode(code)
		if !ok {
			groupCode = strings.ToLower(strings.TrimSpace(code))
		}
		groupKey := fmt.Sprintf("%d|%s", row.TenantID, groupCode)
		keys[groupKey] = true
		enabled := parseLegacyPresetEnabled(row.Value)
		if existing, seen := groupStates[groupKey]; !seen || enabled {
			groupStates[groupKey] = existing || enabled
		}
	}
	for groupKey := range keys {
		parts := strings.SplitN(groupKey, "|", 2)
		if len(parts) != 2 {
			continue
		}
		var tenantID uint
		if _, err := fmt.Sscanf(parts[0], "%d", &tenantID); err != nil || tenantID == 0 {
			continue
		}
		groupCode := parts[1]
		newKey := "channel_group_enabled:" + groupCode
		var existing int64
		if err := tx.Table("system_config_kv").
			Where("tenant_id = ? AND key = ?", tenantID, newKey).
			Count(&existing).Error; err != nil {
			return fmt.Errorf("check channel group state %s: %w", groupKey, err)
		}
		if existing > 0 {
			continue
		}
		value := "0"
		if groupStates[groupKey] {
			value = "1"
		}
		row := model.SystemConfigKV{TenantID: tenantID, Key: newKey, Value: value}
		if err := tx.Create(&row).Error; err != nil {
			return fmt.Errorf("migrate channel group state %s: %w", groupKey, err)
		}
	}
	if err := tx.Exec("DELETE FROM system_config_kv WHERE key LIKE ?", "channel_preset:%").Error; err != nil {
		return fmt.Errorf("delete legacy channel preset states: %w", err)
	}
	return nil
}

func parseLegacyPresetEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "1", "true":
		return true
	default:
		return false
	}
}
