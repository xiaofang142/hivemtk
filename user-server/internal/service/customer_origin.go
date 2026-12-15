package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

const (
	CustomerOriginStatusRepairable = "repairable"
	CustomerOriginStatusUnchanged  = "unchanged"
	CustomerOriginStatusConflict   = "conflict"
	CustomerOriginStatusMissing    = "missing_evidence"

	CustomerOriginTimeBasisOccurredAt = "occurred_at"
	CustomerOriginTimeBasisSentAt     = "sent_at"
	CustomerOriginTimeBasisCreatedAt  = "created_at"

	customerOriginDefaultLimit     = 50
	customerOriginMaxLimit         = 200
	customerOriginEvidencePageSize = 500
	customerOriginMaxEvidenceRows  = 50000
	customerOriginTouchScope       = "available_message_records"
	customerOriginTouchNotice      = "系统通知可能漏采，首末触达仅代表可查消息记录中的范围"
	customerOriginActionExecute    = "customer_origin_repair_execute"
	customerOriginActionRollback   = "customer_origin_repair_rollback"
	customerOriginResource         = "customer_origin_repair"
)

var (
	ErrCustomerOriginInvalidQuery  = errors.New("客户来源修复查询无效")
	ErrCustomerOriginBatchNotFound = errors.New("客户来源修复批次不存在")
)

type CustomerOriginSnapshot struct {
	SourceChannel        string     `json:"source_channel"`
	SourceAccountID      string     `json:"source_account_id"`
	SourceConversationID string     `json:"source_conversation_id"`
	SourceMessageID      string     `json:"source_message_id"`
	FirstTouchAt         *time.Time `json:"first_touch_at,omitempty"`
	LastTouchAt          *time.Time `json:"last_touch_at,omitempty"`
}

func (snapshot CustomerOriginSnapshot) completeSource() bool {
	return strings.TrimSpace(snapshot.SourceChannel) != "" &&
		strings.TrimSpace(snapshot.SourceAccountID) != "" &&
		strings.TrimSpace(snapshot.SourceConversationID) != "" &&
		strings.TrimSpace(snapshot.SourceMessageID) != ""
}

func (snapshot CustomerOriginSnapshot) completeTimes() bool {
	return snapshot.FirstTouchAt != nil && snapshot.LastTouchAt != nil
}

func (snapshot CustomerOriginSnapshot) lacksEvidence() bool {
	return !snapshot.completeSource() || !snapshot.completeTimes()
}

type CustomerOriginMessageEvidence struct {
	RowID          uint      `json:"row_id"`
	MessageID      string    `json:"message_id"`
	Platform       string    `json:"platform"`
	AccountID      string    `json:"account_id"`
	ConversationID string    `json:"conversation_id"`
	SenderID       string    `json:"sender_id"`
	EventTime      time.Time `json:"event_time"`
	TimeBasis      string    `json:"time_basis"`
}

type CustomerOriginEvidenceSummary struct {
	MatchedMessageCount int                           `json:"matched_message_count"`
	First               CustomerOriginMessageEvidence `json:"first"`
	Last                CustomerOriginMessageEvidence `json:"last"`
}

type CustomerOriginFieldChange struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type CustomerOriginRepairItem struct {
	CustomerID             string                         `json:"customer_id"`
	UnifiedID              string                         `json:"unified_id"`
	Name                   string                         `json:"name"`
	Status                 string                         `json:"status"`
	ConflictReason         string                         `json:"conflict_reason,omitempty"`
	ApplicationStatus      string                         `json:"application_status,omitempty"`
	ApplicationReason      string                         `json:"application_reason,omitempty"`
	Original               CustomerOriginSnapshot         `json:"original"`
	Suggested              *CustomerOriginSnapshot        `json:"suggested,omitempty"`
	Changes                []CustomerOriginFieldChange    `json:"changes,omitempty"`
	Evidence               *CustomerOriginEvidenceSummary `json:"evidence,omitempty"`
	SourceComplete         bool                           `json:"source_complete"`
	OriginalMessageMatched bool                           `json:"original_message_matched"`
	TimeTrusted            bool                           `json:"time_trusted"`
}

type CustomerOriginRepairReport struct {
	Mode                   string                     `json:"mode"`
	BatchID                string                     `json:"batch_id,omitempty"`
	NextCursor             string                     `json:"next_cursor"`
	TouchScope             string                     `json:"touch_scope"`
	Notice                 string                     `json:"notice"`
	Scanned                int                        `json:"scanned"`
	Repairable             int                        `json:"repairable"`
	Unchanged              int                        `json:"unchanged"`
	Conflict               int                        `json:"conflict"`
	MissingEvidence        int                        `json:"missing_evidence"`
	Changed                int                        `json:"changed"`
	SkippedConcurrent      int                        `json:"skipped_concurrent"`
	StillMissing           int                        `json:"still_missing"`
	SourceComplete         int                        `json:"source_complete"`
	OriginalMessageMatched int                        `json:"original_message_matched"`
	TimeTrusted            int                        `json:"time_trusted"`
	RolledBack             int                        `json:"rolled_back"`
	RollbackSkipped        int                        `json:"rollback_skipped"`
	AlreadyRolledBack      bool                       `json:"already_rolled_back,omitempty"`
	Items                  []CustomerOriginRepairItem `json:"items"`
}

type CustomerOriginRepairQuery struct {
	CustomerID string
	Cursor     string
	Limit      int
	RequestID  string
}

type CustomerOriginRepairBatchDetail struct {
	Batch *model.CustomerOriginRepairBatch  `json:"batch"`
	Items []*model.CustomerOriginRepairItem `json:"items"`
}

type CustomerOriginRepairService struct {
	repo repository.CustomerOriginRepairRepository
}

func NewCustomerOriginRepairService() *CustomerOriginRepairService {
	return &CustomerOriginRepairService{repo: repository.NewCustomerOriginRepairRepository()}
}

func NewCustomerOriginRepairServiceWithRepository(repo repository.CustomerOriginRepairRepository) *CustomerOriginRepairService {
	return &CustomerOriginRepairService{repo: repo}
}

type customerOriginIdentity struct {
	Channel        string
	Platforms      []string
	AccountID      string
	ConversationID string
	SenderID       string
}

type customerOriginEvidenceRow struct {
	Evidence CustomerOriginMessageEvidence
	Row      *model.MessageHub
}

func (s *CustomerOriginRepairService) authorize(ctx context.Context, scope CustomerDataScope) error {
	if s == nil || s.repo == nil {
		return errors.New("客户来源修复仓储未初始化")
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || tenant.IsSystemScope(ctx) || scope.UserID == 0 || !scope.AllAccounts {
		return ErrCRMCustomerForbidden
	}
	return nil
}

func customerOriginLimit(limit int) int {
	if limit <= 0 {
		return customerOriginDefaultLimit
	}
	if limit > customerOriginMaxLimit {
		return customerOriginMaxLimit
	}
	return limit
}

func encodeCustomerOriginCursor(tid uint, customerID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(tid), 10) + ":" + customerID))
}

func decodeCustomerOriginCursor(cursor string, tid uint) (string, error) {
	if cursor == "" {
		return "", nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", ErrCustomerOriginInvalidQuery
	}
	rawTenant, customerID, ok := strings.Cut(string(decoded), ":")
	if !ok || customerID == "" {
		return "", ErrCustomerOriginInvalidQuery
	}
	parsedTenant, err := strconv.ParseUint(rawTenant, 10, 64)
	if err != nil || uint(parsedTenant) != tid {
		return "", ErrCustomerOriginInvalidQuery
	}
	return customerID, nil
}

func (s *CustomerOriginRepairService) Preview(ctx context.Context, scope CustomerDataScope, query CustomerOriginRepairQuery) (*CustomerOriginRepairReport, error) {
	return s.scan(ctx, scope, query)
}

func (s *CustomerOriginRepairService) Execute(ctx context.Context, scope CustomerDataScope, query CustomerOriginRepairQuery) (report *CustomerOriginRepairReport, err error) {
	if err = s.authorize(ctx, scope); err != nil {
		return nil, err
	}
	defer func() {
		batchID := ""
		summary := ""
		if report != nil {
			batchID = report.BatchID
			summary = fmt.Sprintf("batch=%s scanned=%d repairable=%d changed=%d skipped=%d conflict=%d missing=%d",
				report.BatchID, report.Scanned, report.Repairable, report.Changed, report.SkippedConcurrent, report.Conflict, report.MissingEvidence)
		}
		if err != nil {
			summary = "error=" + err.Error()
		}
		RecordCRMAction(ctx, scope, customerOriginActionExecute, customerOriginResource, batchID, err == nil, summary)
	}()
	if strings.TrimSpace(query.RequestID) != "" {
		existing, findErr := s.repo.FindBatchByRequestID(ctx, strings.TrimSpace(query.RequestID))
		if findErr != nil {
			return nil, findErr
		}
		if existing != nil {
			return customerOriginReportFromStoredBatch(existing)
		}
	}
	report, err = s.scan(ctx, scope, query)
	if err != nil {
		return nil, err
	}
	report.Mode = "execute"
	candidates := 0
	for i := range report.Items {
		if report.Items[i].Status == CustomerOriginStatusRepairable {
			candidates++
		}
	}
	if candidates == 0 {
		return report, nil
	}
	if strings.TrimSpace(query.RequestID) != "" {
		existing, findErr := s.repo.FindBatchByRequestID(ctx, strings.TrimSpace(query.RequestID))
		if findErr != nil {
			return nil, findErr
		}
		if existing != nil {
			return customerOriginReportFromStoredBatch(existing)
		}
	}
	operator := OperatorFromContext(ctx)
	if operator.UserID == 0 {
		operator = Operator{UserID: scope.UserID, Username: scope.OperatorName}
	}
	if strings.TrimSpace(operator.Username) == "" {
		operator.Username = fmt.Sprintf("user-%d", operator.UserID)
	}
	batchID := fmt.Sprintf("cor_%d", time.Now().UnixNano())
	report.BatchID = batchID
	report.Changed = 0
	report.SkippedConcurrent = 0
	batch := &model.CustomerOriginRepairBatch{
		ID: batchID, RequestID: strings.TrimSpace(query.RequestID), Status: "applied",
		OperatorID: operator.UserID, OperatorName: operator.Username,
	}
	txErr := s.repo.WithTransaction(ctx, func(txCtx context.Context) error {
		items := make([]*model.CustomerOriginRepairItem, 0, candidates)
		for i := range report.Items {
			item := &report.Items[i]
			if item.Status != CustomerOriginStatusRepairable || item.Suggested == nil {
				continue
			}
			applied, applyErr := s.repo.ApplyRepair(txCtx, repository.CustomerOriginApplyRequest{
				CustomerID: item.CustomerID,
				Original:   customerOriginRepositoryValues(item.Original),
				Suggested:  customerOriginRepositoryValues(*item.Suggested),
			})
			if applyErr != nil {
				return applyErr
			}
			status := "applied"
			reason := ""
			if applied {
				report.Changed++
				item.ApplicationStatus = "applied"
				item.ApplicationReason = ""
			} else {
				status = "skipped_concurrent"
				reason = "concurrent_update"
				report.SkippedConcurrent++
				item.ApplicationStatus = status
				item.ApplicationReason = reason
			}
			originalJSON, marshalErr := json.Marshal(item.Original)
			if marshalErr != nil {
				return marshalErr
			}
			appliedJSON, marshalErr := json.Marshal(item.Suggested)
			if marshalErr != nil {
				return marshalErr
			}
			evidenceJSON := "{}"
			if item.Evidence != nil {
				encoded, encodeErr := json.Marshal(item.Evidence)
				if encodeErr != nil {
					return encodeErr
				}
				evidenceJSON = string(encoded)
			}
			items = append(items, &model.CustomerOriginRepairItem{
				BatchID: batchID, CustomerID: item.CustomerID, Status: status, Reason: reason,
				OriginalSnapshot: string(originalJSON), AppliedSnapshot: string(appliedJSON), EvidenceJSON: evidenceJSON,
			})
		}
		batch.RepairableCount = report.Repairable
		batch.ChangedCount = report.Changed
		batch.SkippedCount = report.SkippedConcurrent
		batch.ConflictCount = report.Conflict
		batch.MissingCount = report.MissingEvidence
		reportJSON, marshalErr := json.Marshal(report)
		if marshalErr != nil {
			return marshalErr
		}
		batch.ReportJSON = string(reportJSON)
		if createErr := s.repo.CreateBatch(txCtx, batch); createErr != nil {
			return createErr
		}
		return s.repo.CreateItems(txCtx, items)
	})
	if txErr != nil {
		return nil, txErr
	}
	return report, nil
}

func (s *CustomerOriginRepairService) Rollback(ctx context.Context, scope CustomerDataScope, batchID, reason string) (report *CustomerOriginRepairReport, err error) {
	if err = s.authorize(ctx, scope); err != nil {
		return nil, err
	}
	batchID = strings.TrimSpace(batchID)
	defer func() {
		summary := ""
		if report != nil {
			summary = fmt.Sprintf("batch=%s rolled_back=%d skipped=%d already=%v", batchID, report.RolledBack, report.RollbackSkipped, report.AlreadyRolledBack)
		}
		if err != nil {
			summary = "error=" + err.Error()
		}
		RecordCRMAction(ctx, scope, customerOriginActionRollback, customerOriginResource, batchID, err == nil, summary)
	}()
	if batchID == "" {
		return nil, ErrCustomerOriginInvalidQuery
	}
	batch, err := s.repo.GetBatch(ctx, batchID)
	if err != nil {
		return nil, err
	}
	if batch == nil {
		return nil, ErrCustomerOriginBatchNotFound
	}
	items, err := s.repo.ListItems(ctx, batch.ID)
	if err != nil {
		return nil, err
	}
	if batch.Status == "rolled_back" {
		report = &CustomerOriginRepairReport{
			Mode: "rollback", BatchID: batch.ID, TouchScope: customerOriginTouchScope, Notice: customerOriginTouchNotice,
			AlreadyRolledBack: true,
		}
		for _, stored := range items {
			report.Items = append(report.Items, customerOriginReportItemFromStored(stored))
		}
		return report, nil
	}
	report = &CustomerOriginRepairReport{
		Mode: "rollback", BatchID: batch.ID, TouchScope: customerOriginTouchScope, Notice: customerOriginTouchNotice,
	}
	now := time.Now().UTC()
	txErr := s.repo.WithTransaction(ctx, func(txCtx context.Context) error {
		for _, stored := range items {
			if stored.Status != "applied" {
				continue
			}
			original, applied, parseErr := customerOriginStoredSnapshots(stored)
			if parseErr != nil {
				return parseErr
			}
			restored, restoreErr := s.repo.RestoreRepair(txCtx, repository.CustomerOriginRestoreRequest{
				CustomerID: stored.CustomerID,
				Applied:    customerOriginRepositoryValues(applied),
				Original:   customerOriginRepositoryValues(original),
			})
			if restoreErr != nil {
				return restoreErr
			}
			if restored {
				stored.Status = "rolled_back"
				stored.RollbackReason = ""
				stored.RolledBackAt = &now
				report.RolledBack++
			} else {
				stored.Status = "rollback_skipped"
				stored.RollbackReason = "current_value_mismatch"
				stored.RolledBackAt = nil
				report.RollbackSkipped++
			}
			if updateErr := s.repo.UpdateItem(txCtx, stored, "Status", "RollbackReason", "RolledBackAt"); updateErr != nil {
				return updateErr
			}
		}
		batch.Status = "rolled_back"
		batch.RolledBackCount = report.RolledBack
		batch.RollbackSkippedCount = report.RollbackSkipped
		batch.RolledBackAt = &now
		batch.RollbackReason = strings.TrimSpace(reason)
		return s.repo.UpdateBatch(txCtx, batch, "Status", "RolledBackCount", "RollbackSkippedCount", "RolledBackAt", "RollbackReason")
	})
	if txErr != nil {
		return nil, txErr
	}
	for _, stored := range items {
		report.Items = append(report.Items, customerOriginReportItemFromStored(stored))
	}
	return report, nil
}

func (s *CustomerOriginRepairService) ListBatches(ctx context.Context, scope CustomerDataScope, limit int) ([]*model.CustomerOriginRepairBatch, error) {
	if err := s.authorize(ctx, scope); err != nil {
		return nil, err
	}
	return s.repo.ListBatches(ctx, limit)
}

func (s *CustomerOriginRepairService) GetBatch(ctx context.Context, scope CustomerDataScope, batchID string) (*CustomerOriginRepairBatchDetail, error) {
	if err := s.authorize(ctx, scope); err != nil {
		return nil, err
	}
	batch, err := s.repo.GetBatch(ctx, strings.TrimSpace(batchID))
	if err != nil {
		return nil, err
	}
	if batch == nil {
		return nil, ErrCustomerOriginBatchNotFound
	}
	items, err := s.repo.ListItems(ctx, batch.ID)
	if err != nil {
		return nil, err
	}
	return &CustomerOriginRepairBatchDetail{Batch: batch, Items: items}, nil
}

func (s *CustomerOriginRepairService) scan(ctx context.Context, scope CustomerDataScope, query CustomerOriginRepairQuery) (*CustomerOriginRepairReport, error) {
	if err := s.authorize(ctx, scope); err != nil {
		return nil, err
	}
	tid := tenant.WriteTenantID(ctx)
	limit := customerOriginLimit(query.Limit)
	report := &CustomerOriginRepairReport{
		Mode: "preview", TouchScope: customerOriginTouchScope, Notice: customerOriginTouchNotice,
		Items: []CustomerOriginRepairItem{},
	}
	var customers []*model.Customer
	var err error
	if strings.TrimSpace(query.CustomerID) != "" {
		customer, getErr := s.repo.GetCustomer(ctx, strings.TrimSpace(query.CustomerID))
		if getErr != nil {
			return nil, getErr
		}
		if customer == nil {
			return nil, ErrCustomerOriginInvalidQuery
		}
		customers = []*model.Customer{customer}
	} else {
		afterID, decodeErr := decodeCustomerOriginCursor(query.Cursor, tid)
		if decodeErr != nil {
			return nil, decodeErr
		}
		customers, err = s.repo.ListCustomers(ctx, repository.CustomerOriginCustomerPage{AfterID: afterID, Limit: limit})
		if err != nil {
			return nil, err
		}
		if len(customers) == limit && len(customers) > 0 {
			report.NextCursor = encodeCustomerOriginCursor(tid, customers[len(customers)-1].ID)
		}
	}
	for _, customer := range customers {
		item, planErr := s.planCustomer(ctx, customer)
		if planErr != nil {
			return nil, planErr
		}
		report.Items = append(report.Items, *item)
		customerOriginAccumulateReport(report, item)
	}
	return report, nil
}

func customerOriginAccumulateReport(report *CustomerOriginRepairReport, item *CustomerOriginRepairItem) {
	report.Scanned++
	if item.SourceComplete {
		report.SourceComplete++
	}
	if item.OriginalMessageMatched {
		report.OriginalMessageMatched++
	}
	if item.TimeTrusted {
		report.TimeTrusted++
	}
	switch item.Status {
	case CustomerOriginStatusRepairable:
		report.Repairable++
	case CustomerOriginStatusUnchanged:
		report.Unchanged++
	case CustomerOriginStatusConflict:
		report.Conflict++
	case CustomerOriginStatusMissing:
		report.MissingEvidence++
	}
	final := item.Original
	if item.Status == CustomerOriginStatusRepairable && item.Suggested != nil {
		final = *item.Suggested
	}
	if item.Status == CustomerOriginStatusMissing || final.lacksEvidence() {
		report.StillMissing++
	}
}

func (s *CustomerOriginRepairService) planCustomer(ctx context.Context, customer *model.Customer) (*CustomerOriginRepairItem, error) {
	original := customerOriginSnapshotFromCustomer(customer)
	item := &CustomerOriginRepairItem{
		CustomerID: customer.ID, UnifiedID: customer.UnifiedID, Name: customer.Name,
		Original: original, SourceComplete: original.completeSource(),
	}
	identity, status, reason := customerOriginResolveIdentity(ctx, customer)
	if status != "" {
		item.Status = status
		item.ConflictReason = reason
		return item, nil
	}
	if original.completeSource() {
		sourceRows, err := s.repo.FindSourceMessages(ctx, original.SourceChannel, original.SourceAccountID, original.SourceConversationID, original.SourceMessageID)
		if err != nil {
			return nil, err
		}
		if len(sourceRows) > 0 {
			if len(sourceRows) != 1 || !customerOriginSourceMessageValid(sourceRows[0], identity) {
				item.Status = CustomerOriginStatusConflict
				item.ConflictReason = "source_message_conflict"
				return item, nil
			}
			item.OriginalMessageMatched = true
		}
	}
	evidenceRows, conflictReason, err := s.loadCustomerOriginEvidence(ctx, identity)
	if err != nil {
		return nil, err
	}
	if conflictReason != "" {
		item.Status = CustomerOriginStatusConflict
		item.ConflictReason = conflictReason
		return item, nil
	}
	if len(evidenceRows) == 0 {
		item.Status = CustomerOriginStatusMissing
		item.ConflictReason = "no_valid_inbound_evidence"
		return item, nil
	}
	if identity.ConversationID == "" {
		conversations := make(map[string]bool)
		for _, row := range evidenceRows {
			conversations[row.Row.ConversationID] = true
		}
		if len(conversations) > 1 {
			item.Status = CustomerOriginStatusConflict
			item.ConflictReason = "ambiguous_conversation"
			return item, nil
		}
	}
	earliest := evidenceRows[0].Evidence
	latest := evidenceRows[len(evidenceRows)-1].Evidence
	firstTime := earliest.EventTime
	lastTime := latest.EventTime
	suggested := CustomerOriginSnapshot{
		SourceChannel:        earliest.Platform,
		SourceAccountID:      earliest.AccountID,
		SourceConversationID: earliest.ConversationID,
		SourceMessageID:      earliest.MessageID,
		FirstTouchAt:         &firstTime,
		LastTouchAt:          &lastTime,
	}
	item.Evidence = &CustomerOriginEvidenceSummary{
		MatchedMessageCount: len(evidenceRows),
		First:               earliest,
		Last:                latest,
	}
	item.TimeTrusted = original.FirstTouchAt != nil && original.LastTouchAt != nil &&
		original.FirstTouchAt.Equal(firstTime) && original.LastTouchAt.Equal(lastTime)
	changes := customerOriginDiffSnapshots(original, suggested)
	if len(changes) == 0 {
		item.Status = CustomerOriginStatusUnchanged
		return item, nil
	}
	item.Suggested = &suggested
	item.Changes = changes
	item.Status = CustomerOriginStatusRepairable
	return item, nil
}

func (s *CustomerOriginRepairService) loadCustomerOriginEvidence(ctx context.Context, identity customerOriginIdentity) ([]customerOriginEvidenceRow, string, error) {
	var rows []customerOriginEvidenceRow
	afterID := uint(0)
	for {
		page, err := s.repo.ListEvidence(ctx, repository.CustomerOriginEvidenceQuery{
			Platforms: identity.Platforms, AccountID: identity.AccountID, SenderID: identity.SenderID,
			ConversationID: identity.ConversationID, AfterID: afterID, Limit: customerOriginEvidencePageSize,
		})
		if err != nil {
			return nil, "", err
		}
		if len(page) == 0 {
			break
		}
		for _, message := range page {
			if message == nil {
				continue
			}
			if !customerOriginCandidateValid(message, identity) {
				continue
			}
			eventTime, basis, ok := customerOriginEventTime(message)
			if !ok {
				continue
			}
			rows = append(rows, customerOriginEvidenceRow{
				Row: message,
				Evidence: CustomerOriginMessageEvidence{
					RowID: message.ID, MessageID: message.MsgID, Platform: strings.ToLower(strings.TrimSpace(message.Platform)),
					AccountID: message.AccountID, ConversationID: message.ConversationID, SenderID: message.SenderID,
					EventTime: eventTime, TimeBasis: basis,
				},
			})
			if len(rows) > customerOriginMaxEvidenceRows {
				return nil, "evidence_limit_exceeded", nil
			}
		}
		afterID = page[len(page)-1].ID
		if len(page) < customerOriginEvidencePageSize {
			break
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if !rows[i].Evidence.EventTime.Equal(rows[j].Evidence.EventTime) {
			return rows[i].Evidence.EventTime.Before(rows[j].Evidence.EventTime)
		}
		return rows[i].Evidence.RowID < rows[j].Evidence.RowID
	})
	return rows, "", nil
}

func customerOriginCandidateValid(message *model.MessageHub, identity customerOriginIdentity) bool {
	if message == nil || message.DeletedAt.Valid || message.Direction != "inbound" {
		return false
	}
	if message.AccountID != identity.AccountID {
		return false
	}
	if strings.TrimSpace(message.SenderID) != identity.SenderID {
		return false
	}
	if !customerOriginPlatformAllowed(message.Platform, identity.Platforms) {
		return false
	}
	if customerOriginMessageExcluded(message) {
		return false
	}
	if strings.TrimSpace(message.MsgID) == "" || strings.TrimSpace(message.ConversationID) == "" {
		return false
	}
	if identity.ConversationID != "" && message.ConversationID != identity.ConversationID {
		return false
	}
	return true
}

func customerOriginSourceMessageValid(message *model.MessageHub, identity customerOriginIdentity) bool {
	if !customerOriginCandidateValid(message, identity) {
		return false
	}
	if identity.ConversationID != "" && message.ConversationID != identity.ConversationID {
		return false
	}
	_, _, ok := customerOriginEventTime(message)
	return ok
}

func customerOriginMessageExcluded(message *model.MessageHub) bool {
	if message == nil {
		return true
	}
	senderType := strings.ToLower(strings.TrimSpace(inboxHubSenderType(message)))
	if senderType == "" {
		senderType = "customer"
	}
	if inboxPlatformSenderTypes[senderType] || inboxHubIsSelf(message, senderType) {
		return true
	}
	senderID := strings.TrimSpace(message.SenderID)
	if senderID == "" {
		return true
	}
	if message.IsGroup {
		if senderID == strings.TrimSpace(message.GroupID) || senderID == strings.TrimSpace(message.ConversationID) || senderID == strings.TrimSpace(message.SenderName) {
			return true
		}
	}
	return false
}

func customerOriginEventTime(message *model.MessageHub) (time.Time, string, bool) {
	if message == nil {
		return time.Time{}, "", false
	}
	if message.OccurredAt != nil && !message.OccurredAt.IsZero() {
		return *message.OccurredAt, CustomerOriginTimeBasisOccurredAt, true
	}
	if !message.SentAt.IsZero() {
		return message.SentAt, CustomerOriginTimeBasisSentAt, true
	}
	if !message.CreatedAt.IsZero() {
		return message.CreatedAt, CustomerOriginTimeBasisCreatedAt, true
	}
	return time.Time{}, "", false
}

func customerOriginPlatformAllowed(platform string, platforms []string) bool {
	normalized := strings.ToLower(strings.TrimSpace(platform))
	for _, candidate := range platforms {
		if normalized == candidate {
			return true
		}
	}
	return false
}

func customerOriginChannelAliases(channel string) []string {
	switch channel {
	case "personal_wx":
		return []string{"personal_wx", "wx_personal", "wechat_personal", "personal_wechat"}
	case "wechat":
		return []string{"wechat", "weixin", "individual_wechat"}
	case "wecom":
		return []string{"wecom", "qywx", "wework"}
	case "feishu":
		return []string{"feishu", "lark"}
	case "xiaohongshu":
		return []string{"xiaohongshu", "xhs"}
	case "web":
		return []string{"web", "web_embed"}
	}
	return []string{channel}
}

func normalizeCustomerOriginChannel(channel string) string {
	normalized := strings.ToLower(strings.TrimSpace(channel))
	switch normalized {
	case "personal_wx", "wx_personal", "wechat_personal", "personal_wechat":
		return "personal_wx"
	case "wechat", "weixin", "individual_wechat":
		return "wechat"
	case "wecom", "qywx", "wework":
		return "wecom"
	case "feishu", "lark":
		return "feishu"
	case "xiaohongshu", "xhs":
		return "xiaohongshu"
	case "web", "web_embed":
		return "web"
	}
	return normalized
}

func customerOriginChannelFromUnifiedID(unifiedID string) (string, string, bool) {
	trimmed := strings.TrimSpace(unifiedID)
	if trimmed == "" {
		return "", "", false
	}
	prefix, rest, found := strings.Cut(trimmed, ":")
	if !found {
		return "", "", false
	}
	switch prefix {
	case "email", "telegram", "whatsapp", "wechat", "feishu", "wecom", "douyin", "tiktok", "kuaishou", "xiaohongshu", "xianyu", "qq":
		return normalizeCustomerOriginChannel(prefix), rest, true
	case "personal_wx":
		return "personal_wx", rest, true
	case "personal_wx_v2":
		return "personal_wx", "", true
	case "lm":
		parts := strings.SplitN(rest, ":", 3)
		if len(parts) == 3 {
			return normalizeCustomerOriginChannel(parts[0]), parts[2], true
		}
		if len(parts) == 2 {
			return normalizeCustomerOriginChannel(parts[0]), "", true
		}
	case "visitor":
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) == 2 {
			return "web", parts[1], true
		}
	}
	return "", "", false
}

func customerOriginSenderFromCustomer(customer *model.Customer, channel string) string {
	switch channel {
	case "wechat":
		return strings.TrimSpace(customer.WechatOpenID)
	case "personal_wx":
		return strings.TrimSpace(customer.PersonalWXOpenID)
	case "qq":
		return strings.TrimSpace(customer.QQOpenID)
	case "wecom":
		return strings.TrimSpace(customer.WeComExternalID)
	case "feishu":
		return strings.TrimSpace(customer.FeishuOpenID)
	case "douyin":
		return strings.TrimSpace(customer.DouyinOpenID)
	case "tiktok":
		return strings.TrimSpace(customer.TikTokOpenID)
	case "kuaishou":
		return strings.TrimSpace(customer.KuaishouOpenID)
	case "xiaohongshu":
		return strings.TrimSpace(customer.XiaohongshuID)
	case "xianyu":
		return strings.TrimSpace(customer.XianyuID)
	case "telegram":
		if customer.TelegramChatID != 0 {
			return strconv.FormatInt(customer.TelegramChatID, 10)
		}
	case "whatsapp":
		return strings.TrimSpace(customer.WhatsAppPhone)
	case "email":
		return strings.TrimSpace(customer.Email)
	}
	return ""
}

func customerOriginChannelFromColumns(customer *model.Customer) (string, bool) {
	candidates := make(map[string]bool)
	if strings.TrimSpace(customer.WechatOpenID) != "" {
		candidates["wechat"] = true
	}
	if strings.TrimSpace(customer.PersonalWXOpenID) != "" {
		candidates["personal_wx"] = true
	}
	if strings.TrimSpace(customer.QQOpenID) != "" {
		candidates["qq"] = true
	}
	if strings.TrimSpace(customer.WeComExternalID) != "" {
		candidates["wecom"] = true
	}
	if strings.TrimSpace(customer.FeishuOpenID) != "" {
		candidates["feishu"] = true
	}
	if strings.TrimSpace(customer.DouyinOpenID) != "" {
		candidates["douyin"] = true
	}
	if strings.TrimSpace(customer.TikTokOpenID) != "" {
		candidates["tiktok"] = true
	}
	if strings.TrimSpace(customer.KuaishouOpenID) != "" {
		candidates["kuaishou"] = true
	}
	if strings.TrimSpace(customer.XiaohongshuID) != "" {
		candidates["xiaohongshu"] = true
	}
	if strings.TrimSpace(customer.XianyuID) != "" {
		candidates["xianyu"] = true
	}
	if customer.TelegramChatID != 0 {
		candidates["telegram"] = true
	}
	if strings.TrimSpace(customer.WhatsAppPhone) != "" {
		candidates["whatsapp"] = true
	}
	if strings.TrimSpace(customer.Email) != "" {
		candidates["email"] = true
	}
	if len(candidates) == 1 {
		for candidate := range candidates {
			return candidate, true
		}
	}
	return "", false
}

func customerOriginAccountValid(account string) bool {
	trimmed := strings.TrimSpace(account)
	if trimmed == "" {
		return false
	}
	switch strings.ToLower(trimmed) {
	case "0", "default", "unknown":
		return false
	}
	return true
}

func customerOriginResolveIdentity(ctx context.Context, customer *model.Customer) (customerOriginIdentity, string, string) {
	channel := normalizeCustomerOriginChannel(customer.SourceChannel)
	prefixChannel, prefixSender, hasPrefix := customerOriginChannelFromUnifiedID(customer.UnifiedID)
	if channel == "" && hasPrefix {
		channel = prefixChannel
	}
	if channel == "" {
		inferred, ok := customerOriginChannelFromColumns(customer)
		if !ok {
			return customerOriginIdentity{}, CustomerOriginStatusMissing, "missing_source_channel"
		}
		channel = inferred
	}
	if prefixSender != "" && hasPrefix && prefixChannel == channel {
		columnSender := customerOriginSenderFromCustomer(customer, channel)
		if columnSender != "" && columnSender != prefixSender {
			return customerOriginIdentity{}, CustomerOriginStatusConflict, "identity_conflict"
		}
	}
	sender := customerOriginSenderFromCustomer(customer, channel)
	if sender == "" && hasPrefix && prefixChannel == channel {
		sender = prefixSender
	}
	account := strings.TrimSpace(customer.SourceAccountID)
	identity := customerOriginIdentity{
		Channel: channel, Platforms: customerOriginChannelAliases(channel),
		AccountID: account, ConversationID: strings.TrimSpace(customer.SourceConversationID), SenderID: sender,
	}
	if !customerOriginAccountValid(account) {
		return identity, CustomerOriginStatusMissing, "missing_source_account"
	}
	if isPersonalWechatPlatform(channel) {
		if !validPersonalWechatAccount(account) {
			return identity, CustomerOriginStatusMissing, "missing_source_account"
		}
		if sender == "" {
			return identity, CustomerOriginStatusMissing, "missing_sender_identity"
		}
		personalIdentity, err := newPersonalWechatIdentity(ctx, customer.TenantID, channel, account, sender)
		if err == nil && strings.HasPrefix(customer.UnifiedID, personalWechatKeyPrefix) && personalIdentity.unifiedID != customer.UnifiedID {
			return identity, CustomerOriginStatusConflict, "identity_conflict"
		}
	}
	if sender == "" {
		return identity, CustomerOriginStatusMissing, "missing_sender_identity"
	}
	if strings.TrimSpace(customer.SourceChannel) != "" {
		rawChannel := strings.ToLower(strings.TrimSpace(customer.SourceChannel))
		if prefixSender != "" && hasPrefix && normalizeCustomerOriginChannel(rawChannel) == prefixChannel && prefixChannel != "personal_wx" && prefixChannel != "web" {
			columnSender := customerOriginSenderFromCustomer(customer, prefixChannel)
			if columnSender != "" && columnSender != prefixSender {
				return identity, CustomerOriginStatusConflict, "identity_conflict"
			}
		}
	}
	return identity, "", ""
}

func customerOriginSnapshotFromCustomer(customer *model.Customer) CustomerOriginSnapshot {
	snapshot := CustomerOriginSnapshot{
		SourceChannel: customer.SourceChannel, SourceAccountID: customer.SourceAccountID,
		SourceConversationID: customer.SourceConversationID, SourceMessageID: customer.SourceMessageID,
	}
	if customer.FirstTouchAt != nil {
		value := *customer.FirstTouchAt
		snapshot.FirstTouchAt = &value
	}
	if customer.LastTouchAt != nil {
		value := *customer.LastTouchAt
		snapshot.LastTouchAt = &value
	}
	return snapshot
}

func customerOriginDiffSnapshots(original, suggested CustomerOriginSnapshot) []CustomerOriginFieldChange {
	changes := make([]CustomerOriginFieldChange, 0, 6)
	add := func(field, before, after string) {
		if before != after {
			changes = append(changes, CustomerOriginFieldChange{Field: field, Before: before, After: after})
		}
	}
	add("source_channel", original.SourceChannel, suggested.SourceChannel)
	add("source_account_id", original.SourceAccountID, suggested.SourceAccountID)
	add("source_conversation_id", original.SourceConversationID, suggested.SourceConversationID)
	add("source_message_id", original.SourceMessageID, suggested.SourceMessageID)
	add("first_touch_at", customerOriginFormatTime(original.FirstTouchAt), customerOriginFormatTime(suggested.FirstTouchAt))
	add("last_touch_at", customerOriginFormatTime(original.LastTouchAt), customerOriginFormatTime(suggested.LastTouchAt))
	return changes
}

func customerOriginFormatTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func customerOriginRepositoryValues(snapshot CustomerOriginSnapshot) repository.CustomerOriginValues {
	values := repository.CustomerOriginValues{
		SourceChannel: snapshot.SourceChannel, SourceAccountID: snapshot.SourceAccountID,
		SourceConversationID: snapshot.SourceConversationID, SourceMessageID: snapshot.SourceMessageID,
	}
	if snapshot.FirstTouchAt != nil {
		value := *snapshot.FirstTouchAt
		values.FirstTouchAt = &value
	}
	if snapshot.LastTouchAt != nil {
		value := *snapshot.LastTouchAt
		values.LastTouchAt = &value
	}
	return values
}

func customerOriginSnapshotFromRepositoryValues(values repository.CustomerOriginValues) CustomerOriginSnapshot {
	snapshot := CustomerOriginSnapshot{
		SourceChannel: values.SourceChannel, SourceAccountID: values.SourceAccountID,
		SourceConversationID: values.SourceConversationID, SourceMessageID: values.SourceMessageID,
	}
	if values.FirstTouchAt != nil {
		value := *values.FirstTouchAt
		snapshot.FirstTouchAt = &value
	}
	if values.LastTouchAt != nil {
		value := *values.LastTouchAt
		snapshot.LastTouchAt = &value
	}
	return snapshot
}

func customerOriginStoredSnapshots(stored *model.CustomerOriginRepairItem) (CustomerOriginSnapshot, CustomerOriginSnapshot, error) {
	var original, applied CustomerOriginSnapshot
	if err := json.Unmarshal([]byte(stored.OriginalSnapshot), &original); err != nil {
		return original, applied, err
	}
	if err := json.Unmarshal([]byte(stored.AppliedSnapshot), &applied); err != nil {
		return original, applied, err
	}
	return original, applied, nil
}

func customerOriginReportItemFromStored(stored *model.CustomerOriginRepairItem) CustomerOriginRepairItem {
	item := CustomerOriginRepairItem{
		CustomerID: stored.CustomerID, Status: stored.Status, ApplicationStatus: stored.Status,
		ConflictReason: stored.Reason, ApplicationReason: stored.RollbackReason,
	}
	original, applied, err := customerOriginStoredSnapshots(stored)
	if err == nil {
		item.Original = original
		item.Suggested = &applied
		item.SourceComplete = original.completeSource()
		item.TimeTrusted = original.completeTimes() && customerOriginFormatTime(original.FirstTouchAt) == customerOriginFormatTime(applied.FirstTouchAt) &&
			customerOriginFormatTime(original.LastTouchAt) == customerOriginFormatTime(applied.LastTouchAt)
	}
	if strings.TrimSpace(stored.EvidenceJSON) != "" && strings.TrimSpace(stored.EvidenceJSON) != "{}" {
		var evidence CustomerOriginEvidenceSummary
		if json.Unmarshal([]byte(stored.EvidenceJSON), &evidence) == nil {
			item.Evidence = &evidence
		}
	}
	return item
}

func customerOriginReportFromStoredBatch(batch *model.CustomerOriginRepairBatch) (*CustomerOriginRepairReport, error) {
	var report CustomerOriginRepairReport
	if strings.TrimSpace(batch.ReportJSON) != "" && strings.TrimSpace(batch.ReportJSON) != "{}" {
		if err := json.Unmarshal([]byte(batch.ReportJSON), &report); err != nil {
			return nil, err
		}
	}
	report.Mode = "execute"
	report.BatchID = batch.ID
	if report.TouchScope == "" {
		report.TouchScope = customerOriginTouchScope
	}
	if report.Notice == "" {
		report.Notice = customerOriginTouchNotice
	}
	return &report, nil
}
