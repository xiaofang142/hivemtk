package controller

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func newWeComSummaryRiskAccount(id uint, corpID, riskLevel, loginState string) *model.AdapterAccount {
	suffix := fmt.Sprintf("%04d", id)
	return &model.AdapterAccount{
		ID:             id,
		CorpID:         corpID,
		CorpSecret:     "plain_corp_secret_" + suffix,
		AgentSecret:    "plain_agent_secret_" + suffix,
		AccessToken:    "plain_access_token_" + suffix,
		CallbackToken:  "plain_callback_token_" + suffix,
		EncodingAESKey: "plain_aes_key_" + suffix,
		AgentID:        1000000 + int(id),
		Status:         1,
		LoginState:     loginState,
		RiskLevel:      riskLevel,
		DailyMsgQuota:  500,
		DailyMsgUsed:   120,
		Weight:         78,
	}
}

type weComSummaryEnvelope struct {
	Code int `json:"code"`
	Data struct {
		TotalAccounts int `json:"total_accounts"`
		WarningCount  int `json:"warning_count"`
		CriticalCount int `json:"critical_count"`
		BannedCount   int `json:"banned_count"`
		Accounts      []struct {
			AccountID      uint    `json:"account_id"`
			CorpID         string  `json:"corp_id"`
			LoginState     string  `json:"login_state"`
			RiskLevel      string  `json:"risk_level"`
			HealthScore    int     `json:"health_score"`
			QuotaUsageRate float64 `json:"quota_usage_rate"`
		} `json:"accounts"`
		RiskAccounts []struct {
			ID             uint   `json:"id"`
			CorpID         string `json:"corp_id"`
			AgentID        int    `json:"agent_id"`
			LoginState     string `json:"login_state"`
			RiskLevel      string `json:"risk_level"`
			Weight         int    `json:"weight"`
			DailyMsgQuota  int    `json:"daily_msg_quota"`
			DailyMsgUsed   int    `json:"daily_msg_used"`
			CorpSecret     string `json:"corp_secret"`
			AgentSecret    string `json:"agent_secret"`
			AccessToken    string `json:"access_token"`
			CallbackToken  string `json:"callback_token"`
			EncodingAESKey string `json:"encoding_aes_key"`
		} `json:"risk_accounts"`
	} `json:"data"`
}

func TestWeComHealthSummaryResponse_MasksRiskAccountSecrets(t *testing.T) {
	db := testutil.NewTestDB(t, &model.AdapterAccount{})

	warning := newWeComSummaryRiskAccount(101, "corp-warning", service.WeComRiskWarning, service.WeComLoginOnline)
	banned := newWeComSummaryRiskAccount(102, "corp-banned", service.WeComRiskBanned, service.WeComLoginBanned)
	normal := newWeComSummaryRiskAccount(103, "corp-normal", service.WeComRiskNormal, service.WeComLoginOnline)
	for _, acc := range []*model.AdapterAccount{warning, banned, normal} {
		if err := db.Create(acc).Error; err != nil {
			t.Fatalf("seed wecom account %d: %v", acc.ID, err)
		}
	}

	ctrl := NewWeComHealthController(service.NewAdapterAccountHealthService(), nil)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/wecom/health/accounts/summary", ctrl.GetHealthSummary)

	req, _ := http.NewRequest(http.MethodGet, "/wecom/health/accounts/summary", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d. body=%s", w.Code, w.Body.String())
	}

	raw := w.Body.String()
	for _, secret := range []string{
		warning.CorpSecret, warning.AgentSecret, warning.AccessToken, warning.CallbackToken, warning.EncodingAESKey,
		banned.CorpSecret, banned.AgentSecret, banned.AccessToken, banned.CallbackToken, banned.EncodingAESKey,
	} {
		if strings.Contains(raw, secret) {
			t.Fatal("健康摘要包含未脱敏的应用凭据")
		}
	}

	var envelope weComSummaryEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("解析响应失败：%v，body=%s", err, raw)
	}
	if envelope.Code != 0 {
		t.Fatalf("expected code 0, got %d", envelope.Code)
	}
	if envelope.Data.TotalAccounts != 3 || envelope.Data.WarningCount != 1 ||
		envelope.Data.CriticalCount != 0 || envelope.Data.BannedCount != 1 {
		t.Errorf("汇总计数不符：%+v", envelope.Data)
	}
	if len(envelope.Data.RiskAccounts) != 2 {
		t.Fatalf("risk_accounts 长度应为 2（列表形状不能变），实际 %d", len(envelope.Data.RiskAccounts))
	}

	maskedByID := map[uint]struct {
		corpID, loginState, riskLevel string
		agentID, weight               int
		quota, used                   int
	}{
		101: {"corp-warning", service.WeComLoginOnline, service.WeComRiskWarning, 1000101, 78, 500, 120},
		102: {"corp-banned", service.WeComLoginBanned, service.WeComRiskBanned, 1000102, 78, 500, 120},
	}
	for _, acc := range envelope.Data.RiskAccounts {
		want, ok := maskedByID[acc.ID]
		if !ok {
			t.Fatalf("risk_accounts 出现未知账号 id=%d", acc.ID)
		}
		if acc.CorpID != want.corpID || acc.LoginState != want.loginState || acc.RiskLevel != want.riskLevel {
			t.Errorf("账号 %d 身份/健康字段丢失：%+v", acc.ID, acc)
		}
		if acc.AgentID != want.agentID || acc.Weight != want.weight ||
			acc.DailyMsgQuota != want.quota || acc.DailyMsgUsed != want.used {
			t.Errorf("账号 %d 健康/配额字段丢失：%+v", acc.ID, acc)
		}
		masked := fmt.Sprintf("****%04d", acc.ID)
		if acc.CorpSecret != masked || acc.AgentSecret != masked || acc.AccessToken != masked ||
			acc.CallbackToken != masked || acc.EncodingAESKey != masked {
			t.Errorf("账号 %d 的五项凭据均应只保留掩码和末四位", acc.ID)
		}
	}

	if len(envelope.Data.Accounts) != 3 {
		t.Fatalf("accounts 长度应为 3，实际 %d", len(envelope.Data.Accounts))
	}
	for _, entry := range envelope.Data.Accounts {
		if entry.AccountID != 101 {
			continue
		}
		if entry.CorpID != "corp-warning" || entry.RiskLevel != service.WeComRiskWarning ||
			entry.HealthScore != 78 || math.Abs(entry.QuotaUsageRate-0.24) > 1e-9 {
			t.Errorf("accounts 健康字段不符：%+v", entry)
		}
	}
}
