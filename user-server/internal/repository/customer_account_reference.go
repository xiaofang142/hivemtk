package repository

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

// CRMAccountReferenceReader 为数字账号 ACL 提供本次查询可用的来源引用。
// 不扩充通用渠道账号接口；识别码不是持久授权键，只在本次查询内作别名。
type CRMAccountReferenceReader interface {
	GetCRMSourceReferences(ctx context.Context, tenantID uint, ids []uint) (map[uint][]string, error)
}

// GetCRMSourceReferences 为本租户现存账号返回「数字 ID + 该账号自己的识别码」。
//
// 口径（一账号一码）：
//   - 只认 channel_accounts.identify_code（账号级，全局唯一）
//   - **不再读 channel_identify_codes**：那是渠道级码（一渠道一码），
//     同渠道多账号会互相顶替，与「一账号一码」直接冲突
//   - 账号级码的重置在途旧码（prev_code 且 prev_valid_until 未过）仍有效，
//     它是同一个账号的上一代码，不引入跨账号歧义
//
// 拒绝的情形：
//   - 纯数字形式的码（与账号 ID 同形，无法判断调用方指的是哪一个）
//   - 同一码指向多个账号（跨账号歧义）
//   - 已过期的旧码
func (r *channelAccountRepo) GetCRMSourceReferences(ctx context.Context, tenantID uint, ids []uint) (map[uint][]string, error) {
	targets, err := r.GetByIDs(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uint][]string, len(targets))
	if tenantID == 0 || len(targets) == 0 {
		return out, nil
	}

	now := time.Now()

	// 收集「本批账号自己」的有效码：当前码 + 未过期的在途旧码。
	// 这些码全部来自传入的 targets，不查别的账号，因此天然无跨账号歧义。
	codeToAccounts := make(map[string][]uint, len(targets)*2)
	for _, a := range targets {
		out[a.ID] = []string{strconv.FormatUint(uint64(a.ID), 10)}

		candidates := []string{a.IdentifyCode}
		if a.PrevValidUntil != nil && now.Before(*a.PrevValidUntil) {
			candidates = append(candidates, a.PrevCode)
		}
		for _, code := range candidates {
			code = strings.TrimSpace(code)
			if code == "" {
				continue
			}
			// 纯数字码与账号 ID 同形，无法消歧，拒绝
			if _, numeric := strconv.ParseUint(code, 10, 64); numeric == nil {
				continue
			}
			codeToAccounts[code] = append(codeToAccounts[code], a.ID)
		}
	}
	if len(codeToAccounts) == 0 {
		return out, nil
	}

	// 歧义闸：一个码只能指向一个账号。多个账号共用同一个码说明数据已坏
	// （账号级码有全局唯一索引，正常不会发生），宁可放弃别名也不猜。
	codes := make([]string, 0, len(codeToAccounts))
	for code, owners := range codeToAccounts {
		if len(owners) == 1 {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	if len(codes) == 0 {
		return out, nil
	}

	// 跨租户复核：确认这些码在全库范围内只属于一个账号，
	// 防止「别的租户/别的账号恰好持有同一个码」时把对方数据带出来。
	sysDB := r.db.WithContext(tenant.WithSystemScope(ctx))
	var claimants []model.ChannelAccount
	if err := sysDB.Where("identify_code IN ? OR (prev_code IN ? AND prev_valid_until > ?)", codes, codes, now).
		Find(&claimants).Error; err != nil {
		return nil, err
	}
	ownerByCode := make(map[string]uint, len(codes))
	for i := range claimants {
		a := claimants[i]
		for _, code := range codes {
			current := strings.TrimSpace(a.IdentifyCode) == code
			inFlight := a.PrevCode == code && a.PrevValidUntil != nil && now.Before(*a.PrevValidUntil)
			if !current && !inFlight {
				continue
			}
			if prev, ok := ownerByCode[code]; ok && prev != a.ID {
				ownerByCode[code] = 0 // 同一码被两行声明：歧义，置零表示不可用
				continue
			}
			ownerByCode[code] = a.ID
		}
	}

	for _, code := range codes {
		id, ok := ownerByCode[code]
		if !ok || id == 0 {
			continue
		}
		if _, allowed := out[id]; allowed {
			out[id] = append(out[id], code)
		}
	}
	return out, nil
}
