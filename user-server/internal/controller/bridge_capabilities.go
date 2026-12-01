package controller

import (
	"net/http"

	"hivemtk-user/internal/service"

	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// BridgeCapabilitiesController 桥接通道能力查询端点。
//
// 五层架构：router 只做 URL → controller 映射，本 controller 只读配置。
//
// 下行只有一条通道：GET /api/channelbus/outbox 轮询 + POST /outbox/ack。
//
// 字段：
//   - poll_interval_ms: 下行轮询间隔
//   - patrol_unread_first_channels: 参数中心下发的巡检未读优先渠道清单
//   - follow_user_enabled / follow_user_channels: 自动关注策略
type BridgeCapabilitiesController struct{}

// NewBridgeCapabilitiesController 创建桥接能力 controller。
func NewBridgeCapabilitiesController() *BridgeCapabilitiesController {
	return &BridgeCapabilitiesController{}
}

// @Summary      查询桥接通道能力清单
// @Tags      bridge-capabilities
// @Router    /api/channelbus/capabilities [get]
// GetCapabilities GET /api/channelbus/capabilities。
//
// 响应体：
//
//	{
//	  "poll_interval_ms": 1500,
//	  "patrol_unread_first_channels": ["douyin","tiktok","xianyu","kuaishou"],
//	  "follow_user_enabled":          false,
//	  "follow_user_channels":         ["douyin","tiktok","bilibili"]
//	}
//
// 用 response.Envelope 直写裸 schema 而非 response.Success：此端点被前端桥接模块调用，
// 期望稳定的 schema（key 名 + 类型不变），不应受 response 包装层 locale/i18n 影响。
func (c *BridgeCapabilitiesController) GetCapabilities(ctx *gin.Context) {
	response.Envelope(ctx, http.StatusOK, gin.H{
		"poll_interval_ms": 1500,
		// 巡检未读优先渠道清单。清单外渠道（或不认识该字段的扩展）保持现行行为。
		"patrol_unread_first_channels": service.PatrolUnreadFirstChannels(ctx.Request.Context()),
		// followUser 自动关注配置。默认 false（参数中心 bridge/follow_user_enabled）；
		// false 时扩展对 follow_user 动作行一律跳过收口
		// （fail-safe：不可逆写动作缺字段/拉取失败=不执行）。
		"follow_user_enabled":  service.FollowUserEnabled(ctx.Request.Context()),
		"follow_user_channels": service.FollowUserChannels(ctx.Request.Context()),
	})
}
