# GEO 测试隔离验证

## 环境与归属

所有下列结果归属于基线 `08dccfc16ad2b57249a50347dbda59e8f66b8407` 加四个测试文件补丁；最终源码补丁 SHA-256 为 `eb9d869e5907c4a809d8a05e27737302207bf6ad7efc00d588fb2baa33f129b2`。每次执行均检查开始、结束 SHA、源码文件摘要和补丁，未发现执行期间源码变化。

使用本地 Go 1.27.4、任务私有 GOCACHE、原资源门、GOMAXPROCS=2 和 -p 1。测试子进程使用已验证的回环网络沙箱，清除继承代理及真实模型 opt-in。数据库只使用 `mtk-postgres-test` 的 `127.0.0.1:8217/user_db_test` 及测试工具在该实例中创建的专用库；凭据仅在子进程内存中读取，日志脱敏。

外层证据目录：`/Users/xiaofang/Documents/www/go/hivemtk/internal-docs/t2-acceptance-20261205/`。表中的文件名均相对于该目录，每个阶段保留 JSON、完整日志和源码补丁。

## 本轮执行结果

| 阶段 | 2026-12-05 本地时间（+08） | 实际结果 | 证据前缀 |
|---|---|---|---|
| 原入口行为回归红灯 | 13:41:03—13:41:37 | 退出 1；四种非 opt-in 值未跳过，显式 1 通过 | `user-geo-optin-red-134103` |
| opt-in 最小补丁绿灯 | 13:46:16—13:46:31 | 退出 0；7 个通过、4 个预期跳过事件 | `user-geo-optin-green-134616` |
| 扩展后的 GEO 整包 | 14:01:21—14:01:38 | 退出 0；342 个通过、12 个跳过事件，零失败 | `user-geo-expanded-package-140121` |
| 扩展后的 vet | 14:03:05—14:03:09 | 退出 0，无诊断错误 | `user-geo-expanded-vet-140305` |
| 扩展受影响用例三轮 race | 14:03:09—14:03:28 | 退出 0；45 个通过、15 个跳过事件，无 race 报告 | `user-geo-expanded-race-140309` |

13:39 的启动器校验失败发生在测试开始前，不属于红灯证据。13:48 的 race 被资源门在 Go 启动前拒绝，不记为源码失败。第一版三文件补丁的包和 race 结果保留其原范围，不替代扩展补丁验证。

## 日志与覆盖核对

`user-geo-expanded-package-egress-audit.json` 与 `user-geo-expanded-vet-race-audit.json` 对完整日志检查后均记录零 `[LLM] request:`、零 `[LLM] request error`、零测试或构建失败、零已启动却缺少终态的测试。race 日志没有 `WARNING: DATA RACE`。这些是受沙箱保护、针对当前 dispatcher 日志的证据，不是对任意传输实现的普遍证明。

整包 12 个跳过事件中，4 个是 opt-in 守卫回归所断言的行为，8 个是真实模型集成未启用。三轮定向 race 的 15 个跳过事件中，12 个是守卫断言，3 个是唯一性真实模型集成未启用。真实模型没有执行，不能记为通过。

八个真实模型用例为 MineKeywords、SemanticExpand、TopicCluster、GenerateContent、ScoreContent、CheckUniqueness、VerifyArticle 和 MonitorNegative。本地工作流、批量生成降级及唯一性降级的正向断言均已实际执行。

## 关闭条件

上述是分支补丁验证结果。独立复核结论和精确提交后的实际主干回归须另附外层记录，完成后才能宣布本模块集成；T2 的完整产品、平台与最终源码图验收仍需继续。
