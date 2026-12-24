package bridge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

// ErrAccountOwnedByOther 归属冲突：该渠道账号已归属于其他用户，
var ErrAccountOwnedByOther = errors.New("bridge account owned by another user")

// bridgeAccountListLimit 管理面单租户可见账号数的读取上限。
//
// 网页扩展每个浏览器实例注册一条，长期运行会累积历史账号（换了浏览器/重装扩展
// 都会留下一条）；没有上限时一次 GET 就是一次无界全表读，而管理面只需要
// 最近活跃的那一批。截断对调用方是安全的：在线位与可用性判断都不依赖"看见全部"。
const bridgeAccountListLimit = 500

// BridgeAccountRepository 桥接账号持久化（实现 BridgeAccountRepo 接口）。
//
// 放在 bridge 包内以避免 import cycle（repository 已间接依赖 bridge）。
// 注册即落库：维护 bridge_accounts，并联动 channel_agent_bindings 以保证 AI 路由。
type BridgeAccountRepository struct {
	db *gorm.DB
}

func NewBridgeAccountRepository(db *gorm.DB) *BridgeAccountRepository {
	return &BridgeAccountRepository{db: db}
}

// Upsert 注册/上线：写入 bridge_accounts（owner + 在线状态），并绑定智能体。
//
// 安全约束（防水平越权）：
//   - 记录已存在且归属(user_id)与当前请求不同 → 不覆盖归属/昵称/智能体，仅刷新在线状态，
//   - 并发首建存在竞争：Create 命中唯一冲突时重试一次（此时记录已存在，走"已存在"分支校验归属）。
func (r *BridgeAccountRepository) Upsert(ctx context.Context, u BridgeAccountUpsert) error {
	// 两次 First→Create 都撞唯一键时，第二次循环退出前什么都没写：
	// 若落到函数末尾 return nil，调用方（ingest 异步注册）把"没写成"当成功，
	// 账号在线位与归属就此静默缺失。记下最后一次冲突，循环耗尽后如实返回。
	var lastUniqueErr error
	for attempt := 0; attempt < 2; attempt++ {
		groupCode := channelgroup.LegacyChannelGroupCode(u.Channel)
		var acc model.BridgeAccount
		err := r.db.WithContext(ctx).Where("group_code = ? AND account_id = ?", groupCode, u.AccountID).First(&acc).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			acc = model.BridgeAccount{
				GroupCode: groupCode,
				AccountID: u.AccountID,
				UserID:    u.UserID,
				Status:    u.Status,
			}
			if u.AccountName != "" {
				acc.AccountName = u.AccountName
			}
			if u.AgentID != 0 {
				acc.AgentID = u.AgentID
			}
			now := time.Now()
			acc.LastSyncAt = &now
			if cerr := r.db.WithContext(ctx).Create(&acc).Error; cerr != nil {
				if isUniqueViolation(cerr) {
					lastUniqueErr = cerr
					continue
				}
				return cerr
			}
			if u.AgentID != 0 {
				return r.upsertBinding(ctx, groupCode, u.AccountID, u.AgentID)
			}
			return nil
		} else if err != nil {
			return err
		}

		if acc.UserID != u.UserID {
			now := time.Now()
			if uerr := r.db.WithContext(ctx).Model(&model.BridgeAccount{}).
				Where("group_code = ? AND account_id = ?", groupCode, u.AccountID).
				Updates(map[string]any{"status": u.Status, "last_sync_at": now}).Error; uerr != nil {
				// 归属冲突与刷新失败是两件事：只报后者会让调用方以为"仅归属未改"，
				// 线上却连在线位都没刷新；包在一起交给 handler 一并留痕。
				return fmt.Errorf("%w（刷新在线状态失败：%v）", ErrAccountOwnedByOther, uerr)
			}
			return ErrAccountOwnedByOther
		}

		// 更新走列白名单 map，不用 Save：Save 在 0 行命中时会退化成按裸主键
		// ON CONFLICT 的 Create（GORM 的既有行为），于是"行在读与写之间被删掉"
		// 会变成一次带旧 id 的重新插入，而那次插入不带任何归属校验。
		// 写集合只有在线位/昵称/智能体/updated_at：归属（user_id）与身份列不在这条路径上。
		now := time.Now()
		updates := map[string]any{
			"status":       u.Status,
			"last_sync_at": now,
			"updated_at":   now,
		}
		if u.AccountName != "" {
			updates["account_name"] = u.AccountName
		}
		if u.AgentID != 0 {
			updates["agent_id"] = u.AgentID
		}
		res := r.db.WithContext(ctx).Model(&model.BridgeAccount{}).
			Where("id = ?", acc.ID).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			// 锁定的那一行不在了（被删或被租户闸挡掉）：宁可报"不存在"让调用方重试，
			// 也不留下一句"注册成功"而账号行根本不存在。
			return gorm.ErrRecordNotFound
		}
		if u.AgentID != 0 {
			return r.upsertBinding(ctx, groupCode, u.AccountID, u.AgentID)
		}
		return nil
	}
	if lastUniqueErr != nil {
		return fmt.Errorf("bridge account upsert 重试后仍撞唯一键（channel=%s account_id=%s）: %w",
			u.Channel, u.AccountID, lastUniqueErr)
	}
	return nil
}

// isUniqueViolation 判定"撞的是 bridge_accounts 的 (tenant_id, channel, account_id)
// 唯一索引"。
//
// 只认 "duplicate key value" 依赖 PG 的消息本地化（l10n 环境下文案会变），于是在非英文
// 实例上并发首建的第一次冲突不会被识别成"已存在"，那一轮注册直接失败。SQLSTATE 与索引名
// 两个条件都命中才认，与 bill/quote 侧同一形状：别的唯一冲突（主键等）不该被读成
// "这条账号已经注册过"。
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "23505") && strings.Contains(msg, "uk_bridge_ch_acc")
}

func (r *BridgeAccountRepository) upsertBinding(ctx context.Context, channel, accountID string, agentID uint) error {
	groupCode := channelgroup.LegacyChannelGroupCode(channel)
	r.db.Model(&model.ChannelAgentBinding{}).WithContext(ctx).
		Where("group_code = ? AND account_id = ? AND agent_id <> ?", groupCode, accountID, agentID).
		Update("is_primary", false)

	var b model.ChannelAgentBinding
	err := r.db.WithContext(ctx).
		Where("group_code = ? AND account_id = ? AND agent_id = ?", groupCode, accountID, agentID).
		First(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		primary, enabled := true, true
		b = model.ChannelAgentBinding{
			GroupCode: groupCode, AccountID: accountID, AgentID: agentID,
			IsPrimary: &primary, Enabled: &enabled,
		}
		return r.db.WithContext(ctx).Create(&b).Error
	}
	if err != nil {
		return err
	}
	// 不用 Save：0 行命中会退化成按裸主键 ON CONFLICT，跨租户能把整行搬走。
	res := r.db.WithContext(ctx).Model(&model.ChannelAgentBinding{}).
		Where("id = ?", b.ID).
		Updates(map[string]any{"is_primary": true, "enabled": true})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// SetOffline 连接断开：置离线 + 记录最后同步时间。
// 防止 readPump defer 触发时 WS ctx 被取消导致 DB 写入失败。
func (r *BridgeAccountRepository) SetOffline(ctx context.Context, channel, accountID string) error {
	now := time.Now()
	dbCtx := context.Background()
	if ctx != nil {
		dbCtx = context.WithoutCancel(ctx)
	}
	return r.db.WithContext(dbCtx).Model(&model.BridgeAccount{}).
		Where("group_code = ? AND account_id = ?", channelgroup.LegacyChannelGroupCode(channel), accountID).
		Updates(map[string]any{"status": "offline", "last_sync_at": now}).Error
}

func (r *BridgeAccountRepository) MarkVerifiedAccountOnline(ctx context.Context, channel, accountID string) error {
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || channel == "" || accountID == "" {
		return ErrBridgeTenantUnresolved
	}
	now := time.Now()
	groupCode := channelgroup.LegacyChannelGroupCode(channel)
	account := model.BridgeAccount{
		TenantID: tenantID, GroupCode: groupCode, AccountID: accountID, Status: "online", LastSyncAt: &now,
	}
	return r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "group_code"}, {Name: "account_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"status":       "online",
			"last_sync_at": gorm.Expr("GREATEST(bridge_accounts.last_sync_at, EXCLUDED.last_sync_at)"),
			"updated_at":   gorm.Expr("GREATEST(bridge_accounts.updated_at, EXCLUDED.updated_at)"),
		}),
	}).Create(&account).Error
}

func (r *BridgeAccountRepository) TouchLastSync(ctx context.Context, channel, accountID string) error {
	now := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	result := r.db.WithContext(ctx).Model(&model.BridgeAccount{}).
		Where("group_code = ? AND account_id = ?", channelgroup.LegacyChannelGroupCode(channel), accountID).
		Updates(map[string]any{"last_sync_at": now, "status": "online"})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// OnlineGraceWindow status 为 online 时，last_sync_at 距今多久内仍算在线。
// 值取自 service 包同名常量，保证渠道总览、主动触达与桥接健康检查使用同一口径。
const OnlineGraceWindow = service.BridgeOnlineGraceDefault

func runtimeOnlineGraceWindow(ctx context.Context) time.Duration {
	return service.BridgeOnlineGraceWindow(ctx)
}

func isOnlineByLastSync(ctx context.Context, lastSyncAt *time.Time, status string, now time.Time) bool {
	if status == "offline" {
		return false
	}
	if lastSyncAt == nil {
		return false
	}
	return now.Sub(*lastSyncAt) < runtimeOnlineGraceWindow(ctx)
}

// IsAccountRowOnline 判定一条已经读出来的桥接账号行此刻是否收得到下行。
//
// 导出只为一件事：让包外的读侧（触达工具的账号健康查询）与包内的三个读侧走同一份判据。
// 各写一份秒数就会量出两个不同的"在线数"，而运维拿哪一份都对不上另两份。
func IsAccountRowOnline(ctx context.Context, lastSyncAt *time.Time, status string) bool {
	return isOnlineByLastSync(ctx, lastSyncAt, status, time.Now())
}

// ListForUser 列出当前租户内、当前用户可见的桥接账号。
//
// 生产登记入口（HTTP ingest）不携带用户身份，账号以 user_id=0 落库；那是
// 租户资产而不是"无主所以谁都看不见"的孤儿行。只按 user_id=? 过滤会让管理面
// 在单机与 SaaS 两种形态下恒为空。user_id 非零表示显式认领，仍只对本人可见；
// 租户边界由隔离 callback 收窄，本过滤不承担跨租户遮挡。
func (r *BridgeAccountRepository) ListForUser(ctx context.Context, userID uint) ([]BridgeAccountView, error) {
	var accs []model.BridgeAccount
	if err := r.db.WithContext(ctx).
		Where("user_id = 0 OR user_id = ?", userID).
		Order("id desc").Limit(bridgeAccountListLimit).Find(&accs).Error; err != nil {
		return nil, err
	}
	now := time.Now()
	views := make([]BridgeAccountView, 0, len(accs))
	for _, a := range accs {
		views = append(views, BridgeAccountView{
			ID:          a.ID,
			UserID:      a.UserID,
			Channel:     a.GroupCode,
			AccountID:   a.AccountID,
			AccountName: a.AccountName,
			AgentID:     a.AgentID,
			Status:      a.Status,
			LastSyncAt:  a.LastSyncAt,
			Online:      isOnlineByLastSync(ctx, a.LastSyncAt, a.Status, now),
		})
	}
	return views, nil
}

// IsOnline 按 (channel, account_id) 查 DB 判断账号是否在线（供 controller 层使用）。
//
// 性能：单行 SELECT 走 (channel, account_id) 唯一索引，<1ms；为避免 ListByUser 后再单查的二次
// round trip，ListByUser 内部仍走 isOnlineByLastSync 直接判定。
func (r *BridgeAccountRepository) IsOnline(ctx context.Context, channel, accountID string) (bool, error) {
	var acc model.BridgeAccount
	if err := r.db.WithContext(ctx).Where("group_code = ? AND account_id = ?", channelgroup.LegacyChannelGroupCode(channel), accountID).First(&acc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	return isOnlineByLastSync(ctx, acc.LastSyncAt, acc.Status, time.Now()), nil
}

// GetByChannelAccount 按渠道+账号查询（供归属校验使用）。
//
// 查无此行返回 (nil, nil)：对当前上下文而言"不存在"与"归属他人"同属不可见，
// 归属校验据此回 403。把 gorm.ErrRecordNotFound 抛给 router 的校验闭包会把
// 一次越权尝试（或跨租户访问）变成 500，运维看到的是服务故障而非拒绝。
func (r *BridgeAccountRepository) GetByChannelAccount(ctx context.Context, channel, accountID string) (*model.BridgeAccount, error) {
	var acc model.BridgeAccount
	err := r.db.WithContext(ctx).Where("group_code = ? AND account_id = ?", channelgroup.LegacyChannelGroupCode(channel), accountID).First(&acc).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &acc, nil
}

var _ BridgeAccountRepo = (*BridgeAccountRepository)(nil)
