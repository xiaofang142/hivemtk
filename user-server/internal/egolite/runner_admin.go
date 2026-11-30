package egolite

// EgoRunnerAdminService runner 通道的查询/管理接缝（2026-11-05 二次审计）。
// 把 controller 原先直连的 tokenRepo / kvRepo / registry 操作收进服务层。

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	hrepo "hivemtk-user/internal/repository"
)

// EgoRunnerAdminService runner 令牌、鉴权与在线状态。
type EgoRunnerAdminService struct {
	tokens   EgoRunnerTokenRepository
	kv       hrepo.PlatformConfigKVRepository
	registry *EgoRunnerRegistry
	users    hrepo.SystemUserRepository // 可选：userID → tenantID 解析（F-S061-01）
}

// users 用 variadic 注入，保持老调用方（三参）源码兼容；未注入时 AuthenticateWithTenant
// 退回请求 ctx 解析，on 模式无绑定会 fail-closed。
func NewEgoRunnerAdminService(tokens EgoRunnerTokenRepository, kv hrepo.PlatformConfigKVRepository, registry *EgoRunnerRegistry, users ...hrepo.SystemUserRepository) *EgoRunnerAdminService {
	s := &EgoRunnerAdminService{tokens: tokens, kv: kv, registry: registry}
	if len(users) > 0 {
		s.users = users[0]
	}
	return s
}

// Authenticate 校验 runner 明文令牌（行表优先，KV 双候选兜底）。
func (s *EgoRunnerAdminService) Authenticate(ctx context.Context, plain string) (uint, bool) {
	return NewEgoTokenAuthenticator(s.tokens, s.kv).Authenticate(ctx, plain)
}

// AuthenticateWithTenant 校验令牌并解析归属租户（F-S061-01）。
//
// runner 路由挂在无租户中间件的 engine 上，请求 ctx 没有租户绑定；令牌只证明
// userID，租户必须从系统用户行反查（system scope 豁免隔离 callback）。仓储
// 未注入或读取失败时退回 ctx 解析：off 模式得到默认租户，on 模式得到 0 ⇒ ok=false。
func (s *EgoRunnerAdminService) AuthenticateWithTenant(ctx context.Context, plain string) (userID, tenantID uint, ok bool) {
	userID, ok = s.Authenticate(ctx, plain)
	if !ok {
		return 0, 0, false
	}
	if s.users != nil {
		u, err := s.users.GetByID(tenant.WithSystemScope(ctx), userID)
		if err == nil && u != nil && u.TenantID != 0 {
			return userID, u.TenantID, true
		}
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return userID, 0, false
	}
	return userID, tid, true
}

// StatusFor 用户可见的 runner 状态（admin 看全量）。
func (s *EgoRunnerAdminService) StatusFor(userID uint, isAdmin bool) any {
	return s.registry.StatusFor(userID, isAdmin)
}

// BroadcastUpgrade 向全部在线 runner 下发升级指令，返回通知数。
func (s *EgoRunnerAdminService) BroadcastUpgrade() int {
	return s.registry.BroadcastUpgrade()
}

func (s *EgoRunnerAdminService) ListTokens(ctx context.Context, userID uint) ([]*model.EgoliteRunnerToken, error) {
	return s.tokens.ListByUser(ctx, userID)
}

func (s *EgoRunnerAdminService) IssueToken(ctx context.Context, userID uint, label string) (string, *model.EgoliteRunnerToken, error) {
	return s.tokens.Issue(ctx, userID, label)
}

func (s *EgoRunnerAdminService) RevokeToken(ctx context.Context, id, userID uint) error {
	return s.tokens.Revoke(ctx, id, userID)
}

// RotateFallback 轮换 KV 兜底 token（老部署/单机自用；调用方负责 admin 闸）。
func (s *EgoRunnerAdminService) RotateFallback(ctx context.Context) (string, error) {
	return RotateEgoToken(ctx, s.kv, 0)
}
