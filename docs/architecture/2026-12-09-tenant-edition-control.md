# 商户版本与渠道管理

2026-12-15 起，平台管理员在商户管理页维护 `merchants.version_type`。用户端在关联商户的心跳成功后采用平台返回的 `opensource` 或 `custom`。未收到有效版本前，使用启动环境配置，未配置时默认开源版。历史 `tenant_edition_settings` 行保留，退出生效路径。原用户端版本接口仅支持读取，写入和重置均返回 403。

渠道管理合并当前租户与公共模板，按商户版本过滤，再按租户保存的启停状态显示。渠道管理、可用选项和执行检查使用同一套规则。公共模板开关只写入当前租户。

## 2026-12-09 历史方案（已停用）

- 日期：2026-12-09
- 范围：`user-server`、`user-web`
- 入口：`/channels/manage`「渠道控制」区（唯一控制点）

## 问题

版本类型原先来自两处：环境变量 `EDITION` / `VERSION_TYPE`，以及平台商户的
`merchants.version_type` 经心跳响应下发后 `edition.SetCurrent` 覆盖。后者是
**部署级（商户级）** 开关：一个部署下所有租户共用一个值，平台改一处全体生效，
租户自己无法按需切换。线上曾出现租户已有渠道账号、但门店版本被平台置回
`opensource`，`/channels/manage` 三个页签全部为空的现象。

## 存储选型

| 方案 | 优点 | 缺点 |
|---|---|---|
| `config_params` + `tenant_config_params` 覆盖行 | 现成租户覆盖、审计日志、参数缓存与通用管理 API | 通用参数中心会成为第二个控制入口，与「唯一控制」冲突；需要额外登记参数定义与租户作用域；平台默认值会让版本类型与全局旋钮耦合；读取点仍需经 service 层解析器桥接 |
| `system_config_kv`（键值行） | 不建表、天然按租户分域 | 无类型与审计列、魔法字符串键、无缓存，重要租户身份设置与业务 KV 混在一起 |
| `tenants.version_type` 列 | 与租户一一对应，语义直观 | `tenants` 是全局表；离线单机模式（`TENANT_MODE=off`）不建租户行、表为空，本地设置无处可放；每个请求多一次全局表查询 |
| **新表 `tenant_edition_settings`（采用）** | 单一职责、显式列与审计字段（`updated_by`/时间戳）、不进通用参数页、可精确失效缓存、读取路径稳定 | 新增一张表与仓储/服务代码 |

结论：采用新表。它把版本类型固定在「租户身份设置」这一语义上，通用参数页
不会出现第二个开关，缓存也可以按租户精确失效。

## 生效方案

- 解析顺序：请求上下文显式覆盖 → 本租户 `tenant_edition_settings` 行 →
  环境变量（`VERSION_TYPE` 优先，其次 `EDITION`）→ 默认 `opensource`。
- `edition` 包保持叶子依赖：由 `app.InitEditionRuntime()` 注入租户解析器，
  底层仓储/服务不反向 import edition 的调用方。
- 解析器必须是**进程级**（`SetTenantResolver` 注入包级变量），不能只挂在请求
  context 上：`tenant.OnlyTenant` 会剥离 context 里的其它 value（webhook、bridge、
  后台扇出都会走这条路径），只保留租户 ID。挂在进程级后，任何拿得到租户上下文
  的链路都能读到本地设置，不必逐条改造调用点。
- 租户解析结果按租户缓存 30 秒；写入在当实例立即失效缓存，多实例部署最多
  一个 TTL 后一致。
- 平台心跳不再下发/应用 `version_type`；心跳请求仍保留该字段用于平台侧展示。
- 渠道账号/渠道主数据的所有版本门继续走 `edition.AllowsContext(ctx, …)`，
  调用方无需改动。

## 迁移

- 没有显式租户设置时行为与升级前一致：环境变量兜底，最终默认开源版。
- 升级前依赖平台心跳为定制版的部署：升级后先由环境变量 `EDITION=custom`
  兜底，或由管理员在 `/channels/manage` 逐租户设置；平台侧开关不再生效。
- 线上租户（如 `work.xapptool.cn` 对应租户）需在发布后由管理员在该页面
  设置为定制版，这是一次性的运营动作，不在代码中自动回填。

## 接口与界面

- `GET /api/channels/edition`：返回 `version_type` 与来源（`tenant`/`env`/`default`）。
- `PUT /api/channels/edition`：仅管理员（`RequireAdminMiddleware`），接受
  `opensource` / `custom`（含既有别名归一化），非法值 400。
- 前端在渠道页顶部展示版本类型、来源与说明；非管理员只读。

## 验证

- Go：`edition` 解析优先级、仓储租户隔离、服务缓存/失效/校验、控制器接口与
  管理员门禁（表驱动 + 真实 PostgreSQL 8217）。
- 前端：`tests/unit/channel_edition_control.test.js` 覆盖管理员切换与非管理员只读。
