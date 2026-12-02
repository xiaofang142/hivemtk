# Bug Assessment: SageX 上传测试仍消费已退役契约

- **Slug**: sagex-gateway-test-contract
- **Created**: 2026-12-03
- **Source**: 本轮旧测试最小迁移授权及标准 Service 编译日志
- **Verdict**: valid
- **Severity**: medium

## Report

`sagex_upload_test.go` 引用已删除的 receipt store、三参数构造、HandleUpload 和旧 ACK。用户要求保留有效覆盖，迁到当前入口，不恢复退役路径。

## Symptom and Reproduction

`GOMAXPROCS=2 go test -p 1 -count=1 -run '^$' ./internal/service` 编译失败。既有证据为工作区相邻 `lead-workbench-fallback-evidence-20261203/service-after-normalizer-compile.log`，包含 `undefined: SageXEventReceiptStore`、`undefined: SageXIngress`、构造参数过多等错误。

## Suspected Code Paths

- `user-server/internal/service/sagex_upload_test.go`：全部旧上传测试和替身，仅在此文件使用。
- `user-server/internal/service/sagex_upload.go`：现行仅 installation 管理，已无上报方法。
- `user-server/internal/bridge/handler_http.go`：HandleGateway 是现役消息入口，校验 canonical schema，按识别码绑定身份，逐消息生成 ACK。
- `user-server/internal/bridge/handler_gateway_sagex_test.go`：现有真实 PG 鉴权、来源及安装绑定边界测试。
- `user-server/internal/service/inbox_ingress.go`：按持久化消息身份去重，placeholder 和媒体的现行处理不同于旧上传策略。

## Root Cause Hypothesis

置信度高。`ab9d65fa4` 已删除旧上报实现，但测试未迁移。恢复 receipt 或旧包映射将引入第二入口，违背现行契约。当前 master 的 `b943d65c3` DTO 补丁已同步到本分支，直接验证现入口。

## Proposed Remediation

移除旧上传测试文件及其独用替身，将有价值行为移到 bridge 包新测试文件。复用现有鉴权和来源测试；新增 canonical schema 拒绝、真实 Inbox 同批及重发去重、实际非文本/空正文处理。使用真实 PG 的 MessageHub 行数和正文验证，不以 mock 的 duplicate 返回值冒充幂等。

**Files likely to change**:

- `user-server/internal/service/sagex_upload_test.go`：删除退役测试。
- `user-server/internal/bridge/handler_gateway_report_test.go`：新增当前入口回归。

**Tests to add or update**:

- 非 canonical schema 在调用 Inbox 前拒绝。
- 相同 event_id 同批及跨请求重发只产生一行，ACK 为 accepted/duplicate。
- placeholder 不落库、真实媒体只落库；空正文和未识别占位符按当前实现保存原文，不伪造文字。
- 现有鉴权、QQ/微信来源、安装边界用例一起运行。

## Retired or Changed Coverage

| 旧行为 | 现契约与验证边界 |
|---|---|
| installation token 鉴权 | 识别码证明账号及租户；已有 gateway 鉴权测试 |
| schema 1.0、batch_id 必填 | 仅 canonical schema；已无 batch_id 入参 |
| 同批重复全部不 ACK | 每条 ACK；第二条 duplicate |
| 独立 receipt 重发幂等 | Inbox 持久化消息身份去重 |
| 包名映射 QQ/微信及拒绝未知包 | 认证账号确定渠道；包名仅元数据，已有来源测试 |
| parse_status、NO_TEXT_CONTENT、BUILD_EVENT | 字段及旧错误码已退役；验证现行 placeholder/媒体/原文行为 |

## Risks & Considerations

只迁移测试，不改生产策略。测试只覆盖 gateway 到 Inbox/MessageHub 的边界，不声称 Android 采集、通知数组接入或旧 receipt 仍存在。Service 另有账号门控测试编译依赖，标准包结果须独立报告。

## Open Questions

无。本轮不引入新的空正文或包名过滤策略。
