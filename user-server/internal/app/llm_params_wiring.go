package app

import (
	"context"

	llmpkg "hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/authctx"
	"hivemtk-user/internal/service"
)

// globalOverrideConfigParams 是装配层对参数中心的最小依赖。
// 全局 override 必须写平台默认行：管理端 JWT 带租户上下文，写租户行会让
// 平台级读取点永远看不到新值（线上 PUT 400 的根因）。
type globalOverrideConfigParams interface {
	GetString(ctx context.Context, group, key, fallback string) string
	UpdateValue(ctx context.Context, group, key, newValue string, actorID uint) error
	UpdateValueIfVersion(ctx context.Context, group, key, newValue, expectedVersion string, actorID uint) error
	UpdatePlatformDefault(ctx context.Context, group, key, newValue string, actorID uint) error
}

// WireLLMConfigParams 把参数中心的 llm.global_override 接进 aiagent/llm。
//
// 与 embedding 那批同构：两缝（读口+写口），写侧必须经 ConfigParamService
// 才有值类型校验、缓存失效和变更审计；本包不能反向 import service，
// 所以读写口由装配层注入闭包。Get*/UpdatePlatformDefault 调用与键名字面量写在同一行
// （scripts/check-config-param-readpoints.py 认的就是这个形状）。
//
// 返回本批接上的键名列表，供启动日志与装配层测试断言。
func WireLLMConfigParams() []string {
	return wireLLMConfigParamsWith(service.GlobalConfigParam())
}

func wireLLMConfigParamsWith(cp globalOverrideConfigParams) []string {
	llmpkg.SetLLMOverrideProvider(func(ctx context.Context) string {
		return cp.GetString(ctx, "llm", "global_override", "")
	})

	llmpkg.SetLLMOverrideWriter(func(ctx context.Context, raw string, actorID uint) error {
		// F-S079-01：这是平台级写口的装配点，上下文在这里显式声明平台运营方意图。
		// 依据：llm.global_override 是全部署共享值（读取点固定用 context.Background()），
		// 写侧唯一入口是挂在 PlatformOperatorMiddleware 之上的 PUT /api/llm/llm-config；
		// aiagent/llm 无法反向依赖 service，写入口在包内以 context.Background() 起 ctx，
		// 请求上的标记传不过来，所以由装配层补标记。service 侧仍 fail-closed：
		// 没走到本闭包的直接调用拿不到标记，一律拒绝。
		return cp.UpdatePlatformDefault(authctx.WithPlatformOperator(ctx), "llm", "global_override", raw, actorID)
	})

	return []string{"llm.global_override"}
}
