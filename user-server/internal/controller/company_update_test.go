package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func TestCompanyController_ClearOnlySubmittedFields(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.Company{}, &model.SystemUser{}, &model.OperationLog{})
	ctx := tenant.WithTenantID(context.Background(), 6401)
	admin := model.SystemUser{TenantID: 6401, ID: 7, Username: "company-editor", Role: model.SystemUserRoleAdmin}
	company := model.Company{TenantID: 6401, ID: 64001, Name: "Example", Industry: "A", Region: "North", Domain: "example.test", Metadata: `{"extra":1}`, OwnerUserID: &admin.ID}
	if err := database.WithContext(ctx).Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&company).Error; err != nil {
		t.Fatal(err)
	}
	companyService := service.NewCompanyServiceDefault()
	controller := NewCompanyController(companyService)
	update := func(body string) *model.Company {
		t.Helper()
		recorder := httptest.NewRecorder()
		request, _ := gin.CreateTestContext(recorder)
		request.Request = httptest.NewRequest(http.MethodPut, "/companies/64001", strings.NewReader(body)).WithContext(ctx)
		request.Params = gin.Params{{Key: "id", Value: "64001"}}
		request.Set("user_id", admin.ID)
		controller.Update(request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("编辑响应 %d %s", recorder.Code, recorder.Body.String())
		}
		stored, err := companyService.GetByID(ctx, company.ID)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	stored := update(`{"name":"First","domain":""}`)
	if stored.Name != "First" || stored.Domain != "" || stored.Industry != "A" || stored.Region != "North" {
		t.Errorf("单独清空官网后读回 %q %q %q %q", stored.Name, stored.Domain, stored.Industry, stored.Region)
	}
	stored = update(`{"name":"Second","industry":"","region":""}`)
	if stored.Name != "Second" || stored.Industry != "" || stored.Region != "" || stored.Domain != "" || !strings.Contains(stored.Metadata, `"extra"`) || stored.OwnerUserID == nil || *stored.OwnerUserID != admin.ID {
		t.Errorf("清空行业和地区后读回 %+v", stored)
	}
}
