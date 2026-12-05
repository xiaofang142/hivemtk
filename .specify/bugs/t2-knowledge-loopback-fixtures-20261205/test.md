# 知识库夹具验证记录

证据目录：`/Users/xiaofang/Documents/www/go/hivemtk/internal-docs/t2-acceptance-20261205`。

| 阶段 | 固定源码 | 实际结果 | 证据 |
|---|---|---|---|
| 匹配红灯 | clean `b334d3b3e3d36efbe1789215b64701e8f58c8207` | 2026-12-05 14:35:25—14:36:25 +08，退出 1；28 fail / 6 pass；出站拒绝及进度 80 panic | `user-knowledge-loopback-red-143525.{json,log,patch}`、`user-knowledge-loopback-red-audit.json` |
| 匹配绿灯 | 相同 SHA + 四文件补丁 | 14:41:39—14:41:50 +08，退出 0；34 pass / 0 skip；源码稳定 | `user-knowledge-loopback-green-144139.{json,log,patch}`、`user-knowledge-green-audit.json` |
| 首次完整两包 | 相同 SHA + 四文件补丁 | 14:42:05—14:44:10 +08，退出 1；330 pass / 6 skip / 3 fail；同类夹具遗漏，无 panic | `user-knowledge-packages-144205.{json,log,patch}`、`user-knowledge-packages-failure-audit.json` |
| 新增提供方断言红灯 | 相同 SHA + 四文件补丁及调用断言 | 14:47:24—14:47:30 +08，退出 1；1 fail，实际调用 0 次，源码稳定 | `user-knowledge-provider-assertion-red-144724.{json,log,patch}`、`user-knowledge-provider-assertion-red-audit.json` |
| 扩展绿灯 | 相同 SHA + 六文件补丁 | 14:49:19—14:49:30 +08，退出 0；39 pass / 0 skip；源码稳定 | `user-knowledge-expanded-green-144919.{json,log,patch}`、`user-knowledge-expanded-green-audit.json` |
| 扩展完整两包 | 相同 SHA + `a3fb9af0...` 六文件补丁 | 14:49:42—14:52:06 +08，退出 0；333 pass / 6 skip；源码稳定 | `user-knowledge-expanded-packages-144942.{json,log,patch}`、`user-knowledge-expanded-tests-audit.json` |
| 扩展 vet | 相同 SHA + `a3fb9af0...` 六文件补丁 | 14:53:04—14:53:11 +08，退出 0；源码稳定 | `user-knowledge-vet-145304.{json,log,patch}` |
| 首次 race 资源阻断 | 相同 SHA + `a3fb9af0...` 六文件补丁 | 14:53:25 +08，Go 未启动，既非源码失败也非通过 | `user-knowledge-race-145325.{json,log,patch}` |
| 最终补丁源码复核 | 相同 SHA + `f7d03618...` 六文件补丁 | 三个 followup 实例显式关闭非目标 LLM；Critical 0 / Important 0 / Minor 0 | `user-knowledge-review.md` |
| 最终补丁定向 | 相同 SHA + `f7d03618...` 六文件补丁 | 15:04:09—15:04:20 +08，退出 0；39 pass / 0 skip；源码稳定 | `user-knowledge-final-green-150409.{json,log,patch}` |
| 最终补丁完整两包 | 相同 SHA + `f7d03618...` 六文件补丁 | 15:04:20—15:06:12 +08，退出 0；333 pass / 6 skip；源码稳定 | `user-knowledge-final-packages-150420.{json,log,patch}` |
| 最终补丁 vet | 相同 SHA + `f7d03618...` 六文件补丁 | 15:06:12—15:06:14 +08，退出 0；源码稳定 | `user-knowledge-final-vet-150612.{json,log,patch}` |
| 最终补丁三轮 race | 相同 SHA + `f7d03618...` 六文件补丁 | 15:06:15—15:06:47 +08，退出 0；117 pass / 0 skip；源码稳定 | `user-knowledge-final-race-150615.{json,log,patch}` |

绿灯完整日志审计核对所有事件计数、日志及补丁哈希；无失败、构建失败、panic、race、LLM 请求或错误标记，无已启动未终结或无 run 的终态。该结果只证明此组本地夹具，不证明真实 embedding、真实模型或后续未执行阶段。

首次完整两包日志有 2 次默认 LLM 请求及 2 次 DNS 失败，沙箱阻断不等于夹具隔离成功，故补充修复后重新验证。六个跳过均因本地 127.0.0.1:8208 推理栈不可达，属于真实向量覆盖缺口；后续成功阶段仍需逐项核对，不能记为通过。

上表 `a3fb9af0...` 的通过不移记给最终补丁 `f7d036185cea9131712d6cca8a89a5404bb7532ed95d3c380103b027e9385624`。最终补丁的原有流水线已实际完成四阶段，没有轮询、重复启动或绕过资源门。15:08 `user-knowledge-final-stages-audit.json` 对完整日志审计通过，`user-knowledge-final-coverage-audit.json` 确认各阶段期望计数、精确补丁指纹及 race 的每个定向测试三次出现；无失败、panic、race、LLM 请求／错误标记或缺失终态。提交、主干同步及组合验证、集成和实际主干回归均尚未完成。已只读刷新双远端并完整审阅 `b334d3b3..819f6177` 五文件增量，仅普通说明注释删除，不与本批文件重叠；该审阅不代替组合验证。

本轮完整两包的六项跳过为 `TestKM_Playground_WithData`、`TestKBImport_PlainTextStillIndexes`、`TestKBImport_QASplitEnqueuedOnlyWhenRequested`、`TestKBImport_QASplitRequestedButNotWired`、`TestProcessDocumentAsync_PlainTextFallbackPreserved`、`TestRagSearcher_RealVectorSearch`。每项原始输出均明确记录本地 `127.0.0.1:8208` 不可达；恢复本地推理栈后应再实际执行，不将跳过记为通过。

所有 Go 阶段使用任务私有缓存、本地工具链、原资源门、子进程回环网络沙箱、清除继承代理及真实服务凭据；两处数据库仅限授权测试库及各用例自己的合成 schema。独立评审指出继承的 early-fatal 路径未处处等待 worker 后再拆除存储，本次未引入该行为；不能仅凭源码复核声称这些失败路径无 race。
