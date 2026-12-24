package repository

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

const supplyChainRawAccountExtraKey = "supply_chain_raw_account_id"

func supplyChainAccountNamespace(hub *model.MessageHub) string {
	if hub == nil || hub.Extra == nil {
		return ""
	}
	namespace, _ := hub.Extra["account_namespace"].(string)
	return strings.ToLower(strings.TrimSpace(namespace))
}

func canonicalSupplyChainAccountID(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	platform string,
	namespace string,
	rawAccountID string,
) (string, bool, error) {
	rawAccountID = strings.TrimSpace(rawAccountID)
	if rawAccountID == "" || rawAccountID == "default" {
		return "", false, nil
	}
	if strings.ToLower(strings.TrimSpace(namespace)) != "platform" {
		return rawAccountID, true, nil
	}
	parsed, err := strconv.ParseUint(rawAccountID, 10, 32)
	if err != nil || parsed == 0 {
		return "", false, nil
	}
	canonical, err := (&platformChannelAccountRepo{db: database}).
		ChannelAccountIDFor(ctx, platform, uint(parsed))
	if errors.Is(err, ErrPlatformAccountUnmapped) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if canonical == 0 {
		return "", false, nil
	}
	return strconv.FormatUint(uint64(canonical), 10), true, nil
}

func (r *MessageHubRepository) SupplyChainCanonicalAccountID(
	ctx context.Context,
	tenantID uint,
	platform string,
	namespace string,
	rawAccountID string,
) (string, bool, error) {
	if r == nil || r.db == nil {
		return "", false, nil
	}
	return canonicalSupplyChainAccountID(ctx, r.db, tenantID, platform, namespace, rawAccountID)
}

func canonicalizeSupplyChainMessageHub(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	message *model.MessageHub,
) (*model.MessageHub, bool, error) {
	if message == nil {
		return nil, false, nil
	}
	rawAccountID := strings.TrimSpace(message.AccountID)
	if rawAccountID == "" || rawAccountID == "default" {
		return nil, false, nil
	}
	canonical, valid, err := canonicalSupplyChainAccountID(
		ctx, database, tenantID, message.GroupCode, supplyChainAccountNamespace(message), rawAccountID,
	)
	if err != nil || !valid {
		return nil, false, err
	}
	if canonical == rawAccountID && supplyChainAccountNamespace(message) != "platform" {
		copied := *message
		return &copied, true, nil
	}
	copied := *message
	extra := model.JSONMap{}
	for key, value := range message.Extra {
		extra[key] = value
	}
	extra[supplyChainRawAccountExtraKey] = rawAccountID
	extra["account_namespace"] = "channel"
	copied.Extra = extra
	copied.AccountID = canonical
	return &copied, true, nil
}

func supplyChainMessageQueryAccountID(message *model.MessageHub) string {
	if message == nil {
		return ""
	}
	if message.Extra != nil {
		if raw, ok := message.Extra[supplyChainRawAccountExtraKey].(string); ok && strings.TrimSpace(raw) != "" {
			return strings.TrimSpace(raw)
		}
	}
	return strings.TrimSpace(message.AccountID)
}

func (repository *supplyChainTaskRepository) canonicalizeMessages(
	ctx context.Context,
	tenantID uint,
	messages []model.MessageHub,
) ([]model.MessageHub, error) {
	canonicalMessages := make([]model.MessageHub, 0, len(messages))
	for index := range messages {
		canonical, valid, err := canonicalizeSupplyChainMessageHub(ctx, repository.db, tenantID, &messages[index])
		if err != nil {
			return nil, err
		}
		if !valid {
			return nil, ErrSupplyChainContextUnavailable
		}
		canonicalMessages = append(canonicalMessages, *canonical)
	}
	return canonicalMessages, nil
}
