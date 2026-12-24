package repository

import (
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"

	"gorm.io/gorm"
)

func applyMessageHubGroupScope(q *gorm.DB, channel string) *gorm.DB {
	normalized := strings.ToLower(strings.TrimSpace(channel))
	groupCode := channelgroup.LegacyChannelGroupCode(normalized)
	if normalized == groupCode {
		return q.Where("(group_code = ? OR (group_code = '' AND platform = ?))", groupCode, normalized)
	}
	return q.Where("((group_code = ? AND platform = ?) OR (group_code = '' AND platform = ?))", groupCode, normalized, normalized)
}

func messageHubGroupScope(channel string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		return applyMessageHubGroupScope(q, channel)
	}
}

func applyMessageHubGroupScopeWithAlias(q *gorm.DB, alias, channel string) *gorm.DB {
	column := func(name string) string {
		if alias == "" {
			return name
		}
		return alias + "." + name
	}
	normalized := strings.ToLower(strings.TrimSpace(channel))
	groupCode := channelgroup.LegacyChannelGroupCode(normalized)
	if normalized == groupCode {
		return q.Where("("+column("group_code")+" = ? OR ("+column("group_code")+" = '' AND "+column("platform")+" = ?))", groupCode, normalized)
	}
	return q.Where("(("+column("group_code")+" = ? AND "+column("platform")+" = ?) OR ("+column("group_code")+" = '' AND "+column("platform")+" = ?))", groupCode, normalized, normalized)
}

func messageHubGroupScopeWithAlias(alias, channel string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		return applyMessageHubGroupScopeWithAlias(q, alias, channel)
	}
}

func legacyColumnGroupScopeSQL(column, channel string) (string, []any) {
	normalized := strings.ToLower(strings.TrimSpace(channel))
	groupCode := channelgroup.LegacyChannelGroupCode(normalized)
	if normalized == groupCode {
		return "(group_code = ? OR (group_code = '' AND " + column + " = ?))", []any{groupCode, normalized}
	}
	return "((group_code = ? AND " + column + " = ?) OR (group_code = '' AND " + column + " = ?))", []any{groupCode, normalized, normalized}
}

func applyLegacyColumnGroupScope(q *gorm.DB, column, channel string) *gorm.DB {
	condition, args := legacyColumnGroupScopeSQL(column, channel)
	return q.Where(condition, args...)
}

func legacyColumnGroupScope(column, channel string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		return applyLegacyColumnGroupScope(q, column, channel)
	}
}

func legacyColumnGroupScopeWithEmpty(column, channel string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		condition, args := legacyColumnGroupScopeSQL(column, channel)
		return q.Where("("+column+" = '' OR "+condition+")", args...)
	}
}

func messageHubGroupScopeSQL(alias, channel string) (string, []any) {
	column := func(name string) string {
		if alias == "" {
			return name
		}
		return alias + "." + name
	}
	normalized := strings.ToLower(strings.TrimSpace(channel))
	groupCode := channelgroup.LegacyChannelGroupCode(normalized)
	if normalized == groupCode {
		return "(" + column("group_code") + " = ? OR (" + column("group_code") + " = '' AND " + column("platform") + " = ?))", []any{groupCode, normalized}
	}
	return "((" + column("group_code") + " = ? AND " + column("platform") + " = ?) OR (" + column("group_code") + " = '' AND " + column("platform") + " = ?))", []any{groupCode, normalized, normalized}
}
