# 05_FINAL_REPORT — 收敛审计（独立复核）

- 复核时间：2026-11-28 11:50–12:05 CST
- 复核基线：`46aa8411b` + 本轮 9 文件补丁（见 `04_FIX_LOG.md`）
- 复核方式：重读补丁后代码（非复用修复期结论）+ 重跑门禁 + 线上匿名只读 + 最终运行态采样
- 判定口径：AC 状态五选一（FIXED / PASS / DEFERRED / UNREACHABLE / UNRESOLVED）

## 1. AC 状态总表（按 STAGE 2 顺序，不重排不删行）

| AC-ID | 旅程 | 类型 | 最终状态 | 复核证据 |
|---|---|---|---|---|
| AC-01 | J1 | UI | **PASS** | 空提交行内提示 `["请输入用户名","请输入密码"]`，无失败 toast |
| AC-02 | J1 | UI | **PASS** | admin 登录离开 `/login` → `#/messageHub/list` |
| AC-03 | J1 | UI | **PASS** | 顶栏 9 个顶级菜单；首屏有数据；POLISH-02（默认落地页）保留 |
| AC-04 | J1 | MACHINE | **PASS** | 最终快照 `/api/menus`：`all=true`，246 节点 |
| AC-05 | J1 | UI | **PASS** | cs01 顶栏 8 项；系统侧栏无用户/角色入口 |
| AC-06 | J1 | MACHINE+UI | **PASS** | cs01 `/api/system/users`=403；UI 403 页 |
| AC-07 | J2 | UI | **PASS** | 收件箱 `convRows=18` |
| AC-08 | J2 | MACHINE | **PASS** | `data.list` 数组 18 条，`total=18` |
| AC-09 | J2 | UI | **FIXED** | 点首条会话 `msgRows=49`、无空态；修复前 0/「该会话暂无消息」 |
| AC-10 | J2 | MACHINE | **FIXED** | conv 29 `/messages`：`list=20 total=49`；修复前 `list=[] total=0` |
| AC-11 | J2 | UI | **PASS** | 昵称筛选（Enter）18→0 + 空态 |
| AC-12 | J3 | UI | **PASS** | 客户360 `rows=20` |
| AC-13 | J3 | MACHINE | **PASS** | `data.list` 为 UUID→DTO 对象，total>0；前端已适配 |
| AC-14 | J3 | UI | **PASS** | 基本信息区非空 |
| AC-15 | J3 | UI | **PASS** | 不存在关键词 → 0 行 +「暂无客户」 |
| AC-16 | J4 | UI | **PASS** | FAQ 标签 1 行，类型标签 `FAQ` |
| AC-17 | J4 | MACHINE | **PASS** | `type=faq` 返回 total=1，types={faq} |
| AC-18 | J4 | MACHINE | **PASS** | `?kb_id=1` → 400 + 可操作提示 |
| AC-19 | J4 | UI | **PASS** | 正向「AI 销冠」1 行；不存在词空态 |
| AC-20 | J5 | UI | **PASS** | 系统用户表 10 行 |
| AC-21 | J5 | MACHINE | **FIXED** | 菜单仍无 browserAutomation（246/258）；接口 `code=4301`（修复前 200） |
| AC-22 | J5 | MACHINE | **FIXED** | `/api/channelbus/selector-health`=200；`/api/bridge/selector-health`=404 |
| AC-23 | 线上 | ONLINE | **PASS** | `work.xapptool.cn/api/health` 200 `code=0` |
| AC-24 | 线上 | ONLINE | **PASS** | `version.json` 可读；线上 `a0725250e` vs 本地 `46aa8411b`（DRIFT-01） |
| AC-25 | J5 | UI | **FIXED** | admin 深链自动跳 `/module-market?highlight=browser-automation`；cs01/staff 仍 403 |

**合计：PASS 20 / FIXED 5 / FAIL 0 / UNRESOLVED 0 / DEFERRED 0 / UNREACHABLE 0 / FLAKY 0。**

## 2. 修复统计

| 类别 | 数量 | 明细 |
|---|---:|---|
| AC FIXED | 5 | AC-09、AC-10、AC-21、AC-22、AC-25 |
| AC PASS（未改动） | 20 | 其余全部 |
| 基线 RED 修复 | 4 | F-04 公开客服 panic、F-05 装配残留、F-06 匿名面守认识别、F-07 RBAC 测试隔离 |
| GAP（未覆盖域） | 5 组 | reach 55 节点 / geoTools 36 / analytics 10 / leadDiscovery 12 / AI 生成链路 |
| DRIFT | 6 | 关闭 3（02/03/04）、接受 1（05）、开放信息性 2（01/06） |
| POLISH | 6 | 全部 OPEN（未修，见 §5） |
| 测试文件改动 | 3 | `module_gate_test.go`（新增用例）、`route_policy_gate_test.go`（守认识别）、`menu_grant_e2e_test.go`/`seat_isolation_e2e_test.go`（模块隔离） |

## 3. 对抗性复核（fresh audit）

### 3.1 补丁是否引入隐性回归

| 检查 | 结论 | 证据 |
|---|---|---|
| `GuardModulePath` 删除 off 短路后，是否误拦已开通模块 | **无** | 本地 23/24 模块有 active 行；客户360/知识库/FAQ/系统用户/收件箱全部 200；只有 browser-automation（未开通）4301 |
| off 模式新装空镜像是否全站 4301 | **不会**（按代码路径） | `service/module_catalog.go:403/424` 无行时 `bootstrapOffline` 落 base + 0 元赠送；llm-cloud PriceCents=0 在赠送集，唯一被排除的是 browser-automation（PriceCents=100） |
| `auth.GET("/channelbus/selector-health")` 是否与 busWS 的 POST 同路径冲突 | **无** | gin 按 method 分树；最终 GET=200、POST 仍由桥接组处理 |
| 旧 `/api/bridge/selector-health` 是否有前端调用方 | **无** | 全仓 `grep` 0 命中（仅文档/测试/历史 specs） |
| seed 会话 ID 改为 `ctx.SessionIDs` 是否导致会话重复/串号 | **无** | 15 条会话取前 15 个唯一 session ID；`hydrate` 按 session_id 回填；UI 首条消息 49 条与 total 49 一致 |
| `hydrateInboxFromSessions` 在 `--module=reach` 单独运行时 | **降级安全** | 无 SessionIDs 时沿用 seed-conv-N，hydrate 查不到 → total=0、preview=「暂无消息」、LastMessageID=0，不再伪造摘要 |
| 公开客服 nil map 修复是否改变正常事件 | **无** | 仅当 Extra==nil 时初始化；非 nil 事件路径不变 |
| `app.NewUnifiedMessageReader` 移动是否改变装配 | **无** | 同一组仓储构造，仅位置迁移；app 包测试 PASS |
| 测试改动是否把断言放宽 | **否** | F-06 只是把实际守卫符号加入识别表；F-07 只铺模块行，未改任何 menu key 断言；router 全包仍绿 |

### 3.2 是否有 AC 被“默认通过”

- 逐条回读 AC-01~25 的判定证据：无一条仅凭“代码看起来正确”判过；UI 类均有 Playwright 步骤/截图，MACHINE 类均有 curl 或测试原始输出，ONLINE 类有 curl 响应。
- AC-24 的“通过”仅指**可读取并记录差异**；线上版本落后本身仍记 DRIFT-01，不冒充一致。

### 3.3 DRIFT 对齐状态

| DRIFT | 状态 | 说明 |
|---|---|---|
| DRIFT-01 线上版本落后 | **OPEN（信息性/发布项）** | 线上 `a0725250e`，本地 `46aa8411b`；需部署，不是本地代码缺陷 |
| DRIFT-02 菜单 258/246 | **CLOSED** | 差额 12 = 未开通 browser-automation；菜单与接口现已同口径 |
| DRIFT-03 off 模式模块闸口径 | **CLOSED** | `GuardModulePath` 不再按租户形态短路；AC-21 4301 |
| DRIFT-04 channelbus 路径漂移 | **CLOSED** | canonical 200 / legacy 404；两个基线测试绿 |
| DRIFT-05 客户列表对象映射 | **ACCEPTED（契约特例）** | 前端显式适配；不视为缺陷 |
| DRIFT-06 默认落地页 | **OPEN（产品决策）** | 仍落消息中台；无文档规定，记 POLISH-02 |

### 3.4 结论

- 无未闭合 AC FAIL。
- 补丁未发现隐性回归；4 项基线 RED 的修复均有独立测试/运行验证。
- DRIFT 02/03/04 已对齐；01/06 为部署/产品决策，非本轮代码可闭合。

## 4. 线上一致性复核（只读）

| 项 | 结果 | 结论 |
|---|---|---|
| `https://work.xapptool.cn/api/health` | 200 `{"code":0,"message":"ok","data":{"status":"ok"}}` | 线上 API 存活，封套与本地一致 |
| `https://work.xapptool.cn/version.json` | `a0725250e-1795785173858` / `2026-11-27T13:13:00Z` | 线上落后本地；DRIFT-01 未闭合 |
| `https://xapptool.cn/` | 200 | 官网可达 |
| 线上登录后 AC-04/21/22/25 | **UNREACHABLE** | 无线上凭证，按 R10 不尝试；复验仅限匿名面 |

**未做**：用本地数据冒充线上认证后结果；用线上旧版本证明本地新行为。

## 5. POLISH 清单处理状态

| ID | 状态 | 说明 |
|---|---|---|
| POLISH-01 新手导览全屏遮罩拦截点击，无“跳过”文案 | **OPEN** | 影响新用户首点；建议加显式跳过 |
| POLISH-02 admin 默认落地消息中台而非工作台 | **OPEN** | 产品决策未定（DRIFT-06） |
| POLISH-03 cs01「系统管理」仅含资产市场，标签语义不符 | **OPEN** | 信息架构建议 |
| POLISH-04 登录页品牌文案三处不一致 | **OPEN** | 文案统一 |
| POLISH-05 403 URL 落在 `#/?status=403` | **OPEN** | 建议独立 403 路由 |
| POLISH-06 cs01 登录期 3 条 403 控制台错误 | **OPEN** | 建议确认是否可静默 |

## 6. 未闭合项与建议下一步

| # | 未闭合项 | 归因 | 建议 |
|---|---|---|---|
| 1 | 全量 `internal/service` 有 1 项稳定失败 + 1 项顺序 flake | **既有测试漂移/环境**，非本轮引入 | `TestSendOutbound_CardlessChannelFallbackLogsOnce` 的断言与 `sendOutbound` 合成 hubMsg 行为不一致，需产品确认“日志是否允许带合成会话号”后二选一改；`TestReplayLease...` 单跑 PASS，需隔离全局状态 |
| 2 | `internal/middleware` 3 项 Windows `TempDir RemoveAll` 清理失败 | **Windows 文件句柄时序**，子用例全 PASS | 测试清理前显式 Close 日志文件，或对 `t.TempDir` 清理做重试 |
| 3 | seed users/ai_agents 两项幂等失败 | 既有 seed 清理条件 | 修 `seed_users`/`ai_agents` 的 Clean 条件，保证重复 seed 无 duplicate key |
| 4 | 线上版本落后 2 个提交 | 部署 | 发布 `46aa8411b` 后再做线上认证后复核 |
| 5 | GAP-01~05 未覆盖域 | 预算/凭证/推理不可达 | 下一轮按域拆成独立契约；渠道类需真实凭证 |
| 6 | POLISH-01~06 | 低严重度 | 由产品/设计排期；POLISH-01 优先 |

## 7. 收敛判定

| 判据 | 结果 |
|---|---|
| 无未闭合 FAIL | ✅（25/25 AC：PASS 20 + FIXED 5） |
| TEST_CMD 全绿 | ❌ 前端 1370/1370 绿、router 绿、seed/app 绿、受影响 service 子集绿；但**全量 service 2 项失败**、**middleware 3 项 Windows flake** |
| 对抗复核无新增问题 | ✅ |
| DRIFT 已对齐 | ⚠️ 02/03/04 关闭、05 接受；01（线上版本）/06（默认落地）开放 |

### 最终判定：**NOT CONVERGED — DONE 不宣布**

理由：产品验收面已收敛（25/25 AC 无 FAIL），但“TEST_CMD 全绿”未满足，且 DRIFT-01/06 仍开放。未闭合项均为既有测试债务/部署/产品决策，不由本轮补丁引入；按 R4 归入 DEFERRED（承接人：项目维护者/发布负责人）与 UNREACHABLE（线上认证后），不伪造 DONE。

## 8. 本轮改动清单（供复核/提交）

```
M user-server/cmd/seed/seed_reach.go                 # F-01 收件箱种子消息
M user-server/internal/app/bridge_wiring.go          # F-05 装配收口
M user-server/internal/middleware/module_gate.go     # F-02 off 模式模块闸
M user-server/internal/middleware/module_gate_test.go# F-02 新增 RED→GREEN 用例
M user-server/internal/router/menu_grant_e2e_test.go # F-07 测试隔离
M user-server/internal/router/route_policy_gate_test.go # F-06 守认识别
M user-server/internal/router/router.go              # F-03 路径归一 + F-05 装配
M user-server/internal/router/seat_isolation_e2e_test.go # F-07 建表
M user-server/internal/service/inbox_ingress_route.go# F-04 nil map
?? user-server/cmd/seed/seed_inbox_messages_test.go   # F-01 新用例
?? docs/audit-2026-11-28/                             # 本审计产物
```

未执行 `git commit/push`（用户未要求；且全量门禁未全绿，按仓库规则不提交）。
