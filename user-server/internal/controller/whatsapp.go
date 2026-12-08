package controller

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type WhatsappController struct {
	svc *service.WhatsappService
}

// GetService 返回内部服务，用于其他控制器集成
func (c *WhatsappController) GetService() *service.WhatsappService {
	return c.svc
}

// NewWhatsappController 创建 WhatsApp 控制器（服务由装配点注入）
func NewWhatsappController(svc *service.WhatsappService) *WhatsappController {
	return &WhatsappController{svc: svc}
}

// @Summary GET /api/whatsapp/accounts
// @Tags      whatsapp
// @Router    /api/whatsapp/accounts [get]
// Accounts
func (c *WhatsappController) ListAccounts(ctx *gin.Context) {
	list, err := c.svc.ListAccounts(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取账号列表失败")
		return
	}
	response.Success(ctx, list, "获取账号列表成功")
}

type createAccountReq struct {
	Name   string `json:"name"`
	Remark string `json:"remark"`
}

// @Summary POST /api/whatsapp/accounts
// @Tags      whatsapp
// @Router    /api/whatsapp/accounts [post]
func (c *WhatsappController) CreateAccount(ctx *gin.Context) {
	var req createAccountReq
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, 400, "参数错误", err.Error())
		return
	}
	acc, err := c.svc.CreateAccount(ctx.Request.Context(), req.Name, req.Remark)
	if err != nil {
		response.ErrorFromDB(ctx, err, "创建账号失败")
		return
	}
	response.Success(ctx, acc, "创建账号成功")
}

// @Summary POST /api/whatsapp/accounts/{id}/login/start
// @Tags      whatsapp
// @Router    /api/whatsapp/accounts/{id}/login/start [post]
// Login
func (c *WhatsappController) StartLogin(ctx *gin.Context) {
	idStr := ctx.Param("id")
	accID, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(ctx, 400, "账号ID错误", err.Error())
		return
	}
	_, err = c.svc.StartLogin(ctx.Request.Context(), accID, 20*time.Second)
	// 个人版扫码登录已下线，服务恒返回退役错误；不再保留不可达的扫码成功分支。
	if errors.Is(err, service.ErrWhatsAppProviderUnsupported) {
		response.ErrorWithCode(ctx, utils.ErrorCodeWhatsappLoginRetired, http.StatusGone, err.Error())
		return
	}
	response.ErrorFromDB(ctx, err, "启动登录失败")
}

// @Summary GET /api/whatsapp/accounts/{id}/login/status
// @Tags      whatsapp
// @Router    /api/whatsapp/accounts/{id}/login/status [get]
func (c *WhatsappController) LoginStatus(ctx *gin.Context) {
	idStr := ctx.Param("id")
	accID, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(ctx, 400, "账号ID错误", err.Error())
		return
	}
	loggedIn, err := c.svc.LoginStatus(ctx.Request.Context(), accID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取登录状态失败")
		return
	}
	qr, _ := c.svc.GetLoginQR(ctx.Request.Context(), accID)
	response.Success(ctx, gin.H{"logged_in": loggedIn, "qr": qr}, "登录状态获取成功")
}

type createDraftReq struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

// @Summary GET /api/whatsapp/drafts
// @Tags      whatsapp
// @Router    /api/whatsapp/drafts [get]
// ListDrafts 分页口径与前端 page-sizes [10,20,50] 对齐：缺省 10、上限 50，
// 返回 {list,total} 形态（前端 load() 双形态兼容已就位，S-31）。
func (c *WhatsappController) ListDrafts(ctx *gin.Context) {
	page, pageSize := normalizeWhatsappPaging(ctx)
	list, total, err := c.svc.ListDrafts(ctx.Request.Context(), page, pageSize, ctx.Query("title"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取草稿失败")
		return
	}
	response.Success(ctx, gin.H{"list": list, "total": total}, "获取草稿成功")
}

// normalizeWhatsappPaging 归一化分页入参：page<1→1、page_size 缺省 10、封顶 50。
func normalizeWhatsappPaging(ctx *gin.Context) (int, int) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("page_size", "10"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 10
	}
	if pageSize > 50 {
		pageSize = 50
	}
	return page, pageSize
}

// @Summary POST /api/whatsapp/drafts
// @Tags      whatsapp
// @Router    /api/whatsapp/drafts [post]
func (c *WhatsappController) CreateDraft(ctx *gin.Context) {
	var req createDraftReq
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, 400, "参数错误", err.Error())
		return
	}
	d, err := c.svc.CreateDraft(ctx.Request.Context(), req.Title, req.Content)
	if err != nil {
		response.ErrorFromDB(ctx, err, "创建草稿失败")
		return
	}
	response.Success(ctx, d, "创建草稿成功")
}

type createJobReq struct {
	DraftID string `json:"draft_id"`
}

// @Summary      群发任务已创建
// @Tags      whatsapp
// @Router    /api/whatsapp/jobs [post]
func (c *WhatsappController) CreateJob(ctx *gin.Context) {
	var req createJobReq
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, 400, "参数错误", err.Error())
		return
	}
	dID, err := uuid.Parse(req.DraftID)
	if err != nil {
		response.Error(ctx, 400, "草稿ID错误", err.Error())
		return
	}
	job, err := c.svc.CreateBulkJob(ctx.Request.Context(), dID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "创建任务失败")
		return
	}
	response.Success(ctx, job, "群发任务已创建")
}

// @Summary 更新账号
// @Tags      whatsapp
// @Router    /api/whatsapp/accounts/{id} [put]
// UpdateAccount 更新账号
func (c *WhatsappController) UpdateAccount(ctx *gin.Context) {
	idStr := ctx.Param("id")
	accID, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(ctx, 400, "账号ID错误", err.Error())
		return
	}
	var req createAccountReq
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, 400, "参数错误", err.Error())
		return
	}
	acc, err := c.svc.GetAccount(ctx.Request.Context(), accID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取账号失败")
		return
	}
	if acc == nil {
		response.Error(ctx, 404, "账号不存在", "账号不存在")
		return
	}
	acc.Name = req.Name
	acc.Remark = req.Remark
	if err := c.svc.UpdateAccount(ctx.Request.Context(), acc); err != nil {
		response.ErrorFromDB(ctx, err, "更新账号失败")
		return
	}
	response.Success(ctx, acc, "更新账号成功")
}

// @Summary 删除账号
// @Tags      whatsapp
// @Router    /api/whatsapp/accounts/{id} [delete]
// DeleteAccount 删除账号
func (c *WhatsappController) DeleteAccount(ctx *gin.Context) {
	idStr := ctx.Param("id")
	accID, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(ctx, 400, "账号ID错误", err.Error())
		return
	}
	if err := c.svc.DeleteAccount(ctx.Request.Context(), accID); err != nil {
		response.ErrorFromDB(ctx, err, "删除账号失败")
		return
	}
	response.Success(ctx, nil, "删除账号成功")
}

// @Summary 更新草稿
// @Tags      whatsapp
// @Router    /api/whatsapp/drafts/{id} [put]
// UpdateDraft 更新草稿
func (c *WhatsappController) UpdateDraft(ctx *gin.Context) {
	idStr := ctx.Param("id")
	draftID, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(ctx, 400, "草稿ID错误", err.Error())
		return
	}
	var req createDraftReq
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, 400, "参数错误", err.Error())
		return
	}
	draft, err := c.svc.GetDraft(ctx.Request.Context(), draftID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取草稿失败")
		return
	}
	if draft == nil {
		response.Error(ctx, 404, "草稿不存在", "草稿不存在")
		return
	}
	draft.Title = req.Title
	draft.Content = req.Content
	if err := c.svc.UpdateDraft(ctx.Request.Context(), draft); err != nil {
		response.ErrorFromDB(ctx, err, "更新草稿失败")
		return
	}
	response.Success(ctx, draft, "更新草稿成功")
}

// @Summary 删除草稿
// @Tags      whatsapp
// @Router    /api/whatsapp/drafts/{id} [delete]
// DeleteDraft 删除草稿
func (c *WhatsappController) DeleteDraft(ctx *gin.Context) {
	idStr := ctx.Param("id")
	draftID, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(ctx, 400, "草稿ID错误", err.Error())
		return
	}
	if err := c.svc.DeleteDraft(ctx.Request.Context(), draftID); err != nil {
		response.ErrorFromDB(ctx, err, "删除草稿失败")
		return
	}
	response.Success(ctx, nil, "删除草稿成功")
}

// @Summary 列出群发任务
// @Tags      whatsapp
// @Router    /api/whatsapp/jobs [get]
// ListJobs 列出群发任务（分页口径同 ListDrafts，S-31）
func (c *WhatsappController) ListJobs(ctx *gin.Context) {
	page, pageSize := normalizeWhatsappPaging(ctx)
	list, total, err := c.svc.ListJobs(ctx.Request.Context(), page, pageSize)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取任务列表失败")
		return
	}
	response.Success(ctx, gin.H{"list": list, "total": total}, "获取任务列表成功")
}

// @Summary 获取群发任务详情
// @Tags      whatsapp
// @Router    /api/whatsapp/jobs/{id} [get]
// GetJob 获取群发任务详情
func (c *WhatsappController) GetJob(ctx *gin.Context) {
	idStr := ctx.Param("id")
	jobID, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(ctx, 400, "任务ID错误", err.Error())
		return
	}
	job, err := c.svc.GetJob(ctx.Request.Context(), jobID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取任务失败")
		return
	}
	if job == nil {
		response.Error(ctx, 404, "任务不存在", "任务不存在")
		return
	}
	response.Success(ctx, job, "获取任务成功")
}

// @Summary 删除群发任务
// @Tags      whatsapp
// @Router    /api/whatsapp/jobs/{id} [delete]
// DeleteJob 删除群发任务
func (c *WhatsappController) DeleteJob(ctx *gin.Context) {
	idStr := ctx.Param("id")
	jobID, err := uuid.Parse(idStr)
	if err != nil {
		response.Error(ctx, 400, "任务ID错误", err.Error())
		return
	}
	if err := c.svc.DeleteJob(ctx.Request.Context(), jobID); err != nil {
		response.ErrorFromDB(ctx, err, "删除任务失败")
		return
	}
	response.Success(ctx, nil, "删除任务成功")
}
