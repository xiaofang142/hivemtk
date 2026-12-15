package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

type ProfileTagSuggestionController struct {
	service *service.ProfileTagSuggestionService
}

func NewProfileTagSuggestionController(profileTagSuggestionService *service.ProfileTagSuggestionService) *ProfileTagSuggestionController {
	return &ProfileTagSuggestionController{service: profileTagSuggestionService}
}

func (c *ProfileTagSuggestionController) List(ctx *gin.Context) {
	accountID, err := parseProfileTagAccountID(ctx.Param("account_id"))
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	limit := 50
	if value := ctx.Query("limit"); value != "" {
		parsed, parseErr := strconv.Atoi(value)
		if parseErr != nil || parsed < 1 || parsed > 200 {
			response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
			return
		}
		limit = parsed
	}
	status := strings.TrimSpace(ctx.Query("status"))
	if status != "" && status != "pending" && status != "decided" {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	items, total, vocabularyVersion, vocabulary, err := c.service.List(ctx.Request.Context(), getUserIDFromContext(ctx), accountID, status, limit)
	if err != nil {
		writeProfileTagSuggestionError(ctx, err)
		return
	}
	response.Success(ctx, gin.H{"list": items, "total": total, "vocabulary_version": vocabularyVersion, "vocabulary": vocabulary}, "ok")
}

func (c *ProfileTagSuggestionController) Decide(ctx *gin.Context) {
	accountID, err := parseProfileTagAccountID(ctx.Param("account_id"))
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	var request struct {
		Action            string `json:"action"`
		Tag               string `json:"tag"`
		Category          string `json:"category"`
		RequestID         string `json:"request_id"`
		VocabularyVersion uint   `json:"vocabulary_version"`
	}
	if err := ctx.ShouldBindJSON(&request); err != nil || strings.TrimSpace(request.RequestID) == "" {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	result, err := c.service.Decide(ctx.Request.Context(), getUserIDFromContext(ctx), accountID, uint(id), service.ProfileTagSuggestionDecision{
		Action: request.Action, Tag: request.Tag, Category: request.Category,
		RequestID: request.RequestID, ExpectedVocabularyVersion: request.VocabularyVersion,
	})
	if err != nil {
		writeProfileTagSuggestionError(ctx, err)
		return
	}
	response.Success(ctx, result, "ok")
}

func parseProfileTagAccountID(raw string) (uint, error) {
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, errors.New(response.ErrInvalidParams)
	}
	return uint(id), nil
}

func writeProfileTagSuggestionError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrProfileTagSuggestionForbidden):
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
	case errors.Is(err, repository.ErrProfileTagSuggestionNotFound):
		response.Error(ctx, http.StatusNotFound, response.ErrResourceNotFound)
	case errors.Is(err, repository.ErrProfileTagSuggestionConflict):
		response.Error(ctx, http.StatusConflict, response.ErrBusinessError)
	case errors.Is(err, service.ErrProfileTagSuggestionInvalid):
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
	default:
		response.ErrorFromDB(ctx, err, "画像标签建议处理失败")
	}
}
