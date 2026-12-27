// customer_service_plus.go 客服工作台增强（协作锁/内部备注/状态板/标签规则/快捷回复文件夹）
//
// 五层：本文件为 Service 层。数据访问全部经 Repository，不直连 DB。
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

// EditLockTTL 会话编辑锁 TTL（协作碰撞检测）
const EditLockTTL = 5 * time.Minute

// ---- 阶段三 3.1：编辑锁 TTL 接进参数中心（misc.edit_lock_ttl） ----
// 这把锁的语义是"两个坐席同时打开同一会话时，后看到的那位被劝退"。
// TTL 同时承担两件事：抢占后的独占时长，以及持锁人异常退出（关浏览器/断网）后的
// 自愈时间——锁表没有后台清理线程，全靠 ExpiresAt 过期。
// 所以调它是在"协作碰撞检测的灵敏度"与"坐席被锁在门外的时长"之间取舍，不是纯调优。

// editLockTTLProvider 数据源是 config_params 的 misc.edit_lock_ttl。
var editLockTTLProvider = func() time.Duration { return EditLockTTL }

// SetEditLockTTLProvider 注入编辑锁 TTL 读取口。传 nil 视为不注入。
func SetEditLockTTLProvider(fn func() time.Duration) {
	if fn != nil {
		editLockTTLProvider = fn
	}
}

// EffectiveEditLockTTL 当前生效的编辑锁 TTL。
// 非正数回落编译期默认值：0 会让锁在写下的瞬间就过期，协作碰撞检测整套失效，
// 而且外表看不出来（接口照常返回"抢到了"）。
func EffectiveEditLockTTL() time.Duration {
	if v := editLockTTLProvider(); v > 0 {
		return v
	}
	return EditLockTTL
}

// EditLock 会话编辑锁条目
type EditLock struct {
	SessionID string    `json:"session_id"`
	Holder    string    `json:"holder"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CustomerServicePlusService 客服增强服务
// R29（L4 收口）：struct 不再持有 *gorm.DB——174a4717 收敛时删了 SQL 却漏删字段，
// 且 FromGlobal 把全局句柄当参数传回（审计 grep 命中根源）。仓储全走无参工厂自取。
type CustomerServicePlusService struct {
	sessionRepo *repository.CustomerSessionRepository
	msgRepo     *repository.SessionMessageRepository
	tagRepo     *repository.SessionTagRepository
	folderRepo  *repository.QuickReplyFolderRepository
	agentRepo   *repository.AgentStatusRepository

	opsRepo       *repository.CSPlusOpsRepository
	savedViewRepo *repository.SavedViewRepository
	reportSubRepo *repository.ReportSubscriptionRepository
	emailSvc      *EmailService

	mu    sync.Mutex
	locks map[string]EditLock
}

// NewCustomerServicePlusService 构造（无参仓储工厂——装配层不再传 DB 句柄，
// 对齐 message_hub.go:132 NewMessageHubService 先例）
func NewCustomerServicePlusService() *CustomerServicePlusService {
	return &CustomerServicePlusService{
		sessionRepo:   repository.NewCustomerSessionRepository(),
		msgRepo:       repository.NewSessionMessageRepository(),
		tagRepo:       repository.NewSessionTagRepository(),
		folderRepo:    repository.NewQuickReplyFolderRepository(),
		agentRepo:     repository.NewAgentStatusRepository(),
		opsRepo:       repository.NewCSPlusOpsRepository(),
		savedViewRepo: repository.NewSavedViewRepository(),
		reportSubRepo: repository.NewReportSubscriptionRepository(),
		emailSvc:      NewEmailServiceAuto(),
		locks:         map[string]EditLock{},
	}
}

// ErrCollabSessionNotFound 会话不存在（编辑锁 / 内部备注的公共前置校验）。
// 用哨兵而非裸字符串：控制器要按它翻 404 —— 否则编辑锁能锁住任意 ID、
// 内部备注能写到不存在的会话上，留下永远读不到的孤儿数据。
var ErrCollabSessionNotFound = errors.New("会话不存在")

// ensureSessionExists 校验会话存在且对当前租户可见（GORM 多租户插件自动加 tenant_id）。
func (s *CustomerServicePlusService) ensureSessionExists(ctx context.Context, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("%w: 缺少会话 ID", ErrCollabSessionNotFound)
	}
	if _, err := s.sessionRepo.GetBySessionID(ctx, sessionID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: %s", ErrCollabSessionNotFound, sessionID)
		}
		return err
	}
	return nil
}

// EnsureSessionExists 供控制器在回 200/409 之前先把「会话不存在」翻成 404。
func (s *CustomerServicePlusService) EnsureSessionExists(ctx context.Context, sessionID string) error {
	return s.ensureSessionExists(ctx, sessionID)
}

// purgeExpiredLocks 清掉已过期的锁条目（调用方需已持有 s.mu）。
// 锁表没有后台清理线程，不顺手清理就会随「打开过的会话数」无界增长。
func (s *CustomerServicePlusService) purgeExpiredLocks(now time.Time) {
	for k, v := range s.locks {
		if !v.ExpiresAt.After(now) {
			delete(s.locks, k)
		}
	}
}

// AcquireEditLock 抢占编辑锁（他人持锁未过期 → false）
//
// 会话存在性由控制器（EnsureSessionExists）先校验：锁本身是纯内存结构，
// 服务层再查一次 DB 只会让单元测试被迫造会话数据，不产生额外保护。
func (s *CustomerServicePlusService) AcquireEditLock(_ context.Context, sessionID, holder string) (EditLock, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.purgeExpiredLocks(now)
	if cur, ok := s.locks[sessionID]; ok && cur.ExpiresAt.After(now) && cur.Holder != holder {
		return cur, false
	}
	lock := EditLock{SessionID: sessionID, Holder: holder, ExpiresAt: now.Add(EffectiveEditLockTTL())}
	s.locks[sessionID] = lock
	return lock, true
}

// ReleaseEditLock 释放锁（仅持有人可释放）
func (s *CustomerServicePlusService) ReleaseEditLock(_ context.Context, sessionID, holder string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.locks[sessionID]
	if !ok || (holder != "" && cur.Holder != holder) {
		return false
	}
	delete(s.locks, sessionID)
	return true
}

// GetEditLock 查询锁状态（过期视为无锁；会话存在性同样由控制器先校验）
func (s *CustomerServicePlusService) GetEditLock(_ context.Context, sessionID string) (EditLock, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.locks[sessionID]
	if !ok || !cur.ExpiresAt.After(time.Now()) {
		return EditLock{}, false
	}
	return cur, true
}

// AddInternalNote 写入内部备注
func (s *CustomerServicePlusService) AddInternalNote(ctx context.Context, sessionID, content, senderID, senderName string) (*model.SessionMessage, error) {
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("备注内容不能为空")
	}
	if err := s.ensureSessionExists(ctx, sessionID); err != nil {
		return nil, err
	}
	msg := &model.SessionMessage{
		SessionID:  sessionID,
		Content:    content,
		SenderType: "staff",
		SenderID:   senderID,
		SenderName: senderName,
		IsInternal: true,
	}
	if err := s.msgRepo.Create(ctx, msg); err != nil {
		return nil, err
	}
	return msg, nil
}

// ListInternalNotes 内部备注列表（仅 is_internal）
func (s *CustomerServicePlusService) ListInternalNotes(ctx context.Context, sessionID string, limit int) ([]*model.SessionMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if err := s.ensureSessionExists(ctx, sessionID); err != nil {
		return nil, err
	}
	return s.msgRepo.ListInternalBySession(ctx, sessionID, limit)
}

// SaveTagRuleRequest 规则保存请求
type TagRuleRequest struct {
	Code          string `json:"code" binding:"required"`
	RuleCondition string `json:"rule_condition"`
}

// ListTagRules 标签规则列表
func (s *CustomerServicePlusService) ListTagRules(ctx context.Context) ([]*model.SessionTag, error) {
	return s.tagRepo.GetByMerchant(ctx)
}

// SaveTagRule 保存规则条件（按 code 定位标签；不存在则自动创建；空条件=仅手动）
func (s *CustomerServicePlusService) SaveTagRule(ctx context.Context, req *TagRuleRequest) error {
	err := s.tagRepo.UpdateRuleCondition(ctx, req.Code, req.RuleCondition)
	if err == nil {
		return nil
	}

	tag := &model.SessionTag{
		Name:          req.Code,
		Code:          req.Code,
		RuleCondition: req.RuleCondition,
	}
	if err := s.tagRepo.Create(ctx, tag); err != nil {
		return err
	}
	return nil
}

// ApplyTagRule 对会话执行标签规则：命中条件的 tag code 追加进 session.Tags
//
// 条件 JSON: {"keywords":["退款","投诉"]} — 命中会话任一消息即应用；空条件不应用。
func (s *CustomerServicePlusService) ApplyTagRule(ctx context.Context, sessionID string) (map[string]any, error) {
	sess, err := s.sessionRepo.GetBySessionID(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	tags, err := s.tagRepo.GetByMerchant(ctx)
	if err != nil {
		return nil, err
	}
	msgs, err := s.msgRepo.ListAllBySessionID(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	for _, m := range msgs {
		text.WriteString(m.Content)
		text.WriteString("\n")
	}
	current := parseSessionTags(sess.Tags)

	applied := []string{}
	for _, t := range tags {
		if t.RuleCondition == "" {
			continue
		}
		var cond struct {
			Keywords []string `json:"keywords"`
		}
		if err := json.Unmarshal([]byte(t.RuleCondition), &cond); err != nil {
			continue
		}
		if len(cond.Keywords) == 0 {
			continue
		}
		for _, kw := range cond.Keywords {
			if kw != "" && strings.Contains(text.String(), kw) {
				if !csPlusContainsString(current, t.Code) {
					current = append(current, t.Code)
					applied = append(applied, t.Code)
				}
				break
			}
		}
	}
	if len(applied) > 0 {
		merged, _ := json.Marshal(current)
		if err := s.sessionRepo.UpdateTags(ctx, sessionID, string(merged)); err != nil {
			return nil, err
		}
	}
	return map[string]any{"session_id": sessionID, "applied": applied, "tags": current}, nil
}

// AgentBoardEntry 状态板行
type AgentBoardEntry struct {
	AgentID        uint       `json:"agent_id"`
	AgentName      string     `json:"agent_name"`
	Status         string     `json:"status"`
	OpenSessions   int        `json:"open_sessions"`
	MaxSessions    int        `json:"max_sessions"`
	TodayMessages  int        `json:"today_messages"`
	AvgResponseSec int        `json:"avg_response_sec"`
	LastActiveAt   *time.Time `json:"last_active_at,omitempty"`
}

// GetAgentStatusBoard 坐席状态板：全部坐席 + 在办会话（ActiveSessions 由分配/释放链路维护）
func (s *CustomerServicePlusService) GetAgentStatusBoard(ctx context.Context) ([]AgentBoardEntry, error) {
	agents, err := s.agentRepo.ListAllAgents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AgentBoardEntry, 0, len(agents))
	for _, a := range agents {
		entry := AgentBoardEntry{
			AgentID:        a.AgentID,
			AgentName:      a.AgentName,
			Status:         a.Status,
			OpenSessions:   a.ActiveSessions,
			MaxSessions:    a.MaxSessions,
			TodayMessages:  a.TodayMessages,
			AvgResponseSec: a.AvgResponseTime,
		}
		if a.LastActiveAt != nil {
			t := *a.LastActiveAt
			entry.LastActiveAt = &t
		}
		out = append(out, entry)
	}
	return out, nil
}

// ListFolders 文件夹列表
func (s *CustomerServicePlusService) ListFolders(ctx context.Context) ([]*model.QuickReplyFolder, error) {
	return s.folderRepo.List(ctx)
}

// CreateFolder 创建文件夹（重名幂等返回现有）
func (s *CustomerServicePlusService) CreateFolder(ctx context.Context, name string) (*model.QuickReplyFolder, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("文件夹名不能为空")
	}
	return s.folderRepo.Create(ctx, name)
}

// ReorderFolder 调整文件夹顺序
func (s *CustomerServicePlusService) ReorderFolder(ctx context.Context, folderID uint, sortOrder int) error {
	return s.folderRepo.UpdateSortOrder(ctx, folderID, sortOrder)
}

func parseSessionTags(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var arr []string
	if err := json.Unmarshal([]byte(raw), &arr); err != nil {
		parts := strings.Split(raw, ",")
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				arr = append(arr, p)
			}
		}
	}
	if arr == nil {
		arr = []string{}
	}
	return arr
}

func csPlusContainsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// NewCustomerServicePlusServiceFromGlobal 历史别名（装配语义已并入无参构造）
func NewCustomerServicePlusServiceFromGlobal() *CustomerServicePlusService {
	return NewCustomerServicePlusService()
}

func (s *CustomerServicePlusService) DeleteFolder(ctx context.Context, folderID uint) error {
	return s.folderRepo.Delete(ctx, folderID)
}

// SegmentSaveRequest 分群保存请求。
// 原 where_sql 字段是客户端直灌 WHERE 的 SQL 注入通道
// （弱黑名单不拦子查询布尔盲猜），且前端零使用——字段已移除；请求里多余的
// where_sql 会被 ShouldBindJSON 静默忽略，分群规模改由服务端规则计算（待排期）。
type SegmentSaveRequest struct {
	Name        string          `json:"name" binding:"required"`
	Description string          `json:"description"`
	Rules       json.RawMessage `json:"rules"`
	Trigger     string          `json:"trigger"`
}

// SaveSegment 创建分群（真实落库；规模估算通道已移除，见 SegmentSaveRequest 注释）
func (s *CustomerServicePlusService) SaveSegment(ctx context.Context, req *SegmentSaveRequest) (*model.CustomerSegment, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("分群名称不能为空")
	}
	rulesJSON := "{}"
	if len(req.Rules) > 0 {
		rulesJSON = string(req.Rules)
	}
	seg := &model.CustomerSegment{
		Name:        req.Name,
		Description: req.Description,
		RulesJSON:   rulesJSON,
		Trigger:     req.Trigger,
	}
	if err := s.sessionRepo.CreateSegment(ctx, seg); err != nil {
		return nil, err
	}
	return seg, nil
}

// ListSegments 分群列表
func (s *CustomerServicePlusService) ListSegments(ctx context.Context, limit int) ([]*model.CustomerSegment, error) {
	return s.sessionRepo.ListSegments(ctx, limit)
}

// DLQListRow 死信列表行（前端 Dashboard 契约: 含 failedAt）
type DLQListRow struct {
	ID        uint   `json:"id"`
	GroupCode string `json:"group_code"`
	MsgID     string `json:"msg_id"`
	Direction string `json:"direction"`
	Content   string `json:"content"`
	Error     string `json:"error"`
	Retries   int    `json:"retries"`
	FailedAt  string `json:"failedAt"`
}

// DLQList 死信列表
func (s *CustomerServicePlusService) DLQList(ctx context.Context, limit int) ([]*DLQListRow, int64, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	total, err := s.opsRepo.CountFailedMessages(ctx)
	if err != nil {
		return nil, 0, err
	}
	src, err := s.opsRepo.ListFailedMessages(ctx, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]*DLQListRow, 0, len(src))
	for _, r := range src {
		retries := 0
		if len(r.Extra) > 0 {
			var ex map[string]any
			if json.Unmarshal(r.Extra, &ex) == nil {
				if rc, ok := ex["retry_count"].(float64); ok {
					retries = int(rc)
				}
			}
		}
		out = append(out, &DLQListRow{
			ID: r.ID, GroupCode: r.GroupCode, MsgID: r.MsgID, Direction: r.Direction,
			Content: r.Content, Error: "投递失败", Retries: retries,
			FailedAt: r.UpdatedAt.Format("2006-01-02 15:04:05"),
		})
	}
	return out, total, nil
}

// DLQRetryOne 单条重试: failed→pending
func (s *CustomerServicePlusService) DLQRetryOne(ctx context.Context, id uint) error {
	ok, err := s.opsRepo.RetryFailedMessage(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("记录不存在或非失败状态")
	}
	return nil
}

// DLQDrop 丢弃死信（删除）
func (s *CustomerServicePlusService) DLQDrop(ctx context.Context, id uint) error {
	ok, err := s.opsRepo.DropFailedMessage(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("记录不存在或非失败状态")
	}
	return nil
}

// DLQBatchRetry 批量重试（返回真实重入队数量；上限单批 500 防风暴）
func (s *CustomerServicePlusService) DLQBatchRetry(ctx context.Context) (int64, error) {
	return s.opsRepo.BatchRetryFailed(ctx)
}

// SetSessionPriority 设置会话优先级（0 普通 / 1 低 / 2 高 / 3 紧急）
func (s *CustomerServicePlusService) SetSessionPriority(ctx context.Context, sessionID string, level int) error {
	if level < 0 || level > 3 {
		return fmt.Errorf("优先级取值 0-3")
	}
	ok, err := s.opsRepo.UpdateSessionFieldBySessionID(ctx, sessionID, "priority", level)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("会话不存在")
	}
	return nil
}

// SnoozeSession 暂缓会话 N 小时（到期自动回活跃）
func (s *CustomerServicePlusService) SnoozeSession(ctx context.Context, sessionID string, hours float64) (time.Time, error) {
	if hours <= 0 || hours > 24*30 {
		return time.Time{}, fmt.Errorf("暂缓时长须在 0-720 小时")
	}
	until := time.Now().Add(time.Duration(hours * float64(time.Hour)))
	ok, err := s.opsRepo.UpdateSessionFieldBySessionID(ctx, sessionID, "snoozed_until", until)
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return time.Time{}, fmt.Errorf("会话不存在")
	}
	return until, nil
}

// UnsnoozeSession 取消暂缓
func (s *CustomerServicePlusService) UnsnoozeSession(ctx context.Context, sessionID string) error {
	ok, err := s.opsRepo.UpdateSessionFieldBySessionID(ctx, sessionID, "snoozed_until", nil)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("会话不存在")
	}
	return nil
}

// RecoverSnoozed cron 到期恢复：snoozed_until 已过 → 置 NULL（返回恢复条数）
func (s *CustomerServicePlusService) RecoverSnoozed(ctx context.Context) (int64, error) {
	return s.opsRepo.RecoverSnoozed(ctx)
}

var officeHoursOnce sync.Once
var officeHoursSvc *OfficeHoursService

// GetOfficeHoursService 获取实例
func GetOfficeHoursService() *OfficeHoursService {
	officeHoursOnce.Do(func() { officeHoursSvc = NewOfficeHoursService(repository.NewOfficeHoursRepo()) })
	return officeHoursSvc
}

// MaybeSendAwayReply 新会话非工作时间自动回复入口（fire-and-forget，由会话创建链路调用）
func MaybeSendAwayReply(ctx context.Context, sessionID, conversationID, platform, accountID string) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf("[panic-recover] %T: %v\n%s", r, r, string(debug.Stack()))
			}
		}()
		// 请求 ctx 会随响应取消，但租户归属必须带进协程：裸 Background 在 on 模式下
		// 读不到本租户的办公时间配置，离店回复写库也会被隔离 callback 拒绝。
		bg, cancel := context.WithTimeout(tenant.BackgroundWithTenant(ctx), utils.ShortTimeout)
		defer cancel()
		GetOfficeHoursService().SendAwayReplyIfClosed(bg, sessionID, conversationID, platform, accountID)
	}()
}
