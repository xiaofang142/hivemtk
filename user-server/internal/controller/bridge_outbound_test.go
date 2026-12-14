package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/bridge"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"
	"hivemtk-user/internal/service"
)

type outboundCommitRecorder struct {
	calls int
	claim dto.BridgeOutboundClaim
	err   error
}

func (s *outboundCommitRecorder) CommitOutboundClaim(ctx context.Context, platform, account string, claim dto.BridgeOutboundClaim) error {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid != claim.TenantID || platform != claim.Platform || account != claim.AccountID {
		return service.ErrOutboundClaimInvalid
	}
	s.calls++
	s.claim = claim
	return s.err
}

func TestBridgeOutboundCommit_HTTPContract(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}).WithContext(tenant.WithTenantID(t.Context(), 1))
	previousEdition := edition.Current()
	edition.ResetForTest(edition.TypeCustom)
	t.Cleanup(func() { edition.ResetForTest(previousEdition) })
	channel := model.Channel{TenantID: 1, Name: "douyin", Code: "douyin", Type: "dm", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{TenantID: 1, ChannelID: channel.ID, Name: "commit-http", IdentifyCode: "outbound-commit-http", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	claim := dto.BridgeOutboundClaim{TenantID: 1, Platform: "douyin", AccountID: accountID, MsgID: "commit", ConversationID: "conversation", ClaimedAt: time.Now().UTC(), PushAttempts: 1}
	recorder := &outboundCommitRecorder{}
	ctrl := NewBridgeOutboundController(recorder)
	for _, test := range []struct {
		name string
		code string
		v    int
		err  error
		want int
	}{
		{name: "grant", code: account.IdentifyCode, v: 4, want: http.StatusOK},
		{name: "rejected", code: account.IdentifyCode, v: 4, err: service.ErrOutboundClaimRejected, want: http.StatusConflict},
		{name: "invalid", code: account.IdentifyCode, v: 4, err: service.ErrOutboundClaimInvalid, want: http.StatusBadRequest},
		{name: "legacy", code: account.IdentifyCode, v: 3, want: http.StatusUpgradeRequired},
		{name: "no credential", v: 4, want: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder.err = test.err
			body, err := json.Marshal(dto.BridgeOutboundCommitRequest{V: test.v, BridgeOutboundClaim: claim})
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/channelbus/outbox/commit?channel=douyin&account_id="+accountID, strings.NewReader(string(body)))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("X-Channel-Identify-Code", test.code)
			ctrl.Commit(c)
			if w.Code != test.want {
				t.Fatalf("提交许可状态不符：want=%d code=%d body=%s", test.want, w.Code, w.Body.String())
			}
			if test.want == http.StatusOK {
				var envelope struct {
					Code int                              `json:"code"`
					Data dto.BridgeOutboundCommitResponse `json:"data"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || envelope.Code != 0 || !envelope.Data.Granted || recorder.claim != claim {
					t.Fatalf("成功许可必须返回code=0与granted=true并保留原始claim：body=%s err=%v", w.Body.String(), err)
				}
			}
		})
	}
	if recorder.calls != 3 {
		t.Fatalf("旧协议与无凭据请求不得调用service：calls=%d", recorder.calls)
	}
}

func TestBridgeOutboundCommit_HTTPRoundTrip(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.MessageHub{}, &model.BridgeAccount{}).
		WithContext(tenant.WithTenantID(t.Context(), 1))
	outboundfixture.Migrate(t, database)
	previousEdition := edition.Current()
	edition.ResetForTest(edition.TypeCustom)
	t.Cleanup(func() { edition.ResetForTest(previousEdition) })
	channel := model.Channel{TenantID: 1, Name: "douyin", Code: "douyin", Type: "dm", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{TenantID: 1, ChannelID: channel.ID, Name: "round-trip", IdentifyCode: "outbound-round-trip", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	previousOnlineStore := bridge.GlobalBridgeAccountRepo
	bridge.RegisterBridgeAccountRepo(bridge.NewBridgeAccountRepository(database))
	t.Cleanup(func() { bridge.RegisterBridgeAccountRepo(previousOnlineStore) })
	svc := service.NewInboxIngressService(func(context.Context, string, string, string, time.Time) error { return nil })
	handler := bridge.NewBridgeIngestHandler(svc)
	router := gin.New()
	router.GET("/outbox", handler.GetBridgeOutbox)
	router.POST("/outbox/commit", NewBridgeOutboundController(svc).Commit)
	router.POST("/outbox/ack", handler.AckBridgeOutbox)
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path+"?channel=douyin&account_id="+accountID+"&v=4", strings.NewReader(string(encoded)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Channel-Identify-Code", account.IdentifyCode)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	for _, cancelled := range []bool{false, true} {
		row := model.MessageHub{
			TenantID: 1, Platform: "douyin", AccountID: accountID, MsgID: "round-trip-" + strconv.FormatBool(cancelled),
			ConversationID: "conversation", ReceiverID: "conversation", Direction: "outbound", MsgType: "text", Content: "桥接出站测试", Status: "pending",
		}
		outboundfixture.HumanReply(t, database, &row)
		if err := database.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		w := request(http.MethodGet, "/outbox", nil)
		var poll struct {
			Status   string                    `json:"status"`
			Messages []dto.BridgeOutboundClaim `json:"messages"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &poll); err != nil || w.Code != http.StatusOK || poll.Status != "ok" || len(poll.Messages) != 1 {
			t.Fatalf("真实轮询必须领取一条：code=%d body=%s err=%v", w.Code, w.Body.String(), err)
		}
		claim := poll.Messages[0]
		if claim.TenantID != 1 || claim.Platform != "douyin" || claim.AccountID != accountID || claim.MsgID != row.MsgID || claim.ConversationID != row.ConversationID || claim.ClaimedAt.IsZero() || claim.PushAttempts != 1 {
			t.Fatalf("轮询必须返回完整原始scope与租约：%+v", claim)
		}
		ackBody := struct {
			V     int                         `json:"v"`
			Items []dto.BridgeOutboundAckItem `json:"items"`
		}{V: 4, Items: []dto.BridgeOutboundAckItem{{BridgeOutboundClaim: claim, Status: "delivered"}}}
		assertAck := func(w *httptest.ResponseRecorder, status string, affected int) {
			t.Helper()
			var ack bridge.BridgeOutboxAckResponse
			if err := json.Unmarshal(w.Body.Bytes(), &ack); err != nil || w.Code != http.StatusOK || ack.Status != "ok" || ack.AffectedCount != affected || len(ack.Items) != 1 || ack.Items[0].Status != status || ack.Items[0].MsgID != claim.MsgID || ack.Items[0].ConversationID != claim.ConversationID {
				t.Fatalf("ACK必须返回精确租约处置%s：code=%d body=%s err=%v", status, w.Code, w.Body.String(), err)
			}
		}
		assertAck(request(http.MethodPost, "/outbox/ack", ackBody), "stale_claim", 0)
		if cancelled {
			if err := database.Model(&row).Update("status", "cancelled").Error; err != nil {
				t.Fatal(err)
			}
		}
		commit := dto.BridgeOutboundCommitRequest{V: 4, BridgeOutboundClaim: claim}
		w = request(http.MethodPost, "/outbox/commit", commit)
		if cancelled {
			if w.Code != http.StatusConflict {
				t.Fatalf("已取消租约不得授予许可：code=%d body=%s", w.Code, w.Body.String())
			}
			assertAck(request(http.MethodPost, "/outbox/ack", ackBody), "stale_claim", 0)
			continue
		}
		var permit struct {
			Code int                              `json:"code"`
			Data dto.BridgeOutboundCommitResponse `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &permit); err != nil || w.Code != http.StatusOK || permit.Code != 0 || !permit.Data.Granted {
			t.Fatalf("当前租约必须获得唯一许可：code=%d body=%s err=%v", w.Code, w.Body.String(), err)
		}
		if w := request(http.MethodPost, "/outbox/commit", commit); w.Code != http.StatusConflict {
			t.Fatalf("相同许可重试必须409：code=%d body=%s", w.Code, w.Body.String())
		}
		assertAck(request(http.MethodPost, "/outbox/ack", ackBody), "acked", 1)
		assertAck(request(http.MethodPost, "/outbox/ack", ackBody), "duplicate", 0)
	}
}
