// ab_experiment_reach_test.go —— F-S051-03 回归。
//
// 触达指标回灌端点此前对任意 experiment_id 返回「已接收」但不落库、不校验归属。
// 现在必须：参数非法 400；实验不存在/跨租户 404；非创建者非管理员 403；
// 合法请求明确 501（未持久化），绝不再返回成功。
package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/ops/model"

	"github.com/gin-gonic/gin"
)

func newReachMetricsRouter(ctrl *ABExperimentController, uid uint, role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(ctx *gin.Context) {
		ctx.Set("user_id", uid)
		if role != "" {
			ctx.Set("role", role)
		}
		ctx.Next()
	})
	r.POST("/reach-metrics", ctrl.PostReachMetrics)
	return r
}

func postReachMetrics(t *testing.T, r *gin.Engine, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/reach-metrics", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func validReachBody(experimentID uint) map[string]any {
	return map[string]any{
		"experiment_id":    experimentID,
		"channel":          "sms",
		"sent_count":       100,
		"delivered_count":  90,
		"open_count":       40,
		"click_count":      10,
		"conversion_count": 2,
	}
}

func TestPostReachMetrics_ValidRequestIsNotAcked(t *testing.T) {
	db := setupABExperimentTestDB(t)
	exp := &model.ABExperiment{Name: "reach", SourceType: "page", SourceID: "src-1", Status: "draft", CreatedBy: 1}
	if err := db.Create(exp).Error; err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	ctrl := NewABExperimentController()

	// 创建者：校验通过后必须 501，不能返回 200/「已接收」。
	w := postReachMetrics(t, newReachMetricsRouter(ctrl, 1, "user"), validReachBody(exp.ID))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("creator: expected 501, got %d body=%s", w.Code, w.Body.String())
	}
	if bytes.Contains(w.Body.Bytes(), []byte("已接收")) {
		t.Fatalf("501 body 不得声称已接收: %s", w.Body.String())
	}

	// 管理员可越过创建者限制，但依然只能拿到 501。
	w = postReachMetrics(t, newReachMetricsRouter(ctrl, 2, "admin"), validReachBody(exp.ID))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("admin: expected 501, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestPostReachMetrics_RejectsForeignExperiment(t *testing.T) {
	db := setupABExperimentTestDB(t)
	exp := &model.ABExperiment{Name: "reach", SourceType: "page", SourceID: "src-2", Status: "draft", CreatedBy: 1}
	if err := db.Create(exp).Error; err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	ctrl := NewABExperimentController()

	w := postReachMetrics(t, newReachMetricsRouter(ctrl, 2, "user"), validReachBody(exp.ID))
	if w.Code != http.StatusForbidden {
		t.Fatalf("same-tenant non-creator: expected 403, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestPostReachMetrics_ParamValidation(t *testing.T) {
	db := setupABExperimentTestDB(t)
	exp := &model.ABExperiment{Name: "reach", SourceType: "page", SourceID: "src-3", Status: "draft", CreatedBy: 1}
	if err := db.Create(exp).Error; err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	ctrl := NewABExperimentController()
	router := newReachMetricsRouter(ctrl, 1, "user")

	cases := []struct {
		name string
		body map[string]any
	}{
		{"missing experiment id", map[string]any{"channel": "sms", "sent_count": 1}},
		{"empty channel", map[string]any{"experiment_id": exp.ID, "channel": "  ", "sent_count": 1}},
		{"negative sent", func() map[string]any {
			b := validReachBody(exp.ID)
			b["sent_count"] = -1
			return b
		}()},
		{"negative conversion", func() map[string]any {
			b := validReachBody(exp.ID)
			b["conversion_count"] = -5
			return b
		}()},
	}
	for _, tc := range cases {
		if w := postReachMetrics(t, router, tc.body); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
	}

	// 不存在的实验 → 404（不能吞成 400/500）。
	body := validReachBody(exp.ID + 9999)
	if w := postReachMetrics(t, router, body); w.Code != http.StatusNotFound {
		t.Fatalf("unknown experiment: expected 404, got %d body=%s", w.Code, w.Body.String())
	}
}
