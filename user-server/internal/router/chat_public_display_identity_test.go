package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

func TestChatPublicDisplayIdentityFailsClosed(t *testing.T) {
	r, database, _ := newChatTokenTestEngine(t)
	open := func(want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/chat/public/sessions", strings.NewReader(`{"visitor_id":"display-boundary"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Channel-Identify-Code", chatTokenIdentifyCode)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
		}
	}
	// 相同账号引用的其他租户配置不能导致歧义，也不能成为当前租户展示配置。
	accountID := uint(201)
	other := model.ChatChannel{TenantID: 2, ChannelID: "display-other-tenant", AppKey: "app-other-tenant", ChannelName: "other", LinkedAccountID: &accountID}
	if err := database.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	open(http.StatusOK)
	if err := database.Model(&model.ChatChannel{}).Where("tenant_id = ? AND linked_account_id = ?", 1, accountID).Update("status", model.ChatChannelStatusDisabled).Error; err != nil {
		t.Fatal(err)
	}
	open(http.StatusForbidden)
	if err := database.Model(&model.ChatChannel{}).Where("tenant_id = ? AND linked_account_id = ?", 1, accountID).Update("status", model.ChatChannelStatusActive).Error; err != nil {
		t.Fatal(err)
	}
	duplicate := model.ChatChannel{TenantID: 1, ChannelID: "display-duplicate", AppKey: "app-duplicate", ChannelName: "duplicate", LinkedAccountID: &accountID}
	if err := database.Create(&duplicate).Error; err != nil {
		t.Fatal(err)
	}
	open(http.StatusUnauthorized)
	if err := database.Where("tenant_id = ? AND linked_account_id = ?", 1, accountID).Delete(&model.ChatChannel{}).Error; err != nil {
		t.Fatal(err)
	}
	open(http.StatusUnauthorized)
}
