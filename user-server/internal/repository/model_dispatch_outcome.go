package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ModelDispatchOutcomeRepository struct{ db *gorm.DB }

func NewModelDispatchOutcomeRepository() *ModelDispatchOutcomeRepository {
	return NewModelDispatchOutcomeRepositoryWithDB(GetDB())
}

func NewModelDispatchOutcomeRepositoryWithDB(db *gorm.DB) *ModelDispatchOutcomeRepository {
	return &ModelDispatchOutcomeRepository{db: db}
}

func (r *ModelDispatchOutcomeRepository) Ready(ctx context.Context) bool {
	if r == nil || r.db == nil {
		return false
	}
	if _, ok := tenant.FromContext(ctx); !ok {
		return false
	}
	return r.db.Migrator().HasTable(&model.ModelDispatchOutcome{}) && r.db.Migrator().HasTable(&model.ModelDispatchAttempt{}) &&
		r.db.Migrator().HasColumn(&model.ModelDispatchOutcome{}, "EvidenceJSON")
}

func (r *ModelDispatchOutcomeRepository) tenantDB(ctx context.Context) (*gorm.DB, uint, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrDBNotReady
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return nil, 0, errors.New("模型调度需要明确的租户")
	}
	return r.db.WithContext(ctx), tenantID, nil
}

func (r *ModelDispatchOutcomeRepository) Start(ctx context.Context, outcome *model.ModelDispatchOutcome) error {
	db, tenantID, err := r.tenantDB(ctx)
	if err != nil {
		return err
	}
	if outcome == nil || outcome.TenantID != tenantID || outcome.RequestID == "" || outcome.FinishedAt != nil {
		return errors.New("模型请求登记信息无效")
	}
	insert := db.Clauses(clause.OnConflict{DoNothing: true}).Create(outcome)
	if insert.Error != nil {
		return insert.Error
	}
	if insert.RowsAffected != 1 {
		return errors.New("模型请求已登记")
	}
	return nil
}

func (r *ModelDispatchOutcomeRepository) Finish(ctx context.Context, outcome *model.ModelDispatchOutcome, attempts []model.ModelDispatchAttempt) error {
	db, tenantID, err := r.tenantDB(ctx)
	if err != nil {
		return err
	}
	if outcome == nil || outcome.TenantID != tenantID || outcome.FinishedAt == nil || outcome.AttemptCount != len(attempts) {
		return errors.New("模型请求结算信息无效")
	}
	for i, attempt := range attempts {
		if attempt.TenantID != tenantID || attempt.RequestID != outcome.RequestID || attempt.Sequence != i+1 {
			return errors.New("模型尝试与请求不匹配")
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		update := tx.Model(&model.ModelDispatchOutcome{}).
			Where("tenant_id = ? AND id = ? AND request_id = ? AND finished_at IS NULL", tenantID, outcome.ID, outcome.RequestID).
			Select("FinishedAt", "DurationMS", "ActualModel", "SelectionReason", "ModelFallbackReason", "Failure", "IsFallback", "Overridden", "NoResponse", "StructureValid", "RequestedSuccess", "Effective", "AttemptCount", "Cost", "EvidenceJSON").
			Updates(outcome)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return errors.New("模型请求不存在或已结算")
		}
		if len(attempts) == 0 {
			return nil
		}
		return tx.Create(&attempts).Error
	})
}

type ModelDispatchSummary struct {
	Numerator         int64  `json:"numerator"`
	Denominator       int64  `json:"denominator"`
	TargetNumerator   int64  `json:"target_numerator"`
	TargetDenominator int64  `json:"target_denominator"`
	Unspecified       int64  `json:"unspecified"`
	Pending           int64  `json:"pending"`
	Overridden        int64  `json:"overridden"`
	NoResponse        int64  `json:"no_response"`
	Fallback          int64  `json:"fallback"`
	Attempts          int64  `json:"attempts"`
	Effective         int64  `json:"effective"`
	LastFailure       string `json:"last_failure"`
}

func (r *ModelDispatchOutcomeRepository) Summary(ctx context.Context, accountID, agentID uint, module, target string, since time.Time) (ModelDispatchSummary, error) {
	var counts ModelDispatchSummary
	db, tenantID, err := r.tenantDB(ctx)
	if err != nil {
		return counts, err
	}
	requests := db.Model(&model.ModelDispatchOutcome{}).
		Where("tenant_id = ? AND account_id = ? AND agent_id = ? AND module = ?", tenantID, accountID, agentID, module)
	if !since.IsZero() {
		requests = requests.Where("started_at >= ?", since)
	}
	err = requests.Select(`
		COUNT(*) FILTER (WHERE requested_model <> '' AND finished_at IS NOT NULL AND requested_success) AS numerator,
		COUNT(*) FILTER (WHERE requested_model <> '') AS denominator,
		COUNT(*) FILTER (WHERE requested_model <> '' AND requested_model = ? AND finished_at IS NOT NULL AND requested_success) AS target_numerator,
		COUNT(*) FILTER (WHERE requested_model <> '' AND requested_model = ?) AS target_denominator,
		COUNT(*) FILTER (WHERE requested_model = '') AS unspecified,
		COUNT(*) FILTER (WHERE finished_at IS NULL) AS pending,
		COUNT(*) FILTER (WHERE overridden) AS overridden,
		COUNT(*) FILTER (WHERE no_response) AS no_response,
		COUNT(*) FILTER (WHERE is_fallback) AS fallback,
		COALESCE(SUM(attempt_count), 0) AS attempts,
		COUNT(*) FILTER (WHERE finished_at IS NOT NULL AND effective) AS effective,
		COALESCE((ARRAY_AGG(COALESCE(NULLIF(failure, ''), selection_reason) ORDER BY finished_at DESC, id DESC)
		 FILTER (WHERE finished_at IS NOT NULL AND requested_model = ? AND NOT requested_success
		 AND (failure <> '' OR selection_reason NOT IN ('', 'available'))))[1], '') AS last_failure`,
		target, target, target).Scan(&counts).Error
	return counts, err
}

func (r *ModelDispatchOutcomeRepository) AccountAgent(ctx context.Context, accountID, agentID uint) (*model.ChannelAccount, *model.AIAgent, error) {
	db, tenantID, err := r.tenantDB(ctx)
	if err != nil {
		return nil, nil, err
	}
	var account model.ChannelAccount
	var agent model.AIAgent
	err = db.Select("auto_reply_agent_id", "lead_mining_agent_id", "customer_profile_agent_id").
		Where("tenant_id = ? AND id = ?", tenantID, accountID).Take(&account).Error
	if err == nil {
		err = db.Select("agent_type", "llm_model").Where("tenant_id = ? AND id = ?", tenantID, agentID).Take(&agent).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &account, &agent, nil
}

func (r *ModelDispatchOutcomeRepository) VisibleProviders(ctx context.Context, target string) (map[string]bool, error) {
	db, tenantID, err := r.tenantDB(ctx)
	if err != nil {
		return nil, err
	}
	providers := make(map[string]bool)
	if target == "" {
		return providers, nil
	}
	var rows []model.LLMProvider
	err = db.WithContext(tenant.WithSystemScope(ctx)).Select("name", "model", "enabled").
		Where("tenant_id IN ?", []uint{0, tenant.DefaultTenantID, tenantID}).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if strings.TrimSpace(row.Model) == target {
			providers[row.Name] = row.Enabled
		}
	}
	return providers, nil
}
