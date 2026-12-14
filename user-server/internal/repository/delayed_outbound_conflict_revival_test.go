package repository

import (
	"context"
	"maps"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestCreateMessageHubIdempotent_ConflictRevival(t *testing.T) {
	for _, testCase := range []struct {
		name, status         string
		deleted, wantRevival bool
		incomingExtra        model.JSONMap
	}{
		{name: "未认领失败", status: "failed", wantRevival: true},
		{name: "未认领软删", status: "pending", deleted: true, wantRevival: true},
		{name: "已送达", status: "delivered"},
		{name: "入参带静默持有", status: "failed", incomingExtra: model.JSONMap{"quiet_hours_hold": true}},
		{name: "入参结果未知", status: "failed", incomingExtra: model.JSONMap{"delivery_state": "unknown"}},
		{name: "入参切换投递意图", status: "pending", deleted: true, incomingExtra: model.JSONMap{"correlation_id": "different-intent"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			database := newDeliveryBarrierTestDB(t)
			ctx := tenant.WithTenantID(context.Background(), 18)
			seed := seedDeliveryBarrierPair(t, ctx, database, 18, "douyin", "acc", "conv:rev", "revival", time.Minute, nil, testCase.status, "", "")
			if err := database.Model(&seed).Updates(map[string]any{"content": "original", "push_error": "platform_limit"}).Error; err != nil {
				t.Fatal(err)
			}
			if testCase.deleted {
				if err := database.Delete(&seed).Error; err != nil {
					t.Fatal(err)
				}
			}
			incoming := seed
			incoming.ID, incoming.DeletedAt.Valid, incoming.Status = 0, false, "pending"
			incoming.PushError, incoming.Content = "", "replacement"
			incoming.Extra = maps.Clone(seed.Extra)
			maps.Copy(incoming.Extra, testCase.incomingExtra)
			result, err := NewDelayedOutboundRepositoryWithDB(database).CreateMessageHubIdempotent(ctx, &incoming)
			if err != nil {
				t.Fatal(err)
			}
			var stored model.MessageHub
			if err := database.Unscoped().First(&stored, seed.ID).Error; err != nil {
				t.Fatal(err)
			}
			if testCase.wantRevival {
				if result.ID != seed.ID || stored.DeletedAt.Valid || stored.Status != "pending" || stored.Content != incoming.Content || stored.PushAttempts != 0 || stored.PushError != "" {
					t.Fatalf("未尝试回复未正确恢复：id=%d status=%s deleted=%v attempts=%d error=%q", result.ID, stored.Status, stored.DeletedAt.Valid, stored.PushAttempts, stored.PushError)
				}
			} else if result.ID != 0 || stored.Status != testCase.status || stored.DeletedAt.Valid != testCase.deleted || stored.Content != "original" || stored.PushError != "platform_limit" {
				t.Fatalf("冲突改写了隔离或终态记录：id=%d status=%s deleted=%v", result.ID, stored.Status, stored.DeletedAt.Valid)
			}
		})
	}
}
