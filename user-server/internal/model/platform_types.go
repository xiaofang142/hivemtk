package model

// Platform 平台类型
type Platform string

const (
	PlatformDouyin      = "douyin"
	PlatformKuaishou    = "kuaishou"
	PlatformXiaohongshu = "xiaohongshu"
	PlatformXianyu      = "xianyu"
	PlatformTiktok      = "tiktok"
	PlatformWeChat      = "wechat"
	PlatformWeb         = "web"
	PlatformWebEmbed    = "web_embed"
)

// MessageType 消息类型
type MessageType string

const (
	MessageTypeText  MessageType = "text"
	MessageTypeImage MessageType = "image"
	MessageTypeVideo MessageType = "video"
	MessageTypeAudio MessageType = "audio"
	MessageTypeFile  MessageType = "file"
	MessageTypeCard  MessageType = "card"
)

// KnowledgeHit 知识库命中结果
type KnowledgeHit struct {
	ID         uint    `json:"id"`
	Title      string  `json:"title"`
	Content    string  `json:"content"`
	Score      float64 `json:"score"`
	Source     string  `json:"source"`
	CategoryID uint    `json:"category_id"`
}
