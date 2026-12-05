package service

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/dbstate"
	"hivemtk-user/internal/pkg/tenant"
)

type fakeChatChannelStore struct {
	chatChannelStore
	getByIDCalls     int
	getByIDFn        func(ctx context.Context, id uint) (*model.ChatChannel, error)
	getByChannelIDFn func(ctx context.Context, channelID string) (*model.ChatChannel, error)
}

func (f *fakeChatChannelStore) GetByID(ctx context.Context, id uint) (*model.ChatChannel, error) {
	f.getByIDCalls++
	return f.getByIDFn(ctx, id)
}

func (f *fakeChatChannelStore) GetByChannelID(ctx context.Context, channelID string) (*model.ChatChannel, error) {
	return f.getByChannelIDFn(ctx, channelID)
}

func isolateChannelKeyGuard(t *testing.T) {
	t.Helper()
	prev := dbstate.Get()
	dbstate.Set(nil)
	t.Cleanup(func() { dbstate.Set(prev) })
}

func setChannelTenantMode(t *testing.T, mode tenant.Mode) {
	t.Helper()
	prev := tenant.CurrentMode()
	tenant.SetMode(mode)
	t.Cleanup(func() { tenant.SetMode(prev) })
}

func TestGetByChannelIDRejectsNumericRefInSystemScope(t *testing.T) {
	setChannelTenantMode(t, tenant.ModeOn)
	isolateChannelKeyGuard(t)

	fake := &fakeChatChannelStore{
		getByIDFn: func(_ context.Context, id uint) (*model.ChatChannel, error) {
			return &model.ChatChannel{ID: id, TenantID: 7, ChannelID: "5"}, nil
		},
		getByChannelIDFn: func(_ context.Context, _ string) (*model.ChatChannel, error) {
			return nil, gorm.ErrRecordNotFound
		},
	}
	svc := &ChatChannelService{repo: fake}

	ctx := tenant.WithSystemScope(context.Background())
	ch, err := svc.GetByChannelID(ctx, "5")
	if err == nil {
		t.Fatal("系统作用域下数字主键引用必须被拒绝，实际返回成功")
	}
	if ch != nil {
		t.Fatalf("系统作用域下不应返回渠道，实际 channel=%+v", ch)
	}
	if !errors.Is(err, ErrChatChannelNotFound) {
		t.Fatalf("错误应为 ErrChatChannelNotFound，实际 %v", err)
	}
	if fake.getByIDCalls != 0 {
		t.Fatalf("系统作用域下不得调用 GetByID，实际调用 %d 次", fake.getByIDCalls)
	}
}

func TestGetByChannelIDAllowsNumericRefWhenTenantBound(t *testing.T) {
	setChannelTenantMode(t, tenant.ModeOn)
	isolateChannelKeyGuard(t)

	want := &model.ChatChannel{ID: 5, TenantID: 7, ChannelID: "5"}
	fake := &fakeChatChannelStore{
		getByIDFn: func(_ context.Context, id uint) (*model.ChatChannel, error) {
			if id != 5 {
				t.Fatalf("GetByID id=%d，期望 5", id)
			}
			return want, nil
		},
		getByChannelIDFn: func(_ context.Context, _ string) (*model.ChatChannel, error) {
			return nil, gorm.ErrRecordNotFound
		},
	}
	svc := &ChatChannelService{repo: fake}

	ctx := tenant.WithTenantID(context.Background(), 7)
	ch, err := svc.GetByChannelID(ctx, "5")
	if err != nil {
		t.Fatalf("已绑定租户时数字主键引用应成功: %v", err)
	}
	if ch != want {
		t.Fatalf("返回的渠道不是 GetByID 命中的行: %+v", ch)
	}
	if fake.getByIDCalls != 1 {
		t.Fatalf("已绑定租户时应调用 GetByID 1 次，实际 %d 次", fake.getByIDCalls)
	}
}
