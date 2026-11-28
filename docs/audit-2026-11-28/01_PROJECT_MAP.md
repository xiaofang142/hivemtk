# 01_PROJECT_MAP — 架构与数据流锚定（只读）

- 代码基线：`46aa8411b`（2026-11-28）
- 方法：读代码 + 本地运行 + 只读 API 采样；未修改任何业务代码
- 标注：**[VERIFIED]** 读过实现；**[INFERRED]** 由框架/配置推定；**UNKNOWN** 未证实

## 1. 大局

HiveMtk 用户端是单商户私有部署的 SCRM + AI 营销系统 [VERIFIED：`README.md:1-12`、`docs/handbook/QUICKSTART-FOR-HUMANS.md:38-66`]。

| 组件 | 位置 | 技术栈 | 职责 |
|---|---|---|---|
| 管理端 Web | `user-web/` | Vue 3 + Vite 8 + Element Plus + Pinia | 全部运营操作入口；菜单由后端按角色/模块下发 |
| API 服务 | `user-server/` | Go 1.26 + Gin + GORM + pgx | 认证、收件箱、客户、知识库、渠道、AI 编排 |
| 数据层 | 外部 PG 16 + Redis 8 | pgvector | `user_db` 主存储；Redis 缓存/限流/SSO |
| 渠道桥 | `user-web/bridge/` + `/api/channelbus/*` | Chrome MV3 | 网页私信消息上报/下行 |
| Widget | `embed-sdk/` | 独立前端 | 官网客服浮窗 |
| 推理 | 8207–8209（本机未部署） | llama.cpp / TEI | LLM/Embedding/Rerank |

核心目录 [VERIFIED：目录实测]：

```
user-server/
  cmd/                 18 个入口（api 为主；seed/importfaq/routeinspect 等辅助）
  internal/controller/ HTTP 层（约 200+ 文件）
  internal/service/    业务层
  internal/repository/ 数据访问层
  internal/model/      模型/菜单注册表/模块绑定
  internal/router/     路由装配（router.go、*_routes.go）
  internal/middleware/ 认证、RBAC、模块闸、限流
user-web/src/
  views/               105 个目录（297 个 .vue）
  router/modules/      93 个路由模块文件
  stores/              Pinia：user / permission / app / runtimeConfig...
  api/                 与后端一一对应的请求封装
  layout/Layout.vue    顶栏 + 侧栏 + 面包屑
```

规模实测 [VERIFIED]：`user-server` 5152 个 `.go` 文件；`user-web/src` 297 个 `.vue`；菜单注册表 258 key（`GET /api/system/menus` 实测）。

## 2. 关键数据流（用户操作 → UI → 状态 → API → 服务 → 持久化 → 回 UI）

### DF-1 登录与菜单下发

| # | 边 | 源文件:函数 | 数据形态 |
|---|---|---|---|
| 1 | 提交登录 | `user-web/src/views/Login.vue:286` `handleLogin()` | `{username|email, password, tenant_code?}` |
| 2 | 调 API | `user-web/src/api/users.js:28` `usersApi.login` | `POST /api/auth/login` |
| 3 | HTTP 客户端 | `user-web/src/utils/request.js:58-70` `axios.create({withCredentials:true})` | 自动带 HttpOnly Cookie；统一拆 `data` |
| 4 | 路由 | `user-server/internal/router/admin_routes.go:49` | `public.POST("/auth/login", BruteForceGuard)` |
| 5 | 控制器 | `user-server/internal/controller/auth.go:52` `AuthController.Login` | 账号级防爆破 → service → `SetAuthCookie` |
| 6 | 服务 | `user-server/internal/service/auth.go:134` `AuthService.Login` → `resolveLoginIdentity:155` → `loginWithUser:283` | 用户行、状态/密码校验、MFA、JWT |
| 7 | 持久化 | `systemUserRepo.FindByUsernameAnyTenant/ResolveByEmailGlobal`；`Update(last_login)` | `system_users` |
| 8 | 响应 | `LoginResponse{token,user,expires,tenant_id?,tenant_code?}` | JSON + `Set-Cookie: hmtk_token`（HttpOnly） |
| 9 | 前端落态 | `Login.vue:209-228` `finishLogin` → `stores/user.js:47` `login()` | 用户档案入 localStorage（不含 JWT）；token 仅内存 |
| 10 | 拉菜单 | `stores/permission.js:69` `ensureMenus` → `api/menu.js:11` | `GET /api/menus` |
| 11 | 菜单服务 | `user-server/internal/router/menu_routes.go:17` → `controller/menu.go` → `service/menu.go:51` `GetUserMenuTree` | **先模块闸**（`moduleEnabledFuncFor`，按请求租户 `EnabledKeys(ctx)`）**后角色闸**（`role_menu_permissions` ∩ `EligibleMenuKeys`） |
| 12 | 渲染 | `stores/permission.js:53` `projectNavigation` → `layout/Layout.vue:24-41` 顶栏、`components/SubMenuItem.vue` 侧栏 | `{key,path,icon,children}`；渠道三页收敛为一叶 |

### DF-2 统一收件箱

| # | 边 | 源文件:函数 | 数据形态 |
|---|---|---|---|
| 1 | 路由 | `user-web/src/router/modules/inbox.js:3` | `/inbox/list` → `views/inbox/List.vue` |
| 2 | 加载列表 | `views/inbox/List.vue:1174` → `api/inbox.js:6` | `{page,page_size,platform,status,filter,keyword...}` |
| 3 | 路由/控制器 | `user-server/internal/router/service_routes.go:199` → `controller/inbox.go:53` `InboxController.List` | query → `service.InboxQuery` |
| 4 | 服务/仓储 | `service/inbox.go:351` `InboxService.List` → `inboxRepo.ListByQuery` | `inbox_conversations` |
| 5 | 响应 | `{list,total,page,page_size}` | 实测 item：`id,platform,customer_id,customer_name,status,unread_count,last_message_preview,last_message_at,tags,pinned,...` |
| 6 | 打开会话 | `List.vue:1217` → `api/inbox.js:16` | `GET /api/inbox/conversations/:id/messages` |
| 7 | 消息服务 | `router/service_routes.go:208` → `controller/inbox.go:404` `GetMessages` → `service/inbox.go:838` `GetMessagesByConversation` | `{list,total}`；带 data scope（`inboxScopeFromCtx`） |
| 8 | 已读/置顶/星标/标签 | `api/inbox.js:27-49` → 对应 controller 方法 | 写 `inbox_conversations` / 关联表 |

### DF-3 客户 360

| # | 边 | 源文件:函数 | 数据形态 |
|---|---|---|---|
| 1 | 路由 | `user-web/src/router/modules/customer360.js:3` | `/customer360/list` |
| 2 | 加载 | `views/customer360/List.vue:688` `loadCustomers` → `api/customer360.js:53` | `{page,page_size,keyword,source_channel,...}` |
| 3 | 路由/控制器 | `user-server/internal/router/service_routes.go:107` → `controller/customer_360.go:111` `GetCustomerList` | filters map |
| 4 | 服务 | `service/customer_360.go:1091` `GetCustomerList` | 返回 `map[string]*Customer360DTO` + total |
| 5 | 前端适配 | `views/customer360/List.vue:705-722` | **列表是 UUID→DTO 的对象**，非数组；前端显式转行 |
| 6 | 详情 tabs | `api/customer360.js:4-27` → `/basic,/events,/sessions,/tags,/orders,/messages` | DTO：`basic_info,session_stats,message_history,order_info,interaction_stats,user_profile` |

### DF-4 知识库与 FAQ

| # | 边 | 源文件:函数 | 数据形态 |
|---|---|---|---|
| 1 | 路由 | `user-web/src/router/modules/knowledgeBase.js:2` | `/knowledgeBase` |
| 2 | 加载 | `views/knowledgeBase/List.vue:609-620` → `api/knowledgeBase.js:3` | `{page,page_size,type,kb_type,keyword,enabled}` |
| 3 | 控制器 | `user-server/internal/controller/knowledge_base.go:63` `List` | 同时接受 `type`/`kb_type`；`enabled` 布尔；**显式拒绝被忽略的 `kb_id`** |
| 4 | 服务 | `svc.ListKBs(ctx,kbType,ownerType,agentID,keyword,enabled)` | `knowledge_bases` |
| 5 | 响应 | `{list,total}` | item：`id,kb_code,type,name,doc_count,member_count,enabled,version,canary_*` |
| 6 | FAQ | `views/faq/List.vue` → `api/faq.js:5` `/api/faqs` → `controller/faq.go:58` | `{list,total}`；FAQ 无 `kb_id` 归属，传 `kb_id` 返回 400 |

### DF-5 系统用户/RBAC

| # | 边 | 源文件:函数 | 数据形态 |
|---|---|---|---|
| 1 | 路由 | `/system/users` → `views/system/UserList.vue` | 仅 admin 菜单可见 |
| 2 | API | `/api/system/users` | `{list,page,page_size,total}` |
| 3 | 路由/控制器 | `user-server/internal/router/system_user_routes.go:10` `RequireAdminMiddleware` → `SystemUserAdminController.GetUsers` | 非 admin 403（实测 cs01=403） |
| 4 | 角色菜单 | `GET/PUT /api/system/roles/:code/menus`（`menu_routes.go:30-34`） | `{menu_keys:[]}`；越界授予被拒 |

## 3. 功能模块清单（按菜单域）

实测 `GET /api/menus`（admin，本地）= **246 节点 / 9 顶级**；注册表 **258**。差额 12 = `browser-automation`（10 key）+ `ego*`（2 key），因该付费模块未开通。

| 顶级域 | 二级 | 总节点 | 职责 | 关键依赖/契约 |
|---|---:|---:|---|---|
| workspace 工作台 | 3 | 4 | 收件箱、待办、Bad Case | 收件箱依赖会话/消息表；待办依赖 approval |
| customer 客户与销售 | 16 | 22 | 客户 360、同意、导入、事件、标签、RFM、CRM、LTC、OneID | `customer-360/*` 按 data scope 过滤；LTC 受 `ltc.config` 开关（默认关，503） |
| leadDiscovery 线索智能体 | 3 | 12 | 线索挖掘、证据、治理 | 受 `ai-sales` 模块与 agent 绑定控制 |
| aiAgent 智能体 | 4 组 | 28 | 智能体管理、被动应答、SOP/工具、客服工作台 | LLM provider / RAG / 工具执行器 |
| reach 触达运营 | 17 | 55 | 主动触达、邮件/短信、五平台、IM、社群、短链、工作流 | 渠道凭证；外发闸门（reach-gate）默认 block |
| knowledge 知识中心 | 8 组 | 26 | FAQ、知识库、SOP 模板、RAG 工作台、i18n | pgvector；embedding/rerank 端点 |
| geoTools GEO 增长 | 6 | 36 | 诊断/配置/生产/发布/承接/监控 | 爬虫/内容生成；部分依赖 AI |
| analytics 数据分析 | 9 | 10 | 大屏、漏斗、LLM 用量、报表、实验、流失、旅程 | 读模型/聚合表 |
| system 系统管理 | 8 组 | 53 | 渠道账号、站点配置、用户/角色、集成、模块市场、模板/资产 | JWT + RBAC + 模块闸；市场/订阅 |

模块与菜单的契约：`user-server/internal/model/module_bindings.go`（24 模块 → 258 key）；`GET /api/modules/my` 实测 `owned=23/24`，`browser-automation` 未开通。

## 4. 用户旅程（从 PRODUCT_ENTRY 出发）

| 旅程 | 入口 | 步骤落点 | 数据流 |
|---|---|---|---|
| J1 登录并进入工作台 | `/#/login` | 登录表单 → `finishLogin` → `ensureMenus` → `Layout` | DF-1；根路由 `router/index.js:124-127` 重定向 `/messageHub/list` |
| J2 收件箱处理会话 | `/#/inbox/list` | 列表 → 选中会话 → 消息 → 已读/标签 | DF-2 |
| J3 客户 360 查看画像 | `/#/customer360/list` | 列表 → 选客户 → 基本信息/行为/沟通/订单 | DF-3 |
| J4 知识库巡检与 FAQ | `/#/knowledgeBase`、`/#/faq/list` | 列表/筛选/状态开关 | DF-4 |
| J5 管理员用户与权限 | `/#/system/users`、`/#/system/roles` | 用户列表/编辑；角色菜单分配 | DF-5 |
| J6 受限角色边界 | `/#/inbox/list`（cs01） | 仅授权菜单；admin 页 403 | DF-1/DF-5 |

## 5. 线上真实数据抽样（只读）

| 来源 | 抓取方式/时间 | 样本摘要 | 结论 |
|---|---|---|---|
| `https://work.xapptool.cn/api/health` | curl GET，2026-11-28 10:05 CST | `{"code":0,"message":"ok","data":{"status":"ok"}}` | 线上 API 存活；结构与本仓 `response.Success` 一致 |
| `https://work.xapptool.cn/version.json` | curl GET | `buildId=a0725250e-1795785173858`，`buildTime=2026-11-27T13:13:00Z` | 线上构建 = 11-27，落后本地 2 个提交 |
| `https://xapptool.cn/` | curl HEAD | 200，nginx，Last-Modified 11-26 | 官网可达 |
| 认证后菜单/收件箱/客户/知识库 | — | 无线上凭据 | **UNREACHABLE**，未用本地数据冒充线上 |

**DRIFT 清单**

| ID | 内容 | 证据 | 影响 |
|---|---|---|---|
| DRIFT-01 | 线上版本落后本地 | 线上 `a0725250e` vs 本地 `46aa8411b`；线上缺 `15b78ca5e`、`46aa8411b` | 线上行为不能代表本地 HEAD；线上复核只能做匿名面 |
| DRIFT-02 | 注册表 258 vs 可见 246 | `GET /api/system/menus` 258；`GET /api/menus` 246；缺 12 = browser-automation/ego* | 属模块闸设计（未开通），非缺陷；但影响"浏览器自动化"旅程 |
| DRIFT-03 | **模块闸口径不一致（off 模式）** | `middleware/module_gate.go` `GuardModulePath`：`if enabled || !tenant.IsMultiTenant() { c.Next() }`，off 模式一律放行；而 `service/menu.go` 仍按模块行剪菜单；实测 cs01/staff01 `GET /api/browser-automation/tasks` = **200 `{list:[],total:0}`**，菜单无该分支 | 同一实例里"菜单没有、接口能调"；付费模块在 off 模式是否应锁，代码注释与赠送规则互相矛盾。**待 STAGE 2/3 判定** |
| DRIFT-04 | channelbus 路由/注解不一致 | `internal/controller/bridge_selector_health.go:95` 注解 `GET /api/channelbus/selector-health`；实际 `internal/router/router.go:856` `auth.GET("/bridge/selector-health")`；测试要求旧路径删除 | 基线 `TestAnnotationsMatchLiveRoutes` / `TestSetup_SelectedBridgeRoutes...` 红；文档/契约漂移 |
| DRIFT-05 | 客户列表非标准分页数组 | `/api/customer-360/list` 的 `data.list` 是 UUID→DTO 对象；前端 `List.vue:705` 专门适配 | 契约特例；第三方按 `list:[...]` 消费会空表 |
| DRIFT-06 | 根路径固定跳消息中台 | `router/index.js:127` `redirect:'/messageHub/list'`；README 主视觉是统一收件箱 | 登录后首屏是否符合"新用户工作台"预期 → UNKNOWN |

**UNKNOWN 清单**

| ID | 未证实问题 | 需要的证据 |
|---|---|---|
| U-01 | 登录后默认落地页应为消息中台还是工作台 | 产品文档无明示；需真人/产品确认 |
| U-02 | `TENANT_MODE=off` 下 browser-automation 接口放行是否有意 | 代码注释 A17 与实际赠送排除规则冲突 |
| U-03 | 后端全量测试套件（2451 文件）绿色状态 | 本轮只跑 `internal/router`（6 红）与前端全量（绿） |
| U-04 | AI 生成/知识库检索的真实质量 | 推理端点不可达；需可用 LLM/Embedding |
| U-05 | 各渠道真实收发 | 无渠道凭证/扩展登录态 |

## 6. 约定与雷区

1. **响应封套**：所有 API 走 `{code,message,data}`；`code=0` 成功。业务失败可能 HTTP 200 + 非 0 code（如 4301 模块未开通）[VERIFIED：`utils/request.js` 注释与拦截器]。
2. **鉴权双通道**：JWT 内存 + HttpOnly Cookie；前端不持久化 token [VERIFIED：`stores/user.js:40-46`、`request.js` withCredentials]。
3. **菜单双闸顺序不可换**：先模块闸、后角色闸；改 `service/menu.go` 顺序会让"菜单可见但接口 403"或反之 [VERIFIED：`service/menu.go:51-100` 注释]。
4. **模块归属靠路径表**：`middleware/module_route_patterns.go` 集中映射；新增收费路由必须补表，否则放行且只记 WARN [VERIFIED：`middleware/module_gate.go:20-30,85-96`]。
5. **数据隔离**：收件箱/客户接口按 `data_scope` + 租户过滤；seat 隔离有专门 e2e（`internal/router/seat_isolation_e2e_test.go`）[VERIFIED]。
6. **前端展示规则 ≠ 授权规则**：`utils/menuNavigation.js` 的 `listActions`/`routeOwners` 只收敛入口，不放大权限 [VERIFIED：文件头注释]。
7. **改前端菜单/路由**：必须同步 `user-server/internal/model/menu.go`（258 key）、`module_bindings.go`、`i18n/locales/*.json` 与 `user-web/src/router/modules/*.js`；只改一侧会出现死链或"菜单无入口" [VERIFIED：`docs/audit-2026-11-27-userweb-menu-structure.md` §1]。
8. **LTC 默认关**：`/sales-cockpit` 等端点未开开关时 503，不是故障 [VERIFIED：`docs/handbook/QUICKSTART-FOR-HUMANS.md:270`]。
9. **测试库固定 8217**：`testdb.go` 拒绝回退业务库 8202；跑 Go 测试必须先起 8217 并注入 `POSTGRES_TEST_*` [VERIFIED：`internal/pkg/testutil/testdb.go:105-117`]。
10. **外发闸门默认 block**：启动日志 `[reach-gate] 模式=block ... 有效授权=0`，任何非工具外发会被拒；验收触达类功能时不要把它当 bug [VERIFIED：`audit-server.log` 启动日志]。
