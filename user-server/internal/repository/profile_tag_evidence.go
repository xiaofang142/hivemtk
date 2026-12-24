package repository

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
)

var ErrProfileTagTenantRequired = errors.New("画像标签证据缺少租户上下文")

var ErrProfileEvidenceChanged = errors.New("画像证据原文在提交前发生变化")

type ProfileTagEvidenceRepository interface {
	CurrentPolicy(context.Context, string, uint, uint) (*model.ProfileEvidencePolicy, error)
	GetReceipt(context.Context, uint) (*model.ProfileTagReceipt, error)
	RegisterReceipt(context.Context, *model.ProfileTagReceipt) error
	SaveReceipt(context.Context, *model.ProfileTagReceipt, time.Time) error
	CreateEvidence(context.Context, *model.ProfileTagEvidence) error
	ListEvidenceByCustomer(context.Context, string) ([]*model.ProfileTagEvidence, error)
	ListVocabulary(context.Context, uint, uint) ([]model.ProfileTagVocabulary, error)
	CreateSuggestion(context.Context, *model.ProfileTagSuggestion) error
	ListSuggestions(context.Context, uint, string, int) ([]*model.ProfileTagSuggestion, int64, error)
	GetSuggestion(context.Context, uint) (*model.ProfileTagSuggestion, error)
	CurrentVocabularyVersion(context.Context, uint) (uint, error)
	VocabularyVersionAt(context.Context, uint, string, time.Time) (uint, error)
	ValidateStoredEvidence(context.Context, []*model.ProfileTagEvidence) (map[uint]bool, error)
	DecideSuggestion(context.Context, uint, uint, string, string, string, string, uint, time.Time) (*model.ProfileTagSuggestion, error)
	ListMessagesForEvidence(context.Context, *model.MessageHub) ([]model.MessageHub, error)
	ListMessagesForBatchEvidence(context.Context, *model.MessageHub, int) ([]model.MessageHub, error)
	ValidateMessageEvidence(context.Context, *model.MessageHub, []uint) ([]model.MessageHub, error)
	PersistResult(context.Context, *model.Customer, []*model.CustomerTagAssignment, []*model.ProfileTagEvidence, []*model.ProfileTagSuggestion, *model.ProfileTagReceipt, time.Time) error
}

type profileTagEvidenceRepository struct {
	db *gorm.DB
}

func NewProfileTagEvidenceRepository() ProfileTagEvidenceRepository {
	return &profileTagEvidenceRepository{db: dbutil.GetDB()}
}

func NewProfileTagEvidenceRepositoryWithDB(db *gorm.DB) ProfileTagEvidenceRepository {
	return &profileTagEvidenceRepository{db: db}
}

func profileTagEvidenceTenant(ctx context.Context) (uint, error) {
	id, ok := tenant.FromContext(ctx)
	if !ok || id == 0 || tenant.IsSystemScope(ctx) {
		return 0, ErrProfileTagTenantRequired
	}
	return id, nil
}

func (r *profileTagEvidenceRepository) scoped(ctx context.Context) (*gorm.DB, uint, error) {
	if r == nil || r.db == nil {
		return nil, 0, gorm.ErrInvalidDB
	}
	id, err := profileTagEvidenceTenant(ctx)
	if err != nil {
		return nil, 0, err
	}
	return r.db.Session(&gorm.Session{NewDB: true, Context: ctx}).Where("tenant_id = ?", id), id, nil
}

func (r *profileTagEvidenceRepository) CurrentPolicy(ctx context.Context, platform string, accountID, agentID uint) (*model.ProfileEvidencePolicy, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var policy model.ProfileEvidencePolicy
	err = db.Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND module = ? AND agent_id = ? AND is_current = ?", tenantID, accountID, "profile", agentID, true).
		Order("version DESC").First(&policy).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &policy, nil
}

func (r *profileTagEvidenceRepository) GetReceipt(ctx context.Context, hubID uint) (*model.ProfileTagReceipt, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var receipt model.ProfileTagReceipt
	err = db.Where("tenant_id = ? AND hub_id = ? AND module = ?", tenantID, hubID, "profile").First(&receipt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &receipt, nil
}

func (r *profileTagEvidenceRepository) RegisterReceipt(ctx context.Context, receipt *model.ProfileTagReceipt) error {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if receipt == nil || receipt.HubID == 0 {
		return errors.New("画像收据缺少 Hub")
	}
	receipt.TenantID = tenantID
	receipt.Module = "profile"
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(receipt).Error
}

func (r *profileTagEvidenceRepository) SaveReceipt(ctx context.Context, receipt *model.ProfileTagReceipt, completedAt time.Time) error {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if receipt == nil || receipt.HubID == 0 {
		return errors.New("画像收据缺少 Hub")
	}
	receipt.TenantID = tenantID
	receipt.Module = "profile"
	if receipt.EffectStatus == "" {
		receipt.EffectStatus = "none"
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}, {Name: "module"}},
			DoUpdates: clause.Assignments(map[string]any{
				"account_id": receipt.AccountID, "agent_id": receipt.AgentID,
				"policy_version": receipt.PolicyVersion, "eligibility": receipt.Eligibility,
				"partition": receipt.Partition, "result_code": receipt.ResultCode,
				"effect_status": receipt.EffectStatus,
			}),
		}).Create(receipt).Error; err != nil {
			return err
		}
		if completedAt.IsZero() {
			return nil
		}
		return tx.Model(&model.ProfileTagReceipt{}).
			Where("tenant_id = ? AND hub_id = ? AND module = ? AND first_completed_at IS NULL", tenantID, receipt.HubID, "profile").
			Update("first_completed_at", completedAt).Error
	})
}

func (r *profileTagEvidenceRepository) CreateEvidence(ctx context.Context, evidence *model.ProfileTagEvidence) error {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if evidence == nil || evidence.EvidenceHubID == 0 || evidence.TriggerHubID == 0 {
		return errors.New("画像证据缺少 Hub")
	}
	evidence.TenantID = tenantID
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(evidence).Error
}

func (r *profileTagEvidenceRepository) ListEvidenceByCustomer(ctx context.Context, customerID string) ([]*model.ProfileTagEvidence, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var rows []*model.ProfileTagEvidence
	if err := db.Where("tenant_id = ? AND customer_id = ?", tenantID, customerID).Order("processed_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *profileTagEvidenceRepository) ListVocabulary(ctx context.Context, accountID, version uint) ([]model.ProfileTagVocabulary, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var words []model.ProfileTagVocabulary
	err = db.Where("tenant_id = ? AND account_id = ? AND version = ?", tenantID, accountID, version).
		Order("name ASC").Find(&words).Error
	return words, err
}

func (r *profileTagEvidenceRepository) CurrentVocabularyVersion(ctx context.Context, accountID uint) (uint, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return 0, err
	}
	var version uint
	err = db.Model(&model.ProfileTagVocabulary{}).
		Where("tenant_id = ? AND account_id = ?", tenantID, accountID).
		Select("COALESCE(MAX(version), 0)").Scan(&version).Error
	return version, err
}

func (r *profileTagEvidenceRepository) VocabularyVersionAt(ctx context.Context, accountID uint, platform string, receivedAt time.Time) (uint, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return 0, err
	}
	if receivedAt.IsZero() {
		return 0, nil
	}
	var version uint
	err = db.Model(&model.ProfileTagVocabulary{}).Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND created_at <= ?", tenantID, accountID, receivedAt).
		Select("COALESCE(MAX(version), 0)").Scan(&version).Error
	return version, err
}

func (r *profileTagEvidenceRepository) ValidateStoredEvidence(ctx context.Context, evidence []*model.ProfileTagEvidence) (map[uint]bool, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	validByEvidenceID := make(map[uint]bool, len(evidence))
	ids := make(map[uint]struct{}, len(evidence)*2)
	for _, item := range evidence {
		if item == nil || item.ID == 0 || item.TenantID != tenantID || item.TriggerHubID == 0 || item.EvidenceHubID == 0 {
			continue
		}
		ids[item.TriggerHubID] = struct{}{}
		ids[item.EvidenceHubID] = struct{}{}
	}
	if len(ids) == 0 {
		return validByEvidenceID, nil
	}
	orderedIDs := make([]uint, 0, len(ids))
	for id := range ids {
		orderedIDs = append(orderedIDs, id)
	}
	sort.Slice(orderedIDs, func(left, right int) bool { return orderedIDs[left] < orderedIDs[right] })
	var sources []model.MessageHub
	if err := db.Model(&model.MessageHub{}).Where("tenant_id = ? AND id IN ?", tenantID, orderedIDs).Find(&sources).Error; err != nil {
		return nil, err
	}
	sourceByID := make(map[uint]model.MessageHub, len(sources))
	for _, source := range sources {
		sourceByID[source.ID] = source
	}
	for _, item := range evidence {
		if item == nil || item.ID == 0 || item.TenantID != tenantID {
			continue
		}
		trigger, triggerExists := sourceByID[item.TriggerHubID]
		source, sourceExists := sourceByID[item.EvidenceHubID]
		if !triggerExists || !sourceExists || !validPersistedProfileEvidenceSource(&trigger, &source) ||
			item.Platform != source.Platform || !persistedProfileEvidenceAccountMatches(item.AccountID, &source) ||
			item.ConversationID != persistedProfileEvidenceConversation(&trigger) {
			continue
		}
		checksum := sha256.Sum256([]byte(source.Content))
		validByEvidenceID[item.ID] = item.EvidenceSHA256 == fmt.Sprintf("%x", checksum[:])
	}
	return validByEvidenceID, nil
}

func (r *profileTagEvidenceRepository) CreateSuggestion(ctx context.Context, suggestion *model.ProfileTagSuggestion) error {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if suggestion == nil || suggestion.RequestID == "" || suggestion.TriggerHubID == 0 {
		return errors.New("画像标签建议缺少请求标识或触发 Hub")
	}
	suggestion.TenantID = tenantID
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(suggestion).Error
}

func (r *profileTagEvidenceRepository) ListSuggestions(ctx context.Context, accountID uint, status string, limit int) ([]*model.ProfileTagSuggestion, int64, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := db.Model(&model.ProfileTagSuggestion{}).Where("tenant_id = ? AND account_id = ?", tenantID, accountID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	var suggestions []*model.ProfileTagSuggestion
	err = query.Order("created_at DESC, id DESC").Limit(limit).Find(&suggestions).Error
	return suggestions, total, err
}

func (r *profileTagEvidenceRepository) GetSuggestion(ctx context.Context, id uint) (*model.ProfileTagSuggestion, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var suggestion model.ProfileTagSuggestion
	err = db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&suggestion).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrProfileTagSuggestionNotFound
	}
	if err != nil {
		return nil, err
	}
	return &suggestion, nil
}

func (r *profileTagEvidenceRepository) DecideSuggestion(ctx context.Context, id, operatorID uint, requestID, decision, canonicalTag, category string, vocabularyVersion uint, now time.Time) (*model.ProfileTagSuggestion, error) {
	initialDB, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	var initial model.ProfileTagSuggestion
	if err := initialDB.Where("tenant_id = ? AND id = ?", tenantID, id).Take(&initial).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrProfileTagSuggestionNotFound
		}
		return nil, err
	}
	lockDigest := sha256.Sum256([]byte(fmt.Sprintf("profile-vocabulary:%d:%d:%s", tenantID, initial.AccountID, initial.Platform)))
	lockKey := int64(binary.BigEndian.Uint64(lockDigest[:8]) & 0x7fffffffffffffff)
	var suggestion model.ProfileTagSuggestion
	err = r.db.Session(&gorm.Session{NewDB: true, Context: ctx}).Transaction(func(tx *gorm.DB) error {
		if err := dbutil.AcquireAdvisoryXactLock(ctx, tx, lockKey, 5*time.Second); err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, id).First(&suggestion).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrProfileTagSuggestionNotFound
			}
			return err
		}
		if suggestion.Status != "pending" {
			payloadHash := profileTagSuggestionDecisionHash(decision, canonicalTag, category, vocabularyVersion)
			if suggestion.DecisionRequestID == requestID && suggestion.DecisionPayloadHash == payloadHash {
				return nil
			}
			return ErrProfileTagSuggestionConflict
		}
		var currentVersion uint
		if err := tx.Model(&model.ProfileTagVocabulary{}).Scopes(messageHubGroupScope(suggestion.Platform)).Where("tenant_id = ? AND account_id = ?", tenantID, suggestion.AccountID).
			Select("COALESCE(MAX(version), 0)").Scan(&currentVersion).Error; err != nil {
			return err
		}
		if currentVersion != vocabularyVersion {
			return ErrProfileTagSuggestionConflict
		}
		publishedVersion := currentVersion
		if decision == "map" || decision == "create" {
			var currentWords []model.ProfileTagVocabulary
			if currentVersion > 0 {
				if err := tx.Scopes(messageHubGroupScope(suggestion.Platform)).Where("tenant_id = ? AND account_id = ? AND version = ?", tenantID, suggestion.AccountID, currentVersion).Order("name ASC").Find(&currentWords).Error; err != nil {
					return err
				}
			}
			publishedVersion++
			publishedAt := time.Now().UTC()
			publishedWords := make([]model.ProfileTagVocabulary, 0, len(currentWords)+1)
			mapped := false
			for _, word := range currentWords {
				word.ID = 0
				word.Version = publishedVersion
				word.CreatedAt = publishedAt
				if decision == "map" && strings.EqualFold(word.Name, canonicalTag) {
					if !containsProfileTag(word.Synonyms, suggestion.Name) {
						word.Synonyms = append(word.Synonyms, suggestion.Name)
					}
					mapped = true
				}
				if decision == "create" && strings.EqualFold(word.Name, canonicalTag) {
					return ErrProfileTagSuggestionConflict
				}
				publishedWords = append(publishedWords, word)
			}
			if decision == "map" && !mapped {
				return ErrProfileTagSuggestionConflict
			}
			if decision == "create" {
				synonyms := model.JSONStrings{}
				if !strings.EqualFold(strings.TrimSpace(suggestion.Name), strings.TrimSpace(canonicalTag)) {
					synonyms = append(synonyms, suggestion.Name)
				}
				publishedWords = append(publishedWords, model.ProfileTagVocabulary{TenantID: tenantID, Platform: suggestion.Platform, AccountID: suggestion.AccountID, Version: publishedVersion, Name: canonicalTag, Category: category, Synonyms: synonyms, CreatedAt: publishedAt})
			}
			if err := tx.Create(&publishedWords).Error; err != nil {
				return err
			}
		}
		updates := map[string]any{
			"status": "decided", "decision": decision, "decision_request_id": requestID,
			"decision_payload_hash": profileTagSuggestionDecisionHash(decision, canonicalTag, category, vocabularyVersion),
			"canonical_tag":         canonicalTag, "vocabulary_version": publishedVersion,
			"decided_by": operatorID, "decided_at": now,
		}
		if err := tx.Model(&model.ProfileTagSuggestion{}).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, "pending").Updates(updates).Error; err != nil {
			return err
		}
		suggestion.Status = "decided"
		suggestion.Decision = decision
		suggestion.DecisionRequestID = requestID
		suggestion.DecisionPayloadHash = profileTagSuggestionDecisionHash(decision, canonicalTag, category, vocabularyVersion)
		suggestion.CanonicalTag = canonicalTag
		suggestion.VocabularyVersion = publishedVersion
		suggestion.DecidedBy = operatorID
		suggestion.DecidedAt = &now
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &suggestion, nil
}

var ErrProfileTagSuggestionConflict = errors.New("画像标签建议已被其他请求审核")

var ErrProfileTagSuggestionNotFound = errors.New("画像标签建议不存在")

func profileTagSuggestionDecisionHash(decision, canonicalTag, category string, vocabularyVersion uint) string {
	payload := fmt.Sprintf("%s\x00%s\x00%s\x00%d", decision, canonicalTag, category, vocabularyVersion)
	checksum := sha256.Sum256([]byte(payload))
	return fmt.Sprintf("%x", checksum[:])
}

func containsProfileTag(tags model.JSONStrings, candidate string) bool {
	for _, tag := range tags {
		if strings.EqualFold(strings.TrimSpace(tag), strings.TrimSpace(candidate)) {
			return true
		}
	}
	return false
}

func (r *profileTagEvidenceRepository) ListMessagesForEvidence(ctx context.Context, trigger *model.MessageHub) ([]model.MessageHub, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	if trigger == nil || trigger.ID == 0 || trigger.SenderID == "" {
		return nil, errors.New("画像证据读取缺少稳定身份")
	}
	if trigger.IsGroup && strings.TrimSpace(trigger.GroupID) == "" {
		return nil, errors.New("群画像证据缺少稳定群 ID")
	}
	if !trigger.IsGroup && strings.TrimSpace(trigger.ConversationID) == "" {
		return nil, errors.New("私聊画像证据缺少稳定会话 ID")
	}
	var storedTrigger model.MessageHub
	if err := profileEvidenceSourceQuery(db, tenantID, trigger).Where("id = ?", trigger.ID).Take(&storedTrigger).Error; err != nil {
		return nil, errors.New("画像触发消息不在稳定证据范围")
	}
	listDB, listTenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var messages []model.MessageHub
	err = profileEvidenceSourceQuery(listDB, listTenantID, trigger).Where("id <> ?", trigger.ID).
		Order("COALESCE(NULLIF(occurred_at, TIMESTAMP '0001-01-01 00:00:00'), NULLIF(sent_at, TIMESTAMP '0001-01-01 00:00:00'), created_at) DESC, COALESCE(client_seq, 0) DESC, id DESC").
		Limit(customerProfileEvidenceHistoryLimit - 1).Find(&messages).Error
	if err != nil {
		return nil, err
	}
	messages = append(messages, storedTrigger)
	sort.SliceStable(messages, func(left, right int) bool {
		leftTime, rightTime := profileNaturalTime(&messages[left]), profileNaturalTime(&messages[right])
		if !leftTime.Equal(rightTime) {
			return leftTime.Before(rightTime)
		}
		leftSequence, rightSequence := profileClientSequence(&messages[left]), profileClientSequence(&messages[right])
		if leftSequence != rightSequence {
			return leftSequence < rightSequence
		}
		return messages[left].ID < messages[right].ID
	})
	return messages, nil
}

func (r *profileTagEvidenceRepository) ListMessagesForBatchEvidence(ctx context.Context, trigger *model.MessageHub, limit int) ([]model.MessageHub, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	if trigger == nil || trigger.ID == 0 || trigger.SenderID == "" {
		return nil, errors.New("画像证据批量读取缺少稳定身份")
	}
	if trigger.IsGroup && strings.TrimSpace(trigger.GroupID) == "" {
		return nil, errors.New("群画像证据缺少稳定群 ID")
	}
	if !trigger.IsGroup && strings.TrimSpace(trigger.ConversationID) == "" {
		return nil, errors.New("私聊画像证据缺少稳定会话 ID")
	}
	if limit <= 0 || limit > 400 {
		limit = customerProfileEvidenceHistoryLimit
	}
	var storedTrigger model.MessageHub
	if err := profileEvidenceSourceQuery(db, tenantID, trigger).Where("id = ?", trigger.ID).Take(&storedTrigger).Error; err != nil {
		return nil, errors.New("画像触发消息不在稳定证据范围")
	}
	listDB, listTenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var messages []model.MessageHub
	err = profileEvidenceSourceQuery(listDB, listTenantID, trigger).
		Order("COALESCE(NULLIF(occurred_at, TIMESTAMP '0001-01-01 00:00:00'), NULLIF(sent_at, TIMESTAMP '0001-01-01 00:00:00'), created_at) DESC, COALESCE(client_seq, 0) DESC, id DESC").
		Limit(limit).Find(&messages).Error
	if err != nil {
		return nil, err
	}
	sort.SliceStable(messages, func(left, right int) bool {
		leftTime, rightTime := profileNaturalTime(&messages[left]), profileNaturalTime(&messages[right])
		if !leftTime.Equal(rightTime) {
			return leftTime.Before(rightTime)
		}
		leftSequence, rightSequence := profileClientSequence(&messages[left]), profileClientSequence(&messages[right])
		if leftSequence != rightSequence {
			return leftSequence < rightSequence
		}
		return messages[left].ID < messages[right].ID
	})
	return messages, nil
}

func profileEvidenceSourceQuery(db *gorm.DB, tenantID uint, trigger *model.MessageHub) *gorm.DB {
	query := db.Model(&model.MessageHub{}).Scopes(messageHubGroupScope(trigger.Platform)).Where("tenant_id = ? AND account_id = ? AND is_group = ? AND direction = ? AND is_ai_reply = ? AND recalled_at IS NULL AND sender_id = ? AND (created_at, id) <= (?, ?) AND (COALESCE(NULLIF(occurred_at, TIMESTAMP '0001-01-01 00:00:00'), NULLIF(sent_at, TIMESTAMP '0001-01-01 00:00:00'), created_at), COALESCE(client_seq, 0), id) <= (?, ?, ?) AND BTRIM(content) <> '' AND (msg_type = '' OR msg_type = ?)",
		tenantID, trigger.AccountID, trigger.IsGroup, "inbound", false, trigger.SenderID, trigger.CreatedAt, trigger.ID, profileNaturalTime(trigger), profileClientSequence(trigger), trigger.ID, model.MsgTypeText,
	)
	if trigger.IsGroup {
		return query.Where("group_id = ? AND visibility = ?", trigger.GroupID, model.VisibilityPublic)
	}
	return query.Where("conversation_id = ?", trigger.ConversationID)
}

func (r *profileTagEvidenceRepository) ValidateMessageEvidence(ctx context.Context, trigger *model.MessageHub, evidenceIDs []uint) ([]model.MessageHub, error) {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	if trigger == nil || trigger.ID == 0 || len(evidenceIDs) == 0 {
		return nil, errors.New("画像结果缺少本人证据")
	}
	unique := make(map[uint]struct{}, len(evidenceIDs))
	for _, id := range evidenceIDs {
		if id == 0 {
			return nil, errors.New("画像结果包含无效证据编号")
		}
		if _, exists := unique[id]; exists {
			return nil, errors.New("画像结果包含重复证据编号")
		}
		unique[id] = struct{}{}
	}
	if _, ok := unique[trigger.ID]; !ok {
		return nil, errors.New("画像结果未引用触发原文")
	}
	if trigger.IsGroup && strings.TrimSpace(trigger.GroupID) == "" {
		return nil, errors.New("群画像证据缺少稳定群 ID")
	}
	if !trigger.IsGroup && strings.TrimSpace(trigger.ConversationID) == "" {
		return nil, errors.New("私聊画像证据缺少稳定会话 ID")
	}
	query := db.Clauses(clause.Locking{Strength: "UPDATE"}).Scopes(messageHubGroupScope(trigger.Platform)).Where("tenant_id = ? AND id IN ? AND account_id = ? AND is_group = ? AND direction = ? AND is_ai_reply = ? AND recalled_at IS NULL AND sender_id = ? AND (created_at, id) <= (?, ?) AND (COALESCE(NULLIF(occurred_at, TIMESTAMP '0001-01-01 00:00:00'), NULLIF(sent_at, TIMESTAMP '0001-01-01 00:00:00'), created_at), COALESCE(client_seq, 0), id) <= (?, ?, ?) AND BTRIM(content) <> '' AND (msg_type = '' OR msg_type = ?)",
		tenantID, evidenceIDs, trigger.AccountID, trigger.IsGroup, "inbound", false, trigger.SenderID, trigger.CreatedAt, trigger.ID,
		profileNaturalTime(trigger), profileClientSequence(trigger), trigger.ID, model.MsgTypeText,
	)
	if trigger.IsGroup {
		query = query.Where("group_id = ? AND visibility = ?", trigger.GroupID, model.VisibilityPublic)
	} else {
		query = query.Where("conversation_id = ?", trigger.ConversationID)
	}
	var messages []model.MessageHub
	if err := query.Find(&messages).Error; err != nil {
		return nil, err
	}
	if len(messages) != len(unique) {
		return nil, errors.New("画像证据已删除或越过入库和发送时间边界")
	}
	return messages, nil
}

func (r *profileTagEvidenceRepository) PersistResult(ctx context.Context, customer *model.Customer, assignments []*model.CustomerTagAssignment, evidence []*model.ProfileTagEvidence, suggestions []*model.ProfileTagSuggestion, receipt *model.ProfileTagReceipt, completedAt time.Time) error {
	db, tenantID, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := validateProfileEvidenceForPersist(tx, tenantID, evidence, suggestions); err != nil {
			return err
		}
		assignmentIDs := make(map[string]string, len(assignments))
		if customer != nil && (len(assignments) > 0 || len(evidence) > 0 || len(suggestions) > 0) {
			if strings.TrimSpace(customer.UnifiedID) == "" {
				return errors.New("画像标签结果缺少稳定客户身份")
			}
			var existing model.Customer
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND unified_id = ?", tenantID, customer.UnifiedID).First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				customer.TenantID = tenantID
				if err := tx.Create(customer).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			} else {
				*customer = existing
			}
			tags := model.GetCustomerTags(customer)
			seen := make(map[string]struct{}, len(tags))
			for _, tag := range tags {
				seen[strings.ToLower(strings.TrimSpace(tag))] = struct{}{}
			}
			for _, assignment := range assignments {
				if assignment == nil || strings.TrimSpace(assignment.Tag) == "" {
					continue
				}
				assignment.TenantID = tenantID
				assignment.CustomerID = customer.ID
				var existingAssignment model.CustomerTagAssignment
				assignmentErr := tx.Where("tenant_id = ? AND customer_id = ? AND tag = ?", tenantID, customer.ID, assignment.Tag).First(&existingAssignment).Error
				if assignmentErr != nil && !errors.Is(assignmentErr, gorm.ErrRecordNotFound) {
					return assignmentErr
				}
				if assignmentErr == nil && existingAssignment.Source == "user" {
					continue
				}
				if err := tx.Clauses(clause.OnConflict{
					Columns: []clause.Column{{Name: "tenant_id"}, {Name: "customer_id"}, {Name: "tag"}},
					DoUpdates: clause.Assignments(map[string]any{
						"category":   gorm.Expr("COALESCE(NULLIF(EXCLUDED.category, ''), customer_tag_assignments.category)"),
						"source":     gorm.Expr("COALESCE(NULLIF(EXCLUDED.source, ''), customer_tag_assignments.source)"),
						"confidence": gorm.Expr("GREATEST(customer_tag_assignments.confidence, ?)", assignment.Confidence),
					}),
				}).Create(assignment).Error; err != nil {
					return err
				}
				var storedAssignment model.CustomerTagAssignment
				if err := tx.Where("tenant_id = ? AND customer_id = ? AND tag = ?", tenantID, customer.ID, assignment.Tag).Take(&storedAssignment).Error; err != nil {
					return err
				}
				assignmentIDs[assignment.Tag] = storedAssignment.ID
				key := strings.ToLower(strings.TrimSpace(assignment.Tag))
				if _, exists := seen[key]; !exists {
					tags = append(tags, assignment.Tag)
					seen[key] = struct{}{}
				}
			}
			if err := model.SetCustomerTags(customer, tags); err != nil {
				return err
			}
			if err := tx.Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", tenantID, customer.ID).Update("tags", customer.Tags).Error; err != nil {
				return err
			}
		}
		for _, row := range evidence {
			if row == nil {
				continue
			}
			row.TenantID = tenantID
			if customer != nil {
				row.CustomerID = customer.ID
			}
			if assignmentID := assignmentIDs[row.Tag]; assignmentID != "" {
				row.AssignmentID = assignmentID
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error; err != nil {
				return err
			}
		}
		for _, row := range suggestions {
			if row == nil {
				continue
			}
			row.TenantID = tenantID
			if customer != nil {
				row.CustomerID = customer.ID
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error; err != nil {
				return err
			}
		}
		if receipt == nil {
			return nil
		}
		receipt.TenantID = tenantID
		receipt.Module = "profile"
		if receipt.EffectStatus == "" {
			receipt.EffectStatus = "none"
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "tenant_id"}, {Name: "hub_id"}, {Name: "module"}},
			DoUpdates: clause.Assignments(map[string]any{
				"account_id": receipt.AccountID, "agent_id": receipt.AgentID,
				"policy_version": receipt.PolicyVersion, "eligibility": receipt.Eligibility,
				"partition": receipt.Partition, "result_code": receipt.ResultCode,
				"effect_status": receipt.EffectStatus,
			}),
		}).Create(receipt).Error; err != nil {
			return err
		}
		if completedAt.IsZero() {
			return nil
		}
		return tx.Model(&model.ProfileTagReceipt{}).
			Where("tenant_id = ? AND hub_id = ? AND module = ? AND first_completed_at IS NULL", tenantID, receipt.HubID, "profile").
			Update("first_completed_at", completedAt).Error
	})
}

func validateProfileEvidenceForPersist(tx *gorm.DB, tenantID uint, evidence []*model.ProfileTagEvidence, suggestions []*model.ProfileTagSuggestion) error {
	ids := make(map[uint]struct{})
	for _, item := range evidence {
		if item == nil || item.TriggerHubID == 0 || item.EvidenceHubID == 0 || item.EvidenceSHA256 == "" {
			return ErrProfileEvidenceChanged
		}
		ids[item.TriggerHubID] = struct{}{}
		ids[item.EvidenceHubID] = struct{}{}
	}
	for _, item := range suggestions {
		if item == nil || item.TriggerHubID == 0 || len(item.EvidenceHubIDs) == 0 || len(item.EvidenceHashes) != len(item.EvidenceHubIDs) {
			return ErrProfileEvidenceChanged
		}
		ids[item.TriggerHubID] = struct{}{}
		for _, id := range item.EvidenceHubIDs {
			if id == 0 {
				return ErrProfileEvidenceChanged
			}
			ids[id] = struct{}{}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	orderedIDs := make([]uint, 0, len(ids))
	for id := range ids {
		orderedIDs = append(orderedIDs, id)
	}
	sort.Slice(orderedIDs, func(left, right int) bool { return orderedIDs[left] < orderedIDs[right] })
	var sources []model.MessageHub
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id IN ?", tenantID, orderedIDs).Order("id ASC").Find(&sources).Error; err != nil || len(sources) != len(orderedIDs) {
		return ErrProfileEvidenceChanged
	}
	sourceByID := make(map[uint]model.MessageHub, len(sources))
	for _, source := range sources {
		sourceByID[source.ID] = source
	}
	for _, item := range evidence {
		trigger, triggerExists := sourceByID[item.TriggerHubID]
		source, sourceExists := sourceByID[item.EvidenceHubID]
		if !triggerExists || !sourceExists || !validPersistedProfileEvidenceSource(&trigger, &source) ||
			item.Platform != source.Platform || !persistedProfileEvidenceAccountMatches(item.AccountID, &source) ||
			item.ConversationID != persistedProfileEvidenceConversation(&trigger) || item.PolicyVersion == 0 {
			return ErrProfileEvidenceChanged
		}
		checksum := sha256.Sum256([]byte(source.Content))
		if item.EvidenceSHA256 != fmt.Sprintf("%x", checksum[:]) {
			return ErrProfileEvidenceChanged
		}
	}
	for _, item := range suggestions {
		trigger, triggerExists := sourceByID[item.TriggerHubID]
		if !triggerExists || item.Platform != trigger.Platform || !persistedProfileEvidenceAccountMatches(item.AccountID, &trigger) ||
			item.ConversationID != persistedProfileEvidenceConversation(&trigger) || item.PolicyVersion == 0 {
			return ErrProfileEvidenceChanged
		}
		seen := make(map[uint]struct{}, len(item.EvidenceHubIDs))
		for _, evidenceID := range item.EvidenceHubIDs {
			if _, exists := seen[evidenceID]; exists {
				return ErrProfileEvidenceChanged
			}
			seen[evidenceID] = struct{}{}
			source, exists := sourceByID[evidenceID]
			if !exists || !validPersistedProfileEvidenceSource(&trigger, &source) {
				return ErrProfileEvidenceChanged
			}
			expectedHash, exists := item.EvidenceHashes[strconv.FormatUint(uint64(evidenceID), 10)].(string)
			checksum := sha256.Sum256([]byte(source.Content))
			if !exists || expectedHash != fmt.Sprintf("%x", checksum[:]) {
				return ErrProfileEvidenceChanged
			}
		}
		if _, includesTrigger := seen[item.TriggerHubID]; !includesTrigger {
			return ErrProfileEvidenceChanged
		}
	}
	return nil
}

func persistedProfileEvidenceConversation(hub *model.MessageHub) string {
	if hub.IsGroup {
		return strings.TrimSpace(hub.GroupID)
	}
	return strings.TrimSpace(hub.ConversationID)
}

func persistedProfileEvidenceAccountMatches(accountID uint, hub *model.MessageHub) bool {
	parsedAccountID, err := strconv.ParseUint(strings.TrimSpace(hub.AccountID), 10, 64)
	return err == nil && uint(parsedAccountID) == accountID
}

func profileEvidenceArrivalAfter(candidate, trigger *model.MessageHub) bool {
	if candidate.CreatedAt.After(trigger.CreatedAt) {
		return true
	}
	return candidate.CreatedAt.Equal(trigger.CreatedAt) && candidate.ID > trigger.ID
}

func validPersistedProfileEvidenceSource(trigger, source *model.MessageHub) bool {
	if trigger == nil || source == nil || trigger.ID == 0 || source.ID == 0 ||
		trigger.TenantID != source.TenantID || trigger.TenantID == 0 ||
		trigger.Platform != source.Platform || trigger.AccountID != source.AccountID ||
		trigger.SenderID != source.SenderID || trigger.IsGroup != source.IsGroup ||
		trigger.Direction != "inbound" || source.Direction != "inbound" ||
		trigger.IsAIReply || source.IsAIReply || trigger.RecalledAt != nil || source.RecalledAt != nil ||
		strings.TrimSpace(trigger.Content) == "" || strings.TrimSpace(source.Content) == "" ||
		trigger.CreatedAt.IsZero() || profileEvidenceArrivalAfter(source, trigger) ||
		naturalProfileEvidenceAfter(source, trigger) {
		return false
	}
	if (trigger.MsgType != "" && trigger.MsgType != model.MsgTypeText) || (source.MsgType != "" && source.MsgType != model.MsgTypeText) {
		return false
	}
	if trigger.IsGroup {
		return strings.TrimSpace(trigger.GroupID) != "" && trigger.GroupID == source.GroupID &&
			trigger.Visibility == model.VisibilityPublic && source.Visibility == model.VisibilityPublic
	}
	return strings.TrimSpace(trigger.ConversationID) != "" && trigger.ConversationID == source.ConversationID
}

func naturalProfileEvidenceAfter(candidate, trigger *model.MessageHub) bool {
	left, right := profileNaturalTime(candidate), profileNaturalTime(trigger)
	if left.After(right) {
		return true
	}
	if !left.Equal(right) {
		return false
	}
	leftSequence, rightSequence := profileClientSequence(candidate), profileClientSequence(trigger)
	if leftSequence != rightSequence {
		return leftSequence > rightSequence
	}
	return candidate.ID > trigger.ID
}

func profileNaturalTime(hub *model.MessageHub) time.Time {
	if hub.OccurredAt != nil && !hub.OccurredAt.IsZero() {
		return *hub.OccurredAt
	}
	if !hub.SentAt.IsZero() {
		return hub.SentAt
	}
	return hub.CreatedAt
}

func profileClientSequence(hub *model.MessageHub) int64 {
	if hub.ClientSeq == nil {
		return 0
	}
	return *hub.ClientSeq
}

const customerProfileEvidenceHistoryLimit = 80
