package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/repository"
)

func loadChannelGroupIDByCode(ctx context.Context, groups repository.ChannelGroupRepository) map[string]uint {
	if groups == nil || !groups.Available() {
		return nil
	}
	rows, err := groups.List(ctx, repository.ChannelGroupListOptions{})
	if err != nil {
		return nil
	}
	ids := make(map[string]uint, len(rows))
	for i := range rows {
		code := strings.ToLower(strings.TrimSpace(rows[i].Code))
		if code == "" || rows[i].ID == 0 {
			continue
		}
		ids[code] = rows[i].ID
	}
	return ids
}

func channelIDFromGroupCode(ids map[string]uint, groupCode string) uint {
	if len(ids) == 0 {
		return 0
	}
	code := strings.ToLower(strings.TrimSpace(groupCode))
	if code == "" {
		return 0
	}
	if id, ok := ids[code]; ok {
		return id
	}
	if mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(code); ok {
		return ids[mapped]
	}
	return 0
}
