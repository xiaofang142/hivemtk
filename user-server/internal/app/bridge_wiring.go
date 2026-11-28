package app

import (
	"context"
	"time"

	"hivemtk-user/internal/bridge"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

// WireBridgeGlobals 桥接全局注册装配（MD-04 S3 自 router.Setup 迁入）。
// 两段闭包体自 router.go 逐字节随迁：
//   - R-B1：msg_id=service.ContentHashMsgID 与落库行同源，扩展端复合去重键
//     msg_id|conversation_id 依赖它；用 PublishCtx 而非 Publish——认领那一步要
//     UPDATE message_hub（租户表），on 模式下 ctx 不带租户会被隔离守卫 fail-closed 拒绝。
//   - 归属判据：user_id=0 是租户资产（HTTP 登记入口只认实例级桥接凭证，没有用户身份），
//     对租户内用户可见；非零是显式认领，只对本人放行。
//
// ingressSvc 由 router.Setup 的唯一生产构造点显式传入：本函数不构造
// InboxIngressService，也不依赖 Router 初始化副作用。
// NewOutboxAckDispositionApplier 装配「真实 outbox ACK → 逐入站消息处置」推进器。
// 出站行反查仓储属于桥接装配层（router 不直接构造 MessageHub 仓储，见
// router/message_routes_assembly_test.go 的源形状守卫）；dispositions 由调用方
// 传入，与 AI 投递出口共用同一租户隔离口径的处置存储。
func NewOutboxAckDispositionApplier(gormDB *gorm.DB, dispositions service.ConversationDispositionStore) service.OutboxAckDisposition {
	return service.NewOutboxAckDispositionApplier(
		repository.NewMessageHubRepositoryWithDB(gormDB), dispositions,
	)
}

// NewUnifiedMessageReader 装配线索判定链用的统一消息读取器（message_hub + session_messages）。
//
// 2026-11-28 审计：router.Setup 里直接 new 了 MessageHub 仓储，router 的源形状守卫
// （message_routes_assembly_test.go）要求这类桥接仓储构造全部收口在 app 包。
// 这里只做构造，不引入任何路由/状态；与 WireBridgeGlobals 同属桥接装配面。
func NewUnifiedMessageReader(gormDB *gorm.DB) *service.UnifiedMessageReader {
	return service.NewUnifiedMessageReader(
		repository.NewMessageHubRepositoryWithDB(gormDB),
		repository.NewSessionMessageRepositoryWithDB(gormDB),
	)
}

func WireBridgeGlobals(gormDB *gorm.DB, ingressSvc *service.InboxIngressService) *bridge.BridgeIngestHandler {
	SetBridgeIngressSvc(ingressSvc)
	bridgeHandler := bridge.NewBridgeIngestHandler(ingressSvc)

	messageHubRepo := repository.NewMessageHubRepositoryWithDB(gormDB)
	bridgeHandler.SetOutboxQuerier(messageHubRepo)

	service.SetGlobalSSEPublisher(func(ctx context.Context, channel, accountID string, hubID uint64, convID, msgType, receiverID, content, mediaURL string, isAIReply bool, createdAt time.Time) {
		// 独立信号不计入旧SSE订阅，不读取载荷、不认领或更新投递预算。
		service.GlobalBridgeOutboxWake.Publish(ctx, channel, accountID)
		// R-B1：总线 Data 与 DB 补拉路径逐键一致（msg_id 必带——扩展端复合去重键
		// msg_id|conversation_id 依赖它；曾缺 msg_id 致同会话第二条起静默丢消息）。
		// msg_id 与落库行同源：service.ContentHashMsgID ≡ DeliverBridgeOutbound 赋值处。
		// 用 PublishCtx 而非 Publish：认领那一步要 UPDATE message_hub（租户表），
		// on 模式下 ctx 不带租户会被隔离守卫 fail-closed 拒绝
		// （"[SSE] 出站认领报错，放弃本次推送"）。ctx 由 service 侧派生，
		// 已带租户归属。
		bridge.GlobalSSEBus.PublishCtx(ctx, bridge.BuildOutboundSSEEvent(bridge.OutboundEventData{
			HubID:          hubID,
			MsgID:          service.ContentHashMsgID(channel, convID, content),
			Platform:       channel,
			AccountID:      accountID,
			ConversationID: convID,
			Content:        content,
			MsgType:        msgType,
			MediaURL:       mediaURL,
			ReceiverID:     receiverID,
			IsAIReply:      isAIReply,
			CreatedAt:      createdAt,
		}))
	})

	bridgeRepo := bridge.NewBridgeAccountRepository(gormDB)
	bridge.RegisterBridgeAccountRepo(bridgeRepo)
	// 归属判据：user_id=0 是租户资产（HTTP 登记入口只认实例级桥接凭证，没有用户身份），
	// 对租户内用户可见；非零是显式认领，只对本人放行。查无此行（含被隔离 callback
	// 挡掉的跨租户行）⇒ 不归当前用户，不能当成"尚未注册所以放行"。
	bridge.RegisterOwnershipChecker(func(ctx context.Context, userID uint, channel, accountID string) (bool, uint, error) {
		acc, err := bridgeRepo.GetByChannelAccount(ctx, channel, accountID)
		if err != nil {
			return false, 0, err
		}
		if acc == nil {
			return false, 0, nil
		}
		return acc.UserID == 0 || acc.UserID == userID, acc.TenantID, nil
	})

	return bridgeHandler
}
