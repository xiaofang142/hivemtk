# 五会话线上验收与真实流量监测（2026-12-15）

被测版本：`a00d6202c`（API 链 A 发布于 2026-12-15 19:10，前端线上版本 `f72c1c038-1797310985572`）。
环境：生产 `https://workapi.xapptool.cn`、`https://work.xapptool.cn`、`https://manage.xapptool.cn`、生产 PostgreSQL `user_db`。

## 1. 部署与迁移

- API/健康：`GET /api/health` HTTP 200 `code=0 status=ok`；容器 `mtk-user-server` running，启动 `2026-12-15T11:10:50.611012346Z`，线上二进制 sha256 `d1d45dd5aec4ecb6b5f7dd5f559106b573140226558be9e660597f227eba1022`。
- 迁移记录：`v3.144.0`、`v3.146.0`、`v3.147.0`、`v3.148.0` 均 `completed`；新增 `agent_work_failures`、`agent_quality_reviews`、`agent_scheduler_slots`、`profile_subject_progress`、`profile_batches`、`profile_batch_members`、`agent_quality_samples`、`agent_review_verdicts` 表存在；启动日志 `[migration] 同步迁移完成`。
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
  - 真实流量 24h 快照显示分析收据缺口提示与未判定积压（属于既有积压/观察，未执行生产数据修复）。
- **企业微信消息总线**：
  - 生产 `wecom_accounts` 租户 18 应用 4 已启用回调/AI；`webhook_path=/api/webhook/wecom/4?identify_code=...` 已带识别码；关联渠道账号 4。
  - 2026-12-15 19:41 用户扫码恢复企业微信后台登录后，ego-browser 已把应用 4 的接收消息服务器 URL 更新为 `https://workapi.xapptool.cn/api/webhook/wecom/4?identify_code=cid_8pWPgW-irHuVZ5SZU4oUS7N3` 并点击保存，页面显示“保存成功”；服务端日志确认企业微信 GET 握手 `/api/webhook/wecom/4` HTTP 200。
  - 通过已登录线上页面调用 `POST /api/wecom/accounts/4/refresh` 返回 200，`login_state=online`，令牌有效期更新到 `2026-12-15T21:32:50+08:00`，响应已脱敏。
  - 当前 `platform=wecom` 的 `webhook_events`、`message_hub` 仍为 0，等待真实成员向应用发送消息后继续验收入箱/AI 回复/线索分析/回执。

## 3. 真实流量与效果监测（生产只读）

- 监测时点：2026-12-15 19:27 +08。近 40 分钟 `message_hub` 508 条；最近入库 `19:27:28`。
- 入站资格收据（未切换范围 observe）：lead eligible/fresh 494、excluded/fresh 10、excluded/history 3；profile eligible/fresh 502、excluded/fresh 2、excluded/history 3；reply eligible/fresh 504、excluded/history 3。
- 线索周期：`running` 24、`isolated` 7；`agent_work_failures` 记录 tool_unavailable 21 active/5 isolated/1 resolved，identity_conflict 1 isolated，timeout 1 isolated，rate_limited 1 active（失败隔离已实际生效）。
- 画像批次（T7）：最近 30 分钟 processing 8、completed 286；成员 committed 296；任务状态 completed 10546、processing 14、review 3、retry 1。
- 模型调度结果（T5）：生产 `model_dispatch_outcomes` 当前无记录（当前画像证据路径处于 observe/未切换 enforce，调度记录按代码仅在表就绪且业务路径触达时写入）。
- 错误日志：重启后无 `relation "profile_batches" does not exist`、无 panic/fatal；保留既有 RAG 评测租户上下文与历史异常日志。
