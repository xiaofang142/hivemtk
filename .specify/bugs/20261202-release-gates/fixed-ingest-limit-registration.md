# 固定接入请求体上限登记

`HTTPIngestMaxBodySize` 表示既有的 4 MiB 接入请求体安全上界。HTTP handler 的 `http.MaxBytesReader` 仍使用固定 `4 << 20`，本次不修改 handler、上限数值或拒绝超限请求的行为。此前已退休的 `bridge.ingest_max_body_bytes` 没有实际读取点；不能为了通过参数读取检查而开放一个允许扩大未可信载荷资源消耗的热调入口。

本次只向 `scripts/hardcode-tunable.baseline` 登记这一个精确名称。没有刷新整份基线，没有扩大扫描器规则或目录豁免。原有 367 条登记的内容、顺序及既有重复条目保持一致。依照当前源码和配置不保留说明性注释的规则，基线内原有解释移除，其历史依据仍可通过 Git 查阅；本次新增登记的依据保存在本文件。

2026-12-02 UTC+8 验证：

- 10:03:22–10:03:24，完整 `scripts/check-hardcode-tunable.py` 扫描通过。
- 10:05:25–10:05:34，`TestBridgeDefaultsDocConsistency` 及三个子测试通过，无跳过，覆盖 4 MiB 默认值与正值约束，以及同组其他既有默认值。
- 只读比较确认新基线移除新增名称后与原有登记序列完全相同，差异空白检查通过。

此前以 `^TestHTTPIngest` 运行的命令没有匹配任何测试，不作为通过证据；后续使用实际测试名完成补验。日志和结果保存在 `fixed-limit-hardcode-check.log`、`fixed-limit-tests-corrected.log` 与 `fixed-limit-tests-corrected-result.json`。这些局部检查不替代完整发布门禁和生产自然消息验收。
