package controller

import (
	"errors"
	"net/http"
	"strconv"

	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SecurityAuditController struct {
	svc *service.SecurityAuditService
}

func NewSecurityAuditController(svc *service.SecurityAuditService) *SecurityAuditController {
	return &SecurityAuditController{svc: svc}
}

type runAuditReq struct {
	AuditName string `json:"audit_name"`
}

// @Summary GET /api/security/audit/list
// @Tags      security-audit
// @Router    /api/security/audit/list [get]
func (c *SecurityAuditController) ListSecurityAudits(ctx *gin.Context) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("page_size", "10"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 10
	}

	if cursor, limit, useCursor := utils.ParseCursorParams(ctx, pageSize); useCursor {
		list, total, nextCursor, err := c.svc.ListAuditsKeyset(ctx.Request.Context(), cursor, limit, ctx.Query("start_date"), ctx.Query("end_date"))
		if err != nil {
			if errors.Is(err, service.ErrSecurityAuditDateRange) {
				response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
				return
			}
			response.ErrorWithBusinessCode(ctx, bizerr.CodeInternal, "获取审计列表失败", gin.H{})
			return
		}
		response.Success(ctx, gin.H{
			"list":        list,
			"total":       total,
			"page_size":   limit,
			"next_cursor": nextCursor,
		}, "ok")
		return
	}

	list, total, err := c.svc.ListAudits(ctx.Request.Context(), page, pageSize, ctx.Query("start_date"), ctx.Query("end_date"))
	if err != nil {
		if errors.Is(err, service.ErrSecurityAuditDateRange) {
			response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
			return
		}
		response.ErrorWithBusinessCode(ctx, bizerr.CodeInternal, "获取审计列表失败", gin.H{})
		return
	}
	response.SuccessWithPage(ctx, list, int64(page), int64(pageSize), total)
}

// @Summary POST /api/security/audit
// @Tags      security-audit
// @Router    /api/security/audit [post]
func (c *SecurityAuditController) RunSecurityAudit(ctx *gin.Context) {
	var req runAuditReq
	_ = ctx.ShouldBindJSON(&req)
	audit, err := c.svc.RunAudit(ctx.Request.Context(), req.AuditName)
	if err != nil {
		response.ErrorWithBusinessCode(ctx, bizerr.CodeInternal, "执行审计失败", gin.H{})
		return
	}
	response.Success(ctx, audit, "ok")
}

// @Summary      无效的审计ID
// @Tags      security-audit
// @Router    /api/security/audit/{id} [get]
func (c *SecurityAuditController) GetSecurityAudit(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil {
		response.ErrorWithBusinessCode(ctx, bizerr.CodeParamInvalid, "无效的审计ID", gin.H{})
		return
	}
	audit, err := c.svc.GetAuditDetail(ctx.Request.Context(), uint(id))
	if err != nil {
		response.ErrorWithBusinessCode(ctx, bizerr.CodeNotFound, "审计记录不存在", gin.H{})
		return
	}
	response.Success(ctx, audit, "ok")
}
