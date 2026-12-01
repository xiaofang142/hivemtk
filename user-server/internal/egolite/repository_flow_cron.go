package egolite

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// 流程定时触发器仓储（egolite_flow_crons，specs/016 S10）。
// 与既有 egolite 域 repo 同纪律：读侧不做业务判定；写侧单语句；
// 归属校验由 service 做（repo 只回答"行是什么"）。

type EgoFlowCronRepository interface {
	// UpsertByFlow 按 flow_id 幂等写入/更新（表达式/时区/enabled 随行更新；
	// 租户面交给 tenancy ctx 钩子，与域内其他 repo 一致）。
	UpsertByFlow(ctx context.Context, tr *model.EgoliteFlowCron) (*model.EgoliteFlowCron, error)
	// GetByFlow 按 flow_id 读（未挂载返回 ErrFlowCronNotFound）。
	// 调度回调无请求 ctx：调用方以 tenant.WithSystemScope 的 ctx 进来（browser cron 同款）。
	GetByFlow(ctx context.Context, flowID uint) (*model.EgoliteFlowCron, error)
	// DeleteByFlow 归属校验删除（user_id 不匹配 ⇒ ErrFlowCronNotFound，同响应防枚举）。
	DeleteByFlow(ctx context.Context, flowID, userID uint) error
	// UpdateTimes 调度记账（next/last 一次写一对）。
	UpdateTimes(ctx context.Context, id uint, next *time.Time, last *time.Time) error
	// ListEnabled RestoreAll 恢复源（重启后重新注册）。
	ListEnabled(ctx context.Context) ([]*model.EgoliteFlowCron, error)
}

type egoFlowCronRepo struct{ db *gorm.DB }

func NewEgoFlowCronRepositoryWithDB(db *gorm.DB) EgoFlowCronRepository {
	return &egoFlowCronRepo{db: db}
}

var ErrFlowCronNotFound = errors.New("流程未挂载定时触发器")

// UpsertByFlow 按 flow_id 幂等写入/更新，并返回库里的最终行。
//
// F-S061-03：旧实现 FirstOrCreate 先落库、再用 context.Background() 回读——on 模式
// 下这次回读没有租户绑定，被隔离回调拒绝，handler 报「挂载失败」而 enabled=true
// 的行已经存在，下次启动 RestoreAll 会调度一条用户被告知「从未创建」的触发器。
// 现在写与回读在同一事务、同一调用方 ctx 内：任何一步失败整体回滚，
// **API 报失败 ⇔ 库里没有这条变更**。
func (r *egoFlowCronRepo) UpsertByFlow(ctx context.Context, tr *model.EgoliteFlowCron) (*model.EgoliteFlowCron, error) {
	final, err := r.upsertOnce(ctx, tr)
	if err == nil {
		return final, nil
	}
	// 并发首挂窗口：两个请求同时看不到行，一个 INSERT 撞唯一索引 23505。
	// 重走一次即进入 UPDATE 分支（行已由对方提交），不把并发变成 API 失败。
	if isFlowCronFlowIDConflict(err) {
		return r.upsertOnce(ctx, tr)
	}
	return nil, err
}

// upsertOnce 单事务内完成「改/建 + 回读」。事务是失败语义的载体：
// 回读失败时连同刚写下的行一起回滚，不在库里留下任何调用方不知情的变更。
func (r *egoFlowCronRepo) upsertOnce(ctx context.Context, tr *model.EgoliteFlowCron) (*model.EgoliteFlowCron, error) {
	var final model.EgoliteFlowCron
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 冲突面只有 flow_id（租户面由 tenancy 钩子收窄）。
		// Unscoped：唯一索引不排除软删行，历史软删行必须原地复活（deleted_at=NULL），
		// 否则 UPDATE 打不中、INSERT 必然撞 23505（DeleteByFlow 物理删除之外的存量行）。
		res := tx.Unscoped().Model(&model.EgoliteFlowCron{}).
			Where("flow_id = ?", tr.FlowID).
			Updates(map[string]any{
				"user_id": tr.UserID, "cron_expr": tr.CronExpr, "time_zone": tr.TimeZone,
				"enabled": tr.Enabled, "deleted_at": nil,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			if err := tx.Create(tr).Error; err != nil {
				return err
			}
		}
		// 回读与写同一事务、同一 ctx：租户/身份不丢，失败则整体回滚。
		return tx.Where("flow_id = ?", tr.FlowID).Take(&final).Error
	})
	if err != nil {
		return nil, err
	}
	return &final, nil
}

// isFlowCronFlowIDConflict 是否撞了 flow_id 唯一索引（SQLSTATE 23505）。
// 本仓连接未开 gorm TranslateError，优先认底层 *pgconn.PgError；驱动未暴露类型时
// 退回 SQLSTATE/索引名文本（bridge/account_repo.go 同款兜底）。
func isFlowCronFlowIDConflict(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	msg := err.Error()
	return strings.Contains(msg, "23505") || strings.Contains(msg, "idx_egolite_flow_crons_flow_id")
}

func (r *egoFlowCronRepo) GetByFlow(ctx context.Context, flowID uint) (*model.EgoliteFlowCron, error) {
	var tr model.EgoliteFlowCron
	if err := r.db.WithContext(ctx).Where("flow_id = ?", flowID).Take(&tr).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrFlowCronNotFound
		}
		return nil, err
	}
	return &tr, nil
}

func (r *egoFlowCronRepo) DeleteByFlow(ctx context.Context, flowID, userID uint) error {
	// 定时触发器是配置行，摘除应物理删除：唯一索引 idx_egolite_flow_crons_flow_id 只认 flow_id
	// 且不排除已软删行，留软删行会让「摘除后再挂载」永远撞 23505。
	res := r.db.WithContext(ctx).Unscoped().
		Where("flow_id = ? AND user_id = ?", flowID, userID).
		Delete(&model.EgoliteFlowCron{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrFlowCronNotFound
	}
	return nil
}

func (r *egoFlowCronRepo) UpdateTimes(ctx context.Context, id uint, next *time.Time, last *time.Time) error {
	sets := map[string]any{}
	if next != nil {
		sets["next_run_at"] = *next
	} else {
		sets["next_run_at"] = nil
	}
	if last != nil {
		sets["last_run_at"] = *last
	}
	if len(sets) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.EgoliteFlowCron{}).Where("id = ?", id).Updates(sets).Error
}

func (r *egoFlowCronRepo) ListEnabled(ctx context.Context) ([]*model.EgoliteFlowCron, error) {
	var list []*model.EgoliteFlowCron
	err := r.db.WithContext(ctx).Where("enabled = ?", true).Find(&list).Error
	return list, err
}
