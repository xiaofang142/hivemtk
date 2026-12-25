package app

// recall_tenant_scope_test.go F-S040-01 回归：reach.recall 必须按租户定位
// message_hub 行与平台账号行。
//
// 修复前的形状：Recall 只按 msg_id 查 message_hub（无 tenant 谓词），租户 A 的
// 调用传入租户 B 的消息键就能命中 B 的行，随后 recallTelegram/Feishu/WeCom 又只按
// hub.AccountID 取账号 ⇒ 拿 B 的令牌去撤 B 的消息。本文件钉住两条：
//  1. 跨租户消息键一律 ErrHubKeyNotFound（不泄漏"这行存在"）；
//  2. 账号行读取带 tenant 谓词（hub 的租户与账号的租户必须一致）。
//
// 账号用例刻意不给目标账号行：修复后查询在账号读取处就按"查无此行"收口，
// 不会出网；修复前会拿受害租户的令牌去调平台 API。

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func TestRecall_TenantScopedHubLookup(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	foreign := &model.MessageHub{
		TenantID:       2,
		GroupCode:      "telegram",
		MsgID:          "tg-out-900-777",
		AccountID:      "900",
		Direction:      "outbound",
		MsgType:        "text",
		ConversationID: "conv-tenant-2",
		SentAt:         time.Now(),
	}
	if err := db.Create(foreign).Error; err != nil {
		t.Fatalf("创建租户 2 的 hub 行失败: %v", err)
	}

	a := &IntegrationReachAdapter{db: db}

	t.Run("别的租户的消息键按查无此行拒绝", func(t *testing.T) {
		ctx := tenant.WithTenantID(context.Background(), 1)
		err := a.Recall(ctx, "telegram", foreign.MsgID)
		if !errors.Is(err, ErrHubKeyNotFound) {
			t.Fatalf("跨租户 msg_id 必须返回 ErrHubKeyNotFound，got %v", err)
		}
	})

	t.Run("本租户的消息键仍能定位到行", func(t *testing.T) {
		ctx := tenant.WithTenantID(context.Background(), 2)
		err := a.Recall(ctx, "telegram", foreign.MsgID)
		if errors.Is(err, ErrHubKeyNotFound) {
			t.Fatalf("本租户 msg_id 不应按查无此行拒绝，got %v", err)
		}
	})
}

func TestRecallAccountLookupIsTenantScoped(t *testing.T) {
	db := testutil.NewTestDB(t, &model.AdapterAccount{}, &model.AdapterAccount{}, &model.AdapterAccount{})

	// 三个账号都归租户 1；下面的 hub 行属于租户 2，账号读取必须查不到。
	tgAcc := &model.AdapterAccount{TenantID: 1, AccountName: "victim-tg", BotToken: "victim-tg-token"}
	fsAcc := &model.AdapterAccount{TenantID: 1, AccountName: "victim-fs", AppID: "victim-app", AppSecret: "victim-secret"}
	wcAcc := &model.AdapterAccount{TenantID: 1, CorpID: "victim-corp", CorpSecret: "victim-corp-secret"}
	for _, row := range []any{tgAcc, fsAcc, wcAcc} {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("创建租户 1 的账号行失败: %v", err)
		}
	}

	ctx := tenant.WithTenantID(context.Background(), 2)
	a := &IntegrationReachAdapter{
		db:     db,
		tg:     &service.TelegramIntegrationService{},
		feishu: &service.FeishuIntegrationService{},
		wecom:  &service.WeComIntegrationService{},
	}

	hub := func(platform string, accountID uint) *model.MessageHub {
		return &model.MessageHub{
			TenantID:       2,
			GroupCode:      platform,
			MsgID:          platform + "-out-1-1",
			PlatformMsgID:  "1",
			AccountID:      strconv.FormatUint(uint64(accountID), 10),
			Direction:      "outbound",
			MsgType:        "text",
			ConversationID: "conv-tenant-2",
			SentAt:         time.Now(),
		}
	}

	cases := []struct {
		name string
		hub  *model.MessageHub
		call func(context.Context, *model.MessageHub) error
	}{
		{"telegram", hub("telegram", tgAcc.ID), a.recallTelegram},
		{"feishu", hub("feishu", fsAcc.ID), a.recallFeishu},
		{"wecom", hub("wecom", wcAcc.ID), a.recallWeCom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call(ctx, tc.hub)
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("跨租户账号必须按查无此行拒绝，got %v", err)
			}
		})
	}
}

func TestRecallHub_RejectsForeignTenantRow(t *testing.T) {
	a := &IntegrationReachAdapter{}
	hub := &model.MessageHub{
		TenantID:       2,
		GroupCode:      "telegram",
		MsgID:          "tg-out-1-1",
		PlatformMsgID:  "1",
		AccountID:      "1",
		Direction:      "outbound",
		MsgType:        "text",
		ConversationID: "conv-tenant-2",
		SentAt:         time.Now(),
	}
	ctx := tenant.WithTenantID(context.Background(), 1)

	err := a.RecallHub(ctx, hub)
	if !errors.Is(err, ErrHubKeyNotFound) {
		t.Fatalf("跨租户 hub 行必须返回 ErrHubKeyNotFound，got %v", err)
	}
	var rf *service.RecallFailure
	if !errors.As(err, &rf) || rf.Kind != service.RecallKindChannelError {
		t.Fatalf("应为 channel_error 分类，got %#v", err)
	}
}
