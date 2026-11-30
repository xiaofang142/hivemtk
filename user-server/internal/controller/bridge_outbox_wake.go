package controller

import (
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/bridge"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type BridgeOutboxWakeController struct {
	broker *service.BridgeOutboxWakeBroker
}

func NewBridgeOutboxWakeController(broker *service.BridgeOutboxWakeBroker) *BridgeOutboxWakeController {
	return &BridgeOutboxWakeController{broker: broker}
}

func (c *BridgeOutboxWakeController) Stream(ctx *gin.Context) {
	if c == nil || c.broker == nil {
		response.Envelope(ctx, http.StatusServiceUnavailable, gin.H{"status": "error"})
		return
	}
	channel := bridge.NormalizeBridgeChannel(ctx.Query("channel"))
	accountID := ctx.Query("account_id")
	invalidAccount := accountID == "" || accountID == "default" || len(accountID) > 100 || strings.TrimSpace(accountID) != accountID
	if !bridge.IsBridgeChannel(channel) || invalidAccount || strings.IndexFunc(accountID, unicode.IsControl) >= 0 {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{"status": "error", "message": "bridge account scope required"})
		return
	}
	boundCtx, identity, err := bridge.BridgeTenantForRequest(ctx.Request, channel, accountID)
	if err != nil {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{"status": "error", "message": "bridge tenant scope unavailable"})
		return
	}
	// wake 的订阅键必须与出站认领键完全一致（channel_accounts 行 ID）。
	// 桥接扩展自报的 account_id 常是平台账号（抖音 secUid、QQ 号等），不能直接
	// 当订阅键：这里统一收敛为识别码解析出的规范账号行。若自报值指向同租户
	// 另一个账号行，BridgeTenantForRequest 已返回 ErrBridgeAccountMismatch，
	// 不会走到这里；未命中任何账号行的平台标识只作提示。
	if identity != nil {
		if identity.AccountID == "" {
			response.Envelope(ctx, http.StatusBadRequest, gin.H{"status": "error", "message": "bridge account scope unavailable"})
			return
		}
		accountID = identity.AccountID
		if canonical := bridge.NormalizeBridgeChannel(identity.Channel); canonical != "" {
			channel = canonical
		}
	} else if tenant.IsMultiTenant() {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{"status": "error", "message": "bridge tenant scope unavailable"})
		return
	}
	if _, bound := tenant.FromContext(boundCtx); !bound && !tenant.IsMultiTenant() {
		boundCtx = tenant.ContextWithDefault(boundCtx)
	}
	err = c.broker.Stream(boundCtx, channel, accountID, ctx.Writer, 15*time.Second, 5*time.Minute)
	if err != nil && !ctx.Writer.Written() {
		response.Envelope(ctx, http.StatusServiceUnavailable, gin.H{"status": "error", "message": "outbox wake unavailable"})
	}
}
