package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

// 国内渠道属于定制版；显式装配，避免 HTTP 身份测试误撞默认开源版的 edition gate。
func useWebhookCustomEdition(t *testing.T) {
	t.Helper()
	previous := edition.Current()
	edition.SetCurrent(edition.TypeCustom)
	t.Cleanup(func() { edition.SetCurrent(previous) })
}

// seedWebhookIdentifyAccount 创建真实权威身份；专用平台表的账号 ID 由调用方显式对齐。
// 调用方的 NewTestDB 必须登记 Channel/ChannelAccount，保证每例清表，不污染其他用例。
func seedWebhookIdentifyAccount(t *testing.T, database *gorm.DB, channel string, accountID uint) *model.ChannelAccount {
	t.Helper()
	return seedWebhookIdentifyTenantAccount(t, database, channel, accountID, 1)
}

// seedWebhookIdentifyTenantAccount 创建真实权威身份；渠道账号 ID 与平台账号 ID 默认同名。
//
// 官方 API 族（飞书/企微/TG/WA/QQ…）的回调要按平台表主键取凭据，而识别码解析出的是
// channel_accounts.id。这里同步建一行 platform_channel_accounts 映射，与生产形态一致：
// 专用页建平台账号时会一起建渠道账号 + 映射。
//
// 桥接族（抖音/小红书/TikTok…）没有平台表，不建映射 —— 它们的 account_id 本来就是
// channel_accounts.id，建映射反而会让「哪个渠道有映射」变成无意义的信号。
func seedWebhookIdentifyTenantAccount(t *testing.T, database *gorm.DB, channel string, accountID, tenantID uint) *model.ChannelAccount {
	t.Helper()
	return seedWebhookIdentifyTenantAccountWithPlatformID(t, database, channel, accountID, accountID, tenantID, service.IsPlatformAccountChannel(channel))
}

// seedWebhookIdentifyTenantAccountWithPlatformID 显式指定渠道账号 ID 与平台账号 ID。
//
// platformAccountID==0 表示该渠道没有平台表（桥接族），不建映射。
func seedWebhookIdentifyTenantAccountWithPlatformID(t *testing.T, database *gorm.DB, channel string, channelAccountID, platformAccountID, tenantID uint, withMapping bool) *model.ChannelAccount {
	t.Helper()
	if channelAccountID == 0 || tenantID == 0 {
		t.Fatal("识别码夹具必须显式提供正整数账号和租户 ID")
	}
	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	ch := model.Channel{TenantID: tenantID, Code: channel, Name: channel + " 回调测试", Enabled: true}
	if err := system.Create(&ch).Error; err != nil {
		t.Fatalf("创建 %s 渠道身份失败: %v", channel, err)
	}
	account := &model.ChannelAccount{
		ID: channelAccountID, TenantID: tenantID, GroupCode: channelgroup.LegacyChannelGroupCode(channel), Name: channel + " 回调账号",
		DataScope: "{}", IdentifyCode: fmt.Sprintf("cid_controller_%s_%d", channel, channelAccountID), Status: 1,
	}
	if err := system.Create(account).Error; err != nil {
		t.Fatalf("创建 %s 账号识别码失败: %v", channel, err)
	}
	if withMapping && platformAccountID != 0 {
		mapping := &model.PlatformChannelAccount{
			TenantID: tenantID, GroupCode: channel,
			PlatformAccountID: platformAccountID, ChannelAccountID: channelAccountID,
		}
		if err := system.Create(mapping).Error; err != nil {
			t.Fatalf("创建 %s 平台账号映射失败: %v", channel, err)
		}
	}
	return account
}

func webhookIdentifyPath(channel string, account *model.ChannelAccount) string {
	return fmt.Sprintf("/api/webhook/%s/%d?identify_code=%s", channel, account.ID, url.QueryEscape(account.IdentifyCode))
}

func assertWebhookAccepted(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var result struct {
		Accepted bool   `json:"accepted"`
		EventID  string `json:"event_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK || !result.Accepted || result.EventID == "" {
		t.Fatalf("回调必须实际受理且返回事件 ID，got %d %s，解析错误 %v", rec.Code, rec.Body.String(), err)
	}
	return result.EventID
}

// assertWebhookStoresEmpty 证明身份拒绝或同步握手没有事件/消息持久化副作用。
func assertWebhookStoresEmpty(t *testing.T, database *gorm.DB) {
	t.Helper()
	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	for _, row := range []any{&model.WebhookEvent{}, &model.MessageHub{}} {
		var count int64
		if err := system.Model(row).Count(&count).Error; err != nil {
			t.Fatalf("查询 %T 副作用失败: %v", row, err)
		}
		if count != 0 {
			t.Fatalf("同步拒绝或握手不应留下 %T，实际 %d 行", row, count)
		}
	}
}

func waitWebhookEventProcessed(t *testing.T, database *gorm.DB, eventID string) {
	t.Helper()
	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	deadline := time.Now().Add(8 * time.Second)
	for {
		var count int64
		if err := system.Model(&model.WebhookEvent{}).Where("event_id = ? AND processed = ?", eventID, true).Count(&count).Error; err != nil {
			t.Fatalf("读取回调完成状态失败: %v", err)
		}
		if count == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待回调 %s 处理完成超时", eventID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestWebhookRoute_IdentifyCodeIdentity 通过真实 HTTP 路由核验身份先于持久化，
// 并证明无路径账号时 ReceiveRequest 使用识别码解析的权威账号与租户。
func TestWebhookRoute_IdentifyCodeIdentity(t *testing.T) {
	previousMode := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	for _, mode := range []tenant.Mode{tenant.ModeOff, tenant.ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			tenant.SetMode(mode)
			g, _, database := newWebhookRouteEnv(t)
			// off 模式归属默认租户；on 模式用非默认租户检验上下文真正传到持久化。
			tenantID := uint(1)
			if mode == tenant.ModeOn {
				tenantID = 41
			}
			identity := seedWebhookIdentifyTenantAccount(t, database, "tiktok", 37, tenantID)
			accountID := strconv.FormatUint(uint64(identity.ID), 10)
			base := "/api/webhook/tiktok/" + accountID
			body := []byte(`{"event_id":"identity-rejected","event_type":"url_verification"}`)
			for _, tc := range []struct {
				name, path string
				headers    map[string]string
				status     int
			}{
				{"missing", base, nil, http.StatusUnauthorized},
				{"unknown", base + "?identify_code=cid_unknown", nil, http.StatusNotFound},
				{"wrong_account", "/api/webhook/tiktok/38?identify_code=" + identity.IdentifyCode, nil, http.StatusNotFound},
				{"zero_account", "/api/webhook/tiktok/0?identify_code=" + identity.IdentifyCode, nil, http.StatusNotFound},
				{"alias_account", "/api/webhook/tiktok/unproven?identify_code=" + identity.IdentifyCode, nil, http.StatusNotFound},
				{"wrong_channel", "/api/webhook/telegram/" + accountID + "?identify_code=" + identity.IdentifyCode, nil, http.StatusNotFound},
				{"invalid_query_does_not_fall_back_to_header", base + "?identify_code=cid_unknown", map[string]string{"X-Channel-Identify-Code": identity.IdentifyCode}, http.StatusNotFound},
			} {
				t.Run(tc.name, func(t *testing.T) {
					rec := postWebhookHeaders(t, g, tc.path, body, tc.headers)
					if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `"accepted":false`) {
						t.Fatalf("身份拒绝应为 %d，实际 %d %s", tc.status, rec.Code, rec.Body.String())
					}
					assertWebhookStoresEmpty(t, database)
				})
			}
			// 无路径账号但载荷显式指定错账号时也不能换号。
			rec := postWebhookHeaders(t, g, "/api/webhook/tiktok?identify_code="+identity.IdentifyCode,
				[]byte(`{"event_id":"identity-wrong-body","account_id":"38"}`), nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("载荷账号冲突应 404，实际 %d %s", rec.Code, rec.Body.String())
			}
			assertWebhookStoresEmpty(t, database)

			for _, tc := range []struct {
				name, path string
				headers    map[string]string
			}{
				{"query", webhookIdentifyPath("tiktok", identity), nil},
				{"header", base, map[string]string{"X-Channel-Identify-Code": identity.IdentifyCode}},
				{"account_from_code", "/api/webhook/tiktok?identify_code=" + identity.IdentifyCode, nil},
			} {
				t.Run(tc.name, func(t *testing.T) {
					eventID := "identity-accepted-" + tc.name
					body := []byte(fmt.Sprintf(`{"event_id":%q,"event_type":"url_verification"}`, eventID))
					rec := postWebhookHeaders(t, g, tc.path, body, tc.headers)
					var result struct {
						Accepted bool `json:"accepted"`
					}
					if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK || !result.Accepted {
						t.Fatalf("有效身份应受理，实际 %d %s，解析错误 %v", rec.Code, rec.Body.String(), err)
					}
					var stored model.WebhookEvent
					if err := database.WithContext(tenant.WithSystemScope(context.Background())).Where("event_id = ?", eventID).First(&stored).Error; err != nil {
						t.Fatalf("查询受理事件失败: %v", err)
					}
					if stored.AccountID != accountID || stored.TenantID != identity.TenantID {
						t.Fatalf("事件应归属权威账号 %s/租户 %d，实际 %+v", accountID, identity.TenantID, stored)
					}
				})
			}
		})
	}
}
