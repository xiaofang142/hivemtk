# Bug Assessment: 发布依赖中的平台代理上下文开关遗漏

- Slug: lead-workbench-release-proxy-env-20261203
- Created: 2026-12-03
- Verdict: valid

## Reproduction and Root Cause

完整 `make audit` 在 `check-env-coverage.py` 报 `LLM_PROXY_CONTEXT_V2_ENABLED` 未登记。完整阅读 `llm_platform_proxy.go` 后确认该键只控制平台代理上下文协议版本，缺省与 false 都禁用，只有 1/true/yes/on 启用，已有 `llm_proxy_context_flag_test.go` 验证默认关闭与显式开启。

## Remediation and Scope

只在 `.env-example` 登记 `LLM_PROXY_CONTEXT_V2_ENABLED=false`，不改真实环境、代理协议或运行逻辑。使用两道环境覆盖门、再运行完整 audit；作为本模块发布依赖独立提交。拒绝添加豁免掩盖未登记的生产键。
