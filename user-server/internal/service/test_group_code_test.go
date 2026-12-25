package service

import "hivemtk-user/internal/pkg/sourcechannel"

func canonicalTestGroupCode(raw string) string {
	return sourcechannel.GroupCode(raw)
}
