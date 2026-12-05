# 配置与 Webhook 测试隔离

范围为 T2 组合中的 `proxy_transport_test.go` 与 `r48_webhook_secret_mask_test.go`。产品代理、Webhook 创建逻辑、SSRF 防线和网络沙箱不调整。

ce7 全量原始结果为 23623 run、23579 pass、42 skip、2 fail。代理测试仅清理四个代理地址变量，继承受控执行器的 `NO_PROXY=*` 与 `no_proxy=*`，导致环境代理决策返回空。20cae 单项复现于 2026-12-05 23:27:20 至 23:27:21，1 run、1 fail。

Webhook 测试以需要 DNS 的 example.com 作为成功夹具，未检查 HTTP 响应便查库。015649 仅增加响应诊断断言后，于 23:31:25 至 23:32:00 实际返回 HTTP 400、`INVALID_PARAM_1001`、`主机解析失败: example.com`。这发生于 URL 校验阶段，先于创建和落库；并非 secret 脱敏或数据库故障。

原始记录位于工作区 `internal-docs/t2-acceptance-20261205/` 的 `combined-20cae-proxy-red-20261205-232720.*`、`combined-015649-webhook-response-red-20261205-233125.*`。结果、JSONL 和源码 patch 均保留，不重跑旧全量以获取已有结果。
