package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

func crmCustomerFilters(ctx *gin.Context) map[string]string {
	filters := make(map[string]string)
	for _, key := range []string{"keyword", "source_account_id", "owner_user_id", "company_id", "industry", "business_type", "requirement_category", "tag"} {
		if value := ctx.Query(key); value != "" {
			filters[key] = value
		}
	}
	return filters
}

func crmCustomerInput(request dto.CRMCustomerSaveRequest) service.CRMCustomerSave {
	input := service.CRMCustomerSave{Name: request.Name, Tags: request.Tags}
	for _, field := range []struct {
		value  *string
		target *string
		set    *bool
	}{
		{request.Phone, &input.Phone, &input.PhoneSet},
		{request.Email, &input.Email, &input.EmailSet},
		{request.Industry, &input.Industry, &input.IndustrySet},
		{request.BusinessType, &input.BusinessType, &input.BusinessTypeSet},
		{request.RequirementCategory, &input.RequirementCategory, &input.RequirementCategorySet},
		{request.SourceAccountID, &input.SourceAccountID, &input.SourceAccountSet},
		{request.SourceChannel, &input.SourceChannel, &input.SourceChannelSet},
	} {
		if field.value != nil {
			*field.target, *field.set = *field.value, true
		}
	}
	if request.OwnerUserID != nil {
		input.OwnerUserID, input.OwnerSet = *request.OwnerUserID, true
	}
	return input
}

func replyCRMResourceError(ctx *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrCRMCustomerForbidden):
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
	case errors.Is(err, service.ErrCRMCustomerFilter), errors.Is(err, service.ErrCRMClassification), errors.Is(err, service.ErrCRMResourceInput):
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
	default:
		response.ErrorFromDB(ctx, err, fallback)
	}
}
