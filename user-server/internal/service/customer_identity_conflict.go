package service

import (
	"context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type IdentityConflict struct {
	IdentityType  string             `json:"identity_type"`
	IdentityValue string             `json:"identity_value"`
	CustomerIDs   []string           `json:"customer_ids"`
	Customers     []ConflictCustomer `json:"customers"`
	MatchScore    float64            `json:"match_score"`
}

type ConflictCustomer struct {
	ID        string `json:"id"`
	UnifiedID string `json:"unified_id"`
	Phone     string `json:"phone"`
	Email     string `json:"email"`
	CreatedAt string `json:"created_at"`
}

func DetectIdentityConflicts(ctx context.Context, repo repository.CustomerRepository, page, pageSize int) ([]*IdentityConflict, int64) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}

	const fetchPageSize = 500
	all := make([]*model.Customer, 0, fetchPageSize*2)
	for offset := 0; ; offset += fetchPageSize {
		batch, _, err := repo.List(ctx, offset+1, fetchPageSize, "")
		if err != nil {
			logger.Warnf("[OneID conflict] 拉取客户失败 offset=%d: %v", offset, err)
			break
		}
		if len(batch) == 0 {
			break
		}
		all = append(all, batch...)
		if len(batch) < fetchPageSize {
			break
		}
	}
	if len(all) == 0 {
		return []*IdentityConflict{}, 0
	}

	phoneMap := map[string][]*model.Customer{}
	emailMap := map[string][]*model.Customer{}
	wechatMap := map[string][]*model.Customer{}
	douyinMap := map[string][]*model.Customer{}
	xhsMap := map[string][]*model.Customer{}

	add := func(m map[string][]*model.Customer, key string, c *model.Customer) {
		if key == "" {
			return
		}
		m[key] = append(m[key], c)
	}
	for _, c := range all {
		add(phoneMap, c.Phone, c)
		add(emailMap, c.Email, c)
		add(wechatMap, c.WechatOpenID, c)
		add(douyinMap, c.DouyinOpenID, c)
		add(xhsMap, c.XiaohongshuID, c)
	}

	var conflicts []*IdentityConflict
	collect := func(m map[string][]*model.Customer, idType string) {
		for val, owners := range m {
			if len(owners) < 2 {
				continue
			}
			ids := make([]string, 0, len(owners))
			summary := make([]ConflictCustomer, 0, len(owners))
			seen := map[string]bool{}
			for _, o := range owners {
				if seen[o.ID] {
					continue
				}
				seen[o.ID] = true
				ids = append(ids, o.ID)
				summary = append(summary, ConflictCustomer{
					ID:        o.ID,
					UnifiedID: o.UnifiedID,
					Phone:     o.Phone,
					Email:     o.Email,
					CreatedAt: o.CreatedAt.Format("2006-01-02 15:04:05"),
				})
			}
			if len(ids) < 2 {
				continue
			}
			conflicts = append(conflicts, &IdentityConflict{
				IdentityType:  idType,
				IdentityValue: val,
				CustomerIDs:   ids,
				Customers:     summary,
				MatchScore:    1.0,
			})
		}
	}
	collect(phoneMap, "phone")
	collect(emailMap, "email")
	collect(wechatMap, "wechat_open_id")
	collect(douyinMap, "douyin_open_id")
	collect(xhsMap, "xiaohongshu_id")

	for i := 0; i < len(conflicts); i++ {
		for j := i + 1; j < len(conflicts); j++ {
			if len(conflicts[j].CustomerIDs) > len(conflicts[i].CustomerIDs) {
				conflicts[i], conflicts[j] = conflicts[j], conflicts[i]
			}
		}
	}

	total := int64(len(conflicts))
	start := (page - 1) * pageSize
	if start >= len(conflicts) {
		return []*IdentityConflict{}, total
	}
	end := start + pageSize
	if end > len(conflicts) {
		end = len(conflicts)
	}
	return conflicts[start:end], total
}

type OneIDCustomer struct {
	ID            string  `json:"id"`
	UnifiedID     string  `json:"unified_id"`
	Phone         string  `json:"phone"`
	Email         string  `json:"email"`
	WechatOpenID  string  `json:"wechat_open_id"`
	DouyinOpenID  string  `json:"douyin_open_id"`
	XiaohongshuID string  `json:"xiaohongshu_id"`
	IdentityCount int     `json:"identity_count"`
	MatchScore    float64 `json:"match_score"`
	RFMScore      int     `json:"rfm_score"`
	ChurnRisk     string  `json:"churn_risk"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
}

func ListOneIDCustomers(ctx context.Context, repo repository.CustomerRepository, page, pageSize int, keyword string) ([]*OneIDCustomer, int64) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	list, total, err := repo.List(ctx, page, pageSize, keyword)
	if err != nil {
		return []*OneIDCustomer{}, 0
	}
	result := make([]*OneIDCustomer, 0, len(list))
	for _, c := range list {
		oc := &OneIDCustomer{
			ID:            c.ID,
			UnifiedID:     c.UnifiedID,
			Phone:         c.Phone,
			Email:         c.Email,
			WechatOpenID:  c.WechatOpenID,
			DouyinOpenID:  c.DouyinOpenID,
			XiaohongshuID: c.XiaohongshuID,
			RFMScore:      c.RFMScore,
			ChurnRisk:     c.ChurnRisk,
			CreatedAt:     c.CreatedAt.Format("2006-01-02 15:04:05"),
			UpdatedAt:     c.UpdatedAt.Format("2006-01-02 15:04:05"),
		}
		count := 0
		if c.Phone != "" {
			count++
		}
		if c.Email != "" {
			count++
		}
		if c.WechatOpenID != "" {
			count++
		}
		if c.DouyinOpenID != "" {
			count++
		}
		if c.XiaohongshuID != "" {
			count++
		}
		oc.IdentityCount = count
		oc.MatchScore = float64(count) / 5.0
		result = append(result, oc)
	}
	_ = keyword
	return result, total
}
