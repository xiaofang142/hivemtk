package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestAckBridgeOutbox_DetailedItems_P3D(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, h, fixture := newCanonicalAckHandler(t, "douyin_web", "acc-p3d-1")
	const (
		channel  = "douyin_web"
		platform = "douyin"
		conv     = "conv_p3d"
	)
	accountID := fixture.AccountID
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	for _, c := range []string{"msg_a content", "msg_b content", "msg_c content"} {
		hub := &model.MessageHub{
			Platform:       platform,
			AccountID:      accountID,
			ConversationID: conv,
			MsgID:          "mh:" + c,
			MsgType:        "text",
			Content:        c,
			Direction:      "outbound",
			Status:         "committing",
			ClaimedAt:      &claimed,
			PushAttempts:   1,
		}
		if err := db.Create(hub).Error; err != nil {
			t.Fatalf("seed 失败: %v", err)
		}
	}

	if result, err := h.ingress.AckOutboundClaims(tenant.WithTenantID(context.Background(), fixture.TenantID), platform, accountID, []dto.BridgeOutboundAckItem{{BridgeOutboundClaim: dto.BridgeOutboundClaim{TenantID: fixture.TenantID, Platform: platform, AccountID: accountID, MsgID: "mh:msg_b content", ConversationID: conv, ClaimedAt: claimed, PushAttempts: 1}, Status: "delivered"}}); err != nil || result.AffectedCount != 1 {
		t.Fatalf("首次ack msg_b应确认一次，实际 (%+v, %v)", result, err)
	}

	body := protocol4AckBody(t, fixture, platform, claimed,
		BridgeOutboxAckItem{MsgID: "mh:msg_a content", ConversationID: conv, Status: "delivered"},
		BridgeOutboxAckItem{MsgID: "mh:msg_b content", ConversationID: conv, Status: "delivered"},
		BridgeOutboxAckItem{MsgID: "mh:msg_c content", ConversationID: conv, Status: "delivered"},
		BridgeOutboxAckItem{MsgID: "mh:msg_d content", ConversationID: conv, Status: "delivered"})
	req := httptest.NewRequest("POST", "/api/bridge/outbox/ack?channel="+channel+"&account_id="+accountID, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", fixture.Code)
	rr := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rr)
	c.Request = req
	h.AckBridgeOutbox(c)
	if rr.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d: %s", rr.Code, rr.Body.String())
	}

	respStr := rr.Body.String()
	expects := []string{
		`"status":"ok"`,
		`"affected_count":2`,
		`"acked_items_count":2`,
		`"duplicate_count":1`,
		`"not_in_scope_count":1`,
	}
	for _, e := range expects {
		if !strings.Contains(respStr, e) {
			t.Errorf("响应缺少 %q\n实际响应: %s", e, respStr)
		}
	}
	var response BridgeOutboxAckResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"mh:msg_a content": "acked", "mh:msg_b content": "duplicate", "mh:msg_c content": "acked", "mh:msg_d content": "stale_claim"}
	for _, item := range response.Items {
		if item.ConversationID != conv || item.Status != want[item.MsgID] {
			t.Errorf("逐项ACK不符：item=%+v", item)
		}
		delete(want, item.MsgID)
	}
	if len(want) != 0 {
		t.Errorf("缺少逐项ACK：%v", want)
	}
}

func TestAckBridgeOutbox_TooManyMsgIDs_P3D(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, h, fixture := newCanonicalAckHandler(t, "douyin_web", "acc-too-many")

	items := make([]BridgeOutboxAckItem, 501)
	for i := range items {
		items[i] = BridgeOutboxAckItem{MsgID: "mh:test", ConversationID: "conversation", Status: "delivered"}
	}
	body := protocol4AckBody(t, fixture, "douyin", time.Now(), items...)
	req := httptest.NewRequest("POST", "/api/bridge/outbox/ack?channel=douyin_web&account_id="+fixture.AccountID, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", fixture.Code)
	rr := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rr)
	c.Request = req
	h.AckBridgeOutbox(c)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("期望 400，实际 %d", rr.Code)
	}
	body2 := rr.Body.String()
	if !strings.Contains(body2, "too many msg_ids") {
		t.Errorf("响应缺少 'too many msg_ids' 提示: %s", body2)
	}
}

func TestAckOutboundDeliveredDetailed_CrossSession_P3D(t *testing.T) {
	db := setupBridgeTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := service.NewInboxIngressService()
	ctx := context.Background()
	const (
		channel   = "douyin_web"
		accountID = "acc_cross"
		content   = "cross session content"
	)
	for _, c := range []string{"conv_1", "conv_2"} {
		h := &model.MessageHub{
			Platform:       channel,
			AccountID:      accountID,
			ConversationID: c,
			MsgID:          "mh:cross",
			MsgType:        "text",
			Content:        content,
			Direction:      "outbound",
			Status:         "pending",
		}
		if err := db.Create(h).Error; err != nil {
			t.Fatalf("seed 失败: %v", err)
		}
	}
	res, err := svc.AckOutboundDeliveredDetailed(ctx, channel, accountID, []string{"mh:cross"}, "", "delivered", nil)
	if err != nil {
		t.Fatalf("AckOutboundDeliveredDetailed: %v", err)
	}
	if res.AffectedCount != 2 {
		t.Errorf("期望 affected=2（两条跨会话），实际 %d", res.AffectedCount)
	}
	if res.DuplicateCount != 0 {
		t.Errorf("期望 duplicate=0，实际 %d", res.DuplicateCount)
	}
	if res.NotFoundCount != 0 {
		t.Errorf("期望 not_found=0，实际 %d", res.NotFoundCount)
	}
	if len(res.Items) != 1 {
		t.Errorf("期望 items=1，实际 %d", len(res.Items))
	} else if res.Items[0].Status != "acked" {
		t.Errorf("期望 status=acked，实际 %s", res.Items[0].Status)
	}
}

// TestGetByMsgIDsInScope_OwnershipIsolation_P3D 验证 GetByMsgIDsInScope 严格按 (platform, account_id) 隔离。
func TestGetByMsgIDsInScope_OwnershipIsolation_P3D(t *testing.T) {
	db := setupBridgeTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	hubRepo := repository.NewMessageHubRepositoryWithDB(db)
	ctx := context.Background()
	for _, c := range []struct {
		acc, msg string
	}{
		{"acc_A", "mh:msgA"},
		{"acc_B", "mh:msgB"},
	} {
		h := &model.MessageHub{
			Platform:       "douyin_web",
			AccountID:      c.acc,
			ConversationID: "conv",
			MsgID:          c.msg,
			MsgType:        "text",
			Content:        c.msg,
			Direction:      "outbound",
			Status:         "pending",
		}
		if err := db.Create(h).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	rows, err := hubRepo.GetByMsgIDsInScope(ctx, "douyin_web", "acc_A", []string{"mh:msgA", "mh:msgB"})
	if err != nil {
		t.Fatalf("GetByMsgIDsInScope: %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("期望 1 条（只 accountA 的 msgA），实际 %d", len(rows))
	}
	if len(rows) > 0 && rows[0].MsgID != "mh:msgA" {
		t.Errorf("期望 msgA，实际 %s", rows[0].MsgID)
	}
}

func TestAckOutboundDeliveredDetailed_ConcurrentDoubleAck_P4(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupBridgeTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := service.NewInboxIngressService()
	ctx := context.Background()
	const (
		channel   = "douyin_web"
		accountID = "acc_race"
		msgID     = "mh:race_msg"
	)
	hub := &model.MessageHub{
		Platform:       channel,
		AccountID:      accountID,
		ConversationID: "conv_race",
		MsgID:          msgID,
		MsgType:        "text",
		Content:        "race content",
		Direction:      "outbound",
		Status:         "pending",
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	const N = 10
	results := make([]*service.AckOutboundResult, N)
	errs := make([]error, N)
	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		go func(idx int) {
			defer wg.Done()
			r, e := svc.AckOutboundDeliveredDetailed(ctx, channel, accountID, []string{msgID}, "", "delivered", nil)
			results[idx] = r
			errs[idx] = e
		}(i)
	}
	wg.Wait()
	totalAcked := 0
	totalDup := 0
	for i, r := range results {
		if errs[i] != nil {
			t.Errorf("worker %d err: %v", i, errs[i])
			continue
		}
		if r == nil {
			t.Errorf("worker %d nil result", i)
			continue
		}
		totalAcked += r.AckedItemsCount
		totalDup += r.DuplicateCount
	}
	if totalAcked != 1 {
		t.Errorf("期望总 acked_items_count=1（仅 1 个真正翻转），实际 %d", totalAcked)
	}
	if totalDup != N-1 {
		t.Errorf("期望总 duplicate=%d（其余 9 个幂等跳过），实际 %d", N-1, totalDup)
	}
}

func TestAckOutboundDeliveredDetailed_DuplicateMsgIDInput_P4(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupBridgeTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := service.NewInboxIngressService()
	ctx := context.Background()
	hub := &model.MessageHub{
		Platform:       "douyin",
		AccountID:      "acc_dup",
		ConversationID: "c",
		MsgID:          "mh:dup",
		MsgType:        "text",
		Content:        "dup content",
		Direction:      "outbound",
		Status:         "pending",
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	r, err := svc.AckOutboundDeliveredDetailed(ctx, "douyin", "acc_dup", []string{"mh:dup", "mh:dup", "mh:dup"}, "", "delivered", nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(r.Items) != 1 {
		t.Errorf("期望 items=1（去重后），实际 %d", len(r.Items))
	}
	if r.AckedItemsCount != 1 {
		t.Errorf("期望 acked_items_count=1，实际 %d", r.AckedItemsCount)
	}
}

func TestGetByMsgIDsInScope_OnlyOutbound_P4(t *testing.T) {
	db := setupBridgeTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	hubRepo := repository.NewMessageHubRepositoryWithDB(db)
	ctx := context.Background()
	for _, c := range []struct {
		direction, msg, conv string
	}{

		{"inbound", "mh:shared", "c_in"},
		{"outbound", "mh:shared", "c"},
	} {
		h := &model.MessageHub{
			Platform:       "douyin",
			AccountID:      "acc_d",
			ConversationID: c.conv,
			MsgID:          c.msg,
			MsgType:        "text",
			Content:        c.msg,
			Direction:      c.direction,
			Status:         "pending",
		}
		if err := db.Create(h).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	rows, err := hubRepo.GetByMsgIDsInScope(ctx, "douyin", "acc_d", []string{"mh:shared"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	outboundCount := 0
	for _, h := range rows {
		if h.Direction == "outbound" {
			outboundCount++
		}
	}
	if outboundCount != 1 {
		t.Errorf("期望仅返回 1 条 outbound，实际 %d 条（rows=%+v）", outboundCount, rows)
	}
}

// v2 items[] 的 status 是逐项带的，入口那道 v1 status 校验拦不到它。修复前它一路走到 service
// 报错回 500，而 v2 是按 (conversation_id, status) 分组后遍历 map 逐组落库，遍历序随机 ⇒
// 实测同一个请求 20 次里 15 次把好项落了库、5 次一格没落，客户端只看到一个不带原因的 500。
// 这一格锁住两件事：整批在任何写入之前被 400 拒掉，且报错文案点名到底是哪个值不认。
func TestAckBridgeOutbox_UnknownStatus_RejectsWholeBatchBeforeWrite_P3D(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, h, fixture := newCanonicalAckHandler(t, "douyin", "acc-v2-bad-status")
	const channel = "douyin"
	accountID := fixture.AccountID
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	seed := []struct{ msg, conv string }{
		{"mh:v2bs_a", "conv_v2bs_1"},
		{"mh:v2bs_b", "conv_v2bs_2"},
		{"mh:v2bs_c", "conv_v2bs_1"},
	}
	for _, s := range seed {
		hub := &model.MessageHub{
			Platform:       channel,
			AccountID:      accountID,
			ConversationID: s.conv,
			MsgID:          s.msg,
			MsgType:        "text",
			Content:        "v2 bad status content " + s.msg,
			Direction:      "outbound",
			Status:         "committing",
			ClaimedAt:      &claimed,
			PushAttempts:   1,
		}
		if err := db.Create(hub).Error; err != nil {
			t.Fatalf("seed %s 失败: %v", s.msg, err)
		}
	}

	body := protocol4AckBody(t, fixture, "douyin", claimed,
		BridgeOutboxAckItem{MsgID: "mh:v2bs_a", ConversationID: "conv_v2bs_1", Status: "delivered"},
		BridgeOutboxAckItem{MsgID: "mh:v2bs_b", ConversationID: "conv_v2bs_2", Status: "delivered"},
		BridgeOutboxAckItem{MsgID: "mh:v2bs_c", ConversationID: "conv_v2bs_1", Status: "shipped"})
	req := httptest.NewRequest("POST", "/api/bridge/outbox/ack?channel="+channel+"&account_id="+accountID, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", fixture.Code)
	rr := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rr)
	c.Request = req
	h.AckBridgeOutbox(c)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("期望 400（入参错误），实际 %d: %s", rr.Code, rr.Body.String())
	}
	respStr := rr.Body.String()
	for _, want := range []string{`"status":"error"`, `invalid outbound scope, claim or status`} {
		if !strings.Contains(respStr, want) {
			t.Errorf("响应缺少 %q\n实际响应: %s", want, respStr)
		}
	}

	var changed int64
	if err := db.Model(&model.MessageHub{}).
		Where("account_id = ? AND status <> ?", accountID, "committing").
		Count(&changed).Error; err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if changed != 0 {
		t.Errorf("未知状态请求后仍有 %d 行被改写，期望 0（整批拒在写之前）", changed)
	}

	// 同一个请求重复 20 次，读数必须恒定（修复前这里是 15/5 摆动）
	for i := 0; i < 20; i++ {
		req := httptest.NewRequest("POST", "/api/bridge/outbox/ack?channel="+channel+"&account_id="+accountID, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Channel-Identify-Code", fixture.Code)
		rr := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rr)
		c.Request = req
		h.AckBridgeOutbox(c)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("第 %d 次重放期望恒 400，实际 %d: %s", i, rr.Code, rr.Body.String())
		}
	}
	if err := db.Model(&model.MessageHub{}).
		Where("account_id = ? AND status <> ?", accountID, "committing").
		Count(&changed).Error; err != nil {
		t.Fatalf("重放后统计失败: %v", err)
	}
	if changed != 0 {
		t.Errorf("重放 20 次后有 %d 行被改写，期望 0", changed)
	}
}
