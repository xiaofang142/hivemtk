# WebSocket 门禁修复

全树引用检查确认 `Client.onConnectInflight` 和 `Client.sendWithTimeout` 只有定义，没有生产或测试调用。移除这两项及不再需要的 atomic 导入，保留实际非阻塞发送、关闭、租户分桶和重连处理路径。

基线完整 lint 已复现两项 unused 失败。2026-12-02 09:10:46–09:10:56+08:00，修复后的 WebSocket 包 74 项测试通过，无跳过；包 lint 退出 0。原始日志保存在独立采证目录的 websocket-test.log、websocket-lint.log 和 websocket-validation.json。

该结果只完成 WebSocket 门禁项，不代表完整发布门或生产上线完成。
