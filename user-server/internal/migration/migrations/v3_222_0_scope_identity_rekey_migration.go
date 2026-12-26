package migrations

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const scopeIdentityRekeyVersion = "v3.222.0"

type ScopeIdentityRekeyMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ScopeIdentityRekeyMigration)(nil)

func NewScopeIdentityRekeyMigration(db *gorm.DB) *ScopeIdentityRekeyMigration {
	return &ScopeIdentityRekeyMigration{db: db}
}

func (*ScopeIdentityRekeyMigration) Version() string {
	return scopeIdentityRekeyVersion
}

func (*ScopeIdentityRekeyMigration) Name() string {
	return "重算线索分析与回复批次的 scope 身份哈希"
}

func (*ScopeIdentityRekeyMigration) Description() string {
	return "按 canonical group_code 重算 lead_analysis_scopes 与 reply_message_scopes 的 scope_id 和 conversation_scope_id，合并重复 scope 并迁移关联收据、周期与批次，同时按会话分组修正 inbox_assignments.group_code"
}

func (m *ScopeIdentityRekeyMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return errors.New("scope identity rekey migration unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := rekeyLeadAnalysisScopes(tx); err != nil {
			return err
		}
		if err := rekeyReplyMessageScopes(tx); err != nil {
			return err
		}
		if err := repairInboxAssignmentGroupCodes(tx); err != nil {
			return err
		}
		return nil
	})
}

func (*ScopeIdentityRekeyMigration) Down(context.Context) error {
	return nil
}

func normalizeScopeIdentityGroupCode(code string) string {
	normalized := sourcechannel.GroupCode(code)
	if normalized == "" {
		return channelgroup.CodeCustom
	}
	return normalized
}

func leadConversationScopeDigest(tenantID uint, groupCode string, canonicalAccountID uint, isGroup bool, conversationID, module string) (string, error) {
	encoded, err := json.Marshal([]any{tenantID, groupCode, canonicalAccountID, isGroup, conversationID, module})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func leadSubjectStreamScopeDigest(tenantID uint, groupCode string, canonicalAccountID uint, module string, isGroup bool, conversationID, senderID, partition string) string {
	groupFlag := "private"
	if isGroup {
		groupFlag = "group"
	}
	values := []string{
		"lead-subject-stream-v1",
		strconv.FormatUint(uint64(tenantID), 10),
		groupCode,
		strconv.FormatUint(uint64(canonicalAccountID), 10),
		module,
		groupFlag,
		conversationID,
		senderID,
		partition,
	}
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

func replyMessageScopeDigest(tenantID uint, groupCode string, canonicalAccountID uint, namespace, accountID string, isGroup bool, conversationID string) (string, error) {
	encoded, err := json.Marshal([]any{tenantID, groupCode, canonicalAccountID, namespace, accountID, isGroup, conversationID})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

type leadScopeRekeyRow struct {
	ScopeID             string    `gorm:"column:scope_id"`
	TenantID            uint      `gorm:"column:tenant_id"`
	CanonicalAccountID  uint      `gorm:"column:canonical_account_id"`
	GroupCode           string    `gorm:"column:group_code"`
	Module              string    `gorm:"column:module"`
	IsGroup             bool      `gorm:"column:is_group"`
	ConversationID      string    `gorm:"column:conversation_id"`
	ConversationScopeID string    `gorm:"column:conversation_scope_id"`
	SenderID            string    `gorm:"column:sender_id"`
	Partition           string    `gorm:"column:partition"`
	CommittedHubID      int64     `gorm:"column:committed_hub_id"`
	ActiveCycleID       string    `gorm:"column:active_cycle_id"`
	CreatedAt           time.Time `gorm:"column:created_at"`
	UpdatedAt           time.Time `gorm:"column:updated_at"`
}

type leadScopeRekeyIdentity struct {
	ScopeID             string
	ConversationScopeID string
	GroupCode           string
	SenderID            string
	Partition           string
}

func (leadScopeRekeyRow) TableName() string { return "lead_analysis_scopes" }

func leadScopeRekeyIdentityFor(row leadScopeRekeyRow) (leadScopeRekeyIdentity, error) {
	groupCode := normalizeScopeIdentityGroupCode(row.GroupCode)
	conversationScopeID, err := leadConversationScopeDigest(row.TenantID, groupCode, row.CanonicalAccountID, row.IsGroup, row.ConversationID, row.Module)
	if err != nil {
		return leadScopeRekeyIdentity{}, err
	}
	identity := leadScopeRekeyIdentity{
		ScopeID:             conversationScopeID,
		ConversationScopeID: conversationScopeID,
		GroupCode:           groupCode,
	}
	if row.Module == "lead" && (row.SenderID != "" || row.Partition != "") {
		identity.ScopeID = leadSubjectStreamScopeDigest(row.TenantID, groupCode, row.CanonicalAccountID, row.Module,
			row.IsGroup, row.ConversationID, row.SenderID, row.Partition)
		identity.SenderID = row.SenderID
		identity.Partition = row.Partition
	}
	return identity, nil
}

func rekeyLeadAnalysisScopes(tx *gorm.DB) error {
	if !scopeRekeyHasColumns(tx, "lead_analysis_scopes", "scope_id", "tenant_id", "canonical_account_id", "group_code", "module", "is_group", "conversation_id", "conversation_scope_id", "sender_id", "partition", "committed_hub_id", "active_cycle_id", "created_at", "updated_at") {
		return nil
	}
	var rows []leadScopeRekeyRow
	if err := tx.Order("scope_id").Find(&rows).Error; err != nil {
		return fmt.Errorf("list lead analysis scopes: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	groups := make(map[string][]leadScopeRekeyRow)
	order := make([]string, 0)
	for _, row := range rows {
		identity, err := leadScopeRekeyIdentityFor(row)
		if err != nil {
			return fmt.Errorf("compute lead scope identity for %s: %w", row.ScopeID, err)
		}
		if _, exists := groups[identity.ScopeID]; !exists {
			order = append(order, identity.ScopeID)
		}
		groups[identity.ScopeID] = append(groups[identity.ScopeID], row)
	}
	for _, canonicalID := range order {
		if err := mergeLeadAnalysisScopeGroup(tx, canonicalID, groups[canonicalID]); err != nil {
			return err
		}
	}
	return nil
}

func mergeLeadAnalysisScopeGroup(tx *gorm.DB, canonicalID string, rows []leadScopeRekeyRow) error {
	tenantID := rows[0].TenantID
	scopeIDs := make([]string, 0, len(rows))
	var committedHubID int64
	var createdAt, updatedAt time.Time
	activeCycleCandidates := make([]string, 0, len(rows))
	for _, row := range rows {
		scopeIDs = append(scopeIDs, row.ScopeID)
		if row.CommittedHubID > committedHubID {
			committedHubID = row.CommittedHubID
		}
		if !row.CreatedAt.IsZero() && (createdAt.IsZero() || row.CreatedAt.Before(createdAt)) {
			createdAt = row.CreatedAt
		}
		if row.UpdatedAt.After(updatedAt) {
			updatedAt = row.UpdatedAt
		}
		if row.ActiveCycleID != "" {
			activeCycleCandidates = append(activeCycleCandidates, row.ActiveCycleID)
		}
	}
	identity, err := leadScopeRekeyIdentityFor(rows[0])
	if err != nil {
		return fmt.Errorf("compute canonical lead scope identity for %s: %w", canonicalID, err)
	}
	activeCycleID, err := activeLeadCycleForScope(tx, tenantID, activeCycleCandidates)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}
	if scopeRekeyHasColumns(tx, "lead_analysis_receipts", "scope_id", "tenant_id") {
		if err := tx.Exec(`UPDATE lead_analysis_receipts SET scope_id = ? WHERE tenant_id = ? AND scope_id IN ?`,
			canonicalID, tenantID, scopeIDs).Error; err != nil {
			return fmt.Errorf("rekey lead analysis receipts for %s: %w", canonicalID, err)
		}
	}
	if scopeRekeyHasColumns(tx, "lead_analysis_cycles", "scope_id", "tenant_id") {
		if err := tx.Exec(`UPDATE lead_analysis_cycles SET scope_id = ? WHERE tenant_id = ? AND scope_id IN ?`,
			canonicalID, tenantID, scopeIDs).Error; err != nil {
			return fmt.Errorf("rekey lead analysis cycles for %s: %w", canonicalID, err)
		}
	}
	if err := tx.Where("scope_id IN ?", scopeIDs).Delete(&leadScopeRekeyRow{}).Error; err != nil {
		return fmt.Errorf("delete stale lead analysis scopes for %s: %w", canonicalID, err)
	}
	if err := tx.Exec(`INSERT INTO lead_analysis_scopes
		(scope_id, tenant_id, canonical_account_id, group_code, module, is_group, conversation_id,
		 conversation_scope_id, sender_id, partition, committed_hub_id, active_cycle_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		canonicalID, tenantID, rows[0].CanonicalAccountID, identity.GroupCode, rows[0].Module, rows[0].IsGroup,
		rows[0].ConversationID, identity.ConversationScopeID, identity.SenderID, identity.Partition,
		committedHubID, activeCycleID, createdAt, updatedAt).Error; err != nil {
		return fmt.Errorf("insert canonical lead analysis scope %s: %w", canonicalID, err)
	}
	return nil
}

func activeLeadCycleForScope(tx *gorm.DB, tenantID uint, candidates []string) (string, error) {
	if len(candidates) == 0 || !scopeRekeyHasColumns(tx, "lead_analysis_cycles", "tenant_id", "cycle_id", "status", "updated_at") {
		return "", nil
	}
	var cycleIDs []string
	if err := tx.Raw(`SELECT cycle_id FROM lead_analysis_cycles
		WHERE tenant_id = ? AND cycle_id IN ? AND status IN ('running', 'effects_pending')
		ORDER BY updated_at DESC, cycle_id DESC LIMIT 1`, tenantID, candidates).Scan(&cycleIDs).Error; err != nil {
		return "", fmt.Errorf("resolve active lead analysis cycle: %w", err)
	}
	if len(cycleIDs) == 0 {
		return "", nil
	}
	return cycleIDs[0], nil
}

type replyScopeRekeyRow struct {
	ScopeID            string    `gorm:"column:scope_id"`
	TenantID           uint      `gorm:"column:tenant_id"`
	CanonicalAccountID uint      `gorm:"column:canonical_account_id"`
	GroupCode          string    `gorm:"column:group_code"`
	Namespace          string    `gorm:"column:namespace"`
	AccountID          string    `gorm:"column:account_id"`
	IsGroup            bool      `gorm:"column:is_group"`
	ConversationID     string    `gorm:"column:conversation_id"`
	ActiveBatchID      string    `gorm:"column:active_batch_id"`
	CreatedAt          time.Time `gorm:"column:created_at"`
	UpdatedAt          time.Time `gorm:"column:updated_at"`
}

type replyScopeRekeyIdentity struct {
	ScopeID   string
	GroupCode string
}

func (replyScopeRekeyRow) TableName() string { return "reply_message_scopes" }

func replyScopeRekeyIdentityFor(row replyScopeRekeyRow) (replyScopeRekeyIdentity, error) {
	groupCode := normalizeScopeIdentityGroupCode(row.GroupCode)
	scopeID, err := replyMessageScopeDigest(row.TenantID, groupCode, row.CanonicalAccountID, row.Namespace, row.AccountID, row.IsGroup, row.ConversationID)
	if err != nil {
		return replyScopeRekeyIdentity{}, err
	}
	return replyScopeRekeyIdentity{ScopeID: scopeID, GroupCode: groupCode}, nil
}

type replyBatchRekeyRow struct {
	BatchID   string    `gorm:"column:batch_id"`
	TenantID  uint      `gorm:"column:tenant_id"`
	ScopeID   string    `gorm:"column:scope_id"`
	Status    string    `gorm:"column:status"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func rekeyReplyMessageScopes(tx *gorm.DB) error {
	if !scopeRekeyHasColumns(tx, "reply_message_scopes", "scope_id", "tenant_id", "canonical_account_id", "group_code", "namespace", "account_id", "is_group", "conversation_id", "active_batch_id", "created_at", "updated_at") {
		return nil
	}
	var rows []replyScopeRekeyRow
	if err := tx.Order("scope_id").Find(&rows).Error; err != nil {
		return fmt.Errorf("list reply message scopes: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	groups := make(map[string][]replyScopeRekeyRow)
	order := make([]string, 0)
	for _, row := range rows {
		identity, err := replyScopeRekeyIdentityFor(row)
		if err != nil {
			return fmt.Errorf("compute reply scope identity for %s: %w", row.ScopeID, err)
		}
		if _, exists := groups[identity.ScopeID]; !exists {
			order = append(order, identity.ScopeID)
		}
		groups[identity.ScopeID] = append(groups[identity.ScopeID], row)
	}
	for _, canonicalID := range order {
		if err := mergeReplyMessageScopeGroup(tx, canonicalID, groups[canonicalID]); err != nil {
			return err
		}
	}
	return nil
}

func mergeReplyMessageScopeGroup(tx *gorm.DB, canonicalID string, rows []replyScopeRekeyRow) error {
	tenantID := rows[0].TenantID
	scopeIDs := make([]string, 0, len(rows))
	var createdAt, updatedAt time.Time
	preferredBatchIDs := make(map[string]bool, len(rows))
	for _, row := range rows {
		scopeIDs = append(scopeIDs, row.ScopeID)
		if !row.CreatedAt.IsZero() && (createdAt.IsZero() || row.CreatedAt.Before(createdAt)) {
			createdAt = row.CreatedAt
		}
		if row.UpdatedAt.After(updatedAt) {
			updatedAt = row.UpdatedAt
		}
		if row.ActiveBatchID != "" {
			preferredBatchIDs[row.ActiveBatchID] = true
		}
	}
	identity, err := replyScopeRekeyIdentityFor(rows[0])
	if err != nil {
		return fmt.Errorf("compute canonical reply scope identity for %s: %w", canonicalID, err)
	}
	now := time.Now().UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}
	activeBatchID, err := resolveReplyScopeRunningBatches(tx, tenantID, scopeIDs, preferredBatchIDs, now)
	if err != nil {
		return err
	}
	if scopeRekeyHasColumns(tx, "reply_message_receipts", "scope_id", "tenant_id") {
		if err := tx.Exec(`UPDATE reply_message_receipts SET scope_id = ? WHERE tenant_id = ? AND scope_id IN ?`,
			canonicalID, tenantID, scopeIDs).Error; err != nil {
			return fmt.Errorf("rekey reply message receipts for %s: %w", canonicalID, err)
		}
	}
	if scopeRekeyHasColumns(tx, "reply_message_batches", "batch_id", "scope_id", "tenant_id", "status") {
		if err := tx.Exec(`UPDATE reply_message_batches SET scope_id = ? WHERE tenant_id = ? AND scope_id IN ?`,
			canonicalID, tenantID, scopeIDs).Error; err != nil {
			return fmt.Errorf("rekey reply message batches for %s: %w", canonicalID, err)
		}
	}
	if err := tx.Where("scope_id IN ?", scopeIDs).Delete(&replyScopeRekeyRow{}).Error; err != nil {
		return fmt.Errorf("delete stale reply message scopes for %s: %w", canonicalID, err)
	}
	if err := tx.Exec(`INSERT INTO reply_message_scopes
		(scope_id, tenant_id, canonical_account_id, group_code, namespace, account_id, is_group, conversation_id,
		 active_batch_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		canonicalID, tenantID, rows[0].CanonicalAccountID, identity.GroupCode, rows[0].Namespace, rows[0].AccountID,
		rows[0].IsGroup, rows[0].ConversationID, activeBatchID, createdAt, updatedAt).Error; err != nil {
		return fmt.Errorf("insert canonical reply message scope %s: %w", canonicalID, err)
	}
	return nil
}

func resolveReplyScopeRunningBatches(tx *gorm.DB, tenantID uint, scopeIDs []string, preferredBatchIDs map[string]bool, now time.Time) (string, error) {
	if !scopeRekeyHasColumns(tx, "reply_message_batches", "batch_id", "tenant_id", "scope_id", "status", "lease_token", "created_at", "updated_at") {
		return "", nil
	}
	var running []replyBatchRekeyRow
	if err := tx.Raw(`SELECT batch_id, tenant_id, scope_id, status, created_at FROM reply_message_batches
		WHERE tenant_id = ? AND scope_id IN ? AND status = 'running'
		ORDER BY created_at DESC, batch_id DESC`, tenantID, scopeIDs).Scan(&running).Error; err != nil {
		return "", fmt.Errorf("list running reply batches for scope rekey: %w", err)
	}
	if len(running) == 0 {
		return "", nil
	}
	keeper := running[0]
	for _, batch := range running {
		if preferredBatchIDs[batch.BatchID] {
			keeper = batch
			break
		}
	}
	for _, batch := range running {
		if batch.BatchID == keeper.BatchID {
			continue
		}
		if scopeRekeyHasColumns(tx, "reply_message_receipts", "tenant_id", "scope_id", "batch_id", "state") {
			if err := tx.Exec(`UPDATE reply_message_receipts SET state = 'review'
				WHERE tenant_id = ? AND scope_id = ? AND batch_id = ? AND state = 'frozen'`,
				tenantID, batch.ScopeID, batch.BatchID).Error; err != nil {
				return "", fmt.Errorf("release frozen reply receipts for batch %s: %w", batch.BatchID, err)
			}
		}
		if err := tx.Exec(`UPDATE reply_message_batches SET status = 'expired', lease_token = '', updated_at = ?
			WHERE tenant_id = ? AND batch_id = ? AND status = 'running'`, now, tenantID, batch.BatchID).Error; err != nil {
			return "", fmt.Errorf("expire conflicting running reply batch %s: %w", batch.BatchID, err)
		}
	}
	return keeper.BatchID, nil
}

type inboxAssignmentRekeyRow struct {
	ID                    uint64 `gorm:"column:id"`
	TenantID              uint   `gorm:"column:tenant_id"`
	ConversationID        uint64 `gorm:"column:conversation_id"`
	GroupCode             string `gorm:"column:group_code"`
	ConversationGroupCode string `gorm:"column:conversation_group_code"`
}

func repairInboxAssignmentGroupCodes(tx *gorm.DB) error {
	if !scopeRekeyHasColumns(tx, "inbox_assignments", "id", "tenant_id", "conversation_id", "group_code") ||
		!scopeRekeyHasColumns(tx, "inbox_conversations", "id", "tenant_id", "group_code") {
		return nil
	}
	var rows []inboxAssignmentRekeyRow
	if err := tx.Raw(`SELECT a.id, a.tenant_id, a.conversation_id, a.group_code, c.group_code AS conversation_group_code
		FROM inbox_assignments a
		JOIN inbox_conversations c ON c.id = a.conversation_id AND c.tenant_id = a.tenant_id
		WHERE c.group_code <> '' AND a.group_code IS DISTINCT FROM c.group_code
		ORDER BY a.id`).Scan(&rows).Error; err != nil {
		return fmt.Errorf("list inbox assignments with group_code mismatch: %w", err)
	}
	for _, row := range rows {
		targetGroupCode := normalizeScopeIdentityGroupCode(row.ConversationGroupCode)
		if row.GroupCode == targetGroupCode {
			continue
		}
		if err := tx.Exec(`UPDATE inbox_assignments SET group_code = ? WHERE id = ? AND tenant_id = ?`,
			targetGroupCode, row.ID, row.TenantID).Error; err != nil {
			return fmt.Errorf("repair inbox assignment %d group_code: %w", row.ID, err)
		}
	}
	return nil
}

func scopeRekeyHasColumns(tx *gorm.DB, table string, columns ...string) bool {
	if !tx.Migrator().HasTable(table) {
		return false
	}
	for _, column := range columns {
		if !channelGroupTableHasColumn(tx, table, column) {
			return false
		}
	}
	return true
}
