package service

import (
	"context"
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

func seedCanonicalOutboundAccount(t *testing.T, db *gorm.DB, tenantID uint, channelCode, name string) string {
	t.Helper()
	sys := tenant.WithSystemScope(context.Background())
	acc := &model.ChannelAccount{
		TenantID: tenantID, GroupCode: canonicalTestGroupCode(channelCode), Name: name,
		IdentifyCode: fmt.Sprintf("canonical-%s-%d-%s", channelCode, tenantID, name),
		Status:       1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := db.WithContext(sys).Create(acc).Error; err != nil {
		t.Fatalf("播种 canonical 账号失败: %v", err)
	}
	return fmt.Sprintf("%d", acc.ID)
}
