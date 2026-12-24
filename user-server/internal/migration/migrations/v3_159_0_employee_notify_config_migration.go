package migrations

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
)

type EmployeeNotifyConfigMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*EmployeeNotifyConfigMigration)(nil)

func NewEmployeeNotifyConfigMigration(db *gorm.DB) *EmployeeNotifyConfigMigration {
	return &EmployeeNotifyConfigMigration{db: db}
}

func (*EmployeeNotifyConfigMigration) Version() string { return "v3.159.0" }

func (*EmployeeNotifyConfigMigration) Name() string { return "employee_notify_config" }

func (*EmployeeNotifyConfigMigration) Description() string {
	return "人员管理统一员工通知配置并从既有通知路由迁移收件偏好与租户发送应用"
}

type legacyNotifyRouteBackfillRow struct {
	TenantID      uint              `gorm:"column:tenant_id"`
	NotifyTypes   model.JSONStrings `gorm:"column:notify_types"`
	NotifyChannel string            `gorm:"column:notify_channel"`
	Target        string            `gorm:"column:target"`
	NotifyUserIDs model.JSONStrings `gorm:"column:notify_user_ids"`
}

func (m *EmployeeNotifyConfigMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("employee notify config migration: db is nil")
	}
	return m.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&model.EmployeeNotifyPreference{}, &model.TenantNotifySender{}); err != nil {
			return err
		}
		var routes []legacyNotifyRouteBackfillRow
		if err := tx.Table("lead_mining_notify_routes").
			Select("tenant_id, notify_types, notify_channel, target, notify_user_ids").
			Where("deleted_at IS NULL AND enabled = true").
			Order("id ASC").
			Scan(&routes).Error; err != nil {
			return err
		}
		channelsByUser := map[uint]map[uint]map[string]bool{}
		senderByTenantChannel := map[uint]map[string]uint{}
		for i := range routes {
			row := &routes[i]
			tid := row.TenantID
			if tid == 0 {
				tid = tenant.DefaultTenantID
			}
			channels := backfillNotifyChannels(row)
			if len(channels) == 0 {
				continue
			}
			for _, rawUserID := range row.NotifyUserIDs {
				uid, err := strconv.ParseUint(strings.TrimSpace(rawUserID), 10, 64)
				if err != nil || uid == 0 {
					continue
				}
				if channelsByUser[tid] == nil {
					channelsByUser[tid] = map[uint]map[string]bool{}
				}
				if channelsByUser[tid][uint(uid)] == nil {
					channelsByUser[tid][uint(uid)] = map[string]bool{}
				}
				for _, channel := range channels {
					channelsByUser[tid][uint(uid)][channel] = true
				}
			}
			senderRaw, _, _ := strings.Cut(strings.TrimSpace(row.Target), ":")
			senderID, err := strconv.ParseUint(senderRaw, 10, 64)
			if err != nil || senderID == 0 {
				continue
			}
			if senderByTenantChannel[tid] == nil {
				senderByTenantChannel[tid] = map[string]uint{}
			}
			for _, channel := range channels {
				if channel == model.LeadNotifyChannelInApp {
					continue
				}
				if senderByTenantChannel[tid][channel] == 0 {
					senderByTenantChannel[tid][channel] = uint(senderID)
				}
			}
		}
		now := time.Now()
		order := []string{model.LeadNotifyChannelInApp, model.LeadNotifyChannelWeCom, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelTelegram}
		for tid, users := range channelsByUser {
			for uid, channelSet := range users {
				ordered := make(model.JSONStrings, 0, len(channelSet))
				for _, channel := range order {
					if channelSet[channel] {
						ordered = append(ordered, channel)
					}
				}
				if len(ordered) == 0 {
					continue
				}
				pref := &model.EmployeeNotifyPreference{
					TenantID:   tid,
					UserID:     uid,
					Channels:   ordered,
					EventTypes: model.JSONStrings{model.EmployeeNotifyEventLeadDiscovery},
					CreatedAt:  now,
					UpdatedAt:  now,
				}
				if err := tx.Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "user_id"}},
					DoNothing: true,
				}).Create(pref).Error; err != nil {
					return err
				}
			}
		}
		for tid, senders := range senderByTenantChannel {
			for channel, accountID := range senders {
				groupCode := channel
				if channel == model.LeadNotifyChannelInApp {
					groupCode = ""
				} else {
					groupCode = channelgroup.LegacyChannelGroupCode(channel)
				}
				sender := &model.TenantNotifySender{
					TenantID:          tid,
					GroupCode:         groupCode,
					PlatformAccountID: accountID,
					CreatedAt:         now,
					UpdatedAt:         now,
				}
				if err := tx.Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "group_code"}},
					DoNothing: true,
				}).Create(sender).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func backfillNotifyChannels(row *legacyNotifyRouteBackfillRow) []string {
	seen := map[string]bool{}
	add := func(raw string) {
		channel := backfillNormalizeChannel(raw)
		if channel != "" {
			seen[channel] = true
		}
	}
	if len(row.NotifyTypes) == 0 {
		add(row.NotifyChannel)
	} else {
		for _, raw := range row.NotifyTypes {
			add(raw)
		}
	}
	if len(seen) == 0 {
		add(row.NotifyChannel)
	}
	out := make([]string, 0, len(seen))
	for _, channel := range []string{model.LeadNotifyChannelInApp, model.LeadNotifyChannelWeCom, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelTelegram} {
		if seen[channel] {
			out = append(out, channel)
		}
	}
	return out
}

func backfillNormalizeChannel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "in_app", "inapp":
		return model.LeadNotifyChannelInApp
	case "tg":
		return model.LeadNotifyChannelTelegram
	case "lark":
		return model.LeadNotifyChannelFeishu
	case "wecom", "wecom_cs", "wechat_work", "work_weixin", "qywx":
		return model.LeadNotifyChannelWeCom
	case "feishu":
		return model.LeadNotifyChannelFeishu
	case "telegram":
		return model.LeadNotifyChannelTelegram
	default:
		return ""
	}
}

func (*EmployeeNotifyConfigMigration) Down(context.Context) error { return nil }
