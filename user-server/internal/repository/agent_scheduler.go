package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	AgentSchedulerLeadWindow    = 180 * time.Second
	AgentSchedulerQuotaInterval = 5
	AgentSchedulerRotationScope = "__rotation__"
	AgentSchedulerDefaultSlots  = 4
)

var ErrAgentSchedulerLeaseLost = errors.New("agent scheduler slot lease lost")

var errAgentSchedulerRollback = errors.New("agent scheduler claim rolled back")

type LeadSchedulerClaimRequest struct {
	Module         string
	Threshold      int
	Window         time.Duration
	Lease          time.Duration
	ResourceScope  string
	SlotCount      int
	Owner          string
	PolicyJSON     string
	FallbackPolicy bool
}

type LeadSubjectClaim struct {
	Cycle     *model.LeadAnalysisCycle
	Identity  LeadAnalysisIdentity
	Partition string
	Borrowed  bool
	Trigger   string
	Slot      model.AgentSchedulerSlot
}

type AgentSchedulerSlotRepository interface {
	AcquireSlot(ctx context.Context, module, resourceScope, owner string, slotCount int, lease time.Duration) (*model.AgentSchedulerSlot, error)
	RenewSlot(ctx context.Context, module, resourceScope string, slotNo int, token string, lease time.Duration) error
	ReleaseSlot(ctx context.Context, module, resourceScope string, slotNo int, token string) error
	RotationState(ctx context.Context, module string) (model.AgentSchedulerSlot, error)
}

type scheduledStream struct {
	scope         model.LeadAnalysisScope
	rows          []model.LeadAnalysisReceipt
	trigger       string
	deadline      time.Time
	threshold     int
	retryCycle    *model.LeadAnalysisCycle
	firstReceived time.Time
	firstHubID    uint
}

func (r *leadAnalysisCycleRepo) schedulerNow() time.Time {
	if r != nil && r.clock != nil {
		return r.clock()
	}
	return time.Now()
}

func (r *leadAnalysisCycleRepo) ensureRotationTx(tx *gorm.DB, module string) (model.AgentSchedulerSlot, error) {
	row := model.AgentSchedulerSlot{Module: module, ResourceScope: AgentSchedulerRotationScope, SlotNo: 0}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return row, err
	}
	if err := tx.Where("module = ? AND resource_scope = ? AND slot_no = ?", module, AgentSchedulerRotationScope, 0).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error; err != nil {
		return row, err
	}
	return row, nil
}

func (r *leadAnalysisCycleRepo) ensureSlotsTx(tx *gorm.DB, module, resourceScope string, slotCount int) error {
	for slotNo := 1; slotNo <= slotCount; slotNo++ {
		row := model.AgentSchedulerSlot{Module: module, ResourceScope: resourceScope, SlotNo: slotNo}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *leadAnalysisCycleRepo) acquireSlotTx(tx *gorm.DB, module, resourceScope, owner string, slotCount int, lease time.Duration, now time.Time) (*model.AgentSchedulerSlot, error) {
	if resourceScope == "" {
		resourceScope = module
	}
	if slotCount < 1 {
		slotCount = AgentSchedulerDefaultSlots
	}
	if err := r.ensureSlotsTx(tx, module, resourceScope, slotCount); err != nil {
		return nil, err
	}
	var slot model.AgentSchedulerSlot
	err := tx.Where("module = ? AND resource_scope = ? AND slot_no BETWEEN 1 AND ? AND (lease_token = '' OR lease_until <= ?)", module, resourceScope, slotCount, now).
		Order("slot_no ASC").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&slot).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slot.LeaseToken = strings.ReplaceAll(uuid.NewString(), "-", "")
	slot.LeaseUntil = now.Add(lease)
	slot.Generation++
	slot.Owner = owner
	if err := tx.Model(&model.AgentSchedulerSlot{}).Where("id = ?", slot.ID).Updates(map[string]any{
		"lease_token": slot.LeaseToken, "lease_until": slot.LeaseUntil, "generation": slot.Generation, "owner": slot.Owner,
	}).Error; err != nil {
		return nil, err
	}
	return &slot, nil
}

func (r *leadAnalysisCycleRepo) AcquireSlot(ctx context.Context, module, resourceScope, owner string, slotCount int, lease time.Duration) (*model.AgentSchedulerSlot, error) {
	if r == nil || r.db == nil || module == "" || lease <= 0 || (tenant.WriteTenantID(ctx) == 0 && !tenant.IsSystemScope(ctx)) {
		return nil, ErrLeadAnalysisIdentity
	}
	var out *model.AgentSchedulerSlot
	err := r.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		slot, err := r.acquireSlotTx(tx, module, resourceScope, owner, slotCount, lease, r.now())
		if err != nil {
			return err
		}
		out = slot
		return nil
	})
	return out, err
}

func (r *leadAnalysisCycleRepo) RenewSlot(ctx context.Context, module, resourceScope string, slotNo int, token string, lease time.Duration) error {
	if r == nil || r.db == nil || module == "" || slotNo < 1 || token == "" || lease <= 0 {
		return ErrAgentSchedulerLeaseLost
	}
	if resourceScope == "" {
		resourceScope = module
	}
	now := r.now()
	result := r.db.WithContext(tenant.WithSystemScope(ctx)).Model(&model.AgentSchedulerSlot{}).
		Where("module = ? AND resource_scope = ? AND slot_no = ? AND lease_token = ? AND lease_until > ?", module, resourceScope, slotNo, token, now).
		Update("lease_until", now.Add(lease))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrAgentSchedulerLeaseLost
	}
	return nil
}

func (r *leadAnalysisCycleRepo) ReleaseSlot(ctx context.Context, module, resourceScope string, slotNo int, token string) error {
	if r == nil || r.db == nil || module == "" || slotNo < 1 || token == "" {
		return ErrAgentSchedulerLeaseLost
	}
	if resourceScope == "" {
		resourceScope = module
	}
	result := r.db.WithContext(tenant.WithSystemScope(ctx)).Model(&model.AgentSchedulerSlot{}).
		Where("module = ? AND resource_scope = ? AND slot_no = ? AND lease_token = ?", module, resourceScope, slotNo, token).
		Updates(map[string]any{"lease_token": "", "owner": ""})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrAgentSchedulerLeaseLost
	}
	return nil
}

func (r *leadAnalysisCycleRepo) RotationState(ctx context.Context, module string) (model.AgentSchedulerSlot, error) {
	var row model.AgentSchedulerSlot
	if r == nil || r.db == nil || module == "" {
		return row, ErrLeadAnalysisIdentity
	}
	err := r.db.WithContext(ctx).Where("module = ? AND resource_scope = ? AND slot_no = 0", module, AgentSchedulerRotationScope).Take(&row).Error
	return row, err
}

func (r *leadAnalysisCycleRepo) releaseCycleSlotTx(tx *gorm.DB, cycle *model.LeadAnalysisCycle) error {
	if cycle == nil || cycle.SlotToken == "" || cycle.SlotNo < 1 {
		return nil
	}
	return tx.Model(&model.AgentSchedulerSlot{}).
		Where("module = ? AND slot_no = ? AND lease_token = ?", "lead", cycle.SlotNo, cycle.SlotToken).
		Updates(map[string]any{"lease_token": "", "owner": ""}).Error
}

func leadPendingRowsTx(tx *gorm.DB, tenantID uint, scopeID string, limit int) ([]model.LeadAnalysisReceipt, error) {
	liveHubIDs := tx.Model(&model.MessageHub{}).Select("id").Where("tenant_id = ?", tenantID)
	var rows []model.LeadAnalysisReceipt
	err := tx.Where("tenant_id = ? AND scope_id = ? AND module = ? AND state = ? AND cycle_id = ?", tenantID, scopeID, "lead", "pending", "").
		Where("hub_id IN (?)", liveHubIDs).
		Order("received_at ASC, hub_id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func leadBatchFromPending(rows []model.LeadAnalysisReceipt, now time.Time, window time.Duration, fallbackThreshold int) ([]model.LeadAnalysisReceipt, string, time.Time, int, bool) {
	if len(rows) == 0 {
		return nil, "", time.Time{}, 0, false
	}
	if window <= 0 {
		window = AgentSchedulerLeadWindow
	}
	first := rows[0]
	if first.ReceivedAt.IsZero() {
		first.ReceivedAt = first.CreatedAt
	}
	threshold := first.BatchThreshold
	if threshold < 1 {
		threshold = fallbackThreshold
	}
	if threshold < 1 {
		threshold = 3
	}
	deadline := first.ReceivedAt.Add(window)
	candidates := make([]model.LeadAnalysisReceipt, 0, threshold)
	truncated := false
	for _, row := range rows {
		receivedAt := row.ReceivedAt
		if receivedAt.IsZero() {
			receivedAt = row.CreatedAt
		}
		if !receivedAt.Before(deadline) {
			continue
		}
		if len(candidates) == 0 {
			candidates = append(candidates, row)
			continue
		}
		if row.PolicyVersion != first.PolicyVersion {
			truncated = true
			break
		}
		if len(candidates) >= threshold {
			break
		}
		candidates = append(candidates, row)
	}
	if len(candidates) == 0 {
		return nil, "", deadline, threshold, false
	}
	if len(candidates) >= threshold {
		return candidates, "threshold", deadline, threshold, true
	}
	if truncated {
		return candidates, "policy_change", deadline, threshold, true
	}
	if !now.Before(deadline) {
		return candidates, "deadline", deadline, threshold, true
	}
	return nil, "", deadline, threshold, false
}

func (r *leadAnalysisCycleRepo) runnableScheduledStreamsTx(tx *gorm.DB, ctx context.Context, partition string, now time.Time, window time.Duration, threshold int) ([]scheduledStream, error) {
	query := tx.Model(&model.LeadAnalysisScope{}).
		Where("module = ? AND partition = ? AND sender_id <> ''", "lead", partition).
		Where("(active_cycle_id = '' AND EXISTS (?)) OR EXISTS (?)",
			tx.Model(&model.LeadAnalysisReceipt{}).Select("1").
				Where("lead_analysis_receipts.tenant_id = lead_analysis_scopes.tenant_id").
				Where("lead_analysis_receipts.scope_id = lead_analysis_scopes.scope_id").
				Where("lead_analysis_receipts.module = ? AND lead_analysis_receipts.state = ? AND lead_analysis_receipts.cycle_id = ?", "lead", "pending", ""),
			tx.Model(&model.LeadAnalysisCycle{}).Select("1").
				Where("lead_analysis_cycles.tenant_id = lead_analysis_scopes.tenant_id").
				Where("lead_analysis_cycles.scope_id = lead_analysis_scopes.scope_id").
				Where("lead_analysis_cycles.status = ? AND lead_analysis_cycles.lease_until <= ? AND lead_analysis_cycles.due_at <= ? AND lead_analysis_cycles.created_at > ?", "running", now, now, now.Add(-leadCycleMaxAge)))
	if !tenant.IsSystemScope(ctx) {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid == 0 {
			return nil, ErrLeadAnalysisIdentity
		}
		query = query.Where("tenant_id = ?", tid)
	}
	var scopes []model.LeadAnalysisScope
	if err := query.Order("tenant_id ASC, created_at ASC, scope_id ASC").Limit(2000).Find(&scopes).Error; err != nil {
		return nil, err
	}
	streams := make([]scheduledStream, 0, len(scopes))
	for _, scope := range scopes {
		if scope.ActiveCycleID != "" {
			var cycle model.LeadAnalysisCycle
			if err := tx.Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, scope.ActiveCycleID).Take(&cycle).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return nil, err
			}
			if cycle.Status == "running" && !cycle.LeaseUntil.After(now) && !cycle.DueAt.After(now) && cycle.CreatedAt.After(now.Add(-leadCycleMaxAge)) {
				streams = append(streams, scheduledStream{scope: scope, trigger: "retry", deadline: cycle.DueAt, threshold: threshold, retryCycle: &cycle, firstReceived: cycle.DueAt})
			}
			continue
		}
		rows, err := leadPendingRowsTx(tx, scope.TenantID, scope.ScopeID, 1001)
		if err != nil {
			return nil, err
		}
		candidates, trigger, deadline, usedThreshold, runnable := leadBatchFromPending(rows, now, window, threshold)
		if !runnable || len(candidates) == 0 {
			continue
		}
		firstReceived := candidates[0].ReceivedAt
		if firstReceived.IsZero() {
			firstReceived = candidates[0].CreatedAt
		}
		streams = append(streams, scheduledStream{scope: scope, rows: candidates, trigger: trigger, deadline: deadline, threshold: usedThreshold,
			firstReceived: firstReceived, firstHubID: uint(candidates[0].HubID)})
	}
	return streams, nil
}

func chooseTenantByCursor(streams []scheduledStream, cursor uint) uint {
	var tenants []uint
	seen := map[uint]bool{}
	for _, stream := range streams {
		if !seen[stream.scope.TenantID] {
			seen[stream.scope.TenantID] = true
			tenants = append(tenants, stream.scope.TenantID)
		}
	}
	if len(tenants) == 0 {
		return 0
	}
	for i := 1; i < len(tenants); i++ {
		for j := i; j > 0 && tenants[j] < tenants[j-1]; j-- {
			tenants[j], tenants[j-1] = tenants[j-1], tenants[j]
		}
	}
	chosen := tenants[0]
	for _, id := range tenants {
		if id > cursor {
			chosen = id
			break
		}
	}
	return chosen
}

func chooseRunnableStream(streams []scheduledStream, tenantID uint) *scheduledStream {
	var chosen *scheduledStream
	for i := range streams {
		stream := &streams[i]
		if stream.scope.TenantID != tenantID {
			continue
		}
		if chosen == nil {
			chosen = stream
			continue
		}
		if stream.deadline.Before(chosen.deadline) ||
			(stream.deadline.Equal(chosen.deadline) && (stream.firstReceived.Before(chosen.firstReceived) ||
				(stream.firstReceived.Equal(chosen.firstReceived) && (stream.firstHubID < chosen.firstHubID ||
					(stream.firstHubID == chosen.firstHubID && stream.scope.ScopeID < chosen.scope.ScopeID))))) {
			chosen = stream
		}
	}
	return chosen
}

func (r *leadAnalysisCycleRepo) claimScheduledLeadRequest(ctx context.Context, req LeadSchedulerClaimRequest) (*LeadSubjectClaim, error) {
	if r == nil || r.db == nil {
		return nil, ErrLeadAnalysisIdentity
	}
	if req.Module == "" {
		req.Module = "lead"
	}
	if req.Module != "lead" {
		return nil, ErrLeadAnalysisIdentity
	}
	if req.Window <= 0 {
		req.Window = AgentSchedulerLeadWindow
	}
	if req.Lease <= 0 {
		return nil, ErrLeadAnalysisIdentity
	}
	if req.SlotCount < 1 {
		req.SlotCount = AgentSchedulerDefaultSlots
	}
	if req.ResourceScope == "" {
		req.ResourceScope = req.Module
	}
	if req.Threshold < 1 {
		req.Threshold = 3
	}
	if !tenant.IsSystemScope(ctx) {
		if _, ok := tenant.FromContext(ctx); !ok {
			return nil, ErrLeadAnalysisIdentity
		}
	}
	var out *LeadSubjectClaim
	err := r.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		now := r.now()
		rotation, err := r.ensureRotationTx(tx, req.Module)
		if err != nil {
			return err
		}
		expected := "fresh"
		if rotation.ClaimSequence%AgentSchedulerQuotaInterval == AgentSchedulerQuotaInterval-1 {
			expected = "history"
		}
		chosenPartition := expected
		streams, err := r.runnableScheduledStreamsTx(tx, ctx, expected, now, req.Window, req.Threshold)
		if err != nil {
			return err
		}
		borrowed := false
		if len(streams) == 0 {
			other := "history"
			if expected == "history" {
				other = "fresh"
			}
			streams, err = r.runnableScheduledStreamsTx(tx, ctx, other, now, req.Window, req.Threshold)
			if err != nil {
				return err
			}
			if len(streams) > 0 {
				chosenPartition = other
				borrowed = true
			}
		}
		if len(streams) == 0 {
			return nil
		}
		cursor := rotation.FreshTenantID
		if chosenPartition == "history" {
			cursor = rotation.HistoryTenantID
		}
		tenantID := chooseTenantByCursor(streams, cursor)
		stream := chooseRunnableStream(streams, tenantID)
		if stream == nil {
			return nil
		}
		slot, err := r.acquireSlotTx(tx, req.Module, req.ResourceScope, req.Owner, req.SlotCount, req.Lease, now)
		if err != nil {
			return err
		}
		if slot == nil {
			return nil
		}
		var scope model.LeadAnalysisScope
		if err := tx.Where("tenant_id = ? AND scope_id = ?", stream.scope.TenantID, stream.scope.ScopeID).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			return err
		}
		if scope.SenderID == "" || scope.Partition != chosenPartition {
			return errAgentSchedulerRollback
		}
		if scope.ActiveCycleID != "" {
			var retry model.LeadAnalysisCycle
			if err := tx.Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, scope.ActiveCycleID).
				Clauses(clause.Locking{Strength: "UPDATE"}).Take(&retry).Error; err != nil {
				return err
			}
			if retry.Status != "running" || retry.LeaseUntil.After(now) || retry.DueAt.After(now) {
				return errAgentSchedulerRollback
			}
			retry.LeaseToken, retry.LeaseUntil, retry.DueAt = strings.ReplaceAll(uuid.NewString(), "-", ""), now.Add(req.Lease), now
			retry.SlotNo, retry.SlotToken, retry.SlotGeneration = slot.SlotNo, slot.LeaseToken, slot.Generation
			if err := tx.Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ? AND scope_id = ? AND cycle_id = ?", scope.TenantID, scope.ScopeID, retry.CycleID).
				Updates(map[string]any{"lease_token": retry.LeaseToken, "lease_until": retry.LeaseUntil, "due_at": retry.DueAt,
					"slot_no": retry.SlotNo, "slot_token": retry.SlotToken, "slot_generation": retry.SlotGeneration}).Error; err != nil {
				return err
			}
			var frozenHub model.MessageHub
			if len(retry.MessageIDs) == 0 {
				return ErrLeadAnalysisIdentity
			}
			var firstHubID uint
			if _, scanErr := fmt.Sscan(retry.MessageIDs[0], &firstHubID); scanErr != nil || firstHubID == 0 {
				return ErrLeadAnalysisIdentity
			}
			if err := tx.Where("tenant_id = ? AND id = ?", scope.TenantID, firstHubID).Take(&frozenHub).Error; err != nil {
				return err
			}
			namespace, _ := frozenHub.Extra["account_namespace"].(string)
			identity := LeadAnalysisIdentity{CanonicalAccountID: scope.CanonicalAccountID, Platform: scope.Platform,
				Namespace: namespace, AccountID: frozenHub.AccountID, IsGroup: scope.IsGroup, ConversationID: scope.ConversationID,
				Module: scope.Module, SubjectStream: true, SenderID: scope.SenderID, Partition: scope.Partition,
				PolicyVersion: retry.PolicyVersion}
			if err := r.moveSchedulerRotationTx(tx, &rotation, chosenPartition, tenantID, borrowed); err != nil {
				return err
			}
			out = &LeadSubjectClaim{Cycle: &retry, Identity: identity, Partition: chosenPartition, Borrowed: borrowed,
				Trigger: "retry", Slot: *slot}
			return nil
		}
		rows, err := leadPendingRowsTx(tx, scope.TenantID, scope.ScopeID, 1001)
		if err != nil {
			return err
		}
		candidates, trigger, deadline, _, runnable := leadBatchFromPending(rows, now, req.Window, req.Threshold)
		if !runnable || len(candidates) == 0 {
			return errAgentSchedulerRollback
		}
		var firstHub model.MessageHub
		if err := tx.Where("tenant_id = ? AND id = ?", scope.TenantID, candidates[0].HubID).Take(&firstHub).Error; err != nil {
			return err
		}
		namespace, _ := firstHub.Extra["account_namespace"].(string)
		identity := LeadAnalysisIdentity{CanonicalAccountID: scope.CanonicalAccountID, Platform: scope.Platform,
			Namespace: namespace, AccountID: firstHub.AccountID, IsGroup: scope.IsGroup, ConversationID: scope.ConversationID,
			Module: scope.Module, SubjectStream: true, SenderID: scope.SenderID, Partition: scope.Partition,
			PolicyVersion: candidates[0].PolicyVersion, BatchThreshold: candidates[0].BatchThreshold}
		policyJSON := candidates[0].PolicyJSON
		if policyJSON == "" || policyJSON == "{}" {
			policyJSON = req.PolicyJSON
		}
		if policyJSON == "" {
			policyJSON = "{}"
		}
		cycle, err := r.freezeLeadCycleTx(tx, scope, identity, candidates, now, req.Lease, trigger, deadline, policyJSON, slot, "")
		if err != nil {
			return err
		}
		if err := r.moveSchedulerRotationTx(tx, &rotation, chosenPartition, tenantID, borrowed); err != nil {
			return err
		}
		out = &LeadSubjectClaim{Cycle: cycle, Identity: identity, Partition: chosenPartition, Borrowed: borrowed,
			Trigger: trigger, Slot: *slot}
		return nil
	})
	if errors.Is(err, errAgentSchedulerRollback) {
		return nil, nil
	}
	return out, err
}

func (r *leadAnalysisCycleRepo) moveSchedulerRotationTx(tx *gorm.DB, rotation *model.AgentSchedulerSlot, chosenPartition string, tenantID uint, borrowed bool) error {
	updates := map[string]any{"claim_sequence": rotation.ClaimSequence + 1}
	if chosenPartition == "fresh" {
		updates["fresh_claims"] = rotation.FreshClaims + 1
		updates["fresh_tenant_id"] = tenantID
	} else {
		updates["history_claims"] = rotation.HistoryClaims + 1
		updates["history_tenant_id"] = tenantID
	}
	if borrowed {
		if chosenPartition == "history" {
			updates["borrowed_history"] = rotation.BorrowedHistory + 1
		} else {
			updates["borrowed_fresh"] = rotation.BorrowedFresh + 1
		}
	}
	return tx.Model(&model.AgentSchedulerSlot{}).Where("id = ?", rotation.ID).Updates(updates).Error
}

func (r *leadAnalysisCycleRepo) ClaimScheduledLead(ctx context.Context, req LeadSchedulerClaimRequest) (*LeadSubjectClaim, error) {
	return r.claimScheduledLeadRequest(ctx, req)
}

func (r *leadAnalysisCycleRepo) freezeLeadCycleTx(tx *gorm.DB, scope model.LeadAnalysisScope, identity LeadAnalysisIdentity, candidates []model.LeadAnalysisReceipt, now time.Time, lease time.Duration, trigger string, deadline time.Time, policyJSON string, slot *model.AgentSchedulerSlot, supersededFailedCycleID string) (*model.LeadAnalysisCycle, error) {
	if len(candidates) == 0 {
		return nil, ErrLeadAnalysisIdentity
	}
	cycle := model.LeadAnalysisCycle{CycleID: strings.ReplaceAll(uuid.NewString(), "-", ""), TenantID: scope.TenantID, ScopeID: scope.ScopeID,
		Partition: scope.Partition, DeadlineAt: deadline, TriggerReason: trigger, PolicyVersion: candidates[0].PolicyVersion,
		Status: "running", LeaseToken: strings.ReplaceAll(uuid.NewString(), "-", ""), LeaseUntil: now.Add(lease), DueAt: now,
		PolicyJSON: policyJSON, SnapshotJSON: "{}", ResultJSON: "{}", MessageIDs: model.JSONStrings{}}
	if slot != nil {
		cycle.SlotNo, cycle.SlotToken, cycle.SlotGeneration = slot.SlotNo, slot.LeaseToken, slot.Generation
	}
	ids := make([]int64, 0, len(candidates))
	for _, receipt := range candidates {
		cycle.MessageIDs = append(cycle.MessageIDs, fmt.Sprint(receipt.HubID))
		ids = append(ids, receipt.HubID)
	}
	snapshot, err := leadCycleSnapshot(tx, scope, identity, cycle.MessageIDs, leadCycleBackgroundLimit(candidates[0].BatchThreshold))
	if err != nil {
		return nil, err
	}
	snapshot.FrozenAt = now
	snapshot.SupersededFailedCycleID = supersededFailedCycleID
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	cycle.SnapshotJSON = string(encoded)
	if err := tx.Create(&cycle).Error; err != nil {
		return nil, err
	}
	update := tx.Model(&model.LeadAnalysisReceipt{}).
		Where("tenant_id = ? AND scope_id = ? AND state = ? AND hub_id IN ?", scope.TenantID, scope.ScopeID, "pending", ids).
		Updates(map[string]any{"state": "frozen", "cycle_id": cycle.CycleID})
	if update.Error != nil {
		return nil, update.Error
	}
	if update.RowsAffected != int64(len(ids)) {
		return nil, fmt.Errorf("lead subject stream pending receipt count changed")
	}
	scopeUpdate := tx.Model(&model.LeadAnalysisScope{}).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
		Update("active_cycle_id", cycle.CycleID)
	if scopeUpdate.Error != nil {
		return nil, scopeUpdate.Error
	}
	if scopeUpdate.RowsAffected != 1 {
		return nil, ErrLeadAnalysisIdentity
	}
	return &cycle, nil
}

type LeadSchedulerRepository interface {
	ClaimScheduledLead(context.Context, LeadSchedulerClaimRequest) (*LeadSubjectClaim, error)
}
