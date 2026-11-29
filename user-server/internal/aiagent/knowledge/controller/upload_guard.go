package controller

import (
	"errors"
	"net/http"
	"strconv"

	knowledgesvc "hivemtk-user/internal/aiagent/knowledge/service"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// maxMultipartOverheadBytes multipart 头/边界开销的宽限（1MB）。
// 业务上限仍由 service 的 MaxUploadFileSize 判定，这里只负责在解析前把
// 「明显超大」的请求挡在落盘之前（F-S066-02）。
const maxMultipartOverheadBytes int64 = 1 << 20

// maxStatsWindowDays 统计趋势窗口上限（F-S066-05）：
// 超过一年的窗口没有业务意义，却能让 make([]DailyTrendItem, 0, days) 吃掉数 GB 内存。
const maxStatsWindowDays = 365

// limitMultipartBody 在 ParseMultipartForm 之前给请求体套上读取上限。
//
// gin 的 MaxMultipartMemory 只决定内存/临时文件的分界，不限制总大小；
// multipart 又被 body_limit 中间件有意跳过，所以必须在每个上传 handler
// 自己套 MaxBytesReader，否则任意大的请求都会先写满宿主机临时盘。
func limitMultipartBody(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body,
		knowledgesvc.MaxUploadFileSize()+maxMultipartOverheadBytes)
}

// cleanupMultipartForm 清理 multipart 解析产生的临时文件。
// 必须在 handler 返回前调用；业务代码在调用期间已把文件复制进存储目录。
func cleanupMultipartForm(c *gin.Context) {
	if c.Request != nil && c.Request.MultipartForm != nil {
		_ = c.Request.MultipartForm.RemoveAll()
	}
}

// respondUploadParseError 把上传解析错误映射为 413/400。
func respondUploadParseError(c *gin.Context, err error, prefix string) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		response.Error(c, http.StatusRequestEntityTooLarge, "文件超过大小上限")
		return
	}
	response.Error(c, http.StatusBadRequest, prefix+err.Error())
}

// clampStatsDays 把 days 查询参数收敛到 [1, maxStatsWindowDays]。
func clampStatsDays(raw string, fallback int) int {
	days, err := strconv.Atoi(raw)
	if err != nil || days <= 0 {
		days = fallback
	}
	if days > maxStatsWindowDays {
		days = maxStatsWindowDays
	}
	return days
}
