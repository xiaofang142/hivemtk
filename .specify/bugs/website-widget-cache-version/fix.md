# 官网客服引导缓存修复

日期：2026-12-03。状态：已发布，生产复验通过。

## 修改

构建时以引导脚本的 SHA-256 前 12 位生成 `/widget-init.js?v=<摘要>`，首页、8 个路由壳与 404 使用相同地址。摘要随内容变化；重复构建保持一致。未改共享 SDK、客服配置或 CSP。

## 先红后绿

新增版本一致性与内容变更回归。在实现前，两项断言均因固定 URL 失败，证据 `widget-cache-red.log`。修复后 23 项测试通过，翻译检查与生产构建通过。

## 发布与生产复验

官网提交 `ac9ebaacabe867b6a7335fb7fafd82124f6d7358` 已同步双远端并发布。保留原浏览器缓存与登录态后，新页面实际请求 `/widget-init.js?v=a91616c063b1`，实例 events 包含 onOpen/onClose。点击 iframe 内关闭后，aria-expanded=false、opened=false、panel.shown=false、iframe display=none；键盘再次打开和关闭结果一致。完整结果见 [test.md](test.md)。

## Deviations from Assessment

无。原先怀疑 iframe 关闭未触发回调，实际证据表明旧缓存根本没有回调配置；修复限定在官网构建产物的版本地址。
