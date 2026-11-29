# 14_STEP3_STAFF_UI_JOURNEY — 工作人员权限/授权 UI 全旅程实测

- 时间：2026-11-29
- 方式：ego-browser 真实浏览器会话（TaskSpace `staff-permission-audit-20261129`，page p1）
- 账号：`admin`（超管）、`cs01`（李美琪，customer_service，user_id=2）
- 后端：`bin/user-server-deep.exe`（2026-11-29 13:52 构建，含本轮 read/write、分配归一、消息去重、账号级智能体修复）
- 前端：Vite `http://127.0.0.1:8211`

## 1. 管理员授权旅程（UI）

| 步骤 | 操作 | 观测 | 判定 |
|---|---|---|---|
| A1 | admin 登录 → 系统管理 → 团队与权限 → 业务账号授权 | 列表显示 `李美琪 [seed-demo]（#2） / TikTok / 账号1 / 只读` | PASS |
| A2 | 点击行内「删除」→ 确认弹窗「确认删除授权 #2 (tiktok/1)？」→ 删除 | 列表变「暂无授权记录」；`GET /api/business-account-auths` → `{"list":[],"total":0}` | PASS |
| A3 | 退出 admin → cs01 登录 | 顶栏 7 个业务菜单；工作台仅「统一收件箱 / 待办中心 / Bad Case 队列」；无「用户管理/角色」入口 | PASS |
| A4 | cs01 零授权访问客户 360 | 页面空态「暂无客户」；`GET /api/customer-360/list` total=0 | PASS |
| A5 | cs01 零授权访问线索列表 | 页面空态「暂无线索数据」，统计 0；`GET /api/clues/list` total=0 | PASS |
| A6 | cs01 零授权访问客户详情/导出 | `GET /api/customer/360/<account1客户>` 403；`GET /api/gdpr/export/<account1客户>` 403 | PASS |
| A7 | cs01 零授权访问收件箱 | 仅 1 条 `assigned_to=cs01` 的 Kelly Ma 会话 | PASS |
| A8 | cs01 深链 `/system/users` | 跳 `#/?status=403&from=/system/users`，页面 403「仅管理员可使用该功能」 | PASS |
| A9 | admin 重新登录 → 「新增授权」→ 用户=李美琪(#2)、渠道=TikTok、账号=1、权限=只读 → 保存 | 列表新增 `#3 / 李美琪 / TikTok / 账号1 / 只读`；API `total=1` | PASS |
| A10 | cs01 重新登录 → 客户 360 | 列表显示 26 条账号 1 客户（分页 1/2，共 26 条） | PASS |
| A11 | cs01 → 线索列表 | 统计「线索总数 13」，底部「共 13 条」，表格 10 行/页 | PASS |
| A12 | cs01 → 客户详情/GDPR（授权账号 1） | 详情 200；GDPR 200；账号 999 仍 403 | PASS |
| A13 | cs01 → 收件箱（管理员把新会话分配给数字 user_id=2） | 分配 API 返回 `to_user_id:"cs01"`；cs01 收件箱 total=2（Kelly Ma + E2E测试客户） | PASS |
| A14 | cs01 打开新会话线程 | `GET /api/inbox/conversations/136/messages` total=2（客户 1 + AI 1），无重复 | PASS |

## 2. 关键证据

### 2.1 零授权 → 授权后的数据收敛

| 接口 | cs01 零授权 | cs01 授权 `tiktok/1 read` |
|---|---|---|
| `GET /api/customer-360/list` | total=0 | total=26（后续新消息后 28） |
| `GET /api/clues/list` | total=0 | total=13（后续新线索后 15） |
| `GET /api/customer/360/<account1>` | 403 | 200 |
| `GET /api/customer/360/<account999>` | 403 | 403 |
| `GET /api/gdpr/export/<account1>` | 403 | 200 |
| `GET /api/gdpr/export/<account999>` | 403 | 403 |
| `GET /api/inbox/conversations` | total=1（assigned） | total=1（不随账号授权变化） |
| `GET /api/system/users` | 403 | 403 |

### 2.2 授权后新增旅程（消息/线索）

- cs01 客户 360：26 → **28**（新增 E2E 两客户，均 `source_account_id=1`）
- cs01 线索列表：13 → **15**（新增两条账号 1 线索）
- cs01 收件箱：1 → **2**（数字 `user_id=2` 分配给 cs01，归一成功）

## 3. 本轮 UI 旅程暴露/确认的问题

| 编号 | 现象 | 根因/位置 | 处理 |
|---|---|---|---|
| S3-1 | cs01 零授权仍能看到客户 360 列表/线索列表 | 旧列表未走账号授权 | 本轮前已修：`Customer360Service.GetCustomerListScoped`、`ClueService.ListWithQueryScoped`（`user-server/internal/service/customer_360.go`、`user-server/internal/service/clue.go`） |
| S3-2 | 分配 API 传数字 `2` 后 cs01 看不到 | `assigned_to` 存 username | 已修：`InboxService.normalizeAssignToUser`（`user-server/internal/service/inbox.go`），数字/用户名都归一为真实 username，并校验状态/启用/角色/租户 |
| S3-3 | 客户 360 未分配客户详情 404 | `LookupRowOwner` 把 NULL 归属当不存在 | 已修：三态返回（`user-server/internal/repository/data_scope_owner.go`） |
| S3-4 | 业务账号授权 `scope=read` 未参与写闸门 | `AllowsWrite` 只认 Phase2 owner | 已修：`WriteAccountIDs` + viewer/read 拒绝（`user-server/internal/service/customer_permission.go`、`crm_customer.go`） |
| S3-5 | 账号名称显示乱码（U+FFFD 替换字符）`TikTok 账号` | **本地夹具**写入时已为 U+FFFD（`channel_accounts.name` 十六进制 `efbfbd...`），非展示层二次编码 | 标记为夹具数据问题；不影响权限判定。生产应从 UTF-8 客户端创建 |
| S3-6 | cs01 无「渠道账号」菜单，直接访问 `/api/channel-accounts*` 403 | 菜单能力门先于数据过滤 | 符合 RBAC；渠道账号列表的账号过滤仅在「被授予该菜单」的受限账号上生效，本轮未能 UI 走查（标记 DEFERRED-UI） |

## 4. 未能通过 UI 覆盖的项

| 项 | 原因 | 替代验证 |
|---|---|---|
| 只读授权写客户被拒 | cs01 无 CRM 菜单，API 先被 `RoutePolicyGuard` 403（菜单门），无法区分 read 写闸门 | 单元测试 `TestCRMAccountRulePairAllowsWrite/business_read_only_denied`、`viewer_role_denied` PASS |
| 渠道账号列表按授权过滤 | cs01 无渠道账号菜单 | 代码路径 `controller/channel_account.go::Options/List/Get`；菜单授予后的 UI 走查标记 DEFERRED |
| Phase2 `channel_account_authorizations` UI | 当前管理端只暴露业务账号授权 | 后端已并入 `CustomerPermissionService`；UI 标记 DEFERRED |

## 5. 判定

- 管理员授权/撤销 → 工作人员登录 → 数据可见性变化：**PASS（真实 UI）**
- 工作人员菜单/深链越权：**PASS**
- 收件箱分配归一与可见性：**PASS（API + UI 数据）**
- 读/写语义：**PASS（单元测试）；UI 受菜单门限制，未做端到端写入拒绝**
- 整体：**PASS（有界）**；S3-5 为夹具数据问题，S3-6/Phase2 UI 为已知待办。
