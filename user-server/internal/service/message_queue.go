package service

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	"github.com/google/uuid"
)

type queueKey struct {
	tenantID uint
	queueID  string
}

type cachedMessageQueue struct {
	writeMu   sync.Mutex
	messages  []model.QueuedMessage
	index     map[string]int
	status    model.QueueStatus
	uncertain int
}

type messageQueueRepository interface {
	CreateBatch(context.Context, *model.WhatsAppQueueStatus, []*model.WhatsAppMessageQueue) error
	RecordOutcome(context.Context, *model.WhatsappGroupMessage, string) error
	ListMessagesByQueueID(context.Context, string) ([]model.WhatsAppMessageQueue, error)
	GetQueueStatusByQueueID(context.Context, string) (*model.WhatsAppQueueStatus, error)
	ListQueueStatuses(context.Context, int, int) ([]model.WhatsAppQueueStatus, int64, error)
}

type MessageQueueService struct {
	repo   messageQueueRepository
	queues map[queueKey]*cachedMessageQueue
	mu     sync.RWMutex
}

func NewMessageQueueService() *MessageQueueService {
	return &MessageQueueService{
		repo:   repository.NewMessageQueueRepository(),
		queues: make(map[queueKey]*cachedMessageQueue),
	}
}

func (mq *MessageQueueService) AddBatch(ctx context.Context, messages []model.QueuedMessage) (string, error) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) || len(messages) == 0 {
		return "", fmt.Errorf("群发队列缺少租户或消息")
	}
	index := make(map[string]int, len(messages))
	for position, message := range messages {
		if _, duplicate := index[message.ID]; duplicate || message.ID == "" || message.Status != "" {
			return "", fmt.Errorf("群发消息标识或状态无效")
		}
		index[message.ID] = position
	}
	queueID := "queue_" + uuid.NewString()

	queueStatus := &model.WhatsAppQueueStatus{
		TenantID: tenantID,
		QueueID:  queueID,
		Total:    len(messages),
		Sent:     0,
		Failed:   0,
		Status:   "pending",
	}

	dbMessages := make([]*model.WhatsAppMessageQueue, 0, len(messages))
	for _, msg := range messages {
		dbMessages = append(dbMessages, &model.WhatsAppMessageQueue{
			TenantID:  tenantID,
			QueueID:   queueID,
			MessageID: msg.ID,
			Content:   msg.Content,
			Status:    "pending",
			Platform:  "whatsapp",
			Recipient: msg.PhoneNumber,
		})
	}
	if err := mq.repo.CreateBatch(ctx, queueStatus, dbMessages); err != nil {
		return "", fmt.Errorf("持久化队列消息失败: %w", err)
	}

	mq.mu.Lock()
	defer mq.mu.Unlock()

	now := time.Now()
	mq.queues[queueKey{tenantID, queueID}] = &cachedMessageQueue{
		messages: slices.Clone(messages), index: index,
		status: model.QueueStatus{QueueID: queueID, Total: len(messages), Status: "pending", Created: now, Updated: now},
	}

	return queueID, nil
}

func (mq *MessageQueueService) GetQueue(ctx context.Context, queueID string) []model.QueuedMessage {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return nil
	}
	mq.mu.RLock()
	if queue := mq.queues[queueKey{tenantID, queueID}]; queue != nil {
		messages := slices.Clone(queue.messages)
		mq.mu.RUnlock()
		return messages
	}
	mq.mu.RUnlock()

	dbMessages, err := mq.repo.ListMessagesByQueueID(ctx, queueID)
	if err != nil {
		logger.Errorf("从数据库加载队列消息失败 queueID=%s: %v", queueID, err)
		return []model.QueuedMessage{}
	}
	if len(dbMessages) == 0 {
		return []model.QueuedMessage{}
	}

	messages := make([]model.QueuedMessage, 0, len(dbMessages))
	for _, m := range dbMessages {
		messages = append(messages, model.QueuedMessage{
			ID:          m.MessageID,
			PhoneNumber: m.Recipient,
			Content:     m.Content,
			Status:      m.Status,
		})
	}
	return messages
}

func (mq *MessageQueueService) UpdateStatus(ctx context.Context, queueID, messageID, outcome string) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return
	}
	mq.mu.RLock()
	queue := mq.queues[queueKey{tenantID, queueID}]
	mq.mu.RUnlock()
	if queue == nil {
		return
	}
	queue.writeMu.Lock()
	defer queue.writeMu.Unlock()
	position, exists := queue.index[messageID]
	if !exists || queue.messages[position].Status != "" {
		return
	}
	if outcome != "sent" && outcome != "failed" {
		outcome = "uncertain"
	}
	terminal := "pending"
	if queue.status.Sent+queue.status.Failed+queue.uncertain+1 == queue.status.Total {
		terminal = "completed"
		if queue.uncertain > 0 || outcome == "uncertain" {
			terminal = "uncertain"
		}
	}
	message := queue.messages[position]
	record := &model.WhatsappGroupMessage{
		ID: uuid.NewString(), TenantID: tenantID, QueueID: queueID, MessageID: messageID,
		LeadID: message.LeadID, Phone: message.PhoneNumber, Content: message.Content,
		TemplateID: message.TemplateID, Status: outcome, SentAt: time.Now(),
	}
	switch outcome {
	case "failed":
		record.ErrorMsg = "账号不可用或发送被拒绝"
	case "uncertain":
		record.ErrorMsg = "发送结果待核实，避免重复发送"
	}
	if err := mq.repo.RecordOutcome(ctx, record, terminal); err != nil {
		logger.Errorf("更新队列状态失败 queueID=%s messageID=%s: %v", queueID, messageID, err)
		outcome = "uncertain"
		if terminal != "pending" {
			terminal = "uncertain"
		}
	}
	mq.mu.Lock()
	defer mq.mu.Unlock()
	switch outcome {
	case "sent":
		queue.status.Sent++
	case "failed":
		queue.status.Failed++
	default:
		queue.uncertain++
	}
	queue.messages[position].Status = outcome
	queue.status.Updated = time.Now()
	queue.status.Status = terminal
}

func (mq *MessageQueueService) GetStatus(ctx context.Context, queueID string) model.QueueStatus {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return model.QueueStatus{}
	}
	mq.mu.RLock()
	if queue := mq.queues[queueKey{tenantID, queueID}]; queue != nil {
		status := queue.status
		mq.mu.RUnlock()
		return status
	}
	mq.mu.RUnlock()

	dbStatus, err := mq.repo.GetQueueStatusByQueueID(ctx, queueID)
	if err != nil || dbStatus == nil {
		return model.QueueStatus{}
	}

	return model.QueueStatus{
		QueueID: dbStatus.QueueID,
		Total:   dbStatus.Total,
		Sent:    dbStatus.Sent,
		Failed:  dbStatus.Failed,
		Status:  dbStatus.Status,
		Created: dbStatus.CreatedAt,
		Updated: dbStatus.UpdatedAt,
	}
}

func (mq *MessageQueueService) ListStatuses(ctx context.Context, page, limit int) ([]model.QueueStatus, int64, error) {
	dbStatuses, total, err := mq.repo.ListQueueStatuses(ctx, page, limit)
	if err != nil {
		return nil, 0, err
	}

	result := make([]model.QueueStatus, 0, len(dbStatuses))
	for _, s := range dbStatuses {
		result = append(result, model.QueueStatus{
			QueueID: s.QueueID,
			Total:   s.Total,
			Sent:    s.Sent,
			Failed:  s.Failed,
			Status:  s.Status,
			Created: s.CreatedAt,
			Updated: s.UpdatedAt,
		})
	}
	return result, total, nil
}
