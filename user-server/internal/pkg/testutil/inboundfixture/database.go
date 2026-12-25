package inboundfixture

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func NewTestDB(t testing.TB, models ...any) *gorm.DB {
	t.Helper()
	return testutil.NewTestDB(t, Models(models...)...)
}

func NewTestDBOrSkip(t testing.TB, models ...any) *gorm.DB {
	t.Helper()
	return testutil.NewTestDBOrSkip(t, Models(models...)...)
}

func Models(models ...any) []any {
	ingress := []any{
		&model.MessageHub{}, &model.FeedbackRecordORM{},
		&model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{},
		&model.AgentQualityPolicy{}, &model.AgentQualityReceipt{},
		&model.ReplyDispatchDecision{}, &model.ReplyGroupGrant{},
	}
	return append(ingress, models...)
}
