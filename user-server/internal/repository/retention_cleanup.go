package repository

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	geomodel "hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type RetentionCleanupRepo struct {
	db *gorm.DB
}

func NewRetentionCleanupRepo() *RetentionCleanupRepo {
	return NewRetentionCleanupRepoWithDB(_db.GetDB())
}

func NewRetentionCleanupRepoWithDB(db *gorm.DB) *RetentionCleanupRepo {
	return &RetentionCleanupRepo{db: db}
}

func (r *RetentionCleanupRepo) conn() (*gorm.DB, error) {
	if r.db != nil {
		return r.db, nil
	}
	if g := _db.GetDB(); g != nil {
		return g, nil
	}
	return nil, gorm.ErrInvalidDB
}

func (r *RetentionCleanupRepo) DeleteBeforeBatch(ctx context.Context, m any, timeCol string, before time.Time, batchLimit int) (int64, error) {
	if batchLimit <= 0 {
		return 0, nil
	}
	if m == nil || reflect.ValueOf(m).Kind() == reflect.Pointer && reflect.ValueOf(m).IsNil() {
		return 0, errors.New("retention: model must not be nil")
	}
	allowedTimeCol := "created_at"
	primaryKeyCol := "id"
	switch m.(type) {
	case model.APILog, *model.APILog,
		model.LLMRoutingLog, *model.LLMRoutingLog,
		model.ToolCallAudit, *model.ToolCallAudit,
		model.FeatureFlagEvalLog, *model.FeatureFlagEvalLog,
		model.LayerDecisionLog, *model.LayerDecisionLog,
		model.HandoffDecisionRecord, *model.HandoffDecisionRecord,
		model.PlatformLLMUsageRecord, *model.PlatformLLMUsageRecord,
		model.OperationLog, *model.OperationLog,
		model.MessageTrace, *model.MessageTrace,
		model.LeadMiningJudgement, *model.LeadMiningJudgement,
		model.AgentQualityReceipt, *model.AgentQualityReceipt,
		geomodel.GeoCrawlerVisit, *geomodel.GeoCrawlerVisit:
	case model.TraceEvent, *model.TraceEvent:
		allowedTimeCol = "timestamp"
	case model.RetentionArchive, *model.RetentionArchive:
		allowedTimeCol = "archived_at"
	case model.LeadAnalysisCycle, *model.LeadAnalysisCycle:
		primaryKeyCol = "cycle_id"
	case model.LeadAnalysisReceipt, *model.LeadAnalysisReceipt:
		if timeCol != "created_at" {
			return 0, errors.New("retention: time column does not match the approved model")
		}
		tenantID, bound := tenant.FromContext(ctx)
		if ctx == nil || !bound || tenant.IsSystemScope(ctx) {
			return 0, errors.New("retention: isolated tenant context is required")
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if batchLimit > 1000 {
			batchLimit = 1000
		}
		db, err := r.conn()
		if err != nil {
			return 0, err
		}
		var batch []model.LeadAnalysisReceipt
		if err := db.WithContext(ctx).Select("tenant_id", "hub_id", "module").
			Where("tenant_id = ?", tenantID).
			Where("state IN ?", []string{"consumed", "review"}).
			Where("created_at < ?", before).
			Order("created_at ASC").
			Limit(batchLimit).
			Find(&batch).Error; err != nil {
			return 0, err
		}
		if len(batch) == 0 {
			return 0, nil
		}
		keyClauses := make([]string, 0, len(batch))
		keyArgs := make([]any, 0, len(batch)*2)
		for _, receipt := range batch {
			keyClauses = append(keyClauses, "(hub_id = ? AND module = ?)")
			keyArgs = append(keyArgs, receipt.HubID, receipt.Module)
		}
		res := db.WithContext(ctx).
			Where("tenant_id = ?", tenantID).
			Where("state IN ?", []string{"consumed", "review"}).
			Where("created_at < ?", before).
			Where("("+strings.Join(keyClauses, " OR ")+")", keyArgs...).
			Delete(&model.LeadAnalysisReceipt{})
		return res.RowsAffected, res.Error
	default:
		return 0, errors.New("retention: model is not approved for cleanup")
	}
	if timeCol != allowedTimeCol {
		return 0, errors.New("retention: time column does not match the approved model")
	}
	tenantID, bound := tenant.FromContext(ctx)
	if ctx == nil || !bound || tenant.IsSystemScope(ctx) {
		return 0, errors.New("retention: isolated tenant context is required")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if batchLimit > 1000 {
		batchLimit = 1000
	}
	db, err := r.conn()
	if err != nil {
		return 0, err
	}
	batch := db.WithContext(ctx).Unscoped().Model(m).
		Select(primaryKeyCol).
		Where("tenant_id = ?", tenantID).
		Where(timeCol+" < ?", before).
		Limit(batchLimit)
	res := db.WithContext(ctx).Unscoped().Model(m).
		Where("tenant_id = ?", tenantID).
		Where(primaryKeyCol+" IN (?)", batch).
		Delete(m)
	return res.RowsAffected, res.Error
}
