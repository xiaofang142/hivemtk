# 02_ACCEPTANCE_CONTRACT — 验收契约（设计，不执行）

- 依据：`00_BASELINE.md`、`01_PROJECT_MAP.md`
- 预算：`MAX_WALK_STEPS = 80`；单步导航等待 ≤ 20s、元素等待 ≤ 10s；连续 2 步无进展强制换入口/换 AC
- 数据来源标记：本地（L）/ 线上（O）/ 两者（L+O）

## A. PERSONA 矩阵

| ID | 画像 | 权限 | 目标 | 耐心阈值 | 关注点 |
|---|---|---|---|---|---|
| P1 | 新上任运营主管（首次使用） | admin | 登录 → 看到工作台 → 打开收件箱 → 找到客户 | **3 次点击内**必须到达主工作区；>10s 空白即放弃 | 首屏是否有数据、菜单是否一眼可用、文案是否说人话 |
| P2 | 高频客服坐席（每天 8h） | customer_service（cs01） | 收件箱筛选、开会话、看客户 360 | 单次操作 >3s 即烦躁；连续 2 次失败换工具 | 列表/消息刷新速度、筛选是否生效、空态是否清楚 |
| P3 | 只读/受限员工 | staff（staff01） | 只看自己该看的，不误入管理页 | 误入 403/白屏一次即失去信任 | 菜单与接口权限边界、越权提示是否明确 |
| P4 | 系统管理员/老板 | admin | 管用户、角色、模块与订阅 | 配置项找不到 >2 层菜单即放弃 | 用户列表、角色授权、模块市场、未开通模块的购买引导 |

## B. 旅程场景

### J1 登录与首屏落地（P1 + P2/P3 边界）
- happy：打开 `/#/login` → 空提交看到行内校验 → 输入 admin 正确凭据 → 离开登录页 → 顶栏/侧栏渲染。
- 边界：P2/P3 用 cs01/staff01 登录 → 只看到授权菜单；直接访问 `/system/users` 被拒。
- 可观察：URL hash、`.login-box`、`.app-header`、菜单项文本、403 页面、`/api/menus` 响应。

### J2 统一收件箱（P2）
- happy：进入 `/inbox/list` → 列表有会话 → 点第一条 → 消息区渲染 → 标记已读/切换筛选。
- 异常：筛选出无结果的渠道 → 必须出现空态，不得保留旧列表或报错。
- 可观察：列表行数、选中态、消息气泡、空态文案、网络 200/业务 code。

### J3 客户 360（P1 + P2）
- happy：`/customer360/list` → 行渲染 → 点行 → 基本信息 tab 非空。
- 边界：搜索不存在的关键词 → 列表清空 + 空态；不得残留旧数据。
- 可观察：表格行、姓名/来源列、tab 内容、`/api/customer-360/*` 响应。

### J4 知识库与 FAQ（P1）
- happy：`/knowledgeBase` → 列表渲染 → 类型筛选切换后条目类型一致 → `/faq/list` 搜索关键词。
- 异常（MACHINE）：FAQ 传 `kb_id` 必须 400 并给出可操作提示（契约拒绝，不静默忽略）。
- 可观察：列表行、类型标签、筛选请求参数与响应、搜索空态/结果。

### J5 管理员权限与模块边界（P4 + P3）
- happy：admin `/system/users` 渲染 10 个种子用户；角色/菜单入口可达。
- 边界 1：cs01/staff01 访问 `/system/users` → 403。
- 边界 2（DRIFT-03）：未开通的 `browser-automation`，**菜单可见性与接口可达性必须同口径**；当前菜单无、接口 200，预期判 FAIL（修哪一侧见 STAGE 4 根因）。
- 边界 3（DRIFT-04）：桥接选择器健康读侧 canonical 路径 `/api/channelbus/selector-health` 存在且旧 `/api/bridge/selector-health` 已删除。
- 可观察：页面 403、接口状态码/业务码、路由表、基线测试。

## C. 验收点表

| AC-ID | 旅程 | 类型 | 预期结果（用户可见） | 判定方法 | 数据来源 |
|---|---|---|---|---|---|
| AC-01 | J1 | UI | 空表单点登录只出现"请输入用户名/密码"行内提示，不弹"登录失败" | Playwright 空提交 → 读取 `.el-form-item__error` 与 toast | L |
| AC-02 | J1 | UI | admin 正确凭据登录成功，URL 离开 `/login` | Playwright 填值点击，等待 hash 变化 | L |
| AC-03 | J1 | UI | 首屏顶栏出现 9 个顶级菜单，页面无白屏/403 | 读取 `.top-menu .el-menu-item` 数量与文本 | L |
| AC-04 | J1 | MACHINE | admin `/api/menus` 200、`all=true`、节点数 246 | curl + Cookie；统计 tree 节点 | L |
| AC-05 | J1 | UI | cs01 登录后可见 8 个顶级菜单，且无"系统管理→用户管理"入口 | 登录 cs01 → 菜单文本断言 | L |
| AC-06 | J1 | MACHINE | cs01 访问 `/api/system/users` 返回 403 | curl Cookie | L |
| AC-07 | J2 | UI | `/inbox/list` 渲染会话列表（≥1 行）或明确空态 | 读取列表 DOM 行数/空态文本 | L |
| AC-08 | J2 | MACHINE | `GET /api/inbox/conversations` 200，`data.list` 为数组且 total 为数字 | curl 解析 JSON | L |
| AC-09 | J2 | UI | 点击第一条会话后，消息区出现消息或明确"暂无消息" | 点击首行 → 读取消息容器 | L |
| AC-10 | J2 | MACHINE | `GET /api/inbox/conversations/:id/messages` 200，返回 list/total | 取 AC-08 首条 id → curl | L |
| AC-11 | J2 | UI | 切换"未读/全部"筛选后列表刷新；无结果时显示空态且不报错 | 选择筛选 → 观察行数与空态 | L |
| AC-12 | J3 | UI | `/customer360/list` 表格渲染客户行（姓名/来源列非空） | 读取表格行与前两列文本 | L |
| AC-13 | J3 | MACHINE | `/api/customer-360/list` 200，`data.list` 为 UUID→DTO 对象，total>0 | curl + 类型判定（DRIFT-05） | L |
| AC-14 | J3 | UI | 点击客户行后"基本信息"tab 显示非空字段 | 点击行 → 读取 tab 面板文本 | L |
| AC-15 | J3 | UI | 搜索不存在关键词后列表清空并显示空态，不残留旧行 | 输入随机词 → 等待 → 行数=0 | L |
| AC-16 | J4 | UI | `/knowledgeBase` 列表渲染；切换类型标签后条目类型与标签一致 | 读取类型列 → 点第二个 tab → 再读 | L |
| AC-17 | J4 | MACHINE | `/api/knowledge-bases?type=faq&page=1&page_size=20` 返回的每条 `type=faq` | curl 解析 | L |
| AC-18 | J4 | MACHINE | `/api/faqs?kb_id=1` 返回 400 且 message 指出"FAQ 列表无 kb_id 归属" | curl | L |
| AC-19 | J4 | UI | `/faq/list` 搜索关键词后列表更新；无结果显示空态 | 输入关键词 → 观察 | L |
| AC-20 | J5 | UI | admin `/system/users` 渲染 10 个种子用户，分页/表格可见 | 读取表格行数 | L |
| AC-21 | J5 | MACHINE | 未开通模块的菜单与接口同口径：菜单无 `browserAutomation` 分支时，`GET /api/browser-automation/tasks` 必须非 200（4301/403）；若接口 200，则菜单必须可见（二者只能一致） | 对比 `/api/menus` key 集与接口状态 | L |
| AC-22 | J5 | MACHINE | `GET /api/channelbus/selector-health`（登录态）存在；`GET /api/bridge/selector-health` 不存在 | curl 两个路径；对照 `go test -run TestSetup_SelectedBridgeRoutes...` | L |
| AC-23 | J5/线上 | ONLINE | `https://work.xapptool.cn/api/health` 200 且 `code=0` | curl，只读 | O |
| AC-24 | J5/线上 | ONLINE | `https://work.xapptool.cn/version.json` 可读，记录 buildId 并与本地比对 | curl，只读 | L+O |
| AC-25 | J5 | UI | 未开通模块深链 `/#/browser-automation/tasks` 被路由守卫拦到 403/引导页，不白屏 | 直接 goto 深链 → 读取 URL/页面 | L |

## D. 覆盖对账

| STAGE 1 关键路径 | 覆盖 AC | 状态 |
|---|---|---|
| DF-1 登录 + 菜单 | AC-01~06 | 覆盖 |
| DF-2 收件箱 | AC-07~11 | 覆盖 |
| DF-3 客户 360 | AC-12~15 | 覆盖 |
| DF-4 知识库/FAQ | AC-16~19 | 覆盖 |
| DF-5 系统用户/RBAC | AC-20、AC-06、AC-21 | 覆盖 |
| DRIFT-01 版本差 | AC-24 | 覆盖 |
| DRIFT-02 菜单 258/246 | AC-21、AC-25 | 覆盖 |
| DRIFT-03 模块闸口径 | AC-21 | 覆盖 |
| DRIFT-04 channelbus 漂移 | AC-22 | 覆盖 |
| DRIFT-05 客户列表对象 | AC-13 | 覆盖 |
| DRIFT-06 默认落地页 | AC-03（首屏） | 覆盖（不单独判产品对错，记 POLISH） |

**GAP 清单（本轮契约不覆盖，STAGE 5 必须显式承接）**

| GAP | 未覆盖范围 | 原因 |
|---|---|---|
| GAP-01 | reach 触达运营 55 节点（邮件/短信/五平台/IM/工作流） | 无渠道凭证；外发闸默认 block；80 步预算优先核心闭环 |
| GAP-02 | geoTools 36 节点 | 依赖 AI/爬虫外网，当前 degraded |
| GAP-03 | analytics 10 节点 | 只读看板多，优先级低于交易主链路 |
| GAP-04 | leadDiscovery 12 节点 | 依赖线索挖掘 Agent/LLM |
| GAP-05 | AI 智能体生成链路（28 节点中的生成/建议） | 本地 LLM/Embedding 不可达，只能验证列表/配置，不能验证生成质量 |

**统计**：AC 共 25 条（UI 14 / MACHINE 8 / ONLINE 2 / 混合 1）；DRIFT 6 条全部有对应 AC；GAP 5 组。

## E. 预算与换路规则

- 总步数 ≤ 80；UI 动作仅 click/type/scroll/select/wait/back/abort。
- 每步记录前态/后态/是否推进；同一状态连续 2 步无进展 → 换入口（菜单→深链）或换 AC。
- 单页首次加载等待 ≤ 20s；元素 ≤ 10s；超时记 FAIL 并截图，不无限重试。
- 任何写操作（保存/删除/发送）不在本轮契约内；只读巡检与已验证的幂等读操作除外。
