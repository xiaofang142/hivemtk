package service

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func messageRetentionEnabled(ctx context.Context) bool {
	return GlobalConfigParam().GetBool(ctx, "retention", "message_retention_enabled", false)
}

func messageRetentionDryRun(ctx context.Context) bool {
	return GlobalConfigParam().GetBool(ctx, "retention", "message_retention_dry_run", true)
}

func messageRetentionTableSpecs(repo *repository.MessageRetentionRepository) []RetentionSpec {
	return []RetentionSpec{
		{
			Table: model.MessageHub{}.TableName(), Model: model.MessageHub{}, TimeCol: "created_at",
			DefaultDays: 365, AutomaticDeletionApproved: true,
			Enabled: messageRetentionEnabled,
			DryRun:  messageRetentionDryRun,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "message_hub_days", 365)
			},
			Count: func(ctx context.Context, cutoff time.Time) (int64, error) {
				return repo.CountBefore(ctx, model.MessageHub{}, "created_at", cutoff)
			},
			Delete: func(ctx context.Context, cutoff time.Time, batchLimit int) (int64, error) {
				return repo.ArchiveAndDeleteBeforeBatch(ctx, model.MessageHub{}, "created_at", cutoff, batchLimit)
			},
		},
		{
			Table: model.SessionMessage{}.TableName(), Model: model.SessionMessage{}, TimeCol: "created_at",
			DefaultDays: 365, AutomaticDeletionApproved: true,
			Enabled: messageRetentionEnabled,
			DryRun:  messageRetentionDryRun,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "session_messages_days", 365)
			},
			Count: func(ctx context.Context, cutoff time.Time) (int64, error) {
				return repo.CountBefore(ctx, model.SessionMessage{}, "created_at", cutoff)
			},
			Delete: func(ctx context.Context, cutoff time.Time, batchLimit int) (int64, error) {
				return repo.ArchiveAndDeleteBeforeBatch(ctx, model.SessionMessage{}, "created_at", cutoff, batchLimit)
			},
		},
		{
			Table: model.InboxConversation{}.TableName(), Model: model.InboxConversation{}, TimeCol: "deleted_at",
			DefaultDays: 365, AutomaticDeletionApproved: true,
			Enabled: messageRetentionEnabled,
			DryRun:  messageRetentionDryRun,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "inbox_conversations_days", 365)
			},
			Count: func(ctx context.Context, cutoff time.Time) (int64, error) {
				return repo.CountBefore(ctx, model.InboxConversation{}, "deleted_at", cutoff)
			},
			Delete: func(ctx context.Context, cutoff time.Time, batchLimit int) (int64, error) {
				return repo.ArchiveAndDeleteBeforeBatch(ctx, model.InboxConversation{}, "deleted_at", cutoff, batchLimit)
			},
		},
		{
			Table: model.WebhookEvent{}.TableName(), Model: model.WebhookEvent{}, TimeCol: "created_at",
			DefaultDays: 30, AutomaticDeletionApproved: true,
			Enabled: messageRetentionEnabled,
			DryRun:  messageRetentionDryRun,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "webhook_events_days", 30)
			},
			Count: func(ctx context.Context, cutoff time.Time) (int64, error) {
				return repo.CountBefore(ctx, model.WebhookEvent{}, "created_at", cutoff)
			},
			Delete: func(ctx context.Context, cutoff time.Time, batchLimit int) (int64, error) {
				return repo.ArchiveAndDeleteBeforeBatch(ctx, model.WebhookEvent{}, "created_at", cutoff, batchLimit)
			},
		},
		{
			Table: model.VisitorIngressOutbox{}.TableName(), Model: model.VisitorIngressOutbox{}, TimeCol: "created_at",
			DefaultDays: 365, AutomaticDeletionApproved: true,
			Enabled: messageRetentionEnabled,
			DryRun:  messageRetentionDryRun,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "visitor_ingress_outbox_days", 365)
			},
			Count: func(ctx context.Context, cutoff time.Time) (int64, error) {
				return repo.CountBefore(ctx, model.VisitorIngressOutbox{}, "created_at", cutoff)
			},
			Delete: func(ctx context.Context, cutoff time.Time, batchLimit int) (int64, error) {
				return repo.ArchiveAndDeleteBeforeBatch(ctx, model.VisitorIngressOutbox{}, "created_at", cutoff, batchLimit)
			},
		},
		{
			Table: model.RetentionArchive{}.TableName(), Model: model.RetentionArchive{}, TimeCol: "archived_at",
			DefaultDays: 90, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "retention_archives_days", 90)
			},
		},
	}
}

var messageRetentionCron *RetentionCleanupTask

func init() {
	messageRetentionCron = NewRetentionCleanupTask(NewRetentionCleaner(
		repository.NewRetentionCleanupRepo(),
		messageRetentionTableSpecs(repository.NewMessageRetentionRepository()),
	))
	messageRetentionCron.Start(context.Background())
}
