package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type linkedAccountChatChannelStore struct {
	chatChannelStore
	lookup func(context.Context, uint) (*model.ChatChannel, error)
	calls  int
}

func (s *linkedAccountChatChannelStore) GetByLinkedAccountID(ctx context.Context, accountID uint) (*model.ChatChannel, error) {
	s.calls++
	return s.lookup(ctx, accountID)
}

// 身份主键、展示主键与渠道 UUID 分离，状态和 origins 必须来自实际展示行。
func TestChatChannelGetByLinkedAccountID_AuthenticatedTenantOnly(t *testing.T) {
	accountID := uint(201)
	want := &model.ChatChannel{
		ID: 301, TenantID: 7, ChannelID: "widget-channel-uuid", LinkedAccountID: &accountID,
		Status: model.ChatChannelStatusDisabled, AllowedOrigins: "https://widget.example.test",
	}
	store := &linkedAccountChatChannelStore{lookup: func(ctx context.Context, got uint) (*model.ChatChannel, error) {
		id, bound := tenant.FromContext(ctx)
		if !bound || id != 7 || tenant.IsSystemScope(ctx) || got != accountID {
			t.Fatalf("必须传递已认证账号和原租户域: tenant=%d bound=%v account=%d", id, bound, got)
		}
		return want, nil
	}}
	svc := &ChatChannelService{repo: store}
	got, err := svc.GetByLinkedAccountID(tenant.WithTenantID(context.Background(), 7), accountID)
	if err != nil || got != want || store.calls != 1 {
		t.Fatalf("应返回真实展示行供中间件检查状态与 origins: got=%+v calls=%d err=%v", got, store.calls, err)
	}
	for _, tc := range []struct {
		name      string
		ctx       context.Context
		accountID uint
	}{
		{"missing_tenant", context.Background(), accountID},
		{"system_scope", tenant.WithSystemScope(context.Background()), accountID},
		{"tenant_and_system_scope", tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 7)), accountID},
		{"zero_account", tenant.WithTenantID(context.Background(), 7), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.GetByLinkedAccountID(tc.ctx, tc.accountID)
			if err == nil || got != nil || store.calls != 1 {
				t.Fatalf("无显式租户身份时不得查询仓储: got=%+v calls=%d err=%v", got, store.calls, err)
			}
		})
	}
}

// 仓储的 not-found/歧义错误直接传播；错误账号或租户不能被包装成有效身份。
func TestChatChannelGetByLinkedAccountID_RejectsInvalidOrAmbiguousResult(t *testing.T) {
	accountID, otherAccountID := uint(201), uint(202)
	ambiguous := errors.New("linked_account_id 匹配多个展示渠道")
	for _, tc := range []struct {
		name string
		row  *model.ChatChannel
		err  error
	}{
		{"missing", nil, nil},
		{"ambiguous", nil, ambiguous},
		{"foreign_tenant", &model.ChatChannel{ID: 301, TenantID: 8, ChannelID: "widget", LinkedAccountID: &accountID}, nil},
		{"foreign_account", &model.ChatChannel{ID: 301, TenantID: 7, ChannelID: "widget", LinkedAccountID: &otherAccountID}, nil},
		{"unlinked", &model.ChatChannel{ID: 301, TenantID: 7, ChannelID: "widget"}, nil},
		{"empty_uuid", &model.ChatChannel{ID: 301, TenantID: 7, LinkedAccountID: &accountID}, nil},
		{"zero_primary_key", &model.ChatChannel{TenantID: 7, ChannelID: "widget", LinkedAccountID: &accountID}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &linkedAccountChatChannelStore{lookup: func(context.Context, uint) (*model.ChatChannel, error) { return tc.row, tc.err }}
			got, err := (&ChatChannelService{repo: store}).GetByLinkedAccountID(tenant.WithTenantID(context.Background(), 7), accountID)
			if err == nil || got != nil || store.calls != 1 {
				t.Fatalf("无效或歧义展示配置必须拒绝: got=%+v err=%v", got, err)
			}
			if tc.err != nil && !errors.Is(err, tc.err) {
				t.Fatalf("仓储错误必须保留: got=%v want=%v", err, tc.err)
			}
		})
	}
	if got, err := (&ChatChannelService{repo: &fakeChatChannelStore{}}).GetByLinkedAccountID(tenant.WithTenantID(context.Background(), 7), accountID); err == nil || got != nil {
		t.Fatalf("未装配窄仓储接口必须拒绝: got=%+v err=%v", got, err)
	}
}
