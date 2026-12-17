package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"hivemtk-user/internal/model"
)

func TestLeadNotifyEnqueueOwner_DeduplicatesDemandAcrossClueRevisions(t *testing.T) {
	f := newDurableLeadNotifyFixture(t)
	f.addUser(t, 42, 11, true, 1)
	f.addRoute(t, &model.LeadMiningNotifyRoute{Scope: "tenant", Enabled: true, NotifyChannel: model.LeadNotifyChannelInApp,
		NotifyUserIDs: model.JSONStrings{"42"}})
	first := ArchiveClueInput{ClueID: "clue-revision-1", DemandID: "demand-stable-1", Summary: "采购需求", PolicyVersion: 3, Qualification: "qualified"}
	second := ArchiveClueInput{ClueID: "clue-revision-2", DemandID: "demand-stable-1", Summary: "采购需求修订", PolicyVersion: 4, Qualification: "qualified"}
	require.NoError(t, f.svc.EnqueueOwner(f.ctx, first, "customer"))
	require.NoError(t, f.svc.EnqueueOwner(f.ctx, second, "customer"))
	var rows []model.LeadNotifyOutbox
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND demand_id = ?", 11, "demand-stable-1").Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Contains(t, rows[0].NoticeEventID, model.LeadNoticeEventFirstQualified+":")
	require.NotEmpty(t, rows[0].NoticeEventID)
	require.NotEmpty(t, rows[0].RecipientDigest)
	require.Equal(t, uint(3), rows[0].PolicyVersion)
	require.Equal(t, "qualified", rows[0].Qualification)
}

func TestLeadNotifyEnqueueOwner_FreezesRecipientsAndTracksEventStatus(t *testing.T) {
	f := newDurableLeadNotifyFixture(t)
	f.addUser(t, 42, 11, true, 1)
	f.addUser(t, 43, 11, true, 1)
	route := &model.LeadMiningNotifyRoute{RouteID: "route-freeze", Scope: "tenant", Enabled: true, NotifyChannel: model.LeadNotifyChannelInApp,
		NotifyUserIDs: model.JSONStrings{"42"}}
	f.addRoute(t, route)
	in := ArchiveClueInput{ClueID: "clue-freeze", DemandID: "demand-freeze", Summary: "采购需求", PolicyVersion: 4, Qualification: "qualified"}
	require.NoError(t, f.svc.EnqueueOwner(f.ctx, in, "customer"))
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadMiningNotifyRoute{}).
		Where("tenant_id = ? AND route_id = ?", 11, route.RouteID).Update("notify_user_ids", model.JSONStrings{"42", "43"}).Error)
	require.NoError(t, f.svc.EnqueueOwner(f.ctx, in, "customer"))
	var rows []model.LeadNotifyOutbox
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND demand_id = ?", 11, in.DemandID).Order("recipient").Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, "42", rows[0].Recipient)
	var event model.LeadNoticeEvent
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND demand_id = ?", 11, in.DemandID).Take(&event).Error)
	require.Equal(t, model.JSONStrings{"42"}, event.RecipientsJSON)
	require.Equal(t, model.LeadNoticeEventPending, event.Status)
	_, err := f.worker.RunOnce(f.ctx)
	require.NoError(t, err)
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND demand_id = ?", 11, in.DemandID).Take(&event).Error)
	require.Equal(t, model.LeadNoticeEventSent, event.Status)
}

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
