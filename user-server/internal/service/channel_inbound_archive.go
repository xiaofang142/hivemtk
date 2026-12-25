package service

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type channelArchiveStore interface {
	GetByMsgID(ctx context.Context, msgID string) (*model.MessageHub, error)
	GetLastInboundByConversation(ctx context.Context, conversationID string) (*model.MessageHub, error)
	Create(ctx context.Context, hub *model.MessageHub) error
}

type messageHubInboundArchive struct {
	store channelArchiveStore
}

func NewProductionInboundArchive() InboundArchiveRepository {
	return NewInboundArchiveWithStore(repository.NewMessageHubRepository())
}

func NewInboundArchiveWithStore(store channelArchiveStore) InboundArchiveRepository {
	return &messageHubInboundArchive{store: store}
}

func (a *messageHubInboundArchive) Available() bool {
	return a != nil && a.store != nil
}

func (a *messageHubInboundArchive) scopedCtx(ctx context.Context, tenantID uint) context.Context {
	return tenant.WithTenantID(ctx, tenantID)
}

func (a *messageHubInboundArchive) Exists(ctx context.Context, tenantID uint, eventID string) (bool, error) {
	if !a.Available() || eventID == "" {
		return false, repository.ErrChannelStoreUnavailable
	}
	hub, err := a.store.GetByMsgID(a.scopedCtx(ctx, tenantID), eventID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	return hub != nil, nil
}

func (a *messageHubInboundArchive) LastTimestamp(ctx context.Context, tenantID uint, conversationID string) (int64, error) {
	if !a.Available() {
		return 0, repository.ErrChannelStoreUnavailable
	}
	if conversationID == "" {
		return 0, nil
	}
	hub, err := a.store.GetLastInboundByConversation(a.scopedCtx(ctx, tenantID), conversationID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	if hub == nil {
		return 0, nil
	}
	return hub.SentAt.UnixMilli(), nil
}

func (a *messageHubInboundArchive) Archive(ctx context.Context, hub *model.MessageHub) error {
	if !a.Available() || hub == nil {
		return repository.ErrChannelStoreUnavailable
	}
	return a.store.Create(a.scopedCtx(ctx, hub.TenantID), hub)
}

type InboundBusinessTriggerFunc func(ctx context.Context, msg *model.MessageHub, identity *ChannelIdentity) (string, error)

func (f InboundBusinessTriggerFunc) Trigger(ctx context.Context, msg *model.MessageHub, identity *ChannelIdentity) (string, error) {
	if f == nil {
		return "not_started", nil
	}
	return f(ctx, msg, identity)
}

func NewProductionInboundOrchestrator(trigger InboundBusinessTrigger) *ChannelInboundOrchestrator {
	return NewChannelInboundOrchestrator(
		NewProductionInboundArchive(),
		NewChannelIdentityResolver(NewChannelAccountResolver()),
		trigger,
	)
}
