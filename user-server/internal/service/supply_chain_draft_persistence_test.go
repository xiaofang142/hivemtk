package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type supplyChainDraftAuthorizationStub struct {
	message *model.MessageHub
	err     error
	calls   int
}

func (stub *supplyChainDraftAuthorizationStub) ReauthorizeSupplyChainSource(_ context.Context, _ uint, _ string, _ uint64) (*model.MessageHub, error) {
	stub.calls++
	return stub.message, stub.err
}

type supplyChainDraftWriterStub struct {
	item      *model.SupplyChainItem
	err       error
	calls     int
	lastWrite repository.SupplyChainDraftWrite
}

func (stub *supplyChainDraftWriterStub) SaveNormalizedSupplyChainDraft(_ context.Context, _ uint, write repository.SupplyChainDraftWrite) (*model.SupplyChainItem, error) {
	stub.calls++
	stub.lastWrite = write
	return stub.item, stub.err
}

func TestSupplyChainDraftPersistence_ReauthorizesBeforeTenantScopedSave(t *testing.T) {
	message := supplyChainDraftSource(71)
	authorizer := &supplyChainDraftAuthorizationStub{message: message}
	item := &model.SupplyChainItem{ID: "item-1", TenantID: 71, CustomerID: message.SenderID, Role: model.SupplyChainRoleBuyer, Status: "review_required", CurrentRevision: 1}
	writer := &supplyChainDraftWriterStub{item: item}
	service := NewSupplyChainDraftPersistenceService(authorizer, writer)
	ctx := tenant.WithTenantID(context.Background(), 71)
	draft := supplyChainNormalizedDraft(message)

	saved, err := service.PersistNormalizedDraft(ctx, 71, draft)
	if err != nil {
		t.Fatalf("有效草稿持久化失败: %v", err)
	}
	if authorizer.calls != 1 || writer.calls != 1 || saved != item {
		t.Fatalf("应先重授权再保存一次，实际授权=%d 保存=%d item=%+v", authorizer.calls, writer.calls, saved)
	}
	if writer.lastWrite.TaskID != draft.TaskID || writer.lastWrite.Ordinal != draft.Ordinal || writer.lastWrite.ModelVersion != draft.ModelVersion {
		t.Fatalf("保存写入必须携带稳定任务、序号和模型版本: %+v", writer.lastWrite)
	}
}

func TestSupplyChainDraftPersistence_RejectsMissingExtractionIdentityBeforeAuthorization(t *testing.T) {
	for _, mutate := range []func(*SupplyChainNormalizedDraft){
		func(draft *SupplyChainNormalizedDraft) { draft.TaskID = "" },
		func(draft *SupplyChainNormalizedDraft) { draft.Ordinal = 0 },
		func(draft *SupplyChainNormalizedDraft) { draft.ModelVersion = "" },
	} {
		message := supplyChainDraftSource(71)
		authorizer := &supplyChainDraftAuthorizationStub{message: message}
		writer := &supplyChainDraftWriterStub{}
		service := NewSupplyChainDraftPersistenceService(authorizer, writer)
		draft := supplyChainNormalizedDraft(message)
		mutate(&draft)
		_, err := service.PersistNormalizedDraft(tenant.WithTenantID(context.Background(), 71), 71, draft)
		if !errors.Is(err, ErrSupplyChainDraftPersistenceDenied) || authorizer.calls != 0 || writer.calls != 0 {
			t.Fatalf("缺少稳定提取任务身份必须在重授权前拒绝，err=%v auth=%d save=%d", err, authorizer.calls, writer.calls)
		}
	}
}

func TestSupplyChainDraftPersistence_RejectsInvalidScopeBeforeAuthorization(t *testing.T) {
	for _, test := range []struct {
		name string
		ctx  context.Context
		tid  uint
	}{
		{name: "system scope", ctx: tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 71)), tid: 71},
		{name: "tenant mismatch", ctx: tenant.WithTenantID(context.Background(), 72), tid: 71},
		{name: "missing tenant", ctx: context.Background(), tid: 71},
	} {
		t.Run(test.name, func(t *testing.T) {
			authorizer := &supplyChainDraftAuthorizationStub{message: supplyChainDraftSource(71)}
			writer := &supplyChainDraftWriterStub{}
			service := NewSupplyChainDraftPersistenceService(authorizer, writer)
			_, err := service.PersistNormalizedDraft(test.ctx, test.tid, supplyChainNormalizedDraft(supplyChainDraftSource(71)))
			if !errors.Is(err, ErrSupplyChainDraftPersistenceDenied) || authorizer.calls != 0 || writer.calls != 0 {
				t.Fatalf("无效租户作用域应在重授权前拒绝，err=%v auth=%d save=%d", err, authorizer.calls, writer.calls)
			}
		})
	}
}

func TestSupplyChainDraftPersistence_RejectsReauthorizedSourceIdentityMismatch(t *testing.T) {
	for _, mutate := range []func(*model.MessageHub){
		func(message *model.MessageHub) { message.TenantID++ },
		func(message *model.MessageHub) { message.AccountID = "other-account" },
		func(message *model.MessageHub) { message.ID++ },
		func(message *model.MessageHub) { message.ConversationID = "other-conversation" },
		func(message *model.MessageHub) { message.Platform = "other-platform" },
		func(message *model.MessageHub) { message.SenderID = "other-sender" },
		func(message *model.MessageHub) { message.Direction = "outbound" },
	} {
		message := supplyChainDraftSource(71)
		mutate(message)
		authorizer := &supplyChainDraftAuthorizationStub{message: message}
		writer := &supplyChainDraftWriterStub{}
		service := NewSupplyChainDraftPersistenceService(authorizer, writer)
		_, err := service.PersistNormalizedDraft(tenant.WithTenantID(context.Background(), 71), 71, supplyChainNormalizedDraft(supplyChainDraftSource(71)))
		if !errors.Is(err, ErrSupplyChainDraftPersistenceDenied) || writer.calls != 0 {
			t.Fatalf("来源身份不匹配应拒绝保存，err=%v save=%d", err, writer.calls)
		}
	}
}

func TestSupplyChainDraftPersistence_PropagatesAuthorizationFailure(t *testing.T) {
	authorizer := &supplyChainDraftAuthorizationStub{err: errors.New("reauthorization unavailable")}
	writer := &supplyChainDraftWriterStub{}
	service := NewSupplyChainDraftPersistenceService(authorizer, writer)
	_, err := service.PersistNormalizedDraft(tenant.WithTenantID(context.Background(), 71), 71, supplyChainNormalizedDraft(supplyChainDraftSource(71)))
	if err == nil || writer.calls != 0 {
		t.Fatalf("重授权失败后不得写入，err=%v save=%d", err, writer.calls)
	}
}

func supplyChainDraftSource(tenantID uint) *model.MessageHub {
	occurredAt := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	return &model.MessageHub{ID: 809, TenantID: tenantID, AccountID: "account-17", ConversationID: "conversation-4", Platform: "synthetic", SenderID: "customer-23", Direction: "inbound", Content: "需要一百件合金部件，材质合金，价格面议，下月交付", SentAt: occurredAt}
}

func supplyChainNormalizedDraft(source *model.MessageHub) SupplyChainNormalizedDraft {
	return SupplyChainNormalizedDraft{
		TaskID: "task-809", Ordinal: 1, ModelVersion: "synthetic-model-v1",
		Role: model.SupplyChainRoleBuyer, Status: "review_required", SystemMessageID: uint64(source.ID),
		SourceAccountID: source.AccountID, ConversationID: source.ConversationID, Platform: source.Platform, SenderID: source.SenderID,
		Title: "合金部件采购", ProductServiceType: "合金部件", Description: "需要一百件合金部件",
		Specifications: []SupplyChainNormalizedSpecification{{Name: "材质", Value: "合金"}}, Price: "面议", TimeWindow: "下月",
		Evidence: []SupplyChainNormalizedFieldEvidence{
			{Field: "title", Quote: "合金部件", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
			{Field: "product_service_type", Quote: "合金部件", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
			{Field: "description", Quote: "需要一百件合金部件", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
			{Field: "specifications.材质", Quote: "合金", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
			{Field: "price", Quote: "面议", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
			{Field: "time_window", Quote: "下月", SystemMessageID: uint64(source.ID), MessageRef: "hub:809"},
		},
	}
}
