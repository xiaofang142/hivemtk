package repository

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func TestChatChannelLinkedAccountLookup(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	database := testutil.NewTestDB(t, &model.ChatChannel{})
	repo := NewChatChannelRepositoryWithDB(database)
	accountID := uint(201)
	rows := []model.ChatChannel{
		{TenantID: 11, ChannelID: "display-a", AppKey: "app-a", ChannelName: "A", LinkedAccountID: &accountID},
		{TenantID: 12, ChannelID: "display-b", AppKey: "app-b", ChannelName: "B", LinkedAccountID: &accountID},
	}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"tenant-a", tenant.WithTenantID(context.Background(), 11), "display-a"},
		{"tenant-b", tenant.WithTenantID(context.Background(), 12), "display-b"},
		{"unbound", context.Background(), ""},
		{"system", tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 11)), ""},
		{"other-tenant", tenant.WithTenantID(context.Background(), 13), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.GetByLinkedAccountID(tc.ctx, accountID)
			if tc.want == "" {
				if !errors.Is(err, gorm.ErrRecordNotFound) || got != nil {
					t.Fatalf("unexpected identity: %+v, %v", got, err)
				}
				return
			}
			if err != nil || got == nil || got.ChannelID != tc.want {
				t.Fatalf("got %+v, %v; want %s", got, err, tc.want)
			}
		})
	}
	ctx := tenant.WithTenantID(context.Background(), 11)
	duplicate := model.ChatChannel{TenantID: 11, ChannelID: "display-duplicate", AppKey: "app-duplicate", ChannelName: "duplicate", LinkedAccountID: &accountID}
	if err := database.WithContext(ctx).Create(&duplicate).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetByLinkedAccountID(ctx, accountID); !errors.Is(err, ErrChatChannelBindingAmbiguous) || got != nil {
		t.Fatalf("ambiguous binding accepted: %+v, %v", got, err)
	}
}
