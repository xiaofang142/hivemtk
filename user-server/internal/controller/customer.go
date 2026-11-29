package controller

import (
	"context"
	"errors"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/pagination"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// errCustomerUpdateDenied 行级隔离已在 requireCustomerRowScope 内写好拒绝响应
// （403 无权 / 404 不存在 / 500 校验失败），handler 只需直接返回，不再写第二次响应。
var errCustomerUpdateDenied = errors.New("客户更新被行级隔离拒绝")

// CustomerController 客户管理控制器
type CustomerController struct {
	customerService *service.CustomerService
}

// NewCustomerController 创建客户管理控制器
func NewCustomerController() *CustomerController {
	return &CustomerController{
		customerService: service.NewCustomerService(),
	}
}

// ListCustomers 获取客户列表
// @Summary 获取客户列表
// @Description 获取所有客户，支持分页
// @Tags CDP-客户管理
// @Accept json
// @Produce json
// @Param page query int false "页码" default(1)
// @Param limit query int false "每页数量" default(20)
// @Success 200 {object} map[string]interface{} "获取成功"
// 未接线：客户列表的 HTTP 出口是 GET /api/customer/list（Customer360Controller），本方法无路由注册。
func (c *CustomerController) ListCustomers(ctx *gin.Context) {
	if cursor, limit, useCursor := utils.ParseCursorParams(ctx, pagination.DefaultPageSize); useCursor {
		uid, _ := ctx.Get("user_id")
		userID, _ := uid.(uint)
		customers, total, nextCursor, err := c.customerService.ListKeyset(ctx.Request.Context(), cursor, limit, userID)
		if err != nil {
			response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
			return
		}
		response.Success(ctx, gin.H{
			"list":        customers,
			"total":       total,
			"limit":       limit,
			"next_cursor": nextCursor,
		}, "获取成功")
		return
	}

	page, limit, err := pagination.Parse(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	uid, _ := ctx.Get("user_id")
	userID, _ := uid.(uint)
	customers, total, err := c.customerService.List(ctx.Request.Context(), page, limit, userID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":  customers,
		"total": total,
		"page":  page,
		"limit": limit,
	}, "获取成功")
}

// GetCustomer 获取客户详情
//
// 未接线：路由表里没有 GET /api/customer/:id——这条由同包的
// Customer360Controller.GetCustomerDetail 服务（它才是前端 Customer360 页走的那个入口），
// 本方法没有任何注册。接口注解因此挂在会误导读者来这个方法找实现，已改挂到真正的服务方。
func (c *CustomerController) GetCustomer(ctx *gin.Context) {
	customerID := ctx.Param("id")
	if customerID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户 ID")
		return
	}

	profile, err := c.customerService.GetCustomerProfile(ctx.Request.Context(), customerID)
	if err != nil {
		if err == service.ErrCustomerNotFound {
			response.Error(ctx, http.StatusNotFound, err.Error())
			return
		}
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, profile, "获取成功")
}

// CreateCustomer 创建客户
// @Summary 创建客户
// @Description 创建新客户或更新现有客户（通过身份标识匹配）。至少需要提供一个有效身份标识。
// @Tags CDP-客户管理
// @Accept json
// @Produce json
// @Param request body service.CustomerDTO true "客户信息"
// @Success 200 {object} object{data=interface{}} "创建成功"
// @Failure 400 {object} object{code=string,message=string} "参数错误（缺身份标识 / 格式不合法）"
// @Router /api/customer [post]
func (c *CustomerController) CreateCustomer(ctx *gin.Context) {
	var req service.CustomerDTO
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	// 命中既有客户的更新分支要过行级隔离（S027-03）：本口没有 customer_id 路径参数，
	// 登记表挂不上，直接调同一判据 requireCustomerRowScope（customers.id →
	// owner_agent_id：超管全放、未分配放行、其余必须等于本人）。
	// 拒绝时 helper 已写好响应，下面的 sentinel 只负责终止。
	customer, err := c.customerService.CreateOrUpdateScoped(ctx.Request.Context(), &req, func(_ context.Context, existingID string) error {
		if !requireCustomerRowScope(ctx, existingID) {
			return errCustomerUpdateDenied
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errCustomerUpdateDenied) {
			return
		}
		if err == service.ErrInvalidDTO {
			response.Error(ctx, http.StatusBadRequest, err.Error())
			return
		}
		if strings.Contains(err.Error(), "格式不合法") || strings.Contains(err.Error(), "至少需要提供") {
			response.Error(ctx, http.StatusBadRequest, err.Error())
			return
		}
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, customer, "创建成功")
}

// AddTags 批量给客户加标签
//
// 未接线：路由表里没有 POST /api/customer/:id/tags——那条注册在
// Customer360Controller.AddCustomerTag 上，收的是单数字段 tag（一次一个标签）；
// 本方法收的是 tags 数组，走的是另一个服务，接口注解已按真实服务方改挂过去，
// 批量加标签目前没有任何 HTTP 入口。
func (c *CustomerController) AddTags(ctx *gin.Context) {
	customerID := ctx.Param("id")
	if customerID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户 ID")
		return
	}

	var req struct {
		Tags []string `json:"tags" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	if err := c.customerService.AddTags(ctx.Request.Context(), customerID, req.Tags); err != nil {
		if err == service.ErrCustomerNotFound {
			response.Error(ctx, http.StatusNotFound, err.Error())
			return
		}
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"customer_id": customerID,
		"tags":        req.Tags,
	}, "添加成功")
}

// RemoveTags 从客户移除标签
// @Summary 从客户移除标签
// @Description 从客户移除一个或多个标签
// @Tags CDP-客户管理
// @Accept json
// @Produce json
// @Param id path string true "客户 ID"
// @Param request body object{tags=[]string} true "标签列表"
// @Success 200 {object} object{message=string} "移除成功"
// 未接线：批量删标签只作为 Agent 工具暴露（internal/service/tool_ports_adapter.go），HTTP 侧只有按单个标签的 DELETE /api/customer/{id}/tags/{tag}。
func (c *CustomerController) RemoveTags(ctx *gin.Context) {
	customerID := ctx.Param("id")
	if customerID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户 ID")
		return
	}

	var req struct {
		Tags []string `json:"tags" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	if err := c.customerService.RemoveTags(ctx.Request.Context(), customerID, req.Tags); err != nil {
		if err == service.ErrCustomerNotFound {
			response.Error(ctx, http.StatusNotFound, err.Error())
			return
		}
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"customer_id": customerID,
		"tags":        req.Tags,
	}, "移除成功")
}

// MergeCustomers 合并客户
// @Summary 合并客户
// @Description 将 secondary 客户合并到 primary 客户，保留 primary 的信息并合并标签
// @Tags CDP-客户管理
// @Accept json
// @Produce json
// @Param request body object{primary_id=string, secondary_id=string} true "客户 ID"
// @Success 200 {object} object{message=string} "合并成功"
// 未接线：客户合并由 OneID 合并规则任务与 Agent 工具调用服务层，本方法无路由注册。
func (c *CustomerController) MergeCustomers(ctx *gin.Context) {
	var req struct {
		PrimaryID   string `json:"primary_id" binding:"required"`
		SecondaryID string `json:"secondary_id" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	op := service.Operator{
		UserID:   getUserIDFromContext(ctx),
		Username: ctx.GetString("username"),
	}
	svcCtx := service.WithOperator(ctx.Request.Context(), op)

	if err := c.customerService.MergeCustomers(svcCtx, req.PrimaryID, req.SecondaryID); err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, nil, "合并成功")
}
