# 渠道数与账号路由：源码核对（2026-12-23）

**按入口回答：后端按需预设 12 码，前端静态选项 29 项，网关认识 32 码，收件箱人工回复只映射 6 个外部码和 2 个站内码。** 扩展注册 14 个网页渠道，9 个有解析与文本发送实现，5 个明确拒启拒发。租户能选多少、实际能送达多少，需另有租户配置、账号、客户端和回执证据。

基线：`hivemtk-user@5ec6ea7321eb05ef8a2ea8d19bc9945e7664882d`、`hivemtk-bridge@0ce03b31c66816fe6729ee245d184dd90b9d265c`。仅对本地源码按原始字符串去重、比较集合并追到调用分支；未查库、联网、构建、操作 UI 或收发消息。下文 `S/` = `hivemtk-user/user-server/internal/`，`W/` = `hivemtk-user/user-web/src/`，`B/` = `hivemtk-bridge/`，`M/` = `S/migration/migrations/`，`A/` = `B/src/channels/`。冒号后为基线行号。

## 逐码矩阵

取前端选项、网关已知码、消息中台词表和消息形态声明的并集，得 **34 个原始码**。其中 29 个前端值，加 `wechat`、`onebot`、`slack`、`wecombot`、`custom`。公众号有两个入口码，网页客服有两个站内码，`card` 借其他渠道投递；不能将 34 当成独立平台数。

- **目录**：预＝按需预设；迁＝v3.116 的 27 个全局种子；前＝前端静态值。**建号**：专＝必须去专管入口；通＝通用新建未按码排除，仍需存在可选渠道；台＝另有平台账号表及映射。`通+台` 不保证通用建号能配齐平台凭据。
- **收发**：回＝通用 Webhook 分派；直＝独立出站发送器；桥＝后端有 outbox 路径；网页＝扩展有匹配、解析和文本发送代码。`*` 表示网关标为实验。**入口**依次为收件箱人工回复（外＝外部、内＝站内）／主动触达分派／批量管道建单；`有` 仅指分支存在，`拒` 指有入口但下游明确拒绝，`—` 指该口径未列入或未发现对应实现。

| 原始码 | 目录 | 建号 | 收 | 发 | 人工／主动／批量 | 限制或逐码证据 |
|---|---|---|---|---|---|---|
| `douyin` | 预迁前 | 通 | 网页、回 | 桥 | 外／有／有 | `A/douyin.js:696,784,891,915` |
| `xiaohongshu` | 预迁前 | 通 | 网页 | 桥 | 外／有／有 | `A/xhs.js:614,671,778,830` |
| `tiktok` | 预迁前 | 通 | 网页、回 | 桥 | 外／有／— | `A/tiktok.js:549,604,674,704` |
| `xianyu` | 预迁前 | 通 | 网页 | 桥 | 外／有／— | `A/xianyu.js:610,665,735,765` |
| `kuaishou` | 预迁前 | 通 | 网页 | 桥* | 外／有／有 | `A/kuaishou.js:282,340,395` |
| `jd` | 迁前 | 通 | 网页 | 桥* | —／有／— | `A/jd.js:286,308,315` |
| `bilibili` | 迁前 | 通 | 网页 | 桥* | —／有／— | `A/bilibili.js:511,540,547` |
| `weibo` | 迁前 | 通 | 网页 | 桥* | —／有／— | `A/weibo.js:465,494,501` |
| `pdd` | 迁前 | 通 | 网页 | 桥* | —／有／— | `A/pdd.js:310,332,339`；缺桥接文本动作声明 |
| `taobao` | 迁前 | 通 | 拒启 | 桥*，扩展拒发 | —／—／— | `A/taobao.js:40-41,77-81` |
| `douyin_shop` | 迁前 | 通 | 拒启 | 桥*，扩展拒发 | —／—／— | `A/douyin_shop.js:40-41,77-81`；有文本、图片声明 |
| `kuaishou_shop` | 迁前 | 通 | 拒启 | 桥*，扩展拒发 | —／—／— | `A/kuaishou_shop.js:40-41,77-81` |
| `shopee` | 迁前 | 通 | 拒启 | 桥*，扩展拒发 | —／—／— | `A/shopee.js:40-41,77-81` |
| `walmart_us` | 迁前 | 通 | 拒启 | 桥*，扩展拒发 | —／—／— | `A/walmart_us.js:40-41,77-81` |
| `personal_wx` | 预迁前 | 通 | 伴生上报 | 桥* | —／有／— | 无网页适配器；客户端消费未核实，见下文 SageX |
| `qq` | 预迁前 | 通+台 | 回、伴生上报 | 桥*；另有官方试发 | —／—／— | `S/service/webhook_channel_qq.go:72-95`、`S/controller/qq_account.go:62,354-361`；统一发送器未见 QQ 直发工厂 |
| `wecom_listener` | 预前 | 通 | SageX 文本通知 | — | —／—／— | `S/channelcaps/manifests.go:129-139`；不在桥接出站表 |
| `wecom` | 预迁前 | 专+台 | 回 | 直 | —／拒／有 | 应用回复校验原会话、成员或群及配额，`S/service/outbound_impl_wecom.go:32-78`；主动拒发见下 |
| `wecomcs` | 前 | 专+台 | 回后拉取 | 直 | —／—／— | `S/service/webhook_wecomcs_puller.go:79-85,183`；文本 ≤2048 字节，48 小时内、客户再发言前最多 5 条，`S/service/outbound_impl_im_platforms.go:184-250` |
| `telegram` | 预迁前 | 专+台 | 回 | 直 | —／有／有 | 主动发送要求数字 chat ID，`S/service/proactive_reach.go:820-831` |
| `feishu` | 预迁前 | 专+台 | 回 | 直 | —／有／有 | 主动用 OpenID，`S/service/proactive_reach.go:906-914,1057-1061` |
| `whatsapp` | 预迁前 | 通+台 | 回 | 直 | —／有／有 | 回复查得末次来信超 24 小时时改用模板，缺模板拒发，`S/service/outbound_impl_whatsapp.go:24-58` |
| `dingtalk` | 迁前 | 通+台 | 专用回调 | 直 | —／有／有 | 回复需有效会话 Webhook；主动走机器人，`S/service/outbound_impl_dingtalk.go:19-51`、`S/service/proactive_reach.go:947-954,1064-1066` |
| `wechat` | — | 通+台 | 公众号专用回调 | 直 | 外／有／— | `S/controller/wechat.go:39-52,262-288,341`、`S/service/outbound_impl_wechat.go:11-25` |
| `weixin` | 迁前 | 通 | — | 工具转公众号 | —／—／— | `S/app/integration_reach_adapter.go:394-403`；无同名直发工厂 |
| `onebot` | — | 通+台 | 回、反向 WS | 直 | —／—／— | 反向 WS 或 HTTP，`S/service/outbound_impl_im_platforms.go:81-89,153-170` |
| `slack` | — | 通+台 | 回 | 直 | —／—／— | 会话必填，可沿用线程，`S/service/outbound_impl_im_platforms.go:38-68` |
| `wecombot` | — | 通+台 | 回 | 直 | —／—／— | 群机器人 Markdown，`S/service/outbound_impl_im_platforms.go:278-288` |
| `custom` | — | 通+台 | 回 | 直 | —／—／— | 固定协议回调，发送器写文本，`S/service/outbound_impl_im_platforms.go:301-335`；与任意自建渠道码分开 |
| `sms` | 迁前 | 通 | — | 短信服务商 | —／有／有 | 校验禁发时段、退订和配置，`S/service/sms/sms.go:256-289` |
| `email` | 迁前 | 通 | 仅见形态声明 | SMTP | —／有／有 | `S/service/email/email.go:117-153,184-230`、`S/service/email_compat.go:39-51`；未定位到收信适配器 |
| `web` | 迁前 | 通 | 声明；访客用 `web_embed` | 站内会话 | 内／—／— | 工具按会话 ID 发，`S/app/integration_reach_adapter.go:105,237-266` |
| `web_embed` | 迁前 | 通 | 访客会话 | 站内直投 | 内／—／— | `S/service/chat_visitor.go:312-358,734-752`、`S/service/message_hub.go:437-465` |
| `card` | 迁前 | 通 | — | 借五网页渠道 | —／—／拒 | 单条工具拼标题、描述及短链走文本，`S/app/integration_reach_adapter.go:501-534,541-575` |

## 目录、建号与账号身份

1. **目录随租户变化。** `S/service/channel.go:19-37,101-140,159-185,201-243,278-305` 按需补预设和租户开关；国内渠道功能关闭时按 `S/pkg/edition/edition.go:340-364` 的 18 码过滤，12 个预设只余 `tiktok/telegram/whatsapp/feishu/wecom`。全局行与租户预设读租户开关；其他自建行可单独启停。`S/service/channel_master.go:65-101,131-163` 支持自建，排除 `wecom/wecomcs`，`hivemtk-user/migrations/088_channels.sql:19` 要求 code 全局唯一。创建主数据不会注册收发器。
2. **通用建号按已有渠道 ID 校验。** `S/router/channel_routes.go:25-39,52-56`、`S/service/channel_account.go:35-72,258-293,425-449,509-531`：4 码专管，故在前端 29 码中其余 25 码仅通过这一项排除检查。`web/web_embed` 联动展示配置。`W/components/ChannelSelect.vue:43-53`、`W/views/channels/account-manage.vue:253-259,1002-1009` 同排 4 码，页面额外要求发送者名称标记；`W/views/channels/ChannelAccess.vue:89-94` 列四个专管入口。改绑另查已有映射与企微限制，见 `S/service/channel_account.go:295-320,555-562`。
3. **平台账号 ID 和渠道账号 ID 分开。** 表中 12 个「台」与 `S/repository/platform_channel_account.go:56-69`、`S/service/inbound_contract.go:52-73,103-117,156-165` 同集。通用回调按识别码核对渠道和账号，台类需换算平台主键；桥接上报显式写 `channel`，所以 QQ 两路的数字 ID 不宜混用。见 `S/controller/webhook.go:104-164`、`S/service/webhook.go:354-362`、`S/channelgw/protocol.go:450-471`。管理列表触发映射同步，需同码启用渠道和来源表（`S/service/channel_account_mgmt.go:47-54,65-79`、`S/repository/platform_channel_account.go:176-225`）。
4. **建号时自动关联的范围更小。** 5 处调用 `linkPlatformAccountOnCreate`：`S/controller/feishu_account.go:229`、`S/controller/wecom.go:108`、`S/controller/telegram_account.go:214`、`S/controller/whatsapp_cloud_account.go:169`、`S/controller/qq_account.go:207`；对应 `M/v3_135_0_platform_account_channel_backfill.go:58-64`，凭据校验也列这 5 码（`S/service/channel_account_credential.go:45-61`）。客服另走 `S/repository/wecomcs_configuration.go:19-52`，创建时可补 `wecomcs` 全局行。
5. **页面可选与凭据就绪分开。** `S/service/channel_catalog.go:44-80,81-170`、`S/service/channel_account.go:367-393` 汇合启用渠道与启用账号。`credential_ready` 仅对 `telegram/feishu/wecom` 核对映射和发送账号清单（`senderOptions` 缺失时只看映射），`wecomcs` 有映射即真，其余默认真。`W/stores/channelCatalog.js:31-90,111-125` 按渠道过滤账号，不按此标志剔除；`W/views/inbox/List.vue:87,1266-1269`、`W/views/messageHub/List.vue:141-148,537-547,1007-1031` 用动态目录。旧平台账号页只列前五个网页码（`W/views/platformAccount/List.vue:646-654`、`S/controller/platform_account.go:155-181`）。

## 收发路径与声明差异

- **回调与发送器。** 通用回调 12 码，抖音和 TikTok 共用解析；钉钉、公众号另走专用路由（`S/service/webhook.go:572-602,686-692`、`S/service/webhook_adapters.go:14-60`、`S/controller/webhook.go:70-95`、`S/router/platform_routes.go:103-109`）。统一出站先查 **11** 个直发工厂，再回退到 **16** 个桥接码（`S/service/outbound_registry.go:107-151`、`S/service/outbound_sender_{feishu,wecom,telegram,wechat,dingtalk}.go:14`、`S/service/outbound_sender_whatsapp.go:28`、`S/service/outbound_sender_im_platforms.go:4-8`）。两组无交集，27 码可选到发送器，含五个拒发骨架。QQ 官方试发与统一出站分属不同入口。
- **人工回复。** `S/controller/inbox_reply.go:49-110` → `S/service/inbox_reply_outbound.go:88-94,128-145,182-225,228-295,377-396`：外部仅前五网页码和 `wechat`，要求原始私聊入站、同租户同账号及收件人证据；`web/web_embed` 留在站内，其余返回 `no_route`。页面看 `delivery_status`，排队、平台受理、送达和未知分别处理（`W/views/inbox/List.vue:1175-1220`）。
- **主动触达。** 快速入口允许 18 码，与发送分派同集（`S/controller/proactive_reach.go:44-50,104-138`、`S/service/proactive_reach.go:471-566`）。按客户选路时指定码作为偏好，仍从默认 13 码追加有身份的候选，默认缺 `jd/bilibili/weibo/personal_wx/pdd`（`S/service/customer_domain_helpers.go:68-98`）。**`wecom` 有明确冲突**：该入口传 `IsAIReply=true`，装配的服务据此拒发（`S/router/service_routes.go:528-537`、`S/service/proactive_reach.go:864-872,1039-1053`、`S/service/wecom_integration.go:144-174`）；工具发送未设置此标记（`S/app/integration_reach_adapter.go:357-382`）。
- **选号差异。** `S/service/proactive_reach.go:665-699,797-807,885-892`：短信、邮件和钉钉跳过统一选号，其余先按码选渠道账号，失败回退 `S/repository/proactive_reach_repo.go:61-124` 的平台表或桥账号；其中 WhatsApp 查 `whatsapp_accounts`，映射来源为 `whatsapp_cloud_accounts`。`S/service/channel_dispatch.go:44-67,86-95,158-169,260-336` 与 `S/repository/channel.go:147-162` 显示仅凭码选号只查当前租户行，显式桥账号可回查全局行；默认检查行状态，完整租户开关见 `S/service/channel_status.go:95-128`。公众号主动发送读请求账号，工具传 0，0 取首个活跃账号（`S/service/wechat.go:297-305`）。
- **批量与工具。** `W/views/reachPipeline/Editor.vue:17,93,154-158`、`S/service/reach_pipeline.go:81-93,230-232,281-283` 同列 11 码。`S/app/reach_sender_wiring.go:147-200` 因缺卡片 ID 拒发 `card`；其 `web`、`wechat`、`tiktok`、`xianyu`、`jd`、`bilibili`、`weibo`、`personal_wx` 分支未列入建单白名单。`S/app/reach_tool_wiring.go:209-252` 则用 `weixin`，允许指定卡片子渠道，默认抖音。
- **桥接执行。** `S/channelgw/registry.go:217-259` 的 16 码含 12 个实验码；去掉 `qq/personal_wx` 后对应扩展 14 码（4 个未标实验、10 个实验）。交叉核对 `B/manifest.json:52-206`、`B/scripts/build.mjs:20-35`、`B/src/core/constants.js:245,260`、`B/src/background/injector.js:39-71`；抖音身份脚本不另计。`B/src/popup/index.js:878-888` 有 9 套选择器；其余五店铺 `match()` 恒假且发送抛错。前四网页有媒体钩子，其余五个有文本实现的网页缺该钩子，媒体可降为链接文本，发送前复核账号和会话（`B/src/content/common.js:293-309,374,611`、`B/src/core/channel-adapter.js:1942-1957,1968-2035`）。主动桥接响应可写 `sent`，此时仅见 `pending` 入队，仍需客户端认领、提交和回执（`S/service/proactive_reach.go:926-944`、`S/service/bridge_outbound.go:77-104,123-150,176-187`、`S/router/router.go:729-736`）。
- **能力登记。** `S/capregistry/channels.go:52-140` 有 56 项、30 个平台键；扣除知识库 `ima/webhttp` 剩 28 码。`feishu/whatsapp` 只登记回调，`dingtalk` 缺项，三者均有发送器。`S/service/capability_runtime.go:49-83,95-130,149-178` 将实现、配置和就绪分开；配置计数漏 `qq`，桥接发送即使已配置也不标平台级就绪。`S/channelcaps/manifests.go:10-300` 声明 31 码，缺 `weixin/web_embed/card`；例如 QQ 标官方机器人，客服和 `custom` 声明的出站形态多于此处文本发送器。
- **绑定与发送检查不同。** `S/controller/ai_agent.go:635-655,681-705`、`S/service/outbound_capability.go:22-35,73-87`：该绑定接口创建和更新均要求 `message.text.send/bridge`。只有 11 个桥接码具备声明，缺 `pdd/taobao/kuaishou_shop/shopee/walmart_us`；图片仅 `douyin/douyin_shop`。运行时路由另注入租户、账号状态和渠道匹配检查（`S/router/router.go:692,725`、`S/app/bridge_wiring.go:43-44`、`S/app/globals.go:46-48`、`S/service/outbound_bridge_authorizer.go:34-79`），不能仅凭声明推断所有入口都会拒发或放行。

## 词表、旧码与特殊值

- 网关已知与线索发掘候选 **32**＝桥接 16 ∪ 直连候选 18，交集 `qq/personal_wx`，缺 `web/card`（`S/channelgw/registry.go:143-167,217-259`、`S/channelgw/normalize.go:63-74`）。中台 **31** 缺 `wecom_listener/web/card`，用于平台列表和 Push 校验；统一入站另按事件渠道写行（`S/service/message_hub.go:40-92,344,848-853`、`S/service/inbox_ingress_persist.go:33-46,109-116`）。总览 **16** 行实际为 9 官方＋7 桥接，返回值却写死 `RealChannels=13/OfficialChannels=8/BridgeChannels=5`（`S/service/channel_overview.go:40-224`）。
- 模型常量也各有范围（历史盘点）：`S/model/message_event.go:6-42` 29 码，缺 `sms/web_embed/card/wechat/weixin`；`S/model/ai_agent.go:134-164` 27 码（这些旧渠道码常量现已下线）；`S/model/platform_types.go:10-19` 8 码。迁移中的枚举还单列 `custom`（`M/v3_22_2_enum_optimize_migration.go:108-116`）。
- `W/constants/channel.js:10-48,90-157` 的 29 条旧码映射（现已下线），如 `xhs_web→xiaohongshu`、`tmall→taobao`、`wx_personal→personal_wx`，均在网关和统一迁移中。网关 **34 条别名**另认 `xiaohongshu_web/ks/jd_chat/b站/personal_wechat`（`S/channelgw/normalize.go:14-58`）；历史统一迁移 **31 条**另认 `xiaohongshu_web` 和 `wechat→weixin`（`M/v3_116_0_channel_code_unify.go:36-130`、`hivemtk-user/migrations/100_channel_code_unify.sql:8-55`）。历史 SQL 还曾把 `wechat` 转为 `wecom`、名单外值转为 `system`（`hivemtk-user/migrations/047_pg_enums.sql:125-134`）。网关保留公众号双码，前端 `wechat` 仅作同名显示；智能体归一现统一走 `sourcechannel.Normalize`（`S/pkg/sourcechannel/sourcechannel.go`）。
- `M/initial_schema.go:386,425,454,465` 注册上述统一、平台回填、企微拆分及网页回填迁移。`M/v3_164_0_wecom_channel_split_migration.go:44-105` 补监听码并迁移特定旧账号、修复映射；`M/v3_179_0_web_display_channel_backfill.go:39-60` 为两种网页码补展示配置。不能从迁移文件推定实际库状态。
- `sagex`、`sagex-t<租户号>` 为旧接入服务码，管理页分开展示；历史绑定仅接受 `qq/personal_wx`，现行 SageX 分组绑定保留同组合法原始渠道，网关 SageX 标记仍只识别 `qq/personal_wx/wecom_listener`带 SageX 标记的通知默认禁自动回复，`wecomcs` 非文本也拒绝自动回复（`W/views/channels/channel-manage.vue:134-164`、`S/bridge/tenant_binding.go:164-195`、`S/bridge/handler_http.go:630-675,753-815`、`S/service/channel_auto_reply_policy.go:13-46,78-100`）。空渠道在路由规则或退订中表示不限，`*` 是事件模式，`in_app` 为员工站内通知，均不另计（`S/model/channel_route_rule.go:11-23`、`S/model/customer_do_not_contact.go:9-10`、`W/views/system/UserList.vue:668-669`）。
