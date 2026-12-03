# Bug Fix: SageX 数组测试迁移到现存转换层

- **Slug**: sagex-normalizer-test-contract-20261203
- **Fixed**: 2026-12-03
- **Assessment**: ./assessment.md
- **Status**: applied

## Summary

逐文件完整审核 `lead_mining_sagex_test.go`、`sagex_upload.go` 和 `lead_notification_normalize.go` 后，仅修改测试。用现存 `SageXNotificationUpload` 调用 `NormalizeSageXNotificationMessages`，不恢复退役上传 API。

## Changes

测试继续验证历史/live 数组、重叠去重、成员及时间、未知方向与重发稳定源 ID。通知级 EventID 与源消息 ID 分开验证。旧 primary 正文排除、安装级 MessageEvent 命名空间和 ingress 入库已随 `ab9d65fa4` 删除，本次不伪造这些行为。

## Local Verification

`GOMAXPROCS=2 go test -p 1 -count=1 -v internal/service/sagex_upload.go internal/service/lead_notification_normalize.go internal/service/lead_mining_sagex_test.go internal/service/lead_notification_normalize_test.go`：3 个用例 PASS，`ok command-line-arguments 0.021s`。

标准 Service 编译仍失败于其他旧接口；本测试已不再出现在编译错误中。

## Deviations from Assessment

无。生产代码未改，转换函数目前没有生产调用，不代表 gateway 入库。
