package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func adapterStringPtr(value string) *string { return &value }
func adapterIntPtr(value int) *int          { return &value }
func adapterBoolPtr(value bool) *bool       { return &value }

func TestAdapterAccountServiceTelegramCreateRegisterAndIsolation(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.AdapterAccount{},
		&model.ChannelGroup{},
		&model.ChannelAccount{},
		&model.PlatformChannelAccount{},
		&model.EmployeeNotifyPreference{},
		&model.TenantNotifySender{},
	)
	if err := database.Create(&model.ChannelGroup{Code: "telegram", Name: "Telegram", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })
	previousEdition := edition.Current()
	edition.SetCurrent(edition.TypeCustom)
	t.Cleanup(func() { edition.SetCurrent(previousEdition) })

	var mu sync.Mutex
	webhookCalls := make([]string, 0)
	previousGetUsername, previousSetWebhook := tgGetBotUsernameFn, tgSetWebhookFn
	t.Cleanup(func() {
		tgGetBotUsernameFn, tgSetWebhookFn = previousGetUsername, previousSetWebhook
	})
	tgGetBotUsernameFn = func(string) (string, error) { return "tg_test_bot", nil }
	tgSetWebhookFn = func(_ string, webhookURL, _ string) error {
		mu.Lock()
		webhookCalls = append(webhookCalls, webhookURL)
		mu.Unlock()
		return nil
	}

	svc := NewAdapterAccountServiceWithRepositories(
		map[string]*repository.AdapterAccountRepository{
			"feishu":   repository.NewAdapterAccountRepositoryWithDB("feishu", database),
			"wecom":    repository.NewAdapterAccountRepositoryWithDB("wecom", database),
			"wecomcs":  repository.NewAdapterAccountRepositoryWithDB("wecomcs", database),
			"telegram": repository.NewAdapterAccountRepositoryWithDB("telegram", database),
		},
		NewPlatformAccountLinkerWithDeps(
			repository.NewChannelAccountRepositoryWithDB(database),
			repository.NewPlatformChannelAccountRepositoryWithDB(database),
			NewChannelIdentifyServiceWithRepos(repository.NewChannelAccountRepositoryWithDB(database)),
		),
		NewEmployeeNotifyServiceWithRepos(repository.NewEmployeeNotifyRepositoryWithDB(database), nil),
	)
	ctx := context.Background()
	created, err := svc.Create(ctx, 7, 99, "telegram", AdapterAccountRequest{
		AccountName:    adapterStringPtr("TG 测试"),
		BotToken:       adapterStringPtr("123456789:abcdefghijklmnopqrstuvwxyz123456789"),
		WebhookURL:     adapterStringPtr("https://example.com/api/webhook/telegram/1"),
		WebhookSecret:  adapterStringPtr("tg-secret-1"),
		WebhookEnabled: adapterBoolPtr(true),
		AIAgentEnabled: adapterBoolPtr(true),
	})
	if err != nil {
		t.Fatalf("create telegram: %v", err)
	}
	if created.GroupCode != "telegram" || created.AccountName != "TG 测试" || created.BotUsername != "tg_test_bot" || created.ChannelAccountID == 0 || created.IdentifyCode == "" || created.BotTokenMasked == "" {
		t.Fatalf("unexpected created view: %+v", created)
	}
	raw, _ := json.Marshal(created)
	if strings.Contains(string(raw), "123456789:abcdefghijklmnopqrstuvwxyz123456789") || strings.Contains(string(raw), "tg-secret-1") {
		t.Fatalf("view json leaked credential: %s", raw)
	}
	var stored model.AdapterAccount
	if err := database.Where("group_code = ? AND id = ?", "telegram", created.ID).First(&stored).Error; err != nil || stored.TenantID != 7 || stored.OwnerUserID != 99 || stored.AccountName != "TG 测试" {
		t.Fatalf("stored telegram account wrong: %+v err=%v", stored, err)
	}

	registered, err := svc.RegisterWebhook(ctx, 7, "telegram", created.ID, "", "")
	if err != nil {
		t.Fatalf("register webhook: %v", err)
	}
	if !strings.Contains(registered.WebhookURL, "identify_code="+created.IdentifyCode) || !registered.WebhookEnabled {
		t.Fatalf("registered webhook missing identify code: %+v", registered)
	}
	mu.Lock()
	calledWithCode := false
	for _, call := range webhookCalls {
		if strings.Contains(call, "identify_code="+created.IdentifyCode) {
			calledWithCode = true
		}
	}
	mu.Unlock()
	if !calledWithCode {
		t.Fatalf("setWebhook was not called with identify code: %v", webhookCalls)
	}
	if _, err := svc.RegisterWebhook(ctx, 7, "telegram", created.ID, "http://insecure.example.com", ""); !errors.Is(err, ErrAdapterAccountInvalid) {
		t.Fatalf("invalid webhook url should fail validation, got %v", err)
	}

	renamed := "TG 改名"
	updated, err := svc.Update(ctx, 7, "telegram", created.ID, AdapterAccountRequest{
		AccountName:   &renamed,
		BotToken:      adapterStringPtr(""),
		WebhookSecret: adapterStringPtr("****-1"),
		Status:        adapterIntPtr(0),
	})
	if err != nil {
		t.Fatalf("update telegram: %v", err)
	}
	if updated.AccountName != "TG 改名" || updated.Status != 0 {
		t.Fatalf("telegram update not applied: %+v", updated)
	}
	stored = model.AdapterAccount{}
	if err := database.Where("group_code = ? AND id = ?", "telegram", created.ID).First(&stored).Error; err != nil || stored.BotToken != "123456789:abcdefghijklmnopqrstuvwxyz123456789" || stored.WebhookSecret != "tg-secret-1" {
		t.Fatalf("blank/masked telegram credentials were changed: %+v err=%v", stored, err)
	}

	if _, err := svc.Get(ctx, 8, "telegram", created.ID); !errors.Is(err, ErrAdapterAccountNotFound) {
		t.Fatalf("cross tenant get should be not found, got %v", err)
	}
	if err := svc.Delete(ctx, 8, "telegram", created.ID); !errors.Is(err, ErrAdapterAccountNotFound) {
		t.Fatalf("cross tenant delete should be not found, got %v", err)
	}
	if _, err := svc.Get(ctx, 7, "unknown", created.ID); !errors.Is(err, ErrAdapterAccountUnsupportedGroup) {
		t.Fatalf("unsupported group should reject, got %v", err)
	}
	if _, err := svc.RefreshToken(ctx, 7, "telegram", created.ID); !errors.Is(err, ErrAdapterAccountUnsupportedAction) {
		t.Fatalf("telegram refresh should be unsupported, got %v", err)
	}
	if err := svc.Delete(ctx, 7, "telegram", created.ID); err != nil {
		t.Fatalf("delete telegram: %v", err)
	}
	var count int64
	if err := database.Model(&model.PlatformChannelAccount{}).Where("tenant_id = ? AND group_code = ? AND platform_account_id = ?", 7, "telegram", created.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("mapping should be removed after delete count=%d err=%v", count, err)
	}
}
