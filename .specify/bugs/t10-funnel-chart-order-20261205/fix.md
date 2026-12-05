# Bug Fix: 保留运营漏斗阶段顺序并显示窄阶段标签

- **Slug**: t10-funnel-chart-order-20261205
- **Fixed**: 2026-12-05T20:31:22+08:00
- **Assessment**: ./assessment.md
- **Status**: applied

## Summary

显式关闭 ECharts 的数量排序，沿用业务阶段数组绘图。标签移至右侧，图形宽度从80%调至65%，为零值和小值阶段留出标签空间。

## Changes

| File | Change | Notes |
|------|--------|-------|
| `user-web/src/views/conversionFunnel/List.vue` | modified | 仅增加 `sort: 'none'`、调整宽度及标签位置 |
| `user-web/tests/unit/conversionFunnel_chart_layout.test.js` | added test | 调用实际绘图方法和真实 ECharts SVG SSR，检查阶段纵坐标与标签边界 |

## Tests Added or Updated

新增四项回归：下降、增长、含零三组阶段顺序，以及零值和小值标签的图形外位置及画布边界。没有模拟 ECharts 布局，也没有修改业务统计、表格、百分比或请求代码。

## Local Verification

最终测试输入在原生产实现上实际得到3失败、1通过，随后才应用生产补丁。相关14文件107用例全部通过，9文件 ESLint 使用 `--max-warnings=0` 通过，差异检查通过。命令、日志与输入哈希见工作区 `internal-docs/t2-acceptance-20261205/funnel-chart-layout-green-20261205-verification.json`；原实现失败证据为同目录 `funnel-chart-layout-red-final-20261205-vitest.json`。

独立只读复核未发现关键、重要或次要问题；复核者没有重跑测试。修补后的真实浏览器画布顺序与标签已检查，见 `funnel-candidate-browser-20261205-conversion-positive-settled.png` 和 `funnel-candidate-browser-20261205-conversion-zero-corrected.png`。

## Deviations from Assessment

无。首次标签断言使用整个梯形的最大横坐标，过于严格；在生产代码修改前改为标签对应右侧边的中点，并重新记录最终测试的实际失败。首次 partial 合成样本违反后端契约，已单独修正夹具后重验，没有因此改动产品状态文案。

## Follow-ups

本补丁的完整构建、最新主干组合及主干回归继续纳入原 T2/T10 验收，不在此报告中提前宣告完成。
