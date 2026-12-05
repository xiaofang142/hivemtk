# Bug Verification: 运营漏斗阶段顺序与标签

- **Slug**: t10-funnel-chart-order-20261205
- **Tested**: 2026-12-05
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: verified

## Summary

在相同测试输入下，原实现的阶段重排与内部标签问题实际失败，最小补丁后通过。真实浏览器画布确认业务顺序、零值标签与合法超过100%的比值保留；该结论仅覆盖独立候选修补范围。

## Checks Performed

| Check | Command / Action | Result | Notes |
|-------|------------------|--------|-------|
| Reproduction before fix | 新增真实 ECharts SSR 四项测试 | pass | 成功复现：3失败、1通过；原生产文件哈希 `0ed7a41700689ba7f13e05d3f45fb3209a8c0d3c37db18aa432823517f6df9b2` |
| New tests and regression suite | Vitest 14文件，单 worker、禁文件并行、禁缓存 | pass | 107通过，零失败、零待定；包含零分母、真实零、增长比值、固定观察窗及响应竞态 |
| Lint | ESLint 9文件 `--max-warnings=0` | pass | 退出0，日志为空 |
| Diff | `git diff --check` | pass | 退出0，日志为空 |
| Browser reproduction after fix | 同一 ego 本地空间，实际组件和依赖，API仅为合成数据 | pass | 增长与含零场景的截图已打开检查，动画完成后确认五阶段顺序及右侧标签 |
| Fixed observation window | 逐元素查询和会话选择后的合成请求日志 | pass | 明细请求全部沿用报告的 start_time/end_time |
| Independent review | 只读复核实际差异和证据哈希 | pass | 关键0、重要0、次要0；未把复核当作新测试 |

## Output Excerpts

GREEN：14个实际测试文件、107个用例通过。生产文件 SHA256 为 `9ff54b158218706135787e436824ff2f28fdd4da83b28040ab418a581aab8461`，新增测试为 `4a82858ef602c9884c947587796f751275fdb06e32be51dfc7d9a77e94c676dd`。

完整证据在工作区 `internal-docs/t2-acceptance-20261205/`：`funnel-chart-layout-green-20261205-verification.json`、`funnel-chart-layout-independent-review-20261205.json`、`funnel-candidate-browser-20261205-verification.json`。浏览器原生布局中五阶段标签纵坐标依次为79.5、118.5、157.5、196.5、235.5，且全部位于图形外。

## Residual Risks

SVG SSR 边界覆盖640×320及所列夹具；浏览器截图覆盖本次实际容器，不能外推所有窄屏、字体及长数字。组件合成数据验收不替代后端、完整路由或生产链路验收。完整构建、最新主干组合和最终回归仍在原审计任务内继续。

## Recommendation

独立候选中的该局部缺陷已验证，可进入原 T2 的组合与集成流程。T2/T10整体及线上验收保持开放，完成原清单要求后再关闭。
