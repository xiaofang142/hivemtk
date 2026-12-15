package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

// CRMController CRM 主数据统一入口（US1）：CRUD / 去重 / 合并 / 导入导出 /
// 360 / AI / 审计 / 归档对接。仅解析入参与组响应，业务全部在 Service 层。
type CRMController struct {
	customers  *service.CRMCustomerService
	permission *service.CustomerPermissionService
	dedupe     *service.CustomerDedupeService
	imports    *service.CustomerImportExportService
	dicts      *service.DictionaryService
	crm360     *service.CRM360Service
	ai         *service.CustomerAIService
	archive    *service.ClueArchiveService
}

func NewCRMController() *CRMController {
	return &CRMController{
		customers:  service.NewCRMCustomerService(),
		permission: service.NewCustomerPermissionService(),
		dedupe:     service.NewCustomerDedupeService(),
		imports:    service.NewCustomerImportExportService(),
		dicts:      service.NewSeedOnlyDictionaryService(),
		crm360:     service.NewCRM360Service(),
		ai:         service.NewCustomerAIService(),
		archive:    service.NewClueArchiveService(),
	}
}

// SetProfileService 注入既有 360 Profile 服务（Router 装配点调用）。
func (c *CRMController) SetProfileService(svc *service.Customer360Service) {
	if c.crm360 != nil {
		c.crm360.SetProfileService(svc)
	}
}

// SetDictionaryService 由 Router 装配点注入 DB 字典服务；未注入时保持纯种子服务可用。
func (c *CRMController) SetDictionaryService(svc *service.DictionaryService) {
	if svc != nil {
		c.dicts = svc
	}
}

// SetClueNotifier 注入归档负责人推送出口（US2 T042 实现，Router 装配点注入）。
func (c *CRMController) SetClueNotifier(n service.CustomerOwnerNotifier) {
	if c.archive != nil {
		c.archive.SetNotifier(n)
	}
}

func (c *CRMController) scope(ctx *gin.Context) service.CustomerDataScope {
	uid := getUserIDFromContext(ctx)
	scope, _ := c.permission.Resolve(ctx.Request.Context(), uid)
	scope.OperatorName = ctx.GetString("username")
	return scope
}

// ListCustomers GET /api/manage/crm/customers
func (c *CRMController) ListCustomers(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("page_size", "20"))
	rows, total, err := c.customers.ListFiltered(ctx.Request.Context(), c.scope(ctx), crmCustomerFilters(ctx), page, pageSize)
	if err != nil {
		replyCRMResourceError(ctx, err, "查询客户失败")
		return
	}
	response.SuccessWithList(ctx, rows, total)
}

// GetCustomer GET /api/manage/crm/customers/:id
func (c *CRMController) GetCustomer(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	row, err := c.permission.GetByIDScoped(ctx.Request.Context(), c.scope(ctx), ctx.Param("id"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询客户失败")
		return
	}
	response.Success(ctx, row, "ok")
}

// CreateCustomer POST /api/manage/crm/customers
func (c *CRMController) CreateCustomer(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	var in dto.CRMCustomerSaveRequest
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	row, err := c.customers.Create(ctx.Request.Context(), c.scope(ctx), crmCustomerInput(in))
	if err != nil {
		replyCRMResourceError(ctx, err, "创建客户失败")
		return
	}
	response.Success(ctx, row, "创建成功")
}

// UpdateCustomer PUT /api/manage/crm/customers/:id
func (c *CRMController) UpdateCustomer(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	var in dto.CRMCustomerSaveRequest
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	row, err := c.customers.Update(ctx.Request.Context(), c.scope(ctx), ctx.Param("id"), crmCustomerInput(in))
	if err != nil {
		replyCRMResourceError(ctx, err, "更新客户失败")
		return
	}
	response.Success(ctx, row, "更新成功")
}

// DeleteCustomer DELETE /api/manage/crm/customers/:id
func (c *CRMController) DeleteCustomer(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	if err := c.customers.Delete(ctx.Request.Context(), c.scope(ctx), ctx.Param("id")); err != nil {
		response.ErrorFromDB(ctx, err, "删除客户失败")
		return
	}
	response.Success(ctx, nil, "删除成功")
}

// DedupeScan POST /api/manage/crm/dedupe/scan
func (c *CRMController) DedupeScan(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	var in dto.CRMDedupeScanRequest
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	if in.EntityType != "" {
		in.EntityTypes = append(in.EntityTypes, in.EntityType)
	}
	scope := c.scope(ctx)
	result, err := c.dedupe.Scan(ctx.Request.Context(), service.DedupeScanOptions{
		MaxCustomers: in.MaxCustomers, NameThreshold: in.NameThreshold, SameAccountOnly: in.SameAccountOnly,
		Scope: scope, EntityTypes: in.EntityTypes, Cursor: in.Cursor,
	})
	service.RecordCRMAction(ctx.Request.Context(), scope, "dedupe_scan", "customer", "", err == nil, "review")
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUnsupportedDedupeEntity):
			response.Error(ctx, http.StatusBadRequest, "不支持该查重类型")
		case errors.Is(err, service.ErrDedupeInvalidRequest):
			response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		case errors.Is(err, service.ErrDedupeScanChanged):
			response.Error(ctx, http.StatusConflict, "查重范围已变化，请重新扫描")
		case errors.Is(err, service.ErrCRMCustomerForbidden):
			response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		default:
			response.ErrorFromDB(ctx, err, "去重扫描失败")
		}
		return
	}
	response.Success(ctx, result, "ok")
}

// Merge POST /api/manage/crm/merge
func (c *CRMController) Merge(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	var in dto.CRMMergeRequest
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	scope := c.scope(ctx)
	if in.EntityType != "" || in.RightEntityType != "" || len(in.EntityTypes) > 0 {
		service.RecordCRMAction(ctx.Request.Context(), scope, "customer_merge", "customer", "", false, "preview_only")
		response.Error(ctx, http.StatusBadRequest, "关联档案仅支持预览，不能合并客户")
		return
	}
	row, err := c.dedupe.Merge(ctx.Request.Context(), scope, in.PrimaryID, in.SecondaryID, scope.OperatorName, in.Reason, "crm/manual")
	if errors.Is(err, service.ErrCRMCustomerForbidden) {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return
	}
	if errors.Is(err, service.ErrDedupeInvalidRequest) {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	if err != nil {
		response.ErrorFromDB(ctx, err, "合并客户失败")
		return
	}
	response.Success(ctx, row, "合并成功")
}

// MergeAudit GET /api/manage/crm/merge/audit
func (c *CRMController) MergeAudit(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	id := ctx.Query("customer_id")
	if id == "" {
		response.Error(ctx, http.StatusBadRequest, "customer_id 不能为空")
		return
	}
	rows, err := c.dedupe.ListMergeAudit(ctx.Request.Context(), c.scope(ctx), id)
	if errors.Is(err, service.ErrCRMCustomerForbidden) {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return
	}
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询合并审计失败")
		return
	}
	for _, row := range rows {
		row.OriginalValues, row.Reason, row.OneID = "", "", ""
	}
	response.SuccessWithList(ctx, rows, int64(len(rows)))
}

func (c *CRMController) Import(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	var in dto.CRMImportRequest
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	scope := c.scope(ctx)
	if !customerImportOptions(ctx, in.EntityType, in.Format, in.FileName, "json") || len(in.EntityTypes) > 0 || !service.CustomerTransferSupported(in.Type, "json", "") || !service.CustomerTransferSupported(in.Entity, "json", "") {
		service.RecordCRMAction(ctx.Request.Context(), scope, "customer_import", "customer_import_job", "", false, "不支持的导入类型")
		response.Error(ctx, http.StatusBadRequest, "仅支持客户 JSON 数据，文件请通过 CSV 导入向导上传")
		return
	}
	rows := make([]service.CustomerImportRow, 0, len(in.Rows))
	for _, r := range in.Rows {
		rows = append(rows, service.CustomerImportRow{
			Name: r.Name, Phone: r.Phone, Email: r.Email, Industry: r.Industry,
			SourceAccountID: r.SourceAccountID, SourceChannel: r.SourceChannel,
			OwnerUserID: r.OwnerUserID, Tags: r.Tags,
			BusinessType: r.BusinessType, RequirementCategory: r.RequirementCategory, CompanyID: r.CompanyID.String(),
		})
	}
	result, err := c.imports.ImportCustomerRows(ctx.Request.Context(), scope, rows, in.DedupStrategy, c.dicts)
	if err != nil {
		customerImportError(ctx, err)
		return
	}
	response.Success(ctx, result, "导入完成")
}

func (c *CRMController) ImportPrecheck(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	precheckCustomerFile(ctx, service.NewCustomerImportJobService(), c.scope(ctx), c.dicts)
}

// BusinessDictionary GET /api/manage/crm/dictionaries/:domain
// CRM-19：编辑/筛选/导入预检共用的受控选项（DB 优先，未配置回落代码种子）。
func (c *CRMController) BusinessDictionary(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	domain := ctx.Param("domain")
	switch domain {
	case service.CRMDictIndustry, service.CRMDictBusinessType, service.CRMDictRequirementCategory:
	default:
		response.Error(ctx, http.StatusBadRequest, "未知的字典域")
		return
	}
	items, _, err := c.dicts.GetDictionary(ctx.Request.Context(), domain)
	if err != nil {
		response.ErrorFromDB(ctx, err, "读取字典失败")
		return
	}
	response.SuccessWithList(ctx, items, int64(len(items)))
}

func (c *CRMController) Export(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	job, err := c.imports.ExportCustomerFile(ctx.Request.Context(), c.scope(ctx), ctx.Request.URL.Query(), c.dicts)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrCustomerExportInvalid):
			response.Error(ctx, http.StatusBadRequest, "仅支持客户 CSV 或 JSON，请检查筛选条件及所选字段")
		case errors.Is(err, service.ErrExportJobForbidden):
			response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		default:
			response.ErrorFromDB(ctx, err, "导出客户失败")
		}
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Header("X-Export-Job-ID", job.JobID)
	ctx.Header("X-Total-Count", strconv.Itoa(job.Exported))
	ctx.Header("X-Sensitive-Masked", strconv.FormatBool(job.Masked))
	if job.Format == "json" {
		response.Success(ctx, json.RawMessage(job.FileContent), "ok")
		return
	}
	ctx.Header("Content-Disposition", "attachment; filename=customers-"+job.JobID+".csv")
	ctx.Data(http.StatusOK, "text/csv; charset=utf-8", job.FileContent)
}

// View360 GET /api/manage/crm/360/:id
func (c *CRMController) View360(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("page_size", "50"))
	section := ctx.Query("section")
	switch section {
	case "", "profile", "companies", "contacts", "suppliers", "service_providers", "merge_history":
	default:
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	scope, err := c.permission.Resolve(ctx.Request.Context(), getUserIDFromContext(ctx))
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询客户权限失败")
		return
	}
	view, err := c.crm360.View(ctx.Request.Context(), scope, ctx.Param("id"), service.CRM360ViewOptions{
		Page: page, PageSize: pageSize, SourceAccountID: ctx.Query("source_account_id"), Section: section,
	})
	if errors.Is(err, service.ErrCRMCustomerForbidden) {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return
	}
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询 360 视图失败")
		return
	}
	response.Success(ctx, view, "ok")
}

// CrossIndustrySearch GET /api/manage/crm/cross-industry
func (c *CRMController) CrossIndustrySearch(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("page_size", "20"))
	var entityTypes []string
	for _, et := range strings.Split(ctx.Query("entity_types"), ",") {
		if et = strings.ToLower(strings.TrimSpace(et)); et != "" {
			entityTypes = append(entityTypes, et)
		}
	}
	scope, err := c.permission.Resolve(ctx.Request.Context(), getUserIDFromContext(ctx))
	scope.OperatorName = ctx.GetString("username")
	if err != nil {
		service.RecordCRMAction(ctx.Request.Context(), scope, "search", "cross_industry", "", false, "scope_unavailable")
		response.ErrorFromDB(ctx, err, "查询客户权限失败")
		return
	}
	ownerID, ownerErr := strconv.ParseUint(ctx.DefaultQuery("owner_user_id", "0"), 10, 32)
	companyID, companyErr := strconv.ParseInt(ctx.DefaultQuery("company_id", "0"), 10, 64)
	if ownerErr != nil || companyErr != nil || companyID < 0 || len(entityTypes) > 10 {
		service.RecordCRMAction(ctx.Request.Context(), scope, "search", "cross_industry", "", false, "invalid_filters")
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	options := service.CRMIndustrySearchOptions{
		Dictionary:      c.dicts,
		SourceAccountID: ctx.Query("source_account_id"), BusinessType: ctx.Query("business_type"),
		RequirementCategory: ctx.Query("requirement_category"), Tag: ctx.Query("tag"),
		CompanyID: companyID, OwnerUserID: uint(ownerID), MaskContacts: ctx.Query("mask_contacts") == "true",
	}
	result, err := c.crm360.CrossIndustrySearchWithEntities(ctx.Request.Context(), tid, scope,
		ctx.Query("keyword"), ctx.Query("industry"), entityTypes, page, pageSize, options)
	if err != nil {
		service.RecordCRMAction(ctx.Request.Context(), scope, "search", "cross_industry", "", false, "search_failed")
		response.ErrorFromDB(ctx, err, "跨账号检索失败")
		return
	}
	result.AuditSearch(ctx.Request.Context(), scope, options)
	response.Success(ctx, result, "ok")
}

// AIAnalyze POST /api/manage/crm/ai/analyze
func (c *CRMController) AIAnalyze(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	customerID := ctx.Query("customer_id")
	if customerID == "" {
		var body struct {
			CustomerID string `json:"customer_id"`
		}
		_ = ctx.ShouldBindJSON(&body)
		customerID = body.CustomerID
	}
	if customerID == "" {
		response.Error(ctx, http.StatusBadRequest, "customer_id 不能为空")
		return
	}
	result, err := c.ai.Analyze(ctx.Request.Context(), c.scope(ctx), customerID)
	if err != nil {
		if errors.Is(err, service.ErrAIDispatcherUnavailable) {
			response.Error(ctx, http.StatusServiceUnavailable, "AI 服务暂不可用")
			return
		}
		response.ErrorFromDB(ctx, err, "AI 分析失败")
		return
	}
	response.Success(ctx, result, "ok")
}

// CreateContact POST /api/manage/crm/contacts
func (c *CRMController) CreateContact(ctx *gin.Context) {
	c.saveEntity(ctx, 1)
}

// CreateSupplier POST /api/manage/crm/suppliers
func (c *CRMController) CreateSupplier(ctx *gin.Context) {
	c.saveEntity(ctx, 2)
}

// CreateServiceProvider POST /api/manage/crm/service-providers
func (c *CRMController) CreateServiceProvider(ctx *gin.Context) {
	c.saveEntity(ctx, 3)
}

func (c *CRMController) saveEntity(ctx *gin.Context, kind int) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	var in dto.CRMEntitySaveRequest
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	payload := service.CRMEntitySave{
		Name: in.Name, CustomerID: in.CustomerID, ChannelAccountID: in.ChannelAccountID,
		ContactInfo: in.ContactInfo, Role: in.Role, Remark: in.Remark, Tags: in.Tags,
		Source: in.Source, SourceRef: in.SourceRef,
	}
	var row any
	var err error
	switch kind {
	case 1:
		row, err = c.customers.CreateContact(ctx.Request.Context(), c.scope(ctx), payload)
	case 2:
		row, err = c.customers.CreateSupplier(ctx.Request.Context(), c.scope(ctx), payload)
	default:
		row, err = c.customers.CreateServiceProvider(ctx.Request.Context(), c.scope(ctx), payload)
	}
	if err != nil {
		replyCRMResourceError(ctx, err, "保存失败")
		return
	}
	response.Success(ctx, row, "保存成功")
}

// ListContacts GET /api/manage/crm/contacts
func (c *CRMController) ListContacts(ctx *gin.Context) { c.listEntities(ctx, 1) }

// ListSuppliers GET /api/manage/crm/suppliers
func (c *CRMController) ListSuppliers(ctx *gin.Context) { c.listEntities(ctx, 2) }

// ListServiceProviders GET /api/manage/crm/service-providers
func (c *CRMController) ListServiceProviders(ctx *gin.Context) { c.listEntities(ctx, 3) }

func (c *CRMController) listEntities(ctx *gin.Context, kind int) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	customerID := ctx.Query("customer_id")
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("page_size", "20"))
	rows, total, err := c.customers.ListEntitiesFiltered(ctx.Request.Context(), c.scope(ctx), kind, customerID, page, pageSize,
		ctx.Query("keyword"), ctx.Query("tag"), ctx.Query("channel_account_id"))
	if err != nil {
		replyCRMResourceError(ctx, err, "读取失败")
		return
	}
	response.SuccessWithList(ctx, rows, total)
}

// UpdateContact PUT /api/manage/crm/contacts/:id
func (c *CRMController) UpdateContact(ctx *gin.Context) { c.updateEntity(ctx, 1) }

// UpdateSupplier PUT /api/manage/crm/suppliers/:id
func (c *CRMController) UpdateSupplier(ctx *gin.Context) { c.updateEntity(ctx, 2) }

// UpdateServiceProvider PUT /api/manage/crm/service-providers/:id
func (c *CRMController) UpdateServiceProvider(ctx *gin.Context) { c.updateEntity(ctx, 3) }

func (c *CRMController) updateEntity(ctx *gin.Context, kind int) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "实体 ID 错误")
		return
	}
	var in dto.CRMEntitySaveRequest
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	payload := service.CRMEntitySave{
		Name: in.Name, CustomerID: in.CustomerID, ChannelAccountID: in.ChannelAccountID,
		ContactInfo: in.ContactInfo, Role: in.Role, Remark: in.Remark, Tags: in.Tags,
		Source: in.Source, SourceRef: in.SourceRef,
	}
	row, err := c.customers.UpdateEntity(ctx.Request.Context(), c.scope(ctx), kind, id, payload)
	if err != nil {
		replyCRMResourceError(ctx, err, "更新失败")
		return
	}
	response.Success(ctx, row, "更新成功")
}

// DeleteContact DELETE /api/manage/crm/contacts/:id
func (c *CRMController) DeleteContact(ctx *gin.Context) { c.deleteEntity(ctx, 1) }

// DeleteSupplier DELETE /api/manage/crm/suppliers/:id
func (c *CRMController) DeleteSupplier(ctx *gin.Context) { c.deleteEntity(ctx, 2) }

// DeleteServiceProvider DELETE /api/manage/crm/service-providers/:id
func (c *CRMController) DeleteServiceProvider(ctx *gin.Context) { c.deleteEntity(ctx, 3) }

func (c *CRMController) deleteEntity(ctx *gin.Context, kind int) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "实体 ID 错误")
		return
	}
	if err := c.customers.DeleteEntity(ctx.Request.Context(), c.scope(ctx), kind, id); err != nil {
		replyCRMResourceError(ctx, err, "删除失败")
		return
	}
	response.Success(ctx, nil, "删除成功")
}

// ArchiveClue POST /api/manage/crm/clue/archive
// US2 T041 在归档成功后调用；线索模块内部不在本任务范围。
func (c *CRMController) ArchiveClue(ctx *gin.Context) {
	if _, ok := channelTenantID(ctx); !ok {
		return
	}
	var in dto.CRMArchiveClueRequest
	if err := ctx.ShouldBindJSON(&in); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	result, err := c.archive.ArchiveClueAndLinkCustomer(ctx.Request.Context(), c.scope(ctx), service.ArchiveClueInput{
		ClueID: in.ClueID, CustomerID: in.CustomerID,
		Identifiers: identity.Identifiers{
			Phone: in.Phone, Email: in.Email, WechatOpenID: in.WechatOpenID,
			DouyinOpenID: in.DouyinOpenID, XiaohongshuID: in.XiaohongshuID,
		},
		Name: in.Name, Industry: in.Industry, SourceAccountID: in.SourceAccountID,
		SourceChannel: in.SourceChannel, OwnerUserID: in.OwnerUserID,
		Summary: in.Summary, EvidenceJSON: in.EvidenceJSON,
	})
	if err != nil {
		replyCRMResourceError(ctx, err, "归档关联客户失败")
		return
	}
	response.Success(ctx, result, "归档关联完成")
}
