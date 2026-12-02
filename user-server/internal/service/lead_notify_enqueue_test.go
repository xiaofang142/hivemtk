package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"hivemtk-user/internal/model"
)

func TestLeadNotifyEnqueueOwner_DefersDeliveryAndDeduplicates(t *testing.T) {
	f := newDurableLeadNotifyFixture(t)
	f.addUser(t, 42, 11, true, 1)
	f.addRoute(t, &model.LeadMiningNotifyRoute{Scope: "tenant", Enabled: true, NotifyChannel: model.LeadNotifyChannelInApp,
		NotifyUserIDs: model.JSONStrings{"42"}})
	in := ArchiveClueInput{ClueID: "cycle-archive", Summary: "采购需求"}
	require.NoError(t, f.svc.EnqueueOwner(f.ctx, in, "customer"))
	require.NoError(t, f.svc.EnqueueOwner(f.ctx, in, "customer"))
	require.Zero(t, f.sender.count())
	items, err := f.outbox.ListOutboxByEvent(f.ctx, 11, in.ClueID)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "pending", items[0].Status)
	_, err = f.worker.RunOnce(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, f.sender.count())
}
