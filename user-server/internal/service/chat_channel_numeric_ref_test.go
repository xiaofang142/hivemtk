// F-S078-02：数字主键引用只在已绑定租户的上下文里成立。
// 公开访客链在绑定租户之前以系统作用域解析 channel_ref，若接受自增主键，
// 匿名调用方就能凭 id 认领任意租户的渠道，进而把会话/AI/KB 消耗写进别人租户。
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

// fakeChatChannelStore 只覆盖作用域判据会走到的两个读取方法。
// 其余方法由嵌入的 nil 接口提供：一旦测试假设之外的路径被调用会立刻 panic，
// 正好暴露"系统作用域仍然走到了主键读取"这类回归。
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

// isolateChannelKeyGuard 关掉 guardSystemScopeChannelKey 的全局 DB 句柄，
// 让本文件完全不连库：命中歧义守卫时按"无库"分支直接放行到仓储读取。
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
		// 若数字分支被调用，它会"成功"命中别人的渠道——正是要挡住的形态。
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
