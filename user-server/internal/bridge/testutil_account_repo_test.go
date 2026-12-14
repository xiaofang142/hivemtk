package bridge

// recordingBridgeAccountRepo 是桥接账号仓储的测试替身，记录 Touch/SetOffline/IsOnline 调用。
//
// 原定义在 sse_online_state_test.go（该文件因 SSE 传输下线被删除），但它被
// channel_liveness_test.go 等出站存活探测用例复用，与 SSE 本身无关，故单独保留。

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

type recordingBridgeAccountRepo struct {
	touches     atomic.Int64
	offlines    atomic.Int64
	onlineCalls atomic.Int64
	touchKeys   chan string
	offlineKeys chan string
	onlineKeys  chan string
	// onlineByChannel 逐项回答「这个渠道账号在线吗」；未列出的键返回 onlineDefault。
	// onlineErr 非空时 IsOnline 一律失败——用来验探针读不到真值时的退化方向。
	onlineByChannel map[string]bool
	onlineDefault   bool
	onlineErr       error
}

func newRecordingBridgeAccountRepo() *recordingBridgeAccountRepo {
	return &recordingBridgeAccountRepo{
		touchKeys:       make(chan string, 64),
		offlineKeys:     make(chan string, 8),
		onlineKeys:      make(chan string, 32),
		onlineByChannel: map[string]bool{},
	}
}

func (f *recordingBridgeAccountRepo) Upsert(context.Context, BridgeAccountUpsert) error { return nil }
func (f *recordingBridgeAccountRepo) SetOffline(_ context.Context, channel, accountID string) error {
	f.offlines.Add(1)
	f.offlineKeys <- channel + ":" + accountID
	return nil
}
func (f *recordingBridgeAccountRepo) MarkVerifiedAccountOnline(_ context.Context, channel, accountID string) error {
	f.touches.Add(1)
	f.touchKeys <- channel + ":" + accountID
	return nil
}
func (f *recordingBridgeAccountRepo) ListForUser(context.Context, uint) ([]BridgeAccountView, error) {
	return nil, nil
}
func (f *recordingBridgeAccountRepo) IsOnline(_ context.Context, channel, accountID string) (bool, error) {
	f.onlineCalls.Add(1)
	f.onlineKeys <- channel + ":" + accountID
	if f.onlineErr != nil {
		return false, f.onlineErr
	}
	key := channel + ":" + accountID
	if on, ok := f.onlineByChannel[key]; ok {
		return on, nil
	}
	return f.onlineDefault, nil
}

// startOnlineSignalSSEServer 起一条短命 SSE 流：心跳 40ms、最长 240ms，跑完自行收尾。

// useRecordingRepo 装上记录型仓储并返回它，测试结束自动还原。
func useRecordingRepo(t *testing.T) *recordingBridgeAccountRepo {
	t.Helper()
	fake := newRecordingBridgeAccountRepo()
	prev := GlobalBridgeAccountRepo
	GlobalBridgeAccountRepo = fake
	t.Cleanup(func() { GlobalBridgeAccountRepo = prev })
	return fake
}

// nextKey 在限定时间内取一个被记录的键；取不到就是失败，绝不能阻塞等测试总超时。
func nextKey(t *testing.T, ch chan string, within time.Duration) string {
	t.Helper()
	select {
	case k := <-ch:
		return k
	case <-time.After(within):
		t.Fatalf("等待记录键超时（%s）⇒ 该写的一次都没发生", within)
		return ""
	}
}
