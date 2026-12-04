package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"hivemtk-user/internal/model"
)

type CustomerProfileItem struct {
	ID           string   `json:"id"`
	UnifiedID    string   `json:"unified_id"`
	Name         string   `json:"name"`
	Phone        string   `json:"phone"`
	Email        string   `json:"email"`
	Tags         []string `json:"tags"`
	RFMScore     int      `json:"rfm_score"`
	ChurnRisk    string   `json:"churn_risk"`
	Platforms    []string `json:"platforms"`
	SessionCount int      `json:"session_count"`
	MessageCount int      `json:"message_count"`
	LastActiveAt string   `json:"last_active_at"`
	CreatedAt    string   `json:"created_at"`
	Status       string   `json:"status"`
}

func (s *Customer360Service) ListCustomerProfiles(ctx context.Context, page, pageSize int, keyword string) ([]*CustomerProfileItem, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	customers, total, err := s.customerRepo.List(ctx, page, pageSize, strings.TrimSpace(keyword))
	if err != nil {
		return nil, 0, err
	}

	sessionsByCustomer := s.batchResolveSessions(ctx, customers)

	now := time.Now()
	items := make([]*CustomerProfileItem, 0, len(customers))
	for _, c := range customers {
		item := &CustomerProfileItem{
			ID:        c.ID,
			UnifiedID: c.UnifiedID,
			Phone:     c.Phone,
			Email:     c.Email,
			Tags:      parseCustomerTags(c.Tags),
			RFMScore:  c.RFMScore,
			ChurnRisk: c.ChurnRisk,
			Platforms: []string{},
			CreatedAt: c.CreatedAt.Format("2006-01-02 15:04:05"),
			Status:    "new",
		}

		sessions := sessionsByCustomer[c.ID]
		item.SessionCount = len(sessions)
		var lastActive time.Time
		platformSeen := map[string]struct{}{}
		for _, sess := range sessions {
			item.MessageCount += sess.MessageCount
			if item.Name == "" && strings.TrimSpace(sess.UserName) != "" {
				item.Name = sess.UserName
			}
			if p := string(sess.Platform); p != "" {
				if _, ok := platformSeen[p]; !ok {
					platformSeen[p] = struct{}{}
					item.Platforms = append(item.Platforms, p)
				}
			}
			ts := sess.CreatedAt
			if sess.LastMessageAt != nil && sess.LastMessageAt.After(ts) {
				ts = *sess.LastMessageAt
			}
			if ts.After(lastActive) {
				lastActive = ts
			}
		}

		if !lastActive.IsZero() {
			item.LastActiveAt = lastActive.Format("2006-01-02 15:04:05")
			switch days := now.Sub(lastActive).Hours() / 24; {
			case days <= 7:
				item.Status = "active"
			case days <= 30:
				item.Status = "idle"
			default:
				item.Status = "inactive"
			}
		}

		if item.Name == "" {
			item.Name = fallbackCustomerName(c)
		}
		items = append(items, item)
	}
	return items, total, nil
}

func customerSessionKeys(c *model.Customer) (userIDs []string, oneIDs []string) {
	if c == nil {
		return nil, nil
	}
	if c.UnifiedID != "" {
		oneIDs = append(oneIDs, c.UnifiedID)
		userIDs = append(userIDs, c.UnifiedID)
		if idx := strings.LastIndex(c.UnifiedID, ":"); idx >= 0 && idx+1 < len(c.UnifiedID) {
			tail := c.UnifiedID[idx+1:]
			oneIDs = append(oneIDs, tail)
			userIDs = append(userIDs, tail)
		}
	}
	for _, v := range []string{c.Phone, c.Email, c.WechatOpenID, c.DouyinOpenID, c.XiaohongshuID} {
		if v != "" {
			userIDs = append(userIDs, v)
		}
	}
	return userIDs, oneIDs
}

func (s *Customer360Service) batchResolveSessions(ctx context.Context, customers []*model.Customer) map[string][]*model.CustomerSession {
	result := make(map[string][]*model.CustomerSession, len(customers))
	if len(customers) == 0 {
		return result
	}
	allUserIDs := make([]string, 0, len(customers)*2)
	allOneIDs := make([]string, 0, len(customers))
	ownerByUserID := map[string]string{}
	ownerByOneID := map[string]string{}
	for _, c := range customers {
		userIDs, oneIDs := customerSessionKeys(c)
		for _, k := range userIDs {
			if _, exists := ownerByUserID[k]; !exists {
				ownerByUserID[k] = c.ID
				allUserIDs = append(allUserIDs, k)
			}
		}
		for _, k := range oneIDs {
			if _, exists := ownerByOneID[k]; !exists {
				ownerByOneID[k] = c.ID
				allOneIDs = append(allOneIDs, k)
			}
		}
	}

	seen := map[string]map[uint]struct{}{}
	attach := func(customerID string, sess *model.CustomerSession) {
		if customerID == "" || sess == nil {
			return
		}
		if seen[customerID] == nil {
			seen[customerID] = map[uint]struct{}{}
		}
		if _, dup := seen[customerID][sess.ID]; dup {
			return
		}
		seen[customerID][sess.ID] = struct{}{}
		result[customerID] = append(result[customerID], sess)
	}

	if byOne, err := s.sessionRepo.ListByOneIDsBatch(ctx, allOneIDs); err == nil {
		for key, list := range byOne {
			for _, sess := range list {
				attach(ownerByOneID[key], sess)
			}
		}
	}
	if byUser, err := s.sessionRepo.ListByUserIDsBatch(ctx, allUserIDs); err == nil {
		for key, list := range byUser {
			for _, sess := range list {
				attach(ownerByUserID[key], sess)
			}
		}
	}
	return result
}

func parseCustomerTags(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err == nil {
		out := make([]string, 0, len(tags))
		for _, t := range tags {
			if t = strings.TrimSpace(t); t != "" {
				out = append(out, t)
			}
		}
		return out
	}
	out := []string{}
	for _, t := range strings.Split(raw, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func fallbackCustomerName(c *model.Customer) string {
	switch {
	case c.Phone != "":
		return c.Phone
	case c.Email != "":
		return c.Email
	case c.UnifiedID != "":
		return c.UnifiedID
	default:
		return c.ID
	}
}
