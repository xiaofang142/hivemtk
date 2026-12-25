package repository

import (
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/sourcechannel"

	"gorm.io/gorm"
)

func sourceChannelMessageHubGroupCode(raw string) string {
	return channelgroup.LegacyChannelGroupCode(sourcechannel.Normalize(raw))
}

func sourceChannelMessageHubGroupScope(raw string) func(*gorm.DB) *gorm.DB {
	return func(query *gorm.DB) *gorm.DB {
		return query.Where("group_code = ?", sourceChannelMessageHubGroupCode(raw))
	}
}

func sourceChannelMessageHubGroupScopeSQLWithAlias(alias, raw string) (string, []any) {
	return scopedColumn(alias, "group_code") + " = ?", []any{sourceChannelMessageHubGroupCode(raw)}
}
