package bridge

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/pkg/channelbus"
)

func (h *BridgeIngestHandler) handleGatewayHeartbeat(c *gin.Context, req *UnifiedChannelGatewayRequest) {
	_, identified := BridgeIdentityFromContext(c)
	if !identified && strings.TrimSpace(req.Channel) == "" && strings.TrimSpace(req.AccountID) == "" && strings.TrimSpace(c.GetHeader("X-Channel-Identify-Code")) == "" {
		c.JSON(http.StatusOK, gin.H{"schema_version": channelbus.SchemaVersion, "status": "ok", "action": "heartbeat", "online": false})
		return
	}
	channel, accountID, err := gatewayReportIdentity(c, req.Channel, req.AccountID)
	if err != nil {
		writeBridgeTenantError(c, err)
		return
	}
	if _, err = bindBridgeTenant(c, channel, accountID); err != nil {
		writeBridgeTenantError(c, err)
		return
	}
	channel, accountID, err = gatewayReportIdentity(c, channel, accountID)
	if err != nil {
		writeBridgeTenantError(c, err)
		return
	}
	if channel == "" || accountID == "" {
		writeBridgeTenantError(c, ErrBridgeTenantUnresolved)
		return
	}
	if err = touchBridgeAccountOnline(c.Request.Context(), channel, accountID); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"schema_version": channelbus.SchemaVersion, "status": "error", "message": "online state unavailable"})
		return
	}
	result := gin.H{"schema_version": channelbus.SchemaVersion, "status": "ok", "action": "heartbeat", "online": true}
	if identity, verified := BridgeIdentityFromContext(c); verified && identity.TenantID != 0 {
		result["identity"] = gin.H{
			"tenant_id":  strconv.FormatUint(uint64(identity.TenantID), 10),
			"channel":    channel,
			"account_id": accountID,
		}
	}
	c.JSON(http.StatusOK, result)
}
