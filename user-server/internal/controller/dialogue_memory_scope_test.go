package controller

import (
	"context"
	"encoding/json"
	"errors"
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

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func dialogueMemoryScopeDB(t *testing.T) *gorm.DB {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	database := testutil.NewTestDB(t, &model.CustomerSession{}, &model.SessionMessage{}, &model.MessageHub{}, &model.DialogueMemory{}, &model.Customer{})
	middleware.SetOwnerLookup(service.NewDataScopeService().LookupOwner)
	t.Cleanup(func() { middleware.SetOwnerLookup(nil) })
	return database.WithContext(tenant.WithTenantID(context.Background(), 71))
}

func seedDialogueMemory(t *testing.T, database *gorm.DB, records ...any) {
	t.Helper()
	for _, record := range records {
		if err := database.Create(record).Error; err != nil {
			t.Fatalf("创建合成记录 %T 失败 %v", record, err)
		}
	}
}

func readDialogueMemory(t *testing.T, ctx context.Context, role string, userID uint, path string, status int) json.RawMessage {
	t.Helper()
	controller := NewDialogueMemoryController(service.NewDialogueMemoryService(nil))
	recorder := httptest.NewRecorder()
	request, _ := gin.CreateTestContext(recorder)
	request.Set("role", role)
	request.Set("user_id", userID)
	request.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/memory/"+path, nil)
	readers := map[string]gin.HandlerFunc{
		"list": controller.Stats, "short": controller.ShortTerm, "long": controller.LongTerm, "context": controller.BuildContext,
	}
	endpoint, _, _ := strings.Cut(path, "?")
	readers[endpoint](request)
	var envelope struct {
		Code json.RawMessage `json:"code"`
		Body json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil || recorder.Code != status {
		t.Fatalf("%s 应返回 HTTP %d，实际 %d，解析错误 %v", endpoint, status, recorder.Code, err)
	}
	if status == http.StatusOK {
		if string(envelope.Code) != "0" || len(envelope.Body) == 0 || string(envelope.Body) == "null" {
			t.Fatalf("%s 应返回成功信封及有效业务体", endpoint)
		}
	} else if string(envelope.Code) == "0" || strings.Contains(recorder.Body.String(), "排除-") {
		t.Fatalf("%s 拒绝时不应返回成功或泄漏内容", endpoint)
	}
	return envelope.Body
}

func TestDialogueMemoryController_VisibleSessionsBeforePagination(t *testing.T) {
	database := dialogueMemoryScopeDB(t)
	foreign := database.WithContext(tenant.WithTenantID(context.Background(), 72))
	updatedAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, row := range []struct {
		session, customer string
		agent             uint
	}{
		{"first", "buyer_%", 7}, {"other", "buyer_%", 8}, {"pool", "buyer_%", 0},
		{"second", "buyer_%", 7}, {"similar", "buyer-2", 7}, {"deleted", "buyer_%", 7},
		{"orphan", "buyer_%", 7}, {"foreign", "buyer_%", 7}, {" ", "buyer_%", 7},
	} {
		seedDialogueMemory(t, database, &model.DialogueMemory{SessionID: row.session, CustomerID: row.customer, UpdatedAt: updatedAt})
		session := &model.CustomerSession{SessionID: row.session, UserID: row.customer, AgentID: row.agent, GroupCode: "telegram", AccountID: "shop"}
		switch row.session {
		case "orphan":
			continue
		case "foreign":
			seedDialogueMemory(t, foreign, session, &model.DialogueMemory{SessionID: row.session, CustomerID: row.customer})
			continue
		case "deleted":
			session.DeletedAt = gorm.DeletedAt{Time: updatedAt, Valid: true}
		}
		seedDialogueMemory(t, database, session)
	}
	for _, scenario := range []struct {
		name, role, query string
		page, total       int
		sessions          []string
	}{
		{"员工首页", "staff", "customer_id=buyer_%25", 1, 3, []string{"second", "pool"}},
		{"员工末页", "customer_service", "customer_id=buyer_%25&page=2", 2, 3, []string{"first"}},
		{"员工空筛选", "staff", "customer_id=+", 1, 4, []string{"similar", "second"}},
		{"管理员首页", "admin", "", 1, 5, []string{"similar", "second"}},
		{"管理员第二页", "admin", "page=2", 2, 5, []string{"pool", "other"}},
		{"管理员末页", "admin", "page=3", 3, 5, []string{"first"}},
		{"超过末页", "staff", "page=3", 3, 4, []string{}},
		{"极大页码", "staff", "page=" + strconv.Itoa(math.MaxInt), math.MaxInt, 4, []string{}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			body := readDialogueMemory(t, database.Statement.Context, scenario.role, 7, "list?page_size=2&"+scenario.query, 200)
			var page struct {
				List     []model.DialogueMemory `json:"list"`
				Page     int                    `json:"page"`
				PageSize int                    `json:"page_size"`
				Total    int                    `json:"total"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				t.Fatal(err)
			}
			var sessions []string
			for _, memory := range page.List {
				if memory.TenantID != 71 {
					t.Fatal("列表出现其他租户记录")
				}
				sessions = append(sessions, memory.SessionID)
			}
			if page.List == nil || page.Page != scenario.page || page.PageSize != 2 || page.Total != scenario.total || !slices.Equal(sessions, scenario.sessions) {
				t.Fatalf("应为第 %d 页总计 %d 条 %v，实际第 %d 页每页 %d 条总计 %d 条 %v", scenario.page, scenario.total, scenario.sessions, page.Page, page.PageSize, page.Total, sessions)
			}
		})
	}
}

func TestDialogueMemoryController_SameChannelUserAcrossAccounts(t *testing.T) {
	database := dialogueMemoryScopeDB(t)
	ctx := database.Statement.Context
	foreign := database.WithContext(tenant.WithTenantID(context.Background(), 72))
	for _, account := range []string{"shop-a", "shop-b"} {
		sessionID := "sess_chat_" + account + "_buyer"
		seedDialogueMemory(t, foreign,
			&model.DialogueMemory{SessionID: sessionID, CustomerID: "buyer", Summary: "排除-异租户摘要"},
			&model.SessionMessage{SessionID: sessionID, SenderType: "user", Content: "排除-异租户消息"},
		)
		seedDialogueMemory(t, database,
			&model.CustomerSession{SessionID: sessionID, GroupCode: "telegram", AccountID: account, UserID: "buyer", AgentID: 7},
			&model.DialogueMemory{SessionID: sessionID, CustomerID: "buyer", Summary: "摘要-" + account},
			&model.SessionMessage{SessionID: sessionID, SenderType: "user", SenderID: "buyer", Content: "消息-" + account},
		)
	}
	var page struct {
		List  []model.DialogueMemory `json:"list"`
		Total int                    `json:"total"`
	}
	body := readDialogueMemory(t, ctx, "staff", 7, "list?customer_id=buyer", 200)
	if err := json.Unmarshal(body, &page); err != nil || page.Total != 2 || len(page.List) != 2 || page.List[0].SessionID == page.List[1].SessionID {
		t.Fatalf("应列出两个独立会话，实际共 %d 条，错误 %v", page.Total, err)
	}
	for _, row := range page.List {
		account := strings.TrimSuffix(strings.TrimPrefix(row.SessionID, "sess_chat_"), "_buyer")
		var memory model.DialogueMemory
		body = readDialogueMemory(t, ctx, "staff", 7, "long?session_id="+row.SessionID, 200)
		if err := json.Unmarshal(body, &memory); err != nil || memory.ID != row.ID || memory.Summary != "摘要-"+account || memory.TenantID != 71 {
			t.Fatal("长期记忆未命中所选账号的同租户记录")
		}
		var messages []dto.Message
		body = readDialogueMemory(t, ctx, "staff", 7, "short?session_id="+row.SessionID, 200)
		if err := json.Unmarshal(body, &messages); err != nil || len(messages) != 1 || messages[0].Content != "消息-"+account {
			t.Fatal("短期消息未命中所选账号的同租户记录")
		}
		var result struct{ Context string }
		body = readDialogueMemory(t, ctx, "staff", 7, "context?session_id="+row.SessionID, 200)
		if err := json.Unmarshal(body, &result); err != nil || !strings.Contains(result.Context, memory.Summary) || !strings.Contains(result.Context, messages[0].Content) || strings.Count(result.Context, "shop-") != 2 || strings.Contains(result.Context, "排除-") {
			t.Fatal("上下文必须仅含所选会话的摘要和短期消息")
		}
	}
}

func TestDialogueMemoryController_ChannelIdentityAndLegacyProfile(t *testing.T) {
	database := dialogueMemoryScopeDB(t)
	ctx := database.Statement.Context
	other := uint(8)
	seedDialogueMemory(t, database,
		&model.Customer{ID: "1042", UnifiedID: "other", OwnerAgentID: &other},
		&model.Customer{ID: "removed", UnifiedID: "removed", DeletedAt: gorm.DeletedAt{Time: time.Now(), Valid: true}},
		&model.Customer{ID: "legacy", UnifiedID: "unassigned"},
	)
	for _, row := range []struct{ session, user, oneID, customer string }{
		{"channel", "1042", "chat:1042", "1042"}, {"identity", "buyer", "removed", "removed"},
		{"old", "third", "chat:third", "legacy"}, {"private", "fourth", "chat:fourth", "1042"},
		{"deleted-profile", "fifth", "chat:fifth", "removed"},
	} {
		seedDialogueMemory(t, database,
			&model.CustomerSession{SessionID: row.session, AgentID: 7, UserID: row.user, OneID: row.oneID, GroupCode: "telegram", AccountID: "shop"},
			&model.DialogueMemory{SessionID: row.session, CustomerID: row.customer, Summary: "摘要-" + row.session},
			&model.SessionMessage{SessionID: row.session, SenderType: "user", SenderID: row.user, Content: "消息-" + row.session},
		)
	}
	for _, row := range []struct{ customer, session string }{{"1042", "channel"}, {"removed", "identity"}, {"legacy", "old"}} {
		t.Run(row.session, func(t *testing.T) {
			var page struct {
				List  []model.DialogueMemory `json:"list"`
				Total int                    `json:"total"`
			}
			body := readDialogueMemory(t, ctx, "staff", 7, "list?customer_id="+row.customer, 200)
			if err := json.Unmarshal(body, &page); err != nil || page.Total != 1 || len(page.List) != 1 || page.List[0].SessionID != row.session {
				t.Fatalf("应仅返回可见会话 %s，实际共 %d 条，错误 %v", row.session, page.Total, err)
			}
			var memory model.DialogueMemory
			body = readDialogueMemory(t, ctx, "staff", 7, "long?session_id="+row.session, 200)
			if err := json.Unmarshal(body, &memory); err != nil || memory.ID != page.List[0].ID || memory.Summary != "摘要-"+row.session || memory.CustomerID != row.customer {
				t.Fatal("长期记忆与列表行不一致")
			}
			var messages []dto.Message
			body = readDialogueMemory(t, ctx, "staff", 7, "short?session_id="+row.session, 200)
			if err := json.Unmarshal(body, &messages); err != nil || len(messages) != 1 || messages[0].Content != "消息-"+row.session {
				t.Fatal("短期记忆与列表行不一致")
			}
			var result struct{ Context string }
			body = readDialogueMemory(t, ctx, "staff", 7, "context?session_id="+row.session, 200)
			if err := json.Unmarshal(body, &result); err != nil || !strings.Contains(result.Context, memory.Summary) || !strings.Contains(result.Context, messages[0].Content) || strings.Contains(result.Context, "private") || strings.Contains(result.Context, "deleted-profile") {
				t.Fatal("上下文未按所选会话合并长短期记忆")
			}
		})
	}
	for _, endpoint := range []string{"short", "long", "context"} {
		t.Run(endpoint+"旧档案限制", func(t *testing.T) {
			readDialogueMemory(t, ctx, "staff", 7, endpoint+"?session_id=private", 403)
			readDialogueMemory(t, ctx, "staff", 7, endpoint+"?session_id=deleted-profile", 404)
		})
	}
}

func TestDialogueMemoryController_ReadOnlySession(t *testing.T) {
	database := dialogueMemoryScopeDB(t)
	ctx := database.Statement.Context
	seedDialogueMemory(t, database,
		&model.CustomerSession{SessionID: "pool", GroupCode: "telegram", AccountID: "shop", UserID: "buyer"},
		&model.CustomerSession{SessionID: "empty", GroupCode: "telegram", AccountID: "shop", UserID: "buyer", AgentID: 7},
		&model.CustomerSession{SessionID: "other", AgentID: 8},
		&model.MessageHub{ConversationID: "pool", GroupCode: "telegram", AccountID: "shop", SenderID: "buyer", Direction: "inbound", Content: "同键短消息"},
		&model.MessageHub{ConversationID: "pool", GroupCode: "telegram", AccountID: "other", SenderID: "buyer", Direction: "inbound", Content: "排除-其他账号"},
		&model.MessageHub{ConversationID: "pool", GroupCode: "feishu", AccountID: "shop", SenderID: "buyer", Direction: "inbound", Content: "排除-其他平台"},
		&model.MessageHub{ConversationID: "unrelated", GroupCode: "telegram", AccountID: "shop", SenderID: "buyer", Direction: "inbound", Content: "排除-其他对话"},
	)
	t.Run("同一用户的其他对话不能补入空会话", func(t *testing.T) {
		body := readDialogueMemory(t, ctx, "staff", 7, "short?session_id=empty", 200)
		if string(body) != "[]" {
			t.Fatal("没有明确归属的消息时应返回空数组")
		}
		body = readDialogueMemory(t, ctx, "staff", 7, "context?session_id=empty", 200)
		var count int64
		if err := database.Model(&model.DialogueMemory{}).Where("session_id = ?", "empty").Count(&count).Error; err != nil || count != 0 || strings.Contains(string(body), "同键短消息") || strings.Contains(string(body), "排除-") {
			t.Fatal("空会话构建上下文时不应借用其他对话或新建长期记忆")
		}
	})
	for _, endpoint := range []string{"short", "long", "context"} {
		t.Run(endpoint+"拒绝缺少或不可见的会话", func(t *testing.T) {
			readDialogueMemory(t, ctx, "staff", 7, endpoint+"?customer_id=buyer", 400)
			readDialogueMemory(t, ctx, "staff", 7, endpoint+"?session_id=other", 403)
			readDialogueMemory(t, ctx, "admin", 7, endpoint+"?session_id=missing", 404)
		})
		t.Run(endpoint, func(t *testing.T) {
			var before int64
			if err := database.Model(&model.DialogueMemory{}).Count(&before).Error; err != nil {
				t.Fatal(err)
			}
			body := readDialogueMemory(t, ctx, "staff", 7, endpoint+"?session_id=pool", 200)
			if endpoint == "long" {
				var memory model.DialogueMemory
				if err := json.Unmarshal(body, &memory); err != nil || memory.SessionID != "pool" || memory.ID != 0 {
					t.Error("无长期记录时应返回所选会话的未持久化空记忆")
				}
			} else if !strings.Contains(string(body), "同键短消息") || strings.Contains(string(body), "排除-") {
				t.Error("只应包含同平台、账号和会话的消息")
			}
			var count int64
			if err := database.Model(&model.DialogueMemory{}).Count(&count).Error; err != nil || count != before {
				t.Fatalf("GET 前后长期记忆行数应不变，实际 %d 到 %d，错误 %v", before, count, err)
			}
		})
	}
}

func TestDialogueMemoryController_InvalidScopeAndReadErrors(t *testing.T) {
	database := dialogueMemoryScopeDB(t)
	ctx := database.Statement.Context
	seedDialogueMemory(t, database, &model.CustomerSession{SessionID: "owned", AgentID: 7, UserID: "buyer", GroupCode: "telegram", AccountID: "shop"})
	for _, path := range []string{"list", "short?session_id=owned", "long?session_id=owned", "context?session_id=owned"} {
		t.Run(path, func(t *testing.T) {
			readDialogueMemory(t, context.Background(), "admin", 7, path, 403)
			readDialogueMemory(t, tenant.WithSystemScope(ctx), "admin", 7, path, 403)
			readDialogueMemory(t, ctx, "", 7, path, 403)
			readDialogueMemory(t, ctx, "staff", 0, path, 403)
		})
	}
	var failedTable string
	if err := database.Callback().Query().Before("gorm:query").Register("test:dialogue_memory_read_error", func(query *gorm.DB) {
		if query.Statement.Table == failedTable {
			query.AddError(errors.New("排除-内部错误 SQLSTATE 42703"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"customer_sessions", "dialogue_memories", "session_messages", "message_hub"} {
		t.Run(table, func(t *testing.T) {
			failedTable = table
			endpoints := []string{"short", "context"}
			if table == "dialogue_memories" {
				readDialogueMemory(t, ctx, "staff", 7, "list", 500)
			}
			if table == "customer_sessions" || table == "dialogue_memories" {
				endpoints = append(endpoints, "long")
			}
			for _, endpoint := range endpoints {
				t.Run(endpoint, func(t *testing.T) {
					readDialogueMemory(t, ctx, "staff", 7, endpoint+"?session_id=owned", 500)
				})
			}
		})
	}
}
