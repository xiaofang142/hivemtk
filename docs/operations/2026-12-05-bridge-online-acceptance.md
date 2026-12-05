# Bridge 运行状态修复与线上验收

## 缺陷与边界

线上 HiveBridge 1.3.22 已启用。抖音、小红书现有私信页均通过精确 ping，匹配模式为 strict，自检有账号、会话及入站计数；后台状态为空，弹窗显示“当前无已连接账号”。源码只有连接状态读取方，没有内容脚本报告方。

1.3.23 在内容脚本启动及每 15 秒报告实际账号、会话运行状态，退出或停止时报告离线。后台依据 Chrome 提供的标签页、文档身份保存白名单元数据，串行更新避免并发覆盖，60 秒未报告即不再显示在线。同渠道其他标签页、新文档不受旧文档退出影响。报告不包含凭证或消息正文；在线表示内容脚本运行，依赖健康仍由真实探针独立报告。

本轮没有修改消息发送、历史同步、推理模型或 M1–M7。沿用原扩展加载目录和 ID，保留配置及发送缓存。

## 本地证据

- 新增状态及生命周期回归先失败：7 项失败、5 项通过，证明此前缺少报告及后台接收。实现后 12 项全部通过。
- 首轮全包：113 个文件、1483 项通过；另一个测试文件因 Vitest 5.0.3 不支持 `describe.skipIf(...).sequential` 无法加载。改为套件选项，保留条件跳过及顺序执行语义，再运行完整门禁。
- 修正后全包 114 文件、1485 项通过，7 项需要隔离 HTTP 夹具的用例按配置跳过。lint 0 错误，5 条未改渠道文件的 unused log 警告，无新增警告；build 退出 0。历史警告涉及尚未启用的渠道日志变量，不影响本轮运行状态修复，未扩大到其他渠道行为改动。

原始输出位于 `/Users/xiaofang/.local/share/opencode/shell/e2829727dc6829f53a819616ba717e082f2970f1/`：

| 检查 | 输出 |
|---|---|
| 针对性红灯 | `sh_243b7e698001XUvQNOJF35kCrG.out` |
| 针对性绿灯 | `sh_243ba6259001W2B5DhjUCZ7GBy.out` |
| 初次全包发现套件 API 不兼容 | `sh_243bb7353001KqHKu0Zrke4TNS.out` |
| 全包、lint、build | `sh_243bcf0a7001svFS3ZbcleQold.out` |
| 部署凭据的供应商实测 | `sh_243ba625a001HXk4BkO0m7ItrI.out` |
| master 全包、lint、build | `sh_243bf6750001LpRJrMDwGGvLZJ.out` |
| 双远端推送及链 B 发布 | `sh_243c1d174001ZdLfFLQ8MiNRUd.out` |
| 链 C 上传、版本复核、上架及临时身份清理 | `sh_243c5ac97001qn24qcazPqzc5n.out` |
| 公网下载字节及包内版本 | `sh_243c7dee6001vXVrVr1wNZfsDw.out` |
| 收尾生产运行及原数据摘要复核 | `sh_243c88276001wPOH8q3K3wL7aE.out` |

## Embedding 外部阻塞

公网健康响应 HTTP 200、总体 ok，但 embedding=down。生产日志确认实际探针连接 `127.0.0.1:8208` 被拒绝。生产全局云配置存在但 enabled=false；没有为了通过验收而改变健康策略或启用不可用配置。

使用生产配置中两个真实 embedding 账号，在进程内解密后分别调用现有供应商 embeddings 接口：`BAAI/bge-large-zh-v1.5`、`BAAI/bge-m3` 均 HTTP 402、供应商码 30001，未返回向量。输出只包含模型、状态码、维数和通过标记，没有凭据、向量或配置明文。所有配置保持原值。

复现：以运维权限读取现有 embedding 配置及密钥，在内存调用对应模型的 embeddings 接口，使用普通验收短文本，检查 HTTP 状态及实际向量长度；同时核对 `/health` 的 embedding 字段，不能仅看 HTTP 200。恢复触发条件：供应商余额恢复，或配置已有授权且可用的替代 embedding 凭据。先证明返回 1024 维向量，再通过平台运营配置接口审计更新并复核真实调用与健康。余额充值需要账号所有者处理，本轮没有购买操作，也没有使用散列向量替代真实模型。

## 发布执行口径

按 [发布链](RELEASE-PIPELINE.md)执行版本门、构建、备份、原路径同步及平台上传。现有自动重载 helper 使用随机空间和枚举后点击，上传 helper 使用旧 Node API；本轮保留执行器源码，使用 `npm run publish` 完成构建同步，随后在既有 `hivemtk-online` 空间对明确的 HiveBridge 卡片逐元素重载。平台上传沿用正式 API 和版本复核，不运行不兼容的浏览器封装。浏览器最终验收完成后统一 finish。

## 主分支与生产结果

修复提交 `a0d43f7d3` 已快进合并 master 并推送 `gitee-upstream`、`upstream`。主分支再次运行完整测试、lint、build，114 个文件通过，1485 项通过，7 项隔离 HTTP 夹具用例跳过；lint 0 错误、相同 5 条历史警告，构建退出 0。隔离分支安装 Vitest 5.0.3，主集成目录安装 4.1.11，两者得到相同用例结果。

| 生产检查 | 真实结果 |
|---|---|
| 原路径更新 | `/Users/xiaofang/Documents/tool/hivebridge-1.0.2` 原地同步，旧版备份为 `hivebridge-rollback-v1.3.22-2026-12-05_01-12-39` |
| 精确重载 | `chrome://extensions` 搜索 HiveBridge 后点击唯一“重新加载”；显示 1.3.23、“已重新加载”，扩展 ID 仍为 `ijjfoaghckkdimglbbgdhhagkhemhnam` |
| 配置及发送缓存 | 重载前后对配置、渠道凭据和发送缓存共 7 个存储键排序取摘要，摘要一致；未输出原值 |
| 抖音真实私信页 | 按原标签页 ID 精确恢复注入后 pong=true、matched=true、strict、bridgeActive=true，账号/会话存在、消息元素 16 个 |
| 小红书真实私信页 | 按原标签页 ID 精确恢复注入后 pong=true、matched=true、strict、bridgeActive=true，账号/会话存在、消息元素 28 个 |
| 周期报告 | 稍后读取后台存储，douyin、xiaohongshu 均 online=true，最后上报距读取分别 8522ms、14511ms，账号和会话存在 |
| 弹窗逐元素刷新 | 明确点击“刷新连接状态”，显示“🟢 在线 抖音”“🟢 在线 小红书”，身份字段脱敏 |
| 弹窗逐元素连接测试 | 明确点击“测试连接”：HTTP 200、凭证可用、下行轮询 1500ms；正确保留 embedding=down 警告 |
| 平台上传及上架 | 正常管理员登录、上传均 HTTP 200；复核待审版本身份及文件摘要后上架 HTTP 200，approved=1，资产 `ast-general-a683fa43221360b580` |
| 管理身份清理 | 随机临时管理员已定向删除，原管理员全行摘要与创建前一致，未重置原管理员口令 |
| 租户安装包页面 | 显示 1.3.23、605.2KB 及正确 SHA-256；精确点击“下载安装包”，出现“已开始下载，下载后解压安装” |
| 租户正常同源 API | `/api/bridge/extension/package` HTTP 200、code=0，返回 1.3.23、619696 字节及对应平台下载地址 |
| 实际公网下载 | HTTP 200、619696 字节，SHA-256 与本地发布包一致；读取 zip 内唯一 manifest.json，version=1.3.23 |
| 平台 API 收尾复核 | 容器零重启，宿主机、容器及运行进程产物一致，启动 SQLSTATE/迁移失败/panic 均为 0，alive/ready 均 HTTP 200 |
| 原数据保护 | SageX 授权、钱包、管理员全行摘要以及环境摘要均与发布前一致 |

发行包及公网下载 SHA-256：`14c0331270dfbf114bf20ed1074da499a84eda4a4651ffa28fc54787b46eb4d9`。下载地址：`https://manageapi.xapptool.cn/files/extensions/2026/12/f1150ab1-0fd2-4448-be87-9c1de5d1542e.zip`。

本轮未发送第三方测试消息，未点击全量同步或紧急停止。Chrome 重载会使已打开页的旧扩展上下文失效；仅按两个已有标签页调用正式注入接口恢复，用户原页面没有导航或关闭。没有把 DOM/入站证据当成真实出站送达证据。

Graphify 默认 Python 缺少包，改用已安装 Python 3.10；默认收集器未排除 node_modules 和 dist，导致扫描安装依赖。确认源码及本会话进程后停止本会话该次重建，改为 Git 跟踪源码清单调用原 `_rebuild_code`。调用栈进一步确认推荐问题排序的全量 betweenness 计算耗时；仅在本次运行中改用 64 个来源、seed=42 的采样排序，源码提取、节点、边及社区分析保留完整，未修改第三方包、依赖或产品行为。

主目录重建退出 0：6459 个源码文件，62604 个节点、105163 条边、1670 个社区；输出 `graphify-out/graph.json` 和 `GRAPH_REPORT.md`，包含新增 runtime-status 模块且没有已清理工作树路径。报告已注明排序近似及源码修订，证据 `sh_243cec020001pv6Eq06k3iaIrP.out`。本轮脱敏证据保存在原任务计划的 `release-evidence/`，临时验证脚本已定向清理，浏览器空间已 finish。
