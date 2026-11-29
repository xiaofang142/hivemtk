package channelgw

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// 身份绑定回归测试（F-S055-01 / F-S055-02 / F-S055-10）。
//
// 覆盖三类断言：
//  1. register 帧自报的 channel/account 与绑定器返回的权威身份不一致 ⇒ 拒绝；
//  2. 连接后续的落库/认领/ack 只用规范账号行 ID，平台标识只作绑定期的映射输入；
//  3. 帧内单条消息不得覆盖连接身份，超限批次被截断且客户端可见。

type identityPipeline struct {
	mu sync.Mutex

	ingested []*model.MessageEvent
	history  []*model.MessageEvent

	claimCalls     int
	claimedChannel string
	claimedAccount string
	ackChannel     string
	ackAccount     string
	claimQue       []*model.MessageHub
}

func (p *identityPipeline) IngestBatch(_ context.Context, events []*model.MessageEvent) (*IngestBatchResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ingested = append(p.ingested, events...)
	res := &IngestBatchResult{PerEvent: make([]*IngestEventResult, len(events))}
	for i := range events {
		res.PerEvent[i] = &IngestEventResult{Accepted: true}
	}
	return res, nil
}

func (p *identityPipeline) PersistHistory(_ context.Context, ev *model.MessageEvent, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.history = append(p.history, ev)
	return nil
}

func (p *identityPipeline) ClaimOutbound(_ context.Context, channel, accountID string, limit int) ([]*model.MessageHub, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.claimCalls++
	p.claimedChannel, p.claimedAccount = channel, accountID
	if len(p.claimQue) == 0 {
		return nil, nil
	}
	n := len(p.claimQue)
	if n > limit {
		n = limit
	}
	out := p.claimQue[:n]
	p.claimQue = p.claimQue[n:]
	return out, nil
}

func (p *identityPipeline) AckOutbound(_ context.Context, channel, accountID string, msgIDs []string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ackChannel, p.ackAccount = channel, accountID
	return len(msgIDs), nil
}

func (p *identityPipeline) AckOutboundDetailed(_ context.Context, channel, accountID string, msgIDs []string, _, _ string, _ map[string]OutboundAckInput, _ AckOutboundClaimFence) (*AckOutboundResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ackChannel, p.ackAccount = channel, accountID
	res := &AckOutboundResult{Items: make([]OutboundAckItem, 0, len(msgIDs))}
	for _, id := range msgIDs {
		res.Items = append(res.Items, OutboundAckItem{MsgID: id, Status: model.BridgeAckStatusAcked})
	}
	res.AckedItemsCount = len(msgIDs)
	return res, nil
}

func (p *identityPipeline) snapshot() (ingested []*model.MessageEvent, claimCalls int, claimedChannel, claimedAccount string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*model.MessageEvent(nil), p.ingested...), p.claimCalls, p.claimedChannel, p.claimedAccount
}

func newIdentityServer(t *testing.T, fp IngressPipeline, binder func(*http.Request, string, string) (context.Context, *BoundIdentity, error)) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	tr := NewWSTransport(fp, nil)
	tr.pushInterval = 40 * time.Millisecond
	tr.TenantBinder = binder
	r.GET("/api/ws/channel", tr.HandleWS)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// boundIdentity 返回固定权威身份；AccountRef 取帧自报值（绑定器已验证它指向该行）。
func boundIdentity(channel, accountID string) func(*http.Request, string, string) (context.Context, *BoundIdentity, error) {
	return func(_ *http.Request, _, asserted string) (context.Context, *BoundIdentity, error) {
		return context.Background(), &BoundIdentity{
			TenantID:   5,
			Channel:    channel,
			AccountID:  accountID,
			AccountRef: asserted,
		}, nil
	}
}

func dialIdentity(t *testing.T, srv *httptest.Server, channel, accountID string) *websocket.Conn {
	t.Helper()
	conn := dialWS(t, srv)
	if err := conn.WriteJSON(registerFrame(channel, accountID)); err != nil {
		t.Fatalf("发送 register 帧失败: %v", err)
	}
	return conn
}

// register 帧自报账号与绑定器验证的声明不一致 ⇒ 拒绝，双泵不启动。
//
// 绑定器对平台别名（如 xhs-user-7）会把 AccountRef 原样回填；这里模拟绑定器
// 只认内部行 ID 42、帧却自报 acc-other 的情形——admitIdentity 必须拒绝，
// 不能让帧里的另一个值混进已认证连接。
func TestWS_RegisterRejectsAccountMismatch(t *testing.T) {
	fp := &identityPipeline{}
	srv := newIdentityServer(t, fp, func(_ *http.Request, _, _ string) (context.Context, *BoundIdentity, error) {
		return context.Background(), &BoundIdentity{
			TenantID:   5,
			Channel:    model.ChannelDouyin,
			AccountID:  "42",
			AccountRef: "42",
		}, nil
	})

	conn := dialIdentity(t, srv, model.ChannelDouyin, "acc-other")
	f := readFrame(t, conn, 2*time.Second)
	if f.Type != FrameRegisterReject || f.Reason != wsReasonIdentityMismatch {
		t.Fatalf("账号不一致必须拒绝: %+v", f)
	}

	time.Sleep(150 * time.Millisecond)
	ingested, claimCalls, _, _ := fp.snapshot()
	if len(ingested) != 0 || claimCalls != 0 {
		t.Errorf("拒绝后管道仍被调用：ingest=%d claim=%d", len(ingested), claimCalls)
	}
}

// register 帧自报渠道与识别码所属渠道不一致 ⇒ 拒绝。
func TestWS_RegisterRejectsChannelMismatch(t *testing.T) {
	fp := &identityPipeline{}
	srv := newIdentityServer(t, fp, boundIdentity(model.ChannelDouyin, "42"))

	conn := dialIdentity(t, srv, model.ChannelXHS, "42")
	f := readFrame(t, conn, 2*time.Second)
	if f.Type != FrameRegisterReject || f.Reason != wsReasonIdentityMismatch {
		t.Fatalf("渠道不一致必须拒绝: %+v", f)
	}
}

// 绑定器返回的账号不是内部行 ID（平台标识原文）⇒ 拒绝：它当认领键只会静默零下发。
func TestWS_RegisterRejectsNonNumericCanonicalAccount(t *testing.T) {
	fp := &identityPipeline{}
	srv := newIdentityServer(t, fp, boundIdentity(model.ChannelDouyin, "xhs-user-9"))

	conn := dialIdentity(t, srv, model.ChannelDouyin, "xhs-user-9")
	f := readFrame(t, conn, 2*time.Second)
	if f.Type != FrameRegisterReject || f.Reason != wsReasonIdentityUnavailable {
		t.Fatalf("非行 ID 的规范账号必须拒绝: %+v", f)
	}
}

// 平台标识只在绑定期映射一次；连接后续的入站落库、出站认领、ack 回写共用行 ID。
func TestWS_CanonicalAccountIsTheOnlyClaimKey(t *testing.T) {
	fp := &identityPipeline{}
	srv := newIdentityServer(t, fp, boundIdentity(model.ChannelDouyin, "42"))

	conn := dialIdentity(t, srv, model.ChannelDouyin, "xhs-user-7")

	if err := conn.WriteJSON(&Frame{
		V: CurrentProtocolVersion, Type: FrameInbound,
		Message: &IngestMessage{EventID: "ev-1", ConversationID: "cv-1", Content: "你好"},
	}); err != nil {
		t.Fatalf("发送 inbound 失败: %v", err)
	}
	ack := readFrame(t, conn, 3*time.Second)
	if ack.Type != FrameAck || len(ack.Results) != 1 || !ack.Results[0].Accepted {
		t.Fatalf("expect accepted ack, got %+v", ack)
	}
	if ack.AccountID != "42" {
		t.Errorf("ack 帧账号 = %q，期望规范行 ID 42", ack.AccountID)
	}

	fp.mu.Lock()
	if len(fp.ingested) != 1 {
		fp.mu.Unlock()
		t.Fatalf("ingest 次数 = %d，期望 1", len(fp.ingested))
	}
	gotAccount, _ := fp.ingested[0].Extra["account_id"].(string)
	fp.claimQue = append(fp.claimQue, &model.MessageHub{MsgID: "msg-1", ConversationID: "cv-1", Content: "回复", MsgType: "text"})
	fp.mu.Unlock()
	if gotAccount != "42" {
		t.Errorf("入站 extra.account_id = %q，期望规范行 ID 42", gotAccount)
	}
	if fp.ingested[0].SessionID == "" || !strings.Contains(fp.ingested[0].SessionID, ":42:") {
		t.Errorf("session_id = %q，期望含规范账号段 :42:", fp.ingested[0].SessionID)
	}

	reply := readFrame(t, conn, 3*time.Second)
	if reply.Type != FrameOutboundReply {
		t.Fatalf("期望 outbound_reply，got %+v", reply)
	}
	if reply.AccountID != "42" || reply.Reply == nil || reply.Reply.AccountID != "42" {
		t.Errorf("出站帧账号不是规范行 ID: frame=%q reply=%v", reply.AccountID, reply.Reply)
	}

	_, _, claimedChannel, claimedAccount := fp.snapshot()
	if claimedChannel != model.ChannelDouyin || claimedAccount != "42" {
		t.Errorf("ClaimOutbound 键 = (%q,%q)，期望 (douyin,42)", claimedChannel, claimedAccount)
	}

	if err := conn.WriteJSON(&Frame{V: CurrentProtocolVersion, Type: FrameAck, MsgIDs: []string{"msg-1"}}); err != nil {
		t.Fatalf("发送 ack 失败: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fp.mu.Lock()
		acc := fp.ackAccount
		fp.mu.Unlock()
		if acc != "" {
			if acc != "42" {
				t.Errorf("AckOutbound 账号 = %q，期望 42", acc)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("ack 未回写管道")
}

// 帧内单条消息不得覆盖连接身份：指向另一个账号的消息被逐条拒绝。
func TestWS_MessageAccountMismatchRejected(t *testing.T) {
	fp := &identityPipeline{}
	srv := newIdentityServer(t, fp, boundIdentity(model.ChannelDouyin, "42"))

	conn := dialIdentity(t, srv, model.ChannelDouyin, "42")
	if err := conn.WriteJSON(&Frame{
		V: CurrentProtocolVersion, Type: FrameInbound,
		Message: &IngestMessage{EventID: "ev-bad", AccountID: "43", ConversationID: "cv-1", Content: "hi"},
	}); err != nil {
		t.Fatalf("发送 inbound 失败: %v", err)
	}
	ack := readFrame(t, conn, 3*time.Second)
	if ack.Type != FrameAck || len(ack.Results) != 1 {
		t.Fatalf("期望 1 条拒绝结果，got %+v", ack)
	}
	if ack.Results[0].Accepted || ack.Results[0].EventID != "ev-bad" || ack.Results[0].Reason != wsReasonMessageMismatch {
		t.Errorf("越权账号消息必须逐条拒绝: %+v", ack.Results[0])
	}
	ingested, _, _, _ := fp.snapshot()
	if len(ingested) != 0 {
		t.Errorf("被拒绝的消息不得进入 IngestBatch: %+v", ingested)
	}
}

// 渠道别名在准入处归一：douyin_web 消息在 douyin 连接上必须被接受。
func TestWS_MessageChannelAliasAccepted(t *testing.T) {
	fp := &identityPipeline{}
	srv := newIdentityServer(t, fp, boundIdentity(model.ChannelDouyin, "42"))

	conn := dialIdentity(t, srv, model.ChannelDouyin, "42")
	if err := conn.WriteJSON(&Frame{
		V: CurrentProtocolVersion, Type: FrameInbound,
		Message: &IngestMessage{EventID: "ev-alias", Channel: "douyin_web", ConversationID: "cv-1", Content: "hi"},
	}); err != nil {
		t.Fatalf("发送 inbound 失败: %v", err)
	}
	ack := readFrame(t, conn, 3*time.Second)
	if len(ack.Results) != 1 || !ack.Results[0].Accepted {
		t.Fatalf("别名渠道应被接受: %+v", ack.Results)
	}
}

// 超限批次被截断到 ingest_max_messages，并在 ack 里回一条可见的截断结果。
func TestWS_IngestBatchCapTruncates(t *testing.T) {
	fp := &identityPipeline{}
	srv := newIdentityServer(t, fp, boundIdentity(model.ChannelDouyin, "42"))

	conn := dialIdentity(t, srv, model.ChannelDouyin, "42")

	limit := runtimeWSIngestMaxMessages(context.Background())
	msgs := make([]*IngestMessage, 0, limit+5)
	for i := 0; i < limit+5; i++ {
		msgs = append(msgs, &IngestMessage{EventID: "ev-flood", ConversationID: "cv-1", Content: "x"})
	}
	before := WSIngestTruncatedMessages.Load()
	if err := conn.WriteJSON(&Frame{V: CurrentProtocolVersion, Type: FrameInbound, Messages: msgs}); err != nil {
		t.Fatalf("发送批量 inbound 失败: %v", err)
	}
	ack := readFrame(t, conn, 5*time.Second)
	if ack.Type != FrameAck {
		t.Fatalf("期望 ack，got %+v", ack)
	}
	if got := WSIngestTruncatedMessages.Load() - before; got != 5 {
		t.Errorf("截断计数增量 = %d，期望 5", got)
	}
	foundTruncated := false
	for _, r := range ack.Results {
		if r != nil && !r.Accepted && r.EventID == "" && r.Reason != "" {
			foundTruncated = true
		}
	}
	if !foundTruncated {
		t.Errorf("ack 必须包含截断信号: %+v", ack.Results)
	}
	ingested, _, _, _ := fp.snapshot()
	if len(ingested) != limit {
		t.Errorf("IngestBatch 条数 = %d，期望上限 %d", len(ingested), limit)
	}
}

// 升级握手必须有超时：没有 HandshakeTimeout 的对端可以钉住 handler。
func TestWS_UpgraderHasHandshakeTimeout(t *testing.T) {
	tr := NewWSTransport(&fakePipeline{}, nil)
	if tr.upgrader.HandshakeTimeout <= 0 {
		t.Fatal("websocket.Upgrader 未设置 HandshakeTimeout")
	}
}
