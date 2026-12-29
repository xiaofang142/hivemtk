package model

import (
	"testing"
	"time"
)

func TestAdapterAccount_TableName(t *testing.T) {
	account := &AdapterAccount{}
	tableName := account.TableName()
	if tableName != "adapter_accounts" {
		t.Errorf("Expected table name 'adapter_accounts', got %s", tableName)
	}
}

func TestAdapterAccount_BasicFields(t *testing.T) {
	now := time.Now()
	expires := now.Add(time.Hour)

	account := &AdapterAccount{
		ID:           1,
		CorpID:       "ww123456",
		CorpSecret:   "secret_abc123",
		AgentID:      100,
		AgentSecret:  "agent_secret",
		AccessToken:  "access_token_123",
		TokenExpires: &expires,
		Status:       1,
		LastSyncAt:   &now,
	}

	if account.ID != 1 {
		t.Errorf("Expected ID 1, got %d", account.ID)
	}
	if account.CorpID != "ww123456" {
		t.Errorf("Expected CorpID 'ww123456', got %s", account.CorpID)
	}
	if account.AgentID != 100 {
		t.Errorf("Expected AgentID 100, got %d", account.AgentID)
	}
	if account.Status != 1 {
		t.Errorf("Expected Status 1, got %d", account.Status)
	}
}

func TestAdapterAccount_StatusValues(t *testing.T) {
	statuses := []int{0, 1}

	for _, status := range statuses {
		account := &AdapterAccount{
			Status: status,
		}
		if account.Status != status {
			t.Errorf("Expected Status %d, got %d", status, account.Status)
		}
	}
}

func TestAdapterAccountLifecycleStatusHelpers(t *testing.T) {
	if lifecycleStatusToInt("active") != 1 {
		t.Fatalf("active should map to 1")
	}
	if lifecycleStatusToInt("inactive") != 0 {
		t.Fatalf("inactive should map to 0")
	}
	if lifecycleStatusFromInt(1) != "active" {
		t.Fatalf("1 should map to active")
	}
	if lifecycleStatusFromInt(0) != "inactive" {
		t.Fatalf("0 should map to inactive")
	}
}

func TestInferAdapterGroupCode(t *testing.T) {
	cases := []struct {
		name string
		in   AdapterAccount
		want string
	}{
		{"wecomcs", AdapterAccount{OpenKfID: "kf"}, "wecomcs"},
		{"wecom", AdapterAccount{CorpID: "c", AgentID: 1}, "wecom"},
		{"telegram", AdapterAccount{BotUsername: "bot"}, "telegram"},
		{"whatsapp", AdapterAccount{PhoneNumberID: "p"}, "whatsapp"},
		{"dingtalk", AdapterAccount{AppKey: "k"}, "dingtalk"},
		{"onebot", AdapterAccount{SelfID: "s"}, "onebot"},
		{"slack", AdapterAccount{TeamID: "t"}, "slack"},
		{"wecombot", AdapterAccount{ReceiveID: "r"}, "wecombot"},
		{"custom", AdapterAccount{CallbackURL: "https://x"}, "custom"},
		{"wechat_official", AdapterAccount{OriginalID: "gh_x"}, "wechat_official"},
		{"feishu", AdapterAccount{VerificationToken: "v"}, "feishu"},
		{"feishu_app", AdapterAccount{AppID: "a", AppSecret: "s"}, "feishu"},
		{"empty", AdapterAccount{}, ""},
	}
	for _, tc := range cases {
		if got := inferAdapterGroupCode(&tc.in); got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
	if inferAdapterGroupCode(nil) != "" {
		t.Fatalf("nil should return empty")
	}
}

func TestAdapterAccountConfigPackUnpackAndHooks(t *testing.T) {
	a := &AdapterAccount{
		GroupCode:         "  wechat_official  ",
		Status:            1,
		OpenKfID:          "kf1",
		VerificationToken: "vt",
	}
	if err := a.BeforeSave(nil); err != nil {
		t.Fatalf("BeforeSave: %v", err)
	}
	if a.GroupCode != "wechat_official" {
		t.Fatalf("group code not normalized: %q", a.GroupCode)
	}
	if a.LifecycleStatus != "active" {
		t.Fatalf("lifecycle status not inferred: %q", a.LifecycleStatus)
	}
	if a.Config == nil || a.Config["open_kfid"] != "kf1" {
		t.Fatalf("config not packed: %#v", a.Config)
	}
	b := &AdapterAccount{Config: JSONMap{"open_kfid": "kf2", "verification_token": "vt2"}}
	if err := b.AfterFind(nil); err != nil {
		t.Fatalf("AfterFind: %v", err)
	}
	if b.OpenKfID != "kf2" || b.VerificationToken != "vt2" {
		t.Fatalf("config not unpacked: open_kfid=%q verification_token=%q", b.OpenKfID, b.VerificationToken)
	}
	var nilA *AdapterAccount
	packAdapterConfig(nilA)
	unpackAdapterConfig(nilA)
	if err := nilA.BeforeSave(nil); err != nil {
		t.Fatalf("nil BeforeSave: %v", err)
	}
	if err := nilA.AfterFind(nil); err != nil {
		t.Fatalf("nil AfterFind: %v", err)
	}
}
