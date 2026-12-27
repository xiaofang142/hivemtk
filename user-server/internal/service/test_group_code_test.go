package service

import (
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/sourcechannel"
)

func canonicalTestGroupCode(raw string) string {
	if resolved := sourcechannel.GroupCode(raw); resolved != "" {
		return resolved
	}
	return channelgroup.Normalize(raw)
}
