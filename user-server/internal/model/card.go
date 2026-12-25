package model

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

const (
	CardPlatformDouyin      = "douyin"
	CardPlatformKuaishou    = "kuaishou"
	CardPlatformXiaohongshu = "xiaohongshu"
	CardPlatformXianyu      = "xianyu"
	CardPlatformTiktok      = "tiktok"
)

var ErrCardPlatformRequired = errors.New("card platform required")

type Card struct {
	Platform string `gorm:"primaryKey;type:varchar(32);not null" json:"platform"`
	ID       uint   `gorm:"primaryKey;autoIncrement:false" json:"id"`

	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	Title        string `gorm:"size:255;not null" json:"title"`
	Description  string `gorm:"type:text" json:"description"`
	ImageURL     string `gorm:"size:500" json:"image_url"`
	RedirectURL  string `gorm:"size:500" json:"redirect_url"`
	ShareURL     string `gorm:"size:500" json:"share_url"`
	ShortLinkID  uint   `gorm:"default:0" json:"short_link_id"`
	DomainPoolID uint   `gorm:"default:0" json:"domain_pool_id"`
	Tags         string `gorm:"size:255" json:"tags"`
	ViewCount    int    `gorm:"default:0" json:"view_count"`
	ClickCount   int    `gorm:"default:0" json:"click_count"`
	LikeCount    int    `gorm:"default:0" json:"like_count"`
	ShareCount   int    `gorm:"default:0" json:"share_count"`
	IsActive     bool   `json:"is_active"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (Card) TableName() string { return "cards" }

func (c *Card) BeforeCreate(tx *gorm.DB) error {
	if c == nil || c.Platform == "" {
		return ErrCardPlatformRequired
	}
	if c.ID != 0 {
		return nil
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", "cards:"+c.Platform).Error; err != nil {
		return err
	}
	var nextID uint
	ctx := tx.Statement.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := tx.WithContext(tenant.WithSystemScope(ctx)).Model(&Card{}).
		Where("platform = ?", c.Platform).
		Select("COALESCE(MAX(id), 0) + 1").Scan(&nextID).Error; err != nil {
		return err
	}
	c.ID = nextID
	return nil
}

type CardActivity struct {
	Platform string `gorm:"primaryKey;type:varchar(32);not null" json:"platform"`
	ID       uint   `gorm:"primaryKey;autoIncrement:false" json:"id"`

	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	CardID         uint   `gorm:"not null;index" json:"card_id"`
	UserID         uint   `gorm:"default:0;index" json:"user_id"`
	ExternalUserID string `gorm:"size:128" json:"external_user_id"`
	Username       string `gorm:"size:100" json:"username"`
	ActivityType   string `gorm:"size:50;not null;index" json:"activity_type"`
	Content        string `gorm:"size:500" json:"content"`
	IPAddress      string `gorm:"size:128;index" json:"ip_address"`
	UserAgent      string `gorm:"size:500" json:"user_agent"`
	Referer        string `gorm:"size:500" json:"referer"`
	Country        string `gorm:"size:50" json:"country"`
	Province       string `gorm:"size:50" json:"province"`
	City           string `gorm:"size:50" json:"city"`
	DeviceType     string `gorm:"size:20" json:"device_type"`
	OS             string `gorm:"size:50" json:"os"`
	Browser        string `gorm:"size:50" json:"browser"`
	ExtraData      string `gorm:"type:text" json:"extra_data"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (CardActivity) TableName() string { return "card_activities" }

func (a *CardActivity) BeforeCreate(tx *gorm.DB) error {
	if a == nil || a.Platform == "" {
		return ErrCardPlatformRequired
	}
	if a.ID != 0 {
		return nil
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", "card_activities:"+a.Platform).Error; err != nil {
		return err
	}
	var nextID uint
	ctx := tx.Statement.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := tx.WithContext(tenant.WithSystemScope(ctx)).Model(&CardActivity{}).
		Where("platform = ?", a.Platform).
		Select("COALESCE(MAX(id), 0) + 1").Scan(&nextID).Error; err != nil {
		return err
	}
	a.ID = nextID
	return nil
}

type DouyinCard = Card

type KuaishouCard = Card

type XiaohongshuCard = Card

type XianyuCard = Card

type TikTokCard = Card

type DouyinCardActivity = CardActivity

type KuaishouCardActivity = CardActivity

type XiaohongshuCardActivity = CardActivity

type XianyuCardActivity = CardActivity

type TikTokCardActivity = CardActivity
