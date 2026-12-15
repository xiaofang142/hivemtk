package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/google/uuid"
)

type changedWhatsAppAccounts struct {
	repository.WhatsappRepository
	lookups int
}

type confirmedQueueStore struct {
	*repository.MessageQueueRepository
	outcomes   []string
	writeError error
}

func (store *confirmedQueueStore) CreateBatch(context.Context, *model.WhatsAppQueueStatus, []*model.WhatsAppMessageQueue) error {
	return nil
}

func (store *confirmedQueueStore) RecordOutcome(_ context.Context, record *model.WhatsappGroupMessage, status string) error {
	store.outcomes = append(store.outcomes, record.Status+"/"+status)
	return store.writeError
}

func TestWhatsAppConfirmedWriteFailureStaysUncertain(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 32)
	store := &confirmedQueueStore{writeError: context.DeadlineExceeded}
	queue := &MessageQueueService{repo: store, queues: make(map[queueKey]*cachedMessageQueue)}
	id, err := queue.AddBatch(ctx, []model.QueuedMessage{{ID: "first"}, {ID: "last"}})
	if err != nil {
		t.Fatal(err)
	}
	queue.UpdateStatus(ctx, id, "first", "sent")
	store.writeError = nil
	queue.UpdateStatus(ctx, id, "first", "failed")
	queue.UpdateStatus(ctx, id, "last", "sent")
	status := queue.GetStatus(ctx, id)
	if status.Status != "uncertain" || status.Sent != 1 || status.Failed != 0 || len(store.outcomes) != 2 || store.outcomes[1] != "sent/uncertain" {
		t.Fatalf("写入失败不能显示已完成或再次处理 %+v %v", status, store.outcomes)
	}
}

func TestWhatsAppConfirmedCachedQueueRetainsOutcome(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 32)
	store := &confirmedQueueStore{}
	queue := &MessageQueueService{repo: store, queues: make(map[queueKey]*cachedMessageQueue)}
	messages := []model.QueuedMessage{{ID: "first", LeadID: "a", TemplateID: "welcome", CreatedAt: time.Now(), PhoneNumber: "+15550001002"}}
	id, err := queue.AddBatch(ctx, messages)
	if err != nil {
		t.Fatal(err)
	}
	messages[0].PhoneNumber = "+15550001003"
	loaded := queue.GetQueue(ctx, id)
	if loaded[0].PhoneNumber != "+15550001002" {
		t.Error("入队后原切片改变了缓存收件人")
	}
	loaded[0].Content = "已改写"
	queue.UpdateStatus(ctx, id, "first", "sent")
	queue.UpdateStatus(ctx, id, "first", "failed")
	got := queue.GetQueue(ctx, id)[0]
	status := queue.GetStatus(ctx, id)
	if got.Status != "sent" || got.Content != "" || status.Sent != 1 || status.Failed != 0 || status.Status != "completed" || len(store.outcomes) != 1 {
		t.Errorf("重复更新或外部副本污染，消息状态 %q，统计 %+v", got.Status, status)
	}
	other := tenant.WithTenantID(ctx, 33)
	if len(queue.GetQueue(other, id)) > 0 || queue.GetStatus(other, id).QueueID != "" {
		t.Error("队列缓存必须按租户隔离")
	}
}

func TestWhatsAppConfirmedUncertainQueueDoesNotCountFailures(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 32)
	store := &confirmedQueueStore{}
	queue := &MessageQueueService{repo: store, queues: make(map[queueKey]*cachedMessageQueue)}
	id, err := queue.AddBatch(ctx, []model.QueuedMessage{{ID: "first"}, {ID: "second"}, {ID: "last"}})
	if err != nil {
		t.Fatal(err)
	}
	queue.UpdateStatus(ctx, id, "first", "uncertain")
	queue.UpdateStatus(ctx, id, "second", "failed")
	if status := queue.GetStatus(ctx, id); status.Failed != 1 || status.Sent != 0 || status.Status != "pending" {
		t.Fatalf("处理期间不可提前结算或算作失败 %+v", status)
	}
	queue.UpdateStatus(ctx, id, "last", "sent")
	if len(store.outcomes) != 3 || store.outcomes[0] != "uncertain/pending" || store.outcomes[2] != "sent/uncertain" {
		t.Fatalf("持久化结果错误 %v", store.outcomes)
	}
	if status := queue.GetStatus(ctx, id); status.Failed != 1 || status.Sent != 1 || status.Status != "uncertain" || queue.GetQueue(ctx, id)[0].Status != "uncertain" {
		t.Fatalf("混合回执统计错误 %+v", status)
	}
}

func (accounts *changedWhatsAppAccounts) GetAccount(_ context.Context, id uuid.UUID) (*model.WhatsappAccount, error) {
	accounts.lookups++
	return &model.WhatsappAccount{ID: id, TenantID: 32, Type: "cloud", PhoneID: "107", Token: "synthetic"}, nil
}

type confirmedWhatsAppProvider struct {
	WhatsAppProvider
	phoneIDs []string
}

func (provider *confirmedWhatsAppProvider) SendText(_ context.Context, account *model.WhatsappAccount, _, _ string) (string, error) {
	provider.phoneIDs = append(provider.phoneIDs, account.PhoneID)
	return "synthetic", nil
}

func TestWhatsAppConfirmedProviderUsesCheckedAccountOnly(t *testing.T) {
	accounts := &changedWhatsAppAccounts{}
	provider := &confirmedWhatsAppProvider{}
	service := &WhatsappService{repo: accounts, cloud: provider}
	ctx := tenant.WithTenantID(context.Background(), 32)
	account := model.WhatsappAccount{TenantID: 32, ID: uuid.New(), Name: "甲", Type: "cloud", PhoneID: "106", Token: "synthetic", Status: model.WhatsappStatusOnline}
	sender := service.WithConfirmedAccount(account)
	account.PhoneID = "108"
	if _, err := sender.SendTextMessage(ctx, account.ID, "15550001002@s.whatsapp.net", "模拟消息"); err != nil {
		t.Fatal(err)
	}
	if accounts.lookups != 0 || len(provider.phoneIDs) != 1 || provider.phoneIDs[0] != "106" {
		t.Fatalf("复核后的账号必须按值固定，额外查询 %d 次，发件标识 %v", accounts.lookups, provider.phoneIDs)
	}
	if _, err := sender.SendTextMessage(ctx, uuid.New(), "15550001002@s.whatsapp.net", "模拟消息"); err == nil {
		t.Fatal("不接受其他账号")
	}
	if _, err := sender.SendTextMessage(tenant.WithTenantID(ctx, 33), account.ID, "15550001002@s.whatsapp.net", "模拟消息"); err == nil || len(provider.phoneIDs) != 1 {
		t.Fatal("不允许切换租户后使用原发送方")
	}
}

func TestWhatsAppQueuePersistence(t *testing.T) {
	database := testutil.NewTestDB(t, &model.WhatsAppQueueStatus{}, &model.WhatsAppMessageQueue{}, &model.WhatsappGroupMessage{})
	ctx := tenant.WithTenantID(t.Context(), 32)
	other := tenant.WithTenantID(t.Context(), 33)
	newQueue := func() *MessageQueueService {
		return &MessageQueueService{repo: repository.NewMessageQueueRepositoryWithDB(database), queues: make(map[queueKey]*cachedMessageQueue)}
	}
	queue := newQueue()
	messages := []model.QueuedMessage{
		{ID: "first", LeadID: "contact-a", TemplateID: "welcome", PhoneNumber: "+15550001001", Content: "one"},
		{ID: "second", LeadID: "contact-b", TemplateID: "welcome", PhoneNumber: "+15550001002", Content: "two"},
	}
	id, err := queue.AddBatch(ctx, messages)
	if err != nil {
		t.Fatal(err)
	}
	queue.UpdateStatus(ctx, id, "first", "sent")
	queue.UpdateStatus(ctx, id, "first", "failed")
	queue.UpdateStatus(ctx, id, "second", "uncertain")
	reloaded := newQueue()
	if len(reloaded.GetQueue(other, id)) != 0 || reloaded.GetStatus(other, id).QueueID != "" {
		t.Fatal("其他租户读取了持久化的队列")
	}
	if _, count, err := reloaded.ListStatuses(other, 1, 20); err != nil || count != 0 {
		t.Fatalf("其他租户不应看到历史记录 %d, %v", count, err)
	}
	if status := reloaded.GetStatus(ctx, id); status.Sent != 1 || status.Failed != 0 || status.Status != "uncertain" {
		t.Fatalf("重读后汇总错误 %+v", status)
	}
	if loaded := reloaded.GetQueue(ctx, id); len(loaded) != 2 || loaded[0].Status != "sent" || loaded[1].Status != "uncertain" {
		t.Fatalf("重读消息状态错误 %+v", loaded)
	}
	var records []model.WhatsappGroupMessage
	if err := database.WithContext(ctx).Where("tenant_id = ? AND queue_id = ?", 32, id).Order("message_id").Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].MessageID != "first" || records[0].LeadID != "contact-a" || records[0].Status != "sent" || records[1].MessageID != "second" || records[1].LeadID != "contact-b" || records[1].Status != "uncertain" {
		t.Fatalf("每个回执必须关联且只关联原队列及线索一次 %+v", records)
	}
}

func TestWhatsAppQueueReceiptRollback(t *testing.T) {
	database := testutil.NewTestDB(t, &model.WhatsAppQueueStatus{}, &model.WhatsAppMessageQueue{}, &model.WhatsappGroupMessage{})
	ctx := tenant.WithTenantID(t.Context(), 32)
	store := repository.NewMessageQueueRepositoryWithDB(database)
	queue := &MessageQueueService{repo: store, queues: make(map[queueKey]*cachedMessageQueue)}
	id, err := queue.AddBatch(ctx, []model.QueuedMessage{{ID: "first", LeadID: strings.Repeat("x", 65)}})
	if err != nil {
		t.Fatal(err)
	}
	queue.UpdateStatus(ctx, id, "first", "sent")
	if status := queue.GetStatus(ctx, id); status.Status != "uncertain" || status.Sent != 0 {
		t.Errorf("回执写入失败时缓存报错 %+v", status)
	}
	status, err := store.GetQueueStatusByQueueID(ctx, id)
	if err != nil || status == nil || status.Status != "pending" || status.Sent != 0 {
		t.Fatalf("队列汇总未回滚 %+v %v", status, err)
	}
	messages, err := store.ListMessagesByQueueID(ctx, id)
	if err != nil || len(messages) != 1 || messages[0].Status != "pending" {
		t.Fatalf("消息状态未回滚 %+v %v", messages, err)
	}
}
