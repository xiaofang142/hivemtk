# 官网客服引导缓存验证

日期：2026-12-03。状态：本地验证通过，待生产验证。

## 自动验证

- 实现前新增断言出现两项预期失败，均指向固定引导 URL；记录为 `widget-cache-red.log`。
- `npm test`：23 项通过，0 失败，记录为 `widget-cache-tests.log`。
- `node check_i18n.mjs`：MISSING_UNIQ=0、PARITY_INCOMPLETE=0。
- `npm run build`：成功，首页、8 个路由壳及 404 使用同一内容版本的引导 URL。
- `git diff --check` 与文档链接检查通过。

## 生产验证计划

保留原浏览器缓存与登录态，确认页面请求 `/widget-init.js?v=a91616c063b1`，实际配置含 onOpen/onClose；依次打开、点击 iframe 内关闭、再次打开并关闭，检查 aria-expanded 与 iframe 显示一致。全量核对 161 个构建文件、公网页面状态及 `.user.ini` 哈希。不发送消息，不修改业务数据。

## 环境限制

知识图重建命令因缺少 graphify 模块未能执行，记录为 `graphify-final.log`；没有安装依赖或改变运行环境。原主工作区仍处于其他会话合并中，保持其文件与索引不变。
