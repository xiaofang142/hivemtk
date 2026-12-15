package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrAgentQualitySampleInvalid         = errors.New("抽检样本无效")
	ErrAgentQualityReviewNotFound        = errors.New("复核记录不存在")
	ErrAgentQualityReviewInvalid         = errors.New("复核结论无效")
	ErrAgentQualityReviewVersionConflict = errors.New("复核版本已更新，请重新加载")
	ErrAgentQualityReviewRequestConflict = errors.New("请求 ID 已用于不同内容")
)

type AgentQualitySampleRepository struct {
	db *gorm.DB
}

func NewAgentQualitySampleRepository(db *gorm.DB) *AgentQualitySampleRepository {
	return &AgentQualitySampleRepository{db: db}
}

type AgentQualityReviewFilter struct {
	AccountIDs []uint
	AccountID  uint
	Module     string
	Layer      string
	Kind       string
	Reason     string
	Cursor     uint
	Limit      int
}

type AgentQualityReviewRecord struct {
	Sample   model.AgentQualitySample
	Verdicts []model.AgentReviewVerdict
}

func agentQualityTenant(ctx context.Context) (uint, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return 0, ErrAgentQualitySampleInvalid
	}
	return tid, nil
}

func (r *AgentQualitySampleRepository) scoped(ctx context.Context) (*gorm.DB, uint, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("quality sample repository unavailable")
	}
	tid, err := agentQualityTenant(ctx)
	if err != nil {
		return nil, 0, err
	}
	return r.db.WithContext(ctx).Where("tenant_id = ?", tid), tid, nil
}

func (r *AgentQualitySampleRepository) SaveSamples(ctx context.Context, samples []model.AgentQualitySample, mutable bool) (int64, error) {
	if len(samples) == 0 {
		if _, _, err := r.scoped(ctx); err != nil {
			return 0, err
		}
		return 0, nil
	}
	tid, err := agentQualityTenant(ctx)
	if err != nil {
		return 0, err
	}
	for index := range samples {
		sample := &samples[index]
		if (sample.TenantID != 0 && sample.TenantID != tid) || sample.WindowKey == "" || sample.Module == "" || sample.Layer == "" || sample.ObjectType == "" || sample.ObjectID == "" {
			return 0, ErrAgentQualitySampleInvalid
		}
		sample.TenantID = tid
		if mutable {
			sample.PopulationMode = model.AgentQualityPopulationMutable
		} else {
			sample.PopulationMode = model.AgentQualityPopulationImmutable
		}
		if sample.Version == 0 {
			sample.Version = 1
		}
		if sample.Purpose == "" {
			sample.Purpose = "weekly"
		}
		if sample.EvidenceHubIDs == nil {
			sample.EvidenceHubIDs = model.JSONInts{}
		}
		if sample.EvidenceRefs == nil {
			sample.EvidenceRefs = model.JSONStrings{}
		}
	}
	keyColumns := []clause.Column{
		{Name: "tenant_id"}, {Name: "window_key"}, {Name: "module"},
		{Name: "layer"}, {Name: "object_type"}, {Name: "object_id"},
	}
	var affected int64
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if !mutable {
			result := tx.Clauses(clause.OnConflict{Columns: keyColumns, DoNothing: true}).CreateInBatches(&samples, 200)
			if result.Error != nil {
				return result.Error
			}
			affected = result.RowsAffected
			return nil
		}
		result := tx.Clauses(clause.OnConflict{
			Columns: keyColumns,
			DoUpdates: clause.AssignmentColumns([]string{
				"window_start", "window_end", "account_id", "platform", "is_group", "scene",
				"policy_version", "population_mode", "population_size", "sample_size",
				"inclusion_probability", "seed", "sample_key", "selected", "purpose",
				"blind", "blind_seed", "blind_probability", "audit_at", "sampled_at",
				"source_user_id", "evidence_hub_ids", "evidence_refs",
			}),
		}).CreateInBatches(&samples, 200)
		if result.Error != nil {
			return result.Error
		}
		affected = result.RowsAffected
		return nil
	})
	return affected, err
}

func (r *AgentQualitySampleRepository) ListWindowSamples(ctx context.Context, windowKey, module string) ([]model.AgentQualitySample, error) {
	q, tid, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	if windowKey == "" || module == "" {
		return nil, ErrAgentQualitySampleInvalid
	}
	var samples []model.AgentQualitySample
	err = q.Where("tenant_id = ? AND window_key = ? AND module = ?", tid, windowKey, module).
		Order("layer ASC, sample_key ASC, object_type ASC, object_id ASC").Find(&samples).Error
	return samples, err
}

func (r *AgentQualitySampleRepository) CountSamples(ctx context.Context, windowKey, module string, selectedOnly bool) (int64, error) {
	q, tid, err := r.scoped(ctx)
	if err != nil {
		return 0, err
	}
	query := q.Model(&model.AgentQualitySample{}).Where("tenant_id = ? AND window_key = ? AND module = ?", tid, windowKey, module)
	if selectedOnly {
		query = query.Where("selected = ?", true)
	}
	var count int64
	err = query.Count(&count).Error
	return count, err
}

func (r *AgentQualitySampleRepository) GetReview(ctx context.Context, reviewID uint) (*AgentQualityReviewRecord, error) {
	q, tid, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	if reviewID == 0 {
		return nil, ErrAgentQualityReviewNotFound
	}
	var sample model.AgentQualitySample
	err = q.Where("tenant_id = ? AND id = ?", tid, reviewID).Take(&sample).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAgentQualityReviewNotFound
	}
	if err != nil {
		return nil, err
	}
	verdicts, err := r.listVerdicts(ctx, tid, []uint{sample.ID})
	if err != nil {
		return nil, err
	}
	return &AgentQualityReviewRecord{Sample: sample, Verdicts: verdicts[sample.ID]}, nil
}

func (r *AgentQualitySampleRepository) listVerdicts(ctx context.Context, tid uint, reviewIDs []uint) (map[uint][]model.AgentReviewVerdict, error) {
	result := make(map[uint][]model.AgentReviewVerdict, len(reviewIDs))
	if len(reviewIDs) == 0 {
		return result, nil
	}
	var verdicts []model.AgentReviewVerdict
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND review_id IN ?", tid, reviewIDs).
		Order("review_id ASC, round ASC, reviewer_id ASC, revision ASC, id ASC").Find(&verdicts).Error
	if err != nil {
		return nil, err
	}
	for _, verdict := range verdicts {
		result[verdict.ReviewID] = append(result[verdict.ReviewID], verdict)
	}
	return result, nil
}

func (r *AgentQualitySampleRepository) ListReviewRecords(ctx context.Context, filter AgentQualityReviewFilter) ([]AgentQualityReviewRecord, int64, error) {
	_, tid, err := r.scoped(ctx)
	if err != nil {
		return nil, 0, err
	}
	if filter.Kind != "" && filter.Kind != "sample" {
		return []AgentQualityReviewRecord{}, 0, nil
	}
	base := func() *gorm.DB {
		query := r.db.WithContext(ctx).Model(&model.AgentQualitySample{}).
			Where("tenant_id = ? AND selected = ?", tid, true)
		if len(filter.AccountIDs) > 0 {
			query = query.Where("account_id IN ?", filter.AccountIDs)
		}
		if filter.AccountID > 0 {
			query = query.Where("account_id = ?", filter.AccountID)
		}
		if filter.Module != "" {
			query = query.Where("module = ?", filter.Module)
		}
		if filter.Layer != "" {
			query = query.Where("layer = ?", filter.Layer)
		}
		if filter.Reason != "" {
			query = query.Where("EXISTS (SELECT 1 FROM agent_review_verdicts v WHERE v.tenant_id = agent_quality_samples.tenant_id AND v.review_id = agent_quality_samples.id AND v.reason_code = ?)", filter.Reason)
		}
		return query
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	query := base()
	if filter.Cursor > 0 {
		query = query.Where("id > ?", filter.Cursor)
	}
	var samples []model.AgentQualitySample
	if err := query.Order("id ASC").Limit(limit).Find(&samples).Error; err != nil {
		return nil, 0, err
	}
	ids := make([]uint, 0, len(samples))
	for _, sample := range samples {
		ids = append(ids, sample.ID)
	}
	verdicts, err := r.listVerdicts(ctx, tid, ids)
	if err != nil {
		return nil, 0, err
	}
	records := make([]AgentQualityReviewRecord, 0, len(samples))
	for _, sample := range samples {
		records = append(records, AgentQualityReviewRecord{Sample: sample, Verdicts: verdicts[sample.ID]})
	}
	return records, total, nil
}

func (r *AgentQualitySampleRepository) AppendVerdict(ctx context.Context, reviewID uint, expectedVersion uint, verdict model.AgentReviewVerdict) (model.AgentReviewVerdict, model.AgentReviewVerdict, model.AgentQualitySample, []model.AgentReviewVerdict, bool, error) {
	var created model.AgentReviewVerdict
	var replay model.AgentReviewVerdict
	var sample model.AgentQualitySample
	var all []model.AgentReviewVerdict
	tid, err := agentQualityTenant(ctx)
	if err != nil {
		return created, replay, sample, all, false, err
	}
	if reviewID == 0 || expectedVersion == 0 || verdict.Round < 1 || verdict.Round > 3 || verdict.ReviewerID == 0 || verdict.RequestID == "" || verdict.PayloadHash == "" || !validAgentReviewVerdict(verdict.Verdict) {
		return created, replay, sample, all, false, ErrAgentQualityReviewInvalid
	}
	var idempotent bool
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tid, reviewID).Take(&sample).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAgentQualityReviewNotFound
			}
			return err
		}
		var existing model.AgentReviewVerdict
		find := tx.Where("tenant_id = ? AND request_id = ?", tid, verdict.RequestID).Limit(1).Find(&existing)
		if find.Error != nil {
			return find.Error
		}
		if find.RowsAffected == 1 {
			if strings.TrimSpace(existing.PayloadHash) != strings.TrimSpace(verdict.PayloadHash) {
				return ErrAgentQualityReviewRequestConflict
			}
			replay = existing
			idempotent = true
			return tx.Where("tenant_id = ? AND review_id = ?", tid, reviewID).
				Order("id ASC").Find(&all).Error
		}
		if sample.Version != expectedVersion {
			return ErrAgentQualityReviewVersionConflict
		}
		var revision int
		if err := tx.Model(&model.AgentReviewVerdict{}).
			Where("tenant_id = ? AND review_id = ? AND round = ? AND reviewer_id = ?", tid, reviewID, verdict.Round, verdict.ReviewerID).
			Select("COALESCE(MAX(revision), 0)").Scan(&revision).Error; err != nil {
			return err
		}
		verdict.TenantID = tid
		verdict.ReviewID = reviewID
		verdict.Revision = revision + 1
		verdict.SampleVersion = expectedVersion
		if verdict.Dimensions == nil {
			verdict.Dimensions = map[string]model.AgentReviewDimension{}
		}
		if verdict.EvidenceRefs == nil {
			verdict.EvidenceRefs = model.JSONStrings{}
		}
		if verdict.LeadDemands == nil {
			verdict.LeadDemands = []model.AgentReviewLeadDemand{}
		}
		if err := tx.Create(&verdict).Error; err != nil {
			return err
		}
		updated := tx.Model(&model.AgentQualitySample{}).
			Where("tenant_id = ? AND id = ? AND version = ?", tid, reviewID, expectedVersion).
			Update("version", gorm.Expr("version + 1"))
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrAgentQualityReviewVersionConflict
		}
		created = verdict
		sample.Version = expectedVersion + 1
		return tx.Where("tenant_id = ? AND review_id = ?", tid, reviewID).
			Order("id ASC").Find(&all).Error
	})
	if err != nil {
		return created, replay, sample, all, false, err
	}
	if idempotent {
		return replay, replay, sample, all, true, nil
	}
	return created, replay, sample, all, false, nil
}

func validAgentReviewVerdict(verdict string) bool {
	switch verdict {
	case model.AgentQualityVerdictPass, model.AgentQualityVerdictFail, model.AgentQualityVerdictInsufficient, model.AgentQualityVerdictNotApplicable:
		return true
	default:
		return false
	}
}

func (r *AgentQualitySampleRepository) ListPopulationCandidates(ctx context.Context, windowStart, windowEnd time.Time, module string, accountID uint) ([]model.AgentQualitySampleCandidate, error) {
	if _, _, err := r.scoped(ctx); err != nil {
		return nil, err
	}
	if !windowEnd.After(windowStart) || (module != "" && module != model.AgentQualityModuleReply && module != model.AgentQualityModuleLead && module != model.AgentQualityModuleProfile) {
		return nil, ErrAgentQualitySampleInvalid
	}
	tid, _ := tenant.FromContext(ctx)
	versions, err := r.currentPolicyVersions(ctx, tid)
	if err != nil {
		return nil, err
	}
	candidates := []model.AgentQualitySampleCandidate{}
	appendModule := func(target string, loader func() ([]model.AgentQualitySampleCandidate, error)) error {
		if module != "" && module != target {
			return nil
		}
		rows, loadErr := loader()
		if loadErr != nil {
			return loadErr
		}
		candidates = append(candidates, rows...)
		return nil
	}
	if err := appendModule(model.AgentQualityModuleReply, func() ([]model.AgentQualitySampleCandidate, error) {
		return r.replyPopulationCandidates(ctx, tid, windowStart, windowEnd, accountID, versions)
	}); err != nil {
		return nil, err
	}
	if err := appendModule(model.AgentQualityModuleLead, func() ([]model.AgentQualitySampleCandidate, error) {
		return r.leadPopulationCandidates(ctx, tid, windowStart, windowEnd, accountID)
	}); err != nil {
		return nil, err
	}
	if err := appendModule(model.AgentQualityModuleProfile, func() ([]model.AgentQualitySampleCandidate, error) {
		return r.profilePopulationCandidates(ctx, tid, windowStart, windowEnd, accountID)
	}); err != nil {
		return nil, err
	}
	return candidates, nil
}

func (r *AgentQualitySampleRepository) currentPolicyVersions(ctx context.Context, tid uint) (map[string]uint, error) {
	versions := map[string]uint{}
	if !r.db.Migrator().HasTable(&model.AgentQualityPolicy{}) {
		return versions, nil
	}
	var policies []model.AgentQualityPolicy
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND is_current = ?", tid, true).Find(&policies).Error
	if err != nil {
		return nil, err
	}
	for _, policy := range policies {
		versions[strconv.FormatUint(uint64(policy.AccountID), 10)+":"+policy.Module] = policy.Version
	}
	return versions, nil
}

func (r *AgentQualitySampleRepository) replyPopulationCandidates(ctx context.Context, tid uint, windowStart, windowEnd time.Time, accountID uint, versions map[string]uint) ([]model.AgentQualitySampleCandidate, error) {
	if !r.db.Migrator().HasTable(&model.MessageTrace{}) {
		return []model.AgentQualitySampleCandidate{}, nil
	}
	var rows []struct {
		ID        uint
		Channel   string
		AccountID string
		MsgID     string
		Status    string
		Output    string
		CreatedAt time.Time
	}
	err := r.db.WithContext(ctx).Table("message_trace").
		Select("id, channel, account_id, msg_id, status, output, created_at").
		Where("tenant_id = ? AND node = ? AND created_at >= ? AND created_at < ?", tid, "ai_trigger_decision", windowStart, windowEnd).
		Order("id ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	candidates := make([]model.AgentQualitySampleCandidate, 0, len(rows))
	for _, row := range rows {
		parsedAccount, _ := strconv.ParseUint(row.AccountID, 10, 64)
		if accountID > 0 && uint(parsedAccount) != accountID {
			continue
		}
		output := map[string]any{}
		_ = json.Unmarshal([]byte(row.Output), &output)
		reason, _ := output["reason"].(string)
		outcome, _ := output["outcome"].(string)
		layer := "reply_answered"
		scene := outcome
		if row.Status == "skipped" || outcome == "skipped" {
			layer = "reply_silent"
			scene = reason
		}
		if scene == "" {
			scene = layer
		}
		refs := []string{}
		if row.MsgID != "" {
			refs = append(refs, row.MsgID)
		}
		candidates = append(candidates, model.AgentQualitySampleCandidate{
			ObjectType: "decision", ObjectID: strconv.FormatUint(uint64(row.ID), 10),
			Module: model.AgentQualityModuleReply, Layer: layer, AccountID: uint(parsedAccount),
			Platform: row.Channel, Scene: scene, PolicyVersion: versions[row.AccountID+":"+model.AgentQualityModuleReply],
			EvidenceRefs: refs,
		})
	}
	return candidates, nil
}

func (r *AgentQualitySampleRepository) leadPopulationCandidates(ctx context.Context, tid uint, windowStart, windowEnd time.Time, accountID uint) ([]model.AgentQualitySampleCandidate, error) {
	candidates := []model.AgentQualitySampleCandidate{}
	if r.db.Migrator().HasTable(&model.LeadMiningJudgement{}) {
		var judgements []model.LeadMiningJudgement
		query := r.db.WithContext(ctx).Where("tenant_id = ? AND created_at >= ? AND created_at < ?", tid, windowStart, windowEnd)
		if accountID > 0 {
			query = query.Where("channel_account_id = ?", accountID)
		}
		if err := query.Order("id ASC").Find(&judgements).Error; err != nil {
			return nil, err
		}
		for _, judgement := range judgements {
			layer := "lead_miss"
			if judgement.Matched || judgement.IsClue || judgement.Qualification == "qualified" {
				layer = "lead_hit"
			} else if judgement.Qualification == "candidate" {
				layer = "lead_candidate"
			}
			objectID := judgement.JudgementID
			if objectID == "" {
				objectID = strconv.FormatInt(judgement.ID, 10)
			}
			hubs := []uint{}
			if judgement.EarliestEvidenceHubID > 0 {
				hubs = append(hubs, judgement.EarliestEvidenceHubID)
			}
			candidates = append(candidates, model.AgentQualitySampleCandidate{
				ObjectType: "judgement", ObjectID: objectID, Module: model.AgentQualityModuleLead,
				Layer: layer, AccountID: judgement.ChannelAccountID, Platform: judgement.Platform,
				IsGroup: judgement.IsGroup, Scene: judgement.LeadRole, PolicyVersion: judgement.PolicyVersion,
				EvidenceHubIDs: hubs,
			})
		}
	}
	if r.db.Migrator().HasTable(&model.LeadNotifyOutbox{}) {
		var outbox []model.LeadNotifyOutbox
		query := r.db.WithContext(ctx).Where("tenant_id = ? AND created_at >= ? AND created_at < ?", tid, windowStart, windowEnd)
		if accountID > 0 {
			query = query.Where("account_id = ?", accountID)
		}
		if err := query.Order("id ASC").Find(&outbox).Error; err != nil {
			return nil, err
		}
		for _, row := range outbox {
			refs := []string{}
			if row.ClueID != "" {
				refs = append(refs, row.ClueID)
			}
			if row.EventID != "" {
				refs = append(refs, row.EventID)
			}
			candidates = append(candidates, model.AgentQualitySampleCandidate{
				ObjectType: "notification", ObjectID: strconv.FormatUint(row.ID, 10),
				Module: model.AgentQualityModuleLead, Layer: "lead_notified", AccountID: row.AccountID,
				Scene: row.Channel, PolicyVersion: row.PolicyVersion, EvidenceRefs: refs,
			})
		}
	}
	return candidates, nil
}

func (r *AgentQualitySampleRepository) profilePopulationCandidates(ctx context.Context, tid uint, windowStart, windowEnd time.Time, accountID uint) ([]model.AgentQualitySampleCandidate, error) {
	candidates := []model.AgentQualitySampleCandidate{}
	if r.db.Migrator().HasTable(&model.ProfileTagEvidence{}) {
		var evidence []model.ProfileTagEvidence
		query := r.db.WithContext(ctx).Where("tenant_id = ? AND processed_at >= ? AND processed_at < ?", tid, windowStart, windowEnd)
		if accountID > 0 {
			query = query.Where("account_id = ?", accountID)
		}
		if err := query.Order("id ASC").Find(&evidence).Error; err != nil {
			return nil, err
		}
		for _, row := range evidence {
			hubs := []uint{row.TriggerHubID}
			if row.EvidenceHubID != 0 && row.EvidenceHubID != row.TriggerHubID {
				hubs = append(hubs, row.EvidenceHubID)
			}
			candidates = append(candidates, model.AgentQualitySampleCandidate{
				ObjectType: "tag_evidence", ObjectID: strconv.FormatUint(uint64(row.ID), 10),
				Module: model.AgentQualityModuleProfile, Layer: "profile_tag", AccountID: row.AccountID,
				Platform: row.Platform, PolicyVersion: row.PolicyVersion, Scene: row.Tag,
				EvidenceHubIDs: hubs,
			})
		}
	}
	if r.db.Migrator().HasTable(&model.AgentQualityReceipt{}) {
		var receipts []model.AgentQualityReceipt
		query := r.db.WithContext(ctx).Where("tenant_id = ? AND module = ? AND eligibility = ? AND result_code IN ? AND received_at >= ? AND received_at < ?",
			tid, model.AgentQualityModuleProfile, "eligible", []string{"empty", "no_evidence"}, windowStart, windowEnd)
		if accountID > 0 {
			query = query.Where("account_id = ?", accountID)
		}
		if err := query.Order("id ASC").Find(&receipts).Error; err != nil {
			return nil, err
		}
		for _, receipt := range receipts {
			candidates = append(candidates, model.AgentQualitySampleCandidate{
				ObjectType: "receipt", ObjectID: strconv.FormatUint(uint64(receipt.HubID), 10),
				Module: model.AgentQualityModuleProfile, Layer: "profile_empty", AccountID: receipt.AccountID,
				Platform: receipt.Platform, IsGroup: receipt.IsGroup, PolicyVersion: receipt.PolicyVersion,
				Scene: receipt.ResultCode,
			})
		}
	}
	return candidates, nil
}

func (r *AgentQualitySampleRepository) QualityMetricsSnapshot(ctx context.Context, since, asOf time.Time) (*model.AgentQualityMetricsSnapshot, error) {
	if _, _, err := r.scoped(ctx); err != nil {
		return nil, err
	}
	tid, _ := tenant.FromContext(ctx)
	snapshot := &model.AgentQualityMetricsSnapshot{AsOf: asOf.UTC(), Timeliness: map[string]model.AgentQualityTimeliness{}}
	if r.db.Migrator().HasTable(&model.MessageTrace{}) {
		var total int64
		if err := r.db.WithContext(ctx).Table("message_trace").
			Where("tenant_id = ? AND node = ? AND created_at >= ? AND created_at <= ?", tid, "ai_trigger_decision", since, asOf).
			Count(&total).Error; err != nil {
			return nil, err
		}
		var silent int64
		if err := r.db.WithContext(ctx).Table("message_trace").
			Where("tenant_id = ? AND node = ? AND created_at >= ? AND created_at <= ? AND status = ? AND COALESCE(output::jsonb->>'reason', '') IN ('group_not_authorized','group_identity_unknown','no_actionable_request','clarification_already_sent','reply_paused','reply_binding_changed')",
				tid, "ai_trigger_decision", since, asOf, "skipped").
			Count(&silent).Error; err != nil {
			return nil, err
		}
		snapshot.ReplyDecisions = total
		snapshot.ReplySilent = silent
		if total >= silent {
			snapshot.ReplyAnswered = total - silent
		}
	}
	if r.db.Migrator().HasTable(&model.ReplyDispatchDecision{}) {
		var row struct {
			Total     int64
			Confirmed int64
			Pending   int64
			Unknown   int64
		}
		if err := r.db.WithContext(ctx).Table("reply_dispatch_decisions").
			Select(`COUNT(*) AS total,
				COALESCE(SUM(CASE WHEN decision = 'confirmed' AND delivery_status = 'confirmed' THEN 1 ELSE 0 END), 0) AS confirmed,
				COALESCE(SUM(CASE WHEN delivery_status = 'pending' THEN 1 ELSE 0 END), 0) AS pending,
				COALESCE(SUM(CASE WHEN delivery_status = 'unknown' THEN 1 ELSE 0 END), 0) AS unknown`).
			Where("tenant_id = ? AND created_at >= ? AND created_at <= ?", tid, since, asOf).
			Scan(&row).Error; err != nil {
			return nil, err
		}
		snapshot.ReplyDispatchTotal = row.Total
		snapshot.ReplyConfirmed = row.Confirmed
		snapshot.ReplyDispatchPending = row.Pending
		snapshot.ReplyDispatchUnknown = row.Unknown
	}
	if r.db.Migrator().HasTable(&model.AgentQualityReceipt{}) {
		var receipts []model.AgentQualityReceipt
		if err := r.db.WithContext(ctx).
			Where("tenant_id = ? AND received_at >= ? AND received_at <= ?", tid, since, asOf).
			Order("id ASC").Find(&receipts).Error; err != nil {
			return nil, err
		}
		deadlines := map[string]time.Duration{
			model.AgentQualityModuleReply:   AgentQualityReplyDeadline,
			model.AgentQualityModuleLead:    AgentQualityLeadDeadline,
			model.AgentQualityModuleProfile: AgentQualityProfileDeadline,
		}
		for _, receipt := range receipts {
			deadline, ok := deadlines[receipt.Module]
			if !ok {
				continue
			}
			bucket := snapshot.Timeliness[receipt.Module]
			if receipt.Eligibility == "unknown" {
				if !receipt.ReceivedAt.Add(deadline).After(asOf) {
					bucket.Unknown++
				}
				snapshot.Timeliness[receipt.Module] = bucket
				continue
			}
			if receipt.Eligibility != "eligible" {
				snapshot.Timeliness[receipt.Module] = bucket
				continue
			}
			dueAt := receipt.ReceivedAt.Add(deadline)
			if dueAt.After(asOf) {
				bucket.NotDue++
				snapshot.Timeliness[receipt.Module] = bucket
				continue
			}
			bucket.Due++
			if receipt.FirstCompletedAt != nil && !receipt.FirstCompletedAt.After(dueAt) {
				bucket.OnTime++
			} else if receipt.FirstCompletedAt != nil {
				bucket.Late++
			} else {
				bucket.Pending++
			}
			snapshot.Timeliness[receipt.Module] = bucket
		}
	}
	for _, module := range []string{model.AgentQualityModuleReply, model.AgentQualityModuleLead, model.AgentQualityModuleProfile} {
		if _, exists := snapshot.Timeliness[module]; !exists {
			snapshot.Timeliness[module] = model.AgentQualityTimeliness{}
		}
	}
	if r.db.Migrator().HasTable(&model.AgentQualitySample{}) {
		var samples []model.AgentQualitySample
		if err := r.db.WithContext(ctx).
			Where("tenant_id = ? AND selected = ? AND audit_at >= ? AND audit_at <= ?", tid, true, since, asOf).
			Order("id ASC").Find(&samples).Error; err != nil {
			return nil, err
		}
		ids := make([]uint, 0, len(samples))
		for _, sample := range samples {
			ids = append(ids, sample.ID)
		}
		verdicts, err := r.listVerdicts(ctx, tid, ids)
		if err != nil {
			return nil, err
		}
		for _, sample := range samples {
			snapshot.ReviewedSamples = append(snapshot.ReviewedSamples, model.AgentQualityReviewedSample{AgentQualitySample: sample, Verdicts: verdicts[sample.ID]})
		}
	}
	return snapshot, nil
}

const (
	AgentQualityReplyDeadline   = 5 * time.Minute
	AgentQualityLeadDeadline    = 15 * time.Minute
	AgentQualityProfileDeadline = 30 * time.Minute
)

func (r *messageJourneyRepo) QualityMetricsSnapshot(ctx context.Context, since, asOf time.Time) (*model.AgentQualityMetricsSnapshot, error) {
	return NewAgentQualitySampleRepository(r.db).QualityMetricsSnapshot(ctx, since, asOf)
}
