package controller

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/bridge"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type BridgeOutboundCommitService interface {
	CommitOutboundClaim(context.Context, string, string, dto.BridgeOutboundClaim) error
}

type BridgeOutboundController struct {
	svc BridgeOutboundCommitService
}

func NewBridgeOutboundController(svc BridgeOutboundCommitService) *BridgeOutboundController {
	return &BridgeOutboundController{svc: svc}
}

func (c *BridgeOutboundController) Commit(ctx *gin.Context) {
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, 1<<20)
	var req dto.BridgeOutboundCommitRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	if req.V != dto.BridgeOutboundProtocol {
		response.Error(ctx, http.StatusUpgradeRequired, response.ErrInvalidParams)
		return
	}
	bound, identity, err := bridge.BridgeRequestIdentity(ctx.Request, ctx.Query("channel"), ctx.Query("account_id"))
	if err != nil || identity == nil {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return
	}
	bound = tenant.WithTenantID(bound, identity.TenantID)
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, response.ErrBusinessError)
		return
	}
	err = c.svc.CommitOutboundClaim(bound, identity.Channel, identity.AccountID, req.BridgeOutboundClaim)
	if err != nil {
		var denied interface{ CapabilityReasonCode() string }
		switch {
		case errors.Is(err, service.ErrOutboundClaimInvalid):
			response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		case errors.Is(err, service.ErrOutboundClaimRejected):
			response.Error(ctx, http.StatusConflict, response.ErrBusinessError)
		case errors.As(err, &denied):
			response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		default:
			logger.Ctx(bound).Error().Err(err).Msg("outbound commit permission failed")
			response.Error(ctx, http.StatusInternalServerError, response.ErrBusinessError)
		}
		return
	}
	response.Success(ctx, dto.BridgeOutboundCommitResponse{Granted: true}, "ok")
}
