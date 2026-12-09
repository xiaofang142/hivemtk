package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
)

const (
	visitorIngressOutboxClaimLease = 2 * time.Minute
	visitorIngressOutboxMaxBatch   = 100
)

var ErrVisitorIngressOutboxStoreUnavailable = errors.New("visitor ingress outbox repository not initialized")

type VisitorIngressOutboxRepository struct {
	database *gorm.DB
}

func NewVisitorIngressOutboxRepository(database *gorm.DB) *VisitorIngressOutboxRepository {
	if database == nil {
		database = _db.GetDB()
	}
	return &VisitorIngressOutboxRepository{database: database}
}

func (r *VisitorIngressOutboxRepository) ready() error {
	if r == nil || r.database == nil {
		return ErrVisitorIngressOutboxStoreUnavailable
	}
	return nil
}

func visitorIngressOutboxTenantID(ctx context.Context) (uint, error) {
	id, ok := tenant.FromContext(ctx)
	if ok && id != 0 {
		return id, nil
	}
	if tenant.IsMultiTenant() {
		return 0, errors.New("visitor ingress outbox requires tenant context")
	}
	return tenant.DefaultTenantID, nil
}

func (r *VisitorIngressOutboxRepository) Enqueue(ctx context.Context, event *model.MessageEvent, maxAttempts int, nextAttemptAt time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	if event == nil || event.EventID == "" {
		return errors.New("visitor ingress outbox requires event id")
	}
	tenantID, err := visitorIngressOutboxTenantID(ctx)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if maxAttempts <= 0 {
		maxAttempts = model.VisitorIngressOutboxDefaultMaxAttempts
	}
	if nextAttemptAt.IsZero() {
		nextAttemptAt = time.Now()
	}
	row := &model.VisitorIngressOutbox{
		TenantID:      tenantID,
		EventID:       event.EventID,
		SessionID:     event.SessionID,
		Status:        model.VisitorIngressOutboxPending,
		MaxAttempts:   maxAttempts,
		EventJSON:     string(payload),
		NextAttemptAt: nextAttemptAt,
	}
	return r.database.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "event_id"}},
		DoNothing: true,
	}).Create(row).Error
}

func (r *VisitorIngressOutboxRepository) MarkDeliveredByEventID(ctx context.Context, eventID string, now time.Time) error {
	if err := r.ready(); err != nil {
		return err
	}
	if eventID == "" {
		return errors.New("visitor ingress outbox requires event id")
	}
	tenantID, err := visitorIngressOutboxTenantID(ctx)
	if err != nil {
		return err
	}
	return r.database.WithContext(ctx).Model(&model.VisitorIngressOutbox{}).
		Where("tenant_id = ? AND event_id = ? AND status IN ?", tenantID, eventID,
			[]string{model.VisitorIngressOutboxPending, model.VisitorIngressOutboxRetry, model.VisitorIngressOutboxSending}).
		Updates(map[string]any{
			"status":       model.VisitorIngressOutboxDelivered,
			"delivered_at": now,
			"event_json":   "{}",
			"claim_token":  "",
			"lease_until":  nil,
		}).Error
}

func (r *VisitorIngressOutboxRepository) ReclaimExpired(ctx context.Context, now time.Time) (int64, error) {
	if err := r.ready(); err != nil {
		return 0, err
	}
	tenantID, err := visitorIngressOutboxTenantID(ctx)
	if err != nil {
		return 0, err
	}
	res := r.database.WithContext(ctx).Model(&model.VisitorIngressOutbox{}).
		Where("tenant_id = ? AND status = ? AND lease_until IS NOT NULL AND lease_until < ?", tenantID, model.VisitorIngressOutboxSending, now).
		Updates(map[string]any{
			"status":          model.VisitorIngressOutboxRetry,
			"claim_token":     "",
			"lease_until":     nil,
			"next_attempt_at": now,
		})
	return res.RowsAffected, res.Error
}

func (r *VisitorIngressOutboxRepository) ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]model.VisitorIngressOutbox, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	if lease <= 0 || lease > visitorIngressOutboxClaimLease {
		return nil, errors.New("visitor ingress outbox lease out of range")
	}
	if limit <= 0 || limit > visitorIngressOutboxMaxBatch {
		limit = visitorIngressOutboxMaxBatch
	}
	tenantID, err := visitorIngressOutboxTenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows := []model.VisitorIngressOutbox{}
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND status IN ? AND next_attempt_at <= ?", tenantID,
			[]string{model.VisitorIngressOutboxPending, model.VisitorIngressOutboxRetry}, now).
			Order("next_attempt_at ASC, id ASC").Limit(limit).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Find(&rows).Error; err != nil {
			return err
		}
		for i := range rows {
			token := uuid.NewString()
			leaseUntil := now.Add(lease)
			res := tx.Model(&model.VisitorIngressOutbox{}).
				Where("tenant_id = ? AND id = ? AND status IN ?", tenantID, rows[i].ID,
					[]string{model.VisitorIngressOutboxPending, model.VisitorIngressOutboxRetry}).
				Updates(map[string]any{
					"status":      model.VisitorIngressOutboxSending,
					"claim_token": token,
					"lease_until": leaseUntil,
					"attempts":    gorm.Expr("attempts + 1"),
				})
			if err := _db.EnsureAffected(res); err != nil {
				return err
			}
			rows[i].Status = model.VisitorIngressOutboxSending
			rows[i].ClaimToken = token
			rows[i].LeaseUntil = &leaseUntil
			rows[i].Attempts++
		}
		return nil
	})
	return rows, err
}

func (r *VisitorIngressOutboxRepository) MarkDelivered(ctx context.Context, row *model.VisitorIngressOutbox, now time.Time) error {
	if row == nil || row.ID == 0 || row.ClaimToken == "" {
		return errors.New("visitor ingress outbox delivery requires a claimed row")
	}
	tenantID, err := visitorIngressOutboxTenantID(ctx)
	if err != nil {
		return err
	}
	res := r.database.WithContext(ctx).Model(&model.VisitorIngressOutbox{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ?", tenantID, row.ID, model.VisitorIngressOutboxSending, row.ClaimToken).
		Updates(map[string]any{
			"status":       model.VisitorIngressOutboxDelivered,
			"delivered_at": now,
			"event_json":   "{}",
			"claim_token":  "",
			"lease_until":  nil,
		})
	return _db.EnsureAffected(res)
}

func (r *VisitorIngressOutboxRepository) ScheduleRetry(ctx context.Context, row *model.VisitorIngressOutbox, nextAttemptAt time.Time, lastError string) error {
	if row == nil || row.ID == 0 || row.ClaimToken == "" {
		return errors.New("visitor ingress outbox retry requires a claimed row")
	}
	tenantID, err := visitorIngressOutboxTenantID(ctx)
	if err != nil {
		return err
	}
	res := r.database.WithContext(ctx).Model(&model.VisitorIngressOutbox{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ?", tenantID, row.ID, model.VisitorIngressOutboxSending, row.ClaimToken).
		Updates(map[string]any{
			"status":          gorm.Expr("CASE WHEN attempts >= max_attempts THEN ? ELSE ? END", model.VisitorIngressOutboxExhausted, model.VisitorIngressOutboxRetry),
			"next_attempt_at": nextAttemptAt,
			"last_error":      truncateForColumn(lastError, 4096),
			"event_json":      gorm.Expr("CASE WHEN attempts >= max_attempts THEN '{}' ELSE event_json END"),
			"claim_token":     "",
			"lease_until":     nil,
		})
	return _db.EnsureAffected(res)
}
