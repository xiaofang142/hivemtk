package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"github.com/stretchr/testify/require"
)

func TestLeadTailWatermark_AdvanceAndLateArrival(t *testing.T) {
	st := NewLeadTailWatermark()
	st.NoteEnqueued("a", 1, time.Unix(100, 0))
	st.NoteEnqueued("a", 2, time.Unix(105, 0))
	if st.Watermark("a") != 2 || st.Pending("a") != 2 {
		t.Fatalf("水位/待处理计数错误: %+v", st)
	}
	if !st.ShouldFlush("a", time.Unix(115, 0), 10*time.Second) {
		t.Fatal("达到最大等待应有确定尾判结果")
	}
	st.NoteJudged("a", 1, time.Unix(120, 0))
	st.NoteJudged("a", 2, time.Unix(121, 0))
	st.NoteJudged("a", 1, time.Unix(122, 0))
	if st.Pending("a") != 0 || st.Watermark("a") != 2 {
		t.Fatalf("重复/迟到判定不得改变新水位: %+v", st)
	}
}

func TestLeadTailWatermark_EnqueueIsNotCompletion(t *testing.T) {
	st := NewLeadTailWatermark()
	if st.Pending("x") != 0 || st.Watermark("x") != 0 {
		t.Fatal("空状态应无待处理与水位")
	}
	st.NoteEnqueued("x", 7, time.Unix(10, 0))
	if !st.HasUnfinished("x") {
		t.Fatal("仅入队必须保持未完成状态，不能像 BridgeLeadWorker 那样即返回完成")
	}
	st.NoteQueueFull("x", 8, time.Unix(11, 0))
	if st.Pending("x") != 2 {
		t.Fatalf("队列满不得丢请求，应保留待处理: %d", st.Pending("x"))
	}
}

func TestLeadTailWatermark_NoteJudgedThroughClearsEarlierPending(t *testing.T) {
	st := NewLeadTailWatermark()
	st.NoteEnqueued("k", 1, time.Unix(100, 0))
	st.NoteEnqueued("k", 2, time.Unix(101, 0))
	st.NoteEnqueued("k", 3, time.Unix(102, 0))
	st.NoteJudgedThrough("k", 3, time.Unix(200, 0))
	if st.Pending("k") != 0 {
		t.Fatalf("尾判到 seq=3 后应清空全部待处理，实际 %d", st.Pending("k"))
	}
	if st.Watermark("k") != 3 {
		t.Fatalf("水位应前进到 3，实际 %d", st.Watermark("k"))
	}
	if st.ShouldFlush("k", time.Unix(300, 0), time.Second) {
		t.Fatal("已结算的水位不应再触发尾判")
	}
}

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
