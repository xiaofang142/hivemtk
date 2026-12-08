package service

import (
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/ops/model"

	"gorm.io/gorm"
)

func TestUpdateShareSettings_ExpiryValidation(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	screen := &model.DashboardScreen{Name: "分享设置", Code: "share-settings"}
	if err := database.Create(screen).Error; err != nil {
		t.Fatalf("创建大屏失败: %v", err)
	}
	svc := NewDashboardScreenService()

	past := time.Now().Add(-time.Minute)
	if _, err := svc.UpdateShareSettings(ctx, screen.ID, &UpdateShareSettingsRequest{IsPublic: true, ExpiresAt: &past}); !errors.Is(err, ErrShareExpiryNotFuture) {
		t.Fatalf("过期时间在过去应返回 ErrShareExpiryNotFuture，实际 %v", err)
	}
	var unchanged model.DashboardScreen
	if err := database.First(&unchanged, screen.ID).Error; err != nil {
		t.Fatalf("读取大屏失败: %v", err)
	}
	if unchanged.IsPublic || unchanged.ShareExpiresAt != nil {
		t.Fatalf("校验失败时不得写入: is_public=%v expires=%v", unchanged.IsPublic, unchanged.ShareExpiresAt)
	}

	future := time.Now().Add(time.Hour).Truncate(time.Second)
	got, err := svc.UpdateShareSettings(ctx, screen.ID, &UpdateShareSettingsRequest{IsPublic: true, ExpiresAt: &future})
	if err != nil {
		t.Fatalf("设置分享失败: %v", err)
	}
	if !got.IsPublic || got.ShareExpiresAt == nil || !got.ShareExpiresAt.Equal(future) {
		t.Fatalf("分享设置未落库: is_public=%v expires=%v", got.IsPublic, got.ShareExpiresAt)
	}

	cleared, err := svc.UpdateShareSettings(ctx, screen.ID, &UpdateShareSettingsRequest{IsPublic: true})
	if err != nil {
		t.Fatalf("清空过期时间失败: %v", err)
	}
	if cleared.ShareExpiresAt != nil {
		t.Fatalf("传 nil 应清空过期时间，实际 %v", cleared.ShareExpiresAt)
	}

	if _, err := svc.UpdateShareSettings(ctx, 99999, &UpdateShareSettingsRequest{}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("不存在的大屏应返回 ErrRecordNotFound，实际 %v", err)
	}
}

func TestGetPublicScreenWithWidgetsCtx_ExpiryGate(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	svc := NewDashboardScreenService()
	now := time.Now()
	expired := now.Add(-time.Minute)
	active := now.Add(time.Hour)

	cases := []struct {
		name     string
		code     string
		isPublic bool
		expires  *time.Time
		wantErr  bool
	}{
		{name: "公开且未设置过期", code: "pub-never", isPublic: true},
		{name: "公开且未到期", code: "pub-active", isPublic: true, expires: &active},
		{name: "公开但已过期", code: "pub-expired", isPublic: true, expires: &expired, wantErr: true},
		{name: "私有即使未到期", code: "pub-private", isPublic: false, expires: &active, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			screen := &model.DashboardScreen{Name: tc.name, Code: tc.code, IsPublic: tc.isPublic, ShareExpiresAt: tc.expires}
			if err := database.Create(screen).Error; err != nil {
				t.Fatalf("创建大屏失败: %v", err)
			}
			if err := database.Create(&model.DashboardWidget{ScreenID: screen.ID, WidgetType: "chart", Title: "组件"}).Error; err != nil {
				t.Fatalf("创建组件失败: %v", err)
			}

			gotScreen, gotWidgets, err := svc.GetPublicScreenWithWidgetsCtx(ctx, tc.code)
			if tc.wantErr {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					t.Fatalf("应返回 ErrRecordNotFound，实际 %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("公开读取失败: %v", err)
			}
			if gotScreen.Code != tc.code {
				t.Fatalf("读到错误大屏: %s", gotScreen.Code)
			}
			if len(gotWidgets) != 1 {
				t.Fatalf("组件数量应为 1，实际 %d", len(gotWidgets))
			}
		})
	}
}

func TestRevokeShare_InvalidatesOldCode(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	svc := NewDashboardScreenService()
	future := time.Now().Add(time.Hour)
	screen := &model.DashboardScreen{Name: "撤销分享", Code: "revoke-old", IsPublic: true, ShareExpiresAt: &future}
	if err := database.Create(screen).Error; err != nil {
		t.Fatalf("创建大屏失败: %v", err)
	}
	if err := database.Create(&model.DashboardWidget{ScreenID: screen.ID, WidgetType: "chart", Title: "组件"}).Error; err != nil {
		t.Fatalf("创建组件失败: %v", err)
	}

	if _, _, err := svc.GetPublicScreenWithWidgetsCtx(ctx, "revoke-old"); err != nil {
		t.Fatalf("撤销前应可公开读取: %v", err)
	}

	rotated, err := svc.RevokeShare(ctx, screen.ID)
	if err != nil {
		t.Fatalf("撤销分享失败: %v", err)
	}
	if rotated.Code == "revoke-old" || rotated.IsPublic || rotated.ShareExpiresAt != nil {
		t.Fatalf("撤销应轮换 code 并关闭分享: code=%s is_public=%v expires=%v", rotated.Code, rotated.IsPublic, rotated.ShareExpiresAt)
	}
	if _, _, err := svc.GetPublicScreenWithWidgetsCtx(ctx, "revoke-old"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("旧 code 撤销后应不可读，实际 %v", err)
	}

	if _, err := svc.UpdateShareSettings(ctx, screen.ID, &UpdateShareSettingsRequest{IsPublic: true}); err != nil {
		t.Fatalf("重新分享失败: %v", err)
	}
	if _, _, err := svc.GetPublicScreenWithWidgetsCtx(ctx, rotated.Code); err != nil {
		t.Fatalf("重新分享后新 code 应可读: %v", err)
	}
}
