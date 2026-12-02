# Bug Verification: 线索工作台去掉全局默认继承

- **Slug**: lead-workbench-legacy-inheritance-20261203
- **Tested**: 2026-12-03
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: partial

## Summary

显式配置、清空字段及历史 global 展示的自动行为验证通过。真实浏览器已访问本分支产物，但本地 API 不可用，真实保存闭环和完整后端验收仍受阻。

## Checks Performed

证据目录：`../lead-workbench-fallback-evidence-20261203/`，相对于施工工作树根目录。

| Check | Command / Action | Result | Notes |
|-------|------------------|--------|-------|
| resolver 复现 | 文件选择的 resolver/快照用例 | pass | `backend-resolver-final.log`，空字段及缺有效智能体均覆盖 |
| 新周期隔离与旧周期兼容 | 全部现役生产 service 文件 + 10个测试文件 | pass | 精确命令 `backend-focused-p1-final-command.json`；配置旧单例读取0次，冻结旧配置保留 |
| 生产 service 包 | `GOMAXPROCS=2 go build -p 1 ./internal/service` | pass | `backend-service-build-confirmed.log` |
| 组件清空保存与读回 | `npm run test -- --run` | pass | `frontend-workbench-full-final.log`；163文件、1420用例，包括9条工作台行为测试 |
| 管理端构建 | `npm run build` | pass | `frontend-build-final.log` |
| 管理端 lint | `npm run lint:check` | pass | `frontend-lint-handoff.log`；0 error、2条既有无关 warning |
| 静态门 | 分层、architecture、goroutine、gorm、两道 env 覆盖及 diff 检查 | pass | 输出分别留在证据目录；未改判据和基线 |
| 本分支浏览器入口 | ego `hivemtk-local` 访问 `http://127.0.0.1:18211/lead-mining/index` | partial | `local-workbench-browser.txt`：转 `#/login`，提示后端响应异常 |
| 真实 API 保存刷新 | 本分支 API + 当前页面操作 | not-run | 8204 health 连接失败 HTTP 000；没有登录绕过、fake/debug 或生产配置写入 |
| 完整后端 / 标准包 / 真实 router | 标准 Go build、test、vet 与路由导出 | fail | 依赖桥接协议及 SageX等基线缺符号；详见 handoff 日志和依赖根因报告 |
| 菜单路由审计和完整 audit | `make audit-rbac-surface` / `make audit` | not-run / fail | 路由无法编译，未生成 MenuRouteAudit；已有 audit 停在 A5，不能判绿 |

## Output Excerpts

`backend-focused-p1-final.log`：`PASS`、`ok command-line-arguments 3.445s`。

浏览器真实提示：`服务返回了非预期的响应，可能是后端未启动或网关配置异常`。

## Residual Risks

- 定向后端验证用全部现役生产文件及明确测试白名单，不等同标准包全测；保留的 SageX 用例不在通过集合中。
- 组件测试通过模拟 API 验证 payload 与刷新读回，不等同真实 API 保存。
- 新周期评分下限固定50，空模型沿既有调度器选择；旧未完成周期使用历史冻结配置，可能保留当时全局参数。
- 路由台账既有勾选不属于本分支 UI 验收证据。

## Recommendation

提交主控审查集成，当前保持 partial。基线可编译且本分支 API 可用后，补标准回归、真实菜单路由审计与保存刷新闭环，再判整体验收。
