package repository

import (
	"strings"

	"hivemtk-user/internal/pkg/sourcechannel"

	"gorm.io/gorm"
)

func resolvedGroupCode(channel string) string {
	return sourcechannel.GroupCode(channel)
}

func knownOrStoredGroupCode(channel string) string {
	return storedGroupCode(channel)
}

func scopedColumn(alias, name string) string {
	if alias == "" {
		return name
	}
	return alias + "." + name
}

func applyGroupCodeScope(q *gorm.DB, channel string) *gorm.DB {
	return q.Where("group_code = ?", knownOrStoredGroupCode(channel))
}

func groupCodeScope(channel string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		return applyGroupCodeScope(q, channel)
	}
}

func applyGroupCodeScopeWithAlias(q *gorm.DB, alias, channel string) *gorm.DB {
	return q.Where(scopedColumn(alias, "group_code")+" = ?", knownOrStoredGroupCode(channel))
}

func groupCodeScopeWithAlias(alias, channel string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		return applyGroupCodeScopeWithAlias(q, alias, channel)
	}
}

func groupCodeScopeSQL(channel string) (string, []any) {
	return "group_code = ?", []any{knownOrStoredGroupCode(channel)}
}

func groupCodeScopeSQLWithAlias(alias, channel string) (string, []any) {
	return scopedColumn(alias, "group_code") + " = ?", []any{knownOrStoredGroupCode(channel)}
}

func groupCodeScopeWithEmpty(channel string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		return q.Where("(group_code = '' OR group_code = ?)", knownOrStoredGroupCode(channel))
	}
}

func resolvedIntegrationGroupCode(platform string) string {
	return strings.ToLower(strings.TrimSpace(platform))
}

func integrationGroupCodeScope(platform string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		return q.Where("group_code = ?", resolvedIntegrationGroupCode(platform))
	}
}

func integrationGroupCodeScopeSQLWithAlias(alias, platform string) (string, []any) {
	return scopedColumn(alias, "group_code") + " = ?", []any{resolvedIntegrationGroupCode(platform)}
}
