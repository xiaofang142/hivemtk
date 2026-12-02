# 官网技术参考验收

核对日期：2026-12-03。源码基准：`05118928b8e5b498121b3fe94d0160d9c50fd1f5`。本记录仅覆盖静态官网与源码契约，不代表后端启动、渠道客户端兼容或生产联调验收。

## 需求核对

| 要求 | 实现与证据 |
| --- | --- |
| 架构模块 | 保留五层架构图，增加部署组件、调用边界和固定修订的源码入口。 |
| 功能清单 | 24 个模块的名称、分类、依赖与 Go 注册表契约检查一致；文档页和模块页共用 moduleCatalog。 |
| 业务逻辑 | 展示实时、重复、history、internal_only、人工与 AI 约束、出站许可及结果分支；已核对同步到主干的群聊 AI 策略。 |
| 数据流向 | 说明原始消息、会话投影、Webhook 队列、WebEmbed 会话与出站状态，以及模型、渠道和平台连接的数据边界。 |
| 消息总线机制 | 区分逐事件入站 ACK、投递结果、线路 schema、出站协议 4 和非持久化进程内 EventBus。 |
| 消息总线 API | 提供字段表、路由表、完整 claim 复用、JSON 示例、心跳、访客令牌与失败恢复；明确 commit 无 HTTP 路由。 |
| 多语与窄屏 | 本次技术内容提供中、英、日、阿实际译文；目录具有展开状态、当前项及 Escape 关闭支持，表格与代码可独立横向滚动。 |

## 自动检查

- `npm test`：6 项通过，覆盖模块注册、路由缺口、协议字段、六类源码入口、JSON 与 claim、四语译文。
- `node check_i18n.mjs`：708 个字面 key，缺失 0，四语 parity 缺项 0；1039 个旧孤立 key 未作无关清理。
- `npm run build`：Vite 构建成功，116 个模块；postbuild 生成 8 个静态路由、404 和保留客服浮标的页面壳。
- `git diff --check`：通过。
- `python3 scripts/check-md-links-offline.py .`：按 Git 索引扫描 274 个 Markdown，断链 0；本地未安装 markdownlint，未执行该工具。
- Impeccable 文件检测：仅报告 DocsPage 原有 note 左边框样式警告；本次保留既有视觉。
- graphify 重建已尝试，环境返回 `ModuleNotFoundError: No module named 'graphify'`；未安装额外依赖，知识图谱未重建。

## 页面证据

通过 ego-browser 在本任务 `hivemtk-local` 空间逐元素操作验证生产构建预览：中文首页六类入口、文档与模块名称、英日阿语言切换、源码 details 展开及固定修订链接。日语最终完整刷新后，资产、自有模型、WeCom 三个名称均为修正后的译文；此前同页 hash 导航保留旧脚本，不能当作新构建验证。

375 × 812 阿语页面在滚动连续 12 帧稳定后验证：文档宽度 375，滚动宽度 375，目录选择 API 后 `aria-expanded=false`，代码方向 LTR。稳定截图为本地临时证据 `website-ar-api-mobile-stable.png`；已人工查看正文、代码及目录按钮布局。桌面截图、各语快照和源码展开结果亦已查看。

## 事实边界与修复

当前注册路径为 `/api/bridge/*`，没有 `/api/channelbus/*` 注册。`BridgeOutboundController.Commit` 已实现但未挂载 HTTP 路由；SSE/wake 仍有路由引用。官网明确这些差异，不把领取、许可、发送、确认描述为已经可用的端到端闭环，也不承诺 exactly-once。

生产预览曾被既有 CSP 阻止运行时消息编译。通过 Vite 定义 `__INTLIFY_JIT_COMPILATION__` 修复并在真实页面验证；保留 CSP，未升级依赖。

## 集成状态

功能提交 `31965f54b7cb7391b889ae8b04d3563ed87c1891` 已快进合入 master。合并后在主仓重新执行官网 6 项契约测试、四语检查、生产构建、Markdown 离线链接检查及差异空白检查，全部通过；Markdown 扫描 274 个文件，断链 0。

`gitee-upstream/master` 与 `upstream/master` 已同步该功能提交，并通过 `git ls-remote` 确认。主仓他人的 `user-server/internal/service/webhook_wechat_fix_test.go` 改动始终保留，合并前后 SHA-256 均为 `b8ab4b6cd528feb778a8a64e6836a482bb967ad598035616dc657fd9af2e32f4`。本次未修改后端业务源码，未执行线上部署。
