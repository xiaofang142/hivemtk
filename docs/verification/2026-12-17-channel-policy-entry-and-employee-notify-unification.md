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
- 飞书与 Telegram 独立页面在首轮保留原 `ChannelAccountPolicyDialog.vue` 入口；二次审核已统一为同样的渠道账号跳转入口，并删除该共享组件（仓库内无引用）。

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
- `user-web/src/views/channels/account-manage.vue`：消费 `focusAccountId` 时触发 `focusConsumed` 事件（无效参数同样通知调用方但不加载详情，参数清空后重置消费标记）；`views/channels/index.vue` 监听 `focus-consumed` 清理地址栏中的 `channel_account_id`（二次回归修复后改为原地替换地址，见下节）。
- 测试：`telegram_account.test.js`、`feishu_account.test.js` 改为断言跳转参数且不调用局部详情/保存接口；`channels_module.test.js` 新增消费后清除查询参数用例；`wecom_channel_accounts.test.js` 新增无效关联参数仍触发清理且不加载详情用例。

### 二次审核本地验证

- 定向 Vitest 6 个文件：83 用例通过。
- 触及文件 ESLint 通过；全量 `npm run lint:check` 0 错误、2 个既有警告。
- `node scripts/check-i18n-coverage.cjs`：9 语种 2707 键全部 100%，缺失 0、空值 0。
- `npm run build` 通过（worktree 基线 `85edf9c67`，buildId `85edf9c67-1797464487214`）。
- Go `gofmt` 无差异、`go vet ./internal/service/` 通过；`go test ./internal/service/ -run '^$'` 编译通过；带数据库的定向测试因 `POSTGRES_TEST_PASSWORD` 未配置被环境门禁跳过，按测试规范记录。

### 提交、发布与线上回归

- 提交 `719c4ecf8 fix(user-web,user-server): 二次审核整改深链弹窗与通知配置文案`，已推送 `upstream/master` 与 `gitee-upstream/master`；并行整改提交 `0906e55a5 fix(user-web): 二次审核统一飞书Telegram策略入口并清理深链参数` 已合入同一主干，当前主干 `336b24dc2` 包含上述两项提交。
- 链 A（user-server）：从 master `719c4ecf8` 执行 `./deploy/deploy-api.sh --skip-tests`，日志 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/deploy-api-review2-20261217.log`；首次部署 deployed_sha `719c4ecf8593fd4164b0ca8248fbf13a4a9defe0`、deployed_at `2026-12-17T07:45:09+08:00`，本地/远端二进制 sha256 `4cf9f8af0e01bef6b7e918337ec385e4072672610af07094dad2ba4b98e80dc8`，image `sha256:cacccf311b5c4d9d738f2be96191fac545cddbd49a942e7e60631d4d26f30c65`，回滚点 `/www/wwwroot/hivemtk/user-server/user-server.bak-20261217-074354`，schema 指纹 `f587c2eebcb56fc6…` 未变，容器内/公网健康与默认口令探针通过。随后并行会话继续发布主干后继提交，当前线上 deployed_sha `97bed3511a7e48050140f8c609a09b1f656ae0d6`（`2026-12-17T07:57:16+08:00`，含 `719c4ecf8`）；期间 07:48 左右一次并发重启造成短暂 502，恢复后 `GET /api/wecom/accounts`、`GET /api/channel-accounts/4` 均返回 HTTP 200。
- 链 D（user-web SPA）：以 master `719c4ecf8` 构建，buildId `719c4ecf8-1797464726336`、buildTime `2026-12-16T23:45:33.928Z`，公网入口 `assets/index-DgXPljyw.js`；备份 `/www/wwwroot/hivemtk/user-web.snapshot-20261217-074549.tgz`，rsync 到 `/www/wwwroot/hivemtk/user-web/`（跳过 `.user.ini`）；本地、宿主机、公网 `index.html` sha256 均为 `6dd367e0fab56a5265254bfa2cd2f631b3065c14b467e7eec431068822313657`，`version.json` sha256 均为 `0807821df29c32e26da0502ffe567fe51cb7f421f4f7f0c8d6eff58ee8d905ee`，旧快照已清理仅保留最新一份。随后并行会话发布主干后继提交，当前公网构建 buildId `0906e55a5-1797464974741`、入口 `assets/index-CEYOn4DM.js`（含 `719c4ecf8` 与 `0906e55a5`），当前最新快照 `user-web.snapshot-20261217-074956.tgz`；最新 `index.html` sha256 `14287b8d7555380dd35b27b3cdb2fbe407c2773b3461288f9896e626a3a378`、`version.json` sha256 `11b33fd0f0f538a10e2f928dde9fb2224b29241f5e1141d0e055fd90179c8acd`。
- 线上逐元素回归（ego-browser TaskSpace `hivemtk-online`，显式操作，未保存生产变更、未发送真实通知）：
  - `/wecom/application`：点击应用 ID 4「配置成员/群聊策略」跳转 `/#/channels/accounts?channel_account_id=4`，自动打开「编辑渠道账号」完整弹窗，展示 `hivemtk-企业微信客服`、渠道 26、负责人 `hivemtk（#18）`、自动回复/线索发现/客户画像智能体与群聊/单聊策略阈值 20/2；`GET /api/wecom/accounts` 与 `GET /api/channel-accounts/4` 返回 HTTP 200 且字段与弹窗一致。证据：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/online-review2-wecom-app.{txt,png}`、`online-review2-wecom-app-dialog.png`、`online-review2-wecom-app-api.json`。
  - `/wecomcs/account`：点击 `青白江胖小胖礼品店客服`「配置私聊策略」跳转 `/#/channels/accounts?channel_account_id=27`，自动打开完整弹窗，展示渠道 88、负责人/账号状态/智能体绑定与群聊/单聊策略开关阈值；`GET /api/wecom/cs-accounts` 与 `GET /api/channel-accounts/27` 返回 HTTP 200。弹窗中线索/画像智能体显示原始 ID 63/67，因该租户 `/api/ai-agents` 当前列表未返回这两个智能体，属既有数据状态。证据：`.../online-review2-wecomcs.{txt,json,png}`、`online-review2-wecomcs-detail.json`。
  - `/system/users`（在当前线上构建 `0906e55a5` 复验）：管理员「编辑账号」弹窗仅显示单一「通知接收配置」分组，不存在「线索接收配置」；`站内/企业微信/飞书/Telegram` 四张渠道卡片 testid 完整，三个外部渠道卡片同时含发送应用与接收身份。企业微信发送应用下拉选项含租户默认/应用 `#4`/应用 `#5`，显式选择 `#5` 后发送应用文本变为 `wwba7af46c2a6d0162 / 应用 1000004 · #5`，性能资源出现 `GET /api/system/users/notify-settings/identity-options?wecom_sender_id=5&feishu_sender_id=8`，接收身份重新加载为 `HiveMtk（XiaoHuangPei）`；随后点击「取消」未保存。证据：`.../online-review2-user-sender-switch.{json,txt,png}`、`online-review2-users-list.txt`、`online-review2-user-edit-dialog.{txt,png,summary.json}`。
  - 基线既有问题（与本轮改动无关）：全量 Vitest 14 个失败文件在 master 同样失败，典型为 `i18n_code_keys_exist.test.js` strict 提取缺失 6 个既有键（`replyAuthorization.*` 等）与 `workflowOrchestrator_contract.test.js`；本地数据库相关 Go 测试缺少 `POSTGRES_TEST_PASSWORD`。本轮未修改这些无关模块。

### 二次回归修复与最终发布（2026-12-17 08:00–08:15）

- **线上回归发现**：以 `0906e55a5` 构建首次验证时，点击飞书/企微/微信客服/Telegram 策略按钮后 `router.replace` 清除 `channel_account_id` 会改变 `route.fullPath`；`user-web/src/layout/ListEditorOutlet.vue` 的非嵌入页面以 `route.fullPath` 作为组件 `:key`，导致整页重挂载，`account-manage.vue` 刚打开的「编辑渠道账号」弹窗约 300ms 即被销毁（直接访问深链时表现为弹窗闪现后关闭、无错误提示）。
- **修复**：提交 `18f2f41de fix(user-web): 深链参数清理改为原地替换地址避免重挂载`。`views/channels/index.vue` 的 `clearFocusQuery()` 不再触发 Vue Router 导航，改为 `router.resolve({ path: route.path, query: nextQuery })` 后用 `window.history.replaceState({ ...(window.history.state || {}), current: resolved.fullPath }, '', resolved.href)` 原地清理地址栏；保留弹窗不重挂载，刷新或重新进入时 URL 不再带 `channel_account_id`。
- **测试**：`channels_module.test.js` 用「关联账号参数消费后原地清理地址栏，不触发渠道页重挂载」替换原断言，spy `window.history.replaceState` 校验仅调用一次、URL 为 `/channels/accounts`、`state.current` 为 `/channels/accounts` 且账号内容组件仍挂载，测试结束恢复 spy。
- **最终验证**：定向 Vitest 7 文件 75 用例通过（`channels_module`、`telegram_account`、`feishu_account`、`wecom_channel_accounts`、`channel_account_policy`、`system_user_password_requirement`、`profile_self_service_update`）；`npx eslint src/views/channels/index.vue tests/unit/channels_module.test.js` 通过；`node scripts/check-i18n-coverage.cjs` 9 语种 2707 键 100%；`npm run build` 通过，buildId `d125a0d43-1797465964405`、buildTime `2026-12-17T00:06:08.640Z`，公网入口 `assets/index-m9B45ufa.js`。
- **链 D 发布**：远端备份 `/www/wwwroot/hivemtk/user-web.snapshot-20261217-080620.tgz`；`rsync -avz --delete --exclude='.user.ini' dist/ mtk-prod:/www/wwwroot/hivemtk/user-web/`，`.user.ini` sha256 保持 `f0d5eb4565cdbe8217417b4dddf52acdf1de3c75f356f9b4a2ec5002f67f52b7`；本次部署后本地、宿主机、公网 `index.html` sha256 均为 `8f03783d9aa3714af53883d946d6370892c497f14233b621456425289956672a`，`version.json` sha256 均为 `08e0fe5b2364821d3b30eeff69ff8b9c33ff7f2742f5a4e95c346194b3124ad7`；`https://work.xapptool.cn/version.json` 返回 buildId `d125a0d43-1797465964405`，`/api/health` 正常。随后并行会话发布其主干后继提交 `acc882911 fix(llm-routing): move inference config form into edit dialog`（包含 `18f2f41de` 与本轮全部前端修复），当前公网 buildId `acc882911-1797466488120`、buildTime `2026-12-17T00:14:52.955Z`、入口 `assets/index-CpQXIXUG.js`，公网与宿主机 `index.html` sha256 `401ae4419b39e2e6cf3f50e48daffcff236eac1decec06968b7ddab6b8a432ba`、`version.json` sha256 `290cb51725f75fa4a5a4d58efc83a4ad238ec75b35172b37d148d5083148ae5a`；`/api/health` 正常。本轮无后端代码改动，无需链 A；后端沿用并行会话已上线的 `97bed3511`。
- **线上逐元素回归（ego-browser TaskSpace `hivemtk-online`，显式单元素操作，未保存生产数据、未发送真实通知；在 `d125a0d43` 构建部署后验证，后继 `acc882911` 包含相同前端修复）**：
  - `/feishu/account`：点击首行「策略」跳转 `/#/channels/accounts`，query 已清理；等待 1.8s 后「编辑渠道账号」弹窗保持打开，含渠道 32、负责人 `hivemtk（#18）`、账号状态、自动回复/线索发现/客户画像智能体及群聊/单聊策略；取消关闭后刷新页面 URL 为 `/#/channels/accounts` 且弹窗不再自动打开。
  - `/wecom/application`：点击应用 `#4`「配置成员/群聊策略」跳转 `/#/channels/accounts`，1.8s 后完整弹窗保持（渠道 26、状态、负责人、智能体绑定、六项策略及群授权），取消关闭未保存。
  - `/wecomcs/account`：点击 `青白江胖小胖礼品店客服`「配置私聊策略」跳转 `/#/channels/accounts`，1.8s 后完整弹窗保持（渠道 88、群聊/单聊策略），取消关闭未保存。
  - `/telegram/account`：点击机器人行「策略」跳转 `/#/channels/accounts`，1.8s 后完整弹窗保持（渠道 31、群聊自动回复等策略），取消关闭未保存。
  - `/system/users`：管理员「编辑账号」仅单一「通知接收配置」分组；显式把企业微信发送应用从 `#4` 切到 `#5`，值更新为 `wwba7af46c2a6d0162 / 应用 1000004 · #5`，接收身份重载为 `HiveMtk（XiaoHuangPei）`，性能资源记录 `GET /api/system/users/notify-settings/identity-options?wecom_sender_id=5&feishu_sender_id=8`，取消未保存。
  - `/profile`：页面无「发送应用」文案，仅通知渠道/事件/接收身份与就绪状态，符合后台 `UpdateSelfSettings` 禁止修改发送应用的约束。
  - 证据保存于 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/second-review-fix-20261217/`（`feishu-policy-8-dialog.{txt,json,png}`、`feishu-reload-clean.txt`、`wecom-app-policy-dialog.{txt,png}`、`wecomcs-policy-dialog.{txt,png}`、`telegram-policy-dialog.{txt,png}`、`users-sender-switch.{txt,png}`）。
- **多角度审核观察（评估后未改）**：
  - 人员管理切换发送应用仅重新加载接收身份选项，不清空已保存或手填身份：后端只校验发送应用有效性，`EmployeeNotifyIdentitySelect` 支持 `allow-create` 保留通讯录外身份，避免误清用户手工配置，保留现状。
  - `editUser` 打开时可能触发两次 `identity-options` 请求：`identityOptionsRevision` 已保证迟到响应被丢弃，属冗余请求而非功能缺陷。
  - `Profile.vue` 自助页 `loadIdentityOptions` 无 revision 防迟到：页面仅挂载/手动刷新触发且后端只读偏好发送应用，风险低，未改动。
  - `account-manage.vue` 账号停用但开启策略仍允许保存：后端 `AccountMessageGate` 会因账号停用不生效，页面已展示账号状态并在启用策略时校验智能体绑定；本轮未新增阻断或额外文案。
  - 既有基线失败：全量 Vitest 的 `onboarding_pageTours`、`i18n_code_keys_exist`、`workflowOrchestrator_contract` 等及 Go 全量测试部分失败在 master 同样存在，不在本轮整改范围。

## 三次审核与整改（2026-12-17）

### 审核范围与发现

1. 员工通知详情加载竞态：`editUser` 打开弹窗时先使用总览缓存/默认值，再异步请求 `getUserNotifySettings`。若总览缺失（如超过总览上限或请求失败）或详情尚未返回，通知区默认只有站内渠道，此时点击保存会用默认值覆盖员工已有通知配置。
2. 弹窗关闭后残留与迟到响应：`resetForm` 未清空 `identityOptions` 也未递增身份选项请求版本，关闭上一个员工弹窗时在途的身份选项或租户发送设置响应可能落到下一次新增弹窗；旧员工身份选项会在新弹窗短暂可见。
3. 导航导览文案过时：`navigationGuide.pages.channelAccount.bind`（中/英）仍描述在企微应用「打开成员私聊策略」、在微信客服「设置私聊策略」，与当前统一跳转渠道账号完整编辑及飞书/Telegram 也走同一入口不一致。
4. 文档自相矛盾：验证文档首轮结论仍写保留 `ChannelAccountPolicyDialog.vue`，与二次审核已统一入口并删除组件的记录冲突。
5. 基线问题记录：7 个非中英语种 `employeeNotify` 仍有 27 个既有英文占位键，属于前序基线而非本轮引入；`onboarding_pageTours.test.js` 中 `/channels/accounts` 期望 4 步实际 5 步、`replyAuthorization.groupGrants` 未注册导览命名空间同样在未改动主干存在。

### 整改内容

- `user-web/src/views/system/UserList.vue`：新增 `notifySettingsLoading`，通知配置区包裹 `v-loading` 与 `data-testid="notify-config-section"`，确认按钮在加载期间禁用且 `submitForm` 提前返回；`loadUserNotifySettings`、`loadTenantSenderSettings` 增加请求版本防迟到响应；`resetForm` 递增三个请求版本、重置加载状态并清空外部渠道身份选项。
- `user-web/tests/unit/system_user_password_requirement.test.js`：新增「编辑员工时等待通知配置详情再允许保存，避免默认值覆盖」与「重新打开新增弹窗时清空员工通知身份并忽略迟到响应」两个回归用例。
- `user-web/src/i18n/locales/navigationGuide.{zh,en}.json`：更新渠道账号绑定导览，说明各平台账号页策略入口跳转渠道账号完整编辑并统一配置状态/负责人/数据范围/群聊与单聊策略，同时保留「客户画像有新消息」/`new messages trigger profiling` 触发说明。
- `docs/verification/2026-12-17-channel-policy-entry-and-employee-notify-unification.md`：修正首轮关于飞书/Telegram 保留局部弹窗的过时表述，并记录三次审核内容。

### 三次审核本地验证

- 定向 Vitest（`system_user_password_requirement.test.js`、`channels_module.test.js`、`wecom_channel_accounts.test.js`）：3 文件 46 用例通过。
- 关联回归 Vitest 8 个文件：7 文件通过；`onboarding_pageTours.test.js` 仅剩上述 2 个既有基线失败，本轮修改的 zh/en 引导文案断言通过。
- 触及文件 ESLint 通过；`npm run lint:check` 0 错误、2 个既有警告（`ReplyGroupGrants.vue`）。
- `node scripts/check-i18n-coverage.cjs`：9 语种 2707 键全部 100%，缺失 0、空值 0。
- `npm run build` 通过（worktree 基线 `d125a0d43`，buildId `d125a0d43-1797466623877`）。
- 未触碰后端接口与 Go 代码；未新增说明性注释，`git diff --check` 无输出。

### 提交、发布与线上回归

- 提交 `274ebf9ff fix(user-web): 三次审核整改通知配置加载与引导文案`，已合入主干 `593506eeb..274ebf9ff` 并推送 `upstream/master` 与 `gitee-upstream/master`（pre-push 密钥闸通过）；后续并行会话提交继续合入，当前主干 `6f7ea4f4a` 以 `274ebf9ff` 为祖先。
- 链 D（user-web SPA）：本轮仅前端源码与语言资源变更（无后端改动，无需链 A）。主仓以 `274ebf9ff` 构建通过，本地 buildId `274ebf9ff-1797467029980`、buildTime `2026-12-17T00:23:59.893Z`、入口 `assets/index-Cmv7ERDw.js`，构建日志 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/build-third-review-20261217.log`。部署前检查发现并行会话已基于同一主干提交构建并发布：公网与宿主机 buildId `274ebf9ff-1797466979268`、buildTime `2026-12-17T00:23:15.867Z`、入口 `assets/index-Cmv7ERDw.js`；本地与宿主机/公网 `index.html` sha256 均为 `bf1dcb52411fdba72813fa8688f6487859e737f98a2122ec709089d5f823001c`，宿主机与公网 `version.json` sha256 均为 `cbbc088d707c66c7bd7de0afec524a001cca77070c312d462e504bf77cd720df`（本地与远端仅 build 时间戳差异），因此无需重复 rsync，线上已是本轮提交产物。
- 随后并行会话继续发布骨干提交；复核当前公网 `https://work.xapptool.cn/version.json` buildId `56808347c-1797467070129`、buildTime `2026-12-17T00:24:50.045Z`，入口 `assets/index-DYo36NF7.js`，宿主机/公网 `index.html` sha256 `e80ac27f189ea7059c86330e857bd2b476cf5b2ee68e47a7ef4782271b82b647`、`version.json` sha256 `778cda0199ab16b20f50bb51030ea1f64817a4451bf242e403361b132a332671`；`git merge-base --is-ancestor 274ebf9ff HEAD` 返回 0，当前构建包含本轮全部整改。按仓库「线上 HiveMtk 备份只保留最新 1 份」规则，删除更早快照 `user-web.snapshot-20261217-074956.tgz`，仅保留最新 `user-web.snapshot-20261217-080620.tgz`。
- 线上逐元素回归（ego-browser TaskSpace `hivemtk-online`，显式单元素操作，未发送真实通知；运行于含 `274ebf9ff` 的公网构建）：
  - `/system/users`：管理员行「编辑账号」弹窗显示通知配置区 `data-testid="notify-config-section"`，加载完成后无 `is-loading`；单一「通知接收配置」分组存在且旧「线索接收配置」不存在；`notify-channel-in_app/wecom/feishu/telegram`、`notify-sender-wecom/feishu/telegram`、`notify-wecom-select/feishu-select/telegram-select` 均存在；发送应用初值为 `wwba7af46c2a6d0162 / 应用 1000003 · #4`、`hivemtk工作号 · #8`、`hivemtk · #2`，性能资源记录 `GET /api/system/users/18/notify-settings`。
  - 显式打开企业微信发送应用下拉并选择 `1000004`（`#5`）：发送应用更新为 `wwba7af46c2a6d0162 / 应用 1000004 · #5`，性能资源出现 `GET /api/system/users/notify-settings/identity-options?wecom_sender_id=5&feishu_sender_id=8`，接收身份重载为 `HiveMtk（XiaoHuangPei）`，`notify-config-section` 加载态为 false。证据：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/online-third-user-edit.{txt,png}`、`online-third-user-sender-switch-p4.{txt,png}`。
  - 点击「取消」后通知配置区域从 DOM 隐藏、`dialogVisible=false`，过程资源仅有 `GET /api/system/users/18/notify-settings` 等只读请求，无保存请求；证据：`.../online-third-user-cancel-p4.{txt,json,png}`。另留存渠道账号页快照 `.../online-third-channels-p4.txt`。
  - **实际保存与回滚验证（用户授权测试保存并恢复）**：在线上 `/system/users` 管理员「编辑账号」弹窗显式将企业微信发送应用从 `#4` 改为 `#5`，点击「确认」后弹窗关闭并提示「账号更新成功」；刷新页面重新打开编辑弹窗，通知区显示发送应用 `wwba7af46c2a6d0162 / 应用 1000004 · #5`（控件值为 `5`），确认保存已持久化。随后再次打开企业微信发送应用下拉，显式选择 `wwba7af46c2a6d0162 / 应用 1000003 · #4`（显式 #4 选项而非沿用租户默认），点击「确认」提示「账号更新成功」；刷新并重新打开弹窗后确认发送应用恢复为 `wwba7af46c2a6d0162 / 应用 1000003 · #4`，接收身份仍为 `XiaoHuangPei`、飞书发送应用 `#8`/接收身份 `ou_9438a6fae88861988d4fede0b554b538`、Telegram 发送应用 `#2` 均与基线一致。证据：`.../save-test-baseline-dialog.json`、`save-test-after-save.{json,png}`、`save-test-persisted-and-options.json`、`save-test-restore.json`、`save-test-restored.png`。测试后生产数据已恢复原状。
  - 导航导览文案更新由 `onboarding_pageTours.test.js` 断言覆盖（修改后的字段断言通过，剩余 2 个失败为既有基线）。
- 基线说明：全量 Vitest 14 个既有失败文件（`i18n_code_keys_exist` strict 缺 6 个既有键、`workflowOrchestrator_contract`、`onboarding_pageTours` 的既有步数/命名空间断言等）在未改动主干同样失败；本轮未修改这些无关模块；Go 数据库测试仍受本机缺少 `POSTGRES_TEST_PASSWORD` 门禁阻塞。

## 四次审核与遗留问题专项整改（2026-12-17）

### 多轮头脑风暴与审核发现

1. 员工通知详情加载失败时虽然会抛出提示，但 `UserList.vue` 在失败后仍执行 `notifyBaseline` 重置并继续展示默认值，保存时会调用 `updateUserNotifySettings` 覆盖员工已有通知偏好；且缺少失败后的可恢复入口。整改：失败且无概览兜底时设置 `notifySettingsLoadFailed`、隐藏配置区并展示内联告警与重试按钮，保存跳过通知偏好写入并提示 `employeeNotify.accountSavedNotifySkipped`；重试成功后重新加载并恢复保存。
2. 详情接口成功但返回空数据（如 `{code:0,data:null}`）时，原逻辑把它当成有效配置并保存默认值。整改：校验 payload 形状（必须为对象且含 `user_id`/`channels`/`configured` 之一），无有效数据时按失败降级。
3. `Profile.vue` 通知设置初始加载失败时只有 toast，保存按钮永久禁用且页面无内联提示/重试入口；保存中重复点击也没有防重。整改：新增 `notifySettingsLoadFailed` 内联告警与重试按钮，失败时禁用保存，`notifySaving` 防重复提交，保存中禁用重置按钮；身份选项与通知设置加载均加请求版本号防迟到响应，身份加载失败展示可手动输入的失败原因。
4. 通知就绪标签未区分「未启用」与「未就绪」，编辑后旧的 `readiness_gaps` 仍显示导致误导。整改：新增 `notEnabled`/`notReady` 文案与标签状态，基于基线快照 `notifyBaseline`/`notifyDirty` 在用户修改配置后隐藏过时检查项；个人资料保存成功改用本地化 `employeeNotify.selfSaveSuccess`。
5. 渠道账号停用但已开启自动回复/线索发现/客户画像或群聊/单聊策略时缺少显式提醒。整改：`account-manage.vue` 增加 `disabledAccountWithActiveFeatures` 计算属性与 `data-testid="account-disabled-policy-warning"` 告警，账号状态开关补 `data-testid="account-status-enabled"`，9 语种新增 `channels.disabledWithPolicyWarning`。
6. 渠道账号页导览原第 4 步指向编辑弹窗内的 `.reply-group-grants-guide`，正常未打开弹窗时无法定位。整改：账号页增加常驻 `.account-group-grants-guide` 提示并让导览指向该元素，`pageTours.ts` 改用 `navigationGuide.pages.channelAccount.groupGrantsTitle/groupGrants`（zh/en 补齐），`/channels/accounts` 导览为 5 步。
7. 深链边界：重复/数字类型 `channel_account_id` 不重复加载，无效 ID（`0`/`001`/`-67`/`not-an-id`）不加载详情并清理地址栏；切换页签后 query 不再保留、不重复打开；原 `editUser` 冗余的首次 `loadIdentityOptions` 调用已移除。
8. 基线 i18n 清理：`replyAuthorization.{zh,en}.json` 补 `agent`/`version`/`none`；9 语种 `employeeNotify` 补 `detailLoadFailed`、`identityLoadFailed`、`accountSavedNotifySkipped`、`selfSaveSuccess`、`notEnabled`、`notReady`、`retry` 等键，顶层补工作流编辑器提示键；`employeeNotify.retry` 替换了 Profile 新增的硬编码中文重试行，保持硬编码中文基线 11432 不变。

### 本地验证

- 代码提交：`6029a35db fix(user-web): 补齐通知配置异常兜底与渠道深链边界`、`b48f30a77 fix(user-web): 补齐通知设置加载失败重试与保存防重`，均已合入 master 并推送 `upstream/master` 与 `gitee-upstream/master`（pre-push 密钥闸通过）。
- 定向 Vitest：`system_user_password_requirement.test.js`、`profile_self_service_update.test.js`、`channel_account_policy.test.js`、`wecom_channel_accounts.test.js`、`channels_module.test.js`、`onboarding_pageTours.test.js`、`i18n_code_keys_exist.test.js`、`i18n_messages_compile.test.js`、`i18n_resources.test.js`、`reply_group_grants.test.js` 共 10 文件 136 用例通过；关联的 `channel_account_agent_types.test.js`、`channel_semantics.test.js`、`profile_tenant_code_render.test.js`、`merchantConnectionWizard.test.js` 4 文件 92 用例通过。
- ESLint：`Profile.vue`、`UserList.vue`、`account-manage.vue`、`pageTours.ts`（配置忽略提示）及 6 个测试文件 0 错误；全量 `npm run lint:check` 0 错误、164 个 warning 均为既有 `ReplyGroupGrants.vue` 与 `llmRouting/InferenceConfigPanel.vue`。
- i18n 门：`check-i18n-coverage.cjs` 100% 覆盖、`i18n-extract.cjs --strict` 0 缺失、`check-i18n-hardcode.cjs` 11432 行与基线一致。
- 构建：`npm run build` 通过（worktree HEAD `b48f30a77`，buildId `b48f30a77-1797471223995`、buildTime `2026-12-17T01:33:48.609Z`，入口 `assets/index-BKl35Nta.js`，日志 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/legacy-review-20261217/build-b48f30a77.log`）；`git diff --check` 无障碍，新增行无说明性注释/TODO。

### 链 D 发布指纹

- 本轮仅改前端源码/语言资源与测试，无后端改动，无需链 A。
- 部署前快照 `/www/wwwroot/hivemtk/user-web.snapshot-20261217-093404.tgz`；`rsync -avz --delete --exclude='.user.ini' dist/ mtk-prod:/www/wwwroot/hivemtk/user-web/` 成功（日志 `.../legacy-review-20261217/rsync-b48f30a77.log`）；按「线上快照只保留最新 1 份」删除旧快照 `user-web.snapshot-20261217-090950.tgz`。
- 本地/宿主机/公网一致：`index.html` sha256 `defabbfc64aed8cd942f07be2ac3ad610e5951393fd470cb22c44df537bf2cd4`、`version.json` sha256 `c2038610bdb511db6ae4c746935744babeb73507fcfa48d045e76cb9904fbf19`、入口 `assets/index-BKl35Nta.js` sha256 `2691eb885433a4f80514d813877b3798356c8cf944ee7bc9fa27b5d85c4b1ac5`；`.user.ini` sha256 保持 `f0d5eb4565cdbe8217417b4dddf52acdf1de3c75f356f9b4a2ec5002f67f52b7`；公网 `version.json` buildId 一致，`/api/health` 返回 `{"code":0,"message":"ok","data":{"status":"ok"}}`，入口 HTTP 200。

### 线上多轮逐元素回归（ego-browser TaskSpace `hivemtk-online`）

- 声明：全部为显式单元素操作，未保存任何生产数据、未发送真实通知、未新建/清理浏览器 profile 或 cookie；最后的综合回归证据落盘于 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/legacy-review-20261217/online-final-verification.txt`。
- `/profile`（新构建 `index-BKl35Nta.js`）：加载完成保存按钮可用、无加载失败告警；就绪标签为 `站内：就绪 / 企业微信：就绪 / 飞书：就绪 / Telegram：未启用`。此前在同一 TaskSpace 显式勾选 Telegram 后标签变为 `Telegram：未就绪`，点击重置恢复 `Telegram：未启用`，服务端 `GET /api/auth/notify-settings` 仍为 `["in_app","wecom","feishu"]`（未保存）。
- `/channels/accounts?channel_account_id=10`：取消 query 清理后等待详情加载完成（保存按钮解除禁用），弹窗标题「编辑渠道账号」、账号「蜜语-微信」；显式停用状态开关后出现告警 `账号当前停用，但已开启自动回复、线索发现、客户画像或群聊/单聊策略；停用账号不会执行这些功能，请确认是否继续保存。`；恢复启用告警消失；点击取消关闭后 `GET /api/channel-accounts/10` 的 `status` 仍为 1，未写入生产数据。
- 无效深链 `?channel_account_id=abc`：不弹出对话框且 URL query 已清理；有效深链 `?channel_account_id=11` 打开「蜜语-QQ」编辑弹窗后取消；再次无参数进入 `/channels/accounts` 刷新页面不再自动弹窗。
- 导览：用户菜单点击「重看本页引导」，显示 `1 of 5`，逐步点击下一步到 `4 of 5`（标题「配置客服群授权」），关闭后正常退出；账号页常驻群授权提示文本可见。
- `/system/users` 管理员「编辑账号」：`notify-config-section` 加载完成无失败告警，`notify-channel-in_app/wecom/feishu/telegram` 四张渠道卡片存在，取消后弹窗关闭，无保存请求。
- 基线说明：全量 Vitest 14 个既有失败文件及 Go 本机数据库测试缺少 `POSTGRES_TEST_PASSWORD` 均在未改动主干同样存在，非本轮引入；本轮未改无关模块。
