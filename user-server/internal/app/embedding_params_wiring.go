package app

import (
	"context"

	llmpkg "hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/authctx"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

// WireEmbeddingConfigParams 把参数中心的 embedding.global_override 接进 aiagent/llm。
//
// 这一条与其它组的形状不同：它有**两**条缝，一读一写。原因是写侧原本是一条
// `INSERT INTO system_kv_config … ON CONFLICT` 的裸 SQL（D12 要拦的就是这个形状），
// 而参数中心的写侧必须经 ConfigParamService 才有值类型校验、缓存失效和变更审计 ——
// 只接读口会把"管理端在线改"这半边留在旧路径上，那份配置就同时住在两张表里。
//
// aiagent/llm 不能反向 import service（service 已经 import 它，会成环），
// 所以和 channelbot / agent_llm 两批一样在装配层注入闭包。
//
// 全局 override 必须写平台默认行；管理端 JWT 带租户上下文时 UpdateValue 会写
// tenant_config_params，平台级读取点看不到，线上 PUT 400 即由此产生。
//
// Get*/UpdatePlatformDefault 调用与键名字面量写在同一行：
// scripts/check-config-param-readpoints.py 认的就是这个形状。
//
// 返回本批接上的键名列表，供启动日志与装配层测试断言。
func WireEmbeddingConfigParams() []string {
	return wireEmbeddingConfigParamsWith(service.GlobalConfigParam())
}

func wireEmbeddingConfigParamsWith(cp globalOverrideConfigParams) []string {
	llmpkg.SetEmbeddingOverrideProvider(func(ctx context.Context) string {
		return cp.GetString(ctx, "embedding", "global_override", "")
	})

	llmpkg.SetEmbeddingOverrideWriter(func(ctx context.Context, raw string, actorID uint) error {
		// F-S079-01：平台级写口装配点，显式声明平台运营方意图。依据同 llm 那批：
		// embedding.global_override 是部署共享值，写侧唯一入口是挂
		// PlatformOperatorMiddleware 的 PUT /api/llm/embedding-config；aiagent/llm
		// 在包内用 context.Background() 起 ctx，请求标记传不过来，只能由装配层补。
		return cp.UpdatePlatformDefault(authctx.WithPlatformOperator(ctx), "embedding", "global_override", raw, actorID)
	})

	llmpkg.SetEmbeddingTenantOverrideProvider(func(ctx context.Context, tenantID uint) string {
		return cp.GetString(tenant.OnlyTenant(ctx, tenantID), "embedding", "tenant_override", "")
	})

	llmpkg.SetEmbeddingTenantOverrideWriter(func(ctx context.Context, tenantID uint, raw string, actorID uint) error {
		return cp.UpdateValue(tenant.OnlyTenant(ctx, tenantID), "embedding", "tenant_override", raw, actorID)
	})
	llmpkg.SetEmbeddingTenantOverrideGuardedWriter(func(ctx context.Context, tenantID uint, raw string, actorID uint, expectedVersion string) error {
		return cp.UpdateValueIfVersion(tenant.OnlyTenant(ctx, tenantID), "embedding", "tenant_override", raw, expectedVersion, actorID)
	})

	return []string{"embedding.global_override", "embedding.tenant_override"}
}
