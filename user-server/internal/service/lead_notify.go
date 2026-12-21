package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

var errLeadNotifyNoRoute = errors.New("无可用通知路由（账号/渠道/租户三级均未配置）")

type LeadNotifyService struct {
	routes         leadNotifyRouteStore
	accounts       repository.ChannelAccountRepository
	users          leadNotifyUserStore
	outbox         leadNotifyOutboxStore
	sender         leadNotifySender
	clues          clueStatusStore
	shortLinks     leadNotifyShortLinkStore
	employeeNotify employeeNotifyStore
	noticeEvents   repository.LeadNoticeEventRepository
}

type employeeNotifyStore interface {
	ListPreferences(ctx context.Context) ([]model.EmployeeNotifyPreference, error)
	GetPreference(ctx context.Context, userID uint) (*model.EmployeeNotifyPreference, error)
	GetTenantSender(ctx context.Context, channel string) (*model.TenantNotifySender, error)
}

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
	GetByRouteID(ctx context.Context, routeID string) (*model.LeadMiningNotifyRoute, error)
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
	svc := NewLeadNotifyServiceWithDeps(
		repository.NewLeadMiningNotifyRouteRepository(),
		repository.NewChannelAccountRepository(),
		repository.NewLeadNotifyUserRepository(nil),
		repository.NewLeadNotifyRepository(nil),
		defaultLeadNotifySender{},
	)
	svc.SetEmployeeNotifyStore(repository.NewEmployeeNotifyRepository())
	svc.SetNoticeEventRepository(repository.NewLeadNoticeEventRepository())
	return svc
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

func (s *LeadNotifyService) SetShortLinkStore(store leadNotifyShortLinkStore) {
	if s != nil {
		s.shortLinks = store
	}
}

func (s *LeadNotifyService) SetEmployeeNotifyStore(store employeeNotifyStore) {
	if s != nil {
		s.employeeNotify = store
	}
}

func (s *LeadNotifyService) SetNoticeEventRepository(store repository.LeadNoticeEventRepository) {
	if s != nil {
		s.noticeEvents = store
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
	case "wecom_cs", "wechat_work", "work_weixin", "qywx":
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

func leadNotifyTypesForRoute(route *model.LeadMiningNotifyRoute) []string {
	types := make([]string, 0, len(route.NotifyTypes))
	for _, raw := range route.NotifyTypes {
		if strings.TrimSpace(raw) != "" {
			types = append(types, normalizeLeadNotifyChannel(raw))
		}
	}
	if len(types) == 0 {
		return []string{normalizeLeadNotifyChannel(route.NotifyChannel)}
	}
	return uniqueLeadNotifyStrings(types)
}

func (s *LeadNotifyService) NotifyOwner(ctx context.Context, in ArchiveClueInput, customerID string) error {
	return s.notifyOwner(ctx, in, customerID, true)
}

func (s *LeadNotifyService) EnqueueOwner(ctx context.Context, in ArchiveClueInput, customerID string) error {
	return s.notifyOwner(ctx, in, customerID, false)
}

func (s *LeadNotifyService) notifyOwner(ctx context.Context, in ArchiveClueInput, customerID string, attempt bool) error {
	if s == nil || s.outbox == nil || (attempt && s.sender == nil) {
		return errors.New("通知服务未完整装配")
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return repository.ErrLeadTenantRequired
	}
	eventID := strings.TrimSpace(in.ClueID)
	if eventID == "" {
		eventID = strings.TrimSpace(customerID)
	}
	if eventID == "" {
		return errors.New("通知事件缺少 clue_id/customer_id")
	}

	channel := repository.LeadNotifySourceChannelCode(in.SourceChannel)
	accountID := resolveLeadNotifyAccountID(ctx, channel, in.SourceAccountID)
	if s.routes == nil {
		return errors.New("通知服务未完整装配")
	}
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
		return errLeadNotifyNoRoute
	}

	succeeded := 0
	var lastErr error
	var enqueueErr error
	var staged []*model.LeadNotifyOutbox
	for ri := range selected {
		route := &selected[ri]
		recipients := uniqueLeadNotifyStrings(s.ownerIDsForAccount(ctx, tid, accountID))
		if len(recipients) == 0 && accountID == 0 {
			recipients = uniqueLeadNotifyStrings([]string(route.NotifyUserIDs))
		}
		if len(recipients) == 0 {
			if accountID == 0 {
				noTarget := false
				for _, notifyType := range leadNotifyTypesForRoute(route) {
					if notifyType == model.LeadNotifyChannelInApp {
						continue
					}
					if _, targetErr := resolveLeadNotifySender(ctx, tid, notifyType, route.Target); targetErr != nil {
						if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, notifyType, "", "no_target", targetErr.Error()); err != nil {
							return err
						}
						lastErr = targetErr
						noTarget = true
						break
					}
				}
				if noTarget {
					continue
				}
			}
			if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, "", "", model.LeadNotifyStatusNoRecipient, "no_recipient"); err != nil {
				return err
			}
			lastErr = errors.New("账号未设置负责人")
			continue
		}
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
		externalContent, maskPolicy := maskLeadNotifySummary(externalContent, in.SourceChannel)
		for _, ownerID := range recipients {
			ownerUserID, convErr := strconv.ParseUint(strings.TrimSpace(ownerID), 10, 64)
			if convErr != nil || ownerUserID == 0 {
				if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, "", ownerID, "failed", "notify_user_id 非法"); err != nil {
					return err
				}
				lastErr = errors.New("notify_user_id 非法")
				continue
			}
			pref, channels, useOwnerChannels := s.ownerNotifyChannels(ctx, uint(ownerUserID))
			if accountID == 0 {
				useOwnerChannels = false
			}
			if !useOwnerChannels {
				for _, notifyType := range leadNotifyTypesForRoute(route) {
					switch notifyType {
					case model.LeadNotifyChannelInApp:
						item := &model.LeadNotifyOutbox{
							TenantID: tid, ClueID: in.ClueID, EventID: eventID, CustomerID: customerID,
							Channel: notifyType, Recipient: ownerID, RouteID: route.RouteID, RouteScope: route.Scope,
							AccountID: accountID, Title: title, Content: externalContent, Link: names.DetailURL,
							IdempotencyKey: leadNotifyIdempotencyKey(tid, in.ClueID, eventID, ownerID, notifyType),
						}
						applyLeadNotifyEventIdentity(item, tid, in)
						staged = append(staged, item)
					case model.LeadNotifyChannelTelegram, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom:
						sendAccountID, targetErr := resolveLeadNotifySender(ctx, tid, notifyType, route.Target)
						if targetErr != nil {
							if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, notifyType, "", "no_target", targetErr.Error()); err != nil {
								return err
							}
							lastErr = targetErr
							continue
						}
						identities := s.leadNotifyOwnerIdentities(ctx, []string{ownerID}, notifyType)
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
							applyLeadNotifyEventIdentity(item, tid, in)
							staged = append(staged, item)
						}
					default:
						if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, route.RouteID, route.Scope, notifyType, "", "failed", "不支持的通知类型"); err != nil {
							return err
						}
						lastErr = fmt.Errorf("不支持的通知类型: %s", notifyType)
					}
				}
				continue
			}
			ownerRouteID := leadNotifyOwnerRouteID(accountID)
			for _, notifyType := range channels {
				switch notifyType {
				case model.LeadNotifyChannelInApp:
					item := &model.LeadNotifyOutbox{
						TenantID: tid, ClueID: in.ClueID, EventID: eventID, CustomerID: customerID,
						Channel: notifyType, Recipient: ownerID, RouteID: ownerRouteID, RouteScope: "owner",
						AccountID: accountID, Title: title, Content: externalContent, Link: names.DetailURL,
						IdempotencyKey: leadNotifyIdempotencyKey(tid, in.ClueID, eventID, ownerID, notifyType),
					}
					applyLeadNotifyEventIdentity(item, tid, in)
					staged = append(staged, item)
				case model.LeadNotifyChannelTelegram, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom:
					sendAccountID, senderErr := s.resolveEmployeeNotifySenderAccountID(ctx, pref, notifyType)
					if senderErr != nil || sendAccountID == 0 {
						reason := "未设置租户通知发送应用"
						if senderErr != nil {
							reason = senderErr.Error()
						}
						if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, ownerRouteID, "owner", notifyType, "", "no_target", reason); err != nil {
							return err
						}
						lastErr = errors.New(reason)
						continue
					}
					if credErr := validateLeadNotifyExternalCredential(ctx, tid, notifyType, sendAccountID); credErr != nil {
						if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, ownerRouteID, "owner", notifyType, "", "no_target", "通知发送应用不可用或已停用"); err != nil {
							return err
						}
						lastErr = credErr
						continue
					}
					user, userErr := s.ownerUser(ctx, uint(ownerUserID))
					if userErr != nil || user == nil {
						lastErr = errors.New("账号负责人不存在或已停用")
						continue
					}
					identity := leadNotifyUserIdentity(user, notifyType)
					if identity == "" {
						if err := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, ownerRouteID, "owner", notifyType, "", model.LeadNotifyStatusNoRecipient, "员工未配置该通道的通知身份"); err != nil {
							return err
						}
						lastErr = errors.New("员工未配置该通道的通知身份")
						continue
					}
					recipient := strconv.FormatUint(uint64(sendAccountID), 10) + ":" + identity
					item := &model.LeadNotifyOutbox{
						TenantID: tid, ClueID: in.ClueID, EventID: eventID, CustomerID: customerID,
						Channel: notifyType, Recipient: recipient, RouteID: ownerRouteID, RouteScope: "owner",
						AccountID: sendAccountID, Title: title, Content: externalContent, Link: names.DetailURL, MaskPolicy: maskPolicy,
						IdempotencyKey: leadNotifyIdempotencyKey(tid, in.ClueID, eventID, recipient, notifyType),
					}
					applyLeadNotifyEventIdentity(item, tid, in)
					staged = append(staged, item)
				}
			}
		}
	}
	batchOK, batchErr := s.enqueueStagedNotifications(ctx, tid, in, staged, attempt)
	succeeded += batchOK
	if batchErr != nil {
		lastErr = batchErr
		if enqueueErr == nil {
			enqueueErr = batchErr
		}
	}
	if !attempt && enqueueErr != nil {
		return enqueueErr
	}
	if succeeded == 0 {
		if lastErr != nil {
			return lastErr
		}
		return errors.New("全部通知通道送达失败")
	}
	return nil
}

func leadNotifyOwnerRouteID(accountID uint) string {
	return "owner:" + strconv.FormatUint(uint64(accountID), 10)
}

func parseLeadNotifyOwnerRouteID(routeID string) (uint, error) {
	raw := strings.TrimSpace(routeID)
	if !strings.HasPrefix(raw, "owner:") {
		return 0, errors.New("owner route id invalid")
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(raw, "owner:"), 10, strconv.IntSize)
	if err != nil || id == 0 {
		return 0, errors.New("owner route id invalid")
	}
	return uint(id), nil
}

func (s *LeadNotifyService) ownerUser(ctx context.Context, userID uint) (*model.SystemUser, error) {
	if s == nil || s.users == nil || userID == 0 {
		return nil, errors.New("user store unavailable")
	}
	tid := tenant.WriteTenantID(ctx)
	user, err := s.users.GetByID(ctx, userID)
	if err != nil || !leadNotifyUserActive(user, tid, userID) {
		return nil, errors.New("owner unavailable")
	}
	return user, nil
}

func (s *LeadNotifyService) ownerNotifyChannels(ctx context.Context, userID uint) (*model.EmployeeNotifyPreference, []string, bool) {
	if s == nil || s.employeeNotify == nil || userID == 0 {
		return nil, nil, false
	}
	pref, err := s.employeeNotify.GetPreference(ctx, userID)
	if err != nil || pref == nil {
		return nil, nil, false
	}
	if !employeePrefSubscribes(pref, model.EmployeeNotifyEventLeadDiscovery) {
		return nil, nil, false
	}
	channels := employeeNotifyChannelsFromStrings(pref.Channels)
	if len(channels) == 0 {
		return pref, nil, false
	}
	return pref, channels, true
}

func (s *LeadNotifyService) employeeNotifyPreferences(ctx context.Context) ([]model.EmployeeNotifyPreference, bool) {
	if s == nil || s.employeeNotify == nil {
		return nil, false
	}
	prefs, err := s.employeeNotify.ListPreferences(ctx)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[lead-notify] 读取员工通知配置失败，回退旧通知路由")
		return nil, false
	}
	return prefs, len(prefs) > 0
}

func employeeNotifyRouteID(userID uint) string {
	return "emp:" + strconv.FormatUint(uint64(userID), 10)
}

func parseEmployeeNotifyRouteID(routeID string) (uint, error) {
	raw := strings.TrimSpace(routeID)
	if !strings.HasPrefix(raw, "emp:") {
		return 0, errors.New("employee route id invalid")
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(raw, "emp:"), 10, strconv.IntSize)
	if err != nil || id == 0 {
		return 0, errors.New("employee route id invalid")
	}
	return uint(id), nil
}

func employeePrefSubscribes(pref *model.EmployeeNotifyPreference, eventType string) bool {
	if pref == nil {
		return false
	}
	if len(pref.EventTypes) == 0 {
		return eventType == model.EmployeeNotifyEventLeadDiscovery
	}
	for _, item := range pref.EventTypes {
		if strings.EqualFold(strings.TrimSpace(item), eventType) {
			return true
		}
	}
	return false
}

func employeePrefIncludes(pref *model.EmployeeNotifyPreference, channel string) bool {
	if pref == nil {
		return false
	}
	for _, item := range pref.Channels {
		if normalizeLeadNotifyChannel(item) == channel {
			return true
		}
	}
	return false
}

func (s *LeadNotifyService) employeePrefAllows(ctx context.Context, userID uint, channel string) bool {
	if s == nil || s.employeeNotify == nil || userID == 0 {
		return false
	}
	pref, err := s.employeeNotify.GetPreference(ctx, userID)
	if err != nil || pref == nil {
		return false
	}
	return employeePrefSubscribes(pref, model.EmployeeNotifyEventLeadDiscovery) && employeePrefIncludes(pref, channel)
}

func (s *LeadNotifyService) authorizeEmployeeExternal(ctx context.Context, item *model.LeadNotifyOutbox, channel string, targetAccountID uint, identity string) error {
	if s.users == nil || s.employeeNotify == nil {
		return fmt.Errorf("%w: employee notify unavailable", errLeadNotifyAuthorization)
	}
	uid, err := parseEmployeeNotifyRouteID(item.RouteID)
	if err != nil {
		return fmt.Errorf("%w: employee route invalid", errLeadNotifyAuthorization)
	}
	user, err := s.users.GetByID(ctx, uid)
	if err != nil || !leadNotifyUserActive(user, item.TenantID, uid) {
		return fmt.Errorf("%w: employee recipient unavailable", errLeadNotifyAuthorization)
	}
	if !s.employeePrefAllows(ctx, uid, channel) {
		return fmt.Errorf("%w: employee channel unsubscribed", errLeadNotifyAuthorization)
	}
	if leadNotifyUserIdentity(user, channel) == "" || leadNotifyUserIdentity(user, channel) != strings.TrimSpace(identity) {
		return fmt.Errorf("%w: employee identity changed", errLeadNotifyAuthorization)
	}
	pref, err := s.employeeNotify.GetPreference(ctx, uid)
	if err != nil || pref == nil {
		return fmt.Errorf("%w: employee notify preference unavailable", errLeadNotifyAuthorization)
	}
	senderAccountID, err := s.resolveEmployeeNotifySenderAccountID(ctx, pref, channel)
	if err != nil || senderAccountID == 0 || senderAccountID != targetAccountID {
		return fmt.Errorf("%w: tenant notify sender changed", errLeadNotifyAuthorization)
	}
	return nil
}

func (s *LeadNotifyService) resolveEmployeeNotifySenderAccountID(ctx context.Context, pref *model.EmployeeNotifyPreference, channel string) (uint, error) {
	if overrideID := employeeNotifySenderIDForChannel(pref, channel); overrideID > 0 {
		return overrideID, nil
	}
	sender, err := s.employeeNotify.GetTenantSender(ctx, channel)
	if err != nil {
		return 0, err
	}
	if sender == nil {
		return 0, nil
	}
	return sender.PlatformAccountID, nil
}

func (s *LeadNotifyService) notifyEmployees(ctx context.Context, tid uint, in ArchiveClueInput, customerID, eventID string, accountID uint, attempt bool, prefs []model.EmployeeNotifyPreference) error {
	if s.users == nil {
		return errors.New("员工通知收件人存储未装配")
	}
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
	externalContent, maskPolicy := maskLeadNotifySummary(externalContent, in.SourceChannel)

	succeeded := 0
	var lastErr error
	var enqueueErr error
	var staged []*model.LeadNotifyOutbox
	for i := range prefs {
		pref := &prefs[i]
		if !employeePrefSubscribes(pref, model.EmployeeNotifyEventLeadDiscovery) {
			continue
		}
		channels := employeeNotifyChannelsFromStrings(pref.Channels)
		if len(channels) == 0 {
			continue
		}
		user, userErr := s.users.GetByID(ctx, pref.UserID)
		if userErr != nil || !leadNotifyUserActive(user, tid, pref.UserID) {
			lastErr = fmt.Errorf("员工 %d 已停用或不存在", pref.UserID)
			continue
		}
		for _, notifyType := range channels {
			routeID := employeeNotifyRouteID(user.ID)
			switch notifyType {
			case model.LeadNotifyChannelInApp:
				recipient := strconv.FormatUint(uint64(user.ID), 10)
				item := &model.LeadNotifyOutbox{
					TenantID: tid, ClueID: in.ClueID, EventID: eventID, CustomerID: customerID,
					Channel: notifyType, Recipient: recipient, RouteID: routeID, RouteScope: "employee",
					AccountID: accountID, Title: title, Content: externalContent, Link: names.DetailURL,
					IdempotencyKey: leadNotifyIdempotencyKey(tid, in.ClueID, eventID, recipient, notifyType),
				}
				applyLeadNotifyEventIdentity(item, tid, in)
				staged = append(staged, item)
			case model.LeadNotifyChannelTelegram, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom:
				sendAccountID, senderErr := s.resolveEmployeeNotifySenderAccountID(ctx, pref, notifyType)
				if senderErr != nil {
					lastErr = senderErr
					continue
				}
				if sendAccountID == 0 {
					if auditErr := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, routeID, "employee", notifyType, "", "no_target", "未设置租户通知发送应用"); auditErr != nil {
						return auditErr
					}
					lastErr = fmt.Errorf("%s 未设置通知发送应用", notifyChannelDisplayLabel(notifyType))
					continue
				}
				if credErr := validateLeadNotifyExternalCredential(ctx, tid, notifyType, sendAccountID); credErr != nil {
					if auditErr := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, routeID, "employee", notifyType, "", "no_target", "通知发送应用不可用或已停用"); auditErr != nil {
						return auditErr
					}
					lastErr = credErr
					continue
				}
				identity := leadNotifyUserIdentity(user, notifyType)
				if identity == "" {
					if auditErr := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, routeID, "employee", notifyType, "", model.LeadNotifyStatusNoRecipient, "员工未配置该通道的通知身份"); auditErr != nil {
						return auditErr
					}
					lastErr = fmt.Errorf("员工 %s 未配置%s通知身份", user.Username, notifyChannelDisplayLabel(notifyType))
					continue
				}
				recipient := strconv.FormatUint(uint64(sendAccountID), 10) + ":" + identity
				item := &model.LeadNotifyOutbox{
					TenantID: tid, ClueID: in.ClueID, EventID: eventID, CustomerID: customerID,
					Channel: notifyType, Recipient: recipient, RouteID: routeID, RouteScope: "employee",
					AccountID: sendAccountID, Title: title, Content: externalContent, Link: names.DetailURL, MaskPolicy: maskPolicy,
					IdempotencyKey: leadNotifyIdempotencyKey(tid, in.ClueID, eventID, recipient, notifyType),
				}
				applyLeadNotifyEventIdentity(item, tid, in)
				staged = append(staged, item)
			default:
				lastErr = fmt.Errorf("不支持的通知类型: %s", notifyType)
			}
		}
	}
	batchOK, batchErr := s.enqueueStagedNotifications(ctx, tid, in, staged, attempt)
	succeeded += batchOK
	if batchErr != nil {
		lastErr = batchErr
		if enqueueErr == nil {
			enqueueErr = batchErr
		}
	}
	if !attempt && enqueueErr != nil {
		return enqueueErr
	}
	if succeeded == 0 {
		if lastErr == nil {
			lastErr = errors.New("没有员工订阅线索发现通知")
			if auditErr := s.recordAudit(ctx, tid, eventID, in.ClueID, customerID, "employee", "employee", model.LeadNotifyChannelInApp, "", model.LeadNotifyStatusNoRecipient, "没有员工订阅线索发现通知"); auditErr != nil {
				return auditErr
			}
		}
		return lastErr
	}
	return nil
}

func (s *LeadNotifyService) enqueueStagedNotifications(ctx context.Context, tid uint, in ArchiveClueInput, items []*model.LeadNotifyOutbox, attempt bool) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	demandID := strings.TrimSpace(in.DemandID)
	if demandID == "" || s.noticeEvents == nil {
		succeeded := 0
		var firstErr error
		for _, item := range items {
			ok, err := s.enqueueNotification(ctx, item, attempt)
			if ok {
				succeeded++
			}
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return succeeded, firstErr
	}
	groups := map[string][]*model.LeadNotifyOutbox{}
	var order []string
	for _, item := range items {
		if item == nil {
			continue
		}
		channel := normalizeLeadNotifyChannel(item.Channel)
		if _, exists := groups[channel]; !exists {
			order = append(order, channel)
		}
		groups[channel] = append(groups[channel], item)
	}
	succeeded := 0
	var firstErr error
	for _, channel := range order {
		group := groups[channel]
		event, err := s.freezeLeadNoticeEvent(ctx, tid, in, demandID, channel, group)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		allowed := map[string]struct{}{}
		for _, recipient := range event.RecipientsJSON {
			allowed[strings.TrimSpace(recipient)] = struct{}{}
		}
		allowedCount := 0
		for _, item := range group {
			if _, ok := allowed[strings.TrimSpace(item.Recipient)]; !ok {
				continue
			}
			allowedCount++
			item.NoticeEventID = event.EventID
			item.DemandID = demandID
			item.PolicyVersion = event.PolicyVersion
			item.Qualification = strings.TrimSpace(in.Qualification)
			item.RecipientDigest = leadNoticeRecipientDigest(tid, demandID, event.EventID, channel, item.Recipient)
			item.IdempotencyKey = leadNoticeIdempotencyKey(tid, demandID, event.EventID, item.Recipient, channel)
			ok, enqueueErr := s.enqueueNotification(ctx, item, attempt)
			if ok {
				succeeded++
			}
			if enqueueErr != nil && firstErr == nil {
				firstErr = enqueueErr
			}
		}
		if allowedCount == 0 && s.noticeEvents != nil {
			_ = s.noticeEvents.UpdateStatus(ctx, tid, event.EventID, model.LeadNoticeEventBlocked)
		}
	}
	return succeeded, firstErr
}

func (s *LeadNotifyService) freezeLeadNoticeEvent(ctx context.Context, tid uint, in ArchiveClueInput, demandID, channel string, items []*model.LeadNotifyOutbox) (*model.LeadNoticeEvent, error) {
	recipients := make([]string, 0, len(items))
	for _, item := range items {
		if item != nil {
			recipients = append(recipients, strings.TrimSpace(item.Recipient))
		}
	}
	recipients = uniqueLeadNotifyStrings(recipients)
	sort.Strings(recipients)
	eventID := leadNoticeEventID(tid, demandID, model.LeadNoticeEventFirstQualified, channel)
	event := &model.LeadNoticeEvent{
		TenantID: tid, EventID: eventID, DemandID: demandID, ClueID: strings.TrimSpace(in.ClueID),
		EventType: model.LeadNoticeEventFirstQualified, Channel: channel, AccountID: resolveLeadNotifyAccountID(ctx, channel, in.SourceAccountID),
		PolicyVersion: in.PolicyVersion, Status: model.LeadNoticeEventPending, RecipientsJSON: model.JSONStrings(recipients),
		RecipientDigest: leadNoticeRecipientSetDigest(tid, demandID, eventID, channel, recipients),
	}
	created, err := s.noticeEvents.Create(ctx, event)
	if err != nil {
		return nil, err
	}
	if created {
		return event, nil
	}
	existing, err := s.noticeEvents.ByDemand(ctx, tid, demandID, model.LeadNoticeEventFirstQualified, channel)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("线索通知事件冻结失败")
	}
	return existing, nil
}

func (s *LeadNotifyService) updateLeadNoticeEventStatus(ctx context.Context, item *model.LeadNotifyOutbox, status string) {
	if s == nil || s.noticeEvents == nil || item == nil || item.NoticeEventID == "" {
		return
	}
	if err := s.noticeEvents.UpdateStatus(ctx, item.TenantID, item.NoticeEventID, status); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("notice_event_id", item.NoticeEventID).Msg("[lead-notify] 更新通知事件状态失败")
	}
}

func (s *LeadNotifyService) enqueueNotification(ctx context.Context, item *model.LeadNotifyOutbox, attempt bool) (bool, error) {
	if s.legacyLeadNotificationExists(ctx, item) {
		return false, nil
	}
	if attempt {
		return s.enqueueAndAttempt(ctx, item)
	}
	_, err := s.outbox.Enqueue(ctx, item)
	return err == nil, err
}

func (s *LeadNotifyService) legacyLeadNotificationExists(ctx context.Context, item *model.LeadNotifyOutbox) bool {
	if item == nil || item.NoticeEventID == "" || item.ClueID == "" || s == nil || s.outbox == nil {
		return false
	}
	rows, err := s.outbox.ListOutboxByEvent(ctx, item.TenantID, item.ClueID)
	if err != nil {
		return false
	}
	for _, row := range rows {
		if row.NoticeEventID == "" && row.DemandID == "" && row.Channel == item.Channel && row.Recipient == item.Recipient {
			return true
		}
	}
	return false
}

func applyLeadNotifyEventIdentity(item *model.LeadNotifyOutbox, tenantID uint, in ArchiveClueInput) {
	if item == nil {
		return
	}
	demandID := strings.TrimSpace(in.DemandID)
	if demandID == "" {
		return
	}
	eventID := leadNoticeEventID(tenantID, demandID, model.LeadNoticeEventFirstQualified, item.Channel)
	item.DemandID = demandID
	item.NoticeEventID = eventID
	item.PolicyVersion = in.PolicyVersion
	item.Qualification = strings.TrimSpace(in.Qualification)
	item.RecipientDigest = leadNoticeRecipientDigest(tenantID, demandID, eventID, item.Channel, item.Recipient)
	item.IdempotencyKey = leadNoticeIdempotencyKey(tenantID, demandID, eventID, item.Recipient, item.Channel)
}

func (s *LeadNotifyService) EnqueueExternalForClue(ctx context.Context, clue *model.Clue) error {
	if s == nil || clue == nil || s.outbox == nil || s.sender == nil {
		return errors.New("通知服务未完整装配")
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return repository.ErrLeadTenantRequired
	}
	channelCode := repository.LeadNotifySourceChannelCode(clue.SourceChannel)
	accountID := resolveLeadNotifyAccountID(ctx, channelCode, clue.SourceAccountID)
	if s.routes == nil {
		return errors.New("通知服务未完整装配")
	}
	routes, err := s.routes.ListByChannelAccount(ctx, accountID, channelCode)
	if err != nil {
		return err
	}
	selected := selectLeadNotifyRoutes(routes, accountID, channelCode)
	if len(selected) == 0 {
		return s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, "", "", "external", "", model.LeadNotifyStatusNoRoute, "无可用外部通知路由")
	}
	detailURL := s.buildLeadNotifyShortLink(ctx, clue.ID)
	content, maskPolicy := maskLeadNotifySummary(buildLeadMiningExternalMessage(clue, detailURL), clue.SourceChannel)
	ownerIDs := s.ownerIDsForAccount(ctx, tid, accountID)
	allOwnersUsePreferences := len(ownerIDs) > 0
	for _, ownerID := range ownerIDs {
		uid, parseErr := strconv.ParseUint(strings.TrimSpace(ownerID), 10, strconv.IntSize)
		if parseErr != nil || uid == 0 {
			allOwnersUsePreferences = false
			break
		}
		_, _, useOwnerChannels := s.ownerNotifyChannels(ctx, uint(uid))
		if !useOwnerChannels {
			allOwnersUsePreferences = false
			break
		}
	}
	var lastErr error
	if allOwnersUsePreferences {
		succeeded := 0
		for _, ownerID := range ownerIDs {
			uid, _ := strconv.ParseUint(strings.TrimSpace(ownerID), 10, strconv.IntSize)
			user, userErr := s.ownerUser(ctx, uint(uid))
			if userErr != nil || user == nil {
				lastErr = errors.New("账号负责人不存在或已停用")
				continue
			}
			pref, channels, _ := s.ownerNotifyChannels(ctx, uint(uid))
			ownerRouteID := leadNotifyOwnerRouteID(accountID)
			for _, channel := range channels {
				if channel == model.LeadNotifyChannelInApp {
					continue
				}
				sendAccountID, senderErr := s.resolveEmployeeNotifySenderAccountID(ctx, pref, channel)
				if senderErr != nil || sendAccountID == 0 {
					reason := "未设置租户通知发送应用"
					if senderErr != nil {
						reason = senderErr.Error()
					}
					if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, ownerRouteID, "owner", channel, "", "no_target", reason); err != nil {
						return err
					}
					lastErr = errors.New(reason)
					continue
				}
				if credErr := validateLeadNotifyExternalCredential(ctx, tid, channel, sendAccountID); credErr != nil {
					if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, ownerRouteID, "owner", channel, "", "no_target", "通知发送应用不可用或已停用"); err != nil {
						return err
					}
					lastErr = credErr
					continue
				}
				identity := leadNotifyUserIdentity(user, channel)
				if identity == "" {
					if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, ownerRouteID, "owner", channel, "", model.LeadNotifyStatusNoRecipient, "员工未配置该通道的通知身份"); err != nil {
						return err
					}
					lastErr = errors.New("员工未配置该通道的通知身份")
					continue
				}
				recipient := strconv.FormatUint(uint64(sendAccountID), 10) + ":" + identity
				item := &model.LeadNotifyOutbox{
					TenantID: tid, ClueID: clue.ID, EventID: clue.ID, CustomerID: clue.CustomerID,
					Channel: channel, Recipient: recipient, RouteID: ownerRouteID, RouteScope: "owner",
					AccountID: sendAccountID, Title: buildLeadNotifyTitle(clue), Content: content, Link: detailURL, MaskPolicy: maskPolicy,
					IdempotencyKey: leadNotifyIdempotencyKey(tid, clue.ID, clue.ID, recipient, channel),
				}
				ok, enqueueErr := s.enqueueAndAttempt(ctx, item)
				if ok {
					succeeded++
				}
				if enqueueErr != nil {
					lastErr = enqueueErr
				}
			}
		}
		if succeeded > 0 {
			return nil
		}
		if lastErr != nil {
			return lastErr
		}
		return errors.New("账号负责人未配置可用外部通知渠道")
	}
	for ri := range selected {
		route := &selected[ri]
		for _, channel := range leadNotifyTypesForRoute(route) {
			if channel == model.LeadNotifyChannelInApp {
				continue
			}
			sendAccountID, targetErr := resolveLeadNotifySender(ctx, tid, channel, route.Target)
			if targetErr != nil {
				if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, route.RouteID, route.Scope, channel, "", "no_target", targetErr.Error()); err != nil {
					return err
				}
				lastErr = targetErr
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

func (s *LeadNotifyService) enqueueEmployeeExternalForClue(ctx context.Context, tid uint, clue *model.Clue, accountID uint, prefs []model.EmployeeNotifyPreference) error {
	if s.users == nil {
		return errors.New("员工通知收件人存储未装配")
	}
	detailURL := s.buildLeadNotifyShortLink(ctx, clue.ID)
	content, maskPolicy := maskLeadNotifySummary(buildLeadMiningExternalMessage(clue, detailURL), clue.SourceChannel)
	title := buildLeadNotifyTitle(clue)
	succeeded := 0
	var lastErr error
	for i := range prefs {
		pref := &prefs[i]
		if !employeePrefSubscribes(pref, model.EmployeeNotifyEventLeadDiscovery) {
			continue
		}
		channels := employeeNotifyChannelsFromStrings(pref.Channels)
		if len(channels) == 0 {
			continue
		}
		user, userErr := s.users.GetByID(ctx, pref.UserID)
		if userErr != nil || !leadNotifyUserActive(user, tid, pref.UserID) {
			lastErr = fmt.Errorf("员工 %d 已停用或不存在", pref.UserID)
			continue
		}
		for _, notifyType := range channels {
			if notifyType == model.LeadNotifyChannelInApp {
				continue
			}
			routeID := employeeNotifyRouteID(user.ID)
			sendAccountID, senderErr := s.resolveEmployeeNotifySenderAccountID(ctx, pref, notifyType)
			if senderErr != nil {
				lastErr = senderErr
				continue
			}
			if sendAccountID == 0 {
				if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, routeID, "employee", notifyType, "", "no_target", "未设置租户通知发送应用"); err != nil {
					return err
				}
				lastErr = fmt.Errorf("%s 未设置通知发送应用", notifyChannelDisplayLabel(notifyType))
				continue
			}
			if err := validateLeadNotifyExternalCredential(ctx, tid, notifyType, sendAccountID); err != nil {
				if auditErr := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, routeID, "employee", notifyType, "", "no_target", "通知发送应用不可用或已停用"); auditErr != nil {
					return auditErr
				}
				lastErr = err
				continue
			}
			identity := leadNotifyUserIdentity(user, notifyType)
			if identity == "" {
				if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, routeID, "employee", notifyType, "", model.LeadNotifyStatusNoRecipient, "员工未配置该通道的通知身份"); err != nil {
					return err
				}
				lastErr = fmt.Errorf("员工 %s 未配置%s通知身份", user.Username, notifyChannelDisplayLabel(notifyType))
				continue
			}
			recipient := strconv.FormatUint(uint64(sendAccountID), 10) + ":" + identity
			item := &model.LeadNotifyOutbox{
				TenantID: tid, ClueID: clue.ID, EventID: clue.ID, CustomerID: clue.CustomerID,
				Channel: notifyType, Recipient: recipient, RouteID: routeID, RouteScope: "employee",
				AccountID: sendAccountID, Title: title, Content: content, Link: detailURL, MaskPolicy: maskPolicy,
				IdempotencyKey: leadNotifyIdempotencyKey(tid, clue.ID, clue.ID, recipient, notifyType),
			}
			ok, err := s.enqueueAndAttempt(ctx, item)
			if ok {
				succeeded++
			}
			if err != nil {
				lastErr = err
			}
		}
	}
	if succeeded == 0 {
		if lastErr != nil {
			return lastErr
		}
		if err := s.recordAudit(ctx, tid, clue.ID, clue.ID, clue.CustomerID, "employee", "employee", model.LeadNotifyChannelInApp, "", model.LeadNotifyStatusNoRecipient, "没有员工订阅外部线索通知"); err != nil {
			return err
		}
		return errors.New("没有员工订阅外部线索通知")
	}
	return nil
}

func (s *LeadNotifyService) ownerIDsForAccount(ctx context.Context, tid, accountID uint) []string {
	if tid == 0 || accountID == 0 || s.accounts == nil {
		return nil
	}
	acc, err := s.accounts.GetByID(ctx, tid, accountID)
	if err != nil || acc == nil || acc.ID != accountID || acc.TenantID != tid || acc.Status != 1 {
		return nil
	}
	return uniqueLeadNotifyStrings([]string(acc.OwnerUserIDs))
}

func leadNotifyUserActive(user *model.SystemUser, tenantID, userID uint) bool {
	return user != nil && tenantID != 0 && user.TenantID == tenantID && user.ID == userID &&
		user.Status == 1 && user.Enabled && model.IsValidSystemUserRole(user.Role)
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
	itemCtx := leadNotifyOnlyTenant(ctx, item.TenantID)
	if err := s.authorizeItem(itemCtx, item); err != nil {
		status := "authorization_denied"
		if recordErr := s.recordAttempt(itemCtx, item, status, false, err); recordErr != nil {
			return status, fmt.Errorf("授权拒绝记账失败: %w", recordErr)
		}
		if stateErr := s.outbox.MarkExhausted(itemCtx, item.ID, item.ClaimToken, err.Error()); stateErr != nil {
			return status, fmt.Errorf("授权拒绝状态写入失败: %w", stateErr)
		}
		s.updateLeadNoticeEventStatus(itemCtx, item, model.LeadNoticeEventBlocked)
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
		s.updateLeadNoticeEventStatus(itemCtx, item, model.LeadNoticeEventSent)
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
	if status == model.LeadNotifyStatusExhausted {
		s.updateLeadNoticeEventStatus(itemCtx, item, model.LeadNoticeEventBlocked)
	}
	next := time.Now().UTC().Add(leadNotifyBackoff(item.Attempts))
	if err := s.outbox.ScheduleRetry(itemCtx, item.ID, item.ClaimToken, next, sendErr.Error()); err != nil {
		return status, err
	}
	return status, sendErr
}

func leadNotifyOnlyTenant(ctx context.Context, tenantID uint) context.Context {
	tenantCtx := tenant.OnlyTenant(ctx, tenantID)
	if version, ok := edition.FromContext(ctx); ok && tenant.WriteTenantID(ctx) == tenantID {
		return edition.WithContext(tenantCtx, version)
	}
	return tenantCtx
}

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
	if item.TenantID == 0 || tenant.WriteTenantID(ctx) != item.TenantID {
		return fmt.Errorf("%w: invalid tenant", errLeadNotifyAuthorization)
	}
	channel := normalizeLeadNotifyChannel(item.Channel)
	accountRoute := strings.EqualFold(strings.TrimSpace(item.RouteScope), "account")
	employeeRoute := strings.EqualFold(strings.TrimSpace(item.RouteScope), "employee")
	ownerRoute := strings.EqualFold(strings.TrimSpace(item.RouteScope), "owner")
	switch channel {
	case model.LeadNotifyChannelInApp:
		if s.users == nil {
			return fmt.Errorf("%w: user store unavailable", errLeadNotifyAuthorization)
		}
		uid, err := strconv.ParseUint(strings.TrimSpace(item.Recipient), 10, strconv.IntSize)
		if err != nil || uid == 0 {
			return fmt.Errorf("%w: invalid owner", errLeadNotifyAuthorization)
		}
		user, err := s.users.GetByID(ctx, uint(uid))
		if err != nil || user == nil {
			return fmt.Errorf("%w: recipient not found", errLeadNotifyAuthorization)
		}
		if !leadNotifyUserActive(user, item.TenantID, uint(uid)) {
			return fmt.Errorf("%w: recipient disabled/status/role", errLeadNotifyAuthorization)
		}
		if ownerRoute {
			sourceAccountID, routeErr := parseLeadNotifyOwnerRouteID(item.RouteID)
			if routeErr != nil || !slices.Contains(s.ownerIDsForAccount(ctx, item.TenantID, sourceAccountID), strings.TrimSpace(item.Recipient)) {
				return fmt.Errorf("%w: account ownership revoked", errLeadNotifyAuthorization)
			}
			return nil
		}
		if employeeRoute {
			routeUID, routeErr := parseEmployeeNotifyRouteID(item.RouteID)
			if routeErr != nil || routeUID != uint(uid) || !s.employeePrefAllows(ctx, uint(uid), channel) {
				return fmt.Errorf("%w: employee subscription revoked", errLeadNotifyAuthorization)
			}
			return nil
		}
		if accountRoute && !slices.Contains(s.ownerIDsForAccount(ctx, item.TenantID, item.AccountID), strings.TrimSpace(item.Recipient)) {
			return fmt.Errorf("%w: account ownership revoked", errLeadNotifyAuthorization)
		}
		return nil
	case model.LeadNotifyChannelTelegram, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom:
		_, identity, hasIdentity := strings.Cut(strings.TrimSpace(item.Recipient), ":")
		targetAccountID, err := parseLeadNotifyTargetAccountID(item.Recipient)
		if err != nil || !hasIdentity || (item.AccountID != 0 && item.AccountID != targetAccountID) {
			return fmt.Errorf("%w: invalid external target", errLeadNotifyAuthorization)
		}
		if err := validateLeadNotifyExternalCredential(ctx, item.TenantID, channel, targetAccountID); err != nil {
			return err
		}
		if ownerRoute {
			sourceAccountID, routeErr := parseLeadNotifyOwnerRouteID(item.RouteID)
			if routeErr != nil {
				return fmt.Errorf("%w: owner route invalid", errLeadNotifyAuthorization)
			}
			matched := false
			for _, ownerID := range s.ownerIDsForAccount(ctx, item.TenantID, sourceAccountID) {
				uid, parseErr := strconv.ParseUint(strings.TrimSpace(ownerID), 10, strconv.IntSize)
				if parseErr != nil || uid == 0 {
					continue
				}
				user, userErr := s.ownerUser(ctx, uint(uid))
				if userErr != nil || leadNotifyUserIdentity(user, channel) != strings.TrimSpace(identity) {
					continue
				}
				pref, channels, usePref := s.ownerNotifyChannels(ctx, uint(uid))
				if usePref && !slices.Contains(channels, channel) {
					continue
				}
				expectedSender := uint(0)
				if usePref {
					if pref != nil {
						expectedSender = employeeNotifySenderIDForChannel(pref, channel)
					}
					if expectedSender == 0 && s.employeeNotify != nil {
						if sender, senderErr := s.employeeNotify.GetTenantSender(ctx, channel); senderErr == nil && sender != nil {
							expectedSender = sender.PlatformAccountID
						}
					}
				}
				if expectedSender != targetAccountID {
					continue
				}
				matched = true
				break
			}
			if !matched {
				return fmt.Errorf("%w: current account owner identity changed", errLeadNotifyAuthorization)
			}
			return nil
		}
		if employeeRoute {
			return s.authorizeEmployeeExternal(ctx, item, channel, targetAccountID, identity)
		}
		if s.routes == nil || strings.TrimSpace(item.RouteID) == "" {
			return fmt.Errorf("%w: external route missing", errLeadNotifyAuthorization)
		}
		route, err := s.routes.GetByRouteID(ctx, item.RouteID)
		if err != nil || route == nil || route.TenantID != item.TenantID || !route.Enabled ||
			!strings.EqualFold(strings.TrimSpace(route.Scope), strings.TrimSpace(item.RouteScope)) ||
			!slices.Contains(leadNotifyTypesForRoute(route), channel) {
			return fmt.Errorf("%w: external route unavailable", errLeadNotifyAuthorization)
		}
		configuredSenderID, err := parseLeadNotifyTargetAccountID(route.Target)
		if err != nil || configuredSenderID != targetAccountID {
			return fmt.Errorf("%w: external route sender changed", errLeadNotifyAuthorization)
		}
		if !accountRoute {
			return nil
		}
		owners := s.ownerIDsForAccount(ctx, item.TenantID, route.ChannelAccountID)
		if !slices.Contains(s.leadNotifyOwnerIdentities(ctx, owners, channel), strings.TrimSpace(identity)) {
			return fmt.Errorf("%w: current account owner identity changed", errLeadNotifyAuthorization)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported channel", errLeadNotifyAuthorization)
	}
}

func resolveLeadNotifySender(ctx context.Context, tenantID uint, channel, target string) (uint, error) {
	senderID, err := parseLeadNotifyTargetAccountID(target)
	if err != nil {
		return 0, fmt.Errorf("%s 通道缺少有效发送账号", notifyChannelLabel(channel))
	}
	if err := validateLeadNotifyExternalCredential(ctx, tenantID, channel, senderID); err != nil {
		return 0, fmt.Errorf("%s 发送账号不可用，请检查租户、启用状态和应用凭据", notifyChannelLabel(channel))
	}
	return senderID, nil
}

func validateLeadNotifyExternalCredential(ctx context.Context, tid uint, channel string, credentialID uint) error {
	if tid == 0 || credentialID == 0 || tenant.WriteTenantID(ctx) != tid {
		return fmt.Errorf("%w: invalid external credential", errLeadNotifyAuthorization)
	}
	credentialContext := leadNotifyOnlyTenant(ctx, tid)
	var tenantID uint
	var credentialReady bool
	var err error
	switch channel {
	case model.LeadNotifyChannelFeishu:
		var acc *model.FeishuAccount
		acc, err = repository.NewFeishuAccountRepository().GetByID(credentialContext, credentialID)
		if err == nil && acc != nil && acc.ID == credentialID {
			tenantID, credentialReady = acc.TenantID, leadNotifyFeishuCredentialReady(acc)
		}
	case model.LeadNotifyChannelWeCom:
		var acc *model.WeComAccount
		acc, err = repository.NewWeComAccountRepository().GetByID(credentialContext, credentialID)
		if err == nil && acc != nil && acc.ID == credentialID {
			tenantID, credentialReady = acc.TenantID, leadNotifyWeComCredentialReady(acc)
		}
	case model.LeadNotifyChannelTelegram:
		var acc *model.TelegramAccount
		acc, err = repository.NewTelegramAccountRepository().GetByID(credentialContext, credentialID)
		if err == nil && acc != nil && acc.ID == credentialID {
			tenantID, credentialReady = acc.TenantID, leadNotifyTelegramCredentialReady(acc)
		}
	default:
		return fmt.Errorf("%w: unsupported external channel", errLeadNotifyAuthorization)
	}
	if err != nil || tenantID != tid || !credentialReady {
		return fmt.Errorf("%w: external credential disabled/cross-tenant", errLeadNotifyAuthorization)
	}
	return nil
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
	accountID, legacyTarget, hasLegacyTarget := strings.Cut(target, ":")
	id, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, strconv.IntSize)
	if err != nil || id == 0 {
		return 0, errors.New("target account id invalid")
	}
	if hasLegacyTarget {
		identity, identityType, hasType := strings.Cut(legacyTarget, ":")
		if strings.TrimSpace(identity) == "" || (hasType && (strings.TrimSpace(identityType) == "" || strings.Contains(identityType, ":"))) {
			return 0, errors.New("target identity invalid")
		}
	}
	return uint(id), nil
}

func (s *LeadNotifyService) fallbackAccountRoute(ctx context.Context, tid, accountID uint, channel string) *model.LeadMiningNotifyRoute {
	if len(s.ownerIDsForAccount(ctx, tid, accountID)) == 0 {
		return nil
	}
	return &model.LeadMiningNotifyRoute{
		TenantID: tid, RouteID: "account-owner-fallback", Channel: channel,
		ChannelAccountID: accountID, Scope: "account",
		NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp}, Enabled: true,
	}
}

func leadNotifyUserIdentity(user *model.SystemUser, channel string) string {
	switch channel {
	case model.LeadNotifyChannelInApp:
		return strconv.FormatUint(uint64(user.ID), 10)
	case model.LeadNotifyChannelWeCom:
		identity := strings.TrimSpace(user.WeComUserID)
		if !strings.EqualFold(identity, "@all") && !strings.ContainsAny(identity, "|:") {
			return identity
		}
	case model.LeadNotifyChannelFeishu:
		identity := strings.TrimSpace(user.FeishuOpenID)
		if !strings.Contains(identity, ":") && !strings.HasPrefix(identity, "oc_") {
			return identity
		}
	case model.LeadNotifyChannelTelegram:
		identity := strings.TrimSpace(user.TelegramChatID)
		if chatID, err := strconv.ParseInt(identity, 10, 64); err == nil && chatID != 0 {
			return identity
		}
	}
	return ""
}

func (s *LeadNotifyService) leadNotifyOwnerIdentities(ctx context.Context, ownerIDs []string, channel string) []string {
	tid := tenant.WriteTenantID(ctx)
	if s.users == nil || tid == 0 || len(ownerIDs) == 0 {
		return nil
	}
	out := make([]string, 0, len(ownerIDs))
	for _, raw := range ownerIDs {
		uid, err := strconv.ParseUint(strings.TrimSpace(raw), 10, strconv.IntSize)
		if err != nil || uid == 0 {
			continue
		}
		user, err := s.users.GetByID(ctx, uint(uid))
		if err != nil || !leadNotifyUserActive(user, tid, uint(uid)) {
			continue
		}
		out = append(out, leadNotifyUserIdentity(user, channel))
	}
	return uniqueLeadNotifyStrings(out)
}

func resolveLeadNotifyAccountID(ctx context.Context, channel, external string) uint {
	if scope, ok := ctx.Value(leadHistoryScopeKey{}).(*leadHistoryScope); ok && scope != nil {
		tid, present := tenant.FromContext(ctx)
		if present && tid == scope.tenantID && scope.accountID > 0 && repository.LeadNotifySourceChannelCode(scope.Platform) == channel && scope.sourceRef == external {
			return scope.accountID
		}
	}
	if strings.TrimSpace(external) == "" {
		return 0
	}
	if resolved, err := NewChannelResolver().ResolveByAccountRef(ctx, channel, external); err == nil && resolved != nil && resolved.TenantID == tenant.WriteTenantID(ctx) {
		return resolved.AccountID
	}
	return 0
}

func selectLeadNotifyRoutes(routes []model.LeadMiningNotifyRoute, accountID uint, channel string) []model.LeadMiningNotifyRoute {
	channel = repository.LeadNotifySourceChannelCode(channel)
	var accountHits, channelHits, tenantHits, legacy []model.LeadMiningNotifyRoute
	for _, route := range routes {
		if !route.Enabled || (route.ChannelAccountID != 0 && route.ChannelAccountID != accountID) {
			continue
		}
		route.Channel = repository.LeadNotifySourceChannelCode(route.Channel)
		if route.Channel != "" && route.Channel != channel {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(route.Scope)) {
		case "account":
			if accountID > 0 && route.ChannelAccountID == accountID {
				accountHits = append(accountHits, route)
			}
		case "channel":
			if channel != "" && route.Channel == channel {
				channelHits = append(channelHits, route)
			}
		case "tenant":
			tenantHits = append(tenantHits, route)
		case "":
			legacy = append(legacy, route)
		}
	}
	if len(accountHits) > 0 {
		return dedupeLeadNotifyRoutesByChannel(accountHits)
	}
	if len(channelHits) > 0 {
		return dedupeLeadNotifyRoutesByChannel(channelHits)
	}
	if len(tenantHits) == 0 {
		tenantHits = selectLeadMiningNotifyRoutes(legacy, channel, strconv.FormatUint(uint64(accountID), 10))
	}
	return dedupeLeadNotifyRoutesByChannel(tenantHits)
}

func dedupeLeadNotifyRoutesByChannel(routes []model.LeadMiningNotifyRoute) []model.LeadMiningNotifyRoute {
	sort.SliceStable(routes, func(i, j int) bool {
		if routes[i].Priority != routes[j].Priority {
			return routes[i].Priority < routes[j].Priority
		}
		return routes[i].ID < routes[j].ID
	})
	seen := make(map[string]bool)
	selected := make([]model.LeadMiningNotifyRoute, 0, len(routes))
	for _, route := range routes {
		channels := leadNotifyTypesForRoute(&route)
		route.NotifyTypes = nil
		for _, channel := range channels {
			if !seen[channel] {
				seen[channel] = true
				route.NotifyTypes = append(route.NotifyTypes, channel)
			}
		}
		if len(route.NotifyTypes) > 0 {
			selected = append(selected, route)
		}
	}
	return selected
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
		raw := strings.TrimSpace(item.Recipient)
		parts := strings.SplitN(raw, ":", 2)
		accountID, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil || accountID == 0 {
			return errors.New("wecom accountID 非法")
		}
		if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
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
