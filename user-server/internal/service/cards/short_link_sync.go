package cards

import (
	"context"

	"hivemtk-user/internal/dto"
)

func syncCardShortLinkTarget(ctx context.Context, links ShortLinkService, shortLinkID uint, target string) error {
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
	})
	return err
}
