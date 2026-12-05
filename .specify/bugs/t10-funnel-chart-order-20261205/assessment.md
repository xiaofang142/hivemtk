# Bug Assessment: 转化漏斗图按数量重排业务阶段

- **Slug**: t10-funnel-chart-order-20261205
- **Assessed**: 2026-12-05T20:25:57+08:00
- **Verdict**: valid
- **Severity**: medium
- **Scope**: 既有 T10 漏斗验收中发现的问题；不增加业务功能或修改后端口径。
- **Baseline**: deb2314be8b56e069839014b64d38c2be7b3e64f

## Evidence and Reproduction

实际候选组件配合真实 ECharts、Pinia、Element Plus 及语言资源，在仅替换 API 的本地合成数据页面加载访问10、线索21、意向584、会话225、商机21。页面标题和表格保持业务阶段顺序，图形却按意向、会话、线索、商机、访问自上而下排列。数量很小或为零的阶段内置标签超出窄图形。

浏览器证据位于工作区 `internal-docs/t2-acceptance-20261205/funnel-candidate-browser-20261205-conversion-positive.{snapshot.txt,png}`。真实 ECharts SVG SSR 布局也确认业务数组中五项的标签纵坐标为235.5、157.5、79.5、118.5、196.5，未按业务顺序递增。

## Root Cause

`user-web/src/views/conversionFunnel/List.vue` 的 `renderFunnel` 未指定排序，ECharts 漏斗默认按值降序布局；标签放置在阶段内部。运营阶段数量允许增长，不能用数量排序推断阶段顺序。

## Proposed Remediation

保留现有漏斗图，显式关闭数量排序，继续按服务端阶段数组绘制。把标签放在图形右侧，并缩小图形宽度，为零值和小值阶段标签留出空间。保留标题、表格、统计、筛选和固定观察窗请求。

## Files likely to change

- `user-web/src/views/conversionFunnel/List.vue`
- `user-web/tests/unit/conversionFunnel_chart_layout.test.js`

## Tests to add or update

使用真实 ECharts SVG SSR 调用实际组件的绘图方法，验证正常下降、非单调及包含零值的数据在视觉纵坐标上均保持业务顺序；验证窄阶段的标签位于图形外且处于画布边界内。先记录原实现的真实失败，再改生产代码。运行既有零分母、统计及固定观察窗回归和目标 ESLint，随后复现浏览器场景。

## Risks & Considerations

此处仅修复图形顺序与标签可读性，不把增长比值封顶为100%，不改漏斗业务口径。SVG SSR 不能替代浏览器画布视觉检查。首次 partial 夹具包含后端不可能产生的 unavailable/正分母组合，其结果不作为产品缺陷或通过证据；该夹具另行按真实后端 partial/null 契约修正后重验。
