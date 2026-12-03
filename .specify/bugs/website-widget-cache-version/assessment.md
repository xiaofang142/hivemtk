# 官网客服引导缓存评估

日期：2026-12-03。Verdict: confirmed。

## 复现与根因

官网引导使用固定地址 `/widget-init.js`，生产响应包含 `Cache-Control: max-age=43200`。同一浏览器实际加载旧引导：全局配置与 SDK 实例的 events 均为空，资源 transferSize 为 0。关闭 iframe 后，SDK opened 与 panel.shown 均为 false，但浮标 aria-expanded 仍为 true。

生产文件已包含 onOpen/onClose；SDK iframe 关闭回调会调用配置事件。因此缺失发生在缓存中的旧官网引导，不是 SDK 关闭链路。保留浏览器缓存即可复现，无需清理站点数据。

## Files likely to change

- `website/scripts/postbuild.mjs`：将脚本内容摘要写入所有产物页面的引导 URL。
- `website/tests/widget-bootstrap.test.mjs`：覆盖首页、深层路由与 404 的一致版本，以及引导变化后 URL 更新。

## 回归与边界

先验证无版本的构建不能通过新增断言，再做最小修复。保留现有 SDK、引导回调、识别码与 CSP。真实浏览器验证打开、内层关闭及再次打开；不发送消息或修改业务数据。

## 执行说明

本版本仓内缺少规范引用的 `.specify/extensions/bug/commands/` 命令体，按现有 SPEC-KIT-WORKFLOW 的 assess → fix → test 阶段边界执行。原工作区处于其他会话未完成合并，使用最新远端主干的隔离官网分支，保留其现场。
