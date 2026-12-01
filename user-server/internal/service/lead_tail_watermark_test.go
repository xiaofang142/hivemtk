package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

// LM-09 正例：尾触发保留最新水位，最大等待有确定结果；旧水位后到不覆盖新水位。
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
	st.NoteJudged("a", 1, time.Unix(122, 0)) // 迟到旧任务
	if st.Pending("a") != 0 || st.Watermark("a") != 2 {
		t.Fatalf("重复/迟到判定不得改变新水位: %+v", st)
	}
}

// LM-09 反例：仅入队不算完成；未入队不生成待处理；队列满时仍保留水位请求。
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

// TestLeadTailWatermark_NoteJudgedThroughClearsEarlierPending 回归尾判死循环：
// 同一会话重复 Enqueue 会留下多个 pending seq；尾判只清最新 seq 时，旧 seq 永远
// 留在 pending，ShouldFlush 每 5s 再触发一次，形成空转。尾判成功应清到该水位。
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

// 关闭规则后仍反复尾判重放：completeTail 必须同时清水位并丢掉重放候选。
func TestLeadMining_CompleteTailClearsWatermarkAndCandidate(t *testing.T) {
	s := &Service{tail: NewLeadTailWatermark()}
	s.tail.NoteEnqueued("k", 1, time.Unix(100, 0))
	s.tail.NoteEnqueued("k", 2, time.Unix(101, 0))
	s.tailHubs.Store("k", leadTailCandidate{seq: 2})

	s.completeTail("k", 2)

	if s.tail.Pending("k") != 0 {
		t.Fatalf("尾判水位应清空到 seq=2，实际 pending=%d", s.tail.Pending("k"))
	}
	if s.tail.ShouldFlush("k", time.Unix(999, 0), time.Second) {
		t.Fatal("completeTail 后不得再触发尾判")
	}
	if _, ok := s.tailHubs.Load("k"); ok {
		t.Fatal("completeTail 后必须删除重放候选")
	}
}

func TestLeadMining_EnqueueSkipsGroupConversations(t *testing.T) {
	s := &Service{queue: make(chan *model.MessageHub, 1)}
	s.Enqueue(&model.MessageHub{MsgID: "hub:group:1", IsGroup: true, GroupID: "g1", Direction: "inbound"})
	if got := len(s.queue); got != 0 {
		t.Fatalf("group message must not enter lead-mining queue, got %d", got)
	}
}

func TestLeadMining_SkipHub(t *testing.T) {
	cases := []struct {
		name string
		hub  *model.MessageHub
		want bool
	}{
		{"nil", nil, true},
		{"group", &model.MessageHub{IsGroup: true, MsgType: model.MsgTypeText, Content: "多少钱"}, true},
		{"image", &model.MessageHub{MsgType: "image", Content: "x"}, true},
		{"placeholder", &model.MessageHub{MsgType: model.MsgTypeText, Content: "[表情]"}, true},
		{"text", &model.MessageHub{MsgType: model.MsgTypeText, Content: "多少钱"}, false},
	}
	for _, tc := range cases {
		if got := leadMiningSkipHub(tc.hub); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}
