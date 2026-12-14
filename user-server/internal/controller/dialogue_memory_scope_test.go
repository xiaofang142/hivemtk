package controller

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func dialogueMemoryTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	return testutil.NewTestDB(t, &model.CustomerSession{}, &model.DialogueMemory{}, &model.MessageHub{}, &model.Customer{})
}

func dialogueMemoryGET(ctx context.Context, role, path string) *httptest.ResponseRecorder {
	controller := NewDialogueMemoryController(service.NewDialogueMemoryService(nil))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user_id", uint(7))
		c.Set("role", role)
		c.Next()
	})
	router.GET("/api/memory/list", controller.Stats)
	router.GET("/api/memory/short", controller.ShortTerm)
	router.GET("/api/memory/long", controller.LongTerm)
	router.GET("/api/memory/context", controller.BuildContext)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/memory/"+path, nil))
	return recorder
}

func TestDialogueMemoryController_ListFiltersBeforePagination(t *testing.T) {
	database := dialogueMemoryTestDB(t)
	middleware.SetOwnerLookup(service.NewDataScopeService().LookupOwner)
	t.Cleanup(func() { middleware.SetOwnerLookup(nil) })
	ctx := tenant.WithTenantID(context.Background(), 71)
	otherTenant := tenant.WithTenantID(context.Background(), 72)
	create := func(ctx context.Context, record any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(record).Error; err != nil {
			t.Fatalf("准备列表数据失败 %v", err)
		}
	}
	otherAgent := uint(8)
	create(ctx, &model.Customer{ID: "private", UnifiedID: "private", OwnerAgentID: &otherAgent})
	create(ctx, &model.Customer{ID: "unowned", UnifiedID: "unowned"})
	deletedCustomer := &model.Customer{ID: "deleted-customer", UnifiedID: "deleted-customer"}
	create(ctx, deletedCustomer)
	if err := database.WithContext(ctx).Delete(deletedCustomer).Error; err != nil {
		t.Fatal(err)
	}
	create(otherTenant, &model.Customer{ID: "user_%", UnifiedID: "user_%", OwnerAgentID: &otherAgent})
	updatedAt := time.Now().UTC()
	for _, row := range []struct {
		sessionID, customerID string
		agentID               uint
	}{
		{"mine", "user_%", 7}, {"other", "user_%", 8}, {"pool", "user_%", 0},
		{"legacy", "unowned", 7}, {"no-customer", "", 7}, {"private-session", "private", 7},
		{"deleted", "user_%", 7}, {"orphan", "user_%", 7}, {"foreign-session", "user_%", 7},
		{"", "", 7}, {"   ", "", 7}, {"removed", "deleted-customer", 7},
	} {
		create(ctx, &model.DialogueMemory{SessionID: row.sessionID, CustomerID: row.customerID, UpdatedAt: updatedAt})
		session := &model.CustomerSession{SessionID: row.sessionID, AgentID: row.agentID, UserID: row.customerID, OneID: row.customerID}
		switch row.sessionID {
		case "orphan":
			continue
		case "legacy":
			session.UserID, session.OneID = "legacy-user", "legacy-one"
		case "foreign-session":
			create(otherTenant, session)
			continue
		}
		create(ctx, session)
		if row.sessionID == "deleted" {
			if err := database.WithContext(ctx).Delete(session).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	create(otherTenant, &model.DialogueMemory{SessionID: "foreign-session", CustomerID: "user_%"})
	for _, test := range []struct {
		name, role, query string
		page, size, total int
		sessions          []string
	}{
		{"员工第1页", "staff", "page_size=2", 1, 2, 4, []string{"no-customer", "legacy"}},
		{"员工第2页", "staff", "customer_id=+&page=2&limit=2", 2, 2, 4, []string{"pool", "mine"}},
		{"会话标识精确搜索", "customer_service", "customer_id=+user_%25+", 1, 20, 2, []string{"pool", "mine"}},
		{"旧档案标识", "staff", "customer_id=unowned", 1, 20, 1, []string{"legacy"}},
		{"未匹配的标识", "staff", "customer_id=user", 1, 20, 0, []string{}},
		{"他人档案重名", "staff", "customer_id=private", 1, 20, 0, []string{}},
		{"管理员仍受租户和会话限制", "admin", "", 1, 20, 7, []string{"removed", "private-session", "no-customer", "legacy", "pool", "other", "mine"}},
		{"超出末页", "admin", "page=" + strconv.Itoa(math.MaxInt) + "&page_size=2", math.MaxInt, 2, 7, []string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := dialogueMemoryGET(ctx, test.role, "list?"+test.query)
			var response struct {
				Code int `json:"code"`
				Page struct {
					List     []model.DialogueMemory `json:"list"`
					Total    int                    `json:"total"`
					Page     int                    `json:"page"`
					PageSize int                    `json:"page_size"`
				} `json:"data"`
			}
			if recorder.Code != http.StatusOK || json.Unmarshal(recorder.Body.Bytes(), &response) != nil || response.Code != 0 {
				t.Fatalf("列表应成功，实际 %d %s", recorder.Code, recorder.Body.String())
			}
			page := response.Page
			var sessions []string
			for _, memory := range page.List {
				if memory.TenantID != 71 {
					t.Fatalf("列表混入租户 %d", memory.TenantID)
				}
				sessions = append(sessions, memory.SessionID)
			}
			if page.Page != test.page || page.PageSize != test.size || page.Total != test.total || page.List == nil || !slices.Equal(sessions, test.sessions) {
				t.Fatalf("期望第 %d 页每页 %d 条共 %d 条 %q，实际第 %d 页每页 %d 条共 %d 条 %q", test.page, test.size, test.total, test.sessions, page.Page, page.PageSize, page.Total, sessions)
			}
		})
	}
}

func TestDialogueMemoryController_RequiresTenantAndRole(t *testing.T) {
	database := dialogueMemoryTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	if err := database.WithContext(ctx).Create(&model.CustomerSession{SessionID: "mine"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.DialogueMemory{SessionID: "mine", Summary: "私有记忆"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, request := range []struct {
		ctx  context.Context
		role string
	}{{context.Background(), "admin"}, {tenant.WithSystemScope(ctx), "admin"}, {ctx, ""}} {
		for _, path := range []string{"list", "short?session_id=mine", "long?session_id=mine", "context?session_id=mine"} {
			recorder := dialogueMemoryGET(request.ctx, request.role, path)
			if recorder.Code != http.StatusForbidden || strings.Contains(recorder.Body.String(), "私有记忆") {
				t.Errorf("%s 缺少有效身份应被拒绝，实际 %d %s", path, recorder.Code, recorder.Body.String())
			}
		}
	}
}

func TestDialogueMemoryController_ReadOnlySession(t *testing.T) {
	database := dialogueMemoryTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	for _, record := range []any{
		&model.CustomerSession{SessionID: "mine", AgentID: 7},
		&model.CustomerSession{SessionID: "pool"},
		&model.CustomerSession{SessionID: "other", AgentID: 8},
		&model.CustomerSession{SessionID: "empty"},
		&model.DialogueMemory{SessionID: "mine", CustomerID: "user", Summary: "会话摘要"},
		&model.MessageHub{ConversationID: "pool", Direction: "inbound", Content: "仅有短期消息"},
	} {
		if err := database.WithContext(ctx).Create(record).Error; err != nil {
			t.Fatalf("准备详情数据失败 %v", err)
		}
	}
	for _, test := range []struct {
		path, role string
		status     int
		content    string
	}{
		{"context", "admin", 400, ""},
		{"context?customer_id=user", "admin", 400, ""},
		{"context?session_id=+", "staff", 400, ""},
		{"long?customer_id=user", "staff", 400, ""},
		{"short?customer_id=user", "staff", 400, ""},
		{"short?session_id=other", "staff", 403, ""},
		{"short?session_id=pool", "staff", 200, "仅有短期消息"},
		{"long?session_id=other", "staff", 403, ""},
		{"context?session_id=other&customer_id=user", "staff", 403, ""},
		{"long?session_id=absent", "admin", 404, ""},
		{"context?session_id=absent", "admin", 404, ""},
		{"long?session_id=mine", "staff", 200, "会话摘要"},
		{"context?session_id=+mine+&customer_id=ignored", "staff", 200, "会话摘要"},
		{"context?session_id=pool", "staff", 200, "仅有短期消息"},
		{"long?session_id=empty", "staff", 200, `"session_id":"empty"`},
	} {
		t.Run(test.path, func(t *testing.T) {
			var before int64
			if err := database.WithContext(ctx).Model(&model.DialogueMemory{}).Count(&before).Error; err != nil {
				t.Fatal(err)
			}
			recorder := dialogueMemoryGET(ctx, test.role, test.path)
			if recorder.Code != test.status || !strings.Contains(recorder.Body.String(), test.content) {
				t.Errorf("期望 %d 且包含 %q，实际 %d %s", test.status, test.content, recorder.Code, recorder.Body.String())
			}
			var count int64
			if err := database.WithContext(ctx).Model(&model.DialogueMemory{}).Count(&count).Error; err != nil || count != before {
				t.Fatalf("读取后应仍有 %d 条记忆，实际 %d，错误 %v", before, count, err)
			}
		})
	}
}
