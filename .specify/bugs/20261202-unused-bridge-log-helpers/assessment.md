# 桥接日志旧助手导致 lint 阻断

候选 `38dbe0e98e18c8b369df2fbc38d6b20ebf233b42` 的完整 `make lint` 退出 2，其中 `bridge_helpers.go` 的 `maskTokenBridge`、`itoa`、`describeUpstreamQuery` 已无生产调用。日志隐私修复删除了最后一处使用，现有测试仍只验证旧日志格式。

已完整阅读助手文件及其测试，并检索 bridge 包全部 Go 文件。保留实际使用的账号归属回调及历史消息转换回归，只删除三个旧助手、专用测试及随之失效的导入。不会恢复凭证前缀或查询参数日志。

本项只修改 `user-server/internal/bridge/bridge_helpers.go`、`bridge_helpers_test.go` 和本目录记录。两个 Go 文件开始时均无其他会话差异。验证采用真实 PostgreSQL 的 bridge 包回归、bridge lint 和构建；其余完整门禁仍单独判定。
