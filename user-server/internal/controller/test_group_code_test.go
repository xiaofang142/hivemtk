package controller

import "hivemtk-user/internal/pkg/sourcechannel"

func testGroupCode(raw string) string {
	return sourcechannel.GroupCode(raw)
}
