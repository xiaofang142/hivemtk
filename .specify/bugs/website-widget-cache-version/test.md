# 官网客服引导缓存验证

日期：2026-12-03。状态：本地与生产验证通过。

## 自动验证

- 实现前新增断言出现两项预期失败，均指向固定引导 URL；记录为 `widget-cache-red.log`。
- `npm test`：23 项通过，0 失败，记录为 `widget-cache-tests.log`。
- `node check_i18n.mjs`：MISSING_UNIQ=0、PARITY_INCOMPLETE=0。
- `npm run build`：成功，首页、8 个路由壳及 404 使用同一内容版本的引导 URL。
- `git diff --check` 与文档链接检查通过。

## 生产验证

发布提交：`ac9ebaacabe867b6a7335fb7fafd82124f6d7358`。

保留原浏览器缓存与登录态，未清理站点数据。新页面实际请求 `/widget-init.js?v=a91616c063b1`，transferSize=888，实际配置含 onOpen/onClose。点击浮标打开后，点击 iframe 内关闭，观察 aria-expanded=false、opened=false、panel.shown=false、iframe display=none；随后通过 Enter 再次打开与关闭，状态一致。未输入或发送消息。再次打开时旧会话可显示“会话已结束”，本次仅验证窗口生命周期，不据此声称消息、AI 或人工客服端到端联调通过。

证据：`widget-cache-online-loaded.json`、`widget-cache-online-open.snapshot.txt`、`widget-cache-online-closed.json`、`widget-cache-keyboard-open.snapshot.txt`、`widget-cache-keyboard-closed.json`，均位于本轮发布证据目录。

公网 161 个构建文件均返回 200，SHA-256 全部一致；首页及 8 个正常页面返回 200，未知路径返回 404；所有 HTML 壳均含同一引导版本。带版本引导的文件哈希与本地一致。生产目录仅多出保留的 `.user.ini`，其 SHA-256 仍为 `fced9705675d066c2bb60546c6007c63135029430b26b03766634311491ac233`。报告为 `public-verification.json`、`content-production-verification.json`。

## 环境限制

知识图重建命令因缺少 graphify 模块未能执行，记录为 `graphify-final.log`；没有安装依赖或改变运行环境。原主工作区仍处于其他会话合并中，保持其文件与索引不变。
