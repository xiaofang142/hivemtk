package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type CompanyController struct {
	svc *service.CompanyService
}

func NewCompanyController(svc *service.CompanyService) *CompanyController {
	return &CompanyController{svc: svc}
}

func (ctrl *CompanyController) scope(c *gin.Context) service.CustomerDataScope {
	var uid uint
	if v, ok := c.Get("user_id"); ok {
		switch n := v.(type) {
		case uint:
			uid = n
		case int:
			uid = uint(n)
		case int64:
			uid = uint(n)
		}
	}
	scope := ctrl.svc.Scope(c.Request.Context(), uid)
	scope.OperatorName = c.GetString("username")
	return scope
}

func (ctrl *CompanyController) companyError(c *gin.Context, err error, fallback string) {
	if errors.Is(err, service.ErrCRMCustomerForbidden) {
		response.Error(c, http.StatusForbidden, response.ErrPermissionDenied)
		return
	}
	if errors.Is(err, service.ErrInvalidCompany) || errors.Is(err, service.ErrCRMClassification) {
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	response.ErrorFromDB(c, err, fallback)
}

func (ctrl *CompanyController) RegisterRoutes(router *gin.RouterGroup) {
	g := router.Group("/companies")
	{
		g.POST("", ctrl.Create)
		g.GET("", ctrl.List)
		g.GET("/:id", ctrl.Get)
		g.PUT("/:id", ctrl.Update)
		g.DELETE("/:id", ctrl.Delete)
		g.GET("/:id/relations", ctrl.ListCompanyRelations)
	}
	cr := router.Group("/customers")
	{
		cr.GET("/:id/company-relations", ctrl.ListCustomerRelations)
		cr.POST("/:id/company-relations", ctrl.UpsertCustomerRelation)
		cr.DELETE("/:id/company-relations/:relation_id", ctrl.DeleteCustomerRelation)
	}
}

func (ctrl *CompanyController) Create(c *gin.Context) {
	var req struct {
		model.Company
		CustomerID      string `json:"customer_id"`
		SourceAccountID string `json:"source_account_id"`
	}
	scope := ctrl.scope(c)
	if err := c.ShouldBindJSON(&req); err != nil {
		service.RecordCRMAction(c.Request.Context(), scope, "create", "company", "", false, "创建公司")
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	company := model.Company{Name: req.Name, Industry: req.Industry, Region: req.Region, Domain: req.Domain, Size: req.Size,
		Tags: req.Tags, Metadata: req.Metadata, OwnerUserID: req.OwnerUserID}
	err := ctrl.svc.CreateLinked(c.Request.Context(), scope, &company, req.CustomerID, req.SourceAccountID)
	service.RecordCRMAction(c.Request.Context(), scope, "create", "company", strconv.FormatInt(company.ID, 10), err == nil,
		fmt.Sprintf("创建公司，关联客户=%t，设置标签=%t", req.CustomerID != "", company.Tags != "[]"))
	if err != nil {
		ctrl.companyError(c, err, "创建公司失败")
		return
	}
	response.Success(c, company, "创建成功")
}

func (ctrl *CompanyController) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	items, total, err := ctrl.svc.ListFiltered(c.Request.Context(), ctrl.scope(c), service.CompanyListFilter{
		Page: page, PageSize: pageSize, Keyword: c.Query("keyword"), Industry: c.Query("industry"), Tag: c.Query("tag"),
		CustomerID: c.Query("customer_id"), SourceAccountID: c.Query("source_account_id"),
	})
	if err != nil {
		ctrl.companyError(c, err, "获取公司列表失败")
		return
	}
	response.SuccessWithPage(c, items, int64(page), int64(pageSize), total)
}

func (ctrl *CompanyController) Get(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id 无效")
		return
	}
	item, err := ctrl.svc.GetByIDScoped(c.Request.Context(), ctrl.scope(c), id)
	if err != nil {
		ctrl.companyError(c, err, "获取公司失败")
		return
	}
	response.Success(c, item, "ok")
}

func (ctrl *CompanyController) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id 无效")
		return
	}
	var req service.CompanyUpdate
	scope := ctrl.scope(c)
	if err := c.ShouldBindJSON(&req); err != nil {
		service.RecordCRMAction(c.Request.Context(), scope, "update", "company", strconv.FormatInt(id, 10), false, "更新公司")
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	updated, err := ctrl.svc.UpdateScoped(c.Request.Context(), scope, id, req)
	tagCount := 0
	if req.Tags != nil {
		tagCount = len(model.ParseCRMTags(*req.Tags))
	}
	service.RecordCRMAction(c.Request.Context(), scope, "update", "company", strconv.FormatInt(id, 10), err == nil,
		fmt.Sprintf("更新公司，提交标签=%t，标签数=%d", req.Tags != nil, tagCount))
	if err != nil {
		ctrl.companyError(c, err, "更新公司失败")
		return
	}
	response.Success(c, updated, "更新成功")
}

func (ctrl *CompanyController) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id 无效")
		return
	}
	scope := ctrl.scope(c)
	err = ctrl.svc.DeleteScoped(c.Request.Context(), scope, id)
	service.RecordCRMAction(c.Request.Context(), scope, "delete", "company", strconv.FormatInt(id, 10), err == nil, "删除公司并解除关联")
	if err != nil {
		ctrl.companyError(c, err, "删除公司失败")
		return
	}
	response.Success(c, gin.H{"id": id}, "删除成功")
}

func (ctrl *CompanyController) ListCustomerRelations(c *gin.Context) {
	customerID := c.Param("id")
	items, err := ctrl.svc.ListRelationsByCustomerScoped(c.Request.Context(), ctrl.scope(c), customerID)
	if err != nil {
		ctrl.companyError(c, err, "获取客户公司关系失败")
		return
	}
	response.SuccessWithList(c, items, int64(len(items)))
}

func (ctrl *CompanyController) UpsertCustomerRelation(c *gin.Context) {
	customerID := c.Param("id")
	var req model.CustomerCompanyRelation
	scope := ctrl.scope(c)
	if err := c.ShouldBindJSON(&req); err != nil {
		service.RecordCRMAction(c.Request.Context(), scope, "upsert_relation", "company_relation", customerID, false, "保存公司关系")
		response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	relation := model.CustomerCompanyRelation{CustomerID: customerID, CompanyID: req.CompanyID,
		RelationType: req.RelationType, IsPrimary: req.IsPrimary, SourceAccountID: req.SourceAccountID}
	err := ctrl.svc.UpsertRelationScoped(c.Request.Context(), scope, &relation)
	service.RecordCRMAction(c.Request.Context(), scope, "upsert_relation", "company_relation",
		fmt.Sprintf("customer:%s,company:%d", customerID, req.CompanyID), err == nil, fmt.Sprintf("保存公司关系，主公司=%t", req.IsPrimary))
	if err != nil {
		ctrl.companyError(c, err, "保存客户公司关系失败")
		return
	}
	response.Success(c, relation, "保存成功")
}

func (ctrl *CompanyController) DeleteCustomerRelation(c *gin.Context) {
	relationID, err := strconv.ParseInt(c.Param("relation_id"), 10, 64)
	if err != nil || relationID <= 0 {
		response.Error(c, http.StatusBadRequest, response.ErrInvalidIDFormat)
		return
	}
	scope := ctrl.scope(c)
	err = ctrl.svc.DeleteRelationScoped(c.Request.Context(), scope, c.Param("id"), relationID)
	service.RecordCRMAction(c.Request.Context(), scope, "unlink", "company_relation", strconv.FormatInt(relationID, 10), err == nil, "解除客户公司关系")
	if err != nil {
		ctrl.companyError(c, err, "保存客户公司关系失败")
		return
	}
	response.Success(c, gin.H{"id": relationID}, "删除成功")
}

func (ctrl *CompanyController) ListCompanyRelations(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id 无效")
		return
	}
	items, err := ctrl.svc.ListRelationsByCompanyScoped(c.Request.Context(), ctrl.scope(c), id)
	if err != nil {
		ctrl.companyError(c, err, "获取公司关系失败")
		return
	}
	response.SuccessWithList(c, items, int64(len(items)))
}
