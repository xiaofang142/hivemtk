// handoff_chain_repo.go 转派链仓储（五层 L5）
package repository

import (
	"context"
	"errors"
	_db "hivemtk-user/internal/pkg/db"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrHandoffTenantContextMissing on 模式下拿不到租户归属时拒绝扫/写 customer_sessions。
var ErrHandoffTenantContextMissing = errors.New("handoff: 表 customer_sessions 需要租户上下文但 ctx 未绑定")

// ErrHandoffDecisionExists 同一 (tenant, decision_id) 已存在：规则已应用过。
// 转派链 cron 每轮都会重新匹配未解决会话，重复写决策记录不是故障，是必然重放。
var ErrHandoffDecisionExists = errors.New("handoff: 转派决策记录已存在")

// HandoffChainRepository 转派链规则与决策记录查询收口
//
// handoff_rules KV 读写走 SystemConfigKVRepository（D12 守卫：遗留 KV 直查已收敛）
type HandoffChainRepository struct {
	db    *gorm.DB
	kv    SystemConfigKVRepository
	kvSet bool
}

// NewHandoffChainRepository 构造
// NewHandoffChainRepository 构造（无参，内部取全局 DB；对齐 customer_session.go 先例）
func NewHandoffChainRepository() *HandoffChainRepository {
	return NewHandoffChainRepositoryWithDB(_db.GetDB())
}

// NewHandoffChainRepositoryWithDB 显式注入 DB（测试/装配用）
func NewHandoffChainRepositoryWithDB(db *gorm.DB) *HandoffChainRepository {
	return &HandoffChainRepository{db: db}
}

// getKV 惰性构造 KV 仓储（复用注入的 db，全局构造则走默认句柄）
func (r *HandoffChainRepository) getKV() SystemConfigKVRepository {
	if r.kvSet {
		return r.kv
	}
	if r.db != nil {
		r.kv = &systemConfigKVRepo{db: r.db}
	} else {
		r.kv = NewSystemConfigKVRepository()
	}
	r.kvSet = true
	return r.kv
}

// GetHandoffRules 读取 handoff_rules KV 值（未配置返回空串）
func (r *HandoffChainRepository) GetHandoffRules(ctx context.Context) (string, error) {
	return r.getKV().Get(ctx, "handoff_rules")
}

// sessionsFor 构造带显式租户条件的 customer_sessions 语句。
//
// 隔离 callback 只给"认得出目标表"的语句注入 tenant_id，而 Table("customer_sessions")
// 这种 schema-less 形态在 callback 眼里既不会被拒、也不会被过滤。cron 经 Fanout 逐租户
// 执行时，这就是"每个租户扫到同一批会话、并把别的租户的会话升级掉"（线上
// 日志验证：一轮 tick 打印两行完全相同的 sessions=1）。
//
// 口径对齐 kvTenantIDFor 与 config_param_tenant.go 的显式条件写法：有绑定按绑定过滤；
// 系统作用域放行（跨租户运维的唯一入口）；off 模式不过滤（与 callback 在 off 模式直通
// 一致，直连仓储的既有调用方与测试行为不变）；on 模式无绑定拒绝，绝不静默扫全表。
func (r *HandoffChainRepository) sessionsFor(ctx context.Context) (*gorm.DB, error) {
	tx := r.db.WithContext(ctx).Table("customer_sessions")
	if tenant.IsSystemScope(ctx) {
		return tx, nil
	}
	if id, ok := tenant.FromContext(ctx); ok {
		return tx.Where("tenant_id = ?", id), nil
	}
	if !tenant.IsMultiTenant() {
		return tx, nil
	}
	return nil, ErrHandoffTenantContextMissing
}

// SaveHandoffRules 写入 handoff_rules KV 值
func (r *HandoffChainRepository) SaveHandoffRules(ctx context.Context, value string) (string, error) {
	return r.getKV().Upsert(ctx, "handoff_rules", value)
}

// HandoffSessionSnapshot 规则评估所需会话快照
//
// 两处口径以"规则能不能真触发"为准：
//   - 身份用业务会话号 session_id（不是自增主键 id）：handoff_decisions.session_id 的
//     另一位生产者（置信度决策 service）写的就是业务号，按主键登记会让同一张表里两种
//     口径并存，按会话查决策记录的那条路永远读不到 cron 这批。
//   - "是否已解决"读 resolved_at（解决时由 customer_session.go 写入），不是 updated_at：
//     updated_at 由 autoUpdateTime 维护、任何一行都非空，而两条默认规则都要求"解决时刻为空"
//     才触发 ⇒ 映射到 updated_at 等于把整条升级链钉死（线上实测 triggered 恒为 0）。
type HandoffSessionSnapshot struct {
	SessionID       string     `gorm:"column:session_id"`
	Status          string     `gorm:"column:status"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
	ResolvedAt      *time.Time `gorm:"column:resolved_at"`
	CsatScore       *int       `gorm:"column:rating"`
	AssignedAgentID *uint      `gorm:"column:agent_id"`
}

// GetHandoffSessionSnapshot 读取单会话规则评估快照
func (r *HandoffChainRepository) GetHandoffSessionSnapshot(ctx context.Context, sessionID string) (*HandoffSessionSnapshot, error) {
	if r.db == nil {
		return nil, errors.New("handoff chain repository not initialized")
	}
	tx, err := r.sessionsFor(ctx)
	if err != nil {
		return nil, err
	}
	var sess HandoffSessionSnapshot
	err = tx.
		Select("session_id, status, created_at, resolved_at, rating, agent_id").
		Where("session_id = ?", sessionID).
		Scan(&sess).Error
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

// ListUnresolvedSessionIDs 按创建时间升序取本租户未解决会话的业务号（cron 扫描源）
func (r *HandoffChainRepository) ListUnresolvedSessionIDs(ctx context.Context, limit int) ([]string, error) {
	if r.db == nil {
		return nil, nil
	}
	tx, err := r.sessionsFor(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	err = tx.
		Select("session_id").
		Where("status NOT IN ?", []string{"resolved", "closed"}).
		Order("created_at ASC").
		Limit(limit).
		Scan(&ids).Error
	return ids, err
}

// CreateHandoffDecisionRecord 写转派决策记录
func (r *HandoffChainRepository) CreateHandoffDecisionRecord(ctx context.Context, record *model.HandoffDecisionRecord) error {
	if r.db == nil {
		return nil
	}
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(record)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrHandoffDecisionExists
	}
	return nil
}

// EscalateSession 会话升级：本租户内 status → waiting（待人接入）。
//
// 目标状态必须落在 model.SessionStatus 枚举内。旧实现写 "escalated" 这个枚举外值：
// 队列/活跃/自动关闭/待处理池全部按枚举过滤，升级后的会话反而从人工队列里消失，
// 还会永远留在 ListUnresolvedSessionIDs 的扫描窗内（F-S017-01）。
// waiting 是既有的"已转人工、尚未被接起"状态（chat_visitor / session_chain 同口径），
// 进待处理池（service GetPendingSessions 与 CountPendingUnassigned 都含 waiting）。
//
// 写入口径照 human_task.ApplyAction：带终态谓词 + RowsAffected 校验。
//   - 快照评估与升级之间会话可能已 resolved/closed：不允许把终态改回活跃，
//     否则 resolved_at 还留着而 status 又变活跃，成为自相矛盾的脏行。
//   - 缺失/跨租户/已终态一律 ErrRecordNotFound，不再静默成功（0 行 ≠ 升级成功）。
//   - 重放幂等：pending → waiting 成功；再次升级 waiting 仍是 1 行（PostgreSQL 按命中行
//     计数），配合 F-S017-04 的"先副作用后决策记录"顺序，失败重试不会重复登记。
func (r *HandoffChainRepository) EscalateSession(ctx context.Context, sessionID string) error {
	if r.db == nil {
		return nil
	}
	tx, err := r.sessionsFor(ctx)
	if err != nil {
		return err
	}
	res := tx.
		Where("session_id = ? AND status NOT IN ?", sessionID, []model.SessionStatus{
			model.SessionStatusResolved,
			model.SessionStatusClosed,
		}).
		Updates(map[string]any{
			"status":     model.SessionStatusWaiting,
			"updated_at": time.Now(),
		})
	return _db.EnsureAffected(res)
}
