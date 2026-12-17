package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
)

func TestWorkflowRevisionHTTP_RejectsMissingOrInvalidRevision(t *testing.T) {
	for _, operation := range []string{"update", "publish"} {
		t.Run(operation, func(t *testing.T) {
			for _, scenario := range []struct {
				name     string
				fragment string
			}{
				{name: "missing"},
				{name: "null", fragment: `,"expected_revision":null`},
				{name: "negative", fragment: `,"expected_revision":-1`},
				{name: "string", fragment: `,"expected_revision":"0"`},
				{name: "fraction", fragment: `,"expected_revision":0.5`},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					ctrl := NewWorkflowOrchestratorController(nil)
					router := setupWorkflowGinEngine()
					method, path := http.MethodPut, "/workflows/versions/1"
					body := `{"name":"draft","definition":{"nodes":[{"id":"start","type":"trigger"}]}` + scenario.fragment + `}`
					if operation == "publish" {
						method, path = http.MethodPost, path+"/publish"
						body = `{"ignored":true` + scenario.fragment + `}`
						router.POST("/workflows/versions/:id/publish", ctrl.PublishVersion)
					} else {
						router.PUT("/workflows/versions/:id", ctrl.UpdateVersion)
					}
					req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
					req.Header.Set("Content-Type", "application/json")
					recorder := httptest.NewRecorder()
					router.ServeHTTP(recorder, req)
					if recorder.Code != http.StatusBadRequest {
						t.Fatalf("非法修订号应在调用 service 前返回 400，实际 %d %s", recorder.Code, recorder.Body.String())
					}
				})
			}
		})
	}
}

func TestWorkflowRevisionHTTP_TwoEditorsConflictWithoutOverwrite(t *testing.T) {
	database := setupWorkflowTestDB(t)
	ctrl := setupWorkflowOrchestratorController(database)
	router := setupWorkflowGinEngine()
	router.GET("/workflows/versions/:id", ctrl.GetVersion)
	router.PUT("/workflows/versions/:id", ctrl.UpdateVersion)
	router.POST("/workflows/versions/:id/publish", ctrl.PublishVersion)
	version := &model.WorkflowVersion{
		WorkflowID: "http-revision-editors", Version: 1, Name: "original", CreatedBy: "original-author",
		Definition: model.JSONMap{"nodes": []any{map[string]any{"id": "original", "type": "trigger"}}},
		Status:     model.WorkflowStatusDraft,
	}
	if err := database.Create(version).Error; err != nil {
		t.Fatalf("创建草稿失败: %v", err)
	}
	path := fmt.Sprintf("/workflows/versions/%d", version.ID)
	checked := httptest.NewRecorder()
	router.ServeHTTP(checked, httptest.NewRequest(http.MethodGet, path, nil))
	if checked.Code != http.StatusOK {
		t.Fatalf("预检查失败: %d %s", checked.Code, checked.Body.String())
	}
	var checkedVersion struct {
		Data model.WorkflowVersion `json:"data"`
	}
	if err := json.Unmarshal(checked.Body.Bytes(), &checkedVersion); err != nil {
		t.Fatalf("解析预检查失败: %v", err)
	}
	if checkedVersion.Data.Revision != 0 {
		t.Fatalf("初始 revision 应为 0，实际 %d", checkedVersion.Data.Revision)
	}
	request, accepted := requestJSON(http.MethodPut, path, map[string]any{
		"name": "second-author", "expected_revision": checkedVersion.Data.Revision,
		"definition": map[string]any{"nodes": []any{map[string]any{"id": "second-author", "type": "trigger"}}},
	})
	router.ServeHTTP(accepted, request)
	if accepted.Code != http.StatusOK {
		t.Fatalf("明确 revision 0 应接受: %d %s", accepted.Code, accepted.Body.String())
	}
	for _, operation := range []string{"update", "publish"} {
		t.Run(operation, func(t *testing.T) {
			method, target := http.MethodPut, path
			body := map[string]any{
				"name": "stale-first-author", "definition": checkedVersion.Data.Definition,
				"expected_revision": checkedVersion.Data.Revision,
			}
			if operation == "publish" {
				method, target = http.MethodPost, path+"/publish"
			}
			request, recorder := requestJSON(method, target, body)
			router.ServeHTTP(recorder, request)
			var envelope struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("解析冲突响应失败: %v", err)
			}
			if recorder.Code != http.StatusConflict || envelope.Code != string(utils.ErrorCodeWorkflowStateConflict) {
				t.Fatalf("陈旧修订应返回专用 409，实际 %d %s", recorder.Code, recorder.Body.String())
			}
		})
	}
	var stored model.WorkflowVersion
	if err := database.First(&stored, version.ID).Error; err != nil {
		t.Fatalf("回读冲突后数据失败: %v", err)
	}
	if stored.Name != "second-author" || stored.Revision != 1 || stored.Status != model.WorkflowStatusDraft || stored.CreatedBy != "original-author" {
		t.Fatalf("冲突后应保留 B 的草稿与创建者，实际 %+v", stored)
	}
	request, published := requestJSON(http.MethodPost, path+"/publish", map[string]any{"expected_revision": stored.Revision})
	router.ServeHTTP(published, request)
	if published.Code != http.StatusOK {
		t.Fatalf("明确确认最新修订应能发布，实际 %d %s", published.Code, published.Body.String())
	}
}

func TestWorkflowRevisionHTTP_MissingVersionWithValidRevisionIsNotFound(t *testing.T) {
	database := setupWorkflowTestDB(t)
	ctrl := setupWorkflowOrchestratorController(database)
	router := setupWorkflowGinEngine()
	router.PUT("/workflows/versions/:id", ctrl.UpdateVersion)
	router.POST("/workflows/versions/:id/publish", ctrl.PublishVersion)
	for _, operation := range []string{"update", "publish"} {
		t.Run(operation, func(t *testing.T) {
			method, path := http.MethodPut, "/workflows/versions/999999"
			if operation == "publish" {
				method, path = http.MethodPost, path+"/publish"
			}
			request, recorder := requestJSON(method, path, map[string]any{
				"name": "missing", "expected_revision": 0,
				"definition": map[string]any{"nodes": []any{map[string]any{"id": "start", "type": "trigger"}}},
			})
			router.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusNotFound {
				t.Fatalf("有效修订号的不存在版本应返回 404，实际 %d %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestWorkflowRevisionHTTP_PublishExplicitZeroRevision(t *testing.T) {
	database := setupWorkflowTestDB(t)
	ctrl := setupWorkflowOrchestratorController(database)
	router := setupWorkflowGinEngine()
	router.POST("/workflows/versions/:id/publish", ctrl.PublishVersion)
	version := &model.WorkflowVersion{
		WorkflowID: "http-publish-zero", Version: 1, Name: "initial", Status: model.WorkflowStatusDraft,
		Definition: model.JSONMap{"nodes": []any{map[string]any{"id": "start", "type": "trigger"}}},
	}
	if err := database.Create(version).Error; err != nil {
		t.Fatalf("创建草稿失败: %v", err)
	}
	request, recorder := requestJSON(http.MethodPost, fmt.Sprintf("/workflows/versions/%d/publish", version.ID),
		map[string]any{"expected_revision": 0})
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("发布应接受显式 revision 0，实际 %d %s", recorder.Code, recorder.Body.String())
	}
	var stored model.WorkflowVersion
	if err := database.First(&stored, version.ID).Error; err != nil {
		t.Fatalf("回读发布结果失败: %v", err)
	}
	if stored.Revision != 1 || stored.Status != model.WorkflowStatusPublished {
		t.Fatalf("发布应原子递增 revision 并转换状态，实际 %+v", stored)
	}
}
