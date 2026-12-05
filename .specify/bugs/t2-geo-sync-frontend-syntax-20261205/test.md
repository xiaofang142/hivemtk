# 同步版本的验证结果

版本为 `c4e21fc885c642a3611d20a107da72e0cc0c6f49` 加单行语法修复。四阶段的源码补丁 SHA-256 均为 `c8755aadea545e3ed95de290b0a647ad73307311b72f847cf6f9dec0f01cfe13`，前后 HEAD、工作树状态、补丁和五文件摘要均稳定。执行使用本地 Go 1.27.4、任务私有缓存、GOMAXPROCS=2、-p 1、原资源门及仅对子进程生效的回环网络沙箱。测试数据库是已核对身份的 `mtk-postgres-test`；凭据只在内存读取。

完整证据位于外层 `internal-docs/t2-acceptance-20261205/`：

| 阶段 | 2026-12-05 时间（+08） | 结果 | 证据前缀 |
|---|---|---|---|
| 前端地址参数两个已有测试 | 14:14:13—14:14:40 | 退出 0，2 pass，0 skip | `user-geo-sync-frontend-tests-141413` |
| GEO 整包 | 14:14:40—14:14:48 | 退出 0，342 pass，12 skip | `user-geo-sync-package-141440` |
| service 与 GEO service 的 vet | 14:14:48—14:14:53 | 退出 0，无诊断错误 | `user-geo-sync-vet-141448` |
| 两包受影响用例三轮 race | 14:14:53—14:15:38 | 退出 0，51 pass，15 skip | `user-geo-sync-race-141453` |

`user-geo-sync-stage-audit.json` 读取全部四份原始日志，重新核对事件数量和每次 run 对应终态，确认零失败、零 LLM 请求／请求错误标记、零数据竞争报告、零 panic 标记及零已启动缺终态。前端地址两例全部实际执行；整包 12 skip 中 4 个是 guard 断言，8 个是真实模型未启用。三轮 race 的 15 skip 为 12 个 guard 断言和 3 次真实 uniqueness 未启用。

解析红灯及绿灯分别保存为 `user-geo-sync-frontend-syntax-red.json` 和 `user-geo-sync-frontend-syntax-green.json`；它们只证明解析变化。上表另外证明现有业务断言和 race 已执行通过，不将解析结果冒充测试执行。

本报告是隔离分支同步后的验证，不代替提交后实际主干回归。主干未完成回归前 GEO 模块仍开放，T2 的其余失败包与覆盖缺口不变。
