# 渠道策略入口与员工通知配置统一方案

日期：2026-12-17
范围：`/wecom/application`、`/wecomcs/account`、`/channels/accounts`、`/system/users`

## 问题与结论

### 1. 企业微信自建应用和微信客服页的私聊策略

现状：两个触达运营页面的策略按钮打开 `ChannelAccountPolicyDialog.vue`，该弹窗只读写关联 `channel_account` 的群聊/私聊开关、阈值和群聊授权，缺少决定策略是否生效的账号状态、智能体绑定、负责人和数据范围，且与 `/channels/accounts` 的完整渠道账号编辑重复。后端 `AccountMessageGate` 要求策略开关、渠道账号启用和对应模块已绑定智能体同时满足，局部弹窗会造成“保存成功但策略不生效”。

结论：

- 删除企业微信自建应用页和微信客服页内的局部策略弹窗写入，避免同一 `channel_account` 出现两套字段范围不同的表单。
- 唯一权威配置入口保持为 `系统管理 → 渠道 → 渠道账号`（`/channels/accounts`）完整编辑，统一配置账号状态、负责人、数据范围、智能体绑定、群聊与私聊策略以及群聊授权。
- 触达运营页保留显式跳转入口，文案改为「配置成员/群聊策略」「配置私聊策略」；点击后携带 `channel_account_id` 跳转 `/channels/accounts?channel_account_id={id}`。
- 渠道模块 `views/channels/index.vue` 把查询参数传给渠道账号页；`account-manage.vue` 新增 `focusAccountId` 属性，监听有效正整数 ID 后自动加载详情并打开完整编辑弹窗，同时复用 `editRevision` 防止关闭/新建后迟到详情覆盖当前弹窗。
- 飞书与 Telegram 独立页面当前由仓库主干保留原 `ChannelAccountPolicyDialog.vue` 入口，本次不删除该共享组件，仅解除企业微信自建应用与微信客服两页的引用。

### 2. 人员管理中「线索接收配置」与「通知接收身份」

现状：2026-12-16 的员工级发送平台账号覆盖方案在表单顶部新增「线索接收配置」分组，旧的「通知接收身份」原样保留，下方「通知偏好」又重复列出同一组渠道，导致同一渠道在表单里出现三次，且「线索接收配置」实际选择的是发送方平台账号，名称容易被理解为接收配置。

结论：两个数据维度必须保留，但界面合并为按渠道组织的一套配置。

- 发送应用（`wecom_sender_id`、`feishu_sender_id`、`telegram_sender_id`）：决定使用哪个平台账号/应用和凭据发送通知，默认沿用租户级「通知发送设置」，可按员工覆盖。
- 接收身份（`wecom_user_id`、`feishu_open_id`、`telegram_chat_id`）：决定通知发给该员工的哪个平台身份；其可选项依赖所选发送应用对应的通讯录或应用范围，切换发送应用会重新加载。
- `/system/users` 弹窗改为「通知接收配置」单一分组，每个渠道一张卡片，包含渠道启用开关；外部渠道卡片内同时展示「发送应用」和「接收身份」；站内渠道仅展示启用开关。订阅事件和就绪检查保留在下方，不再重复列渠道。
- 命名调整：「线索接收配置」改为「通知接收配置」，新增「发送应用」「接收身份」标签；保留原有数据接口、员工级覆盖语义和保存载荷，当前用户资料页与租户级发送设置不变。

## 代码改动

- `user-web/src/views/channels/WeComApplications.vue`、`WeComCSAccounts.vue`：移除 `ChannelAccountPolicyDialog` 引用与局部保存，策略按钮改为带 `channel_account_id` 跳转渠道账号页。
- `user-web/src/views/channels/account-manage.vue`：支持 `focusAccountId` 深链自动打开完整编辑，含迟到请求防护和加载失败关闭提示。
- `user-web/src/views/channels/index.vue`：向渠道账号组件透传 `channel_account_id` 查询参数。
- `user-web/src/views/system/UserList.vue`：按渠道卡片重构通知接收配置，保留 testid、发送应用切换刷新接收身份与提交字段。
- `user-web/src/i18n/locales/wecomApplication.{zh,en}.json`、`wecomcs.{zh,en}.json`：更新策略入口与提示文案。
- `user-web/src/i18n/locales/{zh,en,ja,ar,de,es,fr,pt,ru}.json`：以 `configTitle`、`configHint`、`senderLabel`、`receiverLabel` 替换旧 `senderOverride*` 文案；补齐主干缺失的非基准语种 `channels.accessConfig`，使 i18n 覆盖率回到 100%。
- 测试：`wecom_channel_accounts.test.js` 改为验证跳转与深链完整编辑、迟到详情保护；`channels_module.test.js` 验证查询参数透传；`system_user_password_requirement.test.js` 新增按渠道统一展示断言并保留发送应用切换刷新身份与保存载荷用例。
- 文档：同步修正 `docs/architecture/2026-12-15-wecom-application.md` 与 `docs/architecture/2026-12-14-wecomcs-protocol.md` 中策略入口描述。

## 本地验证

- 定向 Vitest：`wecom_channel_accounts.test.js`、`system_user_password_requirement.test.js`、`channels_module.test.js`、`channel_account_policy.test.js`、`channel_account_agent_types.test.js`、`profile_self_service_update.test.js`，6 文件 81 用例通过。
- 触及 Vue/JS/测试文件 ESLint 通过。
- `node scripts/check-i18n-coverage.cjs`：9 语种 100%，缺失 0、空值 0。
- `npm run build` 通过，buildId `aa51c83f6-1797437598576`。

## 提交、发布与线上回归

- 提交 `9c4bd8954 fix(user-web): 统一渠道策略与员工通知配置入口`，已推送 `upstream/master` 与 `gitee-upstream/master`。
- 链 D 发布：在 worktree 重新 `npm run build` 得到 buildId `9c4bd8954-1797438025029`、buildTime `2026-12-16T16:20:29.481Z`，公网入口 `assets/index-B_Bv5LDm.js`。备份 `/www/wwwroot/hivemtk/user-web.snapshot-20261217-002103.tgz`，rsync 到 `/www/wwwroot/hivemtk/user-web/`（跳过 `.user.ini`）。本地、宿主机、公网 `index.html` sha256 均为 `8f556c07ecc1693f42ae04dbd6214cc802f5a3cb0dd59b06b31b489927144a90`，`version.json` 均为 `8564701466bd886ec415864f9fcfcc9aeb87e5261bed47f9e84eb1799edbc8a4`。旧 `user-web.snapshot-*.tgz` 已清理，仅保留最新一份。
- `/wecom/application`：页面列出 2 个自建应用；点击第一个应用「配置成员/群聊策略」，跳转 `/#/channels/accounts?channel_account_id=4`，自动打开「编辑渠道账号」完整弹窗，账号名称 `hivemtk-企业微信客服`、负责人 `hivemtk（#18）`、自动回复/线索发现/客户画像智能体、账号状态和群聊与单聊策略均展示。`GET /api/wecom/accounts` 返回 HTTP 200，应用 ID 4 关联 `channel_account_id=4`。
- `/wecomcs/account`：页面列出 1 个客服账号 `青白江胖小胖礼品店客服`；点击「配置私聊策略」，跳转 `/#/channels/accounts?channel_account_id=27`，自动打开「编辑渠道账号」完整弹窗，展示渠道 88、负责人/账号状态/三个智能体绑定/单聊与群聊策略开关和阈值。`GET /api/wecom/cs-accounts` 返回 HTTP 200，客服账号 ID 1 关联 `channel_account_id=27`。
- `/system/users`：编辑管理员弹窗显示单一「通知接收配置」分组，`站内/企业微信/飞书/Telegram` 同组展示，外部渠道卡片内同时含「发送应用」和「接收身份」；发送应用当前值分别为 `wwba7af46c2a6d0162 / 应用 1000003 · #4`、`hivemtk工作号 · #8`、`hivemtk · #2`，接收身份分别显示 `HiveMtk（XiaoHuangPei）`、`hivemtk（ou_9438a6fae88861988d4fede0b554b538）` 和 Telegram 占位。显式将企业微信发送应用切为 `#5` 后，性能资源记录出现 `GET /api/system/users/notify-settings/identity-options?wecom_sender_id=5&feishu_sender_id=8`，身份下拉重新加载并显示 `HiveMtk（XiaoHuangPei）`；随后取消未保存。新建账号弹窗同样展示单一按渠道分组，三渠道默认均为「沿用租户默认（#4 / #8 / #2）」，随后取消未保存。保存载荷未在线上提交，由单元测试覆盖。
- 线上回归期间未发送真实通知，未修改生产用户或账号数据，证据快照与截图保存在本机临时目录。

## 二次审核与整改（2026-12-17）

### 审核范围与发现

1. 深链生命周期：`/channels/accounts?channel_account_id={id}` 关闭弹窗后，如果查询参数被清空后再次传入同一 ID，原监听逻辑因保留上一次 `focusedAccountId` 而忽略重复值，无法重新打开完整编辑；直接点击列表「编辑」加载完整详情失败时只提示，弹窗仍保持打开但禁用且保存按钮不可用。
2. 多语言质量：上一轮为补齐覆盖率，7 个非中英语种的 `channels.accessConfig` 与 `employeeNotify.configTitle/configHint/senderLabel/receiverLabel` 暂用英文占位；本次补齐对应语种翻译，保留 `identityTitle` 等 `Profile.vue` 仍在使用的键。
3. 后端术语一致性：自助接口 `UpdateSelfSettings` 拒绝修改发送应用时的错误仍写「线索接收平台账号」，与现界面「通知发送应用」不一致；核对 `EmployeeNotifyService`、权限校验、租户发送账号回退、身份选项查询及保存载荷契约后，除文案外未发现需要改动的逻辑。
4. 测试基线：主干 `5fd21145a` 新增员工统计卡片后，旧用例仍断言 4 个统计值，已同步为 5 个；全量 Vitest 中 14 个失败文件在未改动的 master 上同样失败（如 `workflowOrchestrator_contract.test.js`、`i18n_code_keys_exist.test.js` 的 strict 提取缺失 6 个既有键），属于当前主干基线问题，非本轮引入。
5. 策略入口一致性：飞书 `/feishu/account` 与 Telegram `/telegram/account` 策略按钮仍打开局部 `ChannelAccountPolicyDialog.vue`，缺少账号状态、智能体绑定、负责人和数据范围，且不展示群聊线索发现与群聊/私聊客户画像开关；后端 `AccountMessageGate` 要求账号启用且绑定智能体，用户可能在局部弹窗保存成功但策略不生效，与已统一的企微自建应用/微信客服入口形成两套配置方式。
6. 深链参数残留：`/channels/accounts?channel_account_id={id}` 自动打开弹窗后地址栏仍保留查询参数；刷新页面、离开后返回或切换页内页签再回到账号页时会重复自动打开同一账号弹窗。

### 整改内容

- `user-web/src/views/channels/account-manage.vue`：无效/空深链值重置去重状态，支持清空后重新传入同一账号 ID；列表编辑加载完整详情失败时关闭弹窗并保留提示。
- `user-web/tests/unit/wecom_channel_accounts.test.js`：新增深链重复传入与详情加载失败关闭弹窗两个回归用例。
- `user-web/tests/unit/system_user_password_requirement.test.js`：对齐 5 项员工统计断言。
- `user-web/src/i18n/locales/{ja,ar,es,fr,de,pt,ru}.json`：以对应语种翻译替换 5 个占位键。
- `user-server/internal/service/employee_notify.go`：自助修改发送应用的拒绝文案改为「仅管理员可修改通知发送应用」；`employee_notify_sender_binding_test.go` 补充错误文案断言。
- `docs/verification/2026-12-16-lead-receive-platform-account-selection.md`：补充后续统一为「通知接收配置」的说明。
- `user-web/src/views/telegram/account.vue`、`FeishuAccount.vue`：策略按钮改为与企微/微信客服一致的跳转 `/channels/accounts?channel_account_id={id}`，移除 `ChannelAccountPolicyDialog` 引用与局部加载保存逻辑。
- 删除 `user-web/src/views/channels/ChannelAccountPolicyDialog.vue`（仓库内已无源码引用）。
- `user-web/src/views/channels/account-manage.vue`：消费 `focusAccountId` 时触发 `focusConsumed` 事件（无效参数同样通知调用方但不加载详情，参数清空后重置消费标记）；`views/channels/index.vue` 监听 `focus-consumed`，使用 `router.replace` 从当前路由查询参数中移除 `channel_account_id`。
- 测试：`telegram_account.test.js`、`feishu_account.test.js` 改为断言跳转参数且不调用局部详情/保存接口；`channels_module.test.js` 新增消费后清除查询参数用例；`wecom_channel_accounts.test.js` 新增无效关联参数仍触发清理且不加载详情用例。

### 二次审核本地验证

- 定向 Vitest 6 个文件：83 用例通过。
- 触及文件 ESLint 通过；全量 `npm run lint:check` 0 错误、2 个既有警告。
- `node scripts/check-i18n-coverage.cjs`：9 语种 2707 键全部 100%，缺失 0、空值 0。
- `npm run build` 通过（worktree 基线 `85edf9c67`，buildId `85edf9c67-1797464487214`）。
- Go `gofmt` 无差异、`go vet ./internal/service/` 通过；`go test ./internal/service/ -run '^$'` 编译通过；带数据库的定向测试因 `POSTGRES_TEST_PASSWORD` 未配置被环境门禁跳过，按测试规范记录。
