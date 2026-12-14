package router

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestWeComCSAccountConfiguration(t *testing.T) {
	database := testutil.NewTestDB(t, &model.WeComCSAccount{}, &model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{})
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(nil) })
	router := gin.New()
	role := "member"
	group := router.Group("/api", func(c *gin.Context) { c.Set("role", role) })
	setupWeComRoutes(group, database)
	key := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	create := fmt.Sprintf(`{"account_name":"售后","corp_id":"corp","open_kfid":"kf1","secret":"sim-private","callback_token":"sim-callback","encoding_aes_key":%q}`, key)
	request := func(tenantID uint, method, suffix, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/wecom/cs-accounts"+suffix, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		ctx := edition.WithContext(tenant.WithTenantID(r.Context(), tenantID), edition.TypeCustom)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, r.WithContext(ctx))
		text := response.Body.String()
		if strings.Contains(text, key) || strings.Contains(text, "sim-private") || strings.Contains(text, "sim-callback") || strings.Contains(text, "cursor-value") {
			t.Fatal("配置响应泄露凭据或游标")
		}
		if response.Code != status {
			t.Fatalf("%s %s 期望 %d 实际 %d %s", method, suffix, status, response.Code, text)
		}
		return text
	}
	request(7, "GET", "", "", 403)
	role = "admin"
	request(7, "POST", "", strings.Replace(create, key, "bad", 1), 400)
	var created struct {
		Account struct {
			ID        uint   `json:"id"`
			ChannelID uint   `json:"channel_account_id"`
			Callback  string `json:"callback_path"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(request(7, "POST", "", create, 200)), &created); err != nil {
		t.Fatal(err)
	}
	account := created.Account
	var linked model.ChannelAccount
	if account.ID == 0 || account.ChannelID == 0 || database.First(&linked, account.ChannelID).Error != nil || linked.TenantID != 7 || linked.Type != "dm" || linked.IdentifyCode == "" || account.Callback != fmt.Sprintf("/api/webhook/wecomcs/%d?identify_code=%s", account.ID, linked.IdentifyCode) {
		t.Fatal("未创建对应的私聊账号及识别码回调地址")
	}
	request(7, "POST", "", create, 409)
	suffix := fmt.Sprintf("/%d", account.ID)
	request(8, "PUT", suffix, `{"status":0}`, 404)
	if strings.Contains(request(8, "GET", "", "", 200), "kf1") {
		t.Fatal("其他租户可见")
	}
	if err := database.Model(&model.WeComCSAccount{}).Where("id = ?", account.ID).Update("sync_cursor", "cursor-value").Error; err != nil {
		t.Fatal(err)
	}
	if list := request(7, "GET", "", "", 200); !strings.Contains(list, `"ai_agent_enabled":false`) || !strings.Contains(list, linked.IdentifyCode) {
		t.Fatal("账号默认应关闭自动回复并返回识别码")
	}
	request(7, "PUT", suffix, `{"open_kfid":"changed","status":0}`, 400)
	request(7, "PUT", suffix, `{"secret":"sim-private-new","ai_agent_enabled":true}`, 200)
	var stored model.WeComCSAccount
	if err := database.First(&stored, account.ID).Error; err != nil || stored.Status != 1 || !stored.AIAgentEnabled || stored.Secret != "sim-private-new" || stored.Token != "sim-callback" || stored.SyncCursor != "cursor-value" {
		t.Fatalf("轮换密钥后配置或游标不符 %v", err)
	}
	request(7, "PUT", suffix, `{"status":0,"ai_agent_enabled":false}`, 200)
	if err := database.First(&stored, account.ID).Error; err != nil || stored.Status != 0 || stored.AIAgentEnabled {
		t.Fatal("停用未生效")
	}
}
