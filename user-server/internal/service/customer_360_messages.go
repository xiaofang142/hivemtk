package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

var ErrCustomerMessageQuery = errors.New("消息来源或翻页位置无效")

type CustomerMessageQuery struct {
	SourceKey       string
	SourceAccountID string
	AccountID       string
	SessionID       string
	MessageID       string
	AuthorID        string
	Cursor          string
	LocateOrigin    bool
	Limit           int
}

type CustomerMessageSource struct {
	SourceKey            string `json:"source_key"`
	SourceAccountID      string `json:"source_account_id"`
	SourceChannel        string `json:"source_channel"`
	SourceConversationID string `json:"source_conversation_id"`
	SourceMessageID      string `json:"source_message_id"`
	UnifiedID            string `json:"unified_id"`
	FirstTouchAt         string `json:"first_touch_at,omitempty"`
	LastTouchAt          string `json:"last_touch_at,omitempty"`
	Verified             bool   `json:"verified"`
}

type CustomerMessagePage struct {
	Sources          []CustomerMessageSource `json:"sources"`
	SourceKey        string                  `json:"source_key"`
	MessageHistory   []*MessageHistoryItem   `json:"message_history"`
	LocatedMessageID string                  `json:"located_message_id"`
	NextCursor       string                  `json:"next_cursor"`
	Total            int64                   `json:"total"`
}

type customerMessageCursor struct {
	SourceKey string
	Position  repository.CustomerMessagePosition
}

func (s *Customer360Service) verifiedMessageOrigin(ctx context.Context, customer *model.Customer) (*model.MessageHub, error) {
	if customer == nil || s.hubRepo == nil || strings.TrimSpace(customer.SourceChannel) == "" ||
		strings.TrimSpace(customer.SourceAccountID) == "" || strings.TrimSpace(customer.SourceConversationID) == "" ||
		strings.TrimSpace(customer.SourceMessageID) == "" || strings.TrimSpace(customer.UnifiedID) == "" {
		return nil, nil
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || customer.TenantID != tenantID {
		return nil, errCustomer360TenantRequired
	}
	origin, err := s.hubRepo.GetByMessageIdentity(ctx, &model.MessageHub{
		GroupCode: customer.SourceChannel, AccountID: customer.SourceAccountID, ConversationID: customer.SourceConversationID,
		Direction: "inbound", MsgID: customer.SourceMessageID,
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if origin == nil {
		return nil, nil
	}
	sender := strings.TrimSpace(origin.SenderID)
	if sender == "" || inboxHubIsSelf(origin, inboxHubSenderType(origin)) ||
		(origin.IsGroup && (strings.TrimSpace(origin.GroupID) == "" || sender == origin.GroupID || sender == origin.ConversationID || sender == strings.TrimSpace(origin.SenderName))) {
		return nil, nil
	}
	originPlatform := messageSourcePlatform(origin)
	if isPersonalWechatPlatform(originPlatform) || isPersonalWechatPlatform(customer.SourceChannel) {
		identity, err := newPersonalWechatIdentity(ctx, origin.TenantID, originPlatform, origin.AccountID, origin.SenderID)
		if err != nil {
			return nil, nil
		}
		if owns, err := identity.ownsHistory(ctx, s.customerRepo, customer); err != nil || !owns {
			return nil, err
		}
	} else if !customerMessageOriginOwned(customer, origin, sender) {
		return nil, nil
	}
	return origin, nil
}

func customerMessageSource(customer *model.Customer) CustomerMessageSource {
	identity, _ := json.Marshal([]string{customer.ID, customer.UnifiedID, customer.SourceChannel, customer.SourceAccountID, customer.SourceConversationID, customer.SourceMessageID})
	key := sha256.Sum256(identity)
	source := CustomerMessageSource{
		SourceKey: base64.RawURLEncoding.EncodeToString(key[:]), UnifiedID: customer.UnifiedID,
		SourceChannel: customer.SourceChannel, SourceAccountID: customer.SourceAccountID,
		SourceMessageID: customer.SourceMessageID, SourceConversationID: customer.SourceConversationID,
	}
	if customer.FirstTouchAt != nil {
		source.FirstTouchAt = customer.FirstTouchAt.Format(time.DateTime)
	}
	if customer.LastTouchAt != nil {
		source.LastTouchAt = customer.LastTouchAt.Format(time.DateTime)
	}
	return source
}

func visibleMessageSessions(sessions []*model.CustomerSession, scope SessionScope) []*model.CustomerSession {
	visible := make([]*model.CustomerSession, 0, len(sessions))
	for _, session := range sessions {
		if session != nil && sessionVisible(session, scope) {
			visible = append(visible, session)
		}
	}
	return visible
}

func customerSourceSessions(customer *model.Customer, sessions []*model.CustomerSession) []*model.CustomerSession {
	if customer == nil {
		return sessions
	}
	merged := customer.CRMProjected || customer.CRMOrigins != "" && customer.CRMOrigins != "[]"
	filtered := make([]*model.CustomerSession, 0, len(sessions))
	for _, session := range sessions {
		if session == nil || customer.UnifiedID == "" || session.OneID != "" && session.OneID != customer.UnifiedID ||
			session.TenantID != 0 && session.TenantID != customer.TenantID ||
			customer.SourceChannel != "" && normalizeServiceGroupCode(string(session.GroupCode)) != normalizeServiceGroupCode(customer.SourceChannel) ||
			merged && (customer.SourceAccountID == "" || customer.SourceChannel == "" || session.UserID == "") ||
			customer.SourceAccountID != "" && session.AccountID != customer.SourceAccountID && (session.AccountID != "" || merged) {
			continue
		}
		filtered = append(filtered, session)
	}
	return filtered
}

func normalizeCustomerMessageQuery(query CustomerMessageQuery) (CustomerMessageQuery, error) {
	query.SourceKey = strings.TrimSpace(query.SourceKey)
	query.SourceAccountID = strings.TrimSpace(query.SourceAccountID)
	query.AccountID = strings.TrimSpace(query.AccountID)
	if query.SourceAccountID == "" {
		query.SourceAccountID = query.AccountID
	}
	if query.AccountID == "" {
		query.AccountID = query.SourceAccountID
	}
	query.SessionID = strings.TrimSpace(query.SessionID)
	query.MessageID = strings.TrimSpace(query.MessageID)
	query.AuthorID = strings.TrimSpace(query.AuthorID)
	query.Cursor = strings.TrimSpace(query.Cursor)
	if strings.HasPrefix(query.MessageID, "manual:") || strings.EqualFold(query.SessionID, "manual") {
		query.SessionID = ""
		query.MessageID = ""
		query.AuthorID = ""
	}
	if query.MessageID != "" && query.Cursor != "" {
		return CustomerMessageQuery{}, ErrCustomerMessageQuery
	}
	if query.MessageID != "" && query.LocateOrigin {
		return CustomerMessageQuery{}, ErrCustomerMessageQuery
	}
	return query, nil
}

func (s *Customer360Service) GetCustomerMessages(ctx context.Context, id string, actor SessionScope, query CustomerMessageQuery) (*CustomerMessagePage, error) {
	if actor.UserID == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	query, err := normalizeCustomerMessageQuery(query)
	if err != nil {
		return nil, err
	}
	customer, err := s.customerRecordByKey(ctx, id)
	if err != nil {
		return nil, err
	}
	if customer != nil {
		scope, err := s.customerPermissions().Resolve(ctx, actor.UserID)
		if err != nil {
			return nil, err
		}
		return s.customerOriginMessages(ctx, customer, scope, query)
	}
	sessions, err := s.sessionRepo.GetByUserID(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, ErrCustomerNotFound
	}
	if err = assertSessionsVisible(sessions, actor); err != nil {
		return nil, err
	}
	sessions = visibleMessageSessions(sessions, actor)
	if record := s.resolveCustomerForSessions(ctx, sessions); record != nil {
		scope, err := s.customerPermissions().Resolve(ctx, actor.UserID)
		if err != nil {
			return nil, err
		}
		return s.customerOriginMessages(ctx, record, scope, query)
	}
	if query.SourceKey != "" || query.SourceAccountID != "" || query.LocateOrigin ||
		query.SessionID != "" || query.MessageID != "" || query.AuthorID != "" {
		return nil, ErrCRMCustomerForbidden
	}
	return s.readCustomerMessagePage(ctx, sessions, nil, nil, "", query)
}

func (s *Customer360Service) GetCustomerCommunications(ctx context.Context, id string, scope CustomerDataScope, query CustomerMessageQuery) (*CustomerMessagePage, error) {
	query, err := normalizeCustomerMessageQuery(query)
	if err != nil {
		return nil, err
	}
	customer, err := s.customerRecordByKey(ctx, id)
	if err != nil {
		return nil, err
	}
	if customer == nil {
		return nil, ErrCustomerNotFound
	}
	return s.customerOriginMessages(ctx, customer, scope, query)
}

type customerMessageOriginCandidate struct {
	origin   model.Customer
	verified *model.MessageHub
	source   CustomerMessageSource
}

func emptyLocateCustomerMessagePage(sources []CustomerMessageSource, sourceKey string) *CustomerMessagePage {
	return &CustomerMessagePage{
		Sources: sources, SourceKey: sourceKey, MessageHistory: []*MessageHistoryItem{}, Total: 0,
	}
}

func (s *Customer360Service) customerOriginMessages(ctx context.Context, customer *model.Customer, scope CustomerDataScope, query CustomerMessageQuery) (*CustomerMessagePage, error) {
	query, err := normalizeCustomerMessageQuery(query)
	if err != nil {
		return nil, err
	}
	if scope.UserID == 0 || tenant.IsSystemScope(ctx) || customer.MergedIntoID != "" {
		return nil, ErrCRMCustomerForbidden
	}
	origins, err := repository.CRMCustomerOrigins(ctx, customer)
	if err != nil {
		return nil, err
	}
	sources := make([]CustomerMessageSource, 0, len(origins))
	permission := &CustomerPermissionService{}
	accountRefs := crmSearchAccountRefs(scope, query.SourceAccountID)
	candidates := make([]customerMessageOriginCandidate, 0, len(origins))
	for i := range origins {
		origin := origins[i]
		if !permission.CanAccess(scope, &origin) {
			continue
		}
		source := customerMessageSource(&origin)
		message, err := s.verifiedMessageOrigin(ctx, &origin)
		if err != nil {
			return nil, err
		}
		source.Verified = message != nil
		sources = append(sources, source)
		candidates = append(candidates, customerMessageOriginCandidate{origin: origin, verified: message, source: source})
	}
	if len(candidates) == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	matchesSourceFilter := func(candidate customerMessageOriginCandidate) bool {
		if query.SourceKey != "" && candidate.source.SourceKey != query.SourceKey {
			return false
		}
		return len(accountRefs) == 0 || containsCRMString(accountRefs, candidate.origin.SourceAccountID)
	}
	if query.MessageID != "" || query.SessionID != "" || query.AuthorID != "" {
		return s.locateCustomerOriginMessage(ctx, origins, sources, candidates, accountRefs, matchesSourceFilter, query)
	}
	var selected *customerMessageOriginCandidate
	var anchor *model.MessageHub
	var key string
	for i := range candidates {
		candidate := &candidates[i]
		if !matchesSourceFilter(*candidate) {
			continue
		}
		if selected != nil {
			if query.SourceKey == "" && query.SourceAccountID != "" {
				return nil, ErrCustomerMessageQuery
			}
			continue
		}
		selected, anchor, key = candidate, candidate.verified, candidate.source.SourceKey
	}
	if selected == nil {
		return nil, ErrCRMCustomerForbidden
	}
	sessions, err := s.sourceMessageSessions(ctx, origins[0].UnifiedID, &selected.origin, anchor, len(origins) > 1)
	if err != nil {
		return nil, err
	}
	target := anchor
	if !query.LocateOrigin {
		target = nil
	}
	page, err := s.readCustomerMessagePage(ctx, sessions, anchor, target, key, query)
	if err != nil {
		return nil, err
	}
	page.Sources = sources
	return page, nil
}

func (s *Customer360Service) locateCustomerOriginMessage(
	ctx context.Context,
	origins []model.Customer,
	sources []CustomerMessageSource,
	candidates []customerMessageOriginCandidate,
	accountRefs []string,
	matchesSourceFilter func(customerMessageOriginCandidate) bool,
	query CustomerMessageQuery,
) (*CustomerMessagePage, error) {
	var matchedCandidate *customerMessageOriginCandidate
	var matchedTarget *model.MessageHub
	var filteredCandidate *customerMessageOriginCandidate
	for i := range candidates {
		candidate := &candidates[i]
		if !matchesSourceFilter(*candidate) {
			continue
		}
		if filteredCandidate == nil {
			filteredCandidate = candidate
		}
		if candidate.verified == nil {
			continue
		}
		if query.SessionID != "" && candidate.verified.ConversationID != query.SessionID {
			continue
		}
		target, err := s.hubRepo.FindCustomerConversationMessage(ctx, candidate.verified, query.MessageID)
		if err != nil {
			return nil, err
		}
		if target == nil {
			continue
		}
		if len(accountRefs) != 0 && !containsCRMString(accountRefs, target.AccountID) {
			continue
		}
		if query.SessionID != "" && target.ConversationID != query.SessionID {
			continue
		}
		if query.AuthorID != "" && target.SenderID != query.AuthorID {
			continue
		}
		if matchedTarget != nil && matchedTarget.ID != target.ID {
			return emptyLocateCustomerMessagePage(sources, ""), nil
		}
		matchedCandidate, matchedTarget = candidate, target
	}
	if matchedCandidate == nil || matchedTarget == nil {
		sourceKey := ""
		if filteredCandidate != nil {
			sourceKey = filteredCandidate.source.SourceKey
		}
		return emptyLocateCustomerMessagePage(sources, sourceKey), nil
	}
	sessions, err := s.sourceMessageSessions(ctx, origins[0].UnifiedID, &matchedCandidate.origin, matchedCandidate.verified, len(origins) > 1)
	if err != nil {
		return nil, err
	}
	page, err := s.readCustomerMessagePage(ctx, sessions, matchedCandidate.verified, matchedTarget, matchedCandidate.source.SourceKey, query)
	if err != nil {
		return nil, err
	}
	page.Sources = sources
	return page, nil
}

func (s *Customer360Service) sourceMessageSessions(ctx context.Context, primaryID string, source *model.Customer, anchor *model.MessageHub, merged bool) ([]*model.CustomerSession, error) {
	if source.UnifiedID == "" || anchor != nil && anchor.IsGroup || merged && anchor == nil {
		return nil, nil
	}
	identities := []string{source.UnifiedID}
	if primaryID != "" && primaryID != source.UnifiedID {
		identities = append(identities, primaryID)
	}
	byIdentity, err := s.sessionRepo.ListByOneIDsBatch(ctx, identities)
	if err != nil {
		return nil, err
	}
	bound := *source
	bound.CRMProjected = merged
	var sessions []*model.CustomerSession
	for _, id := range identities {
		bound.UnifiedID = id
		sessions = append(sessions, customerSourceSessions(&bound, byIdentity[id])...)
	}
	return sessions, nil
}

func customerMessageBoundary(query CustomerMessageQuery, sourceKey string, origin, target *model.MessageHub) (*repository.CustomerMessagePosition, error) {
	if query.LocateOrigin || query.MessageID != "" {
		if query.Cursor != "" {
			return nil, ErrCustomerMessageQuery
		}
		anchor := target
		if anchor == nil {
			anchor = origin
		}
		if anchor == nil {
			return nil, ErrCustomerMessageQuery
		}
		position := &repository.CustomerMessagePosition{OccurredAt: anchor.SentAt, Channel: true, RowID: anchor.ID}
		if anchor.OccurredAt != nil {
			position.OccurredAt = *anchor.OccurredAt
		} else if position.OccurredAt.IsZero() {
			position.OccurredAt = anchor.CreatedAt
		}
		if anchor.ClientSeq != nil {
			position.Sequence = *anchor.ClientSeq
		}
		return position, nil
	}
	if query.Cursor == "" {
		return nil, nil
	}
	if len(query.Cursor) > 512 {
		return nil, ErrCustomerMessageQuery
	}
	var cursor customerMessageCursor
	raw, err := base64.RawURLEncoding.DecodeString(query.Cursor)
	if err != nil || json.Unmarshal(raw, &cursor) != nil || sourceKey != cursor.SourceKey || cursor.Position.OccurredAt.IsZero() || cursor.Position.RowID == 0 {
		return nil, ErrCustomerMessageQuery
	}
	return &cursor.Position, nil
}

func (s *Customer360Service) readCustomerMessagePage(ctx context.Context, sessions []*model.CustomerSession, origin, target *model.MessageHub, key string, query CustomerMessageQuery) (*CustomerMessagePage, error) {
	boundary, err := customerMessageBoundary(query, key, origin, target)
	if err != nil {
		return nil, err
	}
	limit := query.Limit
	if limit < 1 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	locating := query.LocateOrigin || query.MessageID != ""
	page := &CustomerMessagePage{MessageHistory: []*MessageHistoryItem{}, Sources: []CustomerMessageSource{}, SourceKey: key}
	window := repository.CustomerMessageWindow{Origin: origin, Before: boundary, Inclusive: locating, Limit: limit + 1}
	bySession := make(map[string]*model.CustomerSession, len(sessions))
	for _, session := range sessions {
		if session.SessionID == "" || origin != nil && (origin.IsGroup || session.UserID != "" && session.UserID != origin.SenderID) {
			continue
		}
		bySession[session.SessionID] = session
		window.SessionIDs = append(window.SessionIDs, session.SessionID)
	}
	if origin == nil && len(window.SessionIDs) == 0 {
		return page, nil
	}
	rows, total, err := s.messageRepo.CustomerMessagePage(ctx, window)
	if err != nil {
		return nil, err
	}
	page.Total = total
	if len(rows) > limit {
		rows = rows[:limit]
		encoded, err := json.Marshal(customerMessageCursor{SourceKey: key, Position: rows[limit-1].CustomerMessagePosition})
		if err != nil {
			return nil, err
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(encoded)
	}
	if origin != nil {
		if err = s.resolveCustomerQuoteAuthors(ctx, origin, rows); err != nil {
			return nil, err
		}
	}
	for _, row := range rows {
		item := &MessageHistoryItem{
			ID: fmt.Sprintf("session:%d", row.RowID), SessionID: row.SessionID, Direction: row.Direction,
			SenderType: row.SenderType, SenderID: row.SenderID, SenderName: row.SenderName,
			Content: row.Content, ContentType: row.ContentType, CreatedAt: row.OccurredAt.Format(time.DateTime), AIConfidence: row.AIConfidence,
			ReplyToEventID: row.ReplyToEventID, ReplyToSeq: row.ReplyToSeq, QuoteAuthorID: row.QuoteAuthorID, QuoteAuthorName: row.QuoteAuthorName,
		}
		if row.Channel {
			item.ID, item.IsOrigin = fmt.Sprintf("hub:%d", row.RowID), origin != nil && row.RowID == origin.ID
			if target != nil && row.RowID == target.ID {
				item.IsTarget = true
				page.LocatedMessageID = item.ID
			}
			item.GroupCode, item.AccountID, item.ConversationID = origin.GroupCode, origin.AccountID, origin.ConversationID
			item.MessageID, item.IsGroup, item.GroupID = row.MessageID, origin.IsGroup, origin.GroupID
			if row.Direction == "outbound" && sessionMessageDirection(item.SenderType) == "inbound" {
				item.SenderType = "agent"
			}
		} else if session := bySession[row.SessionID]; session != nil {
			item.GroupCode, item.AccountID = string(session.GroupCode), session.AccountID
		}
		page.MessageHistory = append(page.MessageHistory, item)
	}
	return page, nil
}

func (s *Customer360Service) resolveCustomerQuoteAuthors(ctx context.Context, origin *model.MessageHub, rows []repository.CustomerMessageRow) error {
	var events []string
	var sequences []int64
	for _, row := range rows {
		if row.ReplyToEventID != "" {
			events = append(events, row.ReplyToEventID)
		} else if row.ReplyToSeq > 0 {
			sequences = append(sequences, row.ReplyToSeq)
		}
	}
	authors, err := s.hubRepo.CustomerQuoteAuthors(ctx, origin, events, sequences)
	if err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if row.ReplyToEventID == "" && row.ReplyToSeq <= 0 {
			continue
		}
		var match *model.MessageHub
		for j := range authors {
			author := &authors[j]
			if row.ReplyToEventID != "" {
				if author.MsgID != row.ReplyToEventID {
					continue
				}
			} else if author.ClientSeq == nil || *author.ClientSeq != row.ReplyToSeq || author.InstallationID != row.InstallationID {
				continue
			}
			if match != nil {
				match = nil
				break
			}
			match = author
		}
		if match != nil {
			row.QuoteAuthorID, row.QuoteAuthorName = match.SenderID, match.SenderName
		}
	}
	return nil
}

func customerMessageHistory(sessions []*model.CustomerSession, messageMap map[string][]*model.SessionMessage) []*MessageHistoryItem {
	history := make([]*MessageHistoryItem, 0)
	for _, session := range sessions {
		for _, message := range messageMap[session.SessionID] {
			if message.IsInternal {
				continue
			}
			history = append(history, &MessageHistoryItem{
				ID: fmt.Sprintf("session:%d", message.ID), SessionID: message.SessionID, GroupCode: string(session.GroupCode), AccountID: session.AccountID,
				Content: message.Content, Direction: sessionMessageDirection(message.SenderType), SenderID: message.SenderID,
				SenderType: message.SenderType, SenderName: message.SenderName, ContentType: string(message.ContentType),
				CreatedAt: message.CreatedAt.Format(time.DateTime), AIConfidence: message.AIConfidence,
			})
		}
	}
	sort.SliceStable(history, func(i, j int) bool { return history[i].CreatedAt > history[j].CreatedAt })
	return history
}

func customerMessageOriginOwned(customer *model.Customer, origin *model.MessageHub, sender string) bool {
	if customer == nil || origin == nil {
		return false
	}
	if leadMiningUnifiedIDFor(origin.GroupCode, origin.AccountID, sender) == customer.UnifiedID {
		return true
	}
	if strings.TrimSpace(customer.SourceChannel) == "" {
		return false
	}
	if normalizeServiceGroupCode(customer.SourceChannel) != normalizeServiceGroupCode(origin.GroupCode) {
		return false
	}
	return leadMiningUnifiedIDFor(customer.SourceChannel, origin.AccountID, sender) == customer.UnifiedID
}
