package channelgw

// BoundIdentity 是请求级绑定后的权威账号身份（租户 + 规范渠道 + 账号行 ID）。
//
// bridge 包的 BridgeTenantForRequest / BridgeRequestIdentity 返回本类型，作为
// “识别码已证明的账号身份”的载体。
//
// 语义：AccountID 是 channel_accounts.id 的十进制串，是落库与认领的唯一键；
// AccountRef 是调用方自报、经绑定器验证指向同一账号行的原文，两者不一致时
// 调用方应拒绝而不是采信任意一方。
type BoundIdentity struct {
	TenantID uint
	// Channel 是 NormalizeChannel 之后的规范渠道名。
	Channel   string
	GroupCode string
	// AccountID 是内部账号行 ID 的十进制串（唯一认领键）。
	AccountID string
	// AccountRef 是自报、并经绑定器验证指向同一账号行的原文。
	AccountRef string
}
