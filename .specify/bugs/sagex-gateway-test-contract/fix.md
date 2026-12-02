# Bug Fix: SageX 测试迁到现役 gateway

- **Slug**: sagex-gateway-test-contract
- **Fixed**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Status**: applied

## Summary

移除仅测试退役 HandleUpload 的文件，新增 gateway 到真实 Inbox/MessageHub 的回归。生产文件未修改。

## Changes

| File | Change | Notes |
|---|---|---|
| `user-server/internal/service/sagex_upload_test.go` | removed | 独用 receipt、旧 ingress、包名 resolver 替身同时退役 |
| `user-server/internal/bridge/handler_gateway_report_test.go` | added | canonical schema、持久化幂等、现行内容策略 |

## Tests Added or Updated

三条新测试分别校验协议拒绝、同批/跨请求重复只保存一行、五种内容的 ACK 与真实数据库结果。复用现有四条 SageX 来源/安装/非法凭据测试。

## Local Verification

同步 master 后 `GOMAXPROCS=2 go build -p 1 ./...` exit 0。首轮 gateway 七条测试 PASS，`ok hivemtk-user/internal/bridge 1.572s`。补全 fixture 的路由规则、反馈表后再验证，最终结果记入 test.md。

## Deviations from Assessment

无。空正文和旧多图占位文本在现行 Inbox 中会按原文保存；本轮仅如实验证，不恢复旧 parse_status 或 NO_TEXT_CONTENT 策略。未知方向用于阻止测试生成 AI，不能把这些用例当成 SageX AI 抑制的唯一证据；来源抑制已有带普通消息正对照的 `inbox_ingress_sagex_test.go`。

## Follow-ups

标准 Service 包尚有独立账号门禁编译/生产回退根因，整项验收仍需继续。
