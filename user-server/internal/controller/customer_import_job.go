package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type CustomerImportJobController struct {
	svc *service.CustomerImportJobService
}

func NewCustomerImportJobController() *CustomerImportJobController {
	return &CustomerImportJobController{svc: service.NewCustomerImportJobService()}
}

func (ctrl *CustomerImportJobController) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group("/customer-import-jobs")
	{
		g.GET("/template", ctrl.Template)
		g.POST("/precheck", ctrl.Precheck)
		g.POST("", ctrl.Create)
		g.GET("", ctrl.List)
		g.GET("/:id/errors/download", ctrl.DownloadErrors)
		g.GET("/:id/errors", ctrl.Errors)
		g.POST("/:id/execute", ctrl.Execute)
		g.GET("/:id", ctrl.Get)
	}
}

func (ctrl *CustomerImportJobController) importScope(c *gin.Context) (service.CustomerDataScope, uint) {
	uid := getUserIDFromContext(c)
	scope := ctrl.svc.Scope(c.Request.Context(), uid)
	scope.OperatorName = c.GetString("username")
	return scope, uid
}

func (ctrl *CustomerImportJobController) importScopeError(c *gin.Context, err error) bool {
	if errors.Is(err, service.ErrImportJobForbidden) {
		response.Error(c, http.StatusForbidden, "无权访问该导入作业")
		return true
	}
	return false
}

func (ctrl *CustomerImportJobController) Template(c *gin.Context) {
	entityType := c.DefaultQuery("entity_type", "customer")
	if !customerImportOptions(c, entityType, c.Query("format"), "", "csv") {
		customerImportError(c, service.ErrCustomerCSVOnly)
		return
	}
	data, filename, err := ctrl.svc.TemplateCSV(entityType)
	if err != nil {
		customerImportError(c, err)
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
}

func (ctrl *CustomerImportJobController) Precheck(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	scope, _ := ctrl.importScope(c)
	precheckCustomerFile(c, ctrl.svc, scope, service.NewCRMBusinessDictionaryService())
}

func customerImportOptions(c *gin.Context, entity, format, filename, expected string) bool {
	if (format != "" && !strings.EqualFold(format, expected)) || !service.CustomerTransferSupported(entity, expected, filename) {
		return false
	}
	inputs := []map[string][]string{c.Request.URL.Query()}
	if form := c.Request.MultipartForm; form != nil {
		inputs = append(inputs, form.Value)
	}
	for _, params := range inputs {
		for _, key := range []string{"entity_type", "entity_types", "type", "entity", "format"} {
			values := params[key]
			if len(values) > 1 || len(params[key+"[]"]) > 0 {
				return false
			}
			if len(values) == 0 {
				continue
			}
			if key == "format" {
				if !strings.EqualFold(values[0], expected) {
					return false
				}
			} else if !service.CustomerTransferSupported(values[0], expected, "") {
				return false
			}
		}
	}
	return true
}

func customerImportError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrCustomerCSVOnly):
		response.Error(c, http.StatusBadRequest, "仅支持客户 CSV 文件，请将 Excel 工作簿另存为 UTF-8 CSV")
	case errors.Is(err, service.ErrCustomerCSVInvalid):
		response.Error(c, http.StatusBadRequest, "请检查 CSV 编码、表头、引号和内容，最多 10 MB、10000 行")
	case errors.Is(err, service.ErrCustomerImportMapping):
		response.Error(c, http.StatusBadRequest, "请检查去重策略及字段映射，表头与目标字段须一一对应")
	case errors.Is(err, service.ErrImportJobChanged):
		response.Error(c, http.StatusBadRequest, "导入任务状态已变化，请刷新任务列表并重新确认")
	case errors.Is(err, service.ErrImportPrecheckInvalid):
		response.Error(c, http.StatusBadRequest, "导入任务预检报告无效或没有有效行，请重新预检")
	case errors.Is(err, service.ErrCustomerImportState):
		response.Error(c, http.StatusConflict, "任务已执行、正在执行或缺少预检文件，请刷新任务列表")
	case errors.Is(err, service.ErrImportJobForbidden):
		response.Error(c, http.StatusForbidden, response.ErrPermissionDenied)
	default:
		response.ErrorFromDB(c, err, "导入客户失败，请检查文件和任务状态")
	}
}

func precheckCustomerFile(c *gin.Context, jobs *service.CustomerImportJobService, scope service.CustomerDataScope, dictionaries *service.DictionaryService) {
	file, err := c.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "缺少导入文件(file)")
		return
	}
	if len(c.Request.MultipartForm.File) != 1 || len(c.Request.MultipartForm.File["file"]) != 1 || !customerImportOptions(c, "", "", file.Filename, "csv") {
		service.RecordCRMAction(c.Request.Context(), scope, "customer_import_precheck", "customer_import_job", "", false, "不支持的文件类型")
		customerImportError(c, service.ErrCustomerCSVOnly)
		return
	}
	f, err := file.Open()
	if err != nil {
		response.Error(c, http.StatusBadRequest, "打开导入文件失败")
		return
	}
	defer func() {
		if err := f.Close(); err != nil {
			logger.Ctx(c.Request.Context()).Warn().Err(err).Msg("关闭导入预检文件失败")
		}
	}()

	entityType := c.DefaultPostForm("entity_type", "customer")
	dedupStrategy := c.DefaultPostForm("dedup_strategy", "skip")
	mappingJSON := c.DefaultPostForm("mapping_json", "{}")

	report, err := jobs.PrecheckCustomerCSV(c.Request.Context(), scope, file.Filename, f, entityType, dedupStrategy, mappingJSON, dictionaries)
	if err != nil {
		customerImportError(c, err)
		return
	}
	response.Success(c, report, "预检完成")
}

func (ctrl *CustomerImportJobController) Execute(c *gin.Context) {
	tenantID, ok := channelTenantID(c)
	if !ok {
		return
	}
	if !customerImportOptions(c, "", "", "", "csv") {
		customerImportError(c, service.ErrCustomerCSVOnly)
		return
	}
	var confirmation service.ImportExecutionConfirmation
	if err := c.ShouldBindJSON(&confirmation); err != nil || confirmation.ExpectedUpdatedAt.IsZero() || (confirmation.Action != "execute" && confirmation.Action != "retry") {
		response.Error(c, http.StatusBadRequest, "请确认导入操作和任务版本")
		return
	}
	jobID := c.Param("id")
	scope, actorID := ctrl.importScope(c)
	report, err := ctrl.svc.ExecuteScoped(c.Request.Context(), scope, actorID, jobID, confirmation)
	if err != nil {
		if ctrl.importScopeError(c, err) {
			return
		}
		customerImportError(c, err)
		return
	}
	if err := service.NewOperationLogService().Create(c.Request.Context(), &model.OperationLog{
		TenantID: tenantID, UserID: actorID, Username: scope.OperatorName,
		Action: confirmation.Action, Module: "customer_import", Resource: "customer_import_job", ResourceID: jobID,
		Detail: fmt.Sprintf("导入执行: status=%s, success=%d, failed=%d, skipped=%d, updated=%d", report.Status, report.SuccessRows, report.FailedRows, report.SkippedRows, report.UpdatedRows),
		IP:     c.ClientIP(), UserAgent: c.Request.UserAgent(),
	}); err != nil {
		logger.Ctx(c.Request.Context()).Warn().Err(err).Str("job_id", jobID).Msg("记录导入执行操作失败")
	}
	response.Success(c, report, "导入执行完成")
}

func (ctrl *CustomerImportJobController) Errors(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	jobID := c.Param("id")
	scope, actorID := ctrl.importScope(c)
	errs, err := ctrl.svc.ErrorReportScoped(c.Request.Context(), scope, actorID, jobID)
	if err != nil {
		if ctrl.importScopeError(c, err) {
			return
		}
		response.ErrorFromDB(c, err, "获取导入错误报告失败")
		return
	}
	response.Success(c, gin.H{"job_id": jobID, "errors": errs, "total": len(errs)}, "ok")
}

func (ctrl *CustomerImportJobController) DownloadErrors(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	jobID := c.Param("id")
	scope, actorID := ctrl.importScope(c)
	data, filename, err := ctrl.svc.ErrorReportCSVScoped(c.Request.Context(), scope, actorID, jobID)
	service.RecordCRMAction(c.Request.Context(), scope, "customer_import_report", "customer_import_job", jobID, err == nil, "csv")
	if err != nil {
		if ctrl.importScopeError(c, err) {
			return
		}
		response.ErrorFromDB(c, err, "下载导入错误报告失败")
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
}

func (ctrl *CustomerImportJobController) Create(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	var input struct {
		EntityType    string   `json:"entity_type"`
		EntityTypes   []string `json:"entity_types"`
		Entity        string   `json:"entity"`
		Type          string   `json:"type"`
		Format        string   `json:"format"`
		FileName      string   `json:"file_name"`
		DedupStrategy string   `json:"dedup_strategy"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误")
		return
	}
	if !customerImportOptions(c, input.EntityType, input.Format, input.FileName, "csv") || len(input.EntityTypes) > 0 || !service.CustomerTransferSupported(input.Entity, "csv", "") || !service.CustomerTransferSupported(input.Type, "csv", "") {
		customerImportError(c, service.ErrCustomerCSVOnly)
		return
	}
	scope, uid := ctrl.importScope(c)
	if uid == 0 {
		customerImportError(c, service.ErrImportJobForbidden)
		return
	}
	req := model.CustomerImportJob{EntityType: "customer", FileName: input.FileName, CreatedBy: &uid, DedupStrategy: input.DedupStrategy}
	if err := ctrl.svc.Create(c.Request.Context(), &req); err != nil {
		customerImportError(c, err)
		return
	}
	service.RecordCRMAction(c.Request.Context(), scope, "customer_import_create", "customer_import_job", req.JobID, true, "创建客户导入任务")
	response.Success(c, req, "创建成功")
}

func (ctrl *CustomerImportJobController) List(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	scope, actorID := ctrl.importScope(c)
	items, total, err := ctrl.svc.ListScoped(c.Request.Context(), scope, actorID, page, pageSize)
	if err != nil {
		if ctrl.importScopeError(c, err) {
			return
		}
		response.ErrorFromDB(c, err, "获取导入任务失败")
		return
	}
	response.SuccessWithPage(c, items, int64(page), int64(pageSize), total)
}

func (ctrl *CustomerImportJobController) Get(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	scope, actorID := ctrl.importScope(c)
	item, err := ctrl.svc.GetScoped(c.Request.Context(), scope, actorID, c.Param("id"))
	if err != nil {
		if ctrl.importScopeError(c, err) {
			return
		}
		response.ErrorFromDB(c, err, "获取导入任务失败")
		return
	}
	response.Success(c, item, "ok")
}
