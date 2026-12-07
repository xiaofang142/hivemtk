package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/ops/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"

	"gorm.io/gorm"
)

// ChurnPredictionRepository 流失预测仓库
type ChurnPredictionRepository struct {
	db *gorm.DB
}

// NewChurnPredictionRepository 创建流失预测仓库实例
func NewChurnPredictionRepository() *ChurnPredictionRepository {
	return &ChurnPredictionRepository{
		db: _db.GetDB(),
	}
}

// Upsert 创建或更新流失预测
//
// 不用 Save：Save 会把整个结构体写回，包括调用方没填的 tenant_id（=0），
// 那是「更新不可改写 tenant_id」闸门的直接触发点（on 模式整条保存 500），
// 而且行会带着 tenant_id=0 落库 —— 那不属于任何租户，任何租户都读不到它
// （离线单机档下 tenant_id=1 的行也读不到，等于这批预测对所有人隐身）。
// tenant_id 由隔离 callback 在 INSERT 时填、在 UPDATE 时不允许改；
// updated_at 交给 GORM 的 autoUpdateTime。
func (r *ChurnPredictionRepository) Upsert(ctx context.Context, prediction *model.ChurnPrediction) error {
	var existing model.ChurnPrediction
	err := r.db.WithContext(ctx).Where("user_id = ?", prediction.UserID).First(&existing).Error
	if err == nil {
		prediction.ID = existing.ID
		res := r.db.WithContext(ctx).Model(&model.ChurnPrediction{}).
			Where("id = ?", existing.ID).
			Select("user_id", "churn_score", "churn_risk", "risk_factors",
				"last_activity_at", "last_purchase_at", "days_since_active",
				"purchase_freq", "average_order_value").
			Updates(prediction)
		if res.Error != nil {
			return res.Error
		}
		// 把内存里的租户归属同步成这一行真实的归属：调用方传进来的结构体
		// tenant_id 是零值（它没义务知道行归属），但把零值留在结构体里，
		// 下游若再拿它去写别的表，就会被「写入 tenant_id 与上下文租户不一致」
		// 那道闸拒掉 —— 而那不是调用方的错，是这里没把事实回填。
		prediction.TenantID = existing.TenantID
		return nil
	}
	return r.db.WithContext(ctx).Create(prediction).Error
}

// GetAll 获取所有流失预测列表。
//
// Count 与 Find 必须各起一条链：在同一个 *gorm.DB 上先 Count 再追加
// Order/Offset/Limit，Chained SQL 会把分页子句叠进 Count 语句（判例 #133/#150）。
// 分页夹取 1..200。
func (r *ChurnPredictionRepository) GetAll(ctx context.Context, page, pageSize int) ([]*model.ChurnPrediction, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	var predictions []*model.ChurnPrediction
	var total int64

	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&model.ChurnPrediction{}).
			Where("tenant_id = ?", tenant.WriteTenantID(ctx))
	}
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := base().
		Order("churn_score DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&predictions).Error

	return predictions, total, err
}

// ListAll 清扫式读全量预测（统计聚合专用，区别于分页读 GetAll 的 200 夹取），
// 上限 5000；Count 错误在聚合场景无需 total，直接忽略行数上限语义。
func (r *ChurnPredictionRepository) ListAll(ctx context.Context, limit int) ([]*model.ChurnPrediction, error) {
	if limit < 1 {
		limit = 5000
	}
	if limit > 5000 {
		limit = 5000
	}
	var predictions []*model.ChurnPrediction
	err := r.db.WithContext(ctx).
		Order("churn_score DESC").
		Limit(limit).
		Find(&predictions).Error
	return predictions, err
}

// GetByUserID 根据用户 ID 获取流失预测
func (r *ChurnPredictionRepository) GetByUserID(ctx context.Context, userID string) (*model.ChurnPrediction, error) {
	var prediction model.ChurnPrediction
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&prediction).Error
	return &prediction, err
}

// GetHighRiskUsers 获取高风险用户列表。
//
// limit 必须在仓储再夹一次：GORM 的 Limit(-1) 会省略 LIMIT 子句（变成全表无界
// 查询），Limit(0) 会返回空页；控制器与仓储共用 utils.ClampLimit，任何第二调用方
// 也无法绕过 1..200 的不变量。
func (r *ChurnPredictionRepository) GetHighRiskUsers(ctx context.Context, limit int) ([]*model.ChurnPrediction, error) {
	limit = utils.ClampLimit(limit, 50, 200)
	var predictions []*model.ChurnPrediction
	err := r.db.WithContext(ctx).Where("churn_risk IN ?", []string{"high", "critical"}).
		Order("churn_score DESC, id DESC").
		Limit(limit).
		Find(&predictions).Error
	return predictions, err
}

// ChurnWarningRepository 流失预警仓库
type ChurnWarningRepository struct {
	db *gorm.DB
}

// NewChurnWarningRepository 创建流失预警仓库实例
func NewChurnWarningRepository() *ChurnWarningRepository {
	return &ChurnWarningRepository{
		db: _db.GetDB(),
	}
}

// Create 创建流失预警
func (r *ChurnWarningRepository) Create(ctx context.Context, warning *model.ChurnWarning) error {
	return r.db.WithContext(ctx).Create(warning).Error
}

// clampPage 分页夹取 1..200（pageSize=0 ⇒ GORM Limit(0) 等于不加 limit，
// page=0 ⇒ offset 为负 ⇒ PG 报错）。
func clampPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}

// GetAll 获取所有流失预警列表（Count/Find 拆链 + 夹取，理由同 ChurnPredictionRepository.GetAll）。
func (r *ChurnWarningRepository) GetAll(ctx context.Context, page, pageSize int) ([]*model.ChurnWarning, int64, error) {
	page, pageSize = clampPage(page, pageSize)
	var warnings []*model.ChurnWarning
	var total int64

	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&model.ChurnWarning{}).
			Where("tenant_id = ?", tenant.WriteTenantID(ctx))
	}
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := base().
		Order("created_at DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&warnings).Error

	return warnings, total, err
}

// GetByID 按主键取单条预警（找不到 ⇒ gorm.ErrRecordNotFound）。
// 2026-11-15 审计 M-5：写口（处置/干预）做行级归属校验前需要先取行拿 user_id。
func (r *ChurnWarningRepository) GetByID(ctx context.Context, id uint) (*model.ChurnWarning, error) {
	var w model.ChurnWarning
	err := r.db.WithContext(ctx).First(&w, id).Error
	if err != nil {
		return nil, err
	}
	return &w, nil
}

// GetUnhandled 获取未处理的流失预警（Count/Find 拆链 + 夹取）。
func (r *ChurnWarningRepository) GetUnhandled(ctx context.Context, page, pageSize int) ([]*model.ChurnWarning, int64, error) {
	page, pageSize = clampPage(page, pageSize)
	var warnings []*model.ChurnWarning
	var total int64

	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&model.ChurnWarning{}).
			Where("tenant_id = ?", tenant.WriteTenantID(ctx)).Where("is_handled = ?", false)
	}
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := base().Order("created_at DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&warnings).Error

	return warnings, total, err
}

// ExistsUnhandled 判断某用户某类型是否已有未处理预警。
//
// 定向 LIMIT 1 查询替代「扫前 200 行」：预警总量超过 200 后旧实现会漏判并重复
// 创建；本方法把去重判定下推到数据库，不受分页上限影响。
func (r *ChurnWarningRepository) ExistsUnhandled(ctx context.Context, userID, warningType string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.ChurnWarning{}).
		Where("user_id = ? AND warning_type = ? AND is_handled = ?", userID, warningType, false).
		Limit(1).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// LatestUnhandledByUser 取某用户最新一条未处理预警（0 行 ⇒ ErrRecordNotFound）。
//
// 供「按用户干预」使用：预测列表行只有 user_id，没有预警 ID。
func (r *ChurnWarningRepository) LatestUnhandledByUser(ctx context.Context, userID string) (*model.ChurnWarning, error) {
	var warning model.ChurnWarning
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND is_handled = ?", userID, false).
		Order("created_at DESC").
		First(&warning).Error
	if err != nil {
		return nil, err
	}
	return &warning, nil
}

// Update 整行回写流失预警。走 db.SaveWholeRow：裸 Save 命中 0 行会回退成
// INSERT 把已删预警按原 id 插回。
func (r *ChurnWarningRepository) Update(ctx context.Context, warning *model.ChurnWarning) error {
	if warning == nil || warning.ID == 0 {
		return errors.New("churn warning: 缺主键，不能整行回写")
	}
	return _db.SaveWholeRow(r.db.WithContext(ctx), warning)
}

// MarkHandled 标记为已处理。0 行 ⇒ ErrRecordNotFound（运营点了"已处理"却
// 静默成功，预警会永远挂在未处理列表里）。
func (r *ChurnWarningRepository) MarkHandled(ctx context.Context, id uint, handledBy uint, note string) error {
	now := time.Now()
	return _db.EnsureAffected(r.db.WithContext(ctx).Model(&model.ChurnWarning{}).Where("id = ?", id).Updates(map[string]any{
		"is_handled":   true,
		"handled_at":   now,
		"handled_by":   handledBy,
		"handled_note": note,
		"updated_at":   now,
	}))
}

// ChurnModelConfigRepository 流失模型配置仓库
type ChurnModelConfigRepository struct {
	db *gorm.DB
}

// NewChurnModelConfigRepository 创建流失模型配置仓库实例
func NewChurnModelConfigRepository() *ChurnModelConfigRepository {
	return &ChurnModelConfigRepository{
		db: _db.GetDB(),
	}
}

// GetCurrent 获取当前模型配置
func (r *ChurnModelConfigRepository) GetCurrent(ctx context.Context) (*model.ChurnModelConfig, error) {
	var config model.ChurnModelConfig
	err := r.db.WithContext(ctx).First(&config).Error
	return &config, err
}

// Upsert 创建或更新模型配置
func (r *ChurnModelConfigRepository) Upsert(ctx context.Context, config *model.ChurnModelConfig) error {
	var existing model.ChurnModelConfig
	err := r.db.WithContext(ctx).Where("id > ?", 0).First(&existing).Error
	if err == nil {
		config.ID = existing.ID
		// 不用 Save：Save 会把整个结构体写回，包括请求体里没带的 tenant_id（=0），
		// 那是「更新不可改写 tenant_id」闸门的直接触发点（on 模式整条保存 500）。
		// tenant_id 由隔离 callback 在 INSERT 时填、在 UPDATE 时不允许改。
		res := r.db.WithContext(ctx).Model(&model.ChurnModelConfig{}).
			Where("id = ?", existing.ID).
			Select("inactive_days_weight", "purchase_freq_weight", "order_value_weight",
				"engagement_weight", "inactive_threshold", "purchase_threshold",
				"high_risk_score", "critical_risk_score").
			Updates(config)
		return res.Error
	}
	return r.db.WithContext(ctx).Create(config).Error
}

// UpdateCalcTime 更新最后计算时间
func (r *ChurnModelConfigRepository) UpdateCalcTime(ctx context.Context) error {
	return r.db.WithContext(ctx).Model(&model.ChurnModelConfig{}).
		Where("id > ?", 0).
		Update("last_calculated_at", time.Now()).Error
}

// ChurnStatisticsRepository 流失统计仓库
type ChurnStatisticsRepository struct {
	db *gorm.DB
}

// NewChurnStatisticsRepository 创建流失统计仓库实例
func NewChurnStatisticsRepository() *ChurnStatisticsRepository {
	return &ChurnStatisticsRepository{
		db: _db.GetDB(),
	}
}

// Create 创建流失统计
func (r *ChurnStatisticsRepository) Create(ctx context.Context, stats *model.ChurnStatistics) error {
	return r.db.WithContext(ctx).Create(stats).Error
}

// GetAll 获取所有流失统计
func (r *ChurnStatisticsRepository) GetAll(ctx context.Context, startDate, endDate string) ([]*model.ChurnStatistics, error) {
	var stats []*model.ChurnStatistics
	err := r.db.WithContext(ctx).Where("stat_date BETWEEN ? AND ?", startDate, endDate).
		Order("stat_date DESC").
		Find(&stats).Error
	return stats, err
}

// NewChurnPredictionRepositoryWithDB 创建指定数据库连接的流失预测仓库实例（用于测试）
func NewChurnPredictionRepositoryWithDB(db *gorm.DB) *ChurnPredictionRepository {
	return &ChurnPredictionRepository{db: db}
}

// NewChurnWarningRepositoryWithDB 创建指定数据库连接的流失预警仓库实例（用于测试）
func NewChurnWarningRepositoryWithDB(db *gorm.DB) *ChurnWarningRepository {
	return &ChurnWarningRepository{db: db}
}

// NewChurnModelConfigRepositoryWithDB 创建指定数据库连接的流失模型配置仓库实例（用于测试）
func NewChurnModelConfigRepositoryWithDB(db *gorm.DB) *ChurnModelConfigRepository {
	return &ChurnModelConfigRepository{db: db}
}

// NewChurnStatisticsRepositoryWithDB 创建指定数据库连接的流失统计仓库实例（用于测试）
func NewChurnStatisticsRepositoryWithDB(db *gorm.DB) *ChurnStatisticsRepository {
	return &ChurnStatisticsRepository{db: db}
}

// CustomerBehaviorAggregateRow customer_events 按客户聚合的行为行（流失打分快照输入）。
//
// 列别名必须与 GORM 字段名的 snake_case 映射一致：Interactions30d→interactions30d、
// PurchaseCount90d→purchase_count90d（数字前不加下划线）。旧别名 purchase_count_90d
// 与 interactions_30d 映射失配，频次/互动数曾在生产聚合里静默扫成 0（见 service 层
// aggregateCustomerBehavior 注释）。
type CustomerBehaviorAggregateRow struct {
	CustomerID       string
	LastActivityAt   time.Time
	Interactions30d  int64
	LastPurchaseAt   *time.Time
	PurchaseCount90d int64
}

// AggregateCustomerBehavior 全量客户行为聚合（AV-04c 批次4 自 service 层下沉）。
//
// SQL 与下沉前逐字一致：MAX 最近活跃、30 天互动计数、最近购买时间、90 天购买计数；
// GROUP BY customer_id。只读聚合，无写入、无事务边界。
func (r *ChurnPredictionRepository) AggregateCustomerBehavior(ctx context.Context) ([]CustomerBehaviorAggregateRow, error) {
	var rows []CustomerBehaviorAggregateRow
	if err := r.db.WithContext(ctx).Table("customer_events").
		Select("customer_id, " +
			"MAX(occurred_at) AS last_activity_at, " +
			"COUNT(*) FILTER (WHERE occurred_at >= NOW() - INTERVAL '30 days') AS interactions30d, " +
			"MAX(occurred_at) FILTER (WHERE event_type = 'purchase') AS last_purchase_at, " +
			"COUNT(*) FILTER (WHERE event_type = 'purchase' " +
			"AND occurred_at >= NOW() - INTERVAL '90 days') AS purchase_count90d").
		Group("customer_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// PurchaseEventPayloadRow 90 天窗口内购买事件的 payload 行（金额在 service 侧解析）。
type PurchaseEventPayloadRow struct {
	CustomerID string
	EventData  string
}

// ListRecentPurchaseEventPayloads 拉取 90 天窗口内全部购买事件的 payload
// （AV-04c 批次4 自 service 层下沉）：金额必须取自事件 payload 的真实 amount 字段，
// Go 侧解析（缺金额/非法金额不计入，多币种混加判 unknown，同 order_id 去重）。
func (r *ChurnPredictionRepository) ListRecentPurchaseEventPayloads(ctx context.Context) ([]PurchaseEventPayloadRow, error) {
	var rows []PurchaseEventPayloadRow
	if err := r.db.WithContext(ctx).Table("customer_events").
		Select("customer_id, event_data").
		Where("event_type = ? AND occurred_at >= NOW() - INTERVAL '90 days'", "purchase").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}
