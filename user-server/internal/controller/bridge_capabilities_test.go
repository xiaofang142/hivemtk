package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// M-5（2026-11-11）：capabilities 必须把「巡检未读优先渠道清单」下发给扩展。
// 全局参数未装配时 GlobalConfigParam 为 nil-safe stub → 字段回落默认清单；
// 下行现只支持 outbox 轮询，SSE/wake 退役字段不得重新出现。
func TestBridgeCapabilitiesController_IncludesPatrolUnreadFirstChannels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctrl := NewBridgeCapabilitiesController()
	router := gin.New()
	router.GET("/api/channelbus/capabilities", ctrl.GetCapabilities)

	req, _ := http.NewRequest("GET", "/api/channelbus/capabilities", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}
	var body struct {
		PollIntervalMs     int      `json:"poll_interval_ms"`
		UnreadFirstList    []string `json:"patrol_unread_first_channels"`
		FollowUserEnabled  bool     `json:"follow_user_enabled"`
		FollowUserChannels []string `json:"follow_user_channels"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应体不是合法 JSON：%v body=%s", err, w.Body.String())
	}
	// Envelope 直写顶层 payload，轮询字段保留，退役字段连 false/0 也不能下发。
	if body.PollIntervalMs != 1500 {
		t.Errorf("轮询间隔漂移：poll_interval_ms=%d", body.PollIntervalMs)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	for _, retired := range []string{"sse_enabled", "sse_heartbeat_ms", "outbox_wake_enabled"} {
		if _, exists := fields[retired]; exists {
			t.Errorf("退役字段 %s 不得重新下发：%s", retired, w.Body.String())
		}
	}
	// 未装配 → 默认清单（douyin/tiktok/xianyu/kuaishou）；非 nil 才说明字段真的下发了
	if body.UnreadFirstList == nil {
		t.Fatalf("patrol_unread_first_channels 字段缺失：扩展侧未读优先开关将恒为关")
	}
	want := map[string]bool{"douyin": true, "tiktok": true, "xianyu": true, "kuaishou": true}
	if len(body.UnreadFirstList) != len(want) {
		t.Errorf("默认清单 = %v，期望 4 条（douyin/tiktok/xianyu/kuaishou）", body.UnreadFirstList)
	}
	for _, ch := range body.UnreadFirstList {
		if !want[ch] {
			t.Errorf("默认清单含意外渠道 %q（xiaohongshu 徽章不稳定、jd/bilibili/weibo/pdd 未校准，均不应默认开）", ch)
		}
	}
	// M-6：followUser 配置字段必须下发，且默认关（参数未装配 = fallback false）
	if body.FollowUserChannels == nil {
		t.Fatalf("follow_user_channels 字段缺失：扩展侧关注渠道防御将无法判定")
	}
	if body.FollowUserEnabled {
		t.Errorf("follow_user_enabled 未装配时 = true，期望默认关（false，硬性边界）")
	}
	var defaults []string
	if err := json.Unmarshal([]byte(service.FollowUserChannelsDefault), &defaults); err != nil {
		t.Fatal("服务默认渠道定义必须是合法 JSON：", err)
	}
	if len(defaults) != 8 || len(body.FollowUserChannels) != len(defaults) {
		t.Fatalf("默认能力清单数量不一致：服务=%v，接口=%v", defaults, body.FollowUserChannels)
	}
	expected := make(map[string]bool, len(defaults))
	for _, ch := range defaults {
		expected[ch] = true
	}
	seen := make(map[string]bool, len(defaults))
	for _, ch := range body.FollowUserChannels {
		if !expected[ch] || seen[ch] {
			t.Errorf("默认能力清单含意外或重复渠道 %q", ch)
		}
		seen[ch] = true
	}
}
