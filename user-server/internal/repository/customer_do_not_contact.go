package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CustomerDoNotContactRepository 客户全局退订标志位仓库接口
type CustomerDoNotContactRepository interface {
	// Create 写入标志位；幂等：唯一索引(one_id, channel)冲突时跳过，
	// 返回 created=false 表示已存在（不视为错误）
	Create(ctx context.Context, record *model.CustomerDoNotContact) (created bool, err error)
	// ExistsByOneIDAndChannels 判断 one_id 在给定渠道集合中是否存在标志位
	// （调用方传入 [精确渠道, ""] 实现"先查渠道精确再查全局"语义）
	ExistsByOneIDAndChannels(ctx context.Context, oneID string, channels []string) (bool, error)
	// DeleteByOneIDAndChannel 删除标志位（重新订阅）；不存在时幂等返回 nil
	DeleteByOneIDAndChannel(ctx context.Context, oneID, channel string) error
	// ListByOneID 查询 one_id 的全部标志位行
	ListByOneID(ctx context.Context, oneID string) ([]*model.CustomerDoNotContact, error)
}

type customerDoNotContactRepo struct {
	db *gorm.DB
}

func NewCustomerDoNotContactRepository(db *gorm.DB) CustomerDoNotContactRepository {
	if db == nil {
		db = _db.GetDB()
	}
	return &customerDoNotContactRepo{db: db}
}

func (r *customerDoNotContactRepo) Create(ctx context.Context, record *model.CustomerDoNotContact) (bool, error) {
	result := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(record)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

func (r *customerDoNotContactRepo) ExistsByOneIDAndChannels(ctx context.Context, oneID string, channels []string) (bool, error) {
	conditions := make([]string, 0, len(channels))
	args := make([]any, 0, len(channels)*3)
	seen := make(map[string]bool, len(channels))
	for _, channel := range channels {
		normalized := strings.ToLower(strings.TrimSpace(channel))
		if seen[normalized] {
			continue
		}
		seen[normalized] = true
		if normalized == "" {
			conditions = append(conditions, "group_code = ''")
			continue
		}
		if resolvedGroupCode(normalized) == "" {
			return false, errors.New("未知渠道不能查询退订")
		}
		condition, conditionArgs := groupCodeScopeSQL(normalized)
		conditions = append(conditions, condition)
		args = append(args, conditionArgs...)
	}
	if len(conditions) == 0 {
		return false, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&model.CustomerDoNotContact{}).
		Where("one_id = ?", oneID).
		Where("("+strings.Join(conditions, " OR ")+")", args...).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// DeleteByOneIDAndChannel 删除标志位（重新订阅）
//
// 幂等语义：目标行不存在也算成功。GORM 的 Delete 命中 0 行只体现在
// RowsAffected 上、不会返回 ErrRecordNotFound，所以这里不需要错误分支。
func (r *customerDoNotContactRepo) DeleteByOneIDAndChannel(ctx context.Context, oneID, channel string) error {
	q := r.db.WithContext(ctx).Where("one_id = ?", oneID)
	if strings.TrimSpace(channel) == "" {
		q = q.Where("group_code = ''")
	} else {
		if resolvedGroupCode(channel) == "" {
			return errors.New("未知渠道不能解除退订")
		}
		q = q.Scopes(groupCodeScope(channel))
	}
	return q.Delete(&model.CustomerDoNotContact{}).Error
}

func (r *customerDoNotContactRepo) ListByOneID(ctx context.Context, oneID string) ([]*model.CustomerDoNotContact, error) {
	var records []*model.CustomerDoNotContact
	if err := r.db.WithContext(ctx).
		Where("one_id = ?", oneID).
		Order("created_at DESC").
		Find(&records).Error; err != nil {
		return nil, err
	}
	return records, nil
}
