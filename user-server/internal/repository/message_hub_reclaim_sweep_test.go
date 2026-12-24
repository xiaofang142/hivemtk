package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"
)

func TestReclaimOutboundSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("需要测试库")
	}
	database := testutil.NewTestDB(t, &model.MessageHub{})
	if database == nil {
		t.Fatal("测试库不可达：回收语义是否收口无法判定")
	}
	outboundfixture.Migrate(t, database)
	ctx := tenant.WithTenantID(context.Background(), 1)
	repo := NewMessageHubRepositoryWithDB(database)
	t.Cleanup(func() {
		database.Where("conversation_id LIKE ?", "reclaim-sweep-%").Delete(&model.MessageHub{})
	})

	seq := 0
	mk := func(status string, age time.Duration, claimedAge time.Duration, attempts int, extra model.JSONMap) model.MessageHub {
		seq++
		row := model.MessageHub{
			TenantID: 1, GroupCode: "taobao", AccountID: "reclaim-sweep-acc", Direction: "outbound",
			Status: status, MsgType: "text", SenderID: "reclaim-sweep-acc", ReceiverID: "reclaim-sweep-peer",
			Content: "回收巡检样本", ConversationID: "reclaim-sweep-conv",
			MsgID:        fmt.Sprintf("reclaim-sweep-%s-%d-%d", status, seq, time.Now().UnixNano()),
			PushAttempts: attempts, Extra: extra,
		}
		if claimedAge >= 0 {
			c := time.Now().Add(-claimedAge)
			row.ClaimedAt = &c
		}
		row.CreatedAt = time.Now().Add(-age)
		row.UpdatedAt = row.CreatedAt
		return row
	}

	seed := []model.MessageHub{
		mk("inflight", time.Hour, 2*time.Minute, 1, nil),
		mk("pending", time.Hour, -1, MaxOutboundPushAttempts, nil),
		mk("inflight", time.Hour, 2*time.Minute, MaxOutboundPushAttempts, nil),
		mk("pending", 30*24*time.Hour, -1, 1, nil),
		mk("inflight", 30*24*time.Hour, 2*time.Minute, 1, nil),
		mk("pending", time.Hour, -1, 1, nil),
		mk("pending", 30*24*time.Hour, -1, 1, model.JSONMap{"duplicate_of": "mh:orig"}),
		mk("pending", 30*24*time.Hour, -1, 1, model.JSONMap{"delivery_kind": "audit"}),
		mk("send_failed", 30*24*time.Hour, -1, 1, nil),
		mk("inflight", 3*time.Minute, 2*time.Minute, 1, nil),
		mk("inflight", 3*time.Minute, 2*time.Minute, 2, nil),
	}
	outboundfixture.HumanReplies(t, database.WithContext(ctx), seed)
	for i := range seed {
		if err := database.Create(&seed[i]).Error; err != nil {
			t.Fatalf("造样失败[%d]: %v", i, err)
		}
	}

	reclaimed, exhausted, aged, err := repo.ReclaimOutboundSweep(ctx, 30*time.Second, 7*24*time.Hour)
	if err != nil {
		t.Fatalf("回收巡检失败: %v", err)
	}
	if reclaimed != 2 {
		t.Errorf("① 超时 inflight 回收数=%d，期望 2", reclaimed)
	}
	if exhausted != 2 {
		t.Errorf("② 到界升级数=%d，期望 2", exhausted)
	}
	if aged != 2 {
		t.Errorf("③ 陈旧老化数=%d，期望 2", aged)
	}

	var statuses map[string]int
	var rows []model.MessageHub
	if err := database.Where("conversation_id = ? AND direction = 'outbound'", "reclaim-sweep-conv").Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if len(rows) != len(seed) {
		t.Fatalf("出站行数=%d，期望 %d", len(rows), len(seed))
	}
	for index, want := range []string{"inflight", "failed", "failed", "expired", "expired", "pending", "pending", "pending", "send_failed", "pending", "pending"} {
		if rows[index].ID != seed[index].ID || rows[index].Status != want || (want == "inflight") != (rows[index].ClaimedAt != nil) {
			t.Errorf("出站行 %d 状态=%s 认领时间=%v，期望 %s", seed[index].ID, rows[index].Status, rows[index].ClaimedAt, want)
		}
	}
	statuses = map[string]int{}
	for _, r := range rows {
		statuses[r.Status]++
		if r.Status == "expired" && r.PushError != pushStaleExpiredError {
			t.Errorf("③ 老化行 push_error 应为 outbound_stale_expired，got %q", r.PushError)
		}
	}
	if statuses["pending"] != 5 {
		t.Errorf("pending 应 5（两条回收、一条原待发、两条受保护），got %d", statuses["pending"])
	}
	for _, r := range rows {
		if r.Extra != nil {
			if _, isDup := r.Extra["duplicate_of"]; isDup && r.Status != "pending" {
				t.Errorf("duplicate 占位行被回收翻态（谓词失效）: id=%d status=%s", r.ID, r.Status)
			}
			if r.Extra["delivery_kind"] == "audit" && r.Status != "pending" {
				t.Errorf("audit 行被回收翻态（谓词失效）: id=%d status=%s", r.ID, r.Status)
			}
		}
	}
	if statuses["failed"] != 2 {
		t.Errorf("② failed 应 2，got %d", statuses["failed"])
	}
	if statuses["expired"] != 2 {
		t.Errorf("③ expired 应 2，got %d", statuses["expired"])
	}
	if statuses["send_failed"] != 1 {
		t.Errorf("send_failed 终态不得被老化，got %d", statuses["send_failed"])
	}

	r2, e2, a2, err := repo.ReclaimOutboundSweep(ctx, 30*time.Second, 7*24*time.Hour)
	if err != nil {
		t.Fatalf("④ 幂等重入失败: %v", err)
	}
	if r2+e2+a2 != 0 {
		t.Errorf("④ 重入应零命中: reclaimed=%d exhausted=%d aged=%d", r2, e2, a2)
	}
}
