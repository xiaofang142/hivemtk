// Package controller - GDPR DSAR 数据导出
package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/service"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// DataExportController GDPR DSAR 数据导出 API
type DataExportController struct {
	svc *service.DataExportService
}

// NewDataExportController 创建实例
func NewDataExportController() *DataExportController {
	return &DataExportController{
		svc: service.NewDataExportService(),
	}
}

// @Summary GET /api/gdpr/export/:customer_id
// @Tags      data-export
// @Router    /api/gdpr/export/{customer_id} [get]
// Export GET /api/gdpr/export/:customer_id
// 返回 JSON 流（Content-Type: application/json，带缩进便于人工查看）
func (c *DataExportController) Export(ctx *gin.Context) {
	customerID := ctx.Param("customer_id")
	if customerID == "" {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "customer_id 不能为空",
		})
		return
	}
	// 行级隔离：路由已登记在 model.DataScopeRow（middleware.DataScopeGuard 会拦），
	// handler 里再判一次是纵深防御——同一条命令将来若被别人挂到别的路径上，
	// 不会因为换了路由形状就把整包 PII 送出去。
	if !requireCustomerRowScope(ctx, customerID) {
		return
	}

	data, err := c.svc.ExportJSONForUser(ctx.Request.Context(), customerID, getUserIDFromContext(ctx))
	if err != nil {
		msg := err.Error()

		switch {
		case errors.Is(err, service.ErrCRMCustomerForbidden):
			response.Envelope(ctx, http.StatusForbidden, gin.H{"code": 403, "message": "无权导出该客户"})
		case strings.Contains(msg, "DSAR_001"):
			response.Envelope(ctx, http.StatusBadRequest, gin.H{"code": 400, "message": msg})
		case strings.Contains(msg, "DSAR_002") || utils.IsRecordNotFound(err) || strings.Contains(msg, "不存在"):
			response.Envelope(ctx, http.StatusNotFound, gin.H{"code": 404, "message": msg})
		default:
			logger.Errorf("data export failed: %v", err)
			response.Envelope(ctx, http.StatusInternalServerError, gin.H{"code": 500, "message": "导出失败，请稍后重试"})
		}
		return
	}

	ctx.Header("Content-Type", "application/json; charset=utf-8")
	ctx.Header("Content-Disposition",
		fmt.Sprintf(`attachment; filename="dsar_export_%s.json"`, customerID))
	ctx.Data(http.StatusOK, "application/json; charset=utf-8", data)

	_ = json.Marshal
}

// ManageDataExportController 管理端 GDPR 数据导出控制器
type ManageDataExportController struct {
	svc *service.DataExportService
}

// NewManageDataExportController 构造
func NewManageDataExportController() *ManageDataExportController {
	return &ManageDataExportController{svc: service.NewDataExportService()}
}

// @Summary GET /api/manage/data-export/:customer_id
// @Tags      manage-data-export
// @Router    /api/manage/data-export/{customer_id} [get]
// Export GET /api/manage/data-export/:customer_id
// data 用 json.RawMessage 嵌入原始导出 JSON
func (c *ManageDataExportController) Export(ctx *gin.Context) {
	customerID := ctx.Param("customer_id")
	if customerID == "" {
		response.Error(ctx, 400, "customer_id 不能为空")
		return
	}
	data, err := c.svc.ExportJSON(ctx.Request.Context(), customerID)
	if HandleServiceError(ctx, err) {
		return
	}
	response.Envelope(ctx, 200, gin.H{
		"code":    0,
		"message": "ok",
		"data":    json.RawMessage(data),
		"_meta": gin.H{
			"customer_id":  customerID,
			"size_bytes":   len(data),
			"generated_at": fmt.Sprintf("data_export:%s", customerID),
		},
	})
}
