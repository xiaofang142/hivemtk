package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type AgentQualityReviewController struct {
	service *service.AgentQualityReviewService
}

func NewAgentQualityReviewController(reviewService *service.AgentQualityReviewService) *AgentQualityReviewController {
	return &AgentQualityReviewController{service: reviewService}
}

type agentQualityVerdictRequest struct {
	AccountID       uint                                  `json:"account_id"`
	Round           int                                   `json:"round"`
	ReviewRound     int                                   `json:"review_round"`
	Version         uint                                  `json:"version"`
	ExpectedVersion uint                                  `json:"expected_version"`
	Verdict         string                                `json:"verdict"`
	ReasonCode      string                                `json:"reason_code"`
	Dimensions      map[string]model.AgentReviewDimension `json:"dimensions"`
	EvidenceRefs    []string                              `json:"evidence_refs"`
	LeadDemands     []model.AgentReviewLeadDemand         `json:"lead_items"`
	RequestID       string                                `json:"request_id"`
}

func parseAgentQualityReviewUint(raw string) (uint, bool) {
	value, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, false
	}
	return uint(value), true
}

func (c *AgentQualityReviewController) List(ctx *gin.Context) {
	query := service.AgentQualityReviewQuery{
		Module: strings.TrimSpace(ctx.Query("module")),
		Layer:  strings.TrimSpace(ctx.Query("layer")),
		Kind:   strings.TrimSpace(ctx.Query("kind")),
		Status: strings.TrimSpace(ctx.Query("status")),
		Reason: strings.TrimSpace(ctx.Query("reason")),
	}
	if raw := strings.TrimSpace(ctx.Query("account_id")); raw != "" {
		accountID, ok := parseAgentQualityReviewUint(raw)
		if !ok || accountID == 0 {
			response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
			return
		}
		query.AccountID = accountID
	}
	if raw := strings.TrimSpace(ctx.Query("cursor")); raw != "" {
		cursor, ok := parseAgentQualityReviewUint(raw)
		if !ok {
			response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
			return
		}
		query.Cursor = cursor
	}
	if raw := strings.TrimSpace(ctx.Query("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
			return
		}
		query.Limit = limit
	}
	result, err := c.service.ListReviews(ctx.Request.Context(), getUserIDFromContext(ctx), query)
	if err != nil {
		writeAgentQualityReviewError(ctx, err, "获取复核列表失败")
		return
	}
	response.Success(ctx, result, "ok")
}

func (c *AgentQualityReviewController) CreateVerdict(ctx *gin.Context) {
	reviewID, ok := parseAgentQualityReviewUint(ctx.Param("id"))
	if !ok || reviewID == 0 {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	var request agentQualityVerdictRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	round := request.Round
	if round == 0 {
		round = request.ReviewRound
	}
	expectedVersion := request.ExpectedVersion
	if expectedVersion == 0 {
		expectedVersion = request.Version
	}
	input := service.AgentQualityVerdictInput{
		ReviewID: reviewID, AccountID: request.AccountID, Round: round,
		ExpectedVersion: expectedVersion, Verdict: request.Verdict,
		ReasonCode: request.ReasonCode, Dimensions: request.Dimensions,
		EvidenceRefs: request.EvidenceRefs, LeadDemands: request.LeadDemands,
		RequestID: request.RequestID,
	}
	result, err := c.service.SubmitVerdict(ctx.Request.Context(), getUserIDFromContext(ctx), input)
	if err != nil {
		writeAgentQualityReviewError(ctx, err, "提交复核结论失败")
		return
	}
	response.Success(ctx, result, "ok")
}

func writeAgentQualityReviewError(ctx *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrAgentQualityReviewInvalid):
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
	case errors.Is(err, service.ErrAgentQualityReviewForbidden), errors.Is(err, service.ErrAgentQualityReviewSelf), errors.Is(err, service.ErrAgentQualityReviewEvidence):
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
	case errors.Is(err, service.ErrAgentQualityReviewNotFound):
		response.Error(ctx, http.StatusNotFound, response.ErrResourceNotFound)
	case errors.Is(err, service.ErrAgentQualityReviewConflict):
		response.Error(ctx, http.StatusConflict, "复核版本已更新，请重新加载")
	case errors.Is(err, service.ErrAgentQualityReviewRequestConflict):
		response.Error(ctx, http.StatusConflict, "请求 ID 已用于不同内容")
	default:
		response.ErrorFromDB(ctx, err, fallback)
	}
}
