package model

import (
	"strings"
	"time"

	"hivemtk-user/internal/pkg/channelgroup"

	"gorm.io/gorm"
)

type ChannelGroup struct {
	TenantID uint `gorm:"not null;default:0;index" json:"tenant_id"`

	ID           uint        `gorm:"primaryKey;autoIncrement" json:"id"`
	Code         string      `gorm:"type:varchar(64);not null;uniqueIndex:global_uniq_channel_group_code" json:"code"`
	Name         string      `gorm:"type:varchar(100);not null" json:"name"`
	Direction    string      `gorm:"type:varchar(32);not null;default:'both'" json:"direction"`
	OutboundPath string      `gorm:"type:varchar(32);not null;default:'none'" json:"outbound_path"`
	MineMode     string      `gorm:"type:varchar(32);not null;default:'none'" json:"mine_mode"`
	Transports   JSONStrings `gorm:"type:jsonb" json:"transports"`
	Capabilities JSONMap     `gorm:"type:jsonb" json:"capabilities"`
	Experimental bool        `gorm:"not null;default:false" json:"experimental"`
	Enabled      bool        `gorm:"not null;default:true" json:"enabled"`
	SortOrder    int         `gorm:"not null;default:0" json:"sort_order"`
	Remark       string      `gorm:"type:varchar(500)" json:"remark"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (ChannelGroup) TableName() string { return "channel_groups" }

func (g *ChannelGroup) BeforeSave(*gorm.DB) error {
	if g != nil {
		g.TenantID = 0
		g.Code = strings.ToLower(strings.TrimSpace(g.Code))
	}
	channelgroup.BumpGroupRegistryVersion()
	return nil
}

func (g *ChannelGroup) BeforeDelete(*gorm.DB) error {
	channelgroup.BumpGroupRegistryVersion()
	return nil
}
