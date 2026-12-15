package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrLeadAnalysisLeaseLost = errors.New("lead analysis lease lost")
var ErrLeadAnalysisIdentity = errors.New("lead analysis identity is invalid")

const leadCycleMaxAge = time.Hour

const leadCycleExpiryReviewThreshold = 3

const leadCycleBackgroundMaxMessages = 20

func leadCycleBackgroundLimit(threshold int) int {
	if threshold < 1 {
		return 1
	}
	if threshold > leadCycleBackgroundMaxMessages {
		return leadCycleBackgroundMaxMessages
	}
	return threshold
}

type LeadAnalysisIdentity struct {
	CanonicalAccountID uint
	Platform           string
	Namespace          string
	AccountID          string
	IsGroup            bool
	ConversationID     string
	Module             string
}

type LeadAnalysisCycleRepository interface {
	Register(ctx context.Context, identity LeadAnalysisIdentity, hubID int64) error
	Claim(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string) (*model.LeadAnalysisCycle, error)
	ClaimAt(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string, now time.Time) (*model.LeadAnalysisCycle, error)
	Renew(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, lease time.Duration) error
	RenewUntilAt(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, lease time.Duration, deadline *time.Time, now time.Time) error
	Release(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, retryAfter time.Duration) error
	ReleaseFailureAt(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, retryAfter time.Duration, firstFailureAt, blockDeadline *time.Time, failureReason string, now time.Time) error
	Abandon(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token, reason string) error
	Complete(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, judgement *model.LeadMiningJudgement, resultJSON string) error
	CompleteAt(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, judgement *model.LeadMiningJudgement, resultJSON string, now time.Time) error
	IsolateCycleByID(ctx context.Context, tenantID uint, cycleID, expectedToken, memberID, reasonCode, stage, checkpointJSON string, failureEvent *AgentWorkFailureEvent, now time.Time) (*model.AgentQualityReview, error)
	Recoverable(ctx context.Context, limit int) ([]model.MessageHub, error)
	RecoveryTenants(ctx context.Context, afterTenantID uint, limit int) ([]uint, error)
	RecoverableAfter(ctx context.Context, afterHubID uint, limit int) ([]model.MessageHub, error)
	RecoveryCeiling(ctx context.Context) (uint, error)
	RecoveryPage(ctx context.Context, afterHubID, throughHubID uint, limit int) ([]model.MessageHub, error)
	RecoveryLatest(ctx context.Context, limit int) ([]model.MessageHub, error)
	PendingEffects(ctx context.Context, identity LeadAnalysisIdentity) ([]model.LeadAnalysisCycle, error)
	ApplyEffect(ctx context.Context, identity LeadAnalysisIdentity, cycleID, name string, fn func(context.Context) error) error
	FinishEffects(ctx context.Context, identity LeadAnalysisIdentity, cycleID string, names []string) error
}

type leadAnalysisCycleRepo struct{ db *gorm.DB }

func NewLeadAnalysisCycleRepository() LeadAnalysisCycleRepository {
	return NewLeadAnalysisCycleRepositoryWithDB(_db.GetDB())
}
func NewLeadAnalysisCycleRepositoryWithDB(db *gorm.DB) LeadAnalysisCycleRepository {
	return &leadAnalysisCycleRepo{db: db}
}

func leadAnalysisScope(ctx context.Context, identity LeadAnalysisIdentity) (model.LeadAnalysisScope, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || identity.CanonicalAccountID == 0 || identity.Platform == "" ||
		identity.AccountID == "" || identity.ConversationID == "" || (identity.Namespace != "channel" && identity.Namespace != "platform") ||
		(identity.Module != "lead" && identity.Module != "reply") {
		return model.LeadAnalysisScope{}, ErrLeadAnalysisIdentity
	}
	encoded, err := json.Marshal([]any{tid, identity.Platform, identity.CanonicalAccountID, identity.IsGroup, identity.ConversationID, identity.Module})
	if err != nil {
		return model.LeadAnalysisScope{}, err
	}
	digest := sha256.Sum256(encoded)
	return model.LeadAnalysisScope{ScopeID: hex.EncodeToString(digest[:]), TenantID: tid, CanonicalAccountID: identity.CanonicalAccountID,
		Platform: identity.Platform, Module: identity.Module, IsGroup: identity.IsGroup, ConversationID: identity.ConversationID}, nil
}

func (r *leadAnalysisCycleRepo) Register(ctx context.Context, identity LeadAnalysisIdentity, hubID int64) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if hubID <= 0 || r == nil || r.db == nil {
		return ErrLeadAnalysisIdentity
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var hub model.MessageHub
		if err := tx.Where("tenant_id = ? AND id = ? AND platform = ? AND account_id = ? AND is_group = ?", scope.TenantID, hubID, identity.Platform, identity.AccountID, identity.IsGroup).Take(&hub).Error; err != nil {
			return err
		}
		namespace, _ := hub.Extra["account_namespace"].(string)
		eligible, _ := hub.Extra["analysis_eligible"].(bool)
		canonicalAccountID, _ := hub.Extra["analysis_account_id"].(string)
		conversation := hub.ConversationID
		if hub.IsGroup {
			conversation = hub.GroupID
		}
		if !eligible || canonicalAccountID != strconv.FormatUint(uint64(identity.CanonicalAccountID), 10) || namespace != identity.Namespace || conversation != identity.ConversationID || hub.Direction != "inbound" || hub.IsAIReply ||
			(hub.MsgType != "" && hub.MsgType != "text") || strings.TrimSpace(hub.Content) == "" {
			return ErrLeadAnalysisIdentity
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&scope).Error; err != nil {
			return err
		}
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			return err
		}
		receipt := model.LeadAnalysisReceipt{TenantID: scope.TenantID, HubID: hubID, Module: identity.Module, ScopeID: scope.ScopeID, State: "pending"}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt).Error; err != nil {
			return err
		}
		var stored model.LeadAnalysisReceipt
		if err := tx.Where("tenant_id = ? AND hub_id = ? AND module = ?", scope.TenantID, hubID, identity.Module).Take(&stored).Error; err != nil {
			return err
		}
		if stored.ScopeID != scope.ScopeID {
			return ErrLeadAnalysisIdentity
		}
		return nil
	})
}

func (r *leadAnalysisCycleRepo) Claim(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string) (*model.LeadAnalysisCycle, error) {
	return r.ClaimAt(ctx, identity, threshold, lease, policyJSON, time.Now())
}

func (r *leadAnalysisCycleRepo) ClaimAt(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string, now time.Time) (*model.LeadAnalysisCycle, error) {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return nil, err
	}
	if r == nil || r.db == nil || threshold < 1 || threshold > 10000 || lease <= 0 || !json.Valid([]byte(policyJSON)) || now.IsZero() {
		return nil, ErrLeadAnalysisIdentity
	}
	var out *model.LeadAnalysisCycle
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		supersededFailedCycleID := ""
		if scope.ActiveCycleID != "" {
			var cycle model.LeadAnalysisCycle
			if err := tx.Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, scope.ActiveCycleID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cycle).Error; err != nil {
				return err
			}
			if cycle.LeaseUntil.After(now) || cycle.DueAt.After(now) {
				return nil
			}
			switch cycle.Status {
			case "running":
				if cycle.CreatedAt.Before(now.Add(-leadCycleMaxAge)) {
					if err := tx.Model(&model.LeadAnalysisCycle{}).
						Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, cycle.CycleID).
						Updates(map[string]any{
							"status":      "failed",
							"lease_token": "",
							"lease_until": now,
							"due_at":      now,
							"result_json": fmt.Sprintf(`{"abandoned_reason":"cycle exceeded max age %s","created_at":%q,"message_count":%d}`,
								leadCycleMaxAge, cycle.CreatedAt.UTC().Format(time.RFC3339), len(cycle.MessageIDs)),
						}).Error; err != nil {
						return err
					}
					messageIDs, err := json.Marshal(cycle.MessageIDs)
					if err != nil {
						return err
					}
					var expirations int64
					if err := tx.Model(&model.LeadAnalysisCycle{}).
						Where("tenant_id = ? AND scope_id = ? AND status = ?", scope.TenantID, scope.ScopeID, "failed").
						Where("message_ids = ?::jsonb AND result_json->>'abandoned_reason' LIKE ?", string(messageIDs), "cycle exceeded max age%").
						Count(&expirations).Error; err != nil {
						return err
					}
					receiptUpdates := map[string]any{"state": "pending", "cycle_id": ""}
					if expirations >= leadCycleExpiryReviewThreshold {
						receiptUpdates = map[string]any{"state": "review"}
					}
					if err := tx.Model(&model.LeadAnalysisReceipt{}).
						Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ?", scope.TenantID, scope.ScopeID, cycle.CycleID, "frozen").
						Updates(receiptUpdates).Error; err != nil {
						return err
					}
					if err := tx.Model(&model.LeadAnalysisScope{}).
						Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
						Update("active_cycle_id", "").Error; err != nil {
						return err
					}
					scope.ActiveCycleID = ""
				} else {
					if cycle.BlockDeadline != nil && !cycle.BlockDeadline.After(now) {
						return nil
					}
					leaseUntil := now.Add(lease)
					if cycle.BlockDeadline != nil && leaseUntil.After(*cycle.BlockDeadline) {
						leaseUntil = *cycle.BlockDeadline
					}
					if !leaseUntil.After(now) {
						return nil
					}
					if cycle.Generation < 1 {
						cycle.Generation = 1
					}
					cycle.Generation++
					cycle.LeaseToken, cycle.LeaseUntil = strings.ReplaceAll(uuid.NewString(), "-", ""), leaseUntil
					if err := tx.Model(&cycle).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
						Updates(map[string]any{"lease_token": cycle.LeaseToken, "lease_until": cycle.LeaseUntil, "generation": cycle.Generation}).Error; err != nil {
						return err
					}
					out = &cycle
					return nil
				}
			case "failed":
				supersededFailedCycleID = cycle.CycleID
			default:
				return nil
			}
		}
		var ids []int64
		liveHubIDs := tx.Model(&model.MessageHub{}).Select("id").Where("tenant_id = ?", scope.TenantID)
		if err := tx.Model(&model.LeadAnalysisReceipt{}).Where("tenant_id = ? AND scope_id = ? AND state = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, "pending", "").
			Where("hub_id IN (?)", liveHubIDs).Order("created_at ASC, hub_id ASC").Limit(threshold).Pluck("hub_id", &ids).Error; err != nil {
			return err
		}
		if len(ids) < threshold {
			return nil
		}
		cycle := model.LeadAnalysisCycle{CycleID: strings.ReplaceAll(uuid.NewString(), "-", ""), TenantID: scope.TenantID, ScopeID: scope.ScopeID,
			Status: "running", LeaseToken: strings.ReplaceAll(uuid.NewString(), "-", ""), LeaseUntil: now.Add(lease), DueAt: now,
			PolicyJSON: policyJSON, SnapshotJSON: "{}", ResultJSON: "{}", MessageIDs: model.JSONStrings{}, Generation: 1,
			CreatedAt: now, UpdatedAt: now}
		for _, id := range ids {
			cycle.MessageIDs = append(cycle.MessageIDs, strconv.FormatInt(id, 10))
		}
		snapshot, err := leadCycleSnapshot(tx, scope, identity, cycle.MessageIDs, leadCycleBackgroundLimit(threshold))
		if err != nil {
			return err
		}
		snapshot.SupersededFailedCycleID = supersededFailedCycleID
		encoded, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		cycle.SnapshotJSON = string(encoded)
		if err := tx.Create(&cycle).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.LeadAnalysisReceipt{}).Where("tenant_id = ? AND scope_id = ? AND state = ? AND hub_id IN ?", scope.TenantID, scope.ScopeID, "pending", ids).
			Updates(map[string]any{"state": "frozen", "cycle_id": cycle.CycleID}).Error; err != nil {
			return err
		}
		if err := tx.Model(&scope).Where("tenant_id = ?", scope.TenantID).Update("active_cycle_id", cycle.CycleID).Error; err != nil {
			return err
		}
		out = &cycle
		return nil
	})
	return out, err
}

func leadCycleSnapshot(tx *gorm.DB, scope model.LeadAnalysisScope, identity LeadAnalysisIdentity, ids model.JSONStrings, backgroundLimit int) (*model.LeadAnalysisSnapshot, error) {
	query := func() *gorm.DB {
		q := tx.Model(&model.MessageHub{}).Where("tenant_id = ? AND platform = ? AND account_id = ? AND is_group = ?", scope.TenantID, identity.Platform, identity.AccountID, identity.IsGroup)
		if identity.IsGroup {
			q = q.Where("group_id = ?", identity.ConversationID).
				Where("(visibility = ? OR audience_json @> jsonb_build_array(group_id))", model.VisibilityPublic)
		} else {
			q = q.Where("conversation_id = ?", identity.ConversationID)
		}
		return q.Where("extra::jsonb ->> 'account_namespace' = ?", identity.Namespace).
			Where("visibility IN ?", []string{model.VisibilityPublic, model.VisibilityMember, model.VisibilityPrivate})
	}
	var frozen []model.MessageHub
	if err := query().Where("id IN ?", []string(ids)).Order("created_at ASC, id ASC").Find(&frozen).Error; err != nil {
		return nil, err
	}
	if len(frozen) != len(ids) || len(frozen) == 0 {
		return nil, ErrLeadAnalysisIdentity
	}
	first, last := frozen[0], frozen[len(frozen)-1]
	var period []model.MessageHub
	if err := query().Where("(created_at > ? OR (created_at = ? AND id >= ?))", first.CreatedAt, first.CreatedAt, first.ID).
		Where("(created_at < ? OR (created_at = ? AND id <= ?))", last.CreatedAt, last.CreatedAt, last.ID).
		Order("created_at ASC, id ASC").Find(&period).Error; err != nil {
		return nil, err
	}
	var background []model.MessageHub
	if backgroundLimit > 0 {
		if backgroundLimit > leadCycleBackgroundMaxMessages {
			backgroundLimit = leadCycleBackgroundMaxMessages
		}
		if err := query().Where("(created_at < ? OR (created_at = ? AND id < ?))", first.CreatedAt, first.CreatedAt, first.ID).
			Order("created_at DESC, id DESC").Limit(backgroundLimit).Find(&background).Error; err != nil {
			return nil, err
		}
	}
	rows := append(background, period...)
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].SentAt.Equal(rows[j].SentAt) {
			return rows[i].ID < rows[j].ID
		}
		return rows[i].SentAt.Before(rows[j].SentAt)
	})
	return &model.LeadAnalysisSnapshot{Messages: rows, CycleMessageIDs: append(model.JSONStrings(nil), ids...), FrozenAt: time.Now()}, nil
}

func (r *leadAnalysisCycleRepo) Recoverable(ctx context.Context, limit int) ([]model.MessageHub, error) {
	return r.RecoverableAfter(ctx, 0, limit)
}

func (r *leadAnalysisCycleRepo) recoveryQuery(ctx context.Context) *gorm.DB {
	now := time.Now()
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Joins("LEFT JOIN lead_analysis_receipts AS receipt ON receipt.tenant_id = message_hub.tenant_id AND receipt.hub_id = message_hub.id AND receipt.module = ?", "lead").
		Joins("LEFT JOIN lead_analysis_cycles AS cycle ON cycle.tenant_id = receipt.tenant_id AND cycle.cycle_id = receipt.cycle_id").
		Where("message_hub.direction = ? AND message_hub.is_ai_reply = ?", "inbound", false).
		Where("message_hub.extra::jsonb ->> 'analysis_eligible' = ?", "true").
		Where("receipt.hub_id IS NULL OR (receipt.state = ? AND receipt.cycle_id = '') OR (cycle.status = ? AND cycle.lease_until <= ? AND cycle.due_at <= ?) OR cycle.status = ?", "pending", "running", now, now, "effects_pending")
}

func (r *leadAnalysisCycleRepo) RecoveryTenants(ctx context.Context, afterTenantID uint, limit int) ([]uint, error) {
	if !tenant.IsSystemScope(ctx) || r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	var ids []uint
	err := r.recoveryQuery(ctx).Where("message_hub.tenant_id > ?", afterTenantID).
		Distinct("message_hub.tenant_id").Order("message_hub.tenant_id ASC").Limit(limit).Pluck("message_hub.tenant_id", &ids).Error
	return ids, err
}

func (r *leadAnalysisCycleRepo) RecoverableAfter(ctx context.Context, afterHubID uint, limit int) ([]model.MessageHub, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	var rows []model.MessageHub
	query := r.recoveryQuery(ctx).Where("message_hub.tenant_id = ? AND message_hub.id > ?", tid, afterHubID).
		Select("message_hub.*").Order("message_hub.id ASC").Limit(limit)
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *leadAnalysisCycleRepo) RecoveryCeiling(ctx context.Context) (uint, error) {
	if !tenant.IsSystemScope(ctx) || r == nil || r.db == nil {
		return 0, ErrLeadAnalysisIdentity
	}
	var ceiling uint
	err := r.db.WithContext(ctx).Model(&model.MessageHub{}).Where("tenant_id > ?", 0).
		Where("extra::jsonb ->> 'analysis_eligible' = ?", "true").Select("COALESCE(MAX(id), 0)").Scan(&ceiling).Error
	return ceiling, err
}

func (r *leadAnalysisCycleRepo) RecoveryPage(ctx context.Context, afterHubID, throughHubID uint, limit int) ([]model.MessageHub, error) {
	if !tenant.IsSystemScope(ctx) || r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	var rows []model.MessageHub
	err := r.recoveryQuery(ctx).Where("message_hub.tenant_id > ? AND message_hub.id > ? AND message_hub.id <= ?", 0, afterHubID, throughHubID).
		Select("message_hub.*").Order("message_hub.id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *leadAnalysisCycleRepo) RecoveryLatest(ctx context.Context, limit int) ([]model.MessageHub, error) {
	if !tenant.IsSystemScope(ctx) || r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	var rows []model.MessageHub
	err := r.recoveryQuery(ctx).Where("message_hub.tenant_id > ?", 0).
		Select("message_hub.*").Order("message_hub.id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *leadAnalysisCycleRepo) ApplyEffect(ctx context.Context, identity LeadAnalysisIdentity, cycleID, name string, fn func(context.Context) error) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || cycleID == "" || name == "" || len(name) > 32 || fn == nil {
		return ErrLeadAnalysisIdentity
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cycle model.LeadAnalysisCycle
		if err := tx.Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, cycleID).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cycle).Error; err != nil {
			return err
		}
		if cycle.Status != "effects_pending" && cycle.Status != "completed" {
			return ErrLeadAnalysisLeaseLost
		}
		var count int64
		if err := tx.Model(&model.LeadAnalysisEffect{}).Where("tenant_id = ? AND cycle_id = ? AND name = ?", scope.TenantID, cycleID, name).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return nil
		}
		if cycle.Status != "effects_pending" {
			return ErrLeadAnalysisLeaseLost
		}
		if err := fn(context.WithValue(ctx, txContextKey{}, tx)); err != nil {
			return err
		}
		return tx.Create(&model.LeadAnalysisEffect{TenantID: scope.TenantID, CycleID: cycleID, Name: name, CompletedAt: time.Now()}).Error
	})
}

func (r *leadAnalysisCycleRepo) PendingEffects(ctx context.Context, identity LeadAnalysisIdentity) ([]model.LeadAnalysisCycle, error) {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return nil, err
	}
	if r == nil || r.db == nil {
		return nil, ErrLeadAnalysisIdentity
	}
	var cycles []model.LeadAnalysisCycle
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND scope_id = ? AND status = ?", scope.TenantID, scope.ScopeID, "effects_pending").
		Order("created_at ASC, cycle_id ASC").Limit(100).Find(&cycles).Error
	return cycles, err
}

func (r *leadAnalysisCycleRepo) FinishEffects(ctx context.Context, identity LeadAnalysisIdentity, cycleID string, names []string) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || cycleID == "" || len(names) == 0 {
		return ErrLeadAnalysisIdentity
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cycle model.LeadAnalysisCycle
		if err := tx.Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, cycleID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cycle).Error; err != nil {
			return err
		}
		if cycle.Status == "completed" {
			return nil
		}
		if cycle.Status != "effects_pending" {
			return ErrLeadAnalysisLeaseLost
		}
		var count int64
		if err := tx.Model(&model.LeadAnalysisEffect{}).Where("tenant_id = ? AND cycle_id = ? AND name IN ?", scope.TenantID, cycleID, names).Count(&count).Error; err != nil {
			return err
		}
		if count != int64(len(names)) {
			return fmt.Errorf("lead analysis effects are incomplete")
		}
		return tx.Model(&cycle).Where("tenant_id = ?", scope.TenantID).Update("status", "completed").Error
	})
}

func leadAnalysisFenceAt(tx *gorm.DB, scope model.LeadAnalysisScope, cycleID, token string, now time.Time) *gorm.DB {
	return tx.Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND lease_token = ? AND status = ? AND lease_until > ?", scope.TenantID, scope.ScopeID, cycleID, token, "running", now)
}

func leadAnalysisFence(tx *gorm.DB, scope model.LeadAnalysisScope, cycleID, token string) *gorm.DB {
	return leadAnalysisFenceAt(tx, scope, cycleID, token, time.Now())
}

func (r *leadAnalysisCycleRepo) Renew(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, lease time.Duration) error {
	return r.RenewUntilAt(ctx, identity, cycleID, token, lease, nil, time.Now())
}

func (r *leadAnalysisCycleRepo) RenewUntilAt(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, lease time.Duration, deadline *time.Time, now time.Time) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || cycleID == "" || token == "" || lease <= 0 || now.IsZero() {
		return ErrLeadAnalysisLeaseLost
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cycle model.LeadAnalysisCycle
		if err := leadAnalysisFenceAt(tx, scope, cycleID, token, now).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cycle).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrLeadAnalysisLeaseLost
			}
			return err
		}
		effectiveDeadline := cycle.BlockDeadline
		if deadline != nil && (effectiveDeadline == nil || deadline.Before(*effectiveDeadline)) {
			effectiveDeadline = deadline
		}
		if effectiveDeadline != nil && !effectiveDeadline.After(now) {
			return ErrLeadAnalysisLeaseLost
		}
		leaseUntil := now.Add(lease)
		if effectiveDeadline != nil && leaseUntil.After(*effectiveDeadline) {
			leaseUntil = *effectiveDeadline
		}
		return tx.Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND lease_token = ? AND status = ?",
			scope.TenantID, scope.ScopeID, cycleID, token, "running").Update("lease_until", leaseUntil).Error
	})
}

func (r *leadAnalysisCycleRepo) Release(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, retryAfter time.Duration) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || cycleID == "" || token == "" || retryAfter < 0 {
		return ErrLeadAnalysisLeaseLost
	}
	now := time.Now()
	result := leadAnalysisFenceAt(r.db.WithContext(ctx), scope, cycleID, token, now).Updates(map[string]any{"lease_until": now, "due_at": now.Add(retryAfter)})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrLeadAnalysisLeaseLost
	}
	return nil
}

func (r *leadAnalysisCycleRepo) ReleaseFailureAt(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, retryAfter time.Duration, firstFailureAt, blockDeadline *time.Time, failureReason string, now time.Time) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || cycleID == "" || token == "" || retryAfter < 0 || now.IsZero() {
		return ErrLeadAnalysisLeaseLost
	}
	updates := map[string]any{"lease_until": now, "due_at": now.Add(retryAfter), "updated_at": now}
	if firstFailureAt != nil {
		updates["first_failure_at"] = firstFailureAt
	}
	if blockDeadline != nil {
		updates["block_deadline"] = blockDeadline
	}
	if failureReason != "" {
		updates["failure_reason"] = failureReason
	}
	result := leadAnalysisFenceAt(r.db.WithContext(ctx), scope, cycleID, token, now).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrLeadAnalysisLeaseLost
	}
	return nil
}

func (r *leadAnalysisCycleRepo) Abandon(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token, reason string) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || cycleID == "" || token == "" {
		return ErrLeadAnalysisLeaseLost
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			return err
		}
		var cycle model.LeadAnalysisCycle
		if err := leadAnalysisFence(tx, scope, cycleID, token).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cycle).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrLeadAnalysisLeaseLost
			}
			return err
		}
		if scope.ActiveCycleID != cycleID {
			return ErrLeadAnalysisLeaseLost
		}
		if err := tx.Model(&model.LeadAnalysisCycle{}).
			Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, cycleID).
			Updates(map[string]any{
				"status":      "failed",
				"lease_token": "",
				"lease_until": time.Now(),
				"due_at":      time.Now(),
				"result_json": fmt.Sprintf(`{"abandoned_reason":%q}`, reason),
			}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.LeadAnalysisReceipt{}).
			Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ?", scope.TenantID, scope.ScopeID, cycleID, "frozen").
			Updates(map[string]any{"state": "pending", "cycle_id": ""}).Error; err != nil {
			return err
		}
		return tx.Model(&model.LeadAnalysisScope{}).
			Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
			Update("active_cycle_id", "").Error
	})
}

func (r *leadAnalysisCycleRepo) IsolateCycleByID(ctx context.Context, tenantID uint, cycleID, expectedToken, memberID, reasonCode, stage, checkpointJSON string, failureEvent *AgentWorkFailureEvent, now time.Time) (*model.AgentQualityReview, error) {
	if r == nil || r.db == nil || tenantID == 0 || cycleID == "" || now.IsZero() {
		return nil, ErrLeadAnalysisIdentity
	}
	if !tenant.IsSystemScope(ctx) {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid != tenantID {
			return nil, ErrLeadAnalysisIdentity
		}
	}
	if stage == "" {
		stage = model.AgentWorkStageAnalyse
	}
	if checkpointJSON != "" && !json.Valid([]byte(checkpointJSON)) {
		return nil, ErrLeadAnalysisIdentity
	}
	if reasonCode == "" {
		reasonCode = "isolated"
	}
	var isolatedReview *model.AgentQualityReview
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cycle model.LeadAnalysisCycle
		if err := tx.Where("tenant_id = ? AND cycle_id = ?", tenantID, cycleID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cycle).Error; err != nil {
			return err
		}
		if cycle.Status == "isolated" {
			if cycle.LeaseToken != "" && expectedToken != "" && cycle.LeaseToken != expectedToken {
				return ErrLeadAnalysisLeaseLost
			}
			return nil
		}
		if cycle.Status != "running" && cycle.Status != "effects_pending" {
			return nil
		}
		if expectedToken != "" && cycle.LeaseToken != expectedToken {
			return ErrLeadAnalysisLeaseLost
		}
		var scope model.LeadAnalysisScope
		if err := tx.Where("tenant_id = ? AND scope_id = ?", tenantID, cycle.ScopeID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			return err
		}
		review := &model.AgentQualityReview{TenantID: tenantID, WorkType: model.AgentWorkTypeLeadAnalysisCycle,
			WorkID: cycleID, MemberID: memberID, Stage: stage, ReasonCode: reasonCode,
			Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending,
			CheckpointJSON: checkpointJSON, Reason: reasonCode, InputDigest: leadAnalysisInputDigest(cycle)}
		if review.CheckpointJSON == "" {
			review.CheckpointJSON = "{}"
		}
		var preparedEvent *AgentWorkFailureEvent
		if failureEvent != nil {
			copied := *failureEvent
			copied.TenantID, copied.WorkType, copied.WorkID = tenantID, model.AgentWorkTypeLeadAnalysisCycle, cycleID
			if copied.MemberID == "" {
				copied.MemberID = memberID
			}
			if copied.Stage == "" {
				copied.Stage = stage
			}
			if copied.Now.IsZero() {
				copied.Now = now
			}
			if copied.BlockBudget <= 0 {
				copied.BlockBudget = 14 * time.Minute
			}
			if copied.ReasonCode == "" {
				copied.ReasonCode = reasonCode
			}
			if copied.InputDigest == "" {
				copied.InputDigest = review.InputDigest
			}
			preparedEvent = &copied
		}
		if existingFailure, findErr := findAgentWorkFailureTx(tx, tenantID, AgentWorkFailureEvent{TenantID: tenantID,
			WorkType: model.AgentWorkTypeLeadAnalysisCycle, WorkID: cycleID, MemberID: memberID, Stage: stage, Now: now}); findErr == nil && existingFailure != nil {
			if existingFailure.InputDigest != "" {
				review.InputDigest = strings.TrimSpace(existingFailure.InputDigest)
			}
			if existingFailure.StructureVersion != "" {
				review.StructureVersion = existingFailure.StructureVersion
			}
			if preparedEvent != nil && preparedEvent.InputDigest == "" {
				preparedEvent.InputDigest = strings.TrimSpace(existingFailure.InputDigest)
			}
		}
		_, failure, isolateErr := isolateAgentWorkFailureTx(tx, tenantID, model.AgentWorkTypeLeadAnalysisCycle,
			cycleID, memberID, stage, reasonCode, review.CheckpointJSON, preparedEvent, review, now)
		if isolateErr != nil {
			return isolateErr
		}
		storedReview := review
		if failure.ReviewID != 0 {
			var loaded model.AgentQualityReview
			if findReviewErr := tx.Where("tenant_id = ? AND id = ?", tenantID, failure.ReviewID).First(&loaded).Error; findReviewErr == nil {
				storedReview = &loaded
			}
		}
		updates := map[string]any{
			"status": "isolated", "lease_token": "", "lease_until": now, "due_at": now,
			"generation":     gorm.Expr("CASE WHEN generation < 1 THEN 2 ELSE generation + 1 END"),
			"failure_reason": reasonCode, "isolated_at": now, "updated_at": now,
		}
		if failure.FirstFailureAt != nil {
			updates["first_failure_at"] = failure.FirstFailureAt
		}
		if failure.BlockDeadline != nil {
			updates["block_deadline"] = failure.BlockDeadline
		}
		if err := tx.Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ? AND cycle_id = ?", tenantID, cycleID).Updates(updates).Error; err != nil {
			return err
		}
		if cycle.Status == "running" {
			if err := tx.Model(&model.LeadAnalysisReceipt{}).
				Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ?", tenantID, cycle.ScopeID, cycleID, "frozen").
				Updates(map[string]any{"state": "review", "cycle_id": ""}).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&model.LeadAnalysisScope{}).
			Where("tenant_id = ? AND scope_id = ? AND active_cycle_id = ?", tenantID, cycle.ScopeID, cycleID).
			Update("active_cycle_id", "").Error; err != nil {
			return err
		}
		isolatedReview = storedReview
		return nil
	})
	return isolatedReview, err
}

func leadAnalysisInputDigest(cycle model.LeadAnalysisCycle) string {
	digest := sha256.Sum256([]byte(cycle.SnapshotJSON + "\x00" + cycle.PolicyJSON))
	return hex.EncodeToString(digest[:])
}

func (r *leadAnalysisCycleRepo) Complete(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, judgement *model.LeadMiningJudgement, resultJSON string) error {
	return r.CompleteAt(ctx, identity, cycleID, token, judgement, resultJSON, time.Now())
}

func (r *leadAnalysisCycleRepo) CompleteAt(ctx context.Context, identity LeadAnalysisIdentity, cycleID, token string, judgement *model.LeadMiningJudgement, resultJSON string, now time.Time) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || judgement == nil || judgement.Degraded || !judgement.EvidenceComplete || !json.Valid([]byte(resultJSON)) || now.IsZero() {
		return ErrLeadAnalysisIdentity
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			return err
		}
		var cycle model.LeadAnalysisCycle
		if err := leadAnalysisFenceAt(tx, scope, cycleID, token, now).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cycle).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrLeadAnalysisLeaseLost
			}
			return err
		}
		if scope.ActiveCycleID != cycleID {
			return ErrLeadAnalysisLeaseLost
		}
		record := *judgement
		record.TenantID, record.JudgementID = scope.TenantID, cycle.CycleID
		if err := tx.Create(&record).Error; err != nil {
			return err
		}
		result := tx.Model(&model.LeadAnalysisReceipt{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ? AND hub_id IN ?", scope.TenantID, scope.ScopeID, cycleID, "frozen", []string(cycle.MessageIDs)).Update("state", "consumed")
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(cycle.MessageIDs)) {
			return fmt.Errorf("frozen receipt count changed")
		}
		status := "completed"
		if record.Matched && (record.PolicyVersion == 0 || record.Qualification == "qualified") {
			status = "effects_pending"
		}
		if record.PolicyVersion > 0 {
			if record.Qualification == "" || record.QualificationPartition == "" {
				return ErrLeadAnalysisIdentity
			}
			completedAt := time.Now()
			var frozenPolicy struct {
				AgentID uint `json:"agent_id"`
			}
			if err := json.Unmarshal([]byte(cycle.PolicyJSON), &frozenPolicy); err != nil || frozenPolicy.AgentID == 0 {
				return ErrLeadAnalysisIdentity
			}
			partition := record.QualificationPartition
			if partition != "fresh" && partition != "history" {
				return ErrLeadAnalysisIdentity
			}
			receipts := make([]model.AgentQualityReceipt, 0, len(cycle.MessageIDs))
			for _, rawHubID := range cycle.MessageIDs {
				hubID, parseErr := strconv.ParseUint(rawHubID, 10, 64)
				if parseErr != nil || hubID == 0 {
					return ErrLeadAnalysisIdentity
				}
				receipts = append(receipts, model.AgentQualityReceipt{TenantID: scope.TenantID, HubID: uint(hubID), Module: "lead",
					AccountID: scope.CanonicalAccountID, AgentID: frozenPolicy.AgentID, PolicyVersion: record.PolicyVersion,
					Eligibility: record.Qualification, Partition: partition, ResultCode: record.Qualification,
					FirstCompletedAt: &completedAt, EffectStatus: record.EffectStatus})
			}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}, {Name: "module"}},
				DoUpdates: clause.AssignmentColumns([]string{"policy_version", "eligibility", "partition", "result_code", "first_completed_at", "effect_status"})}).Create(&receipts).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&cycle).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Updates(map[string]any{"status": status, "result_json": resultJSON, "lease_token": "", "lease_until": time.Now()}).Error; err != nil {
			return err
		}
		return tx.Model(&scope).Where("tenant_id = ?", scope.TenantID).Update("active_cycle_id", "").Error
	})
}
