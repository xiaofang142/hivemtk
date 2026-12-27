package repository

import (
	"strings"

	"hivemtk-user/internal/pkg/sourcechannel"

	"gorm.io/gorm"
)

func storedGroupCode(channel string) string {
	if resolved := sourcechannel.GroupCode(channel); resolved != "" {
		return resolved
	}
	return strings.ToLower(strings.TrimSpace(channel))
}

func sourceChannelMessageHubGroupCode(raw string) string {
	return storedGroupCode(raw)
}

func sourceChannelMessageHubGroupScope(raw string) func(*gorm.DB) *gorm.DB {
	return func(query *gorm.DB) *gorm.DB {
		return query.Where("group_code = ?", sourceChannelMessageHubGroupCode(raw))
	}
}

func sourceChannelMessageHubGroupScopeSQLWithAlias(alias, raw string) (string, []any) {
	return scopedColumn(alias, "group_code") + " = ?", []any{sourceChannelMessageHubGroupCode(raw)}
}
