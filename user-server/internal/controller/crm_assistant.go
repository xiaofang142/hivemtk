package controller

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type CRMAssistantController struct {
	assistant  *service.CRMAssistantService
	actions    *service.CRMAssistantActionService
	permission *service.CustomerPermissionService
}

func NewCRMAssistantController(executors ...service.CRMAssistantToolExecutor) *CRMAssistantController {
	assistant := service.NewCRMAssistantService()
	assistant.SetModel(service.NewCRMAssistantLLMModel())
	if len(executors) > 0 && executors[0] != nil {
		assistant.SetExecutor(executors[0])
	} else {
		assistant.SetExecutor(service.NewCRMAssistantReadOnlyExecutor())
	}
	assistant.SetAudit(service.NewCRMAssistantOperationAudit())
	return &CRMAssistantController{
		assistant:  assistant,
		actions:    service.NewCRMAssistantActionService(),
		permission: service.NewCustomerPermissionService(),
	}
}

func (ctrl *CRMAssistantController) scope(c *gin.Context, sessionID string) (service.CRMAssistantScope, bool) {
	tid, ok := channelTenantID(c)
	if !ok {
		return service.CRMAssistantScope{}, false
	}
	uid := getUserIDFromContext(c)
	if uid == 0 {
		response.Error(c, http.StatusUnauthorized, "未登录或无权访问")
		return service.CRMAssistantScope{}, false
	}
	scope, err := ctrl.permission.Resolve(c.Request.Context(), uid)
	if err != nil {
		response.Error(c, http.StatusForbidden, response.ErrPermissionDenied)
		return service.CRMAssistantScope{}, false
	}
	scope.OperatorName = c.GetString("username")
	if strings.TrimSpace(sessionID) == "" {
		sessionID = "sess_" + strings.ReplaceAll(time.Now().UTC().Format("20060102150405.000000000"), ".", "_")
	}
	return service.CRMAssistantScope{
		TenantID: tid, EmployeeID: uid, SessionID: sessionID, CustomerDataScope: scope,
	}, true
}

type crmAssistantAskRequest struct {
	Question  string                         `json:"question"`
	SessionID string                         `json:"session_id"`
	ToolCalls []service.CRMAssistantToolCall `json:"tool_calls"`
}

func (ctrl *CRMAssistantController) Ask(c *gin.Context) {
	var req crmAssistantAskRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Question) == "" {
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	scope, ok := ctrl.scope(c, req.SessionID)
	if !ok {
		return
	}
	calls := req.ToolCalls
	if len(calls) == 0 {
		calls = service.PlanCRMAssistantToolCalls(req.Question)
		if len(calls) == 0 {
			calls = []service.CRMAssistantToolCall{{Name: "crm.query_customer"}, {Name: "crm.query_followup"}}
		}
	}
	answer, err := ctrl.assistant.Ask(c.Request.Context(), scope, req.Question, calls)
	if err != nil {
		if errors.Is(err, service.ErrAssistantForbidden) {
			response.Error(c, http.StatusForbidden, response.ErrPermissionDenied)
			return
		}
		response.ErrorFromDB(c, err, "助手请求失败")
		return
	}
	response.Success(c, answer, "ok")
}

func (ctrl *CRMAssistantController) ConfirmAction(c *gin.Context) {
	var input service.CRMAssistantActionConfirmInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	scope, ok := ctrl.scope(c, input.SessionID)
	if !ok {
		return
	}
	result, err := ctrl.actions.Confirm(c.Request.Context(), scope, input)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrAssistantForbidden), errors.Is(err, service.ErrFollowupForbidden), errors.Is(err, service.ErrCRMActionOwnerForbidden):
			response.Error(c, http.StatusForbidden, response.ErrPermissionDenied)
		case errors.Is(err, service.ErrAssistantActionInvalid), errors.Is(err, service.ErrAssistantActionNoEvidence):
			response.Error(c, http.StatusBadRequest, crmAssistantActionErrorMessage(err))
		case errors.Is(err, service.ErrAssistantActionExpired):
			response.Error(c, http.StatusGone, crmAssistantActionErrorMessage(err))
		case errors.Is(err, service.ErrAssistantVersionConflict), errors.Is(err, service.ErrFollowupInvalid):
			response.Error(c, http.StatusConflict, crmAssistantActionErrorMessage(err))
		default:
			response.ErrorFromDB(c, err, "确认行动清单失败")
		}
		return
	}
	response.Success(c, result, "ok")
}

func crmAssistantActionErrorMessage(err error) string {
	if errors.Is(err, service.ErrAssistantActionInvalid) || errors.Is(err, service.ErrAssistantActionNoEvidence) {
		return response.ErrInvalidParams
	}
	return response.ErrBusinessError
}
