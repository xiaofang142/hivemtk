package bridge

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/pkg/utils/logger"
)

const bridgeAccountStateWriteTimeout = 2 * time.Second

func touchBridgeAccountOnline(ctx context.Context, channel, accountID string) error {
	if GlobalBridgeAccountRepo == nil || channel == "" || accountID == "" {
		return errors.New("bridge account storage or identity unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bridgeAccountStateWriteTimeout)
	defer cancel()
	err := GlobalBridgeAccountRepo.TouchLastSync(wctx, channel, accountID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = GlobalBridgeAccountRepo.Upsert(wctx, BridgeAccountUpsert{Channel: channel, AccountID: accountID, Status: "online"})
	}
	if err != nil {
		logger.Ctx(wctx).Warn().Err(err).
			Str("channel", channel).Str("account_id", accountID).
			Msg("[Bridge] 在线位刷新失败（status/last_sync_at 未落库）")
	}
	return err
}

// OutboundPushClaimer 是 service 侧出站认领能力的接口锚点。
//
// 出站统一走 GET /api/channelbus/outbox + ack，认领由 service.OutboundDeliveryService
// 在查询/ack 路径内完成。
type OutboundPushClaimer interface {
	ClaimOutboundForPush(ctx context.Context, id uint64, channel, accountID, msgType string, claimTimeout time.Duration) (bool, error)
}

// BridgeChannelOnline 这条渠道账号此刻收不收得到消息——回扫补投门的唯一真值。
//
// 只认 bridge_accounts 的在线位（status + last_sync_at 宽限窗），由扩展轮询刷新。
// 真值读不到（仓储未装配 / 查询失败）时放行，避免退化成“谁都不投”。
func BridgeChannelOnline(ctx context.Context, channel, accountID string) bool {
	ch := NormalizeBridgeChannel(channel)
	if ch == "" || accountID == "" {
		return false
	}
	if GlobalBridgeAccountRepo == nil {
		return true
	}
	online, err := GlobalBridgeAccountRepo.IsOnline(ctx, ch, accountID)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).
			Str("channel", ch).Str("account_id", accountID).
			Msg("[BridgeReplay] 在线位读取失败，本轮按可达放行（读不到真值不能当成所有人离线）")
		return true
	}
	return online
}
