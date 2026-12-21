package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func customerMessageQuery(ctx *gin.Context) (service.CustomerMessageQuery, bool) {
	locate, err := strconv.ParseBool(ctx.DefaultQuery("locate_origin", "false"))
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return service.CustomerMessageQuery{}, false
	}
	limit, _ := strconv.Atoi(ctx.Query("limit"))
	accountID := strings.TrimSpace(ctx.Query("source_account_id"))
	if accountID == "" {
		accountID = strings.TrimSpace(ctx.Query("account_id"))
	}
	if accountID == "" {
		accountID = strings.TrimSpace(ctx.Query("profile_account"))
	}
	return service.CustomerMessageQuery{
		SourceKey:       strings.TrimSpace(ctx.Query("source_key")),
		SourceAccountID: accountID,
		AccountID:       accountID,
		SessionID:       strings.TrimSpace(ctx.Query("session_id")),
		MessageID:       strings.TrimSpace(ctx.Query("message_id")),
		AuthorID:        strings.TrimSpace(ctx.Query("author_id")),
		Cursor:          strings.TrimSpace(ctx.Query("cursor")),
		LocateOrigin:    locate,
		Limit:           limit,
	}, true
}

func replyCustomerMessages(ctx *gin.Context, page *service.CustomerMessagePage, err error) {
	if errors.Is(err, service.ErrCustomerMessageQuery) {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户沟通记录失败")
		return
	}
	response.Success(ctx, page, "获取成功")
}
