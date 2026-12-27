package migrations

import (
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/sourcechannel"
)

func resolveMigrationLegacyGroupCode(code string) (string, bool) {
	trimmed := strings.Trim(strings.TrimSpace(code), "\"'")
	normalized := sourcechannel.Normalize(trimmed)
	if normalized == "" {
		return "", false
	}
	if channelgroup.KnownGroupCode(normalized) {
		return normalized, true
	}
	groupCode := sourcechannel.GroupCode(normalized)
	if groupCode != "" && groupCode != normalized {
		return groupCode, true
	}
	return "", false
}

func migrationLegacyGroupCode(code string) string {
	if mapped, ok := resolveMigrationLegacyGroupCode(code); ok {
		return mapped
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(code)), "sagex") {
		return channelgroup.CodeSageX
	}
	return channelgroup.CodeCustom
}
