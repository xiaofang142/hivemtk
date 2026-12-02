package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/stretchr/testify/require"
)

func TestLeadAnalysisRecovery_QueueBackpressureRetainsCursor(t *testing.T) {
	svc, _, database, ctx := cycleServiceFixture(t)
	runner, ok := any(svc).(interface {
		recoverLeadMessages(context.Context, uint, uint, int) (uint, error)
	})
	require.True(t, ok, "production recovery must resume a bounded durable cursor")
	cycleServiceMessage(t, database, ctx, 1, true)
	cycleServiceMessage(t, database, ctx, 2, true)
	svc.queue = make(chan *model.MessageHub, 1)
	system := tenant.WithSystemScope(context.Background())
	cursor, err := runner.recoverLeadMessages(system, 0, 2, 2)
	require.NoError(t, err)
	require.EqualValues(t, 1, cursor)
	require.EqualValues(t, 1, (<-svc.queue).ID)
	cursor, err = runner.recoverLeadMessages(system, cursor, 2, 2)
	require.NoError(t, err)
	require.Zero(t, cursor)
	require.EqualValues(t, 2, (<-svc.queue).ID)
	_, err = runner.recoverLeadMessages(ctx, 0, 2, 2)
	require.Error(t, err)
}
