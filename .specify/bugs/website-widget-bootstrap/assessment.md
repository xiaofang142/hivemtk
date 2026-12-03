# Bug Assessment: 官网客服引导遗漏与配置失配

- **Slug**: website-widget-bootstrap
- **Created**: 2026-12-03
- **Source**: 官网发布后真实浏览器验收
- **Verdict**: valid
- **Severity**: medium

## Report

官网发布后六类技术文档正常显示，但右下角客服浮标缺失，构建门禁仍然通过。

## Symptom

首页和文档页均未加载客服引导脚本，`window.MarketingChatWidgetConfig` 与 `window.MarketingChatWidget` 均不存在。预期保留官网既有的客服浮标及聊天面板入口。

## Reproduction

1. 使用 ego-browser 打开已发布官网首页并读取快照。
2. 读取脚本元素、资源记录和客服全局变量：不存在 `/widget-init.js`、SDK 请求与客服实例。
3. 执行当前生产构建：未引用的 `dist/widget-init.js` 仍使客服门禁通过。

## Suspected Code Paths

- `website/index.html`：缺少外置引导脚本，CSP 的 `script-src` 与 `frame-src` 未允许客服域名。
- `website/public/widget-init.js`：沿用已失效的 `appKey`；线上 SDK 读取 `identifyCode`。
- `website/scripts/postbuild.mjs`：仅拼接文本查找标记，未校验脚本是否执行、身份字段与 CSP。

## Root Cause Hypothesis

置信度 high。历史提交 `a32122c56` 已接入外置引导和客服域名，`c6756b54d` 重写页面时遗漏；产物检查只确认文件内容存在，不能识别孤立脚本。线上 SDK 已统一识别码，旧 appKey 在生产渠道表中无匹配。定向只读查询确认现有 active 的“官网体验客服”关联渠道账号具有识别码，公开坐席查询携带该识别码返回 HTTP 200、`code: 0`、`available: 1`。不修改数据库、客服 SDK 或后端。

## Proposed Remediation

恢复同源 `/widget-init.js` 引用，仅为 `https://work.xapptool.cn` 放行 SDK 与 iframe；维持脚本内联及 eval 限制。配置现有官网体验客服的识别码。构建门禁校验实际 script 引用、配置和 SDK 文件内容、识别码以及 CSP 精确允许源。通过临时产物目录执行真实 postbuild，覆盖正确产物与缺失引用、缺文件、旧身份及 CSP 阻断。同步发布说明，随后重新构建发布并在浏览器打开和关闭客服面板。

**Files likely to change**:

- `website/index.html`
- `website/public/widget-init.js`
- `website/scripts/postbuild.mjs`
- `website/tests/widget-bootstrap.test.mjs`
- `website/README.md`

**Tests to add or update**:

- 当前源码确实加载外置客服引导且配置现代识别码。
- 合法产物通过真实 postbuild 并生成路由壳。
- 孤立引导、缺失文件、旧 appKey 或 CSP 拒绝 SDK/iframe 时构建失败。
- 发布后验证浮标、iframe 地址、打开和关闭行为；不发送聊天消息。

## Risks & Considerations

- 精确限制为既有客服域名，不增加任意外发目标，不修改共享后端及 SDK。
- 客服渠道识别码是嵌入网页所需公开标识，不是管理员凭据。
- 当前主仓存在他人的后端提交和未提交文件，隔离修复只整合本轮官网提交。
- 最终浏览器通过不代表后端消息发送、AI 回答或人工客服联调通过。

## Open Questions

- 无阻塞项。客服实际面板和四语窄屏表现需在重新发布后验证。

## Browser Verification Addendum

2026-12-03 重新发布后，浮标可见，iframe 显示在线客服和消息输入框；点击面板关闭按钮后 iframe 已隐藏，但浮标的 `aria-expanded` 仍为 `true`。线上 SDK 的按钮点击会更新该属性，`setOpen(false)` 则只更新 class 和图标。通过既有官网引导配置的 `onOpen`、`onClose` 生命周期回调同步属性，保持改动在上述文件范围内，不修改共享 SDK。新增回归覆盖回调状态，再复测真实面板关闭。

## 最终核验补充

后续复验中仍缺少回调的原因已定位为浏览器缓存旧的固定 URL 引导，SDK 关闭事件链正常。内容版本修复与保留原缓存的生产验证见 [缓存评估](../website-widget-cache-version/assessment.md) 和 [最终测试](test.md)。
