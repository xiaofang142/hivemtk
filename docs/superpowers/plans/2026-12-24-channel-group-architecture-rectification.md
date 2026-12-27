# 渠道编码替换为分组编码的架构整改计划

- 日期：2026-12-24
- 基线：`hivemtk-user@e951a60af3d40bf1803f3bd6988b0609451bda98`
- 状态：架构论证与整改计划，待评审；尚未实施代码、数据库或发布变更
- 适用范围：`hivemtk-user`（`user-server`、`user-web`、`embed-sdk`、`website`）、`sagex`、`replyhelper`、桥接扩展/伴生端

## 1. 结论与核心决策

### 1.1 本轮确定的本质

本轮不改造成新的连接器平台，也不重建另一套并行业务子系统。本质是一次语义替换：

> **把贯穿全系统的旧 `channel_code` 职责替换为 `group_code`（`channel_code` 为历史字段，现已下线）。**

- `group_code` 是适配器/收发实现族分组编码，不是品牌渠道编码，也不是按方向固定切分的几个代码分支。
- 同一 `group_code` 可以承载多个同类品牌实现。例如 SageX/API 上报的一大类（抖音、小红书、QQ、微信等）可归入同一个实现分组（如 `sagex`）；回复 Telegram、飞书、企业微信等因为发送协议/API 实现不同，各自拥有独立实现分组编码。
- `group_code` 表驱动、可扩展；后续会增加新的分组编码，核心业务不应写死固定分组列表或按每个分组写 `switch` 分支。
- 统一识别码只负责定位账号；服务端从账号找出所属 `group_code`，再交给该分组适配器处理。上报、下行协议都不需要传 `group_code`，更不传品牌渠道码。
- 品牌差异下沉到分组适配器、部署侧适配器配置/插件和外部客户端本地实现；核心业务、队列、策略、通知、前端与数据库业务字段不再按品牌渠道分支。

### 1.2 已确认原则

1. 品牌渠道必须从系统彻底移除：平台核心、数据库业务 schema 与数据值、后端业务代码、前端选项/页面/API/i18n 中不出现品牌渠道枚举、品牌路由、品牌专用分支和品牌专用表。
2. 现有旧回调 URL、旧上报入口、旧 `/api/channelbus` gateway/outbox 路径与旧协议信封必须保留可达，不删除、不强制改址、不返回 404。
3. 保留旧入口不等于保留旧品牌业务分支。旧入口只做边界解析，内部按统一识别码/账号/凭据/上下文定位账号并读取 `group_code`，再进入分组适配器。
4. 上报和下行协议不传 `group_code`，也不以旧 `channel`/`platform` 品牌字段驱动路由；客户端只带统一识别码与凭据。
5. 业务数据一次性迁移保留，不做运行库清空重建；旧品牌表、品牌列、品牌枚举在迁移和清理后退出活跃 schema。
6. 协议适配器内部可以处理具体协议域名、字段、签名和限制；这是传输实现，不是平台核心品牌渠道模型。平台核心、数据库业务字段和前端配置不得出现品牌枚举与品牌分支。
7. 本计划分阶段实施，先替换路由维度与分组适配器，再清理数据库、前端和品牌专属页面，避免一次性大爆炸重写。

### 1.3 `group_code` 与品牌边界

- `group_code` 只表达“用哪套适配器/收发实现族处理”，不表达品牌渠道身份。
- 一个实现族可能服务多个品牌；是否归入同一分组取决于底层接入/发送协议和适配器实现是否共用，不取决于品牌数量。
- 账号显示名称由运营自由填写（可以是普通文本），不参与路由、能力、权限和查询逻辑。
- 旧 `channels` 品牌目录不再作为账号归属和业务路由依据；其历史数据需要映射到分组编码后迁移。
- 早期实施允许分组适配器代码/配置中保留具体协议实现细节；核心 Service、Repository、策略、队列条件、前端选项和数据库活跃业务字段不再出现品牌枚举。

## 2. 现有代码与数据调研依据

### 2.1 现有系统已有一条贯穿全链路的 `channel_code` 维度（历史字段，现已下线）

| 环节 | 现状 |
|---|---|
| 账号归属 | `channel_accounts.channel_id -> channels.code`；`channels` 是品牌目录 |
| 账号识别 | `channel_accounts.identify_code` 是账号级唯一码；当前解析账号后仍继续读 `channel_id -> channels.code` 分支 |
| 入站协议 | `/api/channelbus/gateway` 的请求体/查询带 `channel`；`/api/channelbus/outbox`、`/outbox/ack` 按 `channel + account_id` 定位 |
| 消息总线 | `message_hub.platform` 存品牌码，唯一索引 `(platform, account_id, msg_id, conversation_id, direction)` 与认领/统计都依赖它 |
| 会话与事件 | `inbox_conversations.platform`、`webhook_events.platform`、`bridge_accounts.channel`、`channel_agent_bindings.channel_type`、`platform_channel_accounts.platform`、`reach_delayed_outbound.platform` 等均存品牌码 |
| 入站分发 | `webhook.go` 的 `dispatchToChannel` 按品牌 `switch`，各 webhook adapter 按品牌注册 |
| 出站发送 | `outbound_registry.go` 使用 `map[WebhookChannel]OutboundSenderFactory` 按品牌注册 sender；各 `outbound_sender_*` / `outbound_impl_*` 按品牌实现 |
| 渠道能力注册 | `channelgw.Registry` 已有 `Transports`、`OutboundPath`（`bridge_outbox`/`none`）、`MineMode`（`bridge`/`direct`/`none`）、`Experimental` 等能力位，但 key 仍是品牌码；`Default` 逐个登记 douyin/xiaohongshu/kuaishou/xianyu/tiktok/jd/bilibili/weibo/personal_wx/qq/pdd/taobao/douyin_shop/kuaishou_shop/shopee/walmart_us 等 |
| 策略/通知 | `channel_auto_reply_policy.go`、`ai_reply_recovery.go`、`webhook_ai.go`、`employee_notify.go`、`lead_notify.go`、`lead_mining_notify_route.go`、`supply_chain_owner_notify.go` 等存在品牌枚举/switch |
| 前端 | `constants/channel.js` 维护 29 条品牌 `CHANNEL_OPTIONS`、别名映射、平台分组映射；`ChannelSelect.vue` 从 `/api/channels/catalog` 取品牌下拉；存在大量品牌专属页面、路由与 API |

这说明：现有链路已经共享一个统一的路由维度。把该维度从品牌 `channel_code` 换成适配器实现族的 `group_code`，在架构上是同类 key 替代，能够复用现有 registry、队列和策略框架，而不是重做全部业务。

### 2.2 规模数据（静态盘点）

- 非测试、非迁移 Go 代码品牌相关原文命中约 2625 处、323 个文件（含字符串/注释；此前静态审计为约 217 处直接渠道判断/104 个文件，加间接判断约 311 处/132 个文件）。
- 后端存在品牌命名文件 23 个 controller、59 个 service、20 个 repository（范围统计，不是全部都需要删除，部分可下沉进分组适配器）。
- 前端 `user-web/src` 约 104 个文件出现品牌名称/编码。
- 本地开发库 `user_db` 只读采样：
  - `channels` 27 行、27 个不同 code，含 `tenant_id=0` 预设 25 行与 `tenant_id=1` 测试渠道 2 行。
  - `channel_accounts` 11 个账号，分布在 5 个渠道：Telegram 4、Feishu 2、WeCom 2、小红书 2、抖音 1。
  - `message_hub.platform` 有 12 种品牌值（telegram 341、douyin 193、xiaohongshu 120、xianyu 94、personal_wx 10、wecom 5、custom 5 等）。
  - `inbox_conversations`、`customer_sessions`、`webhook_events`、`reach_delayed_outbound`、`platform_accounts`、`platform_channel_accounts` 均有品牌/platform 值。
  - 数据库共 502 张 public 表；41 张品牌命名表；45 张表有 `platform` 列；品牌/platform 相关列共 69 个；`customers`/`system_users` 有 `wecom_user_id`、`feishu_open_id`、`telegram_chat_id`、`wechat_open_id` 等字段。
  - 本地非空品牌表包括：`whatsapp_accounts` 30 行、`whatsapp_message_templates` 28 行、`feishu_accounts` 18 行、`dingtalk_app_accounts` 8 行、`telegram_group_members` 64 行、`douyin_cards` 25 行、`wecom_account_health` 等。

> 本地库只用于证明结构耦合和迁移范围。生产盘点在阶段 0 只读执行，不能以本地采样替代。

## 3. 目标模型：用分组编码替换渠道编码

### 3.1 核心数据模型

保持现有主链路结构，减少新子系统：

1. **分组注册表 `channel_groups`**
   - `group_code`：分组编码，主键；表驱动可扩展，不是固定 6 个枚举。
   - `name`：运营/配置显示名。
   - `direction` / `transport`：说明支持的入站/出站与传输形态（用于调度和筛选，不是写死分支）。
   - `outbound_path`：如 `bridge_outbox` / `direct_api` / `web` / `none`，沿用现有能力位语义。
   - `mine_mode`、`transports`、`capabilities`、`experimental`、`enabled` 等通用能力配置。
   - `adapter_ref`：不透明适配器实现引用。
   - 初始分组按现有实际适配器实现族划分，例如：
     - `sagex` 一类：统一承载 SageX/桥接/伴生端本地采集上报与 ReplyHelper/桥接 outbox 执行的一组品牌（抖音、小红书、QQ、微信、企业微信监听等）。
     - Telegram、飞书、企业微信自建应用、企业微信客服、WhatsApp 等发送 API/协议实现不同的平台，各自使用独立 `group_code`。
     - 网页会话、网页 WebSocket/本地推送等按实现归入网页适配器分组。
     - 具体分组数量、编码和归并关系在阶段 0 基于真实 adapter/registry 与协议实现核对后落表；不在业务代码写死分支。

2. **业务账号 `channel_accounts`（保留为主表）**
   - 保留租户、ID、名称、状态、负责人、权限、回复/线索策略、`identify_code`、`prev_code`/`prev_valid_until` 等。
   - 移除 `channel_id` 的品牌归属含义；改为 `group_code`（外键/引用 `channel_groups.group_code`），即“该账号由哪个分组适配器处理”。
   - 账号的适配器专用配置/凭据/平台外部账号 ID 放在适配器账号配置中，以 `account_id` 关联；不进入核心路由分支。
   - 同一账号如需多个外部连接实例，由适配器账号配置区分，或建立多个同组账号；不以品牌字段区分。

3. **统一识别码**
   - 保留 `identify_code`：`cid_` + 18 字节随机数 base64url，全局唯一。
   - 只负责定位 `tenant + account`；不表示协议/品牌/分组。
   - 轮换保留 `prev_code + prev_valid_until` 宽限；迁移保留现有账号码；新账号创建时强制生成非空唯一值。
   - 账号凭据与平台外部连接凭据分开管理，支持凭据轮换；不要求客户端传 `group_code`。

4. **分组适配配置**
   - 现有平台账号表/配置表中的凭据、外部账号 ID、回调参数、模板/配额等继续由分组适配器使用，可逐步迁入不透明配置/密钥引用。
   - 这些是适配器实现状态，不作为平台核心业务判断字段；后续清理品牌表时统一收纳到通用适配器配置/外部身份结构。

5. **现有消息/会话/队列表**
   - `message_hub`、`inbox_conversations`、`webhook_events`、`bridge_accounts`、`channel_agent_bindings`、`platform_channel_accounts`、`reach_delayed_outbound` 等表中的品牌 `platform`/`channel` 字段改为 `group_code`（或由账号读取分组，不再把品牌码放进核心 key）。
   - 唯一索引、认领条件、筛选条件改为 `(group_code, account_id, ...)` 等通用字段；账号 ID 保留，避免不同账号消息/任务冲突。
   - 消息历史与投递任务当前混合的问题可在后续独立治理；本轮不把重写消息总线或强制拆分 `message_hub` 作为前置，只需解除品牌路由耦合。

### 3.2 `group_code` 的职责边界

- 用 `group_code` 替换旧 `channel_code` 在以下位置的职责：
  - 账号归属与入站识别后的路由；
  - 入站事件分发与适配器选择；
  - 出站 sender/outbox 选择；
  - 队列/认领/幂等 key 中的渠道维度；
  - 自动回复、AI、恢复、通知策略的分组条件；
  - 前端筛选、配置与能力展示。
- 核心业务不得出现品牌渠道常量、品牌 switch、品牌专用表名和品牌专用 API 分支。
- 不同分组协议差异由分组适配器承担；同一分组内部品牌差异由该分组适配器根据原始事件/账号配置解析成规范事件和通用能力结果。
- 新增品牌到已有分组：不需要改核心业务代码，只增加/配置该品牌客户端适配或分组配置。
- 新增 `group_code`：增加分组表数据、能力声明和适配器实现/配置即可；核心通用流程不因新增分组重写；只有全新通用传输形态才扩展通用接口或调度器。

## 4. 入站与下行协议设计

### 4.1 入站

- 旧回调 URL、旧 SageX/桥接上报入口、旧 channelbus gateway 入口全部保留。
- 服务端从统一识别码、旧入口上下文中已知的账号 ID、绑定凭据或回调 token 定位账号；读取 `account.group_code`；再按该分组的适配器解析/验签。
- 上报请求不要求传 `group_code`，也不把旧品牌 `channel`/`platform` 字段作为路由依据。
- 旧协议字段可为了兼容继续被接收，但只作为旧入口载荷交给分组适配器解析原始协议；不得进入核心路由条件。
- 新通用入口可按分组适配器提供统一回调路由；具体 URI 形态在实现方案中确定，旧路径映射保留。
- 分组适配器输出规范事件：`tenant_id`、`account_id`、`group_code`、`event_id`、`conversation_ref`、`sender_ref`、`content`、`occurred_at`、必要事实。
- 轮询类（Telegram polling、WeCom 客服 puller）由通用调度器按分组/账号配置驱动，协议细节留在适配器内。

### 4.2 下行

- 回复已有会话：由会话所属账号/外部连接确定账号与 `group_code`，调用对应分组 sender；不让客户端传 `group_code`。
- 主动/批量发送：任务指定账号（或统一识别码）与会话/目标；服务端查账号 `group_code`，按分组能力和适配器 precheck 执行。
- 旧 `/api/channelbus/outbox`、`/outbox/ack` 路径与旧信封保持可用；旧客户端可能仍传 `channel`/`account_id`，服务端可以接收兼容，但路由以服务端账号/凭据解析出的 `group_code` 为准，不信任客户端品牌码；需要向后兼容旧客户端所需字段。
- SageX 组账号的出站走 `outbound_path=bridge_outbox` 的通用 outbox 协议，供 ReplyHelper/桥接扩展拉取；具体本地品牌发送逻辑在客户端适配器。
- Telegram、飞书、企业微信等直连组走各自分组的 `direct_api` sender；`outbound_registry` 改为按 `group_code` 注册。
- 业务核心只做账号状态、能力、会话、目标、幂等、频率/权限校验；平台时间窗、模板/消息限制等由分组适配器 precheck 返回。

## 5. 分阶段实施计划

### 阶段 0：只读盘点与分组映射确认

- [ ] 盘点生产与测试库：`channels`、`channel_accounts`、品牌表、`platform` 列、品牌枚举数据量和旧业务依赖。
- [ ] 盘点现有适配器/发送实现，按协议实现族确定初始 `group_code` 列表及归并关系；逐个确认每个旧品牌 code 的目标 `group_code`。
- [ ] 列出旧入口清单：旧回调 URL、channelbus gateway、outbox、ack、SageX 上传、桥接/伴生端、Embed SDK，以及当前调用方。
- [ ] 确认品牌专属功能（WhatsApp 模板/草稿/批量、卡片、Telegram gate、企业微信健康页等）哪些保留为通用能力、哪些下线或延后。
- [ ] 确认短信/邮件/站内通知/卡片在目标模型中的定位。
- [ ] 完成旧入口兼容映射、数据一次性迁移脚本和回滚/离线备份方案。

### 阶段 1：核心路由键替换

- [ ] 建立表驱动 `channel_groups` 并写入初始分组种子与能力配置。
- [ ] `channel_accounts` 增加 `group_code` 并迁移旧账号；过渡期保留 `channel_id` 兼容读取，停止读 `channels.code` 做业务分支。
- [ ] 统一识别码定位账号 -> 读取 `group_code` 的通用解析器；确保上报/下行不需要传 `group_code`。
- [ ] `channelgw.Registry`、`outbound_registry`、入站 `dispatchToChannel`、队列认领/统计改为按 `group_code` 路由或按账号读取分组。
- [ ] 旧入口控制器/路由保留并接入新解析器；旧品牌字段不再决定业务路由。

### 阶段 2：分组适配器与业务链路去品牌

- [ ] 将现有 webhook/平台入站适配器、sender、轮询器、bridge outbox 实现按分组归位到分组处理器/适配器。
- [ ] `sagex` 分组统一承载本地采集上报与 bridge outbox；`telegram`/`feishu`/`wecom` 等各实现分组注册自己的协议处理器和 sender。
- [ ] 自动回复、AI 恢复、自动回复策略、通知路由清理品牌 switch；改为按 `group_code`、能力位、账号配置和规范事件事实判断。
- [ ] 通知目标统一为账号、服务端点、内部用户等通用目标；保持与客户会话动作的区分。
- [ ] 旧互通接口与数据兼容验证，不删除现有旧路径。

### 阶段 3：数据库、前端与业务表清理

- [ ] 将 `message_hub.platform`、`inbox_conversations.platform`、`webhook_events.platform`、`bridge_accounts.channel`、`channel_agent_bindings.channel_type`、`platform_channel_accounts.platform`、`reach_delayed_outbound.platform` 等核心 key 迁移到 `group_code`/账号维度；索引、唯一约束、队列查询同步改造。
- [ ] 迁移旧品牌表数据到通用账号配置/外部身份/模板/任务结构；删除活跃 schema 中品牌表、品牌列、品牌枚举和 `channels` 品牌目录。
- [ ] 前端移除 `constants/channel.js` 的品牌选项/别名/映射、品牌专属页面/路由/API/i18n；改为按账号、分组能力、表驱动配置渲染通用页面；账号名称自由填写。
- [ ] 保留旧前端地址的只做通用页面重定向或隐藏兼容，不展示品牌渠道内容。
- [ ] 配置/凭据满足“数据库不体现品牌名称”要求：平台专用协议细节、端点和凭据通过不透明配置/密钥引用保存或放部署侧适配器配置。

### 阶段 4：外部客户端与兼容验证

- [ ] SageX 五个监听端保留本地平台解析；上传继续可达旧入口，只携带统一识别码/凭据；服务端由账号 `group_code=sagex`（示例）路由。
- [ ] ReplyHelper、桥接扩展、伴生端保留旧 outbox/channelbus 路径协议；认领/下行只依赖统一识别码/账号与凭据，服务端派生分组；其余本地品牌发送适配留在客户端。
- [ ] Embed SDK/网页会话保持旧入口，内部归入网页分组，不要求客户端传 `group_code`。
- [ ] 模拟旧版本客户端回归：旧品牌字段仍被接收但不用于核心路由，不出现 404/断连。

### 阶段 5：上线与清理验收

- [ ] 目标环境离线备份；执行数据迁移；验证账号/消息/会话/任务/模板业务数据保留。
- [ ] 新旧入口 smoke：旧回调、旧 gateway/outbox、旧上传、网页会话、人工回复、AI 自动回复、通知、投递回执。
- [ ] 静态门禁与测试通过；删除残留品牌代码/表/列/页面，形成证据与上线记录。
- [ ] 更新文档中的分组 register 清单与新增分组操作手册。

## 6. 验收标准

### 6.1 架构与代码门禁

- 核心业务路由不再用品牌渠道码/旧 `channel_code` 选择入站、出站、策略、队列或通知；统一使用 `group_code`、账号、能力、规范事件事实。
- 同一 `group_code` 下多个品牌可共存（如 `sagex` 分组）；核心代码不按品牌增加分支。
- 新增品牌到已有分组：不需要改核心业务代码；新增 `group_code`：以分组数据、能力配置、适配器注册扩展为主，不批量改核心 switch。
- 旧入口路径字符串只在边界路由/兼容映射/适配器声明中出现；不出现在 Service/Repository/Model 品牌分支、前端选项或数据库业务枚举中。

### 6.2 协议与功能验收

- 上报/下行协议不传 `group_code` 或品牌码，仍能通过统一识别码/账号凭据定位账号并派生正确 `group_code`。
- 旧回调、旧 channelbus gateway/outbox/ack、SageX 上报路径、网页会话入口全部可达且功能正常。
- 入站、会话匹配、自动回复、人工回复、主动发送、outbox 认领/提交/回执、轮询、通知路由均有测试证据。
- 多个同方向连接存在时能由账号凭据/上下文唯一确定或明确拒绝，不能靠客户端传分组码或按品牌猜测。
- 平台限制由分组适配器 precheck 返回，核心仅按能力/策略处理。

### 6.3 数据与前端验收

- 活跃业务 schema 中不存在 `channels` 品牌目录、品牌命名业务表、`platform` 品牌列、品牌专用外部 ID 字段；账号归属用 `group_code`/账号配置表达。
- 数据库活跃业务数据中不保留品牌渠道枚举作为路由或查询字段；旧业务数据已完整迁入通用结构，未清空重建。
- 识别码保持全局唯一与轮换宽限；现有账号识别码迁移保留。
- 前端无品牌选项、品牌别名映射、品牌页面/API/i18n/筛选；账号名称可自由填写且仅作展示；分组/配置页面由表驱动分组和能力生成。

## 7. 风险与待确认事项

1. **初始 `group_code` 划分**：阶段 0 需要逐个核对现有 sender/入站实现，确定哪些品牌真正共用协议实现而合并（如 SageX 本地采集/桥接），哪些协议不同需独立分组（如 Telegram、飞书、企业微信、企业微信客服、WhatsApp）；不能把品牌数量和分组数量绑死。
2. **旧入口兼容边界**：旧渠道入口中的品牌字段/路径必须能被接收，但不能成为业务路由；迁移前需确认哪些旧回调地址、客户端版本和第三方调用方仍在用。
3. **数据库零品牌严格程度**：协议端点/凭据作为不透明配置或密钥引用保存时，是否允许密文中包含协议信息；若要求连存储值也完全无品牌字符串，必须把配置/凭据放外部配置中心，数据库只存引用。
4. **品牌专属功能**：WhatsApp 模板/草稿/批量任务、卡片、Telegram gate、企业微信健康/监控等，需要确认保留为通用能力、下线或延后；不能原样保留品牌专用页面。
5. **短信/邮件/卡片/站内通知**：按服务端点、内容格式、内部目标处理，不与账号会话品牌渠道混合；具体分组归属在阶段 0 确定。
6. **`message_hub` 历史队列**：本轮只要求将品牌 key 替换为分组/账号，不做消息与投递任务大拆分的必选前置；若后续要拆投递 outbox 独立表，另行计划。

## 8. 与旧版计划的差异

- 放弃“固定 6 个方向分组 + 新增绑定平台子系统”的设计。
- 采用“表驱动、可扩展的 `group_code` 适配器实现族”替换旧 `channel_code`；初始分组数量由真实实现决定，后续可新增。
- 保留旧账号、消息、会话、队列主链路和表，先做路由 key 与分组适配器替换，再做数据库/前端品牌清理。
- 保留旧入口/旧协议/旧回调；客户端只带统一识别码和凭据，服务端派生 `group_code`。
