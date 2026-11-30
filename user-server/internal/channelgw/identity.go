package channelgw

// BoundIdentity 是请求级绑定后的权威账号身份（租户 + 规范渠道 + 账号行 ID）。
//
// 历史来源：原先是 channelgw WS 传输的 register 帧绑定结果。WS 传输已移除
// （四条入站链路统一走 HTTP，出站统一走 outbox 轮询），但 bridge 包的
// BridgeTenantForRequest / BridgeRequestIdentity 仍返回本类型作为
// 「识别码已证明的账号身份」的载体，因此保留。
//
// 语义不变：AccountID 是 channel_accounts.id 的十进制串，是落库与认领的唯一键；
// AccountRef 是调用方自报、经绑定器验证指向同一账号行的原文，两者不一致时
// 调用方应拒绝而不是采信任意一方。
type BoundIdentity struct {
	TenantID uint
	// Channel 是 NormalizeChannel 之后的规范渠道名。
	Channel string
	// AccountID 是内部账号行 ID 的十进制串（唯一认领键）。
	AccountID string
	// AccountRef 是自报、并经绑定器验证指向同一账号行的原文。
	AccountRef string
}
