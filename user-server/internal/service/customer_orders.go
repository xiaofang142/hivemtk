package service

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type CustomerOrderPage struct {
	List         []*OrderItem `json:"list"`
	Total        int64        `json:"total"`
	PendingCount int64        `json:"pending_count"`
	Reason       string       `json:"reason,omitempty"`
	Page         int          `json:"page"`
	PageSize     int          `json:"page_size"`
}

func sourceAccountFromConfig(account *model.IntegrationAccount) string {
	var config struct {
		SourceAccountID string `json:"source_account_id"`
	}
	if json.Unmarshal([]byte(account.Config), &config) != nil {
		return ""
	}
	return strings.TrimSpace(config.SourceAccountID)
}

func preserveOrderBuyer(order, previous *model.ExternalOrder) error {
	if previous == nil {
		return nil
	}
	if order.SourceAccountID == "" {
		order.SourceAccountID = previous.SourceAccountID
	}
	if order.UserID == "" {
		order.UserID = previous.UserID
	}
	if (previous.SourceAccountID != "" && previous.SourceAccountID != order.SourceAccountID) ||
		(previous.UserID != "" && order.UserID != previous.UserID) {
		return errors.New("订单来源账号或平台买家冲突")
	}
	return nil
}

func CustomerOrders(ctx context.Context, scope CustomerDataScope, customerID string, page, size int) (*CustomerOrderPage, error) {
	origins, err := commerceOrigins(ctx, scope, customerID)
	if err != nil {
		return nil, err
	}
	page, size = customerCommercePage(page, size)
	result := &CustomerOrderPage{List: []*OrderItem{}, Page: page, PageSize: size}
	var oneIDs []string
	var telegramAccounts []string
	var candidates []repository.CRMOrderSource
	permissions := &CustomerPermissionService{}
	for _, origin := range origins {
		visible := permissions.CanAccess(scope, &origin)
		if origin.UnifiedID != "" && (visible || origin.UnifiedID == origins[0].UnifiedID) {
			oneIDs = append(oneIDs, origin.UnifiedID)
		}
		if !visible {
			continue
		}
		if origin.SourceAccountID == "" || origin.SourceChannel == "" {
			result.Reason = "missing_source"
			continue
		}
		if sourcechannel.GroupCode(origin.SourceChannel) == channelgroup.CodeTelegram {
			telegramAccounts = append(telegramAccounts, origin.SourceAccountID)
		}
		originChannel := sourcechannel.Normalize(origin.SourceChannel)
		candidate := repository.CRMOrderSource{GroupCode: originChannel, AccountID: origin.SourceAccountID, Name: origin.Name, Phone: origin.Phone}
		candidates = append(candidates, candidate)
		if scope.AllAccounts {
			candidate.AccountID = ""
			candidates = append(candidates, candidate)
		}
	}
	bindings, err := repository.CRMOrderBindings(ctx, oneIDs)
	if err != nil {
		return nil, err
	}
	telegram, err := repository.CRMTelegramBuyers(ctx, oneIDs, telegramAccounts)
	if err != nil {
		return nil, err
	}
	var confirmed []repository.CRMOrderSource
	for _, binding := range bindings {
		if binding.GroupCode == "telegram" && !verifiedTelegramBuyer(telegram, binding.AccountID, binding.ChannelUserID, binding.OneID) {
			continue
		}
		for _, origin := range origins {
			if !sourcechannel.GroupMatches(binding.GroupCode, origin.SourceChannel) || binding.AccountID != origin.SourceAccountID || !permissions.CanAccess(scope, &origin) ||
				binding.OneID != origin.UnifiedID && binding.OneID != origins[0].UnifiedID {
				continue
			}
			confirmed = append(confirmed, repository.CRMOrderSource{GroupCode: sourcechannel.Normalize(origin.SourceChannel), AccountID: binding.AccountID, UserID: binding.ChannelUserID})
			break
		}
	}
	offset := (page - 1) * size
	external, total, err := repository.CRMExternalOrderPage(ctx, confirmed, offset, size)
	if err != nil {
		return nil, err
	}
	for _, order := range external {
		created := order.CreatedAt
		if order.OrderTime != nil {
			created = *order.OrderTime
		}
		result.List = append(result.List, &OrderItem{
			OrderID: order.OrderID, GroupCode: order.GroupCode, SourceAccountID: order.SourceAccountID,
			MatchBasis: "channel_user", CreatedAt: created.Format(time.RFC3339), PayTime: order.PayTime,
			TotalAmount: order.TotalAmount, Amount: float64(order.TotalAmount) / 100, Status: order.Status, ProductName: order.Items,
		})
	}
	platform, platformTotal, err := repository.CRMPlatformOrderPage(ctx, telegram, max(0, offset-int(total)), size-len(result.List))
	if err != nil {
		return nil, err
	}
	for i := range platform {
		result.List = append(result.List, platformOrderItem(&platform[i]))
	}
	result.Total = total + platformTotal
	result.PendingCount, err = repository.CRMUnverifiedOrderCount(ctx, candidates)
	if err != nil {
		return nil, err
	}
	if result.PendingCount > 0 || (len(confirmed) == 0 && len(telegram) == 0 && result.Reason == "") {
		result.Reason = "unverified_buyer"
	}
	return result, nil
}

func verifiedTelegramBuyer(buyers []repository.TelegramBuyer, accountID, userID, oneID string) bool {
	for _, buyer := range buyers {
		if buyer.AccountID == accountID && buyer.UserID == userID && buyer.OneID == oneID {
			return true
		}
	}
	return false
}

func platformOrderItem(order *model.Order) *OrderItem {
	amount, _ := strconv.ParseFloat(order.Price, 64)
	return &OrderItem{
		OrderID: order.ID, Amount: amount, Status: orderStatusToString(order.Status),
		CreatedAt: time.Unix(order.CreateTime, 0).Format("2006-01-02 15:04:05"), ProductName: "平台商品",
		SourceAccountID: order.AccountID, GroupCode: "telegram", MatchBasis: "telegram_user",
	}
}

func (s *Customer360Service) sessionOrderMap(ctx context.Context, sessions []*model.CustomerSession) (map[string][]*model.Order, error) {
	requested := make(map[repository.TelegramBuyer]bool)
	var accounts, oneIDs []string
	for _, session := range sessions {
		if session == nil || session.GroupCode != "telegram" || session.AccountID == "" || session.OneID == "" || session.UserID == "" {
			continue
		}
		buyer := repository.TelegramBuyer{AccountID: session.AccountID, UserID: session.UserID, OneID: session.OneID}
		if !requested[buyer] {
			requested[buyer] = true
			accounts = append(accounts, buyer.AccountID)
			oneIDs = append(oneIDs, buyer.OneID)
		}
	}
	if len(requested) == 0 {
		return nil, nil
	}
	if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) {
		return nil, errCustomer360TenantRequired
	}
	buyers, err := repository.CRMTelegramBuyers(ctx, oneIDs, accounts)
	if err != nil {
		return nil, err
	}
	verified := make(map[[2]string]bool)
	accounts = accounts[:0]
	for _, buyer := range buyers {
		if requested[buyer] {
			verified[[2]string{buyer.AccountID, buyer.UserID}] = true
			accounts = append(accounts, buyer.AccountID)
		}
	}
	if len(verified) == 0 {
		return nil, nil
	}
	orders, err := s.orderRepo.ListByAccountIDs(ctx, accounts)
	if err != nil {
		return nil, err
	}
	byAccount := make(map[string][]*model.Order)
	for _, order := range orders {
		if verified[[2]string{order.AccountID, strconv.FormatInt(order.TgID, 10)}] {
			byAccount[order.AccountID] = append(byAccount[order.AccountID], order)
		}
	}
	return byAccount, nil
}

func verifiedPlatformOrders(sessions []*model.CustomerSession, byAccount map[string][]*model.Order) *OrderInfo {
	result := &OrderInfo{Orders: []*OrderItem{}}
	seen := make(map[string]bool)
	var verified []*model.Order
	for _, session := range sessions {
		if session == nil || session.AccountID == "" || session.OneID == "" || session.GroupCode != "telegram" {
			continue
		}
		for _, order := range byAccount[session.AccountID] {
			if order == nil || order.TenantID != session.TenantID || order.AccountID != session.AccountID || order.TgID <= 0 ||
				strconv.FormatInt(order.TgID, 10) != session.UserID || seen[order.ID] {
				continue
			}
			seen[order.ID] = true
			verified = append(verified, order)
		}
	}
	sort.Slice(verified, func(i, j int) bool {
		if verified[i].CreateTime == verified[j].CreateTime {
			return verified[i].ID > verified[j].ID
		}
		return verified[i].CreateTime > verified[j].CreateTime
	})
	for _, order := range verified {
		item := platformOrderItem(order)
		result.TotalOrders++
		result.TotalAmount += item.Amount
		result.Orders = append(result.Orders, item)
	}
	if len(result.Orders) > 0 {
		last := result.Orders[0]
		result.LastOrderID, result.LastOrderAt, result.LastOrderAmount = last.OrderID, last.CreatedAt, last.Amount
	}
	return result
}

func customerOrderSessions(customer *model.Customer, sessions []*model.CustomerSession) []*model.CustomerSession {
	if customer == nil {
		return sessions
	}
	filtered := make([]*model.CustomerSession, 0, len(sessions))
	for _, session := range sessions {
		if session != nil && session.OneID == customer.UnifiedID && session.AccountID == customer.SourceAccountID && sourcechannel.GroupMatches(string(session.GroupCode), customer.SourceChannel) && session.TenantID == customer.TenantID {
			filtered = append(filtered, session)
		}
	}
	return filtered
}
