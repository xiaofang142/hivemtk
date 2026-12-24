package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

const personalWechatKeyPrefix = "personal_wx_v2:"

type personalWechatIdentity struct {
	tenantID  uint
	accountID string
	senderID  string
	unifiedID string
	legacyID  string
}

func isPersonalWechatPlatform(platform string) bool {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "personal_wx", "wx_personal", "wechat_personal":
		return true
	}
	return false
}

func messageSourcePlatform(hub *model.MessageHub) string {
	if hub == nil {
		return ""
	}
	if hub.Extra != nil {
		if raw, ok := hub.Extra["source_channel"].(string); ok && strings.TrimSpace(raw) != "" {
			return strings.ToLower(strings.TrimSpace(raw))
		}
	}
	return strings.ToLower(strings.TrimSpace(hub.GroupCode))
}

func personalWechatSessionPlatform(session *model.CustomerSession) (string, bool) {
	if session == nil {
		return "", false
	}
	if isPersonalWechatPlatform(string(session.GroupCode)) {
		return strings.ToLower(strings.TrimSpace(string(session.GroupCode))), true
	}
	if isPersonalWechatKey(strings.TrimSpace(session.OneID)) {
		return "personal_wx", true
	}
	return "", false
}

func isPersonalWechatKey(unifiedID string) bool {
	return strings.HasPrefix(unifiedID, personalWechatKeyPrefix) || strings.HasPrefix(unifiedID, "personal_wx:")
}

func isPersonalWechatClue(clue *model.Clue) bool {
	platform, _, _ := strings.Cut(clue.Account, ":")
	return isPersonalWechatPlatform(clue.SourceChannel) || isPersonalWechatPlatform(platform) || isPersonalWechatKey(strings.TrimSpace(clue.OneID))
}

func personalWechatClueSender(clue *model.Clue) (string, error) {
	var profile model.JSONPayload
	if raw := strings.TrimSpace(clue.UserInfo); raw != "" {
		if err := json.Unmarshal([]byte(raw), &profile); err != nil {
			return "", err
		}
	}
	var senderID string
	if platform, sender, ok := strings.Cut(clue.Account, ":"); ok && isPersonalWechatPlatform(platform) {
		senderID = strings.TrimSpace(sender)
		if senderID == "" {
			return "", ErrChannelIdentityInvalid
		}
	}
	for key, value := range profile {
		if !strings.EqualFold(key, "sender_id") {
			continue
		}
		sender, _ := value.(string)
		sender = strings.TrimSpace(sender)
		if sender == "" || (senderID != "" && sender != senderID) {
			return "", ErrChannelIdentityInvalid
		}
		senderID = sender
	}
	return senderID, nil
}

func validPersonalWechatAccount(accountID string) bool {
	switch strings.ToLower(strings.TrimSpace(accountID)) {
	case "", "0", "default", "unknown":
		return false
	}
	return utf8.RuneCountInString(accountID) <= 64
}

func validatePersonalWechatSource(ctx context.Context, tenantID uint, platform, accountID string) error {
	current, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenantID != current || tenant.IsSystemScope(ctx) {
		return ErrChannelTenantUnresolved
	}
	if !isPersonalWechatPlatform(platform) || !validPersonalWechatAccount(accountID) {
		return ErrChannelIdentityInvalid
	}
	return nil
}

func newPersonalWechatIdentity(ctx context.Context, tenantID uint, platform, accountID, senderID string) (personalWechatIdentity, error) {
	accountID = strings.TrimSpace(accountID)
	senderID = strings.TrimSpace(senderID)
	if err := validatePersonalWechatSource(ctx, tenantID, platform, accountID); err != nil {
		return personalWechatIdentity{}, err
	}
	if senderID == "" {
		return personalWechatIdentity{}, ErrChannelIdentityInvalid
	}
	encoded := fmt.Sprintf("%d:%d:%s%s", tenantID, len(accountID), accountID, senderID)
	digest := sha256.Sum256([]byte(encoded))
	return personalWechatIdentity{
		tenantID: tenantID, accountID: accountID, senderID: senderID,
		unifiedID: personalWechatKeyPrefix + base64.RawURLEncoding.EncodeToString(digest[:]),
		legacyID:  model.GenerateCustomerUnifiedID(&model.Customer{PersonalWXOpenID: senderID}),
	}, nil
}

func (identity personalWechatIdentity) matches(customer *model.Customer) bool {
	return customer != nil && customer.TenantID == identity.tenantID && isPersonalWechatPlatform(customer.SourceChannel) &&
		strings.TrimSpace(customer.SourceAccountID) == identity.accountID &&
		(customer.PersonalWXOpenID == "" || strings.TrimSpace(customer.PersonalWXOpenID) == identity.senderID) &&
		(customer.UnifiedID == identity.unifiedID || customer.UnifiedID == identity.legacyID)
}

func (identity personalWechatIdentity) ownsHistory(ctx context.Context, customers repository.CustomerRepository, customer *model.Customer) (bool, error) {
	if !identity.matches(customer) {
		return false, nil
	}
	if customer.UnifiedID == identity.unifiedID {
		return true, nil
	}
	if customers == nil {
		return false, nil
	}
	current, err := customers.GetByUnifiedID(ctx, identity.unifiedID)
	return current == nil && err == nil, err
}

func personalWechatSessionIdentity(ctx context.Context, sessions []*model.CustomerSession) (*personalWechatIdentity, error) {
	var identity *personalWechatIdentity
	for index, session := range sessions {
		platform, personal := personalWechatSessionPlatform(session)
		if !personal {
			if identity != nil {
				return nil, ErrChannelIdentityInvalid
			}
			continue
		}
		if index == 0 {
			first, err := newPersonalWechatIdentity(ctx, session.TenantID, platform, session.AccountID, session.UserID)
			if err != nil {
				return nil, err
			}
			identity = &first
		} else if identity == nil || session.TenantID != identity.tenantID || strings.TrimSpace(session.AccountID) != identity.accountID || strings.TrimSpace(session.UserID) != identity.senderID {
			return nil, ErrChannelIdentityInvalid
		}
	}
	return identity, nil
}

func (identity personalWechatIdentity) find(ctx context.Context, customers repository.CustomerRepository) (*model.Customer, error) {
	customer, err := customers.GetByUnifiedID(ctx, identity.unifiedID)
	if err != nil {
		return nil, err
	}
	if customer != nil {
		if !identity.matches(customer) {
			return nil, ErrChannelIdentityInvalid
		}
		return customer, nil
	}
	legacy, err := customers.GetByUnifiedID(ctx, identity.legacyID)
	if err != nil || !identity.matches(legacy) {
		return nil, err
	}
	return legacy, nil
}

func (identity personalWechatIdentity) bind(customer *model.Customer) {
	customer.TenantID = identity.tenantID
	customer.SourceAccountID = identity.accountID
	customer.UnifiedID = identity.unifiedID
	if utf8.RuneCountInString(identity.senderID) <= 64 {
		customer.PersonalWXOpenID = identity.senderID
	}
}

func resolvePersonalWechatCustomer(ctx context.Context, customers repository.CustomerRepository, candidate *model.Customer, senderID string) (*model.Customer, bool, error) {
	identity, err := newPersonalWechatIdentity(ctx, candidate.TenantID, candidate.SourceChannel, candidate.SourceAccountID, senderID)
	if err != nil {
		return nil, false, err
	}
	if existing, err := identity.find(ctx, customers); err != nil || existing != nil {
		return existing, false, err
	}
	identity.bind(candidate)
	if err := customers.Create(ctx, candidate); err != nil {
		if repository.IsDuplicateKeyErr(err) {
			existing, lookupErr := identity.find(ctx, customers)
			if lookupErr != nil || existing != nil {
				return existing, false, lookupErr
			}
		}
		return nil, false, err
	}
	return candidate, true, nil
}
