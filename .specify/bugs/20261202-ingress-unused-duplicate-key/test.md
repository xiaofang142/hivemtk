# 验证记录

## 候选与执行环境

基于干净副本 024e6150fda98c820ebd096726d66a32e75915bc，加本轮独立补丁。补丁 SHA-256 为 fafb21a54b2e0ad41df7bab7dc89c86ded6939cb28f4fb0fa7d79e5cb7363665，未包含其他会话的身份字段插入。2026-12-02 07:47:03–07:48:41+08:00 执行，真实测试 PG 为 127.0.0.1:8217/user_db_test，凭证未留存。

## 结果

- 入站去重、回声、完整身份及落库失败补偿回归：退出 0，23 个顶层测试、共 40 个通过项，无跳过。
- go build ./...：退出 0。
- go vet ./...：退出 0。
- golangci-lint run ./internal/service/... --timeout 5m：退出 1，只剩 chat_visitor.go:796 的 SA9003 空分支；本次 unused 诊断消失。
- 部分回归有测试库缺少 feedback_records 的非致命日志，测试断言仍通过；不把日志描述为完全无告警。

原 unused 发布阻断已清除，范围内回归通过；整体状态为部分验证，不能据此宣称完整发布门通过。完整 audit、lint、Go 测试及部署尚待完成。

原始证据位于 production-journey-20261202/unused-duplicate-key/ 的 regression、build、vet、lint 日志与结果文件。
