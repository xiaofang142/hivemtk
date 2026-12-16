# 渠道通知配置二次审核与全链路影响审计

日期：2026-12-16
范围：企微自建应用、微信客服、Telegram、飞书独立配置与员工线索接收平台账号选择之后的全局关联影响

## 二次审核问题清单与论证

### 1. 员工个人资料身份选项未按管理员设置的发送账号加载

- 现象：`Profile.vue` 调用 `GET /api/auth/notify-settings/identity-options` 时不传发送账号参数；原路由复用管理端 `GetIdentityOptions`，服务端固定按租户默认或首个可用账号查询企微/飞书通讯录，与管理员在 `employee_notify_preferences` 为员工指定的发送账号覆盖不一致。
- 影响：企微/飞书不同自建应用可见范围不同，员工个人资料下拉可能缺少实际可接收身份的选项，或展示其他应用的成员。
- 方案：新增服务方法 `GetSelfIdentityOptions(ctx, userID)` 读取当前员工偏好中的 `wecom_sender_id`/`feishu_sender_id` 并复用 `GetIdentityOptionsWithSenders`；无偏好时保持租户默认回退。新增控制器 `EmployeeNotifyController.GetSelfIdentityOptions`，将 `/api/auth/notify-settings/identity-options` 指向自助方法；管理端路由继续按查询参数工作。Telegram 身份选项来自群组与授权成员数据，不依赖发送账号令牌，无需改动。

### 2. 员工自助保存通知设置可改写管理员分配的发送账号

- 现象：`PUT /api/auth/notify-settings` 的 `UpdateSelfSettings` 直接委托 `UpdateUserSettings`，而后者的请求结构包含可空发送账号指针字段，员工可在请求体中提交自己的发送账号覆盖。
- 影响：发送账号覆盖属于管理员在人员管理中配置的线索接收平台账号，自助接口越权会破坏管理员分配边界。
- 方案：`UpdateSelfSettings` 在请求包含任一非空发送账号字段时返回 `ErrInvalidInput`（中文提示仅管理员可修改），不进入更新逻辑；未传或为 `null` 时保持原值，正常保存通知渠道、事件与接收身份仍可用。个人资料页面原本不提交发送账号字段，无需前端改动。

### 3. 删除企微/飞书/Telegram 平台账号后通知发送引用残留

- 现象：各平台账号删除控制器仅调用 `unlinkPlatformAccountOnDelete` 清理渠道账号关联，未清理 `tenant_notify_senders` 中租户默认发送账号及 `employee_notify_preferences` 中员工级发送账号覆盖。
- 影响：残留 ID 指向已删除账号，后续通知就绪检查失败，管理端下拉无法匹配或展示原始 ID，员工通知无法发送。
- 方案：仓储层新增 `ClearSenderReferences(ctx, channel, accountID)`，按渠道白名单映射 `wecom_sender_id`/`feishu_sender_id`/`telegram_sender_id`，在事务内删除当前租户匹配的 `tenant_notify_senders` 记录并将匹配的员工覆盖字段清零，其他渠道与其他租户数据不变；服务层透传并由删除控制器在删除成功后调用，失败仅记录告警不阻断删除，与既有平台账号解绑策略一致。

### 4. Telegram 与飞书独立配置页缺少消息策略入口

- 现象：平台账号从 `/channels/accounts` 移出后，账号策略编辑入口也随之消失；企微应用页与微信客服页使用共享 `ChannelAccountPolicyDialog.vue` 提供策略配置，但 Telegram `views/telegram/account.vue` 与飞书 `views/feishu/FeishuAccount.vue` 只有凭据编辑、测试、刷新与删除。
- 影响：管理员无法为 Telegram/飞书平台账号配置群聊/单聊回复与线索发现开关及阈值，属于本次渠道页面迁移的直接回归。
- 方案：两个独立页面引入共享 `ChannelAccountPolicyDialog`，按行展示「策略」按钮，依赖后端列表已返回的 `channel_account_id`，未关联渠道账号时禁用；点击后按关联渠道账号加载并保存策略，与企微/微信客服页保持一致。

### 5. 已移除平台账号内嵌界面遗留无用文案

- 现象：`channels` 命名空间中的 `platformAccountChannelLocked`、`platformConfigAdminOnly`、`platformConfigRedirect`、`platformLink`、`platformAccountRef`、`platformUnlinked`、`credentialReady`、`credentialPending` 已无源码引用。
- 方案：确认仅存在各语言资源文件后，从 9 个主语言文件统一移除，避免后续误用和文案漂移。

### 6. 预存问题与边界说明

- `/channels/accounts`  onboarding 导览在更早提交中已扩展为 5 步（包含群授权说明 `.reply-group-grants-guide`），而对应单测仍断言 4 步；该漂移在本轮改动前的 `master` 已存在，且本轮提交未修改导览文件与测试，不纳入本轮功能修复范围。
- `/channels/accounts` 只展示渠道账号，业务下拉 `ChannelAccountSelect` 仍按需读取平台渠道账号，属于有意保留的业务能力。
- 菜单顺序、路由重定向与管理员权限、面包屑、`ChannelAccess.vue` 快捷入口、管理端发送账号下拉保存与身份选项联动已逐项核对，无需额外同步修改。

## 修复提交与验证

- `3f2f2ae2c fix(notify): 修复员工自助通知发送账号边界并清理删除引用`
- `aa51c83f6 fix(user-web): 恢复 Telegram 与飞书独立页面消息策略入口`

定向验证：
- 后端 `go test`：`internal/service`（自助身份选项覆盖、身份选项降级、员工发送账号绑定）、`internal/repository`（删除发送引用清理）、`internal/controller`（企微/Telegram/飞书删除）、`internal/router`（认证资料与通知路由）通过；`go build ./...`、`go vet`、`gofmt` 通过。
- 前端 Vitest：`feishu_account.test.js`、`telegram_account.test.js`、`wecom_channel_accounts.test.js`、`system_user_password_requirement.test.js`、`channel_account_policy.test.js` 共 5 文件 61 用例通过；触及文件 ESLint 0 error；`npm run build` 通过，buildId `aa51c83f6-1797436096840`。

## 线上发布与逐元素验收

- 后端链 A 部署 `aa51c83f6`：线上二进制 sha256 `56321b7621a43350…`，容器启动 `2026-12-16T15:47:24Z`，回滚点 `/www/wwwroot/hivemtk/user-server/user-server.bak-20261216-234605`，schema 指纹未变，健康检查与默认口令探针通过。
- 前端链 D 部署：`index.html` sha256 `4c813cd71e01d82c…`，`version.json` sha256 `6e348cfa4ac866d7…`，本地、远端与公网一致，公网 buildId `aa51c83f6-1797436096840`。
- 线上验收（ego-browser TaskSpace `hivemtk-online` p1，显式元素操作，未保存生产变更、未发送真实通知）：
  - `/telegram/account` 刷新加载新入口资产后，Telegram 账号 #2 行出现可用「策略」按钮 `telegram-policy-2`；点击打开「群聊与单聊策略」弹窗，显示群聊自动回复阈值、客服群授权、单聊自动回复/线索发现/客户画像配置，点击「取消」关闭。
  - `/feishu/account` 账号 #7/#8 行出现可用「策略」按钮 `feishu-policy-7`/`feishu-policy-8`；点击 `feishu-policy-7` 打开「群聊与单聊策略」弹窗并显示同样策略项，点击「取消」关闭，未保存。
  - `/profile` 通知设置卡显示企微、飞书身份下拉选项与就绪状态；`GET /api/auth/notify-settings/identity-options` 返回 HTTP 200、消息「获取通知身份选项成功」，企微 `XiaoHuangPei`、飞书 `ou_9438a6fae88861988d4fede0b554b538`、Telegram 群选项均可用，证明自助路由已按登录员工偏好加载。
