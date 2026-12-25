//go:build integration

package router

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSystemUserAdminFormPersistence(t *testing.T) {
	if cache.GlobalIsRedis() {
		t.Fatal("账号表单回归要求进程内缓存")
	}
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	ctx := tenant.OnlyTenant(t.Context(), 73)
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.OperationLog{})
	admin := model.SystemUser{TenantID: 73, Username: "form-admin", Password: "FormAdmin123", Role: model.SystemUserRoleAdmin}
	if err := database.WithContext(ctx).Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	setupSystemUserRoutes(engine.Group("/api", func(c *gin.Context) {
		c.Set("user_id", admin.ID)
		c.Set("role", admin.Role)
	}))
	submit := func(method, path string, fields map[string]any, wantStatus int) model.SystemUser {
		t.Helper()
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		var result struct {
			Code    json.RawMessage  `json:"code"`
			Message string           `json:"message"`
			User    model.SystemUser `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("%s %s 响应无法解析 %v", method, path, err)
		}
		wantCode := "0"
		if wantStatus == http.StatusBadRequest {
			wantCode = `"INVALID_PARAM_1001"`
		}
		if response.Code != wantStatus || string(result.Code) != wantCode || result.Message == "" {
			t.Fatalf("%s %s 预期 HTTP %d code=%s，实际 HTTP %d code=%s %s", method, path, wantStatus, wantCode, response.Code, result.Code, result.Message)
		}
		return result.User
	}
	const usersPath = "/api/system/users"
	fields := map[string]any{
		"username": "form-staff", "email": "staff@example.test", "role": "staff", "name": "员工",
		"password": "FormStaff123", "notify_identities": map[string]string{
			"wecom": " staff ", "feishu": " ou_staff ", "telegram": "9223372036854775808",
		},
	}
	submit(http.MethodPost, usersPath, fields, http.StatusBadRequest)
	var count int64
	if err := database.WithContext(ctx).Model(&model.SystemUser{}).Where("username = ?", fields["username"]).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("拒绝创建后查到 %d 个员工，错误 %v", count, err)
	}
	const groupID = "-9223372036854775808"
	fields["notify_identities"] = map[string]string{"wecom": " staff ", "feishu": " ou_staff ", "telegram": " " + groupID + " "}
	created := submit(http.MethodPost, usersPath, fields, http.StatusOK)
	if created.ID == 0 || model.SystemUserNotifyIdentity(&created, model.LeadNotifyChannelTelegram) != groupID {
		t.Fatal("创建响应缺少员工 ID 或群聊 ID 不准确")
	}
	readStaff := func() model.SystemUser {
		t.Helper()
		var staff model.SystemUser
		if err := database.WithContext(ctx).First(&staff, created.ID).Error; err != nil {
			t.Fatal(err)
		}
		return staff
	}
	staff := readStaff()
	if staff.TenantID != admin.TenantID || model.SystemUserNotifyIdentity(&staff, model.LeadNotifyChannelTelegram) != groupID || model.SystemUserNotifyIdentity(&staff, model.LeadNotifyChannelWeCom) != "staff" || model.SystemUserNotifyIdentity(&staff, model.LeadNotifyChannelFeishu) != "ou_staff" || !model.CheckSystemUserPassword(&staff, fields["password"].(string)) {
		t.Fatal("新建账号的租户、通知标识或初始密码未正确保存")
	}
	staffID := strconv.FormatUint(uint64(created.ID), 10)
	staffPath := usersPath + "/" + staffID
	submit(http.MethodPut, staffPath, map[string]any{"name": "无效修改", "notify_identities": map[string]string{"telegram": "0"}}, http.StatusBadRequest)
	if after := readStaff(); after.RealName != "员工" || model.SystemUserNotifyIdentity(&after, model.LeadNotifyChannelTelegram) != groupID {
		t.Fatal("无效编辑导致部分字段被写入")
	}
	submit(http.MethodPut, staffPath, map[string]any{"name": "更新员工"}, http.StatusOK)
	if after := readStaff(); after.RealName != "更新员工" || model.SystemUserNotifyIdentity(&after, model.LeadNotifyChannelTelegram) != groupID {
		t.Fatal("仅编辑姓名时应保留群聊 ID")
	}
	submit(http.MethodPut, staffPath, map[string]any{
		"wecom_user_id": "legacy-change", "feishu_open_id": "legacy-change", "telegram_chat_id": "123",
	}, http.StatusOK)
	if after := readStaff(); model.SystemUserNotifyIdentity(&after, model.LeadNotifyChannelTelegram) != groupID || model.SystemUserNotifyIdentity(&after, model.LeadNotifyChannelWeCom) != "staff" || model.SystemUserNotifyIdentity(&after, model.LeadNotifyChannelFeishu) != "ou_staff" {
		t.Fatal("旧品牌身份请求字段必须被忽略")
	}
	submit(http.MethodPut, staffPath, map[string]any{"notify_identities": map[string]string{"telegram": ""}}, http.StatusOK)
	if after := readStaff(); model.SystemUserNotifyIdentity(&after, model.LeadNotifyChannelTelegram) != "" || model.SystemUserNotifyIdentity(&after, model.LeadNotifyChannelWeCom) != "staff" || model.SystemUserNotifyIdentity(&after, model.LeadNotifyChannelFeishu) != "ou_staff" {
		t.Fatal("显式清空 Telegram 时应保留其他通知标识")
	}
	password := "Aa1" + strings.Repeat("x", 61)
	submit(http.MethodPut, staffPath+"/password", map[string]any{"password": password + "x"}, http.StatusBadRequest)
	if readStaff().Password != staff.Password {
		t.Fatal("拒绝 65 字节密码后原密码发生变化")
	}
	submit(http.MethodPut, staffPath+"/password", map[string]any{"password": password}, http.StatusOK)
	if after := readStaff(); !model.CheckSystemUserPassword(&after, password) {
		t.Fatal("重置后的 64 字节密码未生效")
	}
	audits := database.WithContext(ctx).Model(&model.OperationLog{}).Where("user_id = ? AND action = ? AND resource_id = ?", admin.ID, "user.reset_password", staffID)
	if err := audits.Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("预期一次成功重置的审计记录，查到 %d 条，错误 %v", count, err)
	}
}
