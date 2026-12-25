package cards

import (
	"context"
	"fmt"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type TikTokCardService interface {
	Create(ctx context.Context, req *dto.TikTokCardCreateRequest) (*dto.TikTokCardResponse, error)
	Update(ctx context.Context, req *dto.TikTokCardUpdateRequest) (*dto.TikTokCardResponse, error)
	Delete(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*dto.TikTokCardResponse, error)
	GetCardModelByID(ctx context.Context, id uint) (*model.TikTokCard, error)
	GetList(ctx context.Context, req *dto.TikTokCardListRequest) (*dto.TikTokCardListResponse, error)
	GenerateShortLink(ctx context.Context, cardID uint) (*dto.TikTokCardResponse, error)
	StatsOverall(ctx context.Context, filters ...dto.TikTokCardStatsRequest) (*dto.TikTokCardStatsOverallResponse, error)
	Stats(ctx context.Context, cardID uint, filters ...dto.TikTokCardStatsRequest) (*dto.TikTokCardStatsDetailResponse, error)
	RecordView(ctx context.Context, cardID uint, ip, userAgent string) error
}

type tiktokCardService struct {
	repo             repository.TikTokCardRepository
	shortLinkRepo    repository.ShortLinkRepository
	shortLinkService ShortLinkService
}

func NewTikTokCardService() TikTokCardService {
	return &tiktokCardService{
		repo:             repository.NewTikTokCardRepositoryDefault(),
		shortLinkRepo:    repository.NewShortLinkRepositoryDefault(),
		shortLinkService: NewShortLinkService(repository.NewShortLinkRepositoryDefault(), repository.NewDomainPoolRepositoryDefault(), repository.NewShortLinkAccessRepositoryDefault()),
	}
}

func (s *tiktokCardService) Create(ctx context.Context, req *dto.TikTokCardCreateRequest) (*dto.TikTokCardResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("请求不能为空")
	}
	if req.Title == "" {
		return nil, fmt.Errorf("标题不能为空")
	}

	redirectURL := req.RedirectURL
	if redirectURL == "" {
		redirectURL = "https://www.tiktok.com"
	}

	card := &model.TikTokCard{
		Title:        req.Title,
		Description:  req.Description,
		ImageURL:     req.ImageURL,
		RedirectURL:  redirectURL,
		DomainPoolID: req.DomainPoolID,
		Tags:         req.Tags,
		IsActive:     dto.BoolPtrOrDefaultTrue(req.IsActive),
	}

	created, err := s.repo.Create(ctx, card)
	if err != nil {
		return nil, fmt.Errorf("创建 TikTok 卡片失败: %w", err)
	}

	return s.toResponse(ctx, created, ""), nil
}

func (s *tiktokCardService) Update(ctx context.Context, req *dto.TikTokCardUpdateRequest) (*dto.TikTokCardResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("请求不能为空")
	}

	card, err := s.repo.GetByID(ctx, req.ID)
	if err != nil {
		return nil, fmt.Errorf("卡片不存在: %w", err)
	}
	originalRedirectURL := card.RedirectURL

	redirectURL := req.RedirectURL
	if redirectURL == "" {
		redirectURL = card.RedirectURL
		if redirectURL == "" {
			redirectURL = "https://www.tiktok.com"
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

	updated, err := s.repo.Update(ctx, card)
	if err != nil {
		return nil, fmt.Errorf("更新 TikTok 卡片失败: %w", err)
	}

	if updated.ShortLinkID != 0 && updated.RedirectURL != originalRedirectURL {
		if err := syncCardShortLinkTarget(ctx, s.shortLinkService, updated.ShortLinkID, updated.RedirectURL); err != nil {
			logger.Errorf("警告：同步短链跳转地址失败：%v", err)
		}
	}
	return s.toResponse(ctx, updated, ""), nil
}

func (s *tiktokCardService) Delete(ctx context.Context, id uint) error {
	_, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("卡片不存在: %w", err)
	}
	return s.repo.Delete(ctx, id)
}

func (s *tiktokCardService) GetByID(ctx context.Context, id uint) (*dto.TikTokCardResponse, error) {
	card, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	shortCode := ""
	if card.ShortLinkID != 0 {
		sl, err := s.shortLinkRepo.GetByID(ctx, card.ShortLinkID)
		if err == nil && sl != nil {
			shortCode = sl.ShortCode
		}
	}
	return s.toResponse(ctx, card, shortCode), nil
}

func (s *tiktokCardService) GetCardModelByID(ctx context.Context, id uint) (*model.TikTokCard, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *tiktokCardService) GetList(ctx context.Context, req *dto.TikTokCardListRequest) (*dto.TikTokCardListResponse, error) {
	if req == nil {
		req = &dto.TikTokCardListRequest{Page: 1, PageSize: 20}
	}
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}

	filter := repository.CardListFilter{Page: req.Page, PageSize: req.PageSize, Keyword: req.Keyword, IsActive: req.IsActive}
	cards, total, err := s.repo.GetList(ctx, filter)
	if err != nil {
		return nil, err
	}

	responses := make([]dto.TikTokCardResponse, 0, len(cards))
	for i := range cards {
		responses = append(responses, *s.toResponse(ctx, &cards[i], ""))
	}
	return &dto.TikTokCardListResponse{List: responses, Total: total}, nil
}

func (s *tiktokCardService) GenerateShortLink(ctx context.Context, cardID uint) (*dto.TikTokCardResponse, error) {
	card, err := s.repo.GetByID(ctx, cardID)
	if err != nil {
		return nil, fmt.Errorf("卡片不存在: %w", err)
	}

	if card.RedirectURL == "" {
		return nil, ErrCardRedirectURLRequired
	}
	oldShortLinkID := card.ShortLinkID

	genResp, err := s.shortLinkService.GenerateShortCode(ctx, &dto.GenerateShortCodeRequest{Length: 6})
	if err != nil {
		return nil, fmt.Errorf("生成短码失败: %w", err)
	}
	shortCode := genResp.ShortCode

	created, err := s.shortLinkService.Create(ctx, &dto.CreateShortLinkRequest{
		ShortCode:   shortCode,
		OriginalURL: card.RedirectURL,
		Title:       card.Title,
		Description: card.Description,
		DomainID:    0,
	})
	if err != nil {
		return nil, fmt.Errorf("创建短链失败: %w", err)
	}

	card.ShortLinkID = created.ID
	if _, err := s.repo.Update(ctx, card); err != nil {
		_ = s.shortLinkService.Delete(ctx, created.ID)
		card.ShortLinkID = oldShortLinkID
		return nil, fmt.Errorf("更新卡片短链ID失败: %w", err)
	}
	if oldShortLinkID != 0 && oldShortLinkID != created.ID {
		if _, e := s.shortLinkService.GetByID(ctx, oldShortLinkID); e == nil {
			_ = s.shortLinkService.Delete(ctx, oldShortLinkID)
		}
	}

	return s.toResponse(ctx, card, shortCode), nil
}

type tikTokStatsWindow struct {
	views  repository.TikTokActivityFilter
	recent repository.TikTokActivityFilter
	group  string
}

func newTikTokStatsWindow(cardID uint, filters []dto.TikTokCardStatsRequest, now time.Time) (tikTokStatsWindow, error) {
	var filter dto.TikTokCardStatsRequest
	if len(filters) > 1 {
		return tikTokStatsWindow{}, utils.ErrInvalidInput
	}
	if len(filters) == 1 {
		filter = filters[0]
	}
	switch filter.GroupBy {
	case "", "day", "week", "month":
	default:
		return tikTokStatsWindow{}, utils.ErrInvalidInput
	}
	end := timeutil.StartOfBusinessDay(now)
	var err error
	if filter.EndDate != "" {
		end, err = timeutil.ParseBusinessDate(filter.EndDate)
		if err != nil || end.Year() < 1 {
			return tikTokStatsWindow{}, utils.ErrInvalidInput
		}
	}
	start := end.AddDate(0, 0, -6)
	if filter.StartDate != "" {
		start, err = timeutil.ParseBusinessDate(filter.StartDate)
		if err != nil {
			return tikTokStatsWindow{}, utils.ErrInvalidInput
		}
	}
	if start.Year() < 1 || start.After(end) {
		return tikTokStatsWindow{}, utils.ErrInvalidInput
	}
	views := repository.TikTokActivityFilter{CardID: cardID, Start: start, Until: end.AddDate(0, 0, 1)}
	recent := views
	if filter.StartDate == "" && filter.EndDate == "" {
		recent = repository.TikTokActivityFilter{CardID: cardID}
		if cardID != 0 {
			recent.Start = now.AddDate(0, 0, -7)
		}
	}
	return tikTokStatsWindow{views: views, recent: recent, group: filter.GroupBy}, nil
}

func (window tikTokStatsWindow) trend(counts []repository.TikTokDailyViews) ([]dto.TikTokCardDailyStat, int64) {
	byDate := make(map[string]int64, len(counts))
	for _, count := range counts {
		byDate[count.Date] = count.ViewCount
	}
	var trend []dto.TikTokCardDailyStat
	var total int64
	for day := window.views.Start; day.Before(window.views.Until); day = day.AddDate(0, 0, 1) {
		date := timeutil.BusinessDate(day)
		label := date
		switch window.group {
		case "week":
			daysSinceMonday := (int(day.Weekday()) + 6) % 7
			label = timeutil.BusinessDate(day.AddDate(0, 0, -daysSinceMonday))
		case "month":
			label = date[:7]
		}
		if len(trend) == 0 || trend[len(trend)-1].Date != label {
			trend = append(trend, dto.TikTokCardDailyStat{Date: label})
		}
		trend[len(trend)-1].ViewCount += byDate[date]
		total += byDate[date]
	}
	return trend, total
}

func (s *tiktokCardService) activityStats(ctx context.Context, window tikTokStatsWindow, titles map[uint]string, limit int) ([]dto.TikTokCardDailyStat, int64, []dto.TikTokCardActivityItem, error) {
	counts, err := s.repo.CountViewsByDate(ctx, window.views)
	if err != nil {
		return nil, 0, nil, err
	}
	activities, err := s.repo.ListRecentActivities(ctx, window.recent, limit)
	if err != nil {
		return nil, 0, nil, err
	}
	recent := make([]dto.TikTokCardActivityItem, 0, len(activities))
	for _, activity := range activities {
		recent = append(recent, dto.TikTokCardActivityItem{
			CardTitle: titles[activity.CardID],
			Action:    activity.ActivityType,
			Username:  activity.ExternalUserID,
			IPAddress: activity.IPAddress,
			CreatedAt: activity.CreatedAt.In(window.views.Start.Location()).Format(time.DateTime),
		})
	}
	trend, rangeViews := window.trend(counts)
	return trend, rangeViews, recent, nil
}

func (s *tiktokCardService) StatsOverall(ctx context.Context, filters ...dto.TikTokCardStatsRequest) (*dto.TikTokCardStatsOverallResponse, error) {
	window, err := newTikTokStatsWindow(0, filters, time.Now())
	if err != nil {
		return nil, err
	}
	totalCards, activeCards, totalViews, popular, err := s.repo.GetOverallStats(ctx)
	if err != nil {
		return nil, err
	}
	titles := make(map[uint]string, len(popular))
	for _, card := range popular {
		titles[card.ID] = card.Title
	}
	trend, rangeViews, recent, err := s.activityStats(ctx, window, titles, 10)
	if err != nil {
		return nil, err
	}

	popularResp := make([]dto.TikTokCardResponse, 0, len(popular))
	for i := range popular {
		popularResp = append(popularResp, *s.toResponse(ctx, &popular[i], ""))
	}

	return &dto.TikTokCardStatsOverallResponse{
		TotalCards:     totalCards,
		ActiveCards:    activeCards,
		TotalViews:     totalViews,
		RangeViews:     rangeViews,
		PopularCards:   popularResp,
		DailyStats:     trend,
		RecentActivity: recent,
	}, nil
}

func (s *tiktokCardService) Stats(ctx context.Context, cardID uint, filters ...dto.TikTokCardStatsRequest) (*dto.TikTokCardStatsDetailResponse, error) {
	if cardID == 0 {
		return nil, utils.ErrInvalidInput
	}
	window, err := newTikTokStatsWindow(cardID, filters, time.Now())
	if err != nil {
		return nil, err
	}
	card, err := s.repo.GetByID(ctx, cardID)
	if err != nil {
		return nil, err
	}
	trend, rangeViews, recent, err := s.activityStats(ctx, window, map[uint]string{card.ID: card.Title}, 50)
	if err != nil {
		return nil, err
	}

	return &dto.TikTokCardStatsDetailResponse{
		CardID:         card.ID,
		Title:          card.Title,
		ViewCount:      card.ViewCount,
		RangeViews:     rangeViews,
		DailyStats:     trend,
		RecentActivity: recent,
	}, nil
}

func (s *tiktokCardService) RecordView(ctx context.Context, cardID uint, ip, userAgent string) error {
	if err := s.repo.IncrementViewCount(ctx, cardID); err != nil {
		return err
	}
	activity := &model.TikTokCardActivity{
		CardID:       cardID,
		ActivityType: "view",
		IPAddress:    ip,
		UserAgent:    userAgent,
		Platform:     "tiktok",
	}
	return s.repo.CreateActivity(ctx, activity)
}

func (s *tiktokCardService) toResponse(ctx context.Context, card *model.TikTokCard, shortCode string) *dto.TikTokCardResponse {
	shortLinkURL := ""
	if shortCode != "" {
		shortLinkURL = "/s/" + shortCode
	}
	domainPoolID := card.DomainPoolID
	return &dto.TikTokCardResponse{
		ID:           card.ID,
		Title:        card.Title,
		Description:  card.Description,
		ImageURL:     card.ImageURL,
		RedirectURL:  card.RedirectURL,
		DomainPoolID: &domainPoolID,
		ShortLinkURL: shortLinkURL,
		ShortCode:    shortCode,
		Tags:         card.Tags,
		ViewCount:    card.ViewCount,
		LikeCount:    card.LikeCount,
		ShareCount:   card.ShareCount,
		IsActive:     card.IsActive,
		CreatedAt:    card.CreatedAt.Format(time.RFC3339),
		UpdatedAt:    card.UpdatedAt.Format(time.RFC3339),
	}
}
