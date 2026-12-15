# 五会话线上验收与真实流量监测（2026-12-15）

被测版本：`005921832`（API `005921832`，链 A 最终发布于 2026-12-15 23:50:58；前端线上版本 `d61ab5f42-1797349502431`，链 D 23:45 同步）。
环境：生产 `https://workapi.xapptool.cn`、`https://work.xapptool.cn`、`https://manage.xapptool.cn`、生产 PostgreSQL `user_db`。

## 1. 部署与迁移

- API/健康：`GET /api/health` HTTP 200 `code=0 status=ok`；容器 `mtk-user-server` running，最终启动 `2026-12-15T15:50:58.680946949Z`，线上二进制 sha256 `6a8bea678c86383b…`（见 `PROD_TOPOLOGY_CHANGES.md`；曾于 23:45:48 发布 `d61ab5f42`，23:50:58 发布 `005921832`）。
- 迁移记录：`v3.144.0`、`v3.146.0`、`v3.147.0`、`v3.148.0`、`v3.149.0`、`v3.150.0`、`v3.151.0`、`v3.152.0`、`v3.153.0`、`v3.154.0` 均 `completed`；新增表存在；启动日志 `[migration] 同步迁移完成`。`reply_message_receipts` pending=0；`v3.152.0` 将历史过期 running 批次置 `expired`、冻结收据转 `review`。
- 未登录受保护路由均 401（路由已注册且受保护）：`/api/agent-quality/accounts/4/policy?module=lead`、`/api/agent-quality/reviews`、`/api/agent-quality/accounts/4/model-status`、`/api/agent-quality/accounts/4/tag-suggestions?limit=5`、`/api/channel-accounts/10/reply-group-grants`。

## 2. 五会话成果线上核验（ego-browser 逐页显式 goto + 语义快照）

- TaskSpace：`hivemtk-online`（spaceId 1），复用用户登录态。
- **渠道缺失与开源版/定制版显示规则**：
  - `#/channels/manage` 显示微信、QQ、抖音、小红书、企业微信、微信公众号、WhatsApp、Telegram、飞书、快手、闲鱼等渠道；页面无开源版/定制版控制。
  - 生产 `channels` 共 27 个且 27 个启用。
  - `#/channels/accounts` 显示 `hivemtk-企业微信客服`、`hivemtk-workspace` 等账号与渠道信息。
  - 平台端 `#/platform/merchant/list` 商户管理页显示“版本类型”列及“开源版”选择控件。
- **熟悉项目结构和核心功能（XCRM 一期）**：
  - `#/crm/list` 显示“客户统一主数据”“新增客户”“去重与合并”“导入与导出”“关键词/行业/负责人”“来源账号/来源渠道/负责人/合并指向”等控件与列。
  - `#/crm/companies` 显示“公司主数据”“维护公司档案并关联客户”“新增公司”“公司名称”“行业”“暂无公司”。
- **三类智能体消息链路**：
  - `#/message-journey` 显示消息旅程监测链路：接入 → 消息总线 → 自动回复 → 线索总结 → 线索通知；页面质量读数显示线索判定/产出数据。
  - `#/message-journey/reviews`（`c2f6d793f` 新增）线上只读快照显示质量复核页、抽样指标与复核列表（共 101 条，含故障复核/模块/状态/查询控件）。
  - 真实流量 24h 快照显示分析收据缺口提示与未判定积压（属于既有积压/观察，未执行生产数据修复）。
- **XCRM 线上只读回归（20:3x）**：登录态访问 `#/crm/list`、`#/crm/companies`、`#/crm/contacts`、`#/crm/suppliers`、`#/crm/service-providers`、`#/crm/dedupe`、`#/crm/import-export`，均渲染对应主数据/档案/去重/导入导出页面与控件。
- **企业微信消息总线**：
  - 生产 `wecom_accounts` 租户 18 应用 4 已启用回调/AI；`webhook_path=/api/webhook/wecom/4?identify_code=...` 已带识别码；关联渠道账号 4。
  - 2026-12-15 19:41 用户扫码恢复企业微信后台登录后，ego-browser 已把应用 4 的接收消息服务器 URL 更新为 `https://workapi.xapptool.cn/api/webhook/wecom/4?identify_code=cid_8pWPgW-irHuVZ5SZU4oUS7N3` 并点击保存，页面显示“保存成功”；服务端日志确认企业微信 GET 握手 `/api/webhook/wecom/4` HTTP 200。
  - 通过已登录线上页面调用 `POST /api/wecom/accounts/4/refresh` 返回 200，`login_state=online`，令牌有效期更新到 `2026-12-15T21:32:50+08:00`，响应已脱敏。
  - 23:25-23:27 通过企业微信真实签名加密回调解密入口提交 MsgId `9000000000000005`/`9000000000000006`，回调 HTTP 200，入站 hub 83411/83452；AI 回复 hub 83454 生成，出站 `82999` 经 `SendAppMessage` 实际下发并转 `sent`（平台消息号 128 字符）；线索 judgement 12344、画像 run 30386 完成。83454 因 `quiet_hours_hold=true` 按免打扰策略等待 2026-12-16 07:00 窗口，属策略性延后。

## 3. 真实流量与效果监测（生产只读）

- 监测时点：2026-12-15 20:38 +08。最终发布后（20:27:52 起）入站 282 条，全部为 personal_wx/qq 且带顶层 `sagex=true`，按策略跳过（日志 `policy_source=marker:sagex`），不再出现 `marker:ctx.sagex` 误拒；全局 pending 收据=0。
- 入站资格收据历史快照（19:27）：lead eligible/fresh 494、excluded/fresh 10、excluded/history 3；profile eligible/fresh 502、excluded/fresh 2、excluded/history 3；reply eligible/fresh 504、excluded/history 3；修复后 20:24 到的 3 条 xiaohongshu 入站已按 v3.151 统一标记 skipped，等待新的非顶层标记入站验证 consumed。
- 线索周期：`running` 24、`isolated` 7；`agent_work_failures` 记录 tool_unavailable 21 active/5 isolated/1 resolved，identity_conflict 1 isolated，timeout 1 isolated，rate_limited 1 active（失败隔离已实际生效）。
- 画像批次（T7）：最近 30 分钟 processing 8、completed 286；成员 committed 296；任务状态 completed 10546、processing 14、review 3、retry 1。
- 模型调度结果（T5）：生产 `model_dispatch_outcomes` 已有 2 条真实记录（id=1 20:31:37、id=2 20:34:03，module=lead/stage=lead_verdict，actual_model=deepseek-v4.1-flash-1017，requested_success/effective=true，duration 2.35s/3.4s），确认调度记录已接入真实线索判定链路。
- 错误日志：重启后无 `relation "profile_batches" does not exist`、无 panic/fatal；保留既有 RAG 评测租户上下文与历史异常日志。


## 4. SV-03/SV-04 补验（2026-12-15 23:25-23:40）

- 五渠道消息旅程：personal_wx（账号 10）、QQ（11）、小红书（13）、抖音（12）、企业微信（4）均走真实渠道入口（网关报数或签名回调）形成入站；四渠道 AI 回复出站已 enqueue（桥接端未在线保持 pending），企业微信 `82999` 已实际下发个人并转 `sent`。
- 线索智能体：personal_wx/QQ/企业微信形成收据→cycle→judgement；小红书/抖音修复后 hub 83589/83591、83592/83593 四条收据全部 `consumed`，cycle `50fa2d47e6304c03a2ed7133d498a09f`、`34ad544b2cb04a9cbbaecd2f4d29c351` 均 `completed`，产出 judgement 13283/13282（matched=t，intent_score=80），修复前 82971/82974 也由旧 cycle 消费。
- 客户画像：personal_wx run 30716、QQ run 30711 `completed`；小红书/抖音/企业微信新 run 受 provider 429/401 进入 retry，画像调度已改为 pending 新任务优先、私聊优先，待槽位释放和供应商恢复继续。
- 回复批次：`v3.152.0` 后无永久 running 批次；真实小红书 hub 81559 链路 outbound enqueue 后 batch completed、receipt consumed、`ai_result=ok`。
- 企业微信出站：`v3.153.0` 加宽 `platform_msg_id` 至 255 后，82999 已 `sent`；83454 为免打扰窗策略延后。

## 5. SV-04 后续补验（2026-12-15 23:55-2026-12-16 00:05）

- 前端与解决并发提交：`120c7862b`/`d61ab5f42` 经 API 23:45:48 与链 D 发布，线上 `version.json` buildId `d61ab5f42-1797349502431`。
- LLM 路由：`005921832` + `v3.154.0` 已为全部场景追加 `minekuai-deepseek-v4-1-flash` 兜底，日志确认 fallback 成功。
- 画像智能体：新会话接入后 xiaohongshu run 30965、douyin run 30966、wecom run 30983（成员 `XiaoHuangPeiSv05`，hub 83898/83910）均 `completed`；任务 30298/30299/30359 completed。
- 企业微信新会话 83898 线索收据已登记（scope `87282818…`，pending，等待同会话第 2 条收据/队列处理）；既有 `wecom-4-XiaoHuangPei` 会话线索收据全部 consumed、cycle completed、judgement 12344/13111 已成立，故 WeCom 线索闭环证据保持有效。
- 五渠道出站：xiaohongshu/douyin/personal_wx/qq 的 AI 回复为 `is_ai_reply=true` pending（桥接端未在线，属既有桥接下发边界）；WeCom 82999 `sent` 已下发个人，83454 `quiet_hours_hold=true` 延迟至 `2026-12-16 07:00:00+08`。
