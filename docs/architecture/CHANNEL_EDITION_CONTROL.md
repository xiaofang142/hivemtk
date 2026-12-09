# 渠道版本类型控制（开源版/定制版）

## 背景

版本类型决定国内渠道是否可见：`opensource` 只开放公开支持的渠道（企业微信、飞书与国外渠道），
`custom` 开放全部渠道。原链路只有两个来源：环境变量 `EDITION`/`VERSION_TYPE`（默认
`opensource`）和平台心跳下发的 `version_type`（`internal/platform/client.go` 调用
`edition.SetCurrent`）。二者都是实例级、进程级状态，用户端没有任何本地控制入口。

本次把渠道控制、开源版、定制版收敛到 `/channels/manage` 一个页面，同时保留心跳作为
「本地未设置时的引导默认」。

## 存储位置论证

| 方案 | 优点 | 代价 |
| --- | --- | --- |
| `tenants.version_type` 列 | 与租户一一对应，语义直观 | `tenants` 是全局表；离线单机模式不建租户行（`TENANT_MODE=off` 时表为空），本地设置无处可放；每个请求多一次全局表查询 |
| 专用设置表 `tenant_edition_settings` | 结构显式、单行唯一键；与参数中心彻底隔离；`tenant_id` 无外键，离线模式用默认租户即可 | 新增模型/建表登记/仓储/用例 |
| `tenant_config_params` 覆盖行（`edition.version_type`） | 复用既有租户隔离、upsert 与审计 | 键是隐式约定；参数中心的 `POST /manage/config-params/:group/reset` 仍能整组删除它，「唯一控制点」只能靠约定，不能靠结构保证 |

**决策：专用设置表 `tenant_edition_settings`。** `(tenant_id)` 唯一，一行保存 `version_type` 与
`updated_by`。`tenants` 列的硬伤是离线模式没有租户行；`tenant_config_params` 虽然现成，
但通用参数重置接口可以绕过渠道页删掉这一项。专用表让 `/channels/manage` 与
`GET/PUT/DELETE /api/channels/edition` 成为唯一读写入口，参数中心既看不到也碰不到。
仓储方法显式带 `tenant_id` 条件，隔离仍由多租户 callback 兜底；HTTP 写入由全局
`AuditMiddleware` 记入 `operation_logs`，设置行本身保留最后操作人。

## 优先级模型

读取顺序（`internal/pkg/edition`）：

1. `edition.WithContext` 显式覆盖（测试、特殊链路）；
2. context 内的本地设置查询器（`WithLocalSettingLookup`，按请求使用）；
3. 进程级本地设置解析器（`SetLocalSettingResolver`，由路由装配注入）；
4. 全局值：平台心跳 `SetCurrent` 下发值，其次环境变量，最后 `opensource`。

第 3 层是必要的：`tenant.OnlyTenant` 会剥离 context 里的其它 value（webhook、bridge、后台扇出都会用到），
只保留租户 ID；把解析器放在进程级，任何拿得到租户上下文的链路都能读到本地设置，而不必逐条改造。
本地设置一旦存在即压过心跳；心跳只影响第 4 层。解析失败时沿用第 4 层，保持升级前行为。

## API

- `GET /api/channels/edition`：登录即可读，返回 `effective`、`source`（`local`/`heartbeat`/`default`）、
  `local`、`has_local`、`heartbeat`、`heartbeat_confirmed`、`options`。
- `PUT /api/channels/edition`：仅管理员（`AdminAuthMiddleware`），body `{"version_type":"opensource|custom"}`，
  写租户设置行并记审计。
- `DELETE /api/channels/edition`：仅管理员，删除设置行，恢复跟随平台默认。

租户 ID 一律取自请求上下文（`channelTenantID`），仓储再显式带 `tenant_id` 条件，多租户隔离不依赖调用方自觉。

## 前端

`/channels/manage` 页面顶部新增「渠道控制」卡片：版本类型单选（开源版/定制版）、来源标签、
当前生效值，以及存在本地设置时的「跟随平台默认」按钮。非管理员只读。切换成功后刷新渠道目录与列表，
使渠道 tab 的启停控制立即反映新的可见范围。其它页面不提供版本类型入口。

## 兼容性

- 未写本地设置时，读取结果与旧实现完全一致（心跳/环境变量/默认值）。
- 心跳上报仍使用实例级 `edition.Current()`；多租户下每个租户可有不同本地设置，实例级上报只表示引导默认。

## 验证

- Go：edition 优先级单测；repository 往返与隔离；service 的保存/读取/重置、双租户隔离；controller 的管理员守卫、
  租户缺失、入参校验与响应来源；router 路由注册（静态 `/channels/edition` 与 `/channels/:id` 共存）。
- 前端：vitest 覆盖来源展示、切换写入、恢复默认、非管理员只读。
