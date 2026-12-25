package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// clampTGSweepLimit 夹取清扫/补偿循环的单轮上限。
//
// 下限：GORM 的 `Limit(0)` 等于**不加 limit**，一次误传 0 就把整张
// telegram_group_members 读进内存；上限：这些循环每轮都要对每个成员发起
// Telegram API 往返，抓太多会让单轮远超轮询周期。
func clampTGSweepLimit(limit int) int {
	if limit < 1 {
		return 100
	}
	if limit > 500 {
		return 500
	}
	return limit
}

// GroupGatePolicyRepository TG 群组管控网关仓库
type GroupGatePolicyRepository struct {
	db *gorm.DB
}

// NewGroupGatePolicyRepository 用全局连接构造（无参服务构造器走这一扇门）。
func NewGroupGatePolicyRepository() *GroupGatePolicyRepository {
	return &GroupGatePolicyRepository{db: _db.GetDB()}
}

func NewGroupGatePolicyRepositoryWithDB(db *gorm.DB) *GroupGatePolicyRepository {
	return &GroupGatePolicyRepository{db: db}
}

// Bound 报告是否已绑定连接。
//
// 无参构造时全局 DB 可能尚未初始化（单测/嵌入式），此时 service 层要保持
// "仓储未装配"的旧语义（各 nil 守卫原样生效），而判据在这里给出——service 不自己去读全局句柄。
func (r *GroupGatePolicyRepository) Bound() bool { return r != nil && r.db != nil }

func (r *GroupGatePolicyRepository) SetDB(ctx context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

func (r *GroupGatePolicyRepository) Create(ctx context.Context, gate *model.GroupGatePolicy) error {
	return r.db.WithContext(ctx).Create(gate).Error
}

// Update 整行回写一条群管控配置。
//
// 走 db.SaveWholeRow：裸 Save 命中 0 行会回退成 INSERT，把已删除的网关配置
// 按原 id 复活。这张表的行决定「这个群要不要禁言/要不要验证」，
// 凭空多出一条 enabled=true 的行意味着下一个进群的人被挡在门外。
func (r *GroupGatePolicyRepository) Update(ctx context.Context, gate *model.GroupGatePolicy) error {
	if r == nil || r.db == nil {
		return errors.New("telegram gate repository not initialized")
	}
	if gate == nil {
		return errors.New("telegram gate: nil 不是更新对象")
	}
	return _db.SaveWholeRow(r.db.WithContext(ctx), gate)
}

// Delete 删除一条群管控配置。0 行 ⇒ ErrRecordNotFound。
//
// 注意它**不会**连带删台账（telegram_group_members）：台账要留着，
// 否则「这个群历史上验证过谁」这条审计线索一起没了。
func (r *GroupGatePolicyRepository) Delete(ctx context.Context, id uint) error {
	if r == nil || r.db == nil {
		return errors.New("telegram gate repository not initialized")
	}
	return _db.EnsureAffected(r.db.WithContext(ctx).Delete(&model.GroupGatePolicy{}, id))
}

func (r *GroupGatePolicyRepository) GetByID(ctx context.Context, id uint) (*model.GroupGatePolicy, error) {
	var gate model.GroupGatePolicy
	if err := r.db.WithContext(ctx).First(&gate, id).Error; err != nil {
		return nil, err
	}
	return &gate, nil
}

func (r *GroupGatePolicyRepository) GetByChatID(ctx context.Context, accountID uint, chatID string) (*model.GroupGatePolicy, error) {
	var gate model.GroupGatePolicy
	if err := r.db.WithContext(ctx).Where("account_id = ? AND chat_id = ?", accountID, chatID).First(&gate).Error; err != nil {
		return nil, err
	}
	return &gate, nil
}

// List 列出群管控配置（可按账号过滤）。
//
// 刻意不分页：这是"每群一条"的配置表，一个部署里几十行；截断会让某些群的
// 管控配置从管理页上消失，而用户没有任何翻页入口能看到它们。
func (r *GroupGatePolicyRepository) List(ctx context.Context, accountID uint) ([]*model.GroupGatePolicy, error) {
	var gates []*model.GroupGatePolicy
	q := r.db.WithContext(ctx)
	if accountID > 0 {
		q = q.Where("account_id = ?", accountID)
	}
	if err := q.Order("id DESC").Find(&gates).Error; err != nil {
		return nil, err
	}
	return gates, nil
}

// ListEnabled 列出所有开启管控的群（不分页，理由同 List）。
func (r *GroupGatePolicyRepository) ListEnabled(ctx context.Context) ([]*model.GroupGatePolicy, error) {
	var gates []*model.GroupGatePolicy
	if err := r.db.WithContext(ctx).Where("enabled = ?", true).Find(&gates).Error; err != nil {
		return nil, err
	}
	return gates, nil
}

// GroupGateMemberRepository TG 群成员验证台账仓库
type GroupGateMemberRepository struct {
	db *gorm.DB
}

// NewGroupGateMemberRepository 用全局连接构造（无参服务构造器走这一扇门）。
func NewGroupGateMemberRepository() *GroupGateMemberRepository {
	return &GroupGateMemberRepository{db: _db.GetDB()}
}

func NewGroupGateMemberRepositoryWithDB(db *gorm.DB) *GroupGateMemberRepository {
	return &GroupGateMemberRepository{db: db}
}

func (r *GroupGateMemberRepository) SetDB(ctx context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

// Upsert 按 (account_id, chat_id, user_id) 幂等写入成员记录
//
// welcome_sent_at / welcome_resends 一并覆盖：重新入群＝一段新的成员关系，
// 上一段的提示送达状态不该继承（否则再进群的人永远收不到验证提示）。
func (r *GroupGateMemberRepository) Upsert(ctx context.Context, m *model.GroupGateMember) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "account_id"}, {Name: "chat_id"}, {Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"username", "full_name", "join_status", "join_mode", "verify_token", "expires_at", "welcome_sent_at", "welcome_resends", "updated_at"}),
	}).Create(m).Error
}

// Update 整行回写成员台账（`/start <token>` 激活路径）。
//
// 走 db.SaveWholeRow：裸 Save 命中 0 行会回退成 INSERT —— 被清扫（kicked）
// 甚至删掉的成员行按原 id 复活，authorized=true 随之回来，而群里那个人其实早被踢了。
func (r *GroupGateMemberRepository) Update(ctx context.Context, m *model.GroupGateMember) error {
	if r == nil || r.db == nil {
		return errors.New("telegram member repository not initialized")
	}
	if m == nil {
		return errors.New("telegram member: nil 不是更新对象")
	}
	return _db.SaveWholeRow(r.db.WithContext(ctx), m)
}

// MarkWelcomeSent 记录群内验证提示已送达，并清零补发计数。
//
// 只 SET 相关列且带 authorized=false 守卫：整行 Save 会把 read→write 窗口内
// 刚刚完成的私聊激活覆盖回 false，而按 key 定位不依赖主键（Upsert 路径拿不到 ID）。
func (r *GroupGateMemberRepository) MarkWelcomeSent(ctx context.Context, accountID uint, chatID, userID string, sentAt time.Time) error {
	return r.db.WithContext(ctx).Model(&model.GroupGateMember{}).
		Where("account_id = ? AND chat_id = ? AND user_id = ? AND authorized = ?", accountID, chatID, userID, false).
		Updates(map[string]any{"welcome_sent_at": sentAt, "welcome_resends": 0, "updated_at": time.Now()}).Error
}

// BumpWelcomeResend 记一次未送达的补发尝试（上限由调用方判定）。
func (r *GroupGateMemberRepository) BumpWelcomeResend(ctx context.Context, accountID uint, chatID, userID string) error {
	now := time.Now()
	return r.db.WithContext(ctx).Model(&model.GroupGateMember{}).
		Where("account_id = ? AND chat_id = ? AND user_id = ? AND authorized = ?", accountID, chatID, userID, false).
		Updates(map[string]any{"welcome_resends": gorm.Expr("welcome_resends + 1"), "updated_at": now}).Error
}

// ClaimStalledResend 原子认领一条"从未送达"的补偿任务。
//
// 同一个成员可能同时被 webhook 重试和补偿循环（甚至多个清扫器实例）盯上；
// 先查 List 再发，谁都拦不住对方——认领必须是单条 UPDATE 的原子语义，带上
// 乐观锁：只有 welcome_sent_at 仍为空、补发数未达上限、且补发数仍等于 List
// 出来时的值（expectedResends）的行才能被认领。第二个认领者必然看到计数已
// 变，RowsAffected=0 ⇒ 跳过，于是同一行一轮只会发出一条提示。
// 认领失败不代表丢任务：没被认领的行下轮清扫还会再来（at-least-once 不变，
// 重复发送被杀掉）。
//
// 认领顺手把本次尝试计入 welcome_resends：调用方在后续的发送失败支路上不
// 要再 bump，避免一次尝试被记两次。
func (r *GroupGateMemberRepository) ClaimStalledResend(ctx context.Context, memberID uint, expectedResends, maxResends int) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.GroupGateMember{}).
		Where("id = ? AND welcome_sent_at IS NULL AND welcome_resends = ? AND welcome_resends < ?", memberID, expectedResends, maxResends).
		Updates(map[string]any{"welcome_resends": gorm.Expr("welcome_resends + 1"), "updated_at": time.Now()})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// RetimeVerification 只刷新验证截止时间（未验证成员重新计时、不清退用）。
// 同样带 authorized=false 守卫：这期间已过审的人不该被重新计时，也不该被清扫踢出。
func (r *GroupGateMemberRepository) RetimeVerification(ctx context.Context, memberID uint, expiresAt time.Time) error {
	return r.db.WithContext(ctx).Model(&model.GroupGateMember{}).
		Where("id = ? AND authorized = ?", memberID, false).
		Updates(map[string]any{"expires_at": expiresAt, "updated_at": time.Now()}).Error
}

// MarkKicked 把超时未验证的成员落成 kicked。
//
// 同样只 SET 状态列并带 authorized=false 守卫：踢人前读的台账和写回之间隔着两次 TG
// 调用，这期间他刚好 /start 过审的话，整行 Save 会把 authorized 覆盖回 false——
// 人已解禁却被打回未验证，还会在下一轮被再踢一次。
func (r *GroupGateMemberRepository) MarkKicked(ctx context.Context, memberID uint) error {
	return r.db.WithContext(ctx).Model(&model.GroupGateMember{}).
		Where("id = ? AND authorized = ?", memberID, false).
		Updates(map[string]any{"join_status": model.TGMemberKicked, "updated_at": time.Now()}).Error
}

func (r *GroupGateMemberRepository) Get(ctx context.Context, accountID uint, chatID, userID string) (*model.GroupGateMember, error) {
	var m model.GroupGateMember
	if err := r.db.WithContext(ctx).Where("account_id = ? AND chat_id = ? AND user_id = ?", accountID, chatID, userID).First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

// GetByToken 按 /start <token> 查找待验证成员
func (r *GroupGateMemberRepository) GetByToken(ctx context.Context, token string) (*model.GroupGateMember, error) {
	var m model.GroupGateMember
	if err := r.db.WithContext(ctx).Where("verify_token = ? AND authorized = ?", token, false).First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

// ListExpired 找出超时未验证的成员（用于 TTL 清扫）
func (r *GroupGateMemberRepository) ListExpired(ctx context.Context, now time.Time, limit int) ([]*model.GroupGateMember, error) {
	var members []*model.GroupGateMember
	q := r.db.WithContext(ctx).Where("authorized = ? AND join_status IN ? AND expires_at IS NOT NULL AND expires_at < ?",
		false, []string{model.TGMemberPending, model.TGMemberRestricted}, now)
	if err := q.Limit(clampTGSweepLimit(limit)).Find(&members).Error; err != nil {
		return nil, err
	}
	return members, nil
}

// ListStalledRestricted 找出需要补偿循环补发入群提示的成员：
// 禁言中、未验证、welcome_sent_at 为空（提示从未送达）、验证窗口还没到期，
// 并且这一行当前没有正被入群请求内路径处理（idleBefore 之前没再被写过，
// 或已留下一次失败尝试的痕迹）。
//
// 三组条件各拦一种故障：
//   - welcome_sent_at IS NULL：已送达的人该由 SweepExpired 按到期口径处置，
//     捞进来就会一遍遍给他续期，TTL 形同虚设。
//   - expires_at 还没到期（没有窗口视为待补）：窗口走完就交给 SweepExpired，
//     补偿循环不再空转。
//   - 这一行不在请求内路径手里：HandleNewMembers 从写台账到收尾之间要夹两次
//     TG 往返，期间这一行也满足「从未送达 + 窗口开着」，补偿跳进去就是给同一人
//     第二次禁言 + 第二次播报。归属信号是 updated_at：早于 idleBefore ＝没人管了。
//     welcome_resends > 0 单独放行：那笔 +1 是请求内路径的最后一笔写入，等于
//     「这次尝试已失败并交棒」，补偿该立刻接手。updated_at 为 NULL 视为早已安静，照补。
//
// 安静窗口由调用方算成 idleBefore 传进来。补发次数上限不在这一条 SQL 上执行：
// 它在 ClaimStalledResend 的认领谓词里（读写到之间的竞态只有落库那一侧拦得住），
// service 侧的预检只是省一次注定失败的认领。
func (r *GroupGateMemberRepository) ListStalledRestricted(ctx context.Context, now, idleBefore time.Time, limit int) ([]*model.GroupGateMember, error) {
	var members []*model.GroupGateMember
	q := r.db.WithContext(ctx).Where(
		"join_status = ? AND authorized = ? AND welcome_sent_at IS NULL AND (expires_at IS NULL OR expires_at > ?)"+
			" AND (welcome_resends > 0 OR updated_at IS NULL OR updated_at <= ?)",
		model.TGMemberRestricted, false, now, idleBefore)
	if err := q.Limit(clampTGSweepLimit(limit)).Find(&members).Error; err != nil {
		return nil, err
	}
	return members, nil
}

// ListByChat 群成员台账列表（管理端）
func (r *GroupGateMemberRepository) ListByChat(ctx context.Context, accountID uint, chatID string, status string, limit, offset int) ([]*model.GroupGateMember, int64, error) {
	var members []*model.GroupGateMember
	var total int64
	// 管理端台账列表：`limit = 0` ⇒ Limit(0) 等于不加 limit（整张台账），
	// `offset < 0` ⇒ PG 报 "OFFSET must not be negative"。
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	// Count 与 Find 必须各起一条 query（见 base()），不能在同一条链上先 Count 再 Find。
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&model.GroupGateMember{}).
			Where("account_id = ? AND chat_id = ?", accountID, chatID)
		if status != "" {
			q = q.Where("join_status = ?", status)
		}
		return q
	}
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := base().Order("id DESC").Limit(limit).Offset(offset).Find(&members).Error; err != nil {
		return nil, 0, err
	}
	return members, total, nil
}

// GetMemberByID 按主键读取成员台账（管理端人工放行兜底用）
func (r *GroupGateMemberRepository) GetMemberByID(ctx context.Context, memberID uint) (*model.GroupGateMember, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var member model.GroupGateMember
	if err := r.db.WithContext(ctx).First(&member, memberID).Error; err != nil {
		return nil, err
	}
	return &member, nil
}
