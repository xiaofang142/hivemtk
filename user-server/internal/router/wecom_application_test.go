package router

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

type weComTokenExchange struct {
	requests int
}

func (exchange *weComTokenExchange) RoundTrip(request *http.Request) (*http.Response, error) {
	exchange.requests++
	if request.URL.Host != "qyapi.weixin.qq.com" || request.URL.Path != "/cgi-bin/gettoken" || request.URL.Query().Get("corpsecret") != "sim-private" {
		return nil, fmt.Errorf("意外的企业微信令牌请求")
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":0,"access_token":"sim-access-renewed","expires_in":7200}`))}, nil
}

func TestWeComApplicationManagement(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.AdapterAccount{}, &model.AdapterAccountHealth{}, &model.SystemConfigKV{},
		&model.Channel{}, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{},
	)
	for _, group := range []*model.ChannelGroup{
		{Code: "wecom", Name: "企业微信", Enabled: true},
		{Code: "wecomcs", Name: "微信客服", Enabled: true},
	} {
		if err := database.Create(group).Error; err != nil {
			t.Fatal(err)
		}
	}
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(nil) })
	engine := gin.New()
	role := "admin"
	group := engine.Group("/api", func(c *gin.Context) { c.Set("role", role) })
	setupWeComRoutes(group, database)
	setupChannelRoutes(group)
	setupWeComHealthRoutes(group, database)
	key := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	call := func(tenantID uint, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		ctx := edition.WithContext(tenant.WithTenantID(r.Context(), tenantID), edition.TypeCustom)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, r.WithContext(ctx))
		text := response.Body.String()
		for _, secret := range []string{key, "sim-private", "sim-callback", "sim-access"} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s %s 返回了未脱敏凭据", method, path)
			}
		}
		if response.Code != status {
			t.Fatalf("%s %s 期望 %d 实际 %d %s", method, path, status, response.Code, text)
		}
		return text
	}
	const applications = "/wecom/accounts"
	create := fmt.Sprintf(`{"corp_id":"ww-team","agent_id":1000002,"agent_secret":"sim-private","callback_token":"sim-callback","encoding_aes_key":%q,"webhook_enabled":true}`, key)
	var created struct {
		Account struct {
			ID               uint `json:"id"`
			ChannelAccountID uint `json:"channel_account_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(call(7, "POST", applications, create, 200)), &created); err != nil {
		t.Fatal(err)
	}
	account := created.Account
	var linked model.ChannelAccount
	if account.ID == 0 || account.ChannelAccountID == 0 || database.First(&linked, account.ChannelAccountID).Error != nil || linked.TenantID != 7 || linked.Type != "dm" || linked.IdentifyCode == "" {
		t.Fatal("缺少应用私聊账号或回调识别码")
	}
	if err := database.Model(&model.AdapterAccount{}).Where("id = ?", account.ID).Updates(map[string]any{"login_state": "online", "risk_level": "warning", "access_token": "sim-access"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&model.AdapterAccount{}).Where("id = ?", account.ID).
		Update("config", gorm.Expr("COALESCE(config, '{}'::jsonb) || jsonb_build_object('webhook_path', ?::text)", "/callback/"+linked.IdentifyCode)).Error; err != nil {
		t.Fatal(err)
	}
	applicationPath := fmt.Sprintf("%s/%d", applications, account.ID)
	policyPath := fmt.Sprintf("/channel-accounts/%d", linked.ID)
	rotatePath := fmt.Sprintf("/identify-codes/%d/rotate-for-account?account_id=%d", 1, linked.ID)
	for _, path := range []string{applications, applicationPath} {
		if !strings.Contains(call(7, "GET", path, "", 200), linked.IdentifyCode) {
			t.Fatalf("%s 未返回关联识别码", path)
		}
	}
	call(8, "GET", applicationPath, "", 404)
	call(7, "PUT", applicationPath, strings.Replace(create, "1000002", "1000003", 1), 400)
	call(7, "PUT", applicationPath, `{"corp_id":"ww-team","agent_id":1000002,"webhook_enabled":true,"agent_secret":"****vate","callback_token":"****back","encoding_aes_key":"****"}`, 200)
	var saved model.AdapterAccount
	if err := database.First(&saved, account.ID).Error; err != nil || saved.AgentSecret != "sim-private" || saved.CallbackToken != "sim-callback" || saved.EncodingAESKey != key || saved.AccessToken != "sim-access" {
		t.Fatal("原样提交掩码不应改变凭据或清空令牌")
	}
	if err := database.Model(&saved).Update("token_expires", time.Now().Add(time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	exchange := &weComTokenExchange{}
	previousClient := httpclient.Client
	httpclient.Client = &http.Client{Transport: exchange}
	t.Cleanup(func() { httpclient.Client = previousClient })
	call(8, "POST", applicationPath+"/refresh", "", 404)
	refreshed := call(7, "POST", applicationPath+"/refresh", "", 200)
	if exchange.requests != 1 || database.First(&saved, account.ID).Error != nil || saved.AccessToken != "sim-access-renewed" || !strings.Contains(refreshed, `"access_token":"****ewed"`) {
		t.Fatal("管理员刷新应跳过有效缓存，持久化新令牌并返回掩码")
	}
	policy := fmt.Sprintf(`{"group_code":%q,"name":"团队助手","private_reply_message_threshold":1}`, linked.GroupCode)
	call(7, "POST", "/channel-accounts", policy, 400)
	call(7, "DELETE", policyPath, "", 400)
	call(7, "PUT", policyPath+"/managed", `{"type":"group"}`, 400)
	call(7, "PUT", policyPath, policy, 200)
	role = "member"
	call(7, "GET", applications, "", 403)
	call(7, "GET", applicationPath, "", 403)
	call(7, "POST", applicationPath+"/refresh", "", 403)
	call(7, "POST", rotatePath, "", 403)
	for _, path := range []string{"/identify-codes", "/channel-accounts/managed", "/channels/catalog", "/wecom/health/accounts", "/wecom/health/accounts/risks", "/wecom/health/accounts/select", "/wecom/health/accounts/summary"} {
		result := call(7, "GET", path, "", 200)
		if strings.Contains(result, linked.IdentifyCode) {
			t.Fatalf("%s 向普通成员返回了应用识别码", path)
		}
		if path == "/channels/catalog" && !strings.Contains(result, "团队助手") {
			t.Fatal("普通成员应能在渠道目录中看到已启用的应用账号")
		}
		if strings.HasPrefix(path, "/wecom/health/") && (!strings.Contains(result, "ww-team") || strings.Contains(call(8, "GET", path, "", 200), "ww-team")) {
			t.Fatalf("%s 未按租户返回应用", path)
		}
	}
	role = "admin"
	call(7, "POST", rotatePath, "", 200)
	var rotated model.ChannelAccount
	if err := database.First(&rotated, linked.ID).Error; err != nil || rotated.IdentifyCode == "" || rotated.IdentifyCode == linked.IdentifyCode {
		t.Fatal("管理员重置后应持久化新的识别码")
	}
	if !strings.Contains(call(7, "GET", applicationPath, "", 200), `"identify_code":"`+rotated.IdentifyCode+`"`) {
		t.Fatal("管理员重置后应用详情未返回新识别码")
	}
}
