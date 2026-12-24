package service

import (
	"context"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
)

func seedCanonicalOutboundAccount(t *testing.T, db *gorm.DB, tenantID uint, channelCode, name string) string {
	t.Helper()
	sys := tenant.WithSystemScope(context.Background())
	var ch model.Channel
	if err := db.WithContext(sys).Where("tenant_id = ? AND code = ?", tenantID, channelCode).First(&ch).Error; err != nil {
		ch = model.Channel{TenantID: tenantID, Name: channelCode, Code: channelCode, Type: "dm", Enabled: true}
		if err := db.WithContext(sys).Create(&ch).Error; err != nil {
			t.Fatalf("播种 canonical 渠道失败: %v", err)
		}
	}
	acc := &model.ChannelAccount{
		TenantID: tenantID, GroupCode: channelgroup.LegacyChannelGroupCode(channelCode), Name: name,
		IdentifyCode: fmt.Sprintf("canonical-%s-%d-%s", channelCode, tenantID, name),
		Status:       1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := db.WithContext(sys).Create(acc).Error; err != nil {
		t.Fatalf("播种 canonical 账号失败: %v", err)
	}
	return fmt.Sprintf("%d", acc.ID)
}
