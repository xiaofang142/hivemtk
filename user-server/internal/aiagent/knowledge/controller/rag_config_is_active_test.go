package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	knowledgerepo "hivemtk-user/internal/aiagent/knowledge/repository"
	"hivemtk-user/internal/aiagent/knowledge/service"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
)

func TestRagConfigController_UpdateRagProductIsActive(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	db := testutil.NewTestDB(t, &model.RagProduct{})
	repo := knowledgerepo.NewRagConfigRepository(db)
	svc := service.NewRagConfigService(repo, nil, nil, nil)
	ctrl := NewRagConfigController(svc)

	product := &model.RagProduct{
		Name:        "Controller Toggle",
		VectorTable: "vec_controller_toggle",
		IsActive:    true,
	}
	if err := repo.CreateRagProduct(ctx, product); err != nil {
		t.Fatalf("CreateRagProduct() error = %v", err)
	}

	update := func(body map[string]any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		router := gin.New()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPut, "/rag-config/products/"+product.ID, bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		router.PUT("/rag-config/products/:id", func(c *gin.Context) {
			c.Params = gin.Params{{Key: "id", Value: product.ID}}
			ctrl.UpdateRagProduct(c)
		})
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("PUT status = %d, body = %s", recorder.Code, recorder.Body.String())
		}
	}

	update(map[string]any{"name": product.Name, "is_active": false})
	inactive, err := repo.FindRagProductByIDOnly(ctx, product.ID)
	if err != nil || inactive == nil {
		t.Fatalf("FindRagProductByIDOnly() = %v, %v", inactive, err)
	}
	if inactive.IsActive {
		t.Fatal("PUT with is_active=false did not persist")
	}

	update(map[string]any{"name": "Controller Toggle Renamed"})
	stillInactive, err := repo.FindRagProductByIDOnly(ctx, product.ID)
	if err != nil || stillInactive == nil {
		t.Fatalf("FindRagProductByIDOnly() = %v, %v", stillInactive, err)
	}
	if stillInactive.IsActive {
		t.Fatal("PUT without is_active reset product to active")
	}

	update(map[string]any{"name": "Controller Toggle Renamed", "is_active": true})
	active, err := repo.GetRagProductByID(ctx, product.ID)
	if err != nil || active == nil {
		t.Fatalf("GetRagProductByID() = %v, %v", active, err)
	}
	if !active.IsActive {
		t.Fatal("PUT with is_active=true did not persist")
	}
}
