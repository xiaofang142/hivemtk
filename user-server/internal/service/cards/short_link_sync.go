package cards

import (
	"context"

	"hivemtk-user/internal/dto"
)

// syncCardShortLinkTarget 在卡片跳转地址变化时原地更新已绑定短链的目标地址。
// 已分发的 /s/xxxxxx 必须继续可用，所以只改 original_url，不重建短链：
// 短码、域名、访问密码（S011-02）与过期时间全部沿用旧值。
func syncCardShortLinkTarget(ctx context.Context, links ShortLinkService, shortLinkID uint, target string) error {
	// 没有绑定短链、或目标为空（空地址不是合法跳转目标）时无需同步。
	if shortLinkID == 0 || target == "" || links == nil {
		return nil
	}

	cur, err := links.GetByID(ctx, shortLinkID)
	if err != nil {
		return err
	}
	if cur == nil {
		return nil
	}

	_, err = links.Update(ctx, &dto.UpdateShortLinkRequest{
		ID:          shortLinkID,
		OriginalURL: target,
		Title:       cur.Title,
		Description: cur.Description,
		DomainID:    cur.DomainID,
		ExpireTime:  cur.ExpireTime,
		Status:      cur.Status,
		// ShortCode 留空 = 不改短码；Password 留空 = 保留旧密码（S011-02）。
	})
	return err
}
