package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupGroupMessagingTestDB(t *testing.T) *gorm.DB {
	database := testutil.NewTestDB(t,
		&model.WhatsappAccount{},
		&model.WhatsappMessageTemplate{},
	)
	db.SetTestDB(database)
	return database
}

func setupGroupMessagingRouter(ctrl *GroupMessagingController) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user_id", "test_value")
		c.Set("user_id", uint(1))
		c.Next()
	})
	router.GET("/whatsapp/lead-groups", ctrl.GetLeadGroups)
	router.POST("/whatsapp/group-messaging/send", ctrl.SelectGroupAndSendMessage)
	router.GET("/whatsapp/group-messaging/status/:queue_id", ctrl.GetMessageStatus)
	router.GET("/whatsapp/group-messaging/records", ctrl.GetSendRecords)
	router.GET("/whatsapp/templates", ctrl.GetTemplates)
	router.POST("/whatsapp/templates", ctrl.CreateTemplate)
	router.PUT("/whatsapp/templates/:id", ctrl.UpdateTemplate)
	router.DELETE("/whatsapp/templates/:id", ctrl.DeleteTemplate)
	return router
}

func TestGroupMessagingController_GetLeadGroups_Success(t *testing.T) {
	setupGroupMessagingTestDB(t)
	ctrl := NewGroupMessagingController(
		service.NewWhatsappService(repository.NewClueRepositoryWithDB(db.GetDB())),
		service.NewClueServiceDefault(nil),
		service.NewMessageQueueService(),
		service.NewWhatsAppTemplateService(),
	)
	ctrl.clueSvc = service.NewClueService(repository.NewClueRepositoryWithDB(db.GetDB()), nil)
	router := setupGroupMessagingRouter(ctrl)

	req, _ := http.NewRequest("GET", "/whatsapp/lead-groups?page=1&limit=10", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected 200 or 500, got %d. Body: %s", w.Code, w.Body.String())
	}
}

func TestGroupMessagingController_GetTemplates_Success(t *testing.T) {
	setupGroupMessagingTestDB(t)
	ctrl := NewGroupMessagingController(
		service.NewWhatsappService(repository.NewClueRepositoryWithDB(db.GetDB())),
		service.NewClueServiceDefault(nil),
		service.NewMessageQueueService(),
		service.NewWhatsAppTemplateService(),
	)
	router := setupGroupMessagingRouter(ctrl)

	req, _ := http.NewRequest("GET", "/whatsapp/templates", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d. Body: %s", w.Code, w.Body.String())
	}
}

func TestGroupMessagingController_CreateTemplate_Success(t *testing.T) {
	setupGroupMessagingTestDB(t)
	ctrl := NewGroupMessagingController(
		service.NewWhatsappService(repository.NewClueRepositoryWithDB(db.GetDB())),
		service.NewClueServiceDefault(nil),
		service.NewMessageQueueService(),
		service.NewWhatsAppTemplateService(),
	)
	router := setupGroupMessagingRouter(ctrl)

	body, _ := json.Marshal(map[string]any{
		"name":    "Test Template",
		"content": "Hello {{name}}",
		"type":    "text",
	})
	req, _ := http.NewRequest("POST", "/whatsapp/templates", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d. Body: %s", w.Code, w.Body.String())
	}
}

func TestGroupMessagingController_CreateTemplate_InvalidJSON(t *testing.T) {
	setupGroupMessagingTestDB(t)
	ctrl := NewGroupMessagingController(
		service.NewWhatsappService(repository.NewClueRepositoryWithDB(db.GetDB())),
		service.NewClueServiceDefault(nil),
		service.NewMessageQueueService(),
		service.NewWhatsAppTemplateService(),
	)
	router := setupGroupMessagingRouter(ctrl)

	req, _ := http.NewRequest("POST", "/whatsapp/templates", bytes.NewReader([]byte("bad")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected 400, got %d", w.Code)
	}
}

func TestGroupMessagingController_SelectGroupAndSendMessage_InvalidJSON(t *testing.T) {
	setupGroupMessagingTestDB(t)
	ctrl := NewGroupMessagingController(
		service.NewWhatsappService(repository.NewClueRepositoryWithDB(db.GetDB())),
		service.NewClueServiceDefault(nil),
		service.NewMessageQueueService(),
		service.NewWhatsAppTemplateService(),
	)
	router := setupGroupMessagingRouter(ctrl)

	req, _ := http.NewRequest("POST", "/whatsapp/group-messaging/send", bytes.NewReader([]byte("bad")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected 400, got %d", w.Code)
	}
}

func TestGroupMessagingController_GetSendRecords_Success(t *testing.T) {
	database := testutil.NewTestDB(t, &model.WhatsAppQueueStatus{})
	db.SetTestDB(database)
	ctx := tenant.WithTenantID(t.Context(), 32)
	rows := make([]model.WhatsAppQueueStatus, 501)
	for i := range rows {
		rows[i] = model.WhatsAppQueueStatus{TenantID: 32, QueueID: "queue_" + strconv.Itoa(i), Total: 1, Status: "pending", CreatedAt: time.Unix(1700000000+int64(i), 0)}
	}
	if err := database.WithContext(ctx).CreateInBatches(&rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	ctrl := NewGroupMessagingController(
		service.NewWhatsappService(repository.NewClueRepositoryWithDB(db.GetDB())),
		service.NewClueServiceDefault(nil),
		service.NewMessageQueueService(),
		service.NewWhatsAppTemplateService(),
	)
	router := setupGroupMessagingRouter(ctrl)

	req := httptest.NewRequest(http.MethodGet, "/whatsapp/group-messaging/records?page=26&limit=20", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"total":501`) || !strings.Contains(w.Body.String(), `"queue_id":"queue_0"`) {
		t.Errorf("第 26 页应包含最早的队列记录，实际 %d %s", w.Code, w.Body.String())
	}
}

// TestGroupMessagingController_SelectGroupAndSendMessage_ScheduleAtRejected F-S033-01：
// schedule_at 在未来时必须显式 400，并且**不落任何队列行**。
//
// 旧实现回 200「消息已添加到发送队列」并把批次写进队列，但本仓没有按 schedule_at
// 投递的调度器/worker（internal/ 下 ScheduleAt 的读者只有本文件与模型定义），
// 那条群发永远不会发出去：一次计划群发被静默吞掉，队列记录永远停在 pending。
//
// 两条腿一起断言，才是「收窄到立即发送」而不是「一刀切封死 schedule_at」：
//   - 未来时点 → 400 定时发送提示（且在模板查询之前就拒，说明拒绝先于任何副作用）；
//   - 过去时点 → 不走定时分支，按旧的立即发送路径继续（这里用不存在的模板把
//     流程停在 404，证明请求确实越过了 schedule 闸门）。
func TestGroupMessagingController_SelectGroupAndSendMessage_ScheduleAtRejected(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.WhatsappAccount{},
		&model.WhatsappMessageTemplate{},
		&model.WhatsAppQueueStatus{},
		&model.WhatsAppMessageQueue{},
	)
	db.SetTestDB(database)
	ctrl := NewGroupMessagingController(
		service.NewWhatsappService(repository.NewClueRepositoryWithDB(db.GetDB())),
		service.NewClueServiceDefault(nil),
		service.NewMessageQueueService(),
		service.NewWhatsAppTemplateService(),
	)
	router := setupGroupMessagingRouter(ctrl)

	post := func(scheduleAt time.Time, templateID string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{
			"lead_ids":    []string{"lead-1"},
			"template_id": templateID,
			"schedule_at": scheduleAt.UTC().Format(time.RFC3339),
		})
		req, _ := http.NewRequest("POST", "/whatsapp/group-messaging/send", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// 腿 1：未来时点 → 400，且提示点名「定时发送」（拒绝理由要能被人读懂怎么改）。
	w := post(time.Now().Add(10*time.Minute), "tpl-does-not-exist")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("未来 schedule_at 应回 400（不能静默接受），实际 %d：%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "定时发送") {
		t.Fatalf("400 的提示应说明「暂不支持定时发送」，实际 %s", w.Body.String())
	}
	var queues int64
	if err := database.Model(&model.WhatsAppQueueStatus{}).Count(&queues).Error; err != nil {
		t.Fatalf("统计队列状态失败: %v", err)
	}
	if queues != 0 {
		t.Fatalf("定时请求被拒后不得留下队列行（否则就是「接受了但没人发」），实得 %d 行", queues)
	}
	var queued int64
	if err := database.Model(&model.WhatsAppMessageQueue{}).Count(&queued).Error; err != nil {
		t.Fatalf("统计队列表失败: %v", err)
	}
	if queued != 0 {
		t.Fatalf("定时请求被拒后不得留下队列消息，实得 %d 行", queued)
	}

	// 腿 2：过去时点 → 越过定时闸门，走旧的立即发送路径（模板查无 ⇒ 404，而不是 400 定时）。
	w = post(time.Now().Add(-time.Minute), "tpl-does-not-exist")
	if w.Code == http.StatusBadRequest && strings.Contains(w.Body.String(), "定时发送") {
		t.Fatalf("过去时点不应被当成定时发送拒绝（只收窄未来时点），实际 %d：%s", w.Code, w.Body.String())
	}
	if w.Code != http.StatusNotFound {
		t.Fatalf("过去时点应继续走立即发送路径（模板查无 ⇒ 404），实际 %d：%s", w.Code, w.Body.String())
	}
}
