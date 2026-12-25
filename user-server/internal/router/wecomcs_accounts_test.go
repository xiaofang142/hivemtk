package router

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func TestWeComCSAccountConfiguration(t *testing.T) {
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"tok","expires_in":7200}`)
		case "/cgi-bin/kf/account/list":
			fmt.Fprint(w, `{"errcode":0,"account_list":[{"open_kfid":"kf1","name":"售后"},{"open_kfid":"wk-valid","name":"客服"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	service.SetWeComCSAccountClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	t.Cleanup(func() { service.SetWeComCSAccountClientFactoryForTest(nil) })
	database := testutil.NewTestDB(t, &model.AdapterAccount{}, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{})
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
	router := gin.New()
	role := "member"
	group := router.Group("/api", func(c *gin.Context) { c.Set("role", role) })
	setupWeComRoutes(group, database)
	setupChannelRoutes(group)
	key := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	create := fmt.Sprintf(`{"account_name":"售后","corp_id":"corp","open_kfid":"kf1","secret":"sim-private","callback_token":"sim-callback","encoding_aes_key":%q}`, key)
	call := func(tenantID uint, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		ctx := edition.WithContext(tenant.WithTenantID(r.Context(), tenantID), edition.TypeCustom)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, r.WithContext(ctx))
		text := response.Body.String()
		if strings.Contains(text, key) || strings.Contains(text, "sim-private") || strings.Contains(text, "sim-callback") || strings.Contains(text, "cursor-value") {
			t.Fatal("配置响应泄露凭据或游标")
		}
		if response.Code != status {
			t.Fatalf("%s %s 期望 %d 实际 %d %s", method, path, status, response.Code, text)
		}
		return text
	}
	request := func(tenantID uint, method, suffix, body string, status int) string {
		t.Helper()
		return call(tenantID, method, "/wecom/cs-accounts"+suffix, body, status)
	}
	request(7, "GET", "", "", 403)
	role = "admin"
	request(7, "POST", "", strings.Replace(create, key, "bad", 1), 400)
	request(7, "POST", "", strings.Replace(create, `"kf1"`, `"kf-missing"`, 1), 400)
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
	other := model.ChannelGroup{TenantID: 0, Name: "普通渠道", Code: "other", Enabled: true}
	if err := database.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	linkedPath := fmt.Sprintf("/channel-accounts/%d", linked.ID)
	privatePolicy := fmt.Sprintf(`{"group_code":%q,"name":"售后","private_reply_message_threshold":1}`, linked.GroupCode)
	move := fmt.Sprintf(`{"channel_id":%d,"name":"售后"}`, other.ID)
	call(7, "POST", "/channel-accounts", privatePolicy, 400)
	call(7, "POST", "/channels", `{"name":"重名","code":"wecomcs"}`, 200)
	call(7, "PUT", fmt.Sprintf("/channels/%d", other.ID), `{"name":"改绑","code":"wecomcs"}`, 200)
	call(7, "PUT", linkedPath, move, 400)
	call(7, "PUT", linkedPath+"/managed", move, 400)
	call(7, "PUT", linkedPath+"/managed", `{"type":"group"}`, 400)
	call(7, "DELETE", linkedPath, "", 400)
	call(7, "DELETE", "/channels/0", "", 200)
	for _, path := range []string{"/channels", "/channels/options", "/channels/catalog"} {
		body := call(7, "GET", path, "", 200)
		if path == "/channels/catalog" && !strings.Contains(body, linked.IdentifyCode) {
			t.Fatal("渠道目录未返回已启用的微信客服账号")
		}
	}
	call(7, "PUT", linkedPath, privatePolicy, 200)
	call(7, "PUT", linkedPath+"/managed", `{"remark":"私聊"}`, 200)
	var updated model.ChannelAccount
	if err := database.First(&updated, linked.ID).Error; err != nil || updated.PrivateReplyMessageThreshold != 1 || updated.Remark != "私聊" || updated.Type != "dm" || updated.GroupCode != linked.GroupCode || updated.IdentifyCode != linked.IdentifyCode {
		t.Fatalf("私聊策略更新后关联或识别码错误 %v", err)
	}
	suffix := fmt.Sprintf("/%d", account.ID)
	request(8, "PUT", suffix, `{"status":0}`, 404)
	if strings.Contains(request(8, "GET", "", "", 200), "kf1") {
		t.Fatal("其他租户可见")
	}
	if err := database.Model(&model.AdapterAccount{}).Where("id = ?", account.ID).Update("sync_cursor", "cursor-value").Error; err != nil {
		t.Fatal(err)
	}
	if list := request(7, "GET", "", "", 200); !strings.Contains(list, `"ai_agent_enabled":false`) || !strings.Contains(list, linked.IdentifyCode) {
		t.Fatal("账号默认应关闭自动回复并返回识别码")
	}
	rotatePath := func(channelID, accountID uint) string {
		return fmt.Sprintf("/identify-codes/%d/rotate-for-account?account_id=%d", channelID, accountID)
	}
	ordinary := model.ChannelAccount{TenantID: 7, GroupCode: "custom", Name: "普通账号", Type: "dm", DataScope: "{}"}
	if err := database.Create(&ordinary).Error; err != nil {
		t.Fatal(err)
	}
	role = "member"
	call(7, "POST", rotatePath(other.ID, ordinary.ID), "", 200)
	call(7, "POST", rotatePath(1, linked.ID), "", 403)
	role = "admin"
	if !strings.Contains(request(7, "GET", "", "", 200), account.Callback) {
		t.Fatal("成员操作不应改变客服回调路径")
	}
	call(7, "POST", rotatePath(1, linked.ID), "", 200)
	if err := database.First(&updated, linked.ID).Error; err != nil || updated.IdentifyCode == "" || updated.IdentifyCode == linked.IdentifyCode {
		t.Fatalf("管理员重置客服识别码失败 %v", err)
	}
	callback := fmt.Sprintf("/api/webhook/wecomcs/%d?identify_code=%s", account.ID, updated.IdentifyCode)
	if !strings.Contains(request(7, "GET", "", "", 200), callback) {
		t.Fatal("配置未返回新识别码对应的回调路径")
	}
	request(7, "PUT", suffix, `{"open_kfid":"changed","status":0}`, 400)
	request(7, "PUT", suffix, `{"secret":"sim-private-new","ai_agent_enabled":true}`, 200)
	var stored model.AdapterAccount
	if err := database.First(&stored, account.ID).Error; err != nil || stored.Status != 1 || !stored.AIAgentEnabled || stored.Secret != "sim-private-new" || stored.Token != "sim-callback" || stored.SyncCursor != "cursor-value" {
		t.Fatalf("轮换密钥后配置或游标不符 %v", err)
	}
	if !strings.Contains(request(7, "PUT", suffix, `{"open_kfid":"wk-valid"}`, 200), `"open_kfid":"wk-valid"`) {
		t.Fatal("未返回更新后的客服账号 ID")
	}
	if err := database.First(&stored, account.ID).Error; err != nil || stored.OpenKfID != "wk-valid" || stored.SyncCursor != "" || stored.CursorUpdated != nil || stored.Status != 1 || stored.Secret != "sim-private-new" || !stored.AIAgentEnabled {
		t.Fatalf("更新客服账号 ID 后配置或游标不符 %v", err)
	}
	request(7, "PUT", suffix, `{"status":0,"ai_agent_enabled":false}`, 200)
	if err := database.First(&stored, account.ID).Error; err != nil || stored.Status != 0 || stored.AIAgentEnabled {
		t.Fatal("停用未生效")
	}
	request(8, "DELETE", suffix, "", 404)
	request(7, "DELETE", suffix, "", 200)
	if err := database.First(&stored, account.ID).Error; err == nil {
		t.Fatal("微信客服账号未删除")
	}
	if err := database.First(&updated, linked.ID).Error; err != nil || updated.Status != 0 {
		t.Fatalf("删除微信客服账号后未停用关联渠道账号 %v", err)
	}
	var mappings int64
	if err := database.Model(&model.PlatformChannelAccount{}).Where("tenant_id = ? AND group_code = ? AND platform_account_id = ?", 7, model.ChannelWeComCS, account.ID).Count(&mappings).Error; err != nil || mappings != 0 {
		t.Fatalf("删除微信客服账号后映射未清理 %d %v", mappings, err)
	}
	request(7, "DELETE", suffix, "", 404)
}
