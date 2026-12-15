package dto

type TikTokCardCreateRequest struct {
	Title        string `json:"title" binding:"required,max=255"`
	Description  string `json:"description" binding:"omitempty,max=500"`
	ImageURL     string `json:"image_url" binding:"omitempty,url"`
	RedirectURL  string `json:"redirect_url"`
	DomainPoolID uint   `json:"domain_pool_id"`
	Tags         string `json:"tags" binding:"omitempty,max=255"`
	IsActive     *bool  `json:"is_active"`
}

type TikTokCardUpdateRequest struct {
	ID           uint   `json:"id" binding:"omitempty"`
	Title        string `json:"title" binding:"required,max=255"`
	Description  string `json:"description" binding:"omitempty,max=500"`
	ImageURL     string `json:"image_url" binding:"omitempty,url"`
	RedirectURL  string `json:"redirect_url"`
	DomainPoolID uint   `json:"domain_pool_id"`
	Tags         string `json:"tags" binding:"omitempty,max=255"`
	ViewCount    int    `json:"view_count"`
	LikeCount    int    `json:"like_count"`
	ShareCount   int    `json:"share_count"`
	IsActive     *bool  `json:"is_active"`
}

type TikTokCardResponse struct {
	ID           uint   `json:"id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	ImageURL     string `json:"image_url"`
	RedirectURL  string `json:"redirect_url"`
	DomainPoolID *uint  `json:"domain_pool_id"`
	ShortLinkURL string `json:"short_link_url"`
	ShortCode    string `json:"short_code"`
	Tags         string `json:"tags"`
	ViewCount    int    `json:"view_count"`
	LikeCount    int    `json:"like_count"`
	ShareCount   int    `json:"share_count"`
	IsActive     bool   `json:"is_active"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

type TikTokCardListRequest struct {
	Page     int    `form:"page" binding:"omitempty,min=1"`
	PageSize int    `form:"page_size" binding:"omitempty,min=1,max=100"`
	Keyword  string `form:"keyword"`
	IsActive *bool  `form:"is_active"`
}

type TikTokCardListResponse struct {
	List  []TikTokCardResponse `json:"list"`
	Total int64                `json:"total"`
}

type TikTokCardStatsRequest struct {
	StartDate string `form:"startDate"`
	EndDate   string `form:"endDate"`
	GroupBy   string `form:"groupBy"`
}

type TikTokCardStatsOverallResponse struct {
	TotalCards     int64                    `json:"total_cards"`
	ActiveCards    int64                    `json:"active_cards"`
	TotalViews     int64                    `json:"total_views"`
	RangeViews     int64                    `json:"range_views"`
	PopularCards   []TikTokCardResponse     `json:"popular_cards"`
	DailyStats     []TikTokCardDailyStat    `json:"daily_stats"`
	RecentActivity []TikTokCardActivityItem `json:"recent_activity"`
}

type TikTokCardDailyStat struct {
	Date      string `json:"date"`
	ViewCount int64  `json:"view_count"`
}

type TikTokCardActivityItem struct {
	CardTitle string `json:"card_title"`
	Action    string `json:"action"`
	Username  string `json:"username"`
	IPAddress string `json:"ip_address"`
	CreatedAt string `json:"created_at"`
}

type TikTokCardStatsDetailResponse struct {
	CardID         uint                     `json:"card_id"`
	Title          string                   `json:"title"`
	ViewCount      int                      `json:"view_count"`
	RangeViews     int64                    `json:"range_views"`
	DailyStats     []TikTokCardDailyStat    `json:"daily_stats"`
	RecentActivity []TikTokCardActivityItem `json:"recent_activity"`
}
