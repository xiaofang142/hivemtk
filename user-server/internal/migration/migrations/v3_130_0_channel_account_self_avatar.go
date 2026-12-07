package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// ChannelAccountSelfAvatarMigration 为渠道账号增加自身头像列。
//
// 背景：自他判定长期依赖前端 DOM 类名与 isMyMessage，真机实测（2026-12-07）
// 抖音的 isMyMessage 对客户消息同样返回 true，导致客户消息入库为 outbound。
// 头像指纹是跨消息、跨改版都稳定的身份证据，需要账号侧保存「我是谁」的基准。
type ChannelAccountSelfAvatarMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*ChannelAccountSelfAvatarMigration)(nil)

func NewChannelAccountSelfAvatarMigration(db *gorm.DB) *ChannelAccountSelfAvatarMigration {
	return &ChannelAccountSelfAvatarMigration{db: db}
}

func (*ChannelAccountSelfAvatarMigration) Version() string { return "v3.130.0" }

func (*ChannelAccountSelfAvatarMigration) Name() string {
	return "渠道账号自身头像列"
}

func (*ChannelAccountSelfAvatarMigration) Description() string {
	return "新增 self_avatar，供服务端以头像指纹统一裁决消息自他方向"
}

func (m *ChannelAccountSelfAvatarMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("channel account self avatar migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).AutoMigrate(&model.ChannelAccount{})
}

func (*ChannelAccountSelfAvatarMigration) Down(context.Context) error { return nil }
