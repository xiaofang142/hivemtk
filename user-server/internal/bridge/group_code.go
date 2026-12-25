package bridge

import "hivemtk-user/internal/channelgw"

func bridgeGroupCode(channel string) string {
	return channelgw.Default.GroupCodeOf(channel)
}
