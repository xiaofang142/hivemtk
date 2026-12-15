package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/pkg/urlguard"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

// WebhookSubscription 出站 Webhook 订阅（别名，模型已收敛到 model 层）
type WebhookSubscription = model.WebhookSubscription

// Webhook 事件常量

// validateWebhookTargetURL 是出站 webhook 目标 URL 的校验缝（默认严格档：拒绝私网/环回/userinfo/fragment）。
// 测试可通过替换此变量放宽；负例用例必须显式恢复为严格档。
var validateWebhookTargetURL = urlguard.ValidateEgressHTTPURL

// newWebhookOutClient 构造生产用出站客户端：带拨号期 SSRF 复校的 Transport，且禁用自动重定向
// （避免 302 跳到内网目标绕过配置期校验）。测试缝集中在此，便于负例用例锁定生产档。
var newWebhookOutClient = func() *http.Client {
	return &http.Client{
		Timeout:   5 * time.Second,
		Transport: urlguard.GuardedTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

var webhookOutClient = newWebhookOutClient()

const (
	webhookReplayMaxAttempts = 8
	// HTTP 有效超时为 5s；lease 必须更长，避免旧 worker 仍在投递时被恢复。
	webhookReplayLease = 2 * utils.ShortTimeout
)

// PublishWebhookEvent 事件发布（fire-and-forget，失败仅日志，绝不阻塞主链路）
// 便捷入口：使用全局单例 WebhookSubService
func PublishWebhookEvent(ctx context.Context, event string, payload map[string]any) {
	NewWebhookSubServiceFromGlobal().PublishEvent(ctx, event, payload)
}

// WebhookSubService CRUD 服务
type WebhookSubService struct {
	repo       *repository.WebhookSubscriptionRepository
	deliveries repository.WebhookDeliveryRepository
}

// NewWebhookSubService 构造（无参仓储工厂）
func NewWebhookSubService() *WebhookSubService {
	return &WebhookSubService{
		repo:       repository.NewWebhookSubscriptionRepository(),
		deliveries: repository.NewWebhookDeliveryRepository(),
	}
}

// NewWebhookSubServiceFromGlobal 历史别名（装配语义已并入无参构造）
func NewWebhookSubServiceFromGlobal() *WebhookSubService { return NewWebhookSubService() }

// Create 创建订阅（URL 必须 http(s)，secret 自动生成）
func (s *WebhookSubService) Create(ctx context.Context, url, events string) (*model.WebhookSubscription, error) {
	if err := validateWebhookTargetURL(url); err != nil {
		return nil, fmt.Errorf("url 非法或不是公网地址: %w", err)
	}
	if strings.TrimSpace(events) == "" {
		events = "all"
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("failed to generate webhook secret: %w", err)
	}
	secret := "whsec_" + base64.RawURLEncoding.EncodeToString(b)
	sub := &model.WebhookSubscription{URL: url, Events: events, Secret: secret, Enabled: true}
	if err := s.repo.Create(ctx, sub); err != nil {
		return nil, err
	}
	return sub, nil
}

// List 订阅列表
func (s *WebhookSubService) List(ctx context.Context) ([]*model.WebhookSubscription, error) {
	return s.repo.List(ctx)
}

// Delete 删除
func (s *WebhookSubService) Delete(ctx context.Context, id uint) error {
	return s.repo.Delete(ctx, id)
}

// PublishEvent 统一出站 hook 投递（路由3）：签名 + 重试 + 死信日志，不阻塞主链路。
func (s *WebhookSubService) PublishEvent(ctx context.Context, event string, payload map[string]any) {
	subs, err := s.repo.ListEnabledByEvent(ctx, event)
	if err != nil || len(subs) == 0 {
		return
	}
	body, _ := json.Marshal(map[string]any{
		"schema_version": "hivemtk.hook.v1",
		"event":          event,
		"timestamp":      time.Now().Format(time.RFC3339),
		"data":           payload,
	})
	for _, sub := range subs {
		go func(sub model.WebhookSubscription, body []byte) {
			defer func() {
				if r := recover(); r != nil {
					logger.Errorf("[panic-recover] %T: %v\n%s", r, r, string(debug.Stack()))
				}
			}()
			deliverWebhookWithRetry(sub, event, body)
		}(sub, body)
	}
}

func deliverWebhookWithRetry(sub model.WebhookSubscription, event string, body []byte) {
	backoffs := []time.Duration{0, 2 * time.Second, 5 * time.Second}
	var lastErr error
	var lastStatus int
	attempts := 0
	for i, wait := range backoffs {
		if wait > 0 {
			time.Sleep(wait)
		}
		status, _, code, err := deliverWebhookOnce(sub, event, body)
		attempts = i + 1
		lastStatus = code
		lastErr = err
		if status == "success" {
			if err := recordWebhookDelivery(sub, event, body, "success", attempts, lastStatus, nil); err != nil {
				slog.Error("[WebhookOut] 成功投递落库失败", "url", sub.URL, "event", event, "err", err)
			}
			return
		}
		if code >= 400 && code < 500 && code != 429 {
			break
		}
	}
	slog.Error("[WebhookOut] 死信", "url", sub.URL, "event", event, "status", lastStatus, "err", lastErr)
	if err := recordWebhookDelivery(sub, event, body, "dead_letter", attempts, lastStatus, lastErr); err != nil {
		slog.Error("[WebhookOut] 死信落库失败", "url", sub.URL, "event", event, "err", err)
	}
}

// webhookDeliveryID 是同一逻辑投递在首次重试与死信 replay 间的稳定幂等键。
func webhookDeliveryID(sub model.WebhookSubscription, event string, body []byte) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d\x00%d\x00%s\x00", sub.TenantID, sub.ID, event)
	_, _ = h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func deliverWebhookOnce(sub model.WebhookSubscription, event string, body []byte) (status string, attempts int, responseCode int, err error) {
	// 运行期再校验一次：存量坏行可能是旧版本写入的私网地址，必须在发起请求前挡住。
	if err := validateWebhookTargetURL(sub.URL); err != nil {
		return "dead_letter", 1, 0, fmt.Errorf("webhook 目标非法: %w", err)
	}
	reqCtx, cancel := context.WithTimeout(context.Background(), utils.ShortTimeout)
	defer cancel()
	req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, sub.URL, strings.NewReader(string(body)))
	if reqErr != nil {
		return "dead_letter", 1, 0, reqErr
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hivemtk-Event", event)
	req.Header.Set("X-Hivemtk-Delivery-ID", webhookDeliveryID(sub, event, body))
	mac := hmac.New(sha256.New, []byte(sub.Secret))
	mac.Write(body)
	req.Header.Set("X-Hivemtk-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, doErr := webhookOutClient.Do(req)
	if doErr != nil {
		slog.Warn("[WebhookOut] 投递失败", "url", sub.URL, "event", event, "attempt", 1, "err", doErr)
		return "dead_letter", 1, 0, doErr
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return "success", 1, resp.StatusCode, nil
	}
	slog.Warn("[WebhookOut] 远端非 2xx", "url", sub.URL, "event", event, "attempt", 1, "status", resp.StatusCode)
	return "dead_letter", 1, resp.StatusCode, fmt.Errorf("status %d", resp.StatusCode)
}

func recordWebhookDelivery(sub model.WebhookSubscription, event string, body []byte, status string, attempts, responseCode int, err error) error {
	rec := &model.WebhookDelivery{
		TenantID:       sub.TenantID,
		SubscriptionID: sub.ID,
		Event:          event,
		Payload:        string(body),
		Status:         status,
		Attempts:       attempts,
		ResponseCode:   responseCode,
	}
	if err != nil {
		rec.LastError = err.Error()
	}
	if status == "success" {
		now := time.Now()
		rec.DeliveredAt = &now
	}
	ctx := tenant.ContextWithDefault(context.Background())
	if sub.TenantID > 0 {
		ctx = tenant.WithTenantID(ctx, sub.TenantID)
	}
	return repository.NewWebhookDeliveryRepository().Create(ctx, rec)
}

func webhookDeliveryScope(ctx context.Context) (context.Context, uint, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if tenant.IsSystemScope(ctx) {
		return ctx, 0, nil
	}
	if id, ok := tenant.FromContext(ctx); ok {
		if id == 0 {
			return ctx, 0, fmt.Errorf("webhook delivery tenant context id must be positive")
		}
		return ctx, id, nil
	}
	if tenant.IsMultiTenant() {
		return ctx, 0, fmt.Errorf("webhook delivery tenant context required")
	}
	ctx = tenant.ContextWithDefault(ctx)
	return ctx, tenant.DefaultTenantID, nil
}

// ReplayDeadWebhookDeliveries 重投死信（Route 3）：CAS claim + 行版本条件完成。
func (s *WebhookSubService) ReplayDeadWebhookDeliveries(ctx context.Context, limit int) (int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if s == nil || s.deliveries == nil || s.repo == nil {
		return 0, fmt.Errorf("webhook replay repository unavailable")
	}
	scopedCtx, tenantID, err := webhookDeliveryScope(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := s.deliveries.ListReplayCandidates(scopedCtx, tenantID, webhookReplayMaxAttempts, time.Now().Add(-webhookReplayLease), limit)
	if err != nil {
		return 0, err
	}
	replayed := 0
	for i := range rows {
		row := rows[i]
		now := time.Now()
		claim, err := s.deliveries.ClaimReplay(scopedCtx, row.ID, tenantID, webhookReplayMaxAttempts, now, webhookReplayLease)
		if err != nil {
			return replayed, err
		}
		if claim == nil {
			continue
		}
		sub, err := s.repo.FindEnabledByID(scopedCtx, row.SubscriptionID)
		if err != nil {
			return replayed, err
		}
		status, code := "dead_letter", 0
		var deliveryErr error
		if sub == nil {
			deliveryErr = fmt.Errorf("webhook subscription %d disabled or not found", row.SubscriptionID)
		} else {
			status, _, code, deliveryErr = deliverWebhookOnce(*sub, row.Event, []byte(row.Payload))
		}
		completed, err := s.deliveries.CompleteReplay(scopedCtx, *claim, status, code, deliveryErr, time.Now())
		if err != nil {
			return replayed, err
		}
		if !completed {
			return replayed, fmt.Errorf("webhook delivery %d claim lost before completion", row.ID)
		}
		replayed++
	}
	return replayed, nil
}

// ListWebhookDeliveries 列表（管理端观测 hook 投递/死信）。
func (s *WebhookSubService) ListWebhookDeliveries(ctx context.Context, status string, limit int) ([]model.WebhookDelivery, error) {
	if s == nil || s.deliveries == nil {
		return nil, fmt.Errorf("webhook delivery repository unavailable")
	}
	scopedCtx, _, err := webhookDeliveryScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.deliveries.List(scopedCtx, status, limit)
}

// SetCustomAttributes 更新客户自定义属性（JSONB merge）
func (s *CustomerServicePlusService) SetCustomAttributes(ctx context.Context, customerID string, attrs map[string]any) (map[string]any, error) {
	curStr, err := s.opsRepo.GetCustomerCustomAttributes(ctx, customerID)
	if err != nil {
		return nil, err
	}
	merged := map[string]any{}
	_ = json.Unmarshal([]byte(curStr), &merged)
	for k, v := range attrs {
		merged[k] = v
	}
	raw, _ := json.Marshal(merged)
	ok, err := s.opsRepo.UpdateCustomerCustomAttributes(ctx, customerID, string(raw))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return merged, nil
}

// SavedView 保存视图（别名，模型已收敛到 model 层）
type SavedView = model.SavedView

// CreateSavedView 创建视图（同名覆盖）
func (s *CustomerServicePlusService) CreateSavedView(ctx context.Context, userID uint, name, route, filter string) (*model.SavedView, error) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(route) == "" {
		return nil, fmt.Errorf("name/route 必填")
	}
	s.savedViewRepo.DeleteByName(ctx, userID, name, route)
	v := &model.SavedView{UserID: userID, Name: name, Route: route, Filter: filter}
	if err := s.savedViewRepo.Create(ctx, v); err != nil {
		return nil, err
	}
	return v, nil
}

// ListSavedViews 视图列表（按用户+路由）
func (s *CustomerServicePlusService) ListSavedViews(ctx context.Context, userID uint, route string) ([]*model.SavedView, error) {
	return s.savedViewRepo.ListByUserAndRoute(ctx, userID, route)
}

// DeleteSavedView 删除视图
func (s *CustomerServicePlusService) DeleteSavedView(ctx context.Context, id, userID uint) error {
	ok, err := s.savedViewRepo.DeleteOwned(ctx, id, userID)
	if err != nil {
		return err
	}
	if !ok {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ReportSubscription 报表订阅（别名，模型已收敛到 model 层）
type ReportSubscription = model.ReportSubscription

// CreateReportSubscription 订阅报表
func (s *CustomerServicePlusService) CreateReportSubscription(ctx context.Context, email, schedule string) (*model.ReportSubscription, error) {
	if !strings.Contains(email, "@") {
		return nil, fmt.Errorf("邮箱格式无效")
	}
	if schedule != "daily" && schedule != "weekly" {
		schedule = "daily"
	}

	s.reportSubRepo.DeleteByEmail(ctx, email)
	sub := &model.ReportSubscription{Email: email, Schedule: schedule, Enabled: true}
	if err := s.reportSubRepo.Create(ctx, sub); err != nil {
		return nil, err
	}
	return sub, nil
}

// ListReportSubscriptions 订阅列表
func (s *CustomerServicePlusService) ListReportSubscriptions(ctx context.Context) ([]*model.ReportSubscription, error) {
	return s.reportSubRepo.List(ctx)
}

// DeleteReportSubscription 退订
func (s *CustomerServicePlusService) DeleteReportSubscription(ctx context.Context, id uint) error {
	return s.reportSubRepo.Delete(ctx, id)
}

func reportDeliveryDue(sub model.ReportSubscription, now time.Time, manual bool) bool {
	if !sub.Enabled || manual || sub.LastSent == nil {
		return sub.Enabled
	}
	intervalDays := 1
	if sub.Schedule == "weekly" {
		intervalDays = 7
	}
	nextDelivery := timeutil.StartOfBusinessDay(*sub.LastSent).AddDate(0, 0, intervalDays)
	return !now.Before(nextDelivery)
}

func (s *CustomerServicePlusService) SendScheduledReports(ctx context.Context) (int, error) {
	return s.sendReports(ctx, false)
}

func (s *CustomerServicePlusService) SendReportsNow(ctx context.Context) (int, error) {
	return s.sendReports(ctx, true)
}

func (s *CustomerServicePlusService) sendReports(ctx context.Context, manual bool) (int, error) {
	subs, err := s.reportSubRepo.ListEnabled(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	due := subs[:0]
	for _, sub := range subs {
		if reportDeliveryDue(sub, now, manual) {
			due = append(due, sub)
		}
	}
	if len(due) == 0 {
		return 0, nil
	}

	yesterday := timeutil.BusinessDate(timeutil.StartOfBusinessDay(now).AddDate(0, 0, -1))
	rows, err := s.reportSubRepo.DailyReportSummary(ctx, yesterday)
	if err != nil {
		return 0, err
	}
	var csv strings.Builder
	csv.WriteString("指标,数量\n")
	for _, r := range rows {
		csv.WriteString(fmt.Sprintf("%s,%d\n", r.Metric, r.Value))
	}

	emailSvc := s.emailSvc
	sent := 0
	for _, sub := range due {
		subject := fmt.Sprintf("每日数据报表 %s", yesterday)
		html := "<pre style='font-family:monospace'>" + csv.String() + "</pre>"
		if _, err := emailSvc.Send(ctx, 0, sub.Email, subject, html, nil); err != nil {
			slog.Warn("[ReportCron] 报表发送失败", "email", sub.Email, "err", err)
			continue
		}
		s.reportSubRepo.MarkSent(ctx, sub.ID, time.Now())
		sent++
	}
	return sent, nil
}

// SessionTranscript 导出转录（csv=true 时返回 CSV 两列）
func (s *CustomerServicePlusService) SessionTranscript(ctx context.Context, sessionID string, csv bool) (string, string, error) {
	msgs, err := s.reportSubRepo.ListSessionTranscriptMessages(ctx, sessionID)
	if err != nil {
		return "", "", err
	}
	if len(msgs) == 0 {
		return "", "", gorm.ErrRecordNotFound
	}
	if csv {
		var b strings.Builder
		b.WriteString("时间,发送方,内容\n")
		for _, m := range msgs {
			line := strings.ReplaceAll(m.Content, "\"", "\"\"")
			line = strings.ReplaceAll(line, "\n", " ")
			fmt.Fprintf(&b, "%s,%s,\"%s\"\n", m.CreatedAt.Format("2006-01-02 15:04:05"), whoOf2(m), line)
		}
		return "text/csv", b.String(), nil
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("会话转录 %s\n导出时间 %s\n====================\n\n",
		sessionID, time.Now().Format("2006-01-02 15:04")))
	for _, m := range msgs {
		fmt.Fprintf(&b, "[%s] %s:\n%s\n\n", m.CreatedAt.Format("15:04:05"), whoOf2(m), m.Content)
	}
	return "text/plain", b.String(), nil
}

func whoOf2(m repository.TranscriptMessageRow) string {
	if m.SenderName != "" {
		return m.SenderName
	}
	switch m.SenderType {
	case "customer", "user":
		return "客户"
	case "staff", "agent":
		return "坐席"
	case "ai", "bot":
		return "AI"
	}
	return m.SenderType
}

// AIPerformanceResult 自动化率漏斗
type AIPerformanceResult struct {
	Window        string           `json:"window"`
	TotalSessions int64            `json:"total_sessions"`
	AIHandled     int64            `json:"ai_handled"`
	HumanHandled  int64            `json:"human_handled"`
	ClosedByAI    int64            `json:"closed_by_ai"`
	AutoRate      float64          `json:"automation_rate"`
	LLMCalls      int64            `json:"llm_calls"`
	LLMCost       float64          `json:"llm_cost"`
	Breakdown     map[string]int64 `json:"llm_by_scenario,omitempty"`
}

// AIPerformance AI 代理绩效（窗口天）
func (s *EmailGapService) AIPerformance(ctx context.Context, days int) (*AIPerformanceResult, error) {
	if days <= 0 || days > 90 {
		days = 7
	}
	repo := s.aiRepo
	if repo == nil {
		return nil, fmt.Errorf("service or repository is nil")
	}
	since := time.Now().AddDate(0, 0, -days)
	res := &AIPerformanceResult{Window: fmt.Sprintf("%dd", days)}
	res.TotalSessions, _ = repo.CountSessionsSince(ctx, since, "")
	res.ClosedByAI, _ = repo.CountSessionsSince(ctx, since, "status = 'closed'")

	res.AIHandled, _ = repo.CountSessionsSince(ctx, since, "(agent_id IS NULL OR agent_id = '')")
	res.HumanHandled = res.TotalSessions - res.AIHandled
	if res.TotalSessions > 0 {
		res.AutoRate = float64(res.AIHandled) * 100 / float64(res.TotalSessions)
	}

	if lrs, err := repo.SumLLMRoutingByScenario(ctx, since); err == nil {
		res.Breakdown = map[string]int64{}
		for _, r := range lrs {
			res.LLMCalls += r.Cnt
			res.LLMCost += r.Cost
			res.Breakdown[r.Scenario] = r.Cnt
		}
	}
	return res, nil
}
