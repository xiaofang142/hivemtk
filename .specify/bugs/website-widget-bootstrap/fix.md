# Bug Fix: 官网客服引导恢复

- **Slug**: website-widget-bootstrap
- **Date**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Status**: applied

## Changes Made

| File | Change | Notes |
|---|---|---|
| `website/index.html` | modified | 恢复同源引导，仅为既有客服域名允许 SDK 和 iframe |
| `website/public/widget-init.js` | modified | 配置已核对的官网体验客服识别码，去除失效 appKey |
| `website/scripts/postbuild.mjs` | modified | 检查实际引用、文件、身份字段、SDK 和 CSP；逐文件审核并移除说明性注释 |
| `website/tests/widget-bootstrap.test.mjs` | added | 7 项源码和真实 postbuild 产物回归 |
| `website/README.md` | modified | 外置引导、识别码、CSP、状态码与真实浏览器验收口径 |

## Tests Added or Updated

新增测试先执行，7 项中 5 项按预期失败，复现遗漏引用、旧身份与 CSP 门禁漏洞；修复后官网共 13 项全部通过，无跳过。

## Local Verification（首次修复时）

- `npm test`：13 passed、0 failed、0 skipped。
- `node check_i18n.mjs`：`MISSING_UNIQ=0`、`PARITY_INCOMPLETE=0`；1039 个既有孤立键仅报告。
- `npm run build`：成功，客服门禁与 8 个静态路由壳生成通过。
- 公开客服坐席查询：HTTP 200、`code: 0`、`available: 1`，未发送聊天消息。
- graphify 重建：环境缺少 `graphify` Python 模块，未完成知识图谱刷新，不影响上述站点构建测试。
- 生产浏览器浮标及面板复验已完成，最终结果记录于 [test.md](test.md)。

## Deviations from Assessment

无。未修改数据库、后端、SDK 或其他会话文件。

## Follow-ups

完整产物已上传，浮标与面板实际开关、四语、窄屏和全量公网产物核验均已完成。原本地主工作区集成仍由该会话处理，保留其合并现场。

## Browser Verification Addendum

线上面板能打开并显示 1 位在线客服，关闭后 iframe 隐藏。浏览器检查另发现 SDK 的 `setOpen(false)` 未更新浮标 `aria-expanded`；已先添加失败回归，再在官网引导的既有生命周期配置中同步展开属性，不修改 SDK。最终测试数及生产复验结果记录在 `test.md`。

## 最终结果

引导回调已生效，旧缓存问题由 [内容版本修复](../website-widget-cache-version/fix.md) 解决。官网最终版本的自动测试、真实打开与关闭、公网资源核验均通过，见 [test.md](test.md)。不再保留“待重新发布”的执行项。
