# 人员管理「线索接收配置」平台账号下拉选择调研与方案

日期：2026-12-16
范围：`/#/system/users` 新增、编辑账号弹窗中的线索接收配置

## 现状调研

- 数据表 `employee_notify_preferences` 按 `(tenant_id, user_id)` 保存员工通知渠道 `channels`、订阅事件 `event_types` 与修改人，不保存发送平台账号。
- 数据表 `tenant_notify_senders` 按 `(tenant_id, channel)` 唯一，保存租户级企业微信自建应用、飞书应用、Telegram 机器人的发送平台账号 ID。
- `EmployeeNotifyService.GetTenantSettings` / `UpdateTenantSettings` 校验平台账号归属当前租户、启用状态和凭据完整性，返回 `NotifySenderOption` 选项；前端目前只在页头「通知发送设置」弹窗中使用。
- `LeadNotifyService.notifyEmployees`、`enqueueEmployeeExternalForClue` 与 `authorizeEmployeeExternal` 运行时均通过 `GetTenantSender(ctx, channel)` 读取租户级发送平台账号，员工无法选择不同发送应用。
- 员工通知就绪检查 `employeeNotifyExternalReadiness` 同样只检查租户级发送账号。
- `EmployeeNotifyService.GetIdentityOptions` 查询企业微信、飞书通讯录成员时使用租户级发送账号或首个可用账号。
- `/system/users` 新增、编辑弹窗当前包含员工通知接收身份（企业微信 userid、飞书 open_id、Telegram chat_id 下拉）、通知渠道、订阅事件与就绪提示；平台账号选择不在该弹窗内。

## 需求解读

用户要求新增、编辑账号时的「线索接收配置」使用下拉形式选择平台账号（企业微信自建应用、飞书、tg）。这里选择的应是向该员工发送线索通知的外部平台账号，而不是员工在平台上的接收身份；员工接收身份下拉继续保留。

## 备选方案与论证

### 方案 A：只在新增、编辑弹窗展示租户级发送账号

直接复用 `tenant_notify_senders` 与现有 `PUT /api/system/users/notify-settings`。改动最小，但任一员工弹窗保存都会改写租户内全部员工的发送应用，管理员在编辑单个员工时无法预期影响范围，存在并发覆盖与认知误导；不满足「新增、编辑账号」按账号配置的语义。否决。

### 方案 B：员工级发送平台账号覆盖，租户级作为默认值

在 `employee_notify_preferences` 增加按渠道的员工级发送平台账号字段，新增、编辑弹窗为每个员工保存所选平台账号；未设置（0）时回退租户级发送账号。运行时就绪检查、入队、worker 鉴权均按员工配置解析发送账号。保留现有租户级发送设置作为默认值与兼容回退。该方案：
- 满足按账号选择平台账号下拉的需求；
- 兼容已有 `tenant_notify_senders` 数据与旧路由回填结果；
- 保存范围与编辑对象一致，不会因编辑单个员工影响其他员工；
- 需要新增迁移、运行时解析与鉴权改动，测试面较大但边界清晰。

### 方案 C：移除租户级设置，仅保留员工级强制配置

表达最直接，但已有租户默认值和历史数据需要强制迁移，所有员工必须逐一配置；未配置员工无法回退，兼容成本高。否决。

## 采用方案

采用方案 B。

### 数据与迁移

- `employee_notify_preferences` 增加 `wecom_sender_id`、`feishu_sender_id`、`telegram_sender_id` 三个整数字段，默认 0；0 表示回退租户级发送账号。
- 新增迁移 v3.160.0：自动迁移新增字段，并按 `tenant_notify_senders` 对已有偏好行回填已有租户发送账号，保证升级后既有行为不变；保留 `tenant_notify_senders` 作为租户默认。

### 接口

- `EmployeeNotifySettings` 返回 `wecom_sender_id`、`feishu_sender_id`、`telegram_sender_id`，表示员工级覆盖值（0 为未覆盖）。
- `UpdateEmployeeNotifySettingsRequest` 增加可空指针字段 `wecom_sender_id`、`feishu_sender_id`、`telegram_sender_id`：`nil` 保留原值（个人资料自助保存不传时不受影响），0 清除覆盖，正数校验属于当前租户且凭据就绪、启用。
- 管理员新增、编辑弹窗打开时加载租户通知设置选项（`GET /api/system/users/notify-settings`）与员工通知设置，保存时提交平台账号 ID；选项展示平台账号名称、ID、就绪状态与不可用原因，未就绪账号禁用。
- 身份选项接口支持可选查询参数 `wecom_sender_id`、`feishu_sender_id`，按员工所选发送应用读取对应通讯录；未传时保持现有租户默认/首个可用逻辑。弹窗切换发送应用后刷新对应身份下拉选项。

### 运行时与就绪检查

- `employeeNotifyExternalReadiness` 优先使用员工级发送账号，0 时回退租户级。
- `LeadNotifyService.notifyEmployees` 与 `enqueueEmployeeExternalForClue` 为每个员工按渠道解析发送账号；`authorizeEmployeeExternal` 重新校验员工偏好中的发送账号（0 时校验租户级）与 outbox 账号一致。
- 未设置员工级或租户级发送账号时保持既有审计 `no_target` 与就绪缺口语义。

### 前端

- `/system/users` 新增、编辑弹窗增加「线索接收配置」分组，包含企业微信自建应用、飞书、Telegram 三个发送平台账号下拉，随后是现有通知接收身份、通知渠道与订阅事件；保存提交员工级发送账号。
- 页头「通知发送设置」保留为租户默认发送设置，文案明确作为未单独选择时的默认值。
- 个人资料 `/profile` 保持现有自助通知配置，不传发送账号字段以保留管理员设置。

## 验证计划

- 迁移测试：新增字段与回填正确、幂等。
- 服务测试：员工级发送账号保存/清除/非法账号校验、就绪检查优先级、运行时与 worker 鉴权使用员工级账号及租户回退。
- 前端单测：新增、编辑弹窗展示平台账号下拉、选项禁用态、提交字段、身份选项按所选发送账号刷新。
- 部署前定向 Go 测试、前端 Vitest 与构建；线上只读及测试账号验证，不发送真实外部通知。

## 后续统一

2026-12-17 二次审核后，`/system/users` 的「线索接收配置」已与「通知接收身份」合并为按渠道分组的单一「通知接收配置」卡片组，数据字段与保存载荷保持不变；详见 `docs/verification/2026-12-17-channel-policy-entry-and-employee-notify-unification.md`。
