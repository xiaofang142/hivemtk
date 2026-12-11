package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type LeadNotifyService struct {
	routes   leadNotifyRouteStore
	accounts repository.ChannelAccountRepository
	users    leadNotifyUserStore
	outbox   leadNotifyOutboxStore
	sender   leadNotifySender
	// clues 只用于通知送达后推进线索状态；由装配点注入，service 层不自行取 DB 句柄
	// （见 arch_gorm_guard_test.go：service 目录禁止直接持有 gorm 句柄/GetDB）。
	clues clueStatusStore
	// shortLinks 用于把「查看详情」做成系统短链；未注入时通知照发、只是不带链接。
	shortLinks leadNotifyShortLinkStore
}

// clueStatusStore 线索状态推进所需的最小读口。
type clueStatusStore interface {
	GetByID(ctx context.Context, id string) (*model.Clue, error)
	UpdateByID(ctx context.Context, id string, updates map[string]any) error
}

type clueStoreAvailability interface {
	Available() bool
}

type leadNotifyUserStore interface {
	GetByID(ctx context.Context, id uint) (*model.SystemUser, error)
}

type leadNotifyRouteStore interface {
	ListByChannelAccount(ctx context.Context, channelAccountID uint, channel string) ([]model.LeadMiningNotifyRoute, error)
	AppendDeliveryRecords(ctx context.Context, routeID, records string) error
}

type leadNotifySender interface {
	Send(ctx context.Context, item *model.LeadNotifyOutbox) error
}

type leadNotifyOutboxStore interface {
	Enqueue(ctx context.Context, item *model.LeadNotifyOutbox) (bool, error)
	ClaimByIDForDelivery(ctx context.Context, id uint64, now time.Time) (*model.LeadNotifyOutbox, bool, error)
	ClaimDueForUpdate(ctx context.Context, now time.Time, limit int) ([]*model.LeadNotifyOutbox, error)
	MarkDelivered(ctx context.Context, id uint64, token string, at time.Time) error
	ScheduleRetry(ctx context.Context, id uint64, token string, nextAt time.Time, lastError string) error
	MarkExhausted(ctx context.Context, id uint64, token, lastError string) error
	MarkReceiptUnknown(ctx context.Context, id uint64, token, reason string) error
	ReclaimStaleSending(ctx context.Context, olderThan time.Time) (int64, error)
	RetryManually(ctx context.Context, id uint64) error
	Cancel(ctx context.Context, id uint64) error
	RecordDelivery(ctx context.Context, record *model.LeadNotifyDelivery) error
	ListDeliveries(ctx context.Context, query model.LeadNotifyDeliveryQuery) ([]*model.LeadNotifyDelivery, error)
	SummarizeDeliveries(ctx context.Context, query model.LeadNotifyDeliveryQuery) ([]model.LeadNotifyDeliverySummary, error)
	ListOutboxByEvent(ctx context.Context, tenantID uint, eventID string) ([]*model.LeadNotifyOutbox, error)
}

type LeadNotifyReceiptUnknownError struct {
	Reason string
}

func (e *LeadNotifyReceiptUnknownError) Error() string {
	if e == nil || strings.TrimSpace(e.Reason) == "" {
		return "notification receipt unknown"
	}
	return "notification receipt unknown: " + e.Reason
}

var errLeadNotifyAuthorization = errors.New("lead notify recipient authorization denied")

func NewLeadNotifyService() *LeadNotifyService {
	if svc := GlobalLeadNotifyService(); svc != nil {
		return svc
	}
	return NewLeadNotifyServiceWithDeps(
		repository.NewLeadMiningNotifyRouteRepository(),
		repository.NewChannelAccountRepository(),
		repository.NewLeadNotifyUserRepository(nil),
		repository.NewLeadNotifyRepository(nil),
		defaultLeadNotifySender{},
	)
}

func NewLeadNotifyServiceWith(routes leadNotifyRouteStore, accounts repository.ChannelAccountRepository) *LeadNotifyService {
	return NewLeadNotifyServiceWithDeps(
		routes,
		accounts,
		repository.NewLeadNotifyUserRepository(nil),
		repository.NewLeadNotifyRepository(nil),
		defaultLeadNotifySender{},
	)
}

func NewLeadNotifyServiceWithRepositories(
	routes *repository.LeadMiningNotifyRouteRepository,
	accounts repository.ChannelAccountRepository,
	users *repository.LeadNotifyUserRepository,
	outbox *repository.LeadNotifyRepository,
) *LeadNotifyService {
	return NewLeadNotifyServiceWithDeps(routes, accounts, users, outbox, defaultLeadNotifySender{})
}

func NewLeadNotifyServiceWithDeps(
	routes leadNotifyRouteStore,
	accounts repository.ChannelAccountRepository,
	users leadNotifyUserStore,
	outbox leadNotifyOutboxStore,
	sender leadNotifySender,
) *LeadNotifyService {
	svc := &LeadNotifyService{routes: routes, accounts: accounts, users: users, outbox: outbox, sender: sender}
	if clues := repository.NewClueRepositoryDefault(); clues != nil {
		svc.clues = clues
	}
	return svc
}

// SetShortLinkStore 注入短链能力（装配点调用一次）。
// 未注入时线索通知仍然发出，只是正文里没有「查看详情」链接。
func (s *LeadNotifyService) SetShortLinkStore(store leadNotifyShortLinkStore) {
	if s != nil {
		s.shortLinks = store
	}
}

var _ CustomerOwnerNotifier = (*LeadNotifyService)(nil)

func normalizeLeadNotifyChannel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "inapp":
		return model.LeadNotifyChannelInApp
	case "tg":
		return model.LeadNotifyChannelTelegram
	case "lark":
		return model.LeadNotifyChannelFeishu
	case "wecom_cs", "wechat_work", "qywx":
		return model.LeadNotifyChannelWeCom
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func uniqueLeadNotifyStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (s *LeadNotifyService) NotifyOwner(ctx context.Context, in ArchiveClueInput, customerID string) error {
	return s.notifyOwner(ctx, in, customerID, true)
}

func (s *LeadNotifyService) EnqueueOwner(ctx context.Context, in ArchiveClueInput, customerID string) error {
	return s.notifyOwner(ctx, in, customerID, false)
}

func (s *LeadNotifyService) notifyOwner(ctx context.Context, in ArchiveClueInput, customerID string, attempt bool) error {
	if s == nil || s.routes == nil || s.outbox == nil || (attempt && s.sender == nil) {
		return errors.New("通知服务未完整装配")
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if tenant.IsMultiTenant() {
			return repository.ErrLeadTenantRequired
		}
		tid = tenant.DefaultTenantID
	}
	eventID := strings.TrimSpace(in.ClueID)
	if eventID == "" {
		eventID = strings.TrimSpace(customerID)
	}
	if eventID == "" {
		return errors.New("通知事件缺少 clue_id/customer_id")
	}

	channel := strings.TrimSpace(in.SourceChannel)
	accountID := resolveLeadNotifyAccountID(ctx, channel, in.SourceAccountID)
	routes, err := s.routes.ListByChannelAccount(ctx, accountID, channel)
	if err != nil {
		return fmt.Errorf("查询通知路由失败: %w", err)
	}
	selected := selectLeadNotifyRoutes(routes, accountID, channel)
	if len(selected) == 0 {
		if fb := s.fallbackAccountRoute(ctx, tid, accountID, channel); fb != nil {
			selected = []model.LeadMiningNotifyRoute{*fb}
		}
	}
	if len(selected) == 0 {
		auditErr := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, "", "", model.LeadNotifyChannelInApp, "", model.LeadNotifyStatusNoRoute, "无可用通知路由（账号/渠道/租户三级均未配置）")
		logger.Ctx(ctx).Warn().Str("customer_id", customerID).Msg("[lead-notify] 无可用通知路由（账号/渠道/租户三级均未配置）")
		if auditErr != nil {
			return fmt.Errorf("无可用通知路由；审计写入失败: %w", auditErr)
		}
		return errors.New("无可用通知路由（账号/渠道/租户三级均未配置）")
	}

	succeeded := 0
	var lastErr error
	for ri := range selected {
		route := &selected[ri]
		recipients := uniqueLeadNotifyStrings([]string(route.NotifyUserIDs))
		if len(recipients) == 0 && accountID > 0 && s.accounts != nil {
			if acc, aerr := s.accounts.GetByID(ctx, tid, accountID); aerr == nil && acc != nil && acc.TenantID == tid && acc.Status == 1 {
				recipients = uniqueLeadNotifyStrings([]string(acc.OwnerUserIDs))
			}
		}
		types := uniqueLeadNotifyStrings([]string(route.NotifyTypes))
		if len(types) == 0 {
			types = []string{model.LeadNotifyChannelInApp}
		}

		// 正文全部用运营看得懂的实际值：渠道名、账号名、客户名、命中词、摘要、短链。
		// 不再出现 UUID / 渠道代码 / 内部路径（用户明确要求「不要编码常量」）。
		var clueRow *model.Clue
		if s.clues != nil {
			if row, cerr := s.clues.GetByID(ctx, in.ClueID); cerr == nil {
				clueRow = row
			}
		}
		names := s.resolveLeadNotifyNames(ctx, tid, in, clueRow)
		status := strings.TrimSpace(in.Status)
		if status == "" && clueRow != nil {
			status = clueRow.Status
		}
		names.Status = clueStatusDisplayName(status)
		names.DetailURL = s.buildLeadNotifyShortLink(ctx, in.ClueID)
		title, externalContent := buildLeadNotifyCard(names)
		// PII 掩码（手机号/邮箱/微信号）保留：这是隐私保护，与「不要编码常量」是两件事。
		externalContent, maskPolicy := maskLeadNotifySummary(externalContent, in.SourceChannel)
		for _, rawType := range types {
			notifyType := normalizeLeadNotifyChannel(rawType)
			switch notifyType {
			case model.LeadNotifyChannelInApp:
				if len(recipients) == 0 {
					if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, notifyType, "", model.LeadNotifyStatusNoRecipient, "no_recipient"); err != nil {
						return err
					}
					lastErr = errors.New("无通知收件人")
					continue
				}
				for _, recipient := range recipients {
					userID, convErr := strconv.ParseUint(recipient, 10, 64)
					if convErr != nil || userID == 0 {
						if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, notifyType, recipient, "failed", "notify_user_id 非法"); err != nil {
							return err
						}
						lastErr = errors.New("notify_user_id 非法")
						continue
					}
					item := &model.LeadNotifyOutbox{
						TenantID: tid, ClueID: in.ClueID, EventID: eventID, CustomerID: customerID,
						Channel: notifyType, Recipient: recipient, RouteID: route.RouteID, RouteScope: route.Scope,
						AccountID: accountID, Title: title, Content: externalContent, Link: names.DetailURL,
						IdempotencyKey: leadNotifyIdempotencyKey(tid, in.ClueID, eventID, recipient, notifyType),
					}
					ok, err := s.enqueueNotification(ctx, item, attempt)
					if ok {
						succeeded++
					}
					if err != nil {
						lastErr = err
					}
				}
			case model.LeadNotifyChannelTelegram, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom:
				// 两个不同的账号各司其职，不能混用：
				//   channel_account_id = 这条路由「归属」哪个账号（选路时按它匹配来源）；
				//   target 前缀 = 用哪个账号的凭据把消息发出去（飞书应用 / 企微自建应用）。
				// 账号级路由里两者必然不同（来源是抖音 12，发送是飞书 22），
				// 早先直接拿 channel_account_id 当发送账号，会把飞书消息挂到抖音账号上。
				sendAccountID := route.ChannelAccountID
				if v, perr := parseLeadNotifyTargetAccountID(strings.TrimSpace(route.Target) + ":"); perr == nil && v > 0 {
					sendAccountID = v
				}
				if sendAccountID == 0 {
					sendAccountID = accountID
				}
				if sendAccountID == 0 {
					if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, notifyType, "", "no_target", "路由与线索都没有可用的发送账号"); err != nil {
						return err
					}
					lastErr = errors.New("通知没有可用的发送渠道账号")
					continue
				}
				identities := s.leadNotifyOwnerIdentities(ctx, recipients, notifyType)
				if len(identities) == 0 {
					if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, notifyType, "", model.LeadNotifyStatusNoRecipient, "账号负责人未配置该通道的通知身份"); err != nil {
						return err
					}
					lastErr = errors.New("账号负责人未配置该通道的通知身份")
					continue
				}
				for _, identity := range identities {
					recipient := strconv.FormatUint(uint64(sendAccountID), 10) + ":" + identity
					item := &model.LeadNotifyOutbox{
						TenantID: tid, ClueID: in.ClueID, EventID: eventID, CustomerID: customerID,
						Channel: notifyType, Recipient: recipient, RouteID: route.RouteID, RouteScope: route.Scope,
						AccountID: sendAccountID, Title: title, Content: externalContent, Link: names.DetailURL, MaskPolicy: maskPolicy,
						IdempotencyKey: leadNotifyIdempotencyKey(tid, in.ClueID, eventID, recipient, notifyType),
					}
					ok, err := s.enqueueNotification(ctx, item, attempt)
					if ok {
						succeeded++
					}
					if err != nil {
						lastErr = err
					}
				}
			default:
				if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, notifyType, "", "failed", "不支持的通知类型"); err != nil {
					return err
				}
				lastErr = fmt.Errorf("不支持的通知类型: %s", notifyType)
			}
		}
	}
	if !attempt && lastErr != nil {
		return lastErr
	}
	if succeeded == 0 {
		if lastErr != nil {
			return lastErr
		}
		return errors.New("全部通知通道送达失败")
	}
	return nil
}

func (s *LeadNotifyService) enqueueNotification(ctx context.Context, item *model.LeadNotifyOutbox, attempt bool) (bool, error) {
	if attempt {
		return s.enqueueAndAttempt(ctx, item)
	}
	_, err := s.outbox.Enqueue(ctx, item)
	return err == nil, err
}

func (s *LeadNotifyService) EnqueueExternalForClue(ctx context.Context, clue *model.Clue) error {
	if s == nil || clue == nil || s.routes == nil || s.outbox == nil || s.sender == nil {
		return errors.New("通知服务未完整装配")
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if tenant.IsMultiTenant() {
			return repository.ErrLeadTenantRequired
		}
		tid = tenant.DefaultTenantID
	}
	accountID := resolveLeadNotifyAccountID(ctx, clue.SourceChannel, clue.SourceAccountID)
	routes, err := s.routes.ListByChannelAccount(ctx, accountID, clue.SourceChannel)
	if err != nil {
		return err
	}
	selected := selectLeadNotifyRoutes(routes, accountID, clue.SourceChannel)
	if len(selected) == 0 {
		return s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, "", "", "external", "", model.LeadNotifyStatusNoRoute, "无可用外部通知路由")
	}
	// 补发路径同样用短链：详情点得开才叫详情。
	detailURL := s.buildLeadNotifyShortLink(ctx, clue.ID)
	content, maskPolicy := maskLeadNotifySummary(buildLeadMiningExternalMessage(clue, detailURL), clue.SourceChannel)
	ownerIDs := s.ownerIDsForAccount(ctx, tid, accountID)
	seen := map[string]struct{}{}
	var lastErr error
	for ri := range selected {
		route := &selected[ri]
		channels := []string{route.NotifyChannel}
		channels = append(channels, []string(route.NotifyTypes)...)
		for _, raw := range channels {
			channel := normalizeLeadNotifyChannel(raw)
			if channel == model.LeadNotifyChannelInApp {
				continue
			}
			if _, ok := seen[channel]; ok {
				continue
			}
			seen[channel] = struct{}{}
			if normalizeLeadNotifyChannel(route.Scope) == "account" && len(ownerIDs) == 0 {
				lastErr = errors.New("账号未设置负责人，无法投递线索通知")
				continue
			}
			// 发送凭据用的渠道账号：路由 target 的前半段，缺省取线索来源账号。
			sendAccountID, _ := parseLeadNotifyTargetAccountID(strings.TrimSpace(route.Target))
			if sendAccountID == 0 {
				sendAccountID = accountID
			}
			if sendAccountID == 0 {
				if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, route.RouteID, route.Scope, channel, "", "no_target", "路由未指定发送用的渠道账号"); err != nil {
					return err
				}
				lastErr = errors.New("通知路由未指定发送用的渠道账号")
				continue
			}
			identities := s.leadNotifyOwnerIdentities(ctx, ownerIDs, channel)
			if len(identities) == 0 {
				if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, route.RouteID, route.Scope, channel, "", model.LeadNotifyStatusNoRecipient, "账号负责人未配置该通道的通知身份"); err != nil {
					return err
				}
				lastErr = errors.New("账号负责人未配置该通道的通知身份")
				continue
			}
			for _, identity := range identities {
				recipient := strconv.FormatUint(uint64(sendAccountID), 10) + ":" + identity
				item := &model.LeadNotifyOutbox{
					TenantID: tid, ClueID: clue.ID, EventID: clue.ID, CustomerID: clue.CustomerID,
					Channel: channel, Recipient: recipient, RouteID: route.RouteID, RouteScope: route.Scope,
					AccountID: sendAccountID, Title: buildLeadNotifyTitle(clue), Content: content, Link: detailURL, MaskPolicy: maskPolicy,
					IdempotencyKey: leadNotifyIdempotencyKey(tid, clue.ID, clue.ID, recipient, channel),
				}
				if _, err := s.enqueueAndAttempt(ctx, item); err != nil {
					lastErr = err
				}
			}
		}
	}
	return lastErr
}

// ownerIDsForAccount 读取渠道账号负责人；负责人是线索通知的唯一收件人。
func (s *LeadNotifyService) ownerIDsForAccount(ctx context.Context, tid, accountID uint) []string {
	if accountID == 0 || s.accounts == nil {
		return nil
	}
	acc, err := s.accounts.GetByID(ctx, tid, accountID)
	if err != nil || acc == nil || acc.TenantID != tid {
		return nil
	}
	return uniqueLeadNotifyStrings([]string(acc.OwnerUserIDs))
}

func (s *LeadNotifyService) enqueueAndAttempt(ctx context.Context, item *model.LeadNotifyOutbox) (bool, error) {
	created, err := s.outbox.Enqueue(ctx, item)
	if err != nil {
		return false, err
	}
	if !created {
		switch item.Status {
		case model.LeadNotifyStatusDelivered:
			return true, nil
		case model.LeadNotifyStatusPending:
		default:
			return false, fmt.Errorf("通知意图已存在，状态=%s", item.Status)
		}
	}
	claimed, ok, err := s.outbox.ClaimByIDForDelivery(ctx, item.ID, time.Now().UTC())
	if err != nil {
		return false, err
	}
	if !ok {
		return item.Status == model.LeadNotifyStatusDelivered, nil
	}
	status, err := s.processClaimed(ctx, claimed)
	return status == model.LeadNotifyStatusDelivered, err
}

func (s *LeadNotifyService) processClaimed(ctx context.Context, item *model.LeadNotifyOutbox) (string, error) {
	if item == nil || item.ClaimToken == "" {
		return "", errors.New("通知意图缺少 claim token")
	}
	itemCtx := tenant.OnlyTenant(ctx, item.TenantID)
	if err := s.authorizeItem(itemCtx, item); err != nil {
		status := "authorization_denied"
		if recordErr := s.recordAttempt(itemCtx, item, status, false, err); recordErr != nil {
			return status, fmt.Errorf("授权拒绝记账失败: %w", recordErr)
		}
		if stateErr := s.outbox.MarkExhausted(itemCtx, item.ID, item.ClaimToken, err.Error()); stateErr != nil {
			return status, fmt.Errorf("授权拒绝状态写入失败: %w", stateErr)
		}
		return status, err
	}

	sendErr := s.sender.Send(itemCtx, item)
	if sendErr == nil {
		if err := s.recordAttempt(itemCtx, item, model.LeadNotifyStatusDelivered, true, nil); err != nil {
			_ = s.outbox.MarkReceiptUnknown(itemCtx, item.ID, item.ClaimToken, "delivery history write failed: "+err.Error())
			return model.LeadNotifyStatusReceiptUnknown, err
		}
		if err := s.outbox.MarkDelivered(itemCtx, item.ID, item.ClaimToken, time.Now().UTC()); err != nil {
			_ = s.outbox.MarkReceiptUnknown(itemCtx, item.ID, item.ClaimToken, "delivered state write failed: "+err.Error())
			return model.LeadNotifyStatusReceiptUnknown, err
		}
		// 通知真实送达后才推进线索状态。失败只记日志：通知已经发出去了，
		// 因为状态位没写上就回滚投递结果会造成"收到通知但 outbox 显示未送达"。
		s.markClueNotified(itemCtx, item.ClueID)
		return model.LeadNotifyStatusDelivered, nil
	}

	var unknown *LeadNotifyReceiptUnknownError
	if errors.As(sendErr, &unknown) {
		status := model.LeadNotifyStatusReceiptUnknown
		if err := s.recordAttempt(itemCtx, item, status, false, sendErr); err != nil {
			return status, err
		}
		if err := s.outbox.MarkReceiptUnknown(itemCtx, item.ID, item.ClaimToken, sendErr.Error()); err != nil {
			return status, err
		}
		return status, sendErr
	}

	status := model.LeadNotifyStatusRetry
	if item.Attempts >= item.MaxAttempts {
		status = model.LeadNotifyStatusExhausted
	}
	if err := s.recordAttempt(itemCtx, item, status, false, sendErr); err != nil {
		return status, err
	}
	next := time.Now().UTC().Add(leadNotifyBackoff(item.Attempts))
	if err := s.outbox.ScheduleRetry(itemCtx, item.ID, item.ClaimToken, next, sendErr.Error()); err != nil {
		return status, err
	}
	return status, sendErr
}

// markClueNotified 把已送达通知的线索推进到 notified。
//
// 只会从 candidate/new 往前推，且严格只升不降：人工已经把线索推进到
// following/qualified/converted 或打了 ignored/invalid 终态时，这里绝不覆盖。
// 以数据库当前值为准（不是内存快照），避免与并发的状态推进互相覆盖。
func (s *LeadNotifyService) markClueNotified(ctx context.Context, clueID string) {
	clueID = strings.TrimSpace(clueID)
	if clueID == "" || s.clues == nil {
		return
	}
	if probe, ok := s.clues.(clueStoreAvailability); ok && !probe.Available() {
		return
	}
	clue, err := s.clues.GetByID(ctx, clueID)
	if err != nil || clue == nil {
		logger.Ctx(ctx).Warn().Err(err).Str("clue_id", clueID).Msg("[lead-notify] 读取线索失败，跳过状态推进")
		return
	}
	if leadStatusRank(clue.Status) >= leadStatusRank("notified") {
		return
	}
	if err := s.clues.UpdateByID(ctx, clueID, map[string]any{"status": "notified"}); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("clue_id", clueID).Msg("[lead-notify] 线索状态推进到 notified 失败（通知已送达）")
	}
}

func (s *LeadNotifyService) authorizeItem(ctx context.Context, item *model.LeadNotifyOutbox) error {
	if item.TenantID == 0 {
		return fmt.Errorf("%w: invalid tenant", errLeadNotifyAuthorization)
	}
	switch normalizeLeadNotifyChannel(item.Channel) {
	case model.LeadNotifyChannelInApp:
		if s.users == nil {
			return fmt.Errorf("%w: user store unavailable", errLeadNotifyAuthorization)
		}
		uid, err := strconv.ParseUint(strings.TrimSpace(item.Recipient), 10, 64)
		if err != nil || uid == 0 {
			return fmt.Errorf("%w: invalid owner", errLeadNotifyAuthorization)
		}
		user, err := s.users.GetByID(ctx, uint(uid))
		if err != nil || user == nil {
			return fmt.Errorf("%w: recipient not found", errLeadNotifyAuthorization)
		}
		if user.TenantID != item.TenantID || user.Status != 1 || !user.Enabled || !model.IsValidSystemUserRole(user.Role) {
			return fmt.Errorf("%w: recipient disabled/status/role", errLeadNotifyAuthorization)
		}
		if item.RouteScope == "account" && item.AccountID > 0 {
			acc, err := s.accountByID(ctx, item.TenantID, item.AccountID)
			if err != nil || acc == nil {
				return fmt.Errorf("%w: channel account unavailable", errLeadNotifyAuthorization)
			}
			if user.Role != model.SystemUserRoleAdmin && !leadNotifyContains(acc.OwnerUserIDs, item.Recipient) {
				return fmt.Errorf("%w: account ownership revoked", errLeadNotifyAuthorization)
			}
		}
		return nil
	case model.LeadNotifyChannelTelegram, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom:
		// recipient 前缀是「发送凭据行」的主键，不是 channel_accounts 的 id：
		// 飞书指 feishu_accounts、企微指 wecom_accounts、TG 指 telegram_accounts。
		// 这三张表的 id 体系与渠道账号表互不相通，早先在这里按渠道账号校验，
		// 配好的飞书通知恒报「channel account disabled/cross-tenant」而永不投递。
		targetAccountID, err := parseLeadNotifyTargetAccountID(item.Recipient)
		if err != nil || targetAccountID == 0 || (item.AccountID != 0 && item.AccountID != targetAccountID) {
			return fmt.Errorf("%w: invalid external target", errLeadNotifyAuthorization)
		}
		if err := s.checkExternalCredential(ctx, item.TenantID, normalizeLeadNotifyChannel(item.Channel), targetAccountID); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported channel", errLeadNotifyAuthorization)
	}
}

// checkExternalCredential 校验「发送凭据行」真实存在且属于本租户。
//
// 三个外部通道的凭据各在独立表里，id 与 channel_accounts 无关：
// 飞书 feishu_accounts / 企微 wecom_accounts / TG telegram_accounts。
// 校验对象必须是凭据行，否则改对了 target 也会被旧校验判成跨租户而永不投递。
func (s *LeadNotifyService) checkExternalCredential(ctx context.Context, tid uint, channel string, credentialID uint) error {
	if tid == 0 || credentialID == 0 {
		return fmt.Errorf("%w: invalid external credential", errLeadNotifyAuthorization)
	}
	var tenantID uint
	var status int
	var err error
	switch channel {
	case model.LeadNotifyChannelFeishu:
		var acc *model.FeishuAccount
		acc, err = repository.NewFeishuAccountRepository().GetByID(ctx, credentialID)
		if err == nil && acc != nil {
			tenantID, status = acc.TenantID, acc.Status
		}
	case model.LeadNotifyChannelWeCom:
		var acc *model.WeComAccount
		acc, err = repository.NewWeComAccountRepository().GetByID(ctx, credentialID)
		if err == nil && acc != nil {
			tenantID, status = acc.TenantID, acc.Status
		}
	case model.LeadNotifyChannelTelegram:
		var acc *model.TelegramAccount
		acc, err = repository.NewTelegramAccountRepository().GetByID(ctx, credentialID)
		if err == nil && acc != nil {
			tenantID, status = acc.TenantID, acc.Status
		}
	default:
		return fmt.Errorf("%w: unsupported external channel", errLeadNotifyAuthorization)
	}
	if err != nil || tenantID != tid || status != 1 {
		return fmt.Errorf("%w: external credential disabled/cross-tenant", errLeadNotifyAuthorization)
	}
	return nil
}

func (s *LeadNotifyService) accountByID(ctx context.Context, tid, id uint) (*model.ChannelAccount, error) {
	if s.accounts == nil || tid == 0 || id == 0 {
		return nil, repository.ErrChannelStoreUnavailable
	}
	acc, err := s.accounts.GetByID(ctx, tid, id)
	if err != nil {
		return nil, err
	}
	if acc == nil || acc.TenantID != tid {
		return nil, gormErrLeadNotifyAccountNotFound()
	}
	return acc, nil
}

func gormErrLeadNotifyAccountNotFound() error {
	return errors.New("lead notify channel account not found")
}

func leadNotifyContains(values model.JSONStrings, want string) bool {
	want = strings.TrimSpace(want)
	for _, value := range values {
		if strings.TrimSpace(string(value)) == want {
			return true
		}
	}
	return false
}

func (s *LeadNotifyService) recordAudit(ctx context.Context, tid uint, eventID, clueID, customerID, routeID, scope, channel, recipient, status, reason string) error {
	key := "audit:" + leadNotifyIdempotencyKey(tid, clueID, eventID, recipient, channel+":"+status)
	return s.outbox.RecordDelivery(ctx, &model.LeadNotifyDelivery{
		TenantID: tid, DeliveryKey: key, ClueID: clueID, EventID: eventID, CustomerID: customerID,
		Recipient: leadNotifyHistoryRecipient(channel, recipient), Channel: channel, RouteID: routeID, RouteScope: scope,
		Success: false, Status: status, Error: reason,
	})
}

func (s *LeadNotifyService) recordAttempt(ctx context.Context, item *model.LeadNotifyOutbox, status string, success bool, sendErr error) error {
	reason := ""
	if sendErr != nil {
		reason = sendErr.Error()
	}
	key := fmt.Sprintf("attempt:%d:%d", item.ID, item.Attempts)
	return s.outbox.RecordDelivery(ctx, &model.LeadNotifyDelivery{
		TenantID: item.TenantID, DeliveryKey: key, OutboxID: item.ID, ClueID: item.ClueID, EventID: item.EventID,
		CustomerID: item.CustomerID, Recipient: leadNotifyHistoryRecipient(item.Channel, item.Recipient), Channel: item.Channel,
		RouteID: item.RouteID, RouteScope: item.RouteScope, Success: success, Status: status, Error: reason,
		MaskPolicy: item.MaskPolicy, Attempt: item.Attempts,
	})
}

func leadNotifyHistoryRecipient(channel, recipient string) string {
	if normalizeLeadNotifyChannel(channel) == model.LeadNotifyChannelInApp {
		return strings.TrimSpace(recipient)
	}
	return maskLeadMiningTarget(recipient)
}

func parseLeadNotifyTargetAccountID(target string) (uint, error) {
	parts := strings.SplitN(strings.TrimSpace(target), ":", 3)
	if len(parts) < 2 {
		return 0, errors.New("target format invalid")
	}
	id, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || id == 0 {
		return 0, errors.New("target account id invalid")
	}
	return uint(id), nil
}

func (s *LeadNotifyService) fallbackAccountRoute(ctx context.Context, tid, accountID uint, channel string) *model.LeadMiningNotifyRoute {
	if accountID == 0 || s.accounts == nil {
		return nil
	}
	acc, err := s.accounts.GetByID(ctx, tid, accountID)
	if err != nil || acc == nil || acc.TenantID != tid || acc.Status != 1 || len(acc.OwnerUserIDs) == 0 {
		return nil
	}
	return &model.LeadMiningNotifyRoute{
		TenantID: tid, RouteID: "account-owner-fallback", Channel: channel,
		ChannelAccountID: accountID, Scope: "account",
		NotifyUserIDs: acc.OwnerUserIDs, NotifyTypes: model.JSONStrings{"in_app"}, Enabled: true,
	}
}

// leadNotifyOwnerIdentities 把「账号负责人」折算成该通道上的投递身份。
//
// 收件人只认渠道账号负责人（system_users 里的员工）；员工本人每个通道的身份
// 存在 system_users.wecom_user_id / feishu_open_id / telegram_chat_id，只维护一次，
// 不再在每条路由里重填。返回空表示负责人没配该通道身份，调用方按缺口记录。
func (s *LeadNotifyService) leadNotifyOwnerIdentities(ctx context.Context, ownerIDs []string, channel string) []string {
	if s.users == nil || len(ownerIDs) == 0 {
		return nil
	}
	out := make([]string, 0, len(ownerIDs))
	seen := make(map[string]struct{}, len(ownerIDs))
	for _, raw := range ownerIDs {
		uid, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
		if err != nil || uid == 0 {
			continue
		}
		user, uerr := s.users.GetByID(ctx, uint(uid))
		if uerr != nil || user == nil || user.Status != 1 || !user.Enabled {
			continue
		}
		var identity string
		switch normalizeLeadNotifyChannel(channel) {
		case model.LeadNotifyChannelWeCom:
			identity = strings.TrimSpace(user.WeComUserID)
		case model.LeadNotifyChannelFeishu:
			identity = strings.TrimSpace(user.FeishuOpenID)
		case model.LeadNotifyChannelTelegram:
			identity = strings.TrimSpace(user.TelegramChatID)
		default:
			identity = strconv.FormatUint(uint64(user.ID), 10)
		}
		if identity == "" {
			continue
		}
		if _, ok := seen[identity]; ok {
			continue
		}
		seen[identity] = struct{}{}
		out = append(out, identity)
	}
	return out
}

func resolveLeadNotifyAccountID(ctx context.Context, channel, external string) uint {
	if scope, ok := ctx.Value(leadHistoryScopeKey{}).(*leadHistoryScope); ok && scope != nil {
		tid, present := tenant.FromContext(ctx)
		if present && tid == scope.tenantID && scope.accountID > 0 && scope.Platform == channel && scope.sourceRef == external {
			return scope.accountID
		}
	}
	if strings.TrimSpace(external) == "" {
		return 0
	}
	if resolved, err := NewChannelResolver().ResolveByAccountRef(ctx, channel, external); err == nil && resolved != nil {
		return resolved.AccountID
	}
	return 0
}

// selectLeadNotifyRoutes 选出本次线索通知应命中的全部路由。
//
// 语义：账号级、渠道级是「精确指定」；租户级是「默认兜底」。
// 三个层级内部都按投递通道去重（同一通道只投一次），但**不同通道同时生效**：
// 一个账号既要发企微又要发飞书，是运营的正常诉求（任务验收要求四个渠道账号
// 都同时开企微 + 飞书），所以这里返回的是「该账号 + 该渠道 + 租户兜底」里
// 每个通道各自最优的那几条，而不是只挑一条。
//
// 历史缺陷：accountHit 命中就 return 单条，导致账号一旦配了账号级路由，
// 同账号上的其他通道配置永远没有机会被投递。
func selectLeadNotifyRoutes(routes []model.LeadMiningNotifyRoute, accountID uint, channel string) []model.LeadMiningNotifyRoute {
	channel = strings.ToLower(strings.TrimSpace(channel))
	var accountHits, channelHits, tenantHits []model.LeadMiningNotifyRoute
	for i := range routes {
		r := &routes[i]
		if !r.Enabled {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(r.Scope)) {
		case "account":
			if accountID > 0 && r.ChannelAccountID == accountID {
				accountHits = append(accountHits, *r)
			}
		case "channel":
			if channel != "" && strings.EqualFold(strings.TrimSpace(r.Channel), channel) {
				channelHits = append(channelHits, *r)
			}
		case "tenant":
			tenantHits = append(tenantHits, *r)
		}
	}
	// 精确层级优先：账号级有配置就只用账号级；没有才退到渠道级；都没有才用租户兜底。
	// 每层内部按通道去重，保证「企微 + 飞书」两条都能投，而不是只剩一条。
	if picked := dedupeLeadNotifyRoutesByChannel(accountHits); len(picked) > 0 {
		return picked
	}
	if picked := dedupeLeadNotifyRoutesByChannel(channelHits); len(picked) > 0 {
		return picked
	}
	if len(tenantHits) == 0 {
		legacy := selectLeadMiningNotifyRoutes(routes, channel, strconv.FormatUint(uint64(accountID), 10))
		if len(legacy) > 0 {
			return legacy
		}
	}
	return dedupeLeadNotifyRoutesByChannel(tenantHits)
}

// dedupeLeadNotifyRoutesByChannel 同一投递通道只保留 priority 最小（其次 id 最小）
// 的一条，避免同通道重复推送，也让用户可以叠加多条而不产生重复消息。
func dedupeLeadNotifyRoutesByChannel(in []model.LeadMiningNotifyRoute) []model.LeadMiningNotifyRoute {
	best := make(map[string]model.LeadMiningNotifyRoute, len(in))
	order := make([]string, 0, len(in))
	for _, r := range in {
		key := normalizeLeadNotifyChannel(r.NotifyChannel)
		if cur, ok := best[key]; ok {
			if r.Priority > cur.Priority || (r.Priority == cur.Priority && r.ID > cur.ID) {
				continue
			}
			best[key] = r
			continue
		}
		best[key] = r
		order = append(order, key)
	}
	out := make([]model.LeadMiningNotifyRoute, 0, len(order))
	for _, key := range order {
		out = append(out, best[key])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type defaultLeadNotifySender struct{}

var (
	leadNotifyGlobalMu  sync.RWMutex
	leadNotifyGlobalSvc *LeadNotifyService
)

func SetGlobalLeadNotifyService(svc *LeadNotifyService) {
	leadNotifyGlobalMu.Lock()
	leadNotifyGlobalSvc = svc
	leadNotifyGlobalMu.Unlock()
}

func GlobalLeadNotifyService() *LeadNotifyService {
	leadNotifyGlobalMu.RLock()
	defer leadNotifyGlobalMu.RUnlock()
	return leadNotifyGlobalSvc
}

func (defaultLeadNotifySender) Send(ctx context.Context, item *model.LeadNotifyOutbox) error {
	if item == nil {
		return errors.New("nil notification intent")
	}
	switch normalizeLeadNotifyChannel(item.Channel) {
	case model.LeadNotifyChannelInApp:
		uid, err := strconv.ParseUint(strings.TrimSpace(item.Recipient), 10, 64)
		if err != nil || uid == 0 {
			return errors.New("站内通知收件人非法")
		}
		metadata, err := json.Marshal(struct {
			SchemaVersion string `json:"schema_version"`
			OutboxID      uint64 `json:"outbox_id"`
			ClueID        string `json:"clue_id"`
			EventID       string `json:"event_id"`
		}{
			SchemaVersion: "hivemtk.lead_notify.v1",
			OutboxID:      item.ID,
			ClueID:        item.ClueID,
			EventID:       item.EventID,
		})
		if err != nil {
			return fmt.Errorf("站内通知关联信息编码失败: %w", err)
		}
		if !NotifyBusiness(ctx, &model.Notification{
			UserID: uint(uid), Type: model.NotificationTypeLeadDiscovered,
			Title: item.Title, Content: item.Content, Link: item.Link,
			Source: model.NotificationSourceLocal, Level: model.NotificationLevelInfo,
			Metadata: string(metadata),
		}) {
			return errors.New("站内通知写入失败")
		}
		return nil
	case model.LeadNotifyChannelTelegram:
		parts := strings.SplitN(strings.TrimSpace(item.Recipient), ":", 2)
		if len(parts) != 2 {
			return errors.New("telegram target 格式非法")
		}
		accountID, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil || accountID == 0 {
			return errors.New("telegram accountID 非法")
		}
		chatID, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil || chatID == 0 {
			return errors.New("telegram chatID 非法")
		}
		return NewTelegramIntegrationService(repository.NewTelegramAccountRepository()).SendMessage(ctx, uint(accountID), chatID, item.Content)
	case model.LeadNotifyChannelFeishu:
		parts := strings.SplitN(strings.TrimSpace(item.Recipient), ":", 3)
		if len(parts) < 2 {
			return errors.New("feishu target 格式非法")
		}
		accountID, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil || accountID == 0 {
			return errors.New("feishu accountID 非法")
		}
		receiveID := strings.TrimSpace(parts[1])
		receiveIDType := "open_id"
		if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
			receiveIDType = strings.TrimSpace(parts[2])
		} else if strings.HasPrefix(receiveID, "oc_") {
			receiveIDType = "chat_id"
		}
		return NewFeishuIntegrationService(repository.NewFeishuAccountRepository(), repository.NewFeishuMessageRepository()).SendMessage(ctx, uint(accountID), receiveID, item.Content, receiveIDType, "")
	case model.LeadNotifyChannelWeCom:
		// 线索通知的收件人是企业员工，必须走「应用消息→内部成员」(message/send)，
		// 不能走「外部联系人」(externalcontact/message/send)：后者要求企业已认证并
		// 开通客户联系权限，未认证企业恒返 48002 api forbidden；线上 wecom 账号
		// friend_count=0 时也没有可用于投递的 external_userid。
		// target 约定 `accountID:userid`（企微通讯录成员 userid）。
		raw := strings.TrimSpace(item.Recipient)
		parts := strings.SplitN(raw, ":", 2)
		accountID, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil || accountID == 0 {
			return errors.New("wecom accountID 非法")
		}
		if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
			// 应用消息必须指定收件人，避免误群发全公司；owner_user_ids 是平台
			// 用户 ID，与企微 userid 不同源，不能直接当 touser 用。
			return errors.New("wecom 通知缺少内部成员 userid（target 应为 accountID:userid）")
		}
		toUser := strings.TrimSpace(parts[1])
		acc, aerr := repository.NewWeComAccountRepository().GetByID(ctx, uint(accountID))
		if aerr != nil || acc == nil {
			return fmt.Errorf("wecom 账号 %d 不存在: %w", accountID, aerr)
		}
		_, err = NewWeComService().SendAppMessage(ctx, acc, &WeComSendMessageRequest{
			ToUser:  toUser,
			MsgType: "text",
			Content: item.Content,
		})
		return err

	default:
		return fmt.Errorf("不支持的通知通道: %s", item.Channel)
	}
}
