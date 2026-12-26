package channelgw

import (
	"hivemtk-user/internal/pkg/sourcechannel"
)

// NormalizeChannel 把历史别名归一为协议 canonical 渠道名。
// 未登记的别名原样返回（小写化），调用方仍需用注册表 / 直连集合做准入判断。
func NormalizeChannel(ch string) string {
	return sourcechannel.Normalize(ch)
}

// IsKnownChannel 判断归一后的名字是否属于统一总线的已知渠道集合：
// 桥接渠道来自 Default 注册表，服务端直连渠道来自 DirectMineChannels。
func IsKnownChannel(ch string) bool {
	v := NormalizeChannel(ch)
	if Default.IsChannel(v) {
		return true
	}
	for _, name := range DirectMineChannels {
		if v == name {
			return true
		}
	}
	return false
}
