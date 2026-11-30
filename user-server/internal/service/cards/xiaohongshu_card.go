package cards

import (
	"context"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/reach/card/template"
	"hivemtk-user/internal/repository"
)

// XiaohongshuCardService 小红书卡片服务接口
type XiaohongshuCardService interface {
	Create(ctx context.Context, req *dto.XiaohongshuCardCreateRequest) (*dto.XiaohongshuCardResponse, error)
	Update(ctx context.Context, req *dto.XiaohongshuCardUpdateRequest) (*dto.XiaohongshuCardResponse, error)
	Delete(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*dto.XiaohongshuCardResponse, error)
	// GetCardModelByID 取模型实体：生成短链需要 redirect_url/domain_pool_id/title 等字段，
	// 只传一个带 ID 的空壳会让生成逻辑永远走 early-return（D-45）。
	GetCardModelByID(ctx context.Context, id uint) (*model.XiaohongshuCard, error)
	GetList(ctx context.Context, req *dto.XiaohongshuCardListRequest) (*dto.XiaohongshuCardListResponse, error)
	GenerateCardChatPage(ctx context.Context, id uint, baseURL string) (string, error)
	GenerateShortLink(ctx context.Context, card *model.XiaohongshuCard) error
}

type xiaohongshuCardService struct {
	repo              repository.XiaohongshuCardRepository
	templateService   *template.TemplateService
	shortLinkService  ShortLinkService
	domainPoolService DomainPoolResolver
}

// NewXiaohongshuCardService 创建小红书卡片服务实例
func NewXiaohongshuCardService(repo repository.XiaohongshuCardRepository, shortLinkService ShortLinkService, domainPoolService DomainPoolResolver) XiaohongshuCardService {
	return &xiaohongshuCardService{
		repo:              repo,
		templateService:   template.NewTemplateService("internal/template"),
		shortLinkService:  shortLinkService,
		domainPoolService: domainPoolService,
	}
}

func (s *xiaohongshuCardService) Create(ctx context.Context, req *dto.XiaohongshuCardCreateRequest) (*dto.XiaohongshuCardResponse, error) {
	redirectURL := req.RedirectURL
	if redirectURL == "" {
		redirectURL = "https://www.xiaohongshu.com"
	}

	card := &model.XiaohongshuCard{
		Title:        req.Title,
		Description:  req.Description,
		ImageURL:     req.ImageURL,
		RedirectURL:  redirectURL,
		DomainPoolID: req.DomainPoolID,
		Tags:         req.Tags,
		ViewCount:    0,
		IsActive:     dto.BoolPtrOrDefaultTrue(req.IsActive),
	}

	createdCard, err := s.repo.Create(ctx, card)
	if err != nil {
		return nil, err
	}

	err = s.GenerateShortLink(ctx, createdCard)
	if err != nil {
		return nil, err
	}

	card, err = s.repo.GetByID(ctx, createdCard.ID)
	if err != nil {
		return nil, err
	}

	shortCode := ""
	if card.ShortLinkID != nil {
		shortLink, err := s.shortLinkService.GetByID(ctx, *card.ShortLinkID)
		if err == nil {
			shortCode = shortLink.ShortCode
		}
	}

	return s.toResponseWithShortLink(ctx, card, shortCode), nil
}

func (s *xiaohongshuCardService) Update(ctx context.Context, req *dto.XiaohongshuCardUpdateRequest) (*dto.XiaohongshuCardResponse, error) {
	card, err := s.repo.GetByID(ctx, req.ID)
	if err != nil {
		return nil, err
	}

	originalDomainPoolID := card.DomainPoolID
	originalRedirectURL := card.RedirectURL

	redirectURL := req.RedirectURL
	if redirectURL == "" {
		// 空串=保留原跳转地址，不重置为站点默认
		redirectURL = card.RedirectURL
		if redirectURL == "" {
			redirectURL = "https://www.xiaohongshu.com"
		}
	}

	card.Title = req.Title
	card.Description = req.Description
	card.ImageURL = req.ImageURL
	card.RedirectURL = redirectURL
	card.DomainPoolID = req.DomainPoolID
	card.Tags = req.Tags
	if req.IsActive != nil {
		card.IsActive = *req.IsActive
	}

	updatedCard, err := s.repo.Update(ctx, card)
	if err != nil {
		return nil, err
	}

	if originalDomainPoolID != req.DomainPoolID {
		err = s.GenerateShortLink(ctx, updatedCard)
		if err != nil {
			return nil, err
		}

		updatedCard, err = s.repo.GetByID(ctx, updatedCard.ID)
		if err != nil {
			return nil, err
		}
	}

	// 已有短链时 GenerateShortLink 会幂等跳过；跳转地址改了就必须原地同步目标，
	// 否则已分发的 /s/xxxxxx 仍跳旧地址。同步失败只记日志，不让已落库的卡片更新失败。
	if updatedCard.ShortLinkID != nil && *updatedCard.ShortLinkID != 0 && updatedCard.RedirectURL != originalRedirectURL {
		if err := syncCardShortLinkTarget(ctx, s.shortLinkService, *updatedCard.ShortLinkID, updatedCard.RedirectURL); err != nil {
			logger.Errorf("警告：同步短链跳转地址失败：%v", err)
		}
	}

	shortCode := ""
	if updatedCard.ShortLinkID != nil {
		shortLink, err := s.shortLinkService.GetByID(ctx, *updatedCard.ShortLinkID)
		if err == nil {
			shortCode = shortLink.ShortCode
		}
	}

	return s.toResponseWithShortLink(ctx, updatedCard, shortCode), nil
}

func (s *xiaohongshuCardService) Delete(ctx context.Context, id uint) error {
	card, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	if card.ShortLinkID != nil {
		_ = s.shortLinkService.Delete(ctx, *card.ShortLinkID)
	}

	return s.repo.Delete(ctx, id)
}

func (s *xiaohongshuCardService) GetByID(ctx context.Context, id uint) (*dto.XiaohongshuCardResponse, error) {
	card, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	return s.toResponse(ctx, card), nil
}

func (s *xiaohongshuCardService) GetList(ctx context.Context, req *dto.XiaohongshuCardListRequest) (*dto.XiaohongshuCardListResponse, error) {
	filter := repository.CardListFilter{Page: req.Page, PageSize: req.PageSize, Keyword: req.Keyword, IsActive: req.IsActive}
	cards, total, err := s.repo.GetList(ctx, filter)
	if err != nil {
		return nil, err
	}

	responses := make([]dto.XiaohongshuCardResponse, len(cards))
	for i, card := range cards {
		shortCode := ""
		shortLinkURL := ""
		if card.ShortLinkID != nil {
			shortLink, err := s.shortLinkService.GetByID(ctx, *card.ShortLinkID)
			if err == nil {
				shortCode = shortLink.ShortCode
				shortLinkURL = "/s/" + shortCode
			}
		}

		responses[i] = dto.XiaohongshuCardResponse{
			ID:           card.ID,
			Title:        card.Title,
			Description:  card.Description,
			ImageURL:     card.ImageURL,
			RedirectURL:  card.RedirectURL,
			DomainPoolID: card.DomainPoolID,
			ShortLinkURL: shortLinkURL,
			ShortCode:    shortCode,
			Tags:         card.Tags,
			ViewCount:    card.ViewCount,
			IsActive:     card.IsActive,
			CreatedAt:    card.CreatedAt.Format("2006-01-02 15:04:05"),
			UpdatedAt:    card.UpdatedAt.Format("2006-01-02 15:04:05"),
		}
	}

	return &dto.XiaohongshuCardListResponse{
		List:  responses,
		Total: total,
	}, nil
}

func (s *xiaohongshuCardService) GenerateCardChatPage(ctx context.Context, id uint, baseURL string) (string, error) {
	card, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return "", err
	}
	return s.templateService.RenderCardChatPage("xiaohongshu", card.ID, card.Title, card.Description, card.ImageURL, card.Tags, baseURL)
}

func (s *xiaohongshuCardService) GetCardModelByID(ctx context.Context, id uint) (*model.XiaohongshuCard, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *xiaohongshuCardService) GenerateShortLink(ctx context.Context, card *model.XiaohongshuCard) error {
	if card.ShortLinkID != nil {
		return nil // 已绑定短链：幂等跳过，避免重复造短码留下孤儿
	}

	// 没有跳转地址就不该造短链：生成的短链是死链，且接口会 200 空 code（D-44）。
	if card.RedirectURL == "" {
		return ErrCardRedirectURLRequired
	}

	var domainID uint = 0
	if card.DomainPoolID != nil {
		domainID = *card.DomainPoolID
	}

	shortCodeReq := &dto.GenerateShortCodeRequest{
		Length: 6,
	}
	shortCodeResp, err := s.shortLinkService.GenerateShortCode(ctx, shortCodeReq)
	if err != nil {
		return err
	}

	createReq := &dto.CreateShortLinkRequest{
		ShortCode:   shortCodeResp.ShortCode,
		OriginalURL: card.RedirectURL,
		Title:       card.Title,
		Description: card.Description,
		DomainID:    domainID,
	}

	shortLinkResp, err := s.shortLinkService.Create(ctx, createReq)
	if err != nil {
		return err
	}

	err = s.repo.UpdateShortLinkID(ctx, card.ID, &shortLinkResp.ID)
	if err != nil {
		return err
	}

	return nil
}

func (s *xiaohongshuCardService) toResponse(ctx context.Context, card *model.XiaohongshuCard) *dto.XiaohongshuCardResponse {
	shortCode := ""
	shortLinkURL := ""
	if card.ShortLinkID != nil {
		shortLink, err := s.shortLinkService.GetByID(ctx, *card.ShortLinkID)
		if err == nil {
			shortCode = shortLink.ShortCode
			shortLinkURL = "/s/" + shortCode
		}
	}

	return &dto.XiaohongshuCardResponse{
		ID:           card.ID,
		Title:        card.Title,
		Description:  card.Description,
		ImageURL:     card.ImageURL,
		RedirectURL:  card.RedirectURL,
		DomainPoolID: card.DomainPoolID,
		ShortLinkURL: shortLinkURL,
		ShortCode:    shortCode,
		Tags:         card.Tags,
		ViewCount:    card.ViewCount,
		IsActive:     card.IsActive,
		CreatedAt:    card.CreatedAt.Format("2006-01-02 15:04:05"),
		UpdatedAt:    card.UpdatedAt.Format("2006-01-02 15:04:05"),
	}
}

func (s *xiaohongshuCardService) toResponseWithShortLink(ctx context.Context, card *model.XiaohongshuCard, shortCode string) *dto.XiaohongshuCardResponse {
	shortLinkURL := ""
	if shortCode != "" {
		shortLinkURL = "/s/" + shortCode
	}

	return &dto.XiaohongshuCardResponse{
		ID:           card.ID,
		Title:        card.Title,
		Description:  card.Description,
		ImageURL:     card.ImageURL,
		RedirectURL:  card.RedirectURL,
		DomainPoolID: card.DomainPoolID,
		ShortLinkURL: shortLinkURL,
		ShortCode:    shortCode,
		Tags:         card.Tags,
		ViewCount:    card.ViewCount,
		IsActive:     card.IsActive,
		CreatedAt:    card.CreatedAt.Format("2006-01-02 15:04:05"),
		UpdatedAt:    card.UpdatedAt.Format("2006-01-02 15:04:05"),
	}
}
