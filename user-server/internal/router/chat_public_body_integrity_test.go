package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

// 公开客服接口的请求体是**业务数据**，不是日志。曾经在 chatPublic 组上挂过
// SanitizeMiddleware，它把处理器实际读取的 body 重写成脱敏文本：
//   - 36 位 UUID 命中 tokenRe，被换成 `7d35...6225`；
//   - 访客消息正文里的 30+ 字符连续串（URL、单号、英文长词）被截成 `Toke...6789`
//     后入库，原始内容永久丢失。
//
// 渠道身份现在只认识别码，channel_id 不再是有效的身份入参；UUID 改测 visitor_id。
// 这两格钉住的正是「请求体必须原样到达处理器/落库」这一条，防止脱敏中间件
// 被再次挂回 public 组（脱敏属于日志出口，不属于入参）。
func TestChatPublicRequestBodyKeepsUUIDVisitorID(t *testing.T) {
	r, database, accountID := newChatTokenTestEngine(t)

	const visitorID = "7d35c8ca-c3fe-4e2f-9eda-1aa0e5576225"
	// 识别码也从 body 取，覆盖解析器读完后恢复请求体；伪造 channel_id 不得覆盖身份。
	body := fmt.Sprintf(`{"identify_code":%q,"channel_id":"default","visitor_id":%q}`, chatTokenIdentifyCode, visitorID)
	req := httptest.NewRequest(http.MethodPost, "/api/chat/public/sessions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("带识别码与 UUID visitor_id 开会话回 HTTP %d，期望 200（body=%s）", w.Code, truncateBody(w.Body.String()))
	}

	var env struct {
		Data struct {
			Session struct {
				SessionID string `json:"session_id"`
				AccountID string `json:"account_id"`
				UserID    string `json:"user_id"`
			} `json:"session"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if env.Data.Session.AccountID != accountID {
		t.Errorf("会话归属账号 %q，期望识别码绑定的 %q（body.channel_id 不得覆盖身份）",
			env.Data.Session.AccountID, accountID)
	}
	if env.Data.Session.UserID != visitorID {
		t.Errorf("响应中的访客 ID 被改写：实际 %q，期望 %q", env.Data.Session.UserID, visitorID)
	}
	var stored model.CustomerSession
	if err := database.Where("session_id = ?", env.Data.Session.SessionID).First(&stored).Error; err != nil {
		t.Fatalf("读取已创建会话失败: %v", err)
	}
	if stored.UserID != visitorID || stored.AccountID != accountID {
		t.Errorf("会话落库身份不符：visitor=%q account=%q，期望 visitor=%q account=%q", stored.UserID, stored.AccountID, visitorID, accountID)
	}
}

func TestChatPublicMessageContentNotMasked(t *testing.T) {
	r, database, _ := newChatTokenTestEngine(t)

	openBody := `{"visitor_id":"v_body_integrity_msg"}`
	req := httptest.NewRequest(http.MethodPost, "/api/chat/public/sessions", strings.NewReader(openBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", chatTokenIdentifyCode)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("开会话回 HTTP %d: %s", w.Code, truncateBody(w.Body.String()))
	}
	var openEnv struct {
		Data struct {
			Session struct {
				SessionID string `json:"session_id"`
			} `json:"session"`
			VisitorToken string `json:"visitor_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &openEnv); err != nil {
		t.Fatalf("开会话响应解析失败: %v", err)
	}
	if openEnv.Data.Session.SessionID == "" || openEnv.Data.VisitorToken == "" {
		t.Fatalf("开会话未返回 session_id/visitor_token: %s", truncateBody(w.Body.String()))
	}

	content := "TokenTest_abcdefghijklmnopqrstuvwxyz0123456789 你好"
	msgBody := fmt.Sprintf(`{"content":%q,"content_type":"text"}`, content)
	req = httptest.NewRequest(http.MethodPost,
		"/api/chat/public/sessions/"+openEnv.Data.Session.SessionID+"/messages", strings.NewReader(msgBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", chatTokenIdentifyCode)
	req.Header.Set("X-Chat-Visitor-Id", "v_body_integrity_msg")
	req.Header.Set("X-Chat-Visitor-Token", openEnv.Data.VisitorToken)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("发消息回 HTTP %d: %s", w.Code, truncateBody(w.Body.String()))
	}

	var stored string
	if err := database.Model(&model.SessionMessage{}).
		Where("session_id = ? AND sender_type = ?", openEnv.Data.Session.SessionID, "user").
		Order("id DESC").Limit(1).Pluck("content", &stored).Error; err != nil {
		t.Fatalf("查落库消息失败: %v", err)
	}
	if stored != content {
		t.Errorf("消息正文被改写：落库=%q 原文=%q", stored, content)
	}
}

// 缺失/错误识别码必须拒绝；旧 default、channel_id 和旧头均不能恢复身份回落。
func TestChatPublicLegacyChannelIdentityRejected(t *testing.T) {
	r, _, accountID := newChatTokenTestEngine(t)
	for _, tc := range []struct {
		name string
		code string
	}{
		{name: "缺少识别码"},
		{name: "错误识别码", code: "cid_token_route_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"channel_id":"default","visitor_id":"v_legacy_rejected","identify_code":%q}`, tc.code)
			req := httptest.NewRequest(http.MethodPost, "/api/chat/public/sessions", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Chat-Channel-Id", accountID)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("旧身份字段 + %s 回 HTTP %d，期望 401: %s", tc.name, w.Code, truncateBody(w.Body.String()))
			}
		})
	}
}
