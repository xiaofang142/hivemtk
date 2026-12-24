package router

import (
	"context"
	"errors"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

// operationLogSink 审计 sink：经 OperationLogService 落库（Router 不直连 Repository）
type operationLogSink struct {
	svc *service.OperationLogService
}

func (s operationLogSink) Save(ctx context.Context, entry *middleware.AuditEntry) error {
	return s.svc.Create(ctx, &model.OperationLog{
		TenantID:   entry.TenantID,
		UserID:     entry.UserID,
		Username:   entry.Username,
		Action:     entry.Action,
		Module:     entry.Module,
		Resource:   entry.Resource,
		ResourceID: entry.ResourceID,
		Detail:     entry.Detail,
		IP:         entry.IP,
		UserAgent:  entry.UserAgent,
	})
}

// resolveChannelCtx 渠道解析用的作用域选择。
//
// 未绑定租户时走 SystemScope：channel 行本身就是租户线索，公开路由此刻还没有上下文，
// 不加系统作用域的话 on 模式下连查都查不到（隔离 callback 对无绑定 ctx fail-closed）。
//
// 已绑定时**保持绑定**：访客链按 tenant_code 定过租户、或上游已经由别的渠道行自证过，
// 此时再退到 SystemScope 等于在跨租户 union 里重新挑一行——同名的 default/卡片渠道
// 会挑到别的租户，于是"上下文说 A、渠道行是 B"。绑定态的读取天然限定在本租户。
func resolveChannelCtx(ctx context.Context) context.Context {
	if tid, bound := tenant.FromContext(ctx); bound && tid != 0 {
		return ctx
	}
	return tenant.WithSystemScope(ctx)
}

// tenantCodeResolver 装配层适配器：把租户短码解析交给中间件窄接口。
//
// 三处公开入口共用（访客 HTTP 链、访客 WS、MCP 单值凭证）——它们是同一件事：
// 调用方在没有登录态时自己声明"我属于哪个租户"。
func tenantCodeResolver(ctx context.Context, code string) (uint, error) {
	return service.NewTenantService().ResolvePublicTenantID(ctx, code)
}

// injectMiddlewarePorts 装配中间件侧的窄接口。
func injectMiddlewarePorts(gormDB *gorm.DB) {
	middleware.SetPermChecker(service.NewPermissionService())
	middleware.SetAuditSink(operationLogSink{svc: service.NewOperationLogService()})
}

// channelAccountIdentifyResolver 装配层适配器：识别码 → 渠道账号。
//
// 访客链（web_embed）的账号识别入口，取代 chatChannelResolver 的 AppKey 路径。
// 权威解析仍是 service.ChannelResolver.ResolveByIdentifyCode —— 与 Bridge/SageX/Webhook
// 同一函数；本适配器只做「service 类型 → middleware 视图」的字段搬运，
// 不引入任何第二套识别逻辑。
type channelAccountIdentifyResolver struct {
	svc     *service.ChannelResolver
	chatSvc *service.ChatChannelService
}

// ResolveChannelAccountByIdentifyCode 按识别码解析渠道账号。
func (r channelAccountIdentifyResolver) ResolveChannelAccountByIdentifyCode(ctx context.Context, code string) (*middleware.ChannelAccountView, error) {
	if r.svc == nil || r.chatSvc == nil {
		return nil, service.ErrChannelIdentityUnresolved
	}
	// 识别码解析不依赖登录态：渠道行本身就是租户线索，公开入口此刻还没有上下文。
	resolved, err := r.svc.ResolveByIdentifyCode(resolveChannelCtx(ctx), code)
	if err != nil {
		return nil, err
	}
	if resolved == nil {
		return nil, service.ErrChannelIdentityUnresolved
	}
	channelCtx := tenant.OnlyTenant(ctx, resolved.TenantID)
	ch, err := r.chatSvc.GetByLinkedAccountID(channelCtx, resolved.AccountID)
	if err != nil {
		if errors.Is(err, service.ErrChatChannelNotFound) || errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, middleware.ErrChannelDisplayConfigMissing
		}
		if errors.Is(err, repository.ErrChatChannelBindingAmbiguous) {
			return nil, middleware.ErrChannelDisplayConfigAmbiguous
		}
		return nil, err
	}
	if ch == nil || ch.TenantID != resolved.TenantID || ch.LinkedAccountID == nil || *ch.LinkedAccountID != resolved.AccountID {
		return nil, service.ErrChannelIdentityInvalid
	}
	return &middleware.ChannelAccountView{
		AccountID:      resolved.AccountID,
		ChannelID:      resolved.ChannelID,
		ChatChannelID:  ch.ChannelID,
		GroupCode:      resolved.GroupCode,
		ChannelCode:    resolved.ChannelCode,
		ChannelName:    ch.ChannelName,
		IdentifyCode:   resolved.IdentifyCode,
		TenantID:       resolved.TenantID,
		Active:         resolved.AccountID != 0 && resolved.TenantID != 0 && service.ChatChannelIsActive(ch),
		AllowedOrigins: service.ChatChannelAllowedOriginsList(ch),
	}, nil
}
