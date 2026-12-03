# Bug Assessment: SageX 数组测试仍调用退役上传展开器

- **Slug**: sagex-normalizer-test-contract-20261203
- **Created**: 2026-12-03
- **Verdict**: valid
- **Source**: 第1项标准 Service 编译依赖

## Symptom and Reproduction

`go test -p 1 -count=1 -run '^$' ./internal/service` 编译失败，`lead_mining_sagex_test.go` 引用已不存在的 `SageXEventItem`、`SageXRawNotification` 和 `buildNormalizedMessageEvents`。证据：外部目录 `../lead-workbench-fallback-evidence-20261203/service-standard-dependencies-baseline.log`。

## Root Cause

提交 `ab9d65fa411549ab381dfd510b04f52ad15b929e` 明确退役 SageX 独立上传与消息展开链。测试未同步迁移，随后从 P1 文件拆出仅保全了断言，没有修复契约。现行 `lead_notification_normalize.go` 保留 `NormalizeSageXNotificationMessages`，输入来自明确的通知 messages/historic_messages 数组；它生成规范消息而不是 MessageEvent。目前仓内只有测试调用该纯函数，不能声称它已接入 canonical gateway 或持久化。

## Proposed Remediation

仅将该测试迁到现存纯函数，验证消息数组按来源展开、重叠去重、成员及时间保持、无方向依据时 unknown、历史/live 来源以及重复转换的稳定源 ID。明确区分通知事件 ID 与源消息 ID。保留原始消息内容，不重建已经退役的 primary 正文过滤或安装命名空间 EventID 适配器。

## Files likely to change

- `user-server/internal/service/lead_mining_sagex_test.go`
- 本根因 assessment、fix、test 报告。

不修改生产 normalizer、上传服务、gateway、DTO 或其他源码。

## Verification and Limits

文件级执行现存上传类型文件、normalizer 和本测试；其后重新运行标准 Service 编译。前者只验证纯函数，不能替代标准包，更不能证明通知数组已经经过 gateway 入库。其他旧测试接口仍会阻断标准包，逐根因处理。
