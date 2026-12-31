package repository

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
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
	GroupCode          string
	Namespace          string
	AccountID          string
	IsGroup            bool
	ConversationID     string
	Module             string
	SubjectStream      bool
	SenderID           string
	Partition          string
	PolicyVersion      uint
	BatchThreshold     int
}

type LeadAnalysisCycleRepository interface {
	Register(ctx context.Context, identity LeadAnalysisIdentity, hubID int64) error
	RegisterWithPolicy(ctx context.Context, identity LeadAnalysisIdentity, hubID int64, policyJSON string) error
	Claim(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string) (*model.LeadAnalysisCycle, error)
	ClaimAt(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string, now time.Time) (*model.LeadAnalysisCycle, error)
	RecoveryDue(ctx context.Context, limit int) ([]model.MessageHub, error)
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
	UpdateJudgementClueID(ctx context.Context, identity LeadAnalysisIdentity, cycleID, clueID string) error
	ExpireStalePendingReceipts(ctx context.Context, olderThan time.Time) (int64, error)
}

type leadAnalysisCycleRepo struct {
	db    *gorm.DB
	clock func() time.Time
}

func NewLeadAnalysisCycleRepository() LeadAnalysisCycleRepository {
	return NewLeadAnalysisCycleRepositoryWithDB(_db.GetDB())
}
func NewLeadAnalysisCycleRepositoryWithDB(db *gorm.DB) LeadAnalysisCycleRepository {
	return &leadAnalysisCycleRepo{db: db, clock: time.Now}
}
func NewLeadAnalysisCycleRepositoryWithClock(db *gorm.DB, clock func() time.Time) *leadAnalysisCycleRepo {
	if clock == nil {
		clock = time.Now
	}
	return &leadAnalysisCycleRepo{db: db, clock: clock}
}

func (r *leadAnalysisCycleRepo) now() time.Time {
	if r != nil && r.clock != nil {
		return r.clock()
	}
	return time.Now()
}

func leadConversationScopeID(tid uint, platform string, canonicalAccountID uint, isGroup bool, conversationID, module string) (string, error) {
	encoded, err := json.Marshal([]any{tid, platform, canonicalAccountID, isGroup, conversationID, module})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func leadLengthEncodedTupleDigest(values ...string) string {
	hash := sha256.New()
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(values)))
	hash.Write(size[:])
	for _, value := range values {
		binary.BigEndian.PutUint32(size[:], uint32(len(value)))
		hash.Write(size[:])
		hash.Write([]byte(value))
	}
	return hex.EncodeToString(hash.Sum(nil))
}

type LeadSubjectStreamTuple struct {
	TenantID           uint
	GroupCode          string
	CanonicalAccountID uint
	Module             string
	IsGroup            bool
	ConversationID     string
	SenderID           string
	Partition          string
}

func LeadSubjectStreamScopeID(tuple LeadSubjectStreamTuple) string {
	groupFlag := "private"
	if tuple.IsGroup {
		groupFlag = "group"
	}
	return leadLengthEncodedTupleDigest("lead-subject-stream-v1", strconv.FormatUint(uint64(tuple.TenantID), 10), tuple.GroupCode,
		strconv.FormatUint(uint64(tuple.CanonicalAccountID), 10), tuple.Module, groupFlag, tuple.ConversationID, tuple.SenderID, tuple.Partition)
}

func leadAnalysisScope(ctx context.Context, identity LeadAnalysisIdentity) (model.LeadAnalysisScope, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || identity.CanonicalAccountID == 0 || identity.GroupCode == "" ||
		identity.AccountID == "" || identity.ConversationID == "" || (identity.Namespace != "channel" && identity.Namespace != "platform") ||
		(identity.Module != "lead" && identity.Module != "reply") {
		return model.LeadAnalysisScope{}, ErrLeadAnalysisIdentity
	}
	identity.GroupCode = storedGroupCode(identity.GroupCode)
	conversationScopeID, err := leadConversationScopeID(tid, identity.GroupCode, identity.CanonicalAccountID, identity.IsGroup, identity.ConversationID, identity.Module)
	if err != nil {
		return model.LeadAnalysisScope{}, err
	}
	scopeID := conversationScopeID
	scope := model.LeadAnalysisScope{ScopeID: scopeID, TenantID: tid, CanonicalAccountID: identity.CanonicalAccountID,
		GroupCode: identity.GroupCode, Module: identity.Module, IsGroup: identity.IsGroup, ConversationID: identity.ConversationID,
		ConversationScopeID: conversationScopeID}
	if identity.Module == "lead" && identity.SubjectStream {
		if strings.TrimSpace(identity.SenderID) == "" || strings.TrimSpace(identity.SenderID) != identity.SenderID ||
			(identity.Partition != "fresh" && identity.Partition != "history") {
			return model.LeadAnalysisScope{}, ErrLeadAnalysisIdentity
		}
		scope.ScopeID = LeadSubjectStreamScopeID(LeadSubjectStreamTuple{TenantID: tid, GroupCode: identity.GroupCode,
			CanonicalAccountID: identity.CanonicalAccountID, Module: identity.Module, IsGroup: identity.IsGroup,
			ConversationID: identity.ConversationID, SenderID: identity.SenderID, Partition: identity.Partition})
		scope.SenderID, scope.Partition = identity.SenderID, identity.Partition
	}
	return scope, nil
}

func (r *leadAnalysisCycleRepo) Register(ctx context.Context, identity LeadAnalysisIdentity, hubID int64) error {
	return r.RegisterWithPolicy(ctx, identity, hubID, "")
}

func (r *leadAnalysisCycleRepo) RegisterWithPolicy(ctx context.Context, identity LeadAnalysisIdentity, hubID int64, policyJSON string) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if hubID <= 0 || r == nil || r.db == nil {
		return ErrLeadAnalysisIdentity
	}
	if policyJSON == "" {
		policyJSON = "{}"
	}
	if !json.Valid([]byte(policyJSON)) {
		return ErrLeadAnalysisIdentity
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var hub model.MessageHub
		if err := tx.Scopes(groupCodeScope(identity.GroupCode)).Where("tenant_id = ? AND id = ? AND account_id = ? AND is_group = ?", scope.TenantID, hubID, identity.AccountID, identity.IsGroup).Take(&hub).Error; err != nil {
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
		if identity.SubjectStream && hub.SenderID != identity.SenderID {
			return ErrLeadAnalysisIdentity
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&scope).Error; err != nil {
			return err
		}
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			return err
		}
		if scope.ConversationScopeID != "" && scope.ConversationScopeID != scope.ConversationID && identity.SubjectStream {
			expectedConversationScopeID, keyErr := leadConversationScopeID(scope.TenantID, scope.GroupCode, scope.CanonicalAccountID, scope.IsGroup, scope.ConversationID, scope.Module)
			if keyErr != nil || scope.ConversationScopeID != expectedConversationScopeID || scope.SenderID != identity.SenderID || scope.Partition != identity.Partition {
				return ErrLeadAnalysisIdentity
			}
		}
		receivedAt := hub.CreatedAt
		if receivedAt.IsZero() {
			receivedAt = r.now()
		}
		state := "pending"
		if identity.SubjectStream && int64(hub.ID) <= scope.CommittedHubID {
			state = "review"
		}
		threshold := identity.BatchThreshold
		if threshold < 1 {
			threshold = 3
			if !hub.IsGroup {
				threshold = 2
			}
		}
		partition := ""
		if identity.SubjectStream {
			partition = identity.Partition
		}
		receipt := model.LeadAnalysisReceipt{TenantID: scope.TenantID, HubID: hubID, Module: identity.Module, ScopeID: scope.ScopeID,
			State: state, ReceivedAt: receivedAt, Partition: partition, PolicyVersion: identity.PolicyVersion,
			BatchThreshold: threshold, PolicyJSON: policyJSON, ResultCode: ""}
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
	return r.ClaimAt(ctx, identity, threshold, lease, policyJSON, r.now())
}

func (r *leadAnalysisCycleRepo) ClaimAt(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string, now time.Time) (*model.LeadAnalysisCycle, error) {
	if identity.SubjectStream {
		return r.claimSubjectStreamAt(ctx, identity, threshold, lease, policyJSON, now)
	}
	return r.claimLegacyAt(ctx, identity, threshold, lease, policyJSON, now)
}

func (r *leadAnalysisCycleRepo) claimSubjectStreamAt(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string, now time.Time) (*model.LeadAnalysisCycle, error) {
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
					if err := tx.Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, cycle.CycleID).
						Updates(map[string]any{"status": "failed", "lease_token": "", "lease_until": now, "due_at": now,
							"failure_reason": "cycle_abandoned_max_age", "first_failure_at": now,
							"result_json": fmt.Sprintf(`{"abandoned_reason":"cycle exceeded max age %s","created_at":%q,"message_count":%d}`, leadCycleMaxAge, cycle.CreatedAt.UTC().Format(time.RFC3339), len(cycle.MessageIDs))}).Error; err != nil {
						return err
					}
					if err := tx.Model(&model.LeadAnalysisReceipt{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ?", scope.TenantID, scope.ScopeID, cycle.CycleID, "frozen").
						Updates(map[string]any{"state": "pending", "cycle_id": ""}).Error; err != nil {
						return err
					}
					if err := tx.Model(&model.LeadAnalysisScope{}).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Update("active_cycle_id", "").Error; err != nil {
						return err
					}
					_ = r.releaseCycleSlotTx(tx, &cycle)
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
		rows, err := leadPendingRowsTx(tx, scope.TenantID, scope.ScopeID, 1001)
		if err != nil {
			return err
		}
		candidates, trigger, deadline, _, runnable := leadBatchFromPending(rows, now, AgentSchedulerLeadWindow, threshold)
		if !runnable || len(candidates) == 0 {
			return nil
		}
		cycle, err := r.freezeLeadCycleTx(tx, scope, identity, candidates, now, lease, trigger, deadline, policyJSON, nil, supersededFailedCycleID)
		if err != nil {
			return err
		}
		out = cycle
		return nil
	})
	return out, err
}

func (r *leadAnalysisCycleRepo) claimLegacyAt(ctx context.Context, identity LeadAnalysisIdentity, threshold int, lease time.Duration, policyJSON string, now time.Time) (*model.LeadAnalysisCycle, error) {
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
							"status":           "failed",
							"lease_token":      "",
							"lease_until":      now,
							"due_at":           now,
							"failure_reason":   "cycle_abandoned_max_age",
							"first_failure_at": now,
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
		q := tx.Model(&model.MessageHub{}).Scopes(groupCodeScope(identity.GroupCode)).Where("tenant_id = ? AND account_id = ? AND is_group = ?", scope.TenantID, identity.AccountID, identity.IsGroup)
		if identity.IsGroup {
			q = q.Where("group_id = ?", identity.ConversationID).
				Where("(visibility = ? OR audience_json @> jsonb_build_array(group_id))", model.VisibilityPublic)
		} else {
			q = q.Where("conversation_id = ?", identity.ConversationID)
		}
		return q.Where("extra::jsonb ->> 'account_namespace' = ?", identity.Namespace).
			Where("visibility IN ?", []string{model.VisibilityPublic, model.VisibilityMember, model.VisibilityPrivate}).
			Where("sender_id <> '' AND sender_id = btrim(sender_id) AND sender_id !~ '[[:cntrl:]]'")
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
	frozenSet := make(map[uint]bool, len(ids))
	for _, raw := range ids {
		var id uint
		if _, err := fmt.Sscan(raw, &id); err == nil {
			frozenSet[id] = true
		}
	}
	backgroundIDs := make(model.JSONStrings, 0, len(rows))
	for _, row := range rows {
		if !frozenSet[row.ID] {
			backgroundIDs = append(backgroundIDs, strconv.FormatUint(uint64(row.ID), 10))
		}
	}
	return &model.LeadAnalysisSnapshot{Messages: rows, CycleMessageIDs: append(model.JSONStrings(nil), ids...), BackgroundMessageIDs: backgroundIDs, FrozenAt: time.Now()}, nil
}

const leadRecoveryWindow = 7 * 24 * time.Hour

const leadMissingReceiptLookback = 24 * time.Hour

type leadRecoveryFilter struct {
	tenantID   uint
	afterHubID uint
	throughHub uint
	hasThrough bool
	limit      int
	ascending  bool
}

func (r *leadAnalysisCycleRepo) Recoverable(ctx context.Context, limit int) ([]model.MessageHub, error) {
	return r.RecoverableAfter(ctx, 0, limit)
}

func (r *leadAnalysisCycleRepo) recoveryHubQuery(query *gorm.DB, filter leadRecoveryFilter, now time.Time) *gorm.DB {
	query = query.Where("message_hub.direction = 'inbound' AND message_hub.is_ai_reply = false").
		Where("(message_hub.extra::jsonb ->> 'analysis_eligible') = 'true'").
		Where("message_hub.sender_id <> '' AND message_hub.sender_id = btrim(message_hub.sender_id) AND message_hub.sender_id !~ '[[:cntrl:]]'").
		Where("message_hub.created_at >= ?", now.Add(-leadRecoveryWindow))
	if filter.tenantID > 0 {
		query = query.Where("message_hub.tenant_id = ?", filter.tenantID)
	} else {
		query = query.Where("message_hub.tenant_id > 0")
	}
	if filter.afterHubID > 0 {
		query = query.Where("message_hub.id > ?", filter.afterHubID)
	}
	if filter.hasThrough {
		query = query.Where("message_hub.id <= ?", filter.throughHub)
	}
	return query
}

type leadRecoveryReceiptRef struct {
	TenantID       uint
	HubID          int64
	ScopeID        string
	BatchThreshold int
}

func (r *leadAnalysisCycleRepo) recoveryPendingBranch(ctx context.Context, filter leadRecoveryFilter, now time.Time) (*gorm.DB, error) {
	refQuery := r.db.WithContext(ctx).Table("lead_analysis_receipts").
		Select("tenant_id, hub_id, scope_id, batch_threshold").
		Where("module = 'lead' AND state = 'pending' AND cycle_id = ''")
	if filter.tenantID > 0 {
		refQuery = refQuery.Where("tenant_id = ?", filter.tenantID)
	}
	var refs []leadRecoveryReceiptRef
	if err := refQuery.Scan(&refs).Error; err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		return nil, nil
	}
	scopePending := map[string]int{}
	scopeThreshold := map[string]int{}
	for _, ref := range refs {
		key := fmt.Sprintf("%d:%s", ref.TenantID, ref.ScopeID)
		scopePending[key]++
		threshold := ref.BatchThreshold
		if threshold < 1 {
			threshold = 1
		}
		if current, ok := scopeThreshold[key]; !ok || threshold < current {
			scopeThreshold[key] = threshold
		}
	}
	ready := make([]leadRecoveryReceiptRef, 0, len(refs))
	for _, ref := range refs {
		key := fmt.Sprintf("%d:%s", ref.TenantID, ref.ScopeID)
		if scopePending[key] < scopeThreshold[key] {
			continue
		}
		if filter.afterHubID > 0 && ref.HubID <= int64(filter.afterHubID) {
			continue
		}
		if filter.hasThrough && ref.HubID > int64(filter.throughHub) {
			continue
		}
		ready = append(ready, ref)
	}
	if len(ready) == 0 {
		return nil, nil
	}
	sort.Slice(ready, func(i, j int) bool {
		if filter.ascending {
			return ready[i].HubID < ready[j].HubID
		}
		return ready[i].HubID > ready[j].HubID
	})
	if len(ready) > 10000 {
		ready = ready[:10000]
	}
	placeholders := make([]string, len(ready))
	args := make([]any, 0, len(ready)*2)
	for i, ref := range ready {
		placeholders[i] = "(?, ?)"
		args = append(args, ref.TenantID, ref.HubID)
	}
	query := r.db.WithContext(ctx).Model(&model.MessageHub{}).Select("message_hub.*").
		Where("(message_hub.tenant_id, message_hub.id) IN ("+strings.Join(placeholders, ", ")+")", args...)
	return r.recoveryHubQuery(query, filter, now), nil
}

func (r *leadAnalysisCycleRepo) recoveryCycleBranch(ctx context.Context, filter leadRecoveryFilter, now time.Time) *gorm.DB {
	query := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Select("message_hub.*").
		Joins("JOIN lead_analysis_receipts AS r ON r.tenant_id = message_hub.tenant_id AND r.hub_id = message_hub.id").
		Joins("JOIN lead_analysis_cycles AS c ON c.tenant_id = r.tenant_id AND c.cycle_id = r.cycle_id").
		Where("r.module = 'lead' AND c.status IN ('running', 'effects_pending')").
		Where("((c.status = 'running' AND c.lease_until <= ? AND c.due_at <= ?) OR c.status = 'effects_pending')", now, now)
	return r.recoveryHubQuery(query, filter, now)
}

func (r *leadAnalysisCycleRepo) recoveryMissingBranch(ctx context.Context, filter leadRecoveryFilter, now time.Time) *gorm.DB {
	query := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Select("message_hub.*").
		Where("NOT EXISTS (SELECT 1 FROM lead_analysis_receipts AS r WHERE r.tenant_id = message_hub.tenant_id AND r.hub_id = message_hub.id AND r.module = 'lead')").
		Where("message_hub.created_at >= ?", now.Add(-leadMissingReceiptLookback))
	return r.recoveryHubQuery(query, filter, now)
}

func (r *leadAnalysisCycleRepo) recoveryBranches(ctx context.Context, filter leadRecoveryFilter, now time.Time) ([]*gorm.DB, error) {
	pending, err := r.recoveryPendingBranch(ctx, filter, now)
	if err != nil {
		return nil, err
	}
	branches := make([]*gorm.DB, 0, 3)
	if pending != nil {
		branches = append(branches, pending)
	}
	branches = append(branches, r.recoveryCycleBranch(ctx, filter, now), r.recoveryMissingBranch(ctx, filter, now))
	return branches, nil
}

func mergeRecoveryRows(groups [][]model.MessageHub, ascending bool, limit int) []model.MessageHub {
	seen := map[uint]bool{}
	merged := make([]model.MessageHub, 0, limit)
	for _, group := range groups {
		for _, row := range group {
			if seen[row.ID] {
				continue
			}
			seen[row.ID] = true
			merged = append(merged, row)
		}
	}
	sort.Slice(merged, func(i, j int) bool {
		if ascending {
			return merged[i].ID < merged[j].ID
		}
		return merged[i].ID > merged[j].ID
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return merged
}

func (r *leadAnalysisCycleRepo) recoveryRows(ctx context.Context, filter leadRecoveryFilter) ([]model.MessageHub, error) {
	now := r.now()
	order := "message_hub.id DESC"
	if filter.ascending {
		order = "message_hub.id ASC"
	}
	branches, err := r.recoveryBranches(ctx, filter, now)
	if err != nil {
		return nil, err
	}
	groups := make([][]model.MessageHub, 0, len(branches))
	for _, branch := range branches {
		var rows []model.MessageHub
		if err := branch.Order(order).Limit(filter.limit).Find(&rows).Error; err != nil {
			return nil, err
		}
		groups = append(groups, rows)
	}
	return mergeRecoveryRows(groups, filter.ascending, filter.limit), nil
}

func (r *leadAnalysisCycleRepo) RecoveryTenants(ctx context.Context, afterTenantID uint, limit int) ([]uint, error) {
	if !tenant.IsSystemScope(ctx) || r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	filter := leadRecoveryFilter{limit: limit, ascending: true}
	now := r.now()
	seen := map[uint]bool{}
	ids := make([]uint, 0, limit)
	branches, err := r.recoveryBranches(ctx, filter, now)
	if err != nil {
		return nil, err
	}
	for _, branch := range branches {
		var branchIDs []uint
		if err := branch.Where("message_hub.tenant_id > ?", afterTenantID).
			Distinct("message_hub.tenant_id").Order("message_hub.tenant_id ASC").Limit(limit).
			Pluck("message_hub.tenant_id", &branchIDs).Error; err != nil {
			return nil, err
		}
		for _, id := range branchIDs {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

func (r *leadAnalysisCycleRepo) RecoverableAfter(ctx context.Context, afterHubID uint, limit int) ([]model.MessageHub, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	return r.recoveryRows(ctx, leadRecoveryFilter{tenantID: tid, afterHubID: afterHubID, limit: limit, ascending: true})
}

func (r *leadAnalysisCycleRepo) RecoveryCeiling(ctx context.Context) (uint, error) {
	if !tenant.IsSystemScope(ctx) || r == nil || r.db == nil {
		return 0, ErrLeadAnalysisIdentity
	}
	var ceiling uint
	err := r.db.WithContext(ctx).Model(&model.MessageHub{}).Where("tenant_id > ?", 0).
		Select("COALESCE(MAX(id), 0)").Scan(&ceiling).Error
	return ceiling, err
}

func (r *leadAnalysisCycleRepo) RecoveryPage(ctx context.Context, afterHubID, throughHubID uint, limit int) ([]model.MessageHub, error) {
	if !tenant.IsSystemScope(ctx) || r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	return r.recoveryRows(ctx, leadRecoveryFilter{afterHubID: afterHubID, throughHub: throughHubID, hasThrough: true, limit: limit, ascending: true})
}

func (r *leadAnalysisCycleRepo) RecoveryLatest(ctx context.Context, limit int) ([]model.MessageHub, error) {
	if !tenant.IsSystemScope(ctx) || r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	return r.recoveryRows(ctx, leadRecoveryFilter{limit: limit})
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
		return tx.Create(&model.LeadAnalysisEffect{TenantID: scope.TenantID, CycleID: cycleID, Name: name, CompletedAt: r.now()}).Error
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
		updates := map[string]any{
			"status": "completed", "failure_reason": "", "first_failure_at": nil, "block_deadline": nil,
		}
		return tx.Model(&cycle).Where("tenant_id = ?", scope.TenantID).Updates(updates).Error
	})
}

func leadAnalysisFenceAt(tx *gorm.DB, scope model.LeadAnalysisScope, cycleID, token string, now time.Time) *gorm.DB {
	return tx.Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND lease_token = ? AND status = ? AND lease_until > ?", scope.TenantID, scope.ScopeID, cycleID, token, "running", now)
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
		result := tx.Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND lease_token = ? AND status = ?",
			scope.TenantID, scope.ScopeID, cycleID, token, "running").Update("lease_until", leaseUntil)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrLeadAnalysisLeaseLost
		}
		if cycle.SlotToken != "" && cycle.SlotNo > 0 {
			slotResult := tx.Model(&model.AgentSchedulerSlot{}).
				Where("module = ? AND slot_no = ? AND lease_token = ?", "lead", cycle.SlotNo, cycle.SlotToken).
				Update("lease_until", leaseUntil)
			if slotResult.Error != nil {
				return slotResult.Error
			}
			if slotResult.RowsAffected != 1 {
				return ErrAgentSchedulerLeaseLost
			}
		}
		return nil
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
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := r.now()
		result := leadAnalysisFenceAt(tx, scope, cycleID, token, now).Updates(map[string]any{"lease_until": now, "due_at": now.Add(retryAfter)})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrLeadAnalysisLeaseLost
		}
		var cycle model.LeadAnalysisCycle
		if err := tx.Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, cycleID).Take(&cycle).Error; err != nil {
			return err
		}
		return r.releaseCycleSlotTx(tx, &cycle)
	})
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
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := leadAnalysisFenceAt(tx, scope, cycleID, token, now).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrLeadAnalysisLeaseLost
		}
		var cycle model.LeadAnalysisCycle
		if err := tx.Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, cycleID).Take(&cycle).Error; err != nil {
			return err
		}
		return r.releaseCycleSlotTx(tx, &cycle)
	})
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
		if err := leadAnalysisFenceAt(tx, scope, cycleID, token, r.now()).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cycle).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrLeadAnalysisLeaseLost
			}
			return err
		}
		if scope.ActiveCycleID != cycleID {
			return ErrLeadAnalysisLeaseLost
		}
		failureReason := strings.TrimSpace(reason)
		if failureReason == "" {
			failureReason = "cycle_abandoned"
		}
		if err := tx.Model(&model.LeadAnalysisCycle{}).
			Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, cycleID).
			Updates(map[string]any{
				"status":           "failed",
				"lease_token":      "",
				"lease_until":      r.now(),
				"due_at":           r.now(),
				"failure_reason":   failureReason,
				"first_failure_at": r.now(),
				"result_json":      fmt.Sprintf(`{"abandoned_reason":%q}`, reason),
			}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.LeadAnalysisReceipt{}).
			Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ?", scope.TenantID, scope.ScopeID, cycleID, "frozen").
			Updates(map[string]any{"state": "pending", "cycle_id": ""}).Error; err != nil {
			return err
		}
		if err := r.releaseCycleSlotTx(tx, &cycle); err != nil {
			return err
		}
		return tx.Model(&model.LeadAnalysisScope{}).
			Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
			Update("active_cycle_id", "").Error
	})
}

func (r *leadAnalysisCycleRepo) ExpireStalePendingReceipts(ctx context.Context, olderThan time.Time) (int64, error) {
	if r == nil || r.db == nil || olderThan.IsZero() {
		return 0, ErrLeadAnalysisIdentity
	}
	query := r.db.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).
		Where("module = ? AND state = ? AND cycle_id = ? AND received_at < ?", "lead", "pending", "", olderThan)
	if !tenant.IsSystemScope(ctx) {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid == 0 {
			return 0, ErrLeadAnalysisIdentity
		}
		query = query.Where("tenant_id = ?", tid)
	}
	result := query.Updates(map[string]any{"state": "review", "result_code": "pending_expired"})
	return result.RowsAffected, result.Error
}

func (r *leadAnalysisCycleRepo) UpdateJudgementClueID(ctx context.Context, identity LeadAnalysisIdentity, cycleID, clueID string) error {
	scope, err := leadAnalysisScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || strings.TrimSpace(cycleID) == "" || strings.TrimSpace(clueID) == "" {
		return ErrLeadAnalysisIdentity
	}
	db := r.db
	if tx, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok && tx != nil {
		db = tx
	}
	result := db.WithContext(ctx).Model(&model.LeadMiningJudgement{}).
		Where("tenant_id = ? AND judgement_id = ?", scope.TenantID, cycleID).
		Update("clue_id", strings.TrimSpace(clueID))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		var existing model.LeadMiningJudgement
		if err := db.WithContext(ctx).Where("tenant_id = ? AND judgement_id = ?", scope.TenantID, cycleID).Take(&existing).Error; err != nil {
			return err
		}
		if existing.ClueID != strings.TrimSpace(clueID) {
			return ErrLeadAnalysisIdentity
		}
	}
	return nil
}

func parseLeadSubjectMembers(cycle model.LeadAnalysisCycle, resultJSON string) (map[uint]string, bool, error) {
	var envelope struct {
		Members []model.LeadSubjectMemberOutcome `json:"members"`
	}
	if err := json.Unmarshal([]byte(resultJSON), &envelope); err != nil {
		return nil, false, ErrLeadAnalysisIdentity
	}
	used := cycle.Partition != "" || len(envelope.Members) > 0
	if !used {
		return nil, false, nil
	}
	frozen := make(map[uint]bool, len(cycle.MessageIDs))
	for _, raw := range cycle.MessageIDs {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			return nil, true, ErrLeadAnalysisIdentity
		}
		frozen[uint(parsed)] = true
	}
	if len(envelope.Members) != len(frozen) {
		return nil, true, ErrLeadAnalysisIdentity
	}
	outcomes := make(map[uint]string, len(envelope.Members))
	evidenceOwners := map[uint]uint{}
	for _, member := range envelope.Members {
		if member.HubID == 0 || !frozen[member.HubID] || outcomes[member.HubID] != "" {
			return nil, true, ErrLeadAnalysisIdentity
		}
		if member.Outcome != "evidence" && member.Outcome != "miss" && member.Outcome != "review" {
			return nil, true, ErrLeadAnalysisIdentity
		}
		if member.Outcome == "evidence" {
			for _, evidenceID := range member.EvidenceHubIDs {
				if evidenceID != 0 && !frozen[evidenceID] {
					return nil, true, ErrLeadAnalysisIdentity
				}
				if evidenceID != 0 {
					if owner, exists := evidenceOwners[evidenceID]; exists && owner != member.HubID {
						return nil, true, ErrLeadAnalysisIdentity
					}
					evidenceOwners[evidenceID] = member.HubID
				}
			}
		}
		outcomes[member.HubID] = member.Outcome
	}
	if len(outcomes) != len(frozen) {
		return nil, true, ErrLeadAnalysisIdentity
	}
	return outcomes, true, nil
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
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return tx.Model(&model.AgentWorkFailure{}).
					Where("tenant_id = ? AND work_type = ? AND work_id = ? AND status = ?",
						tenantID, model.AgentWorkTypeLeadAnalysisCycle, cycleID, model.AgentWorkFailureStatusActive).
					Updates(map[string]any{"status": model.AgentWorkFailureStatusResolved, "parse_failures": 0,
						"tool_failures": 0, "next_attempt_at": nil, "updated_at": now}).Error
			}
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
	return r.CompleteAt(ctx, identity, cycleID, token, judgement, resultJSON, r.now())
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
		outcomes, subjectStream, err := parseLeadSubjectMembers(cycle, resultJSON)
		if err != nil {
			return err
		}
		record := *judgement
		record.TenantID, record.JudgementID = scope.TenantID, cycle.CycleID
		hasReview, hasEvidence := false, false
		if subjectStream {
			for _, outcome := range outcomes {
				if outcome == "review" {
					hasReview = true
				}
				if outcome == "evidence" {
					hasEvidence = true
				}
			}
			if cycle.Partition == "history" || hasReview || !hasEvidence {
				record.Qualification, record.EffectStatus = "review", "none"
				if cycle.Partition == "history" {
					record.QualificationPartition = "history"
				} else if record.QualificationPartition == "" {
					record.QualificationPartition = cycle.Partition
				}
			}
		}
		if err := tx.Create(&record).Error; err != nil {
			return err
		}
		status := "completed"
		if record.Matched && (record.PolicyVersion == 0 || record.Qualification == "qualified") && !hasReview && cycle.Partition != "history" && (!subjectStream || hasEvidence) {
			status = "effects_pending"
		}
		completedAt := now
		if subjectStream {
			groups := map[string][]uint{}
			for hubID, outcome := range outcomes {
				groups[outcome] = append(groups[outcome], hubID)
			}
			totalUpdated := int64(0)
			for outcome, ids := range groups {
				state := "consumed"
				if outcome == "review" {
					state = "review"
				}
				result := tx.Model(&model.LeadAnalysisReceipt{}).
					Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ? AND hub_id IN ?", scope.TenantID, scope.ScopeID, cycleID, "frozen", ids).
					Updates(map[string]any{"state": state, "result_code": outcome})
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected != int64(len(ids)) {
					return fmt.Errorf("frozen receipt count changed for outcome %s", outcome)
				}
				totalUpdated += result.RowsAffected
			}
			if totalUpdated != int64(len(cycle.MessageIDs)) {
				return fmt.Errorf("frozen receipt count changed")
			}
		} else {
			result := tx.Model(&model.LeadAnalysisReceipt{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ? AND state = ? AND hub_id IN ?", scope.TenantID, scope.ScopeID, cycleID, "frozen", []string(cycle.MessageIDs)).Update("state", "consumed")
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(cycle.MessageIDs)) {
				return fmt.Errorf("frozen receipt count changed")
			}
		}
		if record.PolicyVersion > 0 {
			if record.Qualification == "" || record.QualificationPartition == "" {
				return ErrLeadAnalysisIdentity
			}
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
				resultCode := record.Qualification
				if subjectStream && outcomes[uint(hubID)] != "" {
					resultCode = outcomes[uint(hubID)]
				}
				receipts = append(receipts, model.AgentQualityReceipt{TenantID: scope.TenantID, HubID: uint(hubID), Module: "lead",
					AccountID: scope.CanonicalAccountID, AgentID: frozenPolicy.AgentID, PolicyVersion: record.PolicyVersion,
					Eligibility: record.Qualification, Partition: partition, ResultCode: resultCode,
					FirstCompletedAt: &completedAt, EffectStatus: record.EffectStatus})
			}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}, {Name: "module"}},
				DoUpdates: clause.AssignmentColumns([]string{"policy_version", "eligibility", "partition", "result_code", "first_completed_at", "effect_status"})}).Create(&receipts).Error; err != nil {
				return err
			}
		}
		var maxHubID int64
		for _, rawHubID := range cycle.MessageIDs {
			if parsed, parseErr := strconv.ParseInt(rawHubID, 10, 64); parseErr == nil && parsed > maxHubID {
				maxHubID = parsed
			}
		}
		if err := tx.Model(&cycle).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Updates(map[string]any{
			"status": status, "result_json": resultJSON, "lease_token": "", "lease_until": now, "analyzed_at": completedAt,
			"failure_reason": "", "first_failure_at": nil, "block_deadline": nil,
		}).Error; err != nil {
			return err
		}
		if err := r.releaseCycleSlotTx(tx, &cycle); err != nil {
			return err
		}
		scopeUpdates := map[string]any{"active_cycle_id": ""}
		if subjectStream && maxHubID > scope.CommittedHubID {
			scopeUpdates["committed_hub_id"] = maxHubID
		}
		return tx.Model(&model.LeadAnalysisScope{}).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Updates(scopeUpdates).Error
	})
}

func (r *leadAnalysisCycleRepo) RecoveryDue(ctx context.Context, limit int) ([]model.MessageHub, error) {
	if r == nil || r.db == nil || limit < 1 || limit > 1000 {
		return nil, ErrLeadAnalysisIdentity
	}
	now := r.now()
	query := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Joins("JOIN (SELECT DISTINCT ON (r.tenant_id, r.scope_id) r.tenant_id, r.hub_id FROM lead_analysis_receipts r JOIN lead_analysis_scopes s ON s.tenant_id = r.tenant_id AND s.scope_id = r.scope_id WHERE r.module = ? AND r.state = ? AND r.cycle_id = ? AND s.active_cycle_id = ? AND s.partition <> '' AND r.received_at <= ? ORDER BY r.tenant_id, r.scope_id, r.received_at ASC, r.hub_id ASC) due ON due.tenant_id = message_hub.tenant_id AND due.hub_id = message_hub.id", "lead", "pending", "", "", now.Add(-AgentSchedulerLeadWindow)).
		Select("message_hub.*").Order("message_hub.id ASC").Limit(limit)
	if !tenant.IsSystemScope(ctx) {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid == 0 {
			return nil, ErrLeadAnalysisIdentity
		}
		query = query.Where("message_hub.tenant_id = ?", tid)
	}
	var rows []model.MessageHub
	err := query.Find(&rows).Error
	return rows, err
}
