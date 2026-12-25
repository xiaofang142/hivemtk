//go:build integration

package router

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/bridge"
	"hivemtk-user/internal/channelgw"
	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type routerInboxAcceptance struct {
	database  *gorm.DB
	server    *httptest.Server
	groupCode string
	tokens    map[uint]string
	password  string
}

type routerAcceptanceEnvelope struct {
	Code json.RawMessage `json:"code"`
	Data json.RawMessage `json:"data"`
}

type routerAcceptancePage[T any] struct {
	List  []T   `json:"list"`
	Total int64 `json:"total"`
}

func newRouterInboxAcceptance(t *testing.T) *routerInboxAcceptance {
	t.Helper()
	previousMode, previousEdition := tenant.CurrentMode(), edition.Current()
	previousTestMode, previousDB := middleware.IsTestMode, dbutil.GetDB()
	t.Cleanup(func() {
		tenant.SetMode(previousMode)
		edition.ResetForTest(previousEdition)
		middleware.IsTestMode = previousTestMode
		dbutil.SetTestDB(previousDB)
		middleware.SetMenuGrantProvider(nil)
		middleware.SetOwnerLookup(nil)
		middleware.SetModuleGateChecker(nil)
		middleware.SetSubscriptionLockChecker(nil)
		service.NewModuleGateService().Invalidate()
	})
	t.Setenv("INSTALL_LOCK_PATH", filepath.Join(t.TempDir(), "install.lock"))
	t.Setenv("USER_WEB_DIST", t.TempDir())
	t.Setenv("BRIDGE_INGEST_AUTH", "on")
	t.Setenv("ALLOWED_WS_ORIGINS", "http://127.0.0.1:18211")
	t.Setenv("FIELD_ENCRYPTION_KEY", "029-isolated-router-field-encryption-key")
	tenant.SetMode(tenant.ModeOff)
	edition.ResetForTest(edition.TypeCustom)
	middleware.IsTestMode = false
	database := testutil.NewTestDB(t,
		&model.Tenant{}, &model.SystemUser{}, &model.TenantSubscriptionMirror{}, &model.TenantModule{},
		&model.ChannelAccount{}, &model.PlatformChannelAccount{}, &model.MessageHub{}, &model.InboxConversation{},
	)
	var databaseName string
	if err := database.Raw("SELECT current_database()").Scan(&databaseName).Error; err != nil {
		t.Fatalf("读取隔离数据库名称失败：%v", err)
	}
	if os.Getenv("POSTGRES_TEST_HOST") != "127.0.0.1" || os.Getenv("POSTGRES_TEST_PORT") != "8217" || !strings.HasPrefix(databaseName, "user_db_test") {
		t.Fatal("完整路由验收仅允许本机8217专用测试数据库")
	}
	dbutil.SetTestDB(database)
	dbutil.AutoMigrate()
	migrationContext := tenant.WithSystemScope(context.Background())
	migrationService := migration.NewMigrationServiceDefault(migration.NewMigrationRegistry(), migrations.RegisterMigrations)
	task, err := migrationService.ExecuteUpgrade(migrationContext, "", "")
	if err != nil || task == nil {
		t.Fatalf("生产版本迁移启动失败：task=%v err=%v", task, err)
	}
	if err := migrationService.WaitForTask(migrationContext, task.ID, 2*time.Minute); err != nil {
		t.Fatalf("生产版本迁移未完成：%v", err)
	}
	systemDB := database.WithContext(migrationContext)
	for _, table := range []any{&model.PlatformChannelAccount{}, &model.LeadNotifyOutbox{}, &model.LeadNotifyDelivery{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisReceipt{}} {
		if !systemDB.Migrator().HasTable(table) {
			t.Fatalf("生产迁移缺少029持久表：%T", table)
		}
	}
	f := &routerInboxAcceptance{database: systemDB, tokens: make(map[uint]string), password: rand.Text()}
	var group model.ChannelGroup
	if err := systemDB.Where("code = ? AND tenant_id = ?", "sagex", 0).First(&group).Error; err != nil {
		t.Fatalf("生产版本迁移未创建规范渠道分组：%v", err)
	}
	f.groupCode = group.Code
	end := time.Now().Add(24 * time.Hour)
	for id := uint(1); id <= 2; id++ {
		tenantRow := model.Tenant{ID: id, Code: fmt.Sprintf("029-router-%d", id), Name: "029隔离租户", Status: model.TenantStatusActive}
		user := model.SystemUser{ID: 290200 + id, TenantID: id, Username: fmt.Sprintf("029-router-admin-%d", id), Password: f.password, Role: "admin", DataScope: "all", Status: 1, Enabled: true}
		mirror := model.TenantSubscriptionMirror{ID: id, TenantID: id, Status: model.SubscriptionStatusActive, CurrentPeriodEnd: &end, FetchedAt: time.Now()}
		for _, row := range []any{&tenantRow, &user, &mirror} {
			if err := systemDB.Create(row).Error; err != nil {
				t.Fatalf("创建隔离登录与订阅数据失败：%v", err)
			}
		}
		for _, metadata := range model.ModuleCatalogMeta {
			row := model.TenantModule{TenantID: id, ModuleKey: metadata.Key, Status: model.TenantModuleActive, Source: model.TenantModuleSourceManual, Category: metadata.Category, MenuKeys: "[]", ActivatedAt: time.Now()}
			if err := systemDB.Create(&row).Error; err != nil {
				t.Fatalf("创建隔离模块镜像失败：%v", err)
			}
		}
	}
	tenant.SetMode(tenant.ModeOn)
	service.NewModuleGateService().Invalidate()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	Setup(engine, database)
	f.server = httptest.NewServer(engine)
	f.server.Client().Timeout = 30 * time.Second
	t.Cleanup(f.server.Close)
	t.Logf("生产基础迁移、完整版本迁移和router.Setup完成，隔离数据库=%s", databaseName)
	return f
}

func (f *routerInboxAcceptance) request(t *testing.T, method, path string, tenantID uint, payload any, identifyCode string, expectedHTTP int, expectedCode string) (routerAcceptanceEnvelope, []byte, []*http.Cookie) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("编码完整路由请求失败：%v", err)
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, f.server.URL+path, body)
	if err != nil {
		t.Fatalf("创建完整路由请求失败：%v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if tenantID != 0 {
		request.Header.Set("Authorization", "Bearer "+f.tokens[tenantID])
	}
	if identifyCode != "" {
		request.Header.Set("X-Channel-Identify-Code", identifyCode)
	}
	response, err := f.server.Client().Do(request)
	if err != nil {
		t.Fatalf("完整路由真实HTTP请求失败：%v", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("读取完整路由HTTP响应失败：%v", err)
	}
	var result routerAcceptanceEnvelope
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("解析完整路由响应失败：%s %s status=%d err=%v", method, path, response.StatusCode, err)
	}
	if response.StatusCode != expectedHTTP || expectedCode != "" && string(result.Code) != expectedCode {
		t.Fatalf("完整路由响应不符：%s %s HTTP=%d code=%s wantHTTP=%d wantCode=%s", method, path, response.StatusCode, result.Code, expectedHTTP, expectedCode)
	}
	t.Logf("完整路由真实HTTP：%s %s → %d code=%s", method, path, response.StatusCode, result.Code)
	return result, raw, response.Cookies()
}

func decodeRouterAcceptance[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("解析完整路由业务数据失败：%v", err)
	}
	return result
}

func (f *routerInboxAcceptance) login(t *testing.T, id uint) {
	t.Helper()
	payload := map[string]any{"username": fmt.Sprintf("029-router-admin-%d", id), "password": f.password, "tenant_code": fmt.Sprintf("029-router-%d", id)}
	response, _, cookies := f.request(t, http.MethodPost, "/api/auth/login", 0, payload, "", http.StatusOK, "0")
	login := decodeRouterAcceptance[service.LoginResponse](t, response.Data)
	if login.Token == "" || login.NeedMFA || login.TenantID != id || login.User == nil || login.User.ID != 290200+id {
		t.Fatal("真实登录未返回预期用户、租户和令牌")
	}
	protectedCookie := false
	for _, cookie := range cookies {
		protectedCookie = protectedCookie || cookie.HttpOnly && cookie.Value != ""
	}
	if !protectedCookie {
		t.Fatal("真实登录未设置HttpOnly认证cookie")
	}
	f.tokens[id] = login.Token
}

func (f *routerInboxAcceptance) accountPayload(name string) map[string]any {
	return map[string]any{"group_code": f.groupCode, "name": name, "type": "dm", "data_scope": "{}", "status": 1}
}

func (f *routerInboxAcceptance) detail(t *testing.T, tenantID, accountID uint) dto.ChannelAccountDetail {
	t.Helper()
	response, _, _ := f.request(t, http.MethodGet, fmt.Sprintf("/api/channel-accounts/%d", accountID), tenantID, nil, "", http.StatusOK, "0")
	return decodeRouterAcceptance[dto.ChannelAccountDetail](t, response.Data)
}

func TestInboxPolicyRouterAcceptance_ProductionAssembly(t *testing.T) {
	f := newRouterInboxAcceptance(t)
	t.Run("real_login_and_anonymous_rejection", func(t *testing.T) {
		f.request(t, http.MethodGet, "/api/inbox/conversations", 0, nil, "", http.StatusUnauthorized, "")
		f.request(t, http.MethodPost, "/api/auth/login", 0, map[string]any{"username": "029-router-admin-1", "password": "wrong-password", "tenant_code": "029-router-1"}, "", http.StatusUnauthorized, "")
		f.login(t, 1)
		f.login(t, 2)
	})
	if len(f.tokens) != 2 {
		t.Fatal("实际登录前置条件未满足")
	}
	accounts := make(map[uint][]dto.ChannelAccountDetail)
	createAcceptanceAgent := func(agentCode, name, agentType, persona string) uint {
		t.Helper()
		var id uint
		if err := f.database.Raw(`INSERT INTO ai_agents
			(tenant_id, agent_code, name, agent_type, agent_mode, persona, status, rag_top_k, confidence_threshold, created_at, updated_at)
			VALUES (1, ?, ?, ?::agent_type_enum, 'passive', ?, 1, 3, 0.7, NOW(), NOW())
			RETURNING id`, agentCode, name, agentType, persona).Scan(&id).Error; err != nil {
			t.Fatalf("创建路由验收智能体失败：%v", err)
		}
		if id == 0 {
			t.Fatal("创建路由验收智能体未返回 ID")
		}
		return id
	}
	replyAgentID := createAcceptanceAgent("029-router-reply", "029路由回复智能体", string(model.AgentTypeSales), "路由验收回复")
	leadAgentID := createAcceptanceAgent("029-router-lead", "029路由线索智能体", string(model.AgentTypeLeadMining), "路由验收线索")
	t.Run("account_defaults_and_independent_policy_persistence", func(t *testing.T) {
		for _, tenantID := range []uint{1, 1, 2} {
			response, _, _ := f.request(t, http.MethodPost, "/api/channel-accounts", tenantID, f.accountPayload("029完整路由账号🙂"), "", http.StatusOK, "0")
			created := decodeRouterAcceptance[dto.ChannelAccountOption](t, response.Data)
			account := f.detail(t, tenantID, created.ID)
			if account.ID == 0 || account.IdentifyCode == "" || account.GroupReplyEnabled || account.GroupLeadEnabled || account.PrivateReplyEnabled || account.PrivateLeadEnabled || account.GroupLeadMessageThreshold != 20 || account.PrivateLeadMessageThreshold != 2 {
				t.Fatal("生产装配下的新账号默认策略或识别码不符")
			}
			accounts[tenantID] = append(accounts[tenantID], account)
		}
		account := accounts[1][0]
		path := fmt.Sprintf("/api/channel-accounts/%d", account.ID)
		payload := f.accountPayload(account.Name)
		payload["auto_reply_agent_id"] = replyAgentID
		payload["group_reply_enabled"], payload["private_reply_enabled"] = true, true
		f.request(t, http.MethodPut, path, 1, payload, "", http.StatusOK, "0")
		read := f.detail(t, 1, account.ID)
		if !read.GroupReplyEnabled || !read.PrivateReplyEnabled || read.GroupLeadEnabled || read.PrivateLeadEnabled {
			t.Fatal("生产装配下回复与线索开关相互影响")
		}
		payload["lead_mining_agent_id"] = leadAgentID
		payload["group_lead_enabled"], payload["private_lead_enabled"] = true, true
		payload["group_lead_message_threshold"], payload["private_lead_message_threshold"] = 37, 7
		f.request(t, http.MethodPut, path, 1, payload, "", http.StatusOK, "0")
		read = f.detail(t, 1, account.ID)
		if !read.GroupLeadEnabled || !read.PrivateLeadEnabled || read.GroupLeadMessageThreshold != 37 || read.PrivateLeadMessageThreshold != 7 {
			t.Fatal("生产装配下线索策略未持久化")
		}
		payload = f.accountPayload(account.Name)
		for _, field := range []string{"group_reply_enabled", "private_reply_enabled", "group_lead_enabled", "private_lead_enabled"} {
			payload[field] = false
		}
		f.request(t, http.MethodPut, path, 1, payload, "", http.StatusOK, "0")
		read = f.detail(t, 1, account.ID)
		if read.GroupReplyEnabled || read.PrivateReplyEnabled || read.GroupLeadEnabled || read.PrivateLeadEnabled || read.GroupLeadMessageThreshold != 37 || read.PrivateLeadMessageThreshold != 7 {
			t.Fatal("显式false未生效或关闭后丢失阈值")
		}
		f.request(t, http.MethodGet, path, 2, nil, "", http.StatusNotFound, "")
		f.request(t, http.MethodPut, path, 2, payload, "", http.StatusNotFound, "")
	})
	if len(accounts[1]) != 2 || len(accounts[2]) != 1 {
		t.Fatal("账号创建前置条件未满足")
	}
	t.Run("management_catalog_and_managed_accounts", func(t *testing.T) {
		for _, tenantID := range []uint{1, 2} {
			f.request(t, http.MethodGet, "/api/channel-groups/catalog", tenantID, nil, "", http.StatusOK, "0")
			response, _, _ := f.request(t, http.MethodGet, "/api/channel-accounts/managed?page_size=200", tenantID, nil, "", http.StatusOK, "0")
			page := decodeRouterAcceptance[routerAcceptancePage[dto.ChannelAccountDetail]](t, response.Data)
			if page.Total != int64(len(accounts[tenantID])) || len(page.List) != len(accounts[tenantID]) {
				t.Fatalf("管理页真实列表数量不符：tenant=%d total=%d list=%d", tenantID, page.Total, len(page.List))
			}
			for _, row := range page.List {
				if row.GroupCode != "sagex" || !strings.HasPrefix(row.Name, "029完整路由账号") {
					t.Fatal("管理页列表出现非本租户验收账号")
				}
			}
		}
	})
	t.Run("actual_subscription_and_module_mirrors", func(t *testing.T) {
		path := fmt.Sprintf("/api/channel-accounts/%d", accounts[1][0].ID)
		past := time.Now().Add(-time.Hour)
		if err := f.database.Model(&model.TenantSubscriptionMirror{}).Where("id = ? AND tenant_id = ?", 1, 1).Update("current_period_end", past).Error; err != nil {
			t.Fatal(err)
		}
		for _, target := range []string{path, "/api/inbox/conversations"} {
			f.request(t, http.MethodGet, target, 1, nil, "", http.StatusOK, strconv.Itoa(bizerr.CodeSubscriptionExpired))
		}
		f.request(t, http.MethodPut, path, 1, f.accountPayload("不可保存"), "", http.StatusOK, strconv.Itoa(bizerr.CodeSubscriptionExpired))
		f.request(t, http.MethodGet, "/api/inbox/conversations", 2, nil, "", http.StatusOK, "0")
		f.login(t, 1)
		if err := f.database.Model(&model.TenantSubscriptionMirror{}).Where("id = ? AND tenant_id = ?", 1, 1).Update("current_period_end", time.Now().Add(time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
		owner := middleware.ModuleOwnerOf("/api/inbox/conversations")
		if owner == "" {
			t.Fatal("收件箱路由缺少实际模块归属")
		}
		f.setModuleStatus(t, owner, model.TenantModuleDisabled)
		f.request(t, http.MethodGet, "/api/inbox/conversations", 1, nil, "", http.StatusOK, strconv.Itoa(bizerr.CodeModuleNotEnabled))
		f.request(t, http.MethodGet, "/api/inbox/conversations", 2, nil, "", http.StatusOK, "0")
		f.setModuleStatus(t, owner, model.TenantModuleActive)
		f.request(t, http.MethodGet, "/api/inbox/conversations", 1, nil, "", http.StatusOK, "0")
		if read := f.detail(t, 1, accounts[1][0].ID); read.Name != accounts[1][0].Name {
			t.Fatal("订阅拒绝后仍发生账号写入")
		}
	})
	t.Run("native_gateway_ack_and_immediate_inbox_isolation", func(t *testing.T) {
		for _, tenantID := range []uint{1, 2} {
			for _, account := range accounts[tenantID] {
				messages := routerAcceptanceMessages(account.ID)
				payload := bridge.UnifiedChannelGatewayRequest{Action: "report", SchemaVersion: channelbus.SchemaVersion, Channel: "douyin", AccountID: strconv.FormatUint(uint64(account.ID), 10), Messages: messages}
				f.request(t, http.MethodPost, "/api/channelbus/gateway", 0, payload, "029-invalid-identify-code", http.StatusUnauthorized, "")
				for _, expected := range []string{"accepted", "duplicate"} {
					_, raw, _ := f.request(t, http.MethodPost, "/api/channelbus/gateway", 0, payload, account.IdentifyCode, http.StatusOK, "")
					result := decodeRouterAcceptance[bridge.UnifiedChannelGatewayResponse](t, raw)
					if result.Status != "ok" || len(result.Acks) != len(messages) {
						t.Fatal("原生网关未返回完整ACK")
					}
					for index, ack := range result.Acks {
						if ack == nil || ack.EventID != messages[index].EventID || ack.Status != expected {
							t.Fatalf("原生网关ACK不符：index=%d want=%s got=%+v", index, expected, ack)
						}
					}
					f.assertInbox(t, tenantID, account.ID, messages)
				}
			}
		}
	})
}

func TestInboxPolicyRouterAcceptance_BrowserFixture(t *testing.T) {
	readyPath := os.Getenv("INBOX_ROUTER_BROWSER_READY")
	if readyPath == "" {
		t.Skip("仅按显式环境配置启动本机浏览器验收服务")
	}
	f := newRouterInboxAcceptance(t)
	f.login(t, 1)
	f.login(t, 2)
	response, _, _ := f.request(t, http.MethodPost, "/api/channel-accounts", 1, f.accountPayload("029浏览器真实后端账号🙂"), "", http.StatusOK, "0")
	created := decodeRouterAcceptance[dto.ChannelAccountOption](t, response.Data)
	account := f.detail(t, 1, created.ID)
	messages := routerAcceptanceMessages(account.ID)
	payload := bridge.UnifiedChannelGatewayRequest{Action: "report", SchemaVersion: channelbus.SchemaVersion, Channel: "douyin", AccountID: strconv.FormatUint(uint64(account.ID), 10), Messages: messages}
	_, raw, _ := f.request(t, http.MethodPost, "/api/channelbus/gateway", 0, payload, account.IdentifyCode, http.StatusOK, "")
	result := decodeRouterAcceptance[bridge.UnifiedChannelGatewayResponse](t, raw)
	if len(result.Acks) != len(messages) {
		t.Fatal("浏览器验收入站前置消息不完整")
	}
	for _, ack := range result.Acks {
		if ack == nil || ack.Status != "accepted" {
			t.Fatal("浏览器验收入站前置消息未获accepted")
		}
	}
	f.assertInbox(t, 1, account.ID, messages)
	done := make(chan struct{}, 1)
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/stop" {
			http.NotFound(w, r)
			return
		}
		select {
		case done <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer control.Close()
	ready, err := json.Marshal(map[string]any{"backend_url": f.server.URL, "stop_url": control.URL + "/stop", "account_id": account.ID, "database_host": "127.0.0.1", "database_port": "8217"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(readyPath, ready, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("隔离真实后端已就绪，等待浏览器验收关闭请求")
	timer := time.NewTimer(25 * time.Minute)
	defer timer.Stop()
	select {
	case <-done:
		t.Log("浏览器验收服务已收到关闭请求")
	case <-timer.C:
		t.Fatal("浏览器验收未在25分钟内关闭")
	}
}

func (f *routerInboxAcceptance) setModuleStatus(t *testing.T, key, status string) {
	t.Helper()
	result := f.database.Model(&model.TenantModule{}).Where("tenant_id = ? AND module_key = ?", 1, key).Update("status", status)
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("更新实际模块镜像失败：rows=%d err=%v", result.RowsAffected, result.Error)
	}
	service.NewModuleGateService().Invalidate()
}

func routerAcceptanceMessages(accountID uint) []*channelgw.IngestMessage {
	messages := make([]*channelgw.IngestMessage, 0, 3)
	for index := 0; index < 3; index++ {
		group := index < 2
		conversation := "029-router-shared-group"
		if !group {
			conversation = "029-router-shared-private"
		}
		message := &channelgw.IngestMessage{EventID: fmt.Sprintf("mh:029router#%d", index+1), ConversationID: conversation, SenderID: fmt.Sprintf("member-%d", index%2), SenderName: "成员🙂", SenderType: "customer", MsgType: "text", Content: fmt.Sprintf("029账号%d消息%d🙂", accountID, index), Timestamp: time.Now().UnixMilli(), OccurredAt: time.Now().UnixMilli(), ClientSeq: int64(index + 1), Direction: "inbound", IsGroup: group, Extra: map[string]any{"direction_observed": true, "direction_source": "dom"}}
		if group {
			message.GroupID, message.GroupName = conversation, "029群聊🙂"
		}
		messages = append(messages, message)
	}
	return messages
}

func (f *routerInboxAcceptance) assertInbox(t *testing.T, tenantID, accountID uint, messages []*channelgw.IngestMessage) {
	t.Helper()
	account := strconv.FormatUint(uint64(accountID), 10)
	response, _, _ := f.request(t, http.MethodGet, "/api/inbox/conversations?platform=douyin&account_id="+account+"&page_size=200", tenantID, nil, "", http.StatusOK, "0")
	conversations := decodeRouterAcceptance[routerAcceptancePage[model.InboxConversation]](t, response.Data)
	if conversations.Total != 2 || len(conversations.List) != 2 {
		t.Fatalf("ACK后首次列表未返回群聊和单聊：total=%d len=%d", conversations.Total, len(conversations.List))
	}
	visible := make(map[string]bool)
	for _, conversation := range conversations.List {
		if conversation.TenantID != tenantID || conversation.AccountID != account {
			t.Fatal("生产收件箱列表跨租户或跨账号")
		}
		if conversation.IsGroup {
			query := url.Values{"platform": {conversation.GroupCode}, "account_id": {account}, "group_key": {conversation.GroupKey}, "group_name": {conversation.GroupName}, "page_size": {"200"}}
			response, _, _ := f.request(t, http.MethodGet, "/api/inbox/group-thread?"+query.Encode(), tenantID, nil, "", http.StatusOK, "0")
			group := decodeRouterAcceptance[struct {
				List []struct {
					AccountID string `json:"account_id"`
					Content   string `json:"content"`
				} `json:"list"`
				Total   int64 `json:"total"`
				Members []struct {
					SenderID string `json:"sender_id"`
				} `json:"members"`
			}](t, response.Data)
			if group.Total != int64(conversation.TotalCount) || len(group.List) != int(group.Total) || len(group.Members) != 2 {
				t.Fatalf("管理页实际群线程缺消息或成员：total=%d rows=%d members=%d want=%d", group.Total, len(group.List), len(group.Members), conversation.TotalCount)
			}
			for _, message := range group.List {
				if message.AccountID != account || !strings.Contains(message.Content, fmt.Sprintf("029账号%d", accountID)) {
					t.Fatal("管理页实际群线程跨账号")
				}
			}
		}
		path := fmt.Sprintf("/api/inbox/conversations/%d/messages?page_size=200", conversation.ID)
		response, _, _ := f.request(t, http.MethodGet, path, tenantID, nil, "", http.StatusOK, "0")
		page := decodeRouterAcceptance[routerAcceptancePage[struct {
			MsgID       string `json:"msg_id"`
			AccountID   string `json:"account_id"`
			Content     string `json:"content"`
			SourceState string `json:"source_state"`
			IsGroup     bool   `json:"is_group"`
		}]](t, response.Data)
		if page.Total != int64(conversation.TotalCount) || page.Total != int64(len(page.List)) {
			t.Fatal("生产线程消息数与会话计数不符")
		}
		for _, message := range page.List {
			if visible[message.MsgID] || message.AccountID != account || message.SourceState != "complete" || message.IsGroup != conversation.IsGroup || !strings.Contains(message.Content, "🙂") {
				t.Fatal("生产线程串群、串号、重复或消息降级")
			}
			visible[message.MsgID] = true
		}
		otherTenant := uint(3) - tenantID
		f.request(t, http.MethodGet, path, otherTenant, nil, "", http.StatusNotFound, "")
	}
	if len(visible) != len(messages) {
		t.Fatalf("生产收件箱消息遗漏：got=%d want=%d", len(visible), len(messages))
	}
	for _, message := range messages {
		if !visible[message.EventID] {
			t.Fatalf("accepted消息首次读取不可见：%s", message.EventID)
		}
	}
}
