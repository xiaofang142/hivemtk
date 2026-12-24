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
