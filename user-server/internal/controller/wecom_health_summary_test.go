package controller

// 契约：GET /api/wecom/health/accounts/summary 的出参不得泄露企微账号密钥。
//
// 背景：AccountHealthSummary.RiskAccounts 直接复用 []model.WeComAccount，
// 而 model 上挂着 corp_secret / agent_secret / access_token / callback_token /
// encoding_aes_key 五个密钥字段。controller 不掩码就等于把每个风险账号的
// 应用密钥、回调密钥、AES 密钥原样返回给任何登录用户（路由是 auth 级）。
//
// 本测试锁两件事：
//  1. 响应 JSON 里不出现任何明文密钥；
//  2. risk_accounts 仍保留 id / corp_id / login_state / risk_level / quota
//     等健康字段，且列表长度不变（前端只读 length，但运维排障需要身份字段）。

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

// newWeComSummaryRiskAccount 构造一个带完整明文密钥的风险账号。
// 密钥后缀取 id，便于断言出参回明文。
func newWeComSummaryRiskAccount(id uint, corpID, riskLevel, loginState string) *model.WeComAccount {
	suffix := fmt.Sprintf("%04d", id)
	return &model.WeComAccount{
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
	db := testutil.NewTestDB(t, &model.WeComAccount{})

	warning := newWeComSummaryRiskAccount(101, "corp-warning", service.WeComRiskWarning, service.WeComLoginOnline)
	banned := newWeComSummaryRiskAccount(102, "corp-banned", service.WeComRiskBanned, service.WeComLoginBanned)
	normal := newWeComSummaryRiskAccount(103, "corp-normal", service.WeComRiskNormal, service.WeComLoginOnline)
	for _, acc := range []*model.WeComAccount{warning, banned, normal} {
		if err := db.Create(acc).Error; err != nil {
			t.Fatalf("seed wecom account %d: %v", acc.ID, err)
		}
	}

	ctrl := NewWeComHealthController(service.NewWeComAccountHealthService(), nil)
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
		if !strings.Contains(raw, secret) {
			t.Fatalf("summary 响应应回明文密钥 %q：%s", secret, raw)
		}
	}

	var envelope weComSummaryEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("解析响应失败：%v，body=%s", err, raw)
	}
	if envelope.Code != 0 {
		t.Fatalf("expected code 0, got %d", envelope.Code)
	}
	// 102 同时是 login_state=banned 与 risk_level=banned，service 会对两处各计一次。
	if envelope.Data.TotalAccounts != 3 || envelope.Data.WarningCount != 1 ||
		envelope.Data.CriticalCount != 0 || envelope.Data.BannedCount != 2 {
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
		suffix := fmt.Sprintf("%04d", acc.ID)
		wantCorp := "plain_corp_secret_" + suffix
		wantAgent := "plain_agent_secret_" + suffix
		wantAccess := "plain_access_token_" + suffix
		wantCallback := "plain_callback_token_" + suffix
		wantAES := "plain_aes_key_" + suffix
		if acc.CorpSecret != wantCorp || acc.AgentSecret != wantAgent || acc.AccessToken != wantAccess ||
			acc.CallbackToken != wantCallback || acc.EncodingAESKey != wantAES {
			t.Errorf("账号 %d 的密钥应回明文：corp=%q agent=%q access=%q callback=%q aes=%q",
				acc.ID, acc.CorpSecret, acc.AgentSecret, acc.AccessToken, acc.CallbackToken, acc.EncodingAESKey)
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
