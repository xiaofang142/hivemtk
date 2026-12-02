package service

import (
	"testing"

	"hivemtk-user/internal/model"

	"github.com/stretchr/testify/require"
)

func TestLeadMining_CompletedCycleIsNotReplayed(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t)
	first := cycleServiceMessage(t, database, ctx, 1, true)
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.NoError(t, svc.processCycle(ctx, first))
	require.Empty(t, judge.contexts)
	require.NoError(t, svc.processCycle(ctx, second))
	require.NoError(t, svc.processCycle(ctx, first))
	require.NoError(t, svc.processCycle(ctx, second))
	require.Len(t, judge.contexts, 1)
	var cycles []model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Find(&cycles).Error)
	require.Len(t, cycles, 1)
	require.Equal(t, "completed", cycles[0].Status)
	var scope model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).First(&scope).Error)
	require.Empty(t, scope.ActiveCycleID)
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Find(&receipts).Error)
	require.Len(t, receipts, 2)
	for _, receipt := range receipts {
		require.Equal(t, "consumed", receipt.State)
		require.Equal(t, cycles[0].CycleID, receipt.CycleID)
	}
}

func TestLeadMining_EnqueueRejectsUnpersistedGroupMessage(t *testing.T) {
	s := &Service{queue: make(chan *model.MessageHub, 1)}
	s.Enqueue(&model.MessageHub{MsgID: "hub:group:1", IsGroup: true, GroupID: "g1", Direction: "inbound"})
	if got := len(s.queue); got != 0 {
		t.Fatalf("缺少持久化ID、租户和正文的群消息不得入队，实际 %d", got)
	}
}

func TestLeadMining_SkipHub(t *testing.T) {
	cases := []struct {
		name string
		hub  *model.MessageHub
		want bool
	}{
		{"nil", nil, true},
		{"group", &model.MessageHub{IsGroup: true, MsgType: model.MsgTypeText, Content: "多少钱"}, false},
		{"image", &model.MessageHub{MsgType: "image", Content: "x"}, true},
		{"placeholder", &model.MessageHub{MsgType: model.MsgTypeText, Content: "[表情]"}, true},
		{"text", &model.MessageHub{MsgType: model.MsgTypeText, Content: "多少钱"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := leadMiningSkipHub(tc.hub); got != tc.want {
				t.Fatalf("过滤结果错误：got=%v want=%v", got, tc.want)
			}
		})
	}
}
