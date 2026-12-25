# 渠道分组 P2 兼容债务清理报告

日期：2026-12-25
分支：`fix/channel-group-p2-cleanup`
基线：`3258c6d27`
工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-p2-cleanup`
提交：
- `f0fec7d75` `refactor(server): 删除渠道分组 P2 兼容空壳与退役路由`
- `8025217ce` `refactor(web): 删除社群死页并收敛旧入口重定向`
- 本报告随文档提交一并入库

## 一、清理内容

### 1. 后端

- 删除 `user-server/internal/router/legacy_brand_compat.go` 及 `legacy_brand_compat_test.go`：移除 `/api/whatsapp/*` 与 `/api/community/*` 全部空壳兼容路由，并从 `router.go` 删除 `setupWhatsappRoutes` / `setupCommunityRoutes` 装配调用。
- 删除退役的 `/api/bridge/token/status`、`/api/bridge/token/reset`：删除 `controller/bridge_token.go`、`service/bridge_token.go` 与 `router.go` 注册；保留 SPA 旧书签重定向与 `/api/bridge/accounts`、`/api/bridge/send`、`/api/bridge/extension/package` 等真实能力。
- 删除 `controller/channel_edition.go`、`channel_edition_test.go`、`route` 中的 `/api/channels/edition` GET/PUT/DELETE，并移除只服务该旧兼容接口的 `ChannelEditionStatus`/`ChannelEditionSave` DTO 与旧 `public_error_response_test.go` 用例；`edition` 包的其它真实调用保持不变。
- 删除 `ChannelCompatController.LegacyWrite` 与 `/api/channels` 的 POST/PUT/DELETE 空实现；保留 GET `/api/channels`、`/api/channels/options`、`/api/channels/:id` 等读取接口。
- 删除企微旧空壳兼容方法及路由：`GET /api/wecom/customers|groups|messages|tags` 与 `POST /api/wecom/accounts/:id/sync-customers|sync-groups|sync-tags`，并同步清理 `controller/wecom.go`、`chat_routes.go`、`wecom_test.go`；保留真实发送 `POST /api/wecom/accounts/:id/send-message`、账号 CRUD/refresh、`/api/wecom/messages/ingest|send`、`/api/wecom/health/*` 等能力。
- 移除已废弃模块归属：`model/menu.go` 删除 `community` 菜单节点；`model/module_bindings.go` 删除 `community` 绑定并更新 im-intl 摘要；`model/menu_capability_routes.go` 移除 community（5 条）与 whatsapp（10 条）能力映射；`middleware/module_route_supplement.go` 与 `middleware/module_route_patterns.go` 移除旧 whatsapp/community 模式；更新 `subscription_guard_test.go` 的测试靶子到 `/api/shortlink/list`。
- 同步更新 `model/menu_navigation_test.go` 的菜单叶子/角色上界指纹（去掉 `/community/list` 叶子：206 叶子 / 213 含目录路径；admin 上界 257）。
- 更新 `tests/e2e/routes_user.tsv`：删除已下线 13 条（channels edition 3 条、channels 写空实现 3 条、wecom 旧空壳 7 条）；`route_surface_consistency_test.go` 的 `minE2EInventoryCoverage` 由 738 下调为 733，并在提交说明中列明删除端点。
- 更新 `scripts/check-error-leak.baseline`，删去已删除 `bridge_token.go` 的陈旧基线行。

### 2. 前端

- 删除社区死页：`user-web/src/views/community/List.vue`、`user-web/src/api/community.js`、`user-web/src/router/modules/community.js`。
- `router/index.js` 的 `moduleNames` 移除 `community`。
- `pageTours.ts` 移除 `/community/list` 导览；`Breadcrumb.vue` 移除废弃的 `community` 面包屑映射。
- 清理 9 个 locale（ar/de/en/es/fr/ja/pt/ru/zh）中仅服务社区死页的 `community` 与 `setup.onboarding.page.communityList` 文案，保持 9 语对齐。
- `api/channelAccount.js` 删除无调用的 `createChannel`/`updateChannel`/`deleteChannel`，保留当前读取与渠道账号方法。
- `router/modules/legacyRedirects.js` 增加 `/community`、`/community/list` → `/inbox/list` 的纯 SPA 旧书签重定向，不挂载死页；保留其它 `group: community` 前台菜单分组与 `/bridge`、`/bridge/token`、`/token` 等既有重定向。
- 更新前端测试：`analytics_search_results.test.js` 移除社区死页用例与 mock；`onboarding_pageTours.test.js` 移除死页映射；`reach_remaining_functional.spec.js`、`reach_operations.spec.js`、`reach_operations_deep.spec.js` 移除社区页面；`channel_semantics.test.js` 移除已删方法 mock；`i18n_audit.cjs` 移除 community 目录；`t04_menu_alias_redirects.test.js` 增加社区旧入口重定向断言。
- 修正 `tests/unit/menuRegistry-helper.js` 对多行 Go 菜单节点的缩进解析：删除 `community` 单行节点后，原解析器会把后一条多行节点 `shortLink` 的父节点错挂到前一条单行节点 `wecomcsAccount`，导致 `menuRegistry_routes.test.js` 误报缺失 `menu.wecomcsAccount` 标题；按对象起始行缩进归属后 4 个菜单注册表相关测试通过。

### 3. 文档

- `docs/verification/api-list.md` 文件头更新为历史清单说明，标记已退役兼容路径不再代表当前契约。

## 二、保留项与未删除项

- 保留 `/api/channels` 读取面（GET 列表、options、:id、catalog、tenant-enabled、overview、customer/:customer_id 等）及渠道账号、渠道分组、识别码真实接口。
- 保留 `/api/whatsapp-cloud/*`、`/api/webhook/*`、`/api/channelbus/*`、`/api/chat/public/*`、`/api/integration/*`、`/api/email/track/*` 等真实回调、运行时与平台通道。
- 保留 `/api/bridge/extension` 前端页面与 `/bridge`、`/bridge/token`、`/token` 前端重定向；后端 `/api/bridge/*` 真实桥接接口未动。
- 保留 `middleware/api_logger.go` 中 `bridge_token` 字段脱敏名与历史密钥脱敏测试、历史迁移 `DropBridgeTokenMigration`（已退役旧表迁移契约，不属于本轮兼容入口）。
- `docs/verification/api-list.md`、`user-server/docs/docs.go`、`docs/swagger.json`、`docs/swagger.yaml` 未全量重生成：`swag init` 在本机 Go 1.27 toolchain 下因 `math/rand/v2` 解析错误无法运行；为避免手改生成物未做文本替换，历史条目已在本报告和 api-list 头部说明。
- `user-server/tests/e2e/probe_result.tsv` 为历史探针结果，未改写历史记录。
- `menu_capability_routes.go` 与 `module_route_patterns.go` 按本任务需要做了最小增删；重新运行 `cmd/gen-module-route-patterns` 会带出基线中已有的其它菜单/调用图差异，未把无关差异混入本分支。

## 三、验证

- `gofmt -l internal`：无输出（通过）。
- `go build ./...`：通过。
- `go vet ./internal/controller ./internal/router ./internal/middleware ./internal/model ./internal/service ./internal/dto`：通过。
- 后端全量包测试（`POSTGRES_TEST_*` 指向前述测试库，`-p 1 -count=1`）：
  - `go test ./internal/controller ./internal/router ./internal/middleware ./internal/model`：全部通过（controller 376.786s、router 381.118s、middleware 40.783s、model 3.094s）。
  - `go test ./internal/service -run 'TestD12_NoNewLegacyKVDirectQuery|TestChannelGroup|TestChannelAccount|TestChannelIdentify|TestTenantEdition'`：通过（24.133s）。
  - `go test -p 1 -count=1 ./internal/service` 全包：600s 默认超时退出；其中 `TestArchServiceNoNewGormDB` 报 `internal/service/adapter_account.go` 句柄未登记快照，`TestEventTracker_GetEventCount` 报测试库 slot1 连接失败，超时卡在 `TestAssign_SOPToHuman`；均为基线存量/环境问题（本分支未改上述文件），列为未解决项。
  - `go test ./internal/router -run TestE2EInventoryMatchesLiveRoutes`：通过（清单 744 行全部命中路由表，/api 覆盖 733 条达到下界）。
- 前端：
  - 受影响 6 个单测文件 `npx vitest run ...`：97 tests passed。
  - `npm run i18n:check`：9 语对齐通过（基线 zh 4173 keys，总缺失 0）。
  - `npm run build`：通过（vite build + PWA 成功）。
  - 全量前端测试 `npx vitest run --maxWorkers=4 --testTimeout=60000 --hookTimeout=60000`：302 个测试文件、3194 个用例全部通过（510.25s）。
    - 默认 15s `testTimeout` 在本机高负载下会让 `xcrm_search.test.js` 等重组件用例超时；单独运行 `xcrm_search.test.js` 12/12 通过；全量通过时仅放宽 CLI 超时与并发数，未改仓库测试配置。
    - 重跑确认 `menuRegistry_routes.test.js`、`kbSources_merge.test.js`、`router_badCase.test.js`、`router_approvalTask.test.js` 4 个文件 24 用例通过。
- 静态门：
  - `bash scripts/check-architecture.sh`：通过。
  - `python3 scripts/check-error-leak.py user-server`：通过（存量 813/171，新增 0）。
  - `bash user-server/scripts/check-gorm-only.sh`：通过。
  - `python3 scripts/check-md-links-offline.py .`：通过（438 md，断链 0）。

## 四、合并冲突提示

本分支按任务要求避开并行任务主要文件，仅少量共享文件做了最小必要修改，合并 P1 分组治理/source/notify 分支时请留意：

- `user-server/internal/model/menu_capability_routes.go`：仅删除 community 5 行、whatsapp 10 行及计数注释 324→309；若 P1 同步调整该生成件，按删除已下线路由的同一口径合并后重跑生成脚本。
- `user-server/internal/router/channel_routes.go`：仅删除 edition 3 行与 channels 写空实现 3 行（及 `editionCtl` 局部变量）；P1 若新增渠道路由，保留其新增行。
- `user-server/internal/model/menu.go` / `module_bindings.go`：仅删除 community 节点/绑定与 im-intl 摘要中的“社群”字样。
- `user-server/internal/middleware/module_route_patterns.go` / `module_route_supplement.go`：仅移除旧 whatsapp/community 规则；与 P1 变动冲突时以删除旧端点后的生成结果为准。
- `user-web/tests/unit/menuRegistry-helper.js`：仅修正多行菜单对象的父节点缩进解析；若并行任务改菜单测试解析器，保留该对象起始行缩进口径。
- `user-server/tests/e2e/routes_user.tsv`：删除 13 条已下线行；如 P1 同批增删路由，按各自删除/新增合并，保持清单无重复且覆盖下界同步。
- `user-web/src/i18n/locales/*.json`：9 个 locale 各删除 `community` 顶层键与 `setup.onboarding.page.communityList` 块；若 P1/文案任务同改 locale，保留其它键并按 JSON 结构合并。
- `user-server/internal/model/menu_navigation_test.go`：更新叶子/路径/admin 上界指纹；任何新增或删除菜单节点的并行任务需合并后重新计算指纹。
