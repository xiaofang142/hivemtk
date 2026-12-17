package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils/logger"
	cardsvc "hivemtk-user/internal/service/cards"

	"gorm.io/gorm"
)

// leadNotifyShortLinkAdapter 把「系统短链」适配成线索通知要的最小能力。
//
// 为什么走适配器而不是让 LeadNotifyService 直接依赖短链服务：
// 1) 短链服务在 service/cards 子包里，直接 import 会把两个域耦死；
// 2) 通知侧只需要「Ensure（有就复用、没有就建）」这一件事；
// 3) 装配点注入，未装配时通知照发、只是不带链接（fail-soft）。
type leadNotifyShortLinkAdapter struct {
	svc cardsvc.ShortLinkService
}

// NewLeadNotifyShortLinkAdapter 由 router 装配点调用。
func NewLeadNotifyShortLinkAdapter(svc cardsvc.ShortLinkService) leadNotifyShortLinkStore {
	if svc == nil {
		return nil
	}
	return &leadNotifyShortLinkAdapter{svc: svc}
}

// Ensure 确保 shortCode 指向 targetURL，返回可拼进 URL 的短码。
//
// 幂等语义很关键：同一条线索可能因重试、补发而多次进入通知队列，
// 每次都用随机码会生成一堆积压短链，访问统计也就没法按线索聚合。
// 因此先按短码查——已存在且指向同一目标就复用；指向别的目标则报错，
// 而不是悄悄改指向（改指向会让已发出的旧链接跳到错误页面）。
func (a *leadNotifyShortLinkAdapter) Ensure(ctx context.Context, targetURL, shortCode, title string) (string, error) {
	if a == nil || a.svc == nil {
		return "", errors.New("短链服务未装配")
	}
	targetURL = strings.TrimSpace(targetURL)
	shortCode = strings.TrimSpace(shortCode)
	if targetURL == "" || shortCode == "" {
		return "", errors.New("短链目标或短码为空")
	}

	existing, err := a.svc.GetByShortCode(ctx, shortCode)
	switch {
	case err == nil && existing != nil:
		existingURL := strings.TrimSpace(existing.OriginalURL)
		if existingURL == targetURL {
			return shortCode, nil
		}
		if existingClueID := leadNotifyClueIDFromTargetURL(existingURL); existingClueID != "" && existingClueID == leadNotifyClueIDFromTargetURL(targetURL) {
			status := existing.Status
			if status == 0 {
				status = 1
			}
			if _, err := a.svc.Update(ctx, &dto.UpdateShortLinkRequest{
				ID:          existing.ID,
				ShortCode:   shortCode,
				OriginalURL: targetURL,
				Title:       title,
				Description: existing.Description,
				DomainID:    existing.DomainID,
				ExpireTime:  existing.ExpireTime,
				Status:      status,
			}); err != nil {
				return "", err
			}
			return shortCode, nil
		}
		return "", fmt.Errorf("短码 %s 已指向其他目标，拒绝改指向", shortCode)
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound) && !isShortLinkNotFound(err):
		return "", err
	}

	if _, err := a.svc.Create(ctx, &dto.CreateShortLinkRequest{
		ShortCode:   shortCode,
		OriginalURL: targetURL,
		Title:       title,
	}); err != nil {
		// 并发下另一个请求先建好了同一个码：重新读一次，指向一致就当作成功。
		if again, rerr := a.svc.GetByShortCode(ctx, shortCode); rerr == nil && again != nil &&
			strings.TrimSpace(again.OriginalURL) == targetURL {
			return shortCode, nil
		}
		logger.Warnf("[lead-notify] 创建短链失败 code=%s: %v", shortCode, err)
		return "", err
	}
	return shortCode, nil
}

// isShortLinkNotFound 短链服务的「不存在」有包装错误，按文案兜底识别。
func leadNotifyClueIDFromTargetURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	if id := strings.TrimSpace(parsed.Query().Get("clue_id")); id != "" {
		return id
	}
	fragment := parsed.Fragment
	if idx := strings.Index(fragment, "?"); idx >= 0 {
		if values, err := url.ParseQuery(fragment[idx+1:]); err == nil {
			return strings.TrimSpace(values.Get("clue_id"))
		}
	}
	return ""
}

func isShortLinkNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") || strings.Contains(msg, "不存在")
}
