package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type FollowupRecordController struct {
	svc *service.FollowupRecordService
}

func NewFollowupRecordController(runtime ...*service.FollowUpService) *FollowupRecordController {
	return &FollowupRecordController{svc: service.NewFollowupRecordService(runtime...)}
}

func (ctrl *FollowupRecordController) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group("/followup-records")
	g.POST("", ctrl.Create)
	g.GET("", ctrl.List)
	g.GET("/options", ctrl.Options)
	g.GET("/:id", ctrl.Get)
	g.PUT("/:id", ctrl.Update)
	r.POST("/followups", ctrl.Schedule)
	r.PUT("/followups/:id/due", ctrl.Reschedule)
}

func (ctrl *FollowupRecordController) followupScope(c *gin.Context) service.CustomerDataScope {
	uid := getUserIDFromContext(c)
	if uid == 0 {
		id, _ := strconv.ParseUint(c.GetString("user_id"), 10, strconv.IntSize)
		uid = uint(id)
	}
	scope := ctrl.svc.Scope(c.Request.Context(), uid)
	scope.OperatorName = c.GetString("username")
	return scope
}

func followupError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrFollowupForbidden), errors.Is(err, service.ErrFollowUpForbidden):
		response.Error(c, http.StatusForbidden, response.ErrPermissionDenied)
	case errors.Is(err, service.ErrFollowupInvalid):
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
	case errors.Is(err, service.ErrFollowupProcessed):
		response.Error(c, http.StatusConflict, "提醒已处理")
	default:
		response.ErrorFromDB(c, err, response.ErrBusinessError)
	}
}

type followupRecordInput struct {
	model.FollowupRecord
	Opportunity json.RawMessage `json:"opportunity_id"`
}

func (input *followupRecordInput) bind(c *gin.Context) bool {
	if c.ShouldBindJSON(input) != nil {
		return false
	}
	if len(input.Opportunity) == 0 || string(input.Opportunity) == "null" {
		return true
	}
	if input.Opportunity[0] != '"' {
		return json.Unmarshal(input.Opportunity, &input.OpportunityID) == nil
	}
	var id string
	if json.Unmarshal(input.Opportunity, &id) != nil || input.OpportunityRef != "" && input.OpportunityRef != id {
		return false
	}
	input.OpportunityRef = id
	return true
}

func (ctrl *FollowupRecordController) Create(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	scope := ctrl.followupScope(c)
	var input followupRecordInput
	if !input.bind(c) {
		service.RecordCRMAction(c.Request.Context(), scope, "create", "followup_record", "", false, "创建跟进记录")
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	if input.OwnerID == 0 {
		input.OwnerID = scope.UserID
	}
	err := ctrl.svc.CreateScoped(c.Request.Context(), scope, &input.FollowupRecord)
	service.RecordCRMAction(c.Request.Context(), scope, "create", "followup_record", input.RecordID, err == nil, "创建跟进记录")
	if err != nil {
		followupError(c, err)
		return
	}
	response.Success(c, input.FollowupRecord, "创建成功")
}

func (ctrl *FollowupRecordController) List(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	ownerID, err := strconv.ParseUint(c.DefaultQuery("owner_id", "0"), 10, strconv.IntSize)
	if err != nil || page <= 0 || pageSize <= 0 || pageSize > 100 {
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	items, total, err := ctrl.svc.ListScoped(c.Request.Context(), ctrl.followupScope(c), c.Query("customer_id"), c.Query("reminder_id"), uint(ownerID), page, pageSize)
	if err != nil {
		followupError(c, err)
		return
	}
	response.SuccessWithPage(c, items, int64(page), int64(pageSize), total)
}

func (ctrl *FollowupRecordController) Options(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	choices, err := ctrl.svc.Options(c.Request.Context(), ctrl.followupScope(c), c.Query("customer_id"), c.Query("source_account_id"))
	if err != nil {
		followupError(c, err)
		return
	}
	response.Success(c, choices, "ok")
}

func (ctrl *FollowupRecordController) Get(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	rec, err := ctrl.svc.GetScoped(c.Request.Context(), ctrl.followupScope(c), c.Param("id"))
	if err != nil {
		followupError(c, err)
		return
	}
	response.Success(c, rec, "ok")
}

func (ctrl *FollowupRecordController) Update(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	scope := ctrl.followupScope(c)
	var input followupRecordInput
	if !input.bind(c) {
		service.RecordCRMAction(c.Request.Context(), scope, "update", "followup_record", c.Param("id"), false, "修改跟进记录")
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	input.RecordID = c.Param("id")
	err := ctrl.svc.UpdateScoped(c.Request.Context(), scope, &input.FollowupRecord)
	service.RecordCRMAction(c.Request.Context(), scope, "update", "followup_record", input.RecordID, err == nil, "修改跟进记录")
	if err != nil {
		followupError(c, err)
		return
	}
	response.Success(c, input.FollowupRecord, "更新成功")
}

func (ctrl *FollowupRecordController) Schedule(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	var input struct {
		CustomerID      string    `json:"customer_id" binding:"required"`
		SourceAccountID string    `json:"source_account_id"`
		OwnerID         uint      `json:"owner_id"`
		Title           string    `json:"title" binding:"required"`
		DueAt           time.Time `json:"due_at" binding:"required"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	scope := ctrl.followupScope(c)
	if input.OwnerID == 0 {
		input.OwnerID = scope.UserID
	}
	plan, err := ctrl.svc.ScheduleScoped(c.Request.Context(), scope, input.CustomerID, input.SourceAccountID, input.OwnerID, input.Title, input.DueAt)
	id := ""
	if plan != nil {
		id = plan.ID
	}
	service.RecordCRMAction(c.Request.Context(), scope, "schedule", "followup_reminder", id, err == nil, "设置跟进计划")
	if err != nil {
		followupError(c, err)
		return
	}
	response.Success(c, plan, "ok")
}

func (ctrl *FollowupRecordController) Reschedule(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	var input struct {
		DueAt time.Time `json:"due_at" binding:"required"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	scope := ctrl.followupScope(c)
	err := ctrl.svc.RescheduleScoped(c.Request.Context(), scope, c.Param("id"), input.DueAt)
	service.RecordCRMAction(c.Request.Context(), scope, "reschedule", "followup_reminder", c.Param("id"), err == nil, "改期跟进计划")
	if err != nil {
		followupError(c, err)
		return
	}
	response.Success(c, gin.H{"id": c.Param("id"), "due_at": input.DueAt}, "ok")
}
