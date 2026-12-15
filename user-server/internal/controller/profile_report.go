package controller

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type ProfileReportController struct {
	svc *service.ProfileReportService
}

func NewProfileReportController() *ProfileReportController {
	return &ProfileReportController{svc: service.NewProfileReportService()}
}

func (ctrl *ProfileReportController) Generate(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	actorID := getUserIDFromContext(c)
	if actorID == 0 {
		response.Error(c, http.StatusUnauthorized, "未登录或无权访问")
		return
	}
	var query service.ProfileReportQuery
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&query); err != nil {
			response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
			return
		}
	}
	result, err := ctrl.svc.Create(c.Request.Context(), actorID, query)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrProfileReportForbidden):
			response.Error(c, http.StatusForbidden, response.ErrPermissionDenied)
		case errors.Is(err, service.ErrProfileReportInvalid):
			response.Error(c, http.StatusBadRequest, response.ErrInvalidParams)
		default:
			response.ErrorFromDB(c, err, "生成画像报告失败")
		}
		return
	}
	response.Success(c, result, "生成成功")
}

func (ctrl *ProfileReportController) Download(c *gin.Context) {
	if _, ok := channelTenantID(c); !ok {
		return
	}
	actorID := getUserIDFromContext(c)
	if actorID == 0 {
		response.Error(c, http.StatusUnauthorized, "未登录或无权访问")
		return
	}
	key := c.Query("key")
	if key == "" {
		response.Error(c, http.StatusBadRequest, "key 不能为空")
		return
	}
	result, err := ctrl.svc.Download(c.Request.Context(), actorID, key)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrProfileReportForbidden):
			response.Error(c, http.StatusForbidden, response.ErrPermissionDenied)
		case errors.Is(err, service.ErrProfileReportExpired):
			response.Error(c, http.StatusGone, "画像报告已过期")
		default:
			response.ErrorFromDB(c, err, "下载画像报告失败")
		}
		return
	}
	ext := ".csv"
	contentType := "text/csv; charset=utf-8"
	if result.Format == "xlsx" {
		ext = ".xlsx"
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	c.Header("Cache-Control", "no-store")
	c.Header("X-Sensitive-Masked", strconv.FormatBool(result.Masked))
	c.Header("Content-Disposition", "attachment; filename=profile-report-"+strconv.FormatInt(time.Now().UnixNano(), 10)+ext)
	c.Data(http.StatusOK, contentType, result.Content)
}
