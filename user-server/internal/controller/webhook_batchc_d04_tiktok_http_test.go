package controller

// TikTok HTTP 契约：识别码证明账号归属，普通 provider 签名已退役。
// 缺失、旧格式或错误签名均不改变有效身份的受理；签名不能替代识别码。

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func postWebhookHeaders(t *testing.T, g *gin.Engine, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	return rec
}

func newD04TiktokRoute(t *testing.T) (*gin.Engine, *gorm.DB, *model.ChannelAccount) {
	t.Helper()
	g, _, db := newWebhookRouteEnv(t)
	return g, db, seedWebhookIdentifyAccount(t, db, "tiktok", 31)
}

func TestWebhookRoute_TikTok_IdentifyCodeAcceptsWithoutProviderSignature(t *testing.T) {
	g, db, identity := newD04TiktokRoute(t)
	for i, headers := range []map[string]string{
		nil,
		{"Signature": "retired-body-only-signature"},
		{"TikTok-Signature": "t=1633174587"},
		{"TikTok-Signature": "t=1633174587,s=invalid"},
	} {
		body := []byte(fmt.Sprintf(`{"event_id":"d04-http-%d","event_type":"url_verification","challenge":"cz1"}`, i))
		rec := postWebhookHeaders(t, g, webhookIdentifyPath("tiktok", identity), body, headers)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"accepted":true`) {
			t.Fatalf("有效识别码不应受退役签名影响，got %d %s", rec.Code, rec.Body.String())
		}
	}
	var n int64
	if err := db.Model(&model.WebhookEvent{}).Where("account_id = ?", fmt.Sprint(identity.ID)).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("四种签名头形态都应持久化事件，实际 %d 条", n)
	}
}

func TestWebhookRoute_TikTok_RejectsInvalidIdentifyCode(t *testing.T) {
	g, db, identity := newD04TiktokRoute(t)
	for _, tc := range []struct {
		path   string
		status int
	}{
		{fmt.Sprintf("/api/webhook/tiktok/%d", identity.ID), http.StatusUnauthorized},
		{fmt.Sprintf("/api/webhook/tiktok/%d?identify_code=cid_unknown", identity.ID), http.StatusNotFound},
		{fmt.Sprintf("/api/webhook/tiktok/%d?identify_code=%s", identity.ID+1, identity.IdentifyCode), http.StatusNotFound},
	} {
		rec := postWebhookHeaders(t, g, tc.path, []byte(`{"event_id":"d04-rejected"}`), map[string]string{
			"TikTok-Signature": "t=1633174587,s=retired-signature",
		})
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `"accepted":false`) {
			t.Errorf("无有效身份应拒绝 %d，got %d %s", tc.status, rec.Code, rec.Body.String())
		}
		assertWebhookStoresEmpty(t, db)
	}
}
