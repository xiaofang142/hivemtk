package repository

import (
	"context"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type SupplyChainQualityCounter struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

type SupplyChainQualitySummary struct {
	TenantID           uint                        `json:"tenant_id"`
	GeneratedAt        time.Time                   `json:"generated_at"`
	TaskStatus         []SupplyChainQualityCounter `json:"task_status"`
	TaskFailures       []SupplyChainQualityCounter `json:"task_failures"`
	MatchTriggerStatus []SupplyChainQualityCounter `json:"match_trigger_status"`
	MatchStateStatus   []SupplyChainQualityCounter `json:"match_state_status"`
	PairStatus         []SupplyChainQualityCounter `json:"pair_status"`
	PairFitClass       []SupplyChainQualityCounter `json:"pair_fit_class"`
	ItemStatus         []SupplyChainQualityCounter `json:"item_status"`
	NotificationStatus []SupplyChainQualityCounter `json:"notification_status"`
	DeliveryStatus     []SupplyChainQualityCounter `json:"delivery_status"`
	DeliveryFailures   []SupplyChainQualityCounter `json:"delivery_failures"`
	EmployeeActions    []SupplyChainQualityCounter `json:"employee_actions"`
}

type SupplyChainQualityRepository interface {
	LoadSupplyChainQualitySummary(context.Context, uint) (*SupplyChainQualitySummary, error)
}

type supplyChainQualityRepository struct {
	database *gorm.DB
}

func NewSupplyChainQualityRepositoryWithDB(database *gorm.DB) SupplyChainQualityRepository {
	return &supplyChainQualityRepository{database: database}
}

func (repository *supplyChainQualityRepository) LoadSupplyChainQualitySummary(ctx context.Context, tenantID uint) (*SupplyChainQualitySummary, error) {
	if repository == nil || repository.database == nil || tenantID == 0 {
		return nil, ErrSupplyChainReadonlyTraceUnavailable
	}
	database := repository.database.WithContext(ctx)
	summary := &SupplyChainQualitySummary{TenantID: tenantID, GeneratedAt: time.Now()}
	type query struct {
		model  any
		column string
		where  string
		target *[]SupplyChainQualityCounter
	}
	queries := []query{
		{&model.SupplyChainTask{}, "status", "", &summary.TaskStatus},
		{&model.SupplyChainTask{}, "failure_code", "failure_code <> ''", &summary.TaskFailures},
		{&model.SupplyChainMatchItemTrigger{}, "status", "", &summary.MatchTriggerStatus},
		{&model.SupplyChainMatchTaskState{}, "status", "", &summary.MatchStateStatus},
		{&model.SupplyChainMatchPair{}, "status", "", &summary.PairStatus},
		{&model.SupplyChainMatchPair{}, "fit_class", "", &summary.PairFitClass},
		{&model.SupplyChainItem{}, "status", "", &summary.ItemStatus},
		{&model.SupplyChainNotificationEvent{}, "status", "", &summary.NotificationStatus},
		{&model.SupplyChainOutboxDelivery{}, "status", "", &summary.DeliveryStatus},
		{&model.SupplyChainOutboxDelivery{}, "failure_code", "failure_code <> ''", &summary.DeliveryFailures},
		{&model.SupplyChainEmployeeAction{}, "action", "", &summary.EmployeeActions},
	}
	for _, item := range queries {
		rows, err := loadSupplyChainQualityCounters(database, tenantID, item.model, item.column, item.where)
		if err != nil {
			return nil, err
		}
		*item.target = rows
	}
	return summary, nil
}

func loadSupplyChainQualityCounters(database *gorm.DB, tenantID uint, modelValue any, column, where string) ([]SupplyChainQualityCounter, error) {
	query := database.Model(modelValue).Where("tenant_id = ?", tenantID)
	if where != "" {
		query = query.Where(where)
	}
	rows := make([]SupplyChainQualityCounter, 0)
	if err := query.Select(column + " AS key, count(*) AS count").Group(column).Order(column).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}
