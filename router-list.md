# 前端路由工具输入

来源：`user-web/src/router/`（`index.js` + `modules/*.js`，共 93 个模块文件）。运行 `python3 scripts/gen_router_list.py` 可重新提取。
下方 280 行的状态列保留 2026-12-06 历史记录；2026-12-11 的执行结果只看本轮节及其原始证据。

## 2026-12-11 全页面逐元素点验

本轮由主智能体完成源码盘点、分配范围和核验证据，子智能体仅执行认领范围。下面原清单的状态属于 2026-12-06 历史记录，不计入本轮覆盖率。

源码基线：`9a5363d9e6fa52ebc9796186c6179e05a241ecd1`。93 个模块加 `index.js` 共 280 条记录：263 个页面路由（237 个静态、26 个动态），16 个纯跳转入口，1 个布局入口。动态页面必须从真实列表记录取得参数；通配 404 页使用明确不存在的测试路径。清单 280 行与当前路由逐条匹配，无漏项。

页面路由数不等于 Vue 文件数：路由直接引用 247 个组件文件，其中 246 个在 `src/views/`，另一个是布局组件。`src/views/` 共 272 个 Vue 文件，23 个由页面继续引用，另 3 个旧平台账号/企微页面已无引用，其原入口均改为跳转 `/channels/accounts`。这 3 个文件不再另算可访问页面；跳转入口仍逐个验证。只读交叉核对见 `inventory-verification.json` 和 `view-reference-crosscheck.json`。

本轮环境先使用已登录的 `https://work.xapptool.cn/` 和固定 `hivemtk-online` 空间。本地 `8211/8204` 开工时未监听。线上公开 `version.json` 返回 `buildId=9a5363d9e-1796985440779`、`buildTime=2026-12-11T10:37:25.204Z`，与源码短提交一致；页面实际可达性仍须逐页确认。原始证据目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/user-web-ui-20261211/`，`inventory.json` 保存路径、组件、重定向、路由元数据和源码摘要，`online-version.json` 与响应头保存线上版本证据。

验收口径：每页先导航并读快照，再明确指定单个元素操作并保存结果；禁止自动遍历和循环点击。访问成功、门禁拒绝、无测试记录和仅打开弹窗均须单独记录，不计作全元素通过。真实消息发送、付款、真实扩展安装和不可逆业务动作只验证入口与取消路径，并列明未执行分支。

| 执行组 | 清单行范围 | 责任与进度 | 原始证据 |
|---|---|---|---|
| A | 1–96 | 第三、四批均已冻结，续补 7–9、14–20、21–30；第 9 行完整通过声明仍拒绝，其余缺口保留；本批已返回，未派新范围 | `worker-a/` |
| B | 97–192 | 五批已冻结至 192，含 114、137 更正、152、165 补证和 172 缺真实 ID；186 为稳定 404，其他缺口保留；本批已返回，未派新范围 | `worker-b/` |
| C | 193–280 | 第三批保留 88 行累计记录，续补 209–211、214–229 的安全交互及 193 边界更正；均未接受整页完整通过；本批已返回，残余队列未派发 | `worker-c/` |

本轮缺陷与逐页结论由主智能体根据执行证据继续更新到本节，尚未点验的页面保持未测。B 组首批核验快照为 `worker-b-returned-stage1.json`：50 行、152 条操作记录引用 152 个非空证据文件，文件核对见 `worker-b-stage1-evidence-check.json`。操作记录包含导航和读取快照，不等于 152 次点击；该数字也不代表页面完整通过。首报时第 146 行仅初访，冻结核验快照已包含续做初段，后续进度仍按执行证据更新。

续核批次：A 首报 `worker-a-returned-stage1.json` 为 1–63 行、217 条操作记录、220 个非空证据文件；B 第二批 `worker-b-returned-stage2.json` 为 147–151 行、246 条操作记录、246 个非空证据文件；C 首报 `worker-c-returned-stage1.json` 为 193–280 行、286 条操作记录、286 个非空证据文件。各批文件检查见对应 `*-evidence-check.json`，语义复核与未执行范围见 `main-reviewed-findings-stage2.json`。冻结返回范围不等于当前执行进度，动作数也不等于控件覆盖数。

A 替补返回已冻结为 `worker-a-returned-stage2.json`：原 1–63 对象逐项未变，64–96 有 241 条操作记录，公共布局有 27 条，共引用 268 个不同操作证据；全部 96 行及布局共引用 490 个不同非空证据文件，核对见 `worker-a-stage2-evidence-check.json`。33 行和布局仍全部为部分覆盖，不能把汇总文件完整当作界面完整通过。新异常的主核结论与限制见 `main-reviewed-findings-stage3.json`。

B 第三批 `worker-b-returned-stage3.json` 冻结 151–165 共 15 行、490 条累计操作记录，连同 114、137 更正共引用 495 个不同非空操作证据文件；C 第二批 `worker-c-returned-stage2.json` 冻结 193–220 共 28 行、608 条累计操作记录及 610 个不同非空动作和缺陷证据文件。两批均含旧动作，不能与前批相加或称为新增点击。文件检查见对应 `*-evidence-check.json`，语义主核见 `main-reviewed-findings-stage4.json`。B、C 的模型轮数上限均由替补接续，未新建浏览器空间，也未把轮数限制记成浏览器故障。

第五阶段仅对六份既有冻结返回作去重汇总：280 条清单中有 253 条返回记录（236 页面、16 跳转、1 布局），166–192 共 27 条尚无冻结返回，不能据此断言执行者尚未访问。逐行采用最新冻结记录及更正后共有 2123 条操作记录、2129 个不同非空动作和缺陷证据文件，已保存文件哈希；A 的独立公共布局动作另存，未加入逐行动作数。返回存在、操作数和文件数都不等于完整通过，9、102、152、165、194 的不充分结论仍被拒绝。汇总、文件核验与调度见 `main-frozen-coverage-stage5.json`、`main-stage5-validation.json`、`main-next-assignment-stage5.json`；193–220 其余安全缺口单列 `worker-c-residual-scope-stage5.json`，不因已有返回而消失。

第六阶段收到 B 第四批 `worker-b-returned-stage4.json`：152、165–180 共 17 条记录、556 条累计操作，引用 556 个不同非空动作和缺陷证据，另有 10 个补充证据文件。第 172 行因没有真实卡片 ID，动作数为 0；其余 16 条仍为部分覆盖。七份冻结返回逐行去重后有 268 条记录（251 页面、16 跳转、1 布局）、2674 条操作、2680 个不同非空动作和缺陷证据文件，均已核哈希；181–192 共 12 条尚无冻结返回。上述数量包括阻塞记录与原始未获认可的证据，不是访问、点击或整页通过数；公共布局仍另计。文件检查、语义复核及汇总见 `worker-b-stage4-evidence-check.json`、`main-stage6-semantic-check.json`、`main-reviewed-findings-stage6.json`、`main-frozen-coverage-stage6.json`。B 已继续 181–192，A 的 64–96、B 的 166–180 和 C 的旧批次残余均另存未派队列，未据此算完成。

第七阶段冻结汇总：纳入 A 第三、四批、B 第五批和 C 第三批后，11 份冻结返回逐行采用最新记录及更正，共有 280 条记录（263 页面、16 跳转、1 布局）、4280 条主动作、4284 个不同非空主动作及缺陷证据文件，已无缺少冻结记录的行。A 的 566 条索引补充观察单独保存，不加入主动作数，其中包含失败观察；公共布局的额外动作仍另计。A4 为 96 行累计 840 条动作、842 份主证据，仅 21–30 改变；B5 为 181–192 共 12 行、305 条动作；C3 为 88 行累计 1701 条动作、1703 份主证据，不能把累计数与前批相加。汇总见 `main-frozen-coverage-stage7.json`，逐批文件及旧动作前缀核验见 `worker-a-stage4-evidence-check.json`、`worker-b-stage5-evidence-check.json`、`worker-c-stage3-evidence-check.json`。B5 清单的 319 个文件均独立核对，但其自检源摘要与冻结交付不同，417 项零失败不作为绑定交付的验收结论。已派范围均已返回，残余缺口仍未派发；记录齐全不等于访问或整页通过，所有逐行完整验收仍未关闭。

第 193 行已有一次有效合成文本“智能匹配”，显示 70% 置信度、零模板和固定建议。只读源码核查发现，该路径在 dispatcher 已装配且规则置信度为 0.70 时可调用模型，失败也会回退为同样的规则结果；手动分类不会跳过此分支。现有快照没有调用追踪或费用证据，因此调用是否实际发生、是否计费均未知，不能把本轮表述为全程纯只读、无 AI 调用或零费用。原始操作保留，已要求不重复匹配或重放请求；详见 `main-objection-call-review-stage5.json`。独立“仅分类”、滚动快捷入口和本地清空历史不与该请求混为一谈。

另核对全部 16 个纯跳转入口，返回记录中的目标地址均与路由配置一致，原始快照均有目标页面稳定正文；C 组文本快照未独立携带地址，地址证据来自同一冻结记录，限制已保留。默认客服跳转仍落在缺少渠道配置的页面。见 `main-redirect-evidence-review-stage3.json`，跳转已观察到目标不等于目标页全元素通过。第 134、146、234 行的现有业务控件分别为刷新、三个时间窗与刷新、刷新，已核到相应操作与稳定内容；其有数据分支、全局布局及错误分支不据此通过。第 194 行已补可视截图并确认计数非零、图表空白，撤回完整通过声明，见 C-11；102 行分页禁用状态仍待补证。原声明审核保留在 `main-completion-claims-review-stage3.json`。

已退回的判定：第 134 行的早期刷新证据仍显示“加载中”，不能通过；续补 `134-003.txt`、`134-004.txt` 已显示加载结束的指标和空表。第 102 行仅空表和分页检查，尚不足以认定全部交互通过。第 99、115 行无真实记录参数，详情未执行。其余安全筛选、未保存表单字段和分页缺口已要求补测，不能一律归为危险动作。

第 152 行旧 `152-003.txt` 正文仍是能力矩阵，继续不予认可；补证 `152-008.txt` 的地址、面包屑及渠道能力运行诊断正文一致，19 个实际溢出说明的可见提示与完整单元格文本逐项相符。失败悬停不计通过，153 自身的筛选和管理功能不因此验收；复制 Markdown 为条件显示，当前未出现不判缺陷。第 165 行旧 `165-002.txt` 个人资料正文仍无效；新 `165-004.txt` 已稳定显示 RAG 评测、0 个评估集及 20 条失败的历史运行，`165-disabled.json` 证明 20 个“对比当前”按钮均禁用。未上传、运行评估或有效比较，不把空评估集等同于没有历史运行或质量通过。原始记录均保留。第 166 行 B-05 编辑框未打开的报告撤回，`166-049.txt` 已有正确编辑弹窗，过渡观察不能证明编辑路由故障。

A 组语义复核：登录密码明文报告撤回为预期行为，2026-12-08 的既有用户要求明确将密码与密钥改为 `type=text`，实现提交 `bd1bedaa9` 已在被测基线中；`002-06-password.json` 仅含合成输入，未提交真实凭据。默认客服 `/chat/embed/default` 缺少渠道识别码且重试仍失败，源码刻意移除了默认渠道回落，记配置阻塞及技术错误文案，不能据此判定已配置客服故障。备份恢复记录显示平台运营方权限不足及通用加载失败，符合后端权限边界，不能记为不明服务异常。个人资料经正常滚动后按钮可操作、无效保存显示必填提示，原遮挡缺陷撤回，未保存有效资料。第 9 行四个返回按钮均有操作，但只有最后一次 403 回首页补到 MQ 加载结束，前三次目标证据仍不足，完整通过判定继续拒绝。17、18 行选项及 79 次数字检查已独立核对，六项空数组相等的自检不作枚举证据，五个编辑开关状态仍缺证明；19 行手工 JSON.parse 不算页面导入通过。第 91 行“请求地址不存在”已绑定到 AI 建议路径 404，详见 A-06。审核见 `main-reviewed-findings-stage7.json`，上述原始证据保留。

本批文档验证：280 行路径与顺序、历史节未改动、22 个语义复核引用和 C 组 286 份证据哈希均通过核对，见 `main-stage2-validation.json`。全仓 Markdown 链接检查仍失败 16 处；同一检查器读取提交前 `0e84ed7ac` 的文档得到完全相同结果，本次未新增断链，不能称全仓门禁通过。比较方法、原始输出和复现命令见 `doc-links-stage2-baseline-comparison.json`、`doc-links-baseline-stage2.txt`、`doc-links-worktree-stage2.txt`；断链位于既有索引、架构说明和手册，目标为已不存在的旧扩展及旧路由路径。恢复对应文档维护时须按实际受管文件更新链接并重跑全仓检查，本轮保留阻塞证据，不改写其他任务文件。

第四阶段文档验证：280 行路径顺序及整个历史节未变，15 个语义证据文件非空并保存哈希，5 个相关源码文件与被测基线逐字相同，冻结批次计数和 152、165 错位判定已核，见 `main-stage4-validation.json`。线上版本复核仍为原构建，见 `online-version-stage4.json`；全仓链接检查输出仍与旧基线逐字相同，16 处旧断链、新增 0 处，见 `doc-links-stage4-check.json`。这些是文档与证据核验，不代表页面全元素验收。

第六阶段的文档与证据核验见 `main-stage6-validation.json`；源码边界复核只用于安排安全补测，不替代实际交互。已核实既有短链“分享”路径只读取记录并生成地址和二维码，撤回按 POST 动词一概跳过的限制，补测仅限弹窗、复制反馈及关闭，不访问或外发短链。CRM 查重扫描和 AI 建议读取也与实际合并、采纳分开；日期筛选等源码疑点仍须页面证据。详见 `main-source-followup-stage6.json`、`main-safe-boundaries-stage6.json` 及对应核验文件，未修复或部署产品。

第七阶段语义审核见 `main-reviewed-returned-batches-stage7.json`，新增问题限于下表的实际样本；210 弹窗仍有键盘替代路径，218 日期查询已有请求对照，220 字段不匹配不等于所有统计计算错误。211、223–229 的补充覆盖仍仅为未保存输入、校验、取消等安全分支；184 关闭按钮未决，Escape 关闭另有证据。文档与证据复核见 `main-stage7-validation.json`；280 行顺序及历史节保持不变，链接检查仍为 16 处旧断链、新增 0 处，见 `doc-links-stage7-check.json`，不称全仓门禁通过。本阶段仅审核既有证据与文档，没有新增页面操作、产品修复或部署。

| 问题 | 清单行与页面 | 复现、预期与实际 | 核验结果与证据（相对原始证据目录） |
|---|---|---|---|
| A-06 含斜杠会话 ID 的 AI 建议请求 404 | 91 `/customerSession/list` | 选择真实会话后提示“请求地址不存在”；AI 建议路径请求 404，同批消息及画像等请求为 200，执行者记录同一会话的 query 别名为 200、业务码 0。 | 已确认该样本路径失败；`worker-a/091-续02-select.json`、`091-续03-network-resources.json`、`091-续04-readonly-attribution.json`、`091-续10-query-alias-check.json`。前端直接把 ID 拼入单段路径；编码斜杠的对照仍 404，不把单样本外推为全部会话失败，未采纳或发送建议。 |
| A-07 全屏文案与实际状态不一致 | 92 `/dashboardScreen/list` | 点击全屏及退出全屏后，`document.fullscreenElement` 均为空，按钮仍显示“退出全屏”；预期文案随实际状态变化。 | 本次 ego 线上环境现象已确认；`worker-a/092-续02-fullscreen.json`、`092-续03-exitfullscreen.json`、`092-续04-fullscreen-state.json`。源码未等待全屏请求结果便更新标记，未同步 `fullscreenchange`；尚无请求拒绝原因，不能推断所有浏览器均失败。 |
| A-08 域名状态筛选文字被裁剪 | 96 `/domainPool` | 状态筛选实宽约 44px，截图仅剩箭头，文字点击被拦截；预期占位与选中文字可读。 | 显示问题已确认；`worker-a/096-续09-status-layout.json`、`096-续09-status-layout.png`、`096-续10-status-caret.json`。箭头仍可选择并查询，不记为整个筛选失效。 |
| A-09 工具筛选文字被裁剪 | 20 `/aiAgent/tools` | 分类、状态框均约 44px，文字区域宽 0、滚动宽 56px；预期占位及选中值可读。 | P2 显示问题；`worker-a/020-stage3-056-filter-clipping-review.json`。选择及清空仍有成功操作，只确认裁剪，不判整个筛选失效。 |
| A-10 空危机阈值错误跨行解析 | 29 `/asset-bundle/merchant/:aid` | 真实 starter-bundle 的空阈值显示为后续语气配置行，五个合法选项均未匹配；预期空值按明确规则展示。 | 当前样本已确认；`worker-a/029-stage4-002-baseline.json`、`029-stage4-009-crisis-options.json`、`029-stage4-058-reopen-reset.json`、`029-stage4-061-crisis-defect.json`。正则中的空白匹配跨越换行，与审计源码一致，不外推其他资产；未保存或热更新。 |
| B-01 邮件引导收件人入口失效 | 105 `/email/guide` | 点击“收件人列表 → 前往操作”；预期进入可用收件人管理，实际跳到 `/email/list` 并显示“404 / 页面不存在”。 | 已确认；`worker-b/105-001.txt`、`worker-b/105-002.txt`。源码 `views/email/Guide.vue` 的第二步仍指向该未注册路由。 |
| B-02 Gmail 认证指引过时 | 104 `/email/info` | 查看 Gmail 认证要求；预期给出服务商当前支持的认证要求，实际要求启用“低安全性应用”选项。 | 已确认；`worker-b/104-002.txt`。对照 [Google 官方说明](https://support.google.com/accounts/answer/6010255?hl=en)，官方摘要及获取限制见 `gmail-auth-official.json`。 |
| B-03 今日跟进服务不可用 | 114 `/followups/today` | 初访预期加载跟进待办或可信空状态，实际出现“跟进服务未装配（草稿/旅程运行时未启用），非‘没有跟进’”。 | 初访故障已确认；`worker-b/114-001.txt`。`114-002.txt` 未包含告警，不能作为“刷新后仍复现”的证据，已要求补稳定结果；不把 0 条待办当正常验收。 |
| B-04 SOV 摘要标题与品牌明细口径不清 | 137 `/geo-tools/sov-board` | 刷新后摘要固定标题“HiveMTK SOV”为 0、品牌提及为 0，明细 `hivemtk` 为 19 次、100%，且没有 OWN 标识。 | 展示事实已确认，统计错误尚待确认；`worker-b/137-003.txt`、`worker-b/137-api-sov.json`。只读 GET 为 HTTP 200、业务码 0，实际品牌行仅有 `brand/mentions`，缺少 `is_own/count`；源码摘要只取 `is_own=true` 的条目。仍须核实租户品牌与接口契约，不能仅凭名称判计算错误。 |
| B-06 活码状态筛选文字被裁剪 | 178 `/livecode` | 状态框实宽约 44px、选中文字区域宽 0，截图仅见箭头；预期占位和已选状态可读。 | P2 显示问题已确认；`worker-b/178-008.txt`、`worker-b/178-status-width.json`、`worker-b/178-status-width.png`。键盘、选项及清除仍有操作证据，不判整个筛选失效；源码未给明确宽度，与收缩现象相符，完整运行时 CSS 因果链未证实。 |
| B-07 用量趋势错误率提示显示原始小数 | 179 `/reports/llm` | 悬停 2026-12-08 数据点，提示错误率为 `0.08424703513090177`，右轴为百分数；预期该点显示 `8.42%`。 | P3 格式问题已确认；`worker-b/179-067.txt`、`worker-b/179-trend.png`。源码提示未设百分数格式，右轴却将比例乘 100；不判计算错误，不与汇总 KPI 的 7.04% 混比，未发起模型调用。 |
| B-08 消息旅程路由为 404 | 186 `/message-journey` | 独立进入目标地址，稳定显示“404 / 页面不存在”，没有旅程控件；预期显示旅程页面。 | 路由阻塞；`worker-b/186-001.txt`。不把错误壳记为页面通过。 |
| B-09 模块连接提示矛盾 | 188 `/module-market/detail/:key` | 真实 ai-agent 详情提示未连接平台，同期“我的模块”显示已连接；预期提示与状态一致。 | 提示问题已确认；`worker-b/188-005.txt`、`worker-b/189-001.txt`。审计源码无条件渲染未连接提示；未订阅、付款或安装。 |
| B-10 弱注册输入可进入下一步 | 192 `/register` | 合成用户名 `!!!` 及全小写密码可进入注册第二步；预期前端执行用户名与密码规则。 | 仅前端校验缺口；`worker-b/192-019.txt`、`worker-b/192-020.txt`。未提交注册，不推断后端接受，也不将旧提示作为邮箱或确认密码校验绕过证据。 |
| C-01 运维总览用户统计权限拒绝 | 200 `/ops-overview` | 租户管理员看到用户总数为 `-`、“用户统计加载失败”及“权限不足，该操作仅平台运营方可执行”。 | 权限拒绝与界面事实已确认；`worker-c/200-02.snapshot.txt`。保留为权限可见性问题及受限指标，不判定不明后端故障；未取得实际请求状态码。 |
| C-02、C-07 消息速率小数位过长 | 200 `/ops-overview`；235 `/system/trace` | 运维总览显示 `19.266666666666666`，健康概览显示 `14.516666666666667`、`0.13333333333333333`；预期业务指标按合理精度显示。 | 显示问题已确认；`worker-c/200-02.snapshot.txt`、`worker-c/235-02.snapshot.txt`。两页作为同类问题归并，未据此断言速率计算错误。 |
| C-03 订单草稿服务不可用 | 202 `/dashboard/drafts` | 页面明确提示“订单草稿服务暂不可用”“草稿数量尚未读取”，无法读取列表与统计；点击刷新后仍为不可用状态。 | 不可用与未装配状态已确认；`worker-c/202-02.snapshot.txt`、`worker-c/202-03.snapshot.txt`、`worker-c/202-s2-stats-get.json`。只读统计 GET 为 HTTP 200、业务码 0，但 `assembled=false/counts=null`，生产器及触发器未挂载；成功信封不代表服务可用。归属和条数选项已操作，203 详情仍无真实 ID。 |
| C-04 RAG 产品创建时间显示公元 1 年 | 210 `/system/rag-product` | 产品行创建时间显示 `1/1/1 08:05:43`；预期有效时间或无数据占位。 | 显示问题已确认；`worker-c/210-02.snapshot.txt`。源码直接用 `Date.toLocaleString` 格式化，原始记录与后端来源尚未核实。 |
| C-05 空 Pipeline 校验范围不清 | 212 `/reachPipeline/editor/:id?` 的无 ID 分支 | 空画布点击“校验”显示“校验通过”；执行者预期检查必要节点。 | 行为已确认，缺陷性质待契约核实；`worker-c/212-03.snapshot.txt`。源码仅查环并据此提示，不代表已验证可执行性；没有保存或执行空 Pipeline。 |
| C-06 短链总体统计字段不匹配 | 220 `/shortLink/stats` | 原观察列表 29 条而统计为 0；后续成功响应含 `total_access=3`、`today_access=0`、`device_type_stats`，界面却读取 `total_clicks/today_clicks/total_links/active_links/device_stats` 并回退零值或空图。 | 字段不匹配已确认；`worker-c/220-02.snapshot.txt`、`220-06.snapshot.txt`、`220-s3-api-fields-001.json`、`220-s3-029.json`。后续列表 32、33 条与原观察时间不同，分开保留，不据此判所有统计计算错误。 |
| C-08 AI 自动化率仅显示百分号 | 238 `/system/automation-hub` | 切换 30 天后其他绩效数据已变化，AI 自动化率仍仅 `%`，缺少数值。 | 显示问题已确认；`worker-c/238-02.snapshot.txt`、`worker-c/238-03.snapshot.txt`。前端读 `auto_rate`，后端输出 `automation_rate`，线上字段仍待只读补证。 |
| C-09 初始密码占位与校验矛盾 | 243 `/system/users` | 新建账号初始密码提示“留空则生成随机密码”，空提交却提示“请输入密码（至少8位）”；预期提示与校验一致。 | 已确认；`worker-c/243-02.snapshot.txt`、`worker-c/243-03.snapshot.txt`。未创建账号。 |
| C-10 线索手机号列展示内部键 | 267 `/whatsapp/lead-group-selection` | 列表和已选联系人手机号均显示 `lead:…` 内部键；预期可用号码或缺失标识。 | 显示映射问题已确认；`worker-c/267-03.snapshot.txt`。源码直接把 `Account/account` 映射为 `phone`；未发送消息，不推断真实发送结果，台账不收录完整业务标识。 |
| C-11 意图计数非零但分布图空白 | 194 `/observability-dashboard` | 意图识别计数 10590，完整可见的意图分布区域却为空；预期有图形或明确空状态、错误提示。 | 显示问题已确认；`worker-c/194-s2-full-chart-area.png`、`194-s2-001.snapshot.txt`、`194-s2-002.snapshot.txt`、`194-s2-003.snapshot.txt`。源码赋值后立即初始化条件渲染图表，存在元素尚未挂载的时序疑点，运行时根因待证；不把图形及悬浮交互记为通过。 |
| C-12 Pipeline 七种节点无法加入画布 | 212 `/reachPipeline/editor/:id?` 的无 ID 分支 | 触发器、渠道、延时、条件、A/B、AI、结束节点逐个点击及拖放后，画布仍无节点，阻塞连线与配置。 | 功能阻塞已确认；`worker-c/212-s2-seven-node-buttons.png`、`212-s2-drag-empty-canvas.png`、`212-s2-021.snapshot.txt`。`VueFlowCanvas.vue` 未把已有 drop/dragover 处理绑定到画布，节点模板也无点击创建处理；早期“新增节点”描述已纠正，未保存或执行。 |
| C-13 RAG 新建弹窗横向裁剪 | 210 `/system/rag-product` | 500px 弹窗右侧 TopP、频率惩罚等数值控件溢出，鼠标路径受遮罩影响；预期控件完整可见并可操作。 | P2 显示问题；`worker-c/210-s3-overflow.png`、`210-s3-008-blocked.json`。键盘增减另有成功证据，不判整个控件失效；未保存产品。 |
| C-14 安全审计日期筛选未生效 | 218 `/securityAudit/list` | 选择 2026-12-01 至 2026-12-11 与清空后均发送 `/api/security/audit/list?page=1&page_size=20`，HTTP200；预期查询或本地筛选使用日期。 | P2 查询问题；`worker-c/218-s3-037.json`、`218-s3-040.json`。审计源码请求及本地筛选均未用 `dateRange`；列表为空，实际有数据结果差异未测，没有触发立即审计。 |

## 2026-12-12 二次复核与逐项修复

以 `36a399188` 为修复起点，保留上表的冻结观察及历史记录。以下状态区分源码修复、局部验证和线上验收；尚未完成的页面不能据此关闭整页验收。

| 问题 | 二次复核结论与根因 | 修复与验证状态 |
|---|---|---|
| A-06 | 确认缺陷。完整会话 ID 被拼为路径段；后端已有读取 `session_id` 查询参数的别名，读取建议不触发模型或发送。 | 前端改用查询接口，保留数字 ID 回退及旧响应隔离。两条新增回归先在旧实现失败，修复后两个文件共 14 条用例通过，三个文件定向 ESLint 通过。日志在原始证据目录的同级 `a06-red.log`、`a06-final.log`。尚未部署或重新执行浏览器验收。 |
| A-07 | 确认状态同步缺陷。`dashboardScreen/List.vue` 不等待全屏请求，也未监听 `fullscreenchange`，请求拒绝和 Escape 退出均可使文案失真；原样本的拒绝原因仍未知。 | 已等待全屏请求并按实际状态更新，监听退出事件且卸载时清理。5 条组件回归通过，覆盖等待、进入/退出、拒绝、Escape 和清理；定向 ESLint 通过。日志 `ui-a07-red.log`、`main-display-review.log`。尚未部署或浏览器复验。 |
| A-08、A-09、B-06 | 确认显示缺陷。域名池、工具管理、活码的筛选没有明确宽度，冻结证据已有文字区域被压至零的测量；筛选功能并非全部失效。 | 三页已增加明确控件宽度、换行间距与窄屏整行布局。工具分页及本批关联回归共 9 文件 54 条通过，定向 ESLint 通过，日志 `main-guide-filter-review.log`；真实选择、清空和文字裁剪仍待逐元素浏览器复验。 |
| A-10 | 确认解析缺陷。`asset_bundle.go` 的阈值正则用 `\s*` 跨越换行，空阈值读入下一行语气配置；既有表单保留空值，不应擅自补默认值。 | 已限定行内空白和捕获范围。最终回归先在旧实现复现 4 个空值失败；修复后空值及 `0/2/3/4/5` 往返、9 个边界场景、既有解析与构建织布扫描测试通过，受影响 service 包 build/vet 通过。日志 `a10-red-updated.log`、`a10-green.log`、`a10-existing.log`、`a10-build.log`、`a10-vet.log`。仅本地验证，尚未部署或浏览器复验。 |
| B-01 | 确认入口和说明不符。`email/Guide.vue` 指向未注册的 `/email/list`；现有 `/email` 是撰写邮件与填写收件人，不提供所述收件人批量管理。 | 已改为真实邮件撰写入口，并按现有 SMTP 配置、收件人填写与草稿能力重写步骤。三个目标的路由及组件存在，真实路由点击回归与本批共 54 条通过，定向 ESLint 通过；未提交邮件，尚未部署或浏览器复验。 |
| B-02 | 确认指引过时。`email/Info.vue` 仍要求 Gmail 开启低安全性应用；官方已取消该方式。 | 已改为两步验证、应用专用密码及账号政策限制，附 Google 官方帮助；中英文资源与编译回归包含在本批 54 条通过记录中。外链三次只读请求分别超时或代理连接失败，HTTP 000；这是本机网络阻塞，不能宣称链接失效或已验证可达。命令、错误和网络恢复后重试条件见 `.specify/bugs/gmail-app-password/test.md`，原始证据 `ui-audit-owned-fixes/b02-link-check-20261212*.json`。未调用 SMTP，尚未部署或浏览器复验。 |
| B-03 | 确认服务装配耦合。`JourneyFollowUpForHTTP` 随订单草稿开关返回 nil，但付款回调和工具已有独立持久化跟进记录。 | 已在草稿关闭时独立装配持久化跟进 HTTP 服务，保留草稿、生产器和触发器关闭状态；存储读取错误返回固定文案的 HTTP 503，不伪造空统计。与 B-04 共 47 条 Go 回归通过，覆盖专用测试库的跨实例读取、重启保留、租户与所有者隔离；六个包 build/vet、分层门通过，日志 `b03-b04-final-go.log`。主会话完整审查并经独立复核；隔离候选 API 在草稿关闭时，`/api/followups/today`、`pending`、`overdue` 携带自有管理员的 `owner_id=1` 均为 HTTP 200、业务码 0；省略所有者均为 HTTP 400。证据 `main-isolated-api-final-read-probes.json`。空列表仅代表本轮空测试库，缺租户 HTTP 请求与候选页面尚未验证，未部署。 |
| B-04 | 确认所有权契约缺失及固定标题问题。SOV 条目未输出 `is_own`，前端摘要却只接受该标识；`mentions` 本身已有，不能把缺 `count` 当成根因。 | 已按租户配置输出所有权、品牌标题与真实提及数，大小写变体只计一次；趋势使用相同窗口的当前值减前值，未知归属保留占位。后端回归包含在上述 47 条中；主会话复验 31 条前端回归及定向 ESLint 通过，日志 `main-b04-final-review.log`，独立审查未发现 P1/P2。线上只读 GET 配置与 SOV 均 HTTP 200、业务码 0，配置品牌确为 `hivemtk`，旧 SOV 仍为 19/19、100% 且无 `is_own`；证据 `b04-c08-online-readonly.json`，不能充当候选上线证据。未部署或浏览器复验。 |
| B-07 | 确认提示格式缺陷。报表比例与百分数轴一致，提示未把错误率比例格式化；调用量应继续保留计数。 | 已仅对错误率系列增加百分比提示格式。2 条组件回归通过，覆盖 `0.0842 → 8.42%`、零、调用量及原始比例不变；定向 ESLint 通过。日志 `ui-b07-red.log`、`main-display-review.log`。尚未部署或浏览器复验。 |
| B-08 | 确认懒加载入口遗漏。模块文件、路由和管理员限制均存在，`router/index.js` 的首段映射缺少 `message-journey → messageJourney`。 | 已补映射。三条新增冷导航用例先在旧实现失败；修复后连同原深链测试共 10 条通过，定向 ESLint 通过，覆盖 query/hash、访客转登录及普通用户拒绝。日志 `b08-red.log`、`b08-green.log`；隔离候选 API 的 `/api/message-journey` 为 HTTP 200、业务码 0，证据 `main-isolated-api-final-read-probes.json`，空测试库读数不代表业务数据正确或路由页面已验收。尚未部署或浏览器复验。 |
| B-09 | 确认条件渲染缺陷。详情已读取 `platform_enabled`，但未连接提示无条件显示；该字段表示平台配置，不等于网络健康检查。 | 已按原有平台配置状态显示提示。10 条组件回归覆盖启用、禁用、缺字段、权限和读取失败，包含在本批 54 条通过记录中；定向 ESLint 通过。未订阅或付款，尚未部署或浏览器复验。 |
| B-10 | 确认前端校验缺口。第一步与最终提交未一致执行对应注册分支的用户名、密码规则，后端普通注册与新租户注册规则也有差别。 | 已按实际分支校验用户名和密码，下一步与最终提交均重验，覆盖字符、强度、字节长度和切换分支。与号码及 RAG 相关的 6 个文件共 78 条用例、8 个文件定向 ESLint 通过，日志 `ui-audit-account-rag-red.log`、`main-account-rag-review.log`。候选注册页已用 ego-browser 逐元素复验：过短用户名、三位密码均停留第一步；新商户的合规用户名及八位小写密码可进入开户登记；返回后填写租户码，同组输入按加入商户规则拒绝。快照 `candidate-register-rejected-name.snapshot.txt`、`candidate-register-rejected-short.snapshot.txt`、`candidate-register-new-tenant-step2.snapshot.txt`、`candidate-register-rejected-join.snapshot.txt`。仅验证本地表单分支，未提交注册或创建账号，尚未部署。 |
| C-01 | 确认指标数据源越过权限边界。租户用户数量应读取租户用户列表的 `total`，当前却依赖仅平台运营方可访问的 `/api/system/stats`。 | 已改用 `/api/system/users?page=1&size=1` 的租户总数，多租户页面不自动请求平台实例统计，沿用平台可见提示；单机实例状态保持原行为。相关 5 个文件 76 条用例及定向 ESLint 通过，覆盖真实零、无效值、失败、等待和权限分支，日志 `ops-metrics-red.log`、`ops-metrics-green.log`。尚未部署或浏览器复验。 |
| C-02、C-07 | 确认显示精度问题。两页速率计算可以产生长小数，渲染层未格式化；不是计数或速率算法错误。 | C-02 已按原始值求和，再分别展示最多两位小数，包含在上述 76 条通过记录中。C-07 已按当前语言格式化两处速率至最多两位小数，保留原始值、计数与单位，无效值显示占位。追踪、时间和格式工具共 37 条回归通过；主会话与短链、日期筛选合并复验为 6 文件 73 条通过，定向 ESLint 通过，日志 `c07-red.log`、`main-stats-date-review.log`。尚未部署或浏览器复验。 |
| C-03 | 归为预期配置限制，撤回“没有初始化代码”的推断。草稿持久化初始化、生产器挂载与路由均已实现，关闭模式主动返回 nil。 | 2026-12-12 只读线上 GET `/api/agent/order-drafts/stats` 为 HTTP 200、业务码 0，明确 `mode=off/store=none/assembled=false/counts=null`，生产器、触发器均 false；页面明确提示服务暂不可用及数量未读取。证据 `c03-drafts-runtime.json`、`c03-drafts-final.snapshot.txt` 位于原始目录同级。容器没有该开关或工作目录 `.env`；API 部署台账为 `60ea5999157f180947a99d9e5b3272c939416459` 且 modified=true，不由前端版本推断 API。保留禁用状态，不启用草稿或销售触发器，不以空表判无草稿。未来确需启用时须单独验证持久化模式及生产器。 |
| C-04 | 确认零时间显示缺陷。产品页直接格式化 Go 零时间，仓库已有识别该值并返回占位的时间工具。 | 已复用 `fmtTime`，不修改业务记录。零时间、非法/空时间、有效时间及参数编辑回归包含在上述 78 条通过记录中，定向 ESLint 通过。原始零时间为何产生仍无证据；尚未部署或浏览器复验。 |
| C-05、C-12 | 确认编辑器与持久化契约脱节。画布缺事件绑定和异步初值同步，校验仅查环；后端实际接受顺序 `steps`，不是当前七类任意图节点。 | 已按九类顺序步骤贯通异步加载、点击/键盘/拖入、连接、编辑与保存响应回读；校验拒绝空图、分支、环、断链、未知步骤及缺少发送步骤，保留重试/限流的零值。独立复核发现的旧保存失败污染新页面也已修复。42 条组件回归及六文件定向 ESLint 通过，日志 `main-pipeline-final.log`；接口在测试中为替身，真实页面、持久化和执行未验证，不据此宣称流程可运行。 |
| C-06 | 确认 DTO 映射缺陷。总体访问和设备分布字段读错；接口提供访问记录统计，不提供可靠的短链总量与活跃库存。 | 单链和总体弹窗已对齐 `total_access/today_access/daily_stats/device_type_stats`，明确上海时区七日窗口，展示访问、昨日及七日日均指标；完整有效明细才补零计算，缺失或矛盾数据保留未知。28 条组件回归通过，主会话组合复验 6 文件 73 条通过，定向 ESLint 通过；日志 `shortlink-stats-red.log`、`shortlink-stats-daily-red.log`、`main-stats-date-review.log`。尚未部署或浏览器复验。 |
| C-08 | 确认字段读取缺陷。后端 `automation_rate` 已乘 100，页面读不存在的 `auto_rate`。 | 已读取正确字段，保留零并为缺失和非法值显示占位。11 条组件回归通过，覆盖窗口切换、`65.43 → 65.4%`、零和非法值；定向 ESLint 通过。日志 `ui-c08-red.log`、`main-display-review.log`。线上只读 GET 七日性能指标为 HTTP 200、业务码 0，`automation_rate=0` 且不存在 `auto_rate`，证据 `b04-c08-online-readonly.json`；候选尚未部署或浏览器复验。 |
| C-09 | 确认文案矛盾。创建用户接口要求 8–64 位密码，没有随机密码流程；已有对应 i18n 占位可复用。 | 已复用 8–64 位必填密码占位。5 条真实表单组件回归覆盖中英文文案及空值、过短、过长均阻止提交，包含在本批 54 条通过记录中；定向 ESLint 通过。未创建账号，尚未部署或浏览器复验。 |
| C-10 | 确认映射缺陷。列表及跨页批量选择均把 `Account/account` 当手机号，而归档允许 `lead:` 内部键。 | 已统一优先读取明确手机号，内部键及缺失号码显示占位，保留记录身份；跨页选中的无号码记录拒绝交接。包含在上述 78 条通过记录中，定向 ESLint 通过。未发送消息，尚未部署或浏览器复验。 |
| C-11 | 确认挂载时序缺陷。快照赋值后立即获取条件渲染的图表容器，容器尚未更新时初始化返回 null，且无后续重试。 | 已等待 DOM 更新再初始化。严格容器模拟下 7 条路由图表用例通过，验证三张图实际挂载、序列、空态及释放；原漏斗回归另行通过。定向 ESLint 通过，日志 `ui-c11-red.log`、`main-display-review.log`、`main-funnel-review.log`。尚未部署，实际图形及悬浮仍需浏览器补证。 |
| C-13 | 确认布局缺陷。固定 500px 弹窗将带数值输入的滑块放在半宽列内，冻结证据已有溢出和遮罩阻断。 | 已改为视口约束弹窗、整行参数与窄屏标签布局，保留数值范围和步长。参数输入、编辑载入及重置用例包含在上述 78 条通过记录中，定向 ESLint 通过；真实裁剪、鼠标路径和窄屏仍待浏览器验证，未保存真实产品。 |
| C-14 | 确认查询链缺失。页面请求及后端两种分页路径均未消费日期；仅在当前页本地过滤不能保证总数和跨页结果正确。 | 已贯通可选 `start_date/end_date`，按业务日期的开始午夜至结束日次日午夜过滤 `started_at`；offset/keyset 的列表和总数共用条件，非法或反向日期返回 HTTP 400，日期变化和清空回首页。前端 8 条回归通过，主会话组合复验 6 文件 73 条通过；后端日期、分页、租户及缺上下文拒绝回归在专用库执行通过，三个包 build/vet、gofmt 通过。日志 `c14-go-targeted.log`、`c14-go-build-vet.log`、`main-stats-date-review.log`。未触发真实审计；实际页面/API 实例与发布验证仍待执行。 |

### 候选验证边界与集成阻断（2026-12-12）

本节只记录本轮候选，以下失败不改变冻结问题表及历史路由的状态。证据统一位于 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/`；`.specify/bugs/` 为被忽略的本地复核报告，不视为已提交交付。

已完成源码修复的各项仍须按上表区分组件、存储与真实页面验证。C-03 是关闭配置下的预期限制，保持禁用。注册页的浏览器验证只访问两个公开只读接口，其他请求由临时代理拒绝；没有进行完整注册、真实发送、模型调用或付款。浏览器禁止读取认证 Cookie，未绕过该限制；其余需要登录的候选页面仍未验证。真实候选 API 已在独立容器、临时数据库中执行验收，专用测试管理员及合成 CRM 记录均只写入该空库，没有复制业务账号或渠道凭证。固定本地空间已 `finish()`，本轮 Vite 与只读代理已停止，8211/8219 无监听。

| 阻断项 | 已证实的范围与归属 | 解除条件 |
|---|---|---|
| 对外错误原文门 | `make audit` 在错误回显门退出 2；原门单独退出 1，新增点为 10、陈旧为 0。十个控制器和检查判据与起点 `36a399188` 字节一致，另一任务树 `fix/four-agent-journeys` 已有相关在途修改。证据 `main-final-audit.log`、`error-leak-main-readonly-review-20261212.md`。 | 由该任务树负责人完成固定安全响应与码值回归，提供已验证提交；集成后运行原门，新增和陈旧均须为零。保留现有补偿、权限及 HTTP/业务码。 |
| 后台任务登记与可调参数门 | 起点已有 `kb_stale_processing_sweep` 登记缺项及七个参数候选；源代码的实际扇出存在，不能据登记失败推断跨租户执行。上述任务树也在收口登记和完整参数消费链。 | 等待该负责人验收并提交完整依赖，集成后复跑 `check-tenant-ctx-writes.py`、`check-hardcode-tunable.py`，不复制其未提交内容。 |
| 文档及环境配置门 | 起点已有 16 处失效链接、六个环境键未文档化，以及 `docs/design/customer-profile-agent.md:75` 的三个替换字符。起点和候选的对应失败集合已复现，未发现这些文档的在途修改。 | 由相应文档与功能维护任务分别修正真实目标、配置口径及损坏原文，再通过离线链接、环境覆盖和编码原门；本轮不扩大为全仓文档修复。 |
| 相邻仓输入（已解除） | 初次端口门因本任务树缺少相邻扩展输入退出 1。现已在工作树父目录建立指向既有 `hivemtk-bridge`、`hivemtk-platform` 仓库的符号链接，候选完整运行原脚本退出 0，错误为 0、提示为 3；桥接 8204、平台 8205 均与候选配置一致。证据 `main-candidate-ports-final.log`。 | 未修改相邻仓源码或判据。三条提示建议新增说明性注释，与当前源码规则不符，保持现状；复现该结果须保留实际相邻仓输入。 |
| i18n 孤儿门 | 本轮邮件指南及密码文案替换产生的九个孤儿已在九种语言中逐文件移除，提交 `96a5ec5b2`。主会话确认仅删除对应 81 个资源条目，其余值不变；七文件 48 条回归、严格提取检查通过，缺失为 0。原孤儿门仍退出 1，但完整集合与起点的 22 项完全一致，本轮新增集合为空。证据 `main-i18n-final-targeted.log`、`main-i18n-final-strict.log`、`main-i18n-final-coverage.log`、`i18n-nine-orphans-fix-lm04tggu/orphan-set-comparison.stdout.log`。 | 本轮引入部分已闭环；原有 22 项交相应资源维护任务处理，原门失败不得标为通过。 |
| 前端完整检查（已通过） | 两份线索测试已补路由替身，保留原断言并消除十二个未处理拒绝；扩展下载页已改用应用自有端点常量，解除私有源码导入。最终 `npm run test -- --maxWorkers=1` 为 195 文件、1807 条用例通过、零未处理异常；`npm run lint:check` 为零错误、两条既有警告；`npm run build` 退出 0。完整检查前后的受跟踪输入哈希不变。证据 `main-web-stable-final-test.log`、`main-web-stable-final-lint.log`、`main-web-stable-final-build.log`、`main-web-stable-final-results.json`。 | 两条未使用符号警告对应文件与起点字节一致；构建的 `.env.production` 提示也存在于起点，Vite 生产构建成功。6496 项 unused 提示是仅提取 Vue 字面量的扫描结果按八种非基准语言累加，即 `(3032-2220)×8`，不覆盖 JS 与动态键，不能当成真实孤儿集合删资源；严格提取缺失为 0，与上行 22 项孤儿门分别记录。归因 `main-web-final-warning-attribution.json`。这组检查不替代真实页面验收。 |
| Go 完整测试与构建（已通过） | 专用 8217 测试库的 `make test-go` 退出 0，167 条包级通过记录包含一次认证前置检查；资源协调后串行运行 `make vet` 与全仓 `go build ./...`，均退出 0。重任务使用 `GOMAXPROCS=2`、包并行 1，未与其他 Go 重任务重叠。证据 `main-final-go-tests.log`、`main-go-final-vet.log`、`main-go-final-build.log`、`main-go-final-vet-build-results.json`。 | 结果覆盖当前候选源码，不替代 API 实例和浏览器验收；仅文档变化可复用本次源码检查结果。 |
| Go lint 门 | 候选 `make lint` 退出 2，诊断为 19 项 gofmt、一项 govet 和十二项 unused。涉及文件及实际规则、工具链配置均与起点字节一致，且不属于本轮改动的 Go 文件。进一步在 `36a399188` 的独立只读快照完整运行同一命令，退出 2，32 条诊断的路径、位置、内容及类别与候选完全一致。证据 `main-final-go-lint.log`、`main-accepted-go-lint.log`、`main-go-lint-attribution.json`。 | 交既有格式与符号维护任务修正后，在候选组合重跑原门；不删除未确认符号、不接管其他会话文件，也不添加豁免。当前门保持失败。 |
| API 实例验收（未通过） | 已使用候选 Linux 二进制、任务专用 PostgreSQL 和随机管理员运行原 `scripts/api_verify_full.py api`；1205 个盘点输入及脚本哈希未变。首次因本轮漏配 `FIELD_ENCRYPTION_KEY` 停在 v3.28.0，补入专用随机密钥并确认完整迁移后重跑：2099/2129 项通过、30 项失败，外部 AI 检查跳过一项，脚本退出 1。两次原始日志均保留，不将首次缺表归为产品缺陷。证据 `main-isolated-api-migrated-full.log`、`main-isolated-api-migrated-full-result.json`、`main-isolated-api-verification-attribution.json`。 | 下表逐项分组保留失败；补齐受控夹具及相应接口契约后重跑原验收，不改原脚本换取通过。仍须完成登录后的候选页面验收。 |
| API 隔离及资源收口 | PostgreSQL 使用 `network=none`，API 和验证器共享其网络空间，只有回环接口、没有默认路由或宿主机端口映射；实际外连返回网络不可达。数据库角色非超级用户、无建库建角色权限，数据库及管理员身份已核验。证据 `main-isolated-api-fixture-preflight.log`。合成 CRM 清理报告为 customers=3、entities=3、remaining=0。 | 本轮 API、PostgreSQL 已暂停，临时库数据保留，容器、未使用网络及私有凭证文件均未删除；六份凭证相关文件权限为 0600。证据 `main-isolated-api-resource-closeout.json`。恢复须先恢复数据库，再恢复 API；删除资源须取得用户明确批准，不改共享容器配置。 |
| Graphify 维护 | 已按要求运行实际 Python 3.10 的 `_rebuild_code(Path('.'))`；约 54 分钟后仍在 `suggest_questions → nx.betweenness_centrality` 的全图精确计算，停止本轮自有进程，未生成完整报告。证据 `ui-repairs-graphify-python310.log`、`graphify-rebuild-sample.txt`。 | 图工具维护者解决大图全量中心性计算耗时后重建；本轮不修改已安装库，不声称图已更新。 |

API 的 30 项失败按原检查编号完整归档于 `main-isolated-api-verification-attribution.json`，不是 30 个已确认产品缺陷：

| 分组 | 数量 | 证据、归因与恢复条件 |
|---|---|---|
| 专用认证夹具 | 8 | 七个公共聊天 GET 要求渠道识别码，ego 资产 GET 要求 runner token；通用管理员 JWT 不满足协议。补专用隔离夹具后复验，不削弱权限。 |
| 关闭配置与模式限制 | 8 | 两个租户推理配置要求 SaaS 模式；两个草稿接口、三个报价接口保持当前关闭状态；资产积分要求平台集成。分别使用相应配置的受控验收环境，当前 C-03 保持关闭。 |
| 平台依赖不可达 | 8 | 平台代理均为 HTTP 502；任务网络无外部路由，也未复制平台凭证。需要受控本地平台夹具，不接生产平台换取通过。 |
| 完整健康检查 | 1 | `/health` 的数据库和迁移均为正常，模型与嵌入依赖按本轮隔离条件不可达，Redis 未配置，返回 HTTP 503。补受控本地依赖后复验，不启用真实外部模型。 |
| 集成分类查询 | 1 | 完整迁移后 `/api/integrations/categories` 仍为 HTTP 500；实际列为 `built_in`，仓储查询 `is_built_in`，SQLSTATE 42703。由集成模块维护任务对齐查询与模型，再在完整迁移空库复验。 |
| 商务缺记录错误映射 | 2 | 空库没有相应成员和操作记录；两个操作读取返回 `ErrCommerceNotFound`，控制器默认映射成 HTTP 503。由商务模块维护任务补齐缺记录与无权限响应契约及回归，不把缺少夹具等同于外部执行失败。 |
| 短链非 JSON 契约 | 1 | 公共密码表单 POST 复用跳转处理器，不存在的短链按实现返回文本 HTTP 404；通用探测要求 JSON，不能由此断言匿名写入成功。验收脚本维护任务须按实际公开表单契约补验证。 |
| 必填校验语言断言 | 1 | 空会话标签请求正确返回 HTTP 400、`INVALID_PARAM_1001` 及中文必填提示；脚本另要求英文 `required` 子串。由验收脚本维护任务核对本地化契约，原失败保持记录。 |

归因所涉十四份源码与冻结起点字节一致，证据 `main-isolated-api-source-attribution.json`；没有重放冻结 API 实例，不能声称其运行失败集合相同。完整迁移后的服务日志还记录了七份未改动查询源码的字段或表不匹配，涉及渠道概览、AI 与销售看板、仪表板、帮助中心、邮件查询和上述集成分类；原始 SQL 诊断、源码哈希及维护复验条件一并保存在归因文件中，HTTP 回退成功不证明统计正确。本轮按用户“只继续在途工作”的要求登记阻断，不扩展为这些模块的新修复任务。

上述原门与 baseline 均未放宽。候选尚不具备集成或发布条件，保留在任务分支；恢复条件是依赖任务提供已验收提交、受控夹具补齐后重跑受影响的原门与 API 验收，再完成候选页面验收。

### 后续候选修复进度（2026-12-12）

本节追加后续提交和验证结果，前述冻结观察、原始失败及下方 280 条历史路由保持原文。当前代码候选为 `fix/ui-audit-repairs` 的 `7bbf8f7b7`，尚未集成、推送或部署。

| 批次 | 提交与验证结果 | 验收边界 |
|---|---|---|
| 文档门 | `fa31fd1dd` 修复 16 处断链、六个环境键说明和三个替换字符；环境覆盖及编码门退出 0。补入稳定验收说明后，索引口径 Markdown 检查为 391 文件、断链 0。 | 编码门保留 `node_modules` 目录符号链接的不可读提示，该路径未纳入提交。 |
| API 验收器 | `67f51f59b` 按专用凭证、短链纯文本拒绝、稳定错误码修正判断，补齐 CRM 缺文件和未知字典域验收；53 项纯 Python 回归通过，编译和差异检查通过。 | 未改变产品权限、关闭开关或健康判断；真实 API 矩阵尚未重跑，原 2099/2129 与 30 个失败继续保留。 |
| 前端资源与入口 | `f0c473641` 保留版本来源词条并改用显式映射，删除已核实孤儿资源，恢复 CRM 新建入口，拒绝未实现的自动清理参数并保存人工清单；定向 41 项测试和 ESLint 通过，i18n 孤儿为 0。 | 未运行旧批量 UI 脚本，未执行自动删除；登录后页面仍待 ego-browser 逐元素验收。 |
| Go 静态诊断 | `26d629336` 修复本任务认领的 31 项诊断，并补桥接失败回调回归；相关 service、geo/service 定向测试通过。原完整 lint 仅余 `controller/feishu_account.go:94` 一项 gofmt。 | lint 整体仍退出 1；该文件属于其他会话在途修改，未复制或覆盖。 |
| 统计仓储 | `7bbf8f7b7` 修复 AI 绩效、渠道概览、销售驾驶舱、仪表板、帮助中心和 SMTP 查询，增加六份租户隔离及错误传播回归；专用 8217 PostgreSQL 的 `TestRemainingStatDrift_` 通过。 | 集成分类仍由另一会话认领；空库回归通过不等于线上统计或完整页面验收。 |
| 当前组合前端 | 在 `7bbf8f7b7` 执行完整 Vitest，197 文件、1846 用例通过；`npm run lint:check` 和 `npm run build` 均退出 0。 | 构建仍提示既有 `.env` 的 `NODE_ENV=production` 配置警告；此结果不含浏览器页面点验。 |

完整前端与静态检查日志保存在 `/Users/xiaofang/.local/share/opencode/shell/e2829727dc6829f53a819616ba717e082f2970f1/`：前端测试 `sh_26974da3e0017Uojg1B7IvISx2.out`、ESLint `sh_269793fce00100onbiFFpqmbNF.out`、构建 `sh_269793fcf001KUDxQKHcJ2WIor.out`、Go lint `sh_269630152001nB0mI530X4MtuY.out`。API 原始失败及验收器测试日志仍保留在前述临时证据目录。

当前分层扫描 1922 份生产 Go 文件，零跨层违规；架构门仍因路由内联处理器及十处控制器错误回显失败，相关文件由 `four-agent-journey-fixes` 认领，尚无已验收提交交接。旧候选的 Go 全量测试、vet、build 不作为当前组合的新鲜证明；当前组合仍须在共享 Go 重任务槽空闲后串行完成必要检查。规定 Graphify 重建命令在默认 Python 下缺少模块；既有 Python 3.10 可加载模块，但先前完整重建中断于 `graphify/analyze.py:358` 的全图精确介数中心性计算。未改用近似算法或修改第三方库，刷新报告仍未生成。

B-02 的实际 Gmail 帮助地址于 UTC 09:35:40 再次只读 GET，连接约 8 秒后超时、HTTP 000，未取得重定向或标题；证据 `ui-audit-owned-fixes/b02-link-retry-20261212T093540Z.json`。这是网络阻塞，外链可达性仍未验证，未调用 SMTP 或更改代理。

候选仍不具备集成或发布条件。C-03 保持关闭；隔离 API 与 PostgreSQL 继续暂停保留，未删除资源。后续须接收其他会话已验证提交，补齐依赖证据，重跑真实 API 并完成登录后候选页面的逐元素验收。

### 销售驾驶舱错误通道补充验收（2026-12-12）

后续复核发现 `7bbf8f7b7` 已修正的 SOP 查询仍经兼容计数入口丢弃错误，同端点四个列表也会将查询失败转换为空列表。以 `422e4361c` 为测试起点先复现 HTTP200 零统计，再让四个计数和四个列表保留错误；任一查询失败立即停止聚合，控制器返回固定安全的 HTTP500、`INTERNAL_ERROR_6002` 和空 payload。真实空库仍成功返回零与空数组，既有成功字段、窗口和租户隔离保持。

专用 8217 测试库的 repository/service/controller 定向回归包含 9 项顶层测试及 8 个逐查询故障子测试，共 17 条通过事件，失败 0、跳过 0；控制器取消用例先证明同一数据库和控制器能够 HTTP200，再取消请求验证 HTTP500。当前生产输入完整 `go build -p 1 ./...`、`go vet -p 1 ./...` 退出 0，分层扫描零违规。完整 lint 仍退出 1，仅其他会话认领的 `feishu_account.go:94` 一项 gofmt，未扩大为整体门禁通过。

证据沿用前述临时目录：`sales-cockpit-errors-red.log`、`sales-cockpit-errors-final-green.log`、`sales-cockpit-full-build.log`、`sales-cockpit-full-vet.log`、`sales-cockpit-full-lint.log`。本批没有真实 API 重放或浏览器点验；完整 Go 测试、其他会话已验收交接以及 API/登录后页面验收仍未完成，不集成、推送或发布。

### 当前静态门补充核验（2026-12-12）

销售驾驶舱修复已提交为 `d11713c13`。在该输入上，原 `make audit` 仍退出 2，先通过环境 example、第三方清单、1305 个前端调用的严格契约检查及错误门 13 项自测，再被既有十处原始错误回显阻断。随后单独执行其余 36 项静态检查，34 项通过、2 项失败；逐项结果补充失败范围，不替代原 `make audit`，也不表示整体验收通过。证据为前述临时目录下的 `ui-audit-d11713c13-make-audit.log`、`ui-audit-d11713c13-static-summary.json` 和 `ui-audit-d11713c13-static-tail-summary.json`。

| 仍失败的静态门 | 复现与归属证据 | 解除条件 |
|---|---|---|
| 后台任务租户登记 | `python3 scripts/check-tenant-ctx-writes.py` 退出 1：`kb_stale_processing_sweep` 未登记，位置 `internal/pkg/cron/kb_document_recovery_cron.go:31`。任务源码和登记表在冻结起点 `36a399188`、修复前 `422e4361c` 与当前 `d11713c13` 的 blob 均相同。 | 由维护任务核对实际扇出，提交明确的 fanout 锚点或 tenant-free 理由，再复跑原门；不能仅凭登记失败推断运行时跨租户。登记表在另一工作树已有未提交修改，等待已验证交接。 |
| 可调参数候选 | `python3 scripts/check-hardcode-tunable.py` 退出 1，七项为 `DuplicateBridgeOutboundFailureWindow`、`AIReplyRecoveryDefaultMaxAttempts`、`VisitorIngressOutboxDefaultMaxAttempts`、`InboxAnalysisWindow`、`JourneyMinWindowHours`、`JourneyMaxWindowHours`、`JourneyDefaultHours`。涉及五份源码及参数基线在上述三个提交的 blob 均相同。 | 由相应维护任务验证参数消费链和默认值后提供已验收提交，再复跑原门；不以批量刷新基线消除失败。另一工作树仅在相关的 `repository/delayed_outbound_repo.go`、`service/message_journey.go` 有未提交修改，其余相关源码和参数基线未观察到该树在途改动。 |

逐文件 blob、历史提交及另一工作树状态保存在 `ui-audit-d11713c13-static-attribution.json`；两项完整失败日志为 `ui-audit-d11713c13-static-tenant-jobs.log`、`ui-audit-d11713c13-static-tunable-constants.log`。本次没有修改上述源码、登记表或判据。当前完整 Go 测试已启动，结果待后台完成通知；真实 API 与登录后页面仍待验收，不集成、推送或发布。

### 完整 Go 测试结果补记（2026-12-12）

代码提交 `d11713c13` 的测试库认证预检及完整 `go test -json ./... -count=1 -p 1 -timeout 1800s` 均退出 0。测试事件为通过 24046、失败 0、跳过 142；包结果为通过 166、跳过 34，后者全部明确标记 `[no test files]`，不是未执行的测试函数。已逐项复核全部跳过记录，没有未归类项。记录时的 `7cdcb3259` 相对被测代码只改动本台账，未改变测试源码输入。

测试使用专用 `127.0.0.1:8217`、`user_db_test`，凭证从健康测试容器注入且未打印；以 `GOMAXPROCS=2`、`GOTOOLCHAIN=go1.27.4` 经既有资源预算脚本串行执行，保留测试模式和企微出站禁用配置。测试库认证成功不代表以下额外依赖已具备，也不把跳过计为通过。

| 跳过原因 | 测试事件数 |
|---|---:|
| 未启用 ego E2E | 1 |
| 本地推理栈未运行 | 6 |
| 未指定 FA12 合成 PostgreSQL 的专用 DSN | 80 |
| 未设置旧 PostgreSQL 环境键 `PG_PASSWORD` | 3 |
| 参数中心 LLM/embedding 集成默认跳过 | 11 |
| 未显式启用真实模型 | 1 |
| 专用 Redis 未配置或不可用 | 21 |
| GEO 真实模型 opt-in 分支 | 12 |
| 路由表导出工具未指定输出 | 2 |
| 独立 API 未运行 | 2 |
| ingress 未装配 | 1 |
| 需要真实浏览器 | 1 |
| 未设置运行库凭证 `POSTGRES_PASSWORD` | 1 |
| 合计 | 142 |

GEO 的 12 项包含 4 个有意验证 opt-in 门控的契约子测试和 8 个真实 API 用例，不能全部视为缺失验证。FA12 的 80 项要求专门授权的合成 DSN，未借用业务库或替换现有测试库配置来启用；其余真实模型、浏览器及额外基础设施条件也未为消除跳过而开启。

原始结果、摘要和逐项跳过原因位于前述临时目录的 `ui-audit-d11713c13-go-auth.log`、`ui-audit-d11713c13-go-full-test.log`、`ui-audit-d11713c13-go-full-test-summary.json`、`ui-audit-d11713c13-go-skip-review.json`。本次仅补记已完成测试；此前 lint、AUD-05、后台任务登记和七项参数候选的失败仍有效，其他会话交接、真实 API 与登录后页面验收仍未完成。整体审计未通过，不集成、推送或发布。

### 二次审核与短链日期补充修复（2026-12-12）

已将已验收主干 `e2f4b953e` 合入任务分支，组合提交为 `519feb64c`；没有冲突，完整 Go build、vet 均退出 0。前端源码、依赖锁和共享 packages 与已验证的 `7bbf8f7b7` 相同，复用前述 197 文件、1846 用例及 lint/build 结果。规范轴只读复审未发现新增实质违规，其结论不覆盖随后合入的主干提交；需求轴复审发现 C06 仍存在数据库到 DTO 的日期转换缺口。

在真实专用 PostgreSQL 上先执行新增回归：单链与总体的访问计数正确，但 `daily_stats.date` 均为空，两项断言失败。根因是 `DATE(access_time)` 经驱动扫描到 map 后不是服务所断言的字符串，前端会丢弃这些日期，导致趋势缺失、昨日和日均未知。修复仅将两个仓储查询的日期输出格式固定为 `YYYY-MM-DD` 文本，保留原业务日分组、窗口筛选、计数和租户条件；没有修改表结构或服务错误处理。

新增真实数据库到服务 DTO 回归覆盖单链隔离、跨链汇总、上海午夜分桶及窗口外记录排除。随后 `go test -p 1 ./internal/service/cards ./internal/repository -run ShortLink -count=1 -json -timeout 15m` 退出 0，通过事件 122、失败 0、跳过 0；相关两包 build、vet、两文件 gofmt 和分层检查通过。独立只读复核未发现补丁实质问题。证据为前述临时目录下的 `shortlink-stats-dates-red.log`、`shortlink-stats-dates-green-{test,build,vet}.log` 和 `shortlink-stats-dates-green.json`；组合全量日志为 `ui-audit-519feb64c-combined-{build,vet}-retry.log`。

组合原始 `make audit` 仍退出 2，由既有十处错误回显阻断；其他会话的格式、路由、任务登记及参数修复仍未交接，不取用其未提交内容。Graphify 规定命令再次因默认 Python 缺少模块退出 1，报告未刷新。本段验证不代表 HTTP、浏览器或线上验收通过；仍须重建隔离 API、完成候选页面验收及全部必要门禁，之后才可集成和发布。

### 查重分页、SC001夹具与清理验收补充（2026-12-12）

本轮在 `e49eddd0fcb51b2de4a56e60d7ddee96fc568254` 工作树上继续验证，未修改冻结审计内容及历史路由。查重分页回归使用真实专用 PostgreSQL `127.0.0.1:8217/user_db_test`：旧页长 500 的 RED 复现为全账号 206 条客户只返回 1 个候选，遗漏索引 0 与 204 的跨页配对；受限账号路径及 MaxCustomers 边界用例同时通过。将服务内部页长统一为两个仓储均支持的 200 后，定向真实数据库测试 7 项通过、失败 0、跳过 0，相关包 build 退出 0；证据为 `customer-dedupe-pagination-red.{log,json}`、`customer-dedupe-pagination-green-{test,build,vet}.log` 和 `customer-dedupe-pagination-green.json`。同批 vet 没有形成源码结果：资源保护器因另一会话的 `go build ./...` 直接阻断，日志明确为 `BLOCK heavy go command while other sessions build`，不得记为通过，需待重任务槽空闲后串行重跑。

SC001 夹具已将 N01/N03/N04/N05 的非同名名称标记拆开，保留 N02 同名挑战、100 对、50/50 标签、评分器、review 计分、85 名称阈值和 95% 门槛。旧实现语义回归先 90 项失败，修正后 54 项 Python 回归通过；异步客户审计清理修正及新增等待/残留/超时测试后，验收器共 61 项通过、失败 0，证据为 `sc001-cleanup-race-green.{log,json}`。另以临时 PostgreSQL 表验证了单复数 customer resource、审计下界、客户 ID 和显式审计 ID 的精确清理范围：7 行中仅删 3 行，越界行保留，公共审计表未改，证据为 `sc001-cleanup-postgres-scope.log`。这些是离线/临时表和验收器证据；候选 API 尚未用新源码重建，SC001 仍不得记为运行时通过。上一轮隔离库留下的 200 条 `resource=customers/module=customers/action=update` 审计行保留未作宽删。

候选 `e49eddd0f` 的完整 Go 执行未完成：资源总时限 1800 秒后退出 143，日志统计 23995 个测试事件通过、13 个失败、142 个跳过，160 个包通过、2 个包失败、33 个无测试文件包；最后停在 `websocket.TestD15_PendingSinceMergesRemote` 未收到结束事件。失败涉及 RAG 观测断言和 service 恢复/欢迎流程时区行为，当前只完成归因假设，尚未以统一时区定向复验；跳过和失败均不计通过。证据为 `ui-audit-e49eddd0f-go-full-test.log`、`ui-audit-e49eddd0f-go-interrupted-summary.json`。

隔离 API、verifier、PostgreSQL 和旧 API 均继续暂停保留；PostgreSQL tmpfs 未停止或删除，资源关闭记录保留在 `ui-audit-api-runtime-e49eddd0f/resource-closeout.json`。当前 API/CRM/健康、其他会话门禁和浏览器页面验收仍未解除，因此没有集成、推送或发布。

### 当前候选运行时复验（2026-12-13）

查重分页与验收器修复提交为 `d9ca88bd423abf034d0a096c3d9c70165684b5ce`。对 `internal/service`、`internal/repository`、`internal/service/cards` 的定向 vet 已退出 0；将测试进程 `TZ` 与专用测试 DSN 都固定为 `Asia/Shanghai` 后，查重、权限、恢复、欢迎流程、RAG 观测及此前未结束的 WebSocket 用例共 27 个通过事件，失败 0、跳过 0。原 UTC 失败日志保留，此次定向结果不能替代完整回归。Linux arm64 API 构建退出 0，二进制 SHA256 为 `74a92c86ed030b1f2f1835a5d8ae42fc087b3d1f56de815c95ea2a9fbccbae59`。证据为前述临时目录的 `ui-audit-d9ca88bd4-validation.json` 及其中关联日志；当前完整 `go test -json ./... -count=1 -p 1 -timeout 1800s` 已启动，尚未取得结束结果，不计通过。

新版本源码、二进制与隔离配置分别保存在 `ui-audit-api-runtime-d9ca88bd4/`。旧暂停 API 仍占用内部 8205 socket，首次新实例因此退出 2，原日志和实例保留；实际复验实例改用内部 8206，verifier 显式覆盖 `HIVEMTK_BASE=http://127.0.0.1:8206`，数据库仍为无外网、无宿主机映射的 `ui_audit_api_c009bc6c:8217`。顺序执行 `api`、`crm`、`sc001`，未开启真实模型、平台或关闭的业务开关。

API 矩阵退出 1，2113/2133 通过，20 条失败的完整路由、状态码及错误文本与上一候选相同：

| 未通过范围 | 数量 | 解除条件 |
|---|---:|---|
| 集成分类字段漂移 | 1 | 接收负责人已验证的仓储修复后，复验分类接口。 |
| 单租户 embedding/rerank 配置拒绝 | 2 | 保留实际部署模式，按配置契约完成对应验收，不将拒绝计为业务通过。 |
| 订单草稿关闭 | 2 | 在已授权且具备相应配置的环境完成业务路径验收。 |
| 平台依赖不可用 | 8 | 平台依赖就绪后验证真实返回。 |
| 报价阶段关闭 | 3 | 在已授权且启用相应阶段的环境完成业务路径验收。 |
| 平台积分关闭 | 1 | 平台依赖和配置就绪后复验。 |
| 商务错误映射 | 2 | 接收负责人已验证的错误映射修复后复验。 |
| 健康降级 | 1 | 模型及必要依赖就绪，重新核对健康状态。 |

CRM 命令退出 0、78/78，但 API 和 CRM 都明确记录 C16 外部 AI 画像降级，因此不记为完整 AI 验收通过。`/health` 返回 HTTP503，数据库和迁移正常，embedding/inference down、Redis not_configured。启动与请求日志中五条重复索引警告与上一候选相同，另外两条错误均对应上述集成分类缺少 `is_built_in` 字段及其 HTTP500，不另算新故障。证据为该目录的 `api-matrix.log`、`crm.log`、`failure-attribution.json`、`preflight-p8206.log` 和 `startup-diagnostics.json`；原矩阵摘要漏收中文降级行，归因文件保留了原始降级文本，不能将空数组当作无降级。

SC001 退出 0，408/408；100 对准确率 95/100，TP50、FP5、TN45、FN0，达到原 95% 门槛。5 个误报全部为保留的 N02 同名负例，均进入 review；auto 的 45 对精度 100%，review 为 5/10。全部标签、review 计分和门槛未改，不宣称误报已消除。运行器报告本轮 200 个客户及审计均零残留；随后独立 SQL 按精确 ID 复查再次确认客户 0、审计 0，同时确认上一轮 200 条审计记录仍保留。证据为 `sc001.log`、`sc001-summary.json`、`sc001-analysis.json`、`sc001-cleanup-postcheck.log` 和本轮冻结 `evidence/`；旧 40% 失败样本及日志未覆盖。

复验后按 API → verifier → PostgreSQL 顺序暂停保留当前资源，tmpfs PostgreSQL 未停止或删除，状态见 `resource-closeout.json`。完整 Go 结果、其他负责人已验证交接、原静态门、候选页面和线上整轮验收仍未闭环；未集成、推送或发布。

### 完整 Go 结果与去重反馈复验（2026-12-13）

后端候选 `d9ca88bd423abf034d0a096c3d9c70165684b5ce` 的完整 Go 回归已退出 0：24057 个测试通过事件、失败 0、跳过 142；166 个包通过，34 个包无测试文件。测试进程与专用 DSN 均使用 `Asia/Shanghai`，原 UTC 失败和时限中断日志继续保留。142 个跳过名称与 `d11713c13` 相同；其中 `TestAIAgent_AssetBundleBinding`、`TestAIAgent_FullChain` 的原因已从 API 未运行变为缺少 `TEST_ADMIN_USERNAME`、`TEST_ADMIN_PASSWORD` 导致登录必填校验失败，归为“集成测试登录凭证未设置”，不沿用旧原因。其余原因仅耗时差异；跳过不计通过。证据为前述临时目录的 `ui-audit-d9ca88bd4-full-test.log`、`ui-audit-d9ca88bd4-full-test-summary.json`、`ui-audit-d9ca88bd4-skip-review.json`、`ui-audit-d9ca88bd4-skip-review-classified.json`；发现两条原因变化的原比较失败记录保留。

候选页面逐元素验证客户新增、输入与取消，取消没有发出创建请求。去重扫描成功且无候选后仍显示开始指引，根因为结果表的固定空态文案。修复仅增加初始、扫描中、完成、失败四种请求反馈及九语局部消息函数，保留请求参数、候选内容、人工复核禁用合并和原合并流程。新增真实组件回归先取得 11 失败、1 通过的有效 RED，修复后新增 12 项与既有客户新增入口 4 项共 16 项通过；首次测试误纳入第二张审计表的选择器错误已在产品修复前纠正，两份原始 RED 均保留。

修改后的完整前端检查均退出 0：198 个文件、1858 项测试通过，完整 ESLint 和构建通过。产物 buildId 为 `4ed1a7a4b-1797122743781`，index SHA256 为 `6ce5bbb9710c31df3ead4120d292b9b8e6672e5c5c4741bd0f820fd0190da934`；`ui-audit-dedupe-feedback-full-validation.json` 绑定三个改动文件的源码哈希、命令、日志及产物。构建时提交号仍为修复前 HEAD，不能仅凭 buildId 判断源码；以该 manifest 的文件哈希核对修复输入。

新产物使用真实隔离 API，在固定 `hivemtk-local` 空间逐元素验证：中文从“点击「扫描重复」开始”变为“未发现重复候选”；切换英文后已完成状态同步为 “No duplicate candidates found”；英文重新加载后显示开始提示，再次扫描返回实际 XHR HTTP200、code=0、list_count=0，完成提示正确，最后恢复中文。证据为 `ui-audit-dedupe-fixed-initial-zh.txt`、`ui-audit-dedupe-fixed-completed-zh.txt`、`ui-audit-dedupe-fixed-completed-en.txt`、`ui-audit-dedupe-fixed-initial-en.txt`、`ui-audit-dedupe-fixed-scan-en.txt`、`ui-audit-dedupe-fixed-restored-zh.txt`。中文首次扫描的 fetch 观察器未捕获 Axios XHR，不将其空数组当作网络证据。其余七语及请求中、失败重试、候选禁用合并由组件回归覆盖，未宣称全部已在浏览器验证。

此阶段为页面复验恢复了本任务隔离 API、verifier 和 tmpfs PostgreSQL，并启动自有回环转发 8204 与 Vite preview 8211；浏览器结束后须收口页面、停止自有转发和 preview，再按 API → verifier → PostgreSQL 暂停保留，不能停止或移除 tmpfs PostgreSQL。Graphify 规定命令仍因当前 Python 缺少模块失败，未刷新图谱。完整 Go 和前端成功不解除 API 二十项失败、健康降级及其他负责人门禁；候选页面整轮、最新主干组合、发布及线上从头验收仍未完成。

### 最新组合与 RAG 弹窗运行时复验（2026-12-13）

主干 `9727ea441` 已合入任务分支，组合为 `f64552c7396cf469127b12aee0805c4f9520b041`。分层扫描 1924 份生产 Go 文件零违规；组合 Go 认证、build、vet、Linux arm64 API build、完整回归均退出 0。完整回归为 24028 个测试通过事件、失败 0、跳过 142，166 包通过、34 包无测试文件。相对 `d9ca88bd4` 移除 38 个通过事件、新增 9 个，均对应已合入主干的线索/画像测试调整；142 个跳过身份不变。某个跳过输出夹入异步 `database is closed` 日志，实际跳过原因仍为 `FA12_PG_DSN` 未设置；知识控制器源码未变，两轮同包各有 20 条该日志，保留测试清理期诊断。证据为前述临时目录的 `ui-audit-f64552c73-go-validation-resumed.json`、`ui-audit-f64552c73-go-full-test-resumed.log` 和 `ui-audit-f64552c73-go-event-comparison.json`。首次认证的 SQLSTATE28P01 来自误用主仓环境口令，改用专用测试容器现有凭证后预检通过；没有修改口令，原日志保留。测试进程与 DSN 均使用 `Asia/Shanghai`，出站关闭，资源预算为 `GOMAXPROCS=2`、包并行 1。

C13 在真实页面发现旧布局修复仍未生效：1425×697 视口中的弹窗高 1469.4px。实际 Element Plus dialog 没有调用组件的 scope 属性，两个编译后的 scoped 选择器均不匹配，导致高度限制和内部滚动失效。本次只将两个 dialog 选择器改为唯一类名限定的 `:global()`，保留所有声明、表单作用域规则、参数及 API 行为。旧失败证据 `ui-audit-f64552c73-rag-create-settled.txt`、`ui-audit-f64552c73-rag-style-matching.json` 和旧报告保留。

修复后的八项组件回归、定向 ESLint、完整 ESLint、198 文件/1858 项测试与 build 均退出 0。`ui-audit-rag-scope-validation.json` 绑定组件 SHA256 `8bbc8637df83d59a2a85db90e5b8d124b69ce7a501624cac7202672f236252b7` 与产物 `f64552c73-1797125784944`；index SHA256 为 `e1e03965b047720fb25a3698cca73399de77cb42438ecffcc80904d76c087430`，浏览器 `/version.json` HTTP200 一致。桌面弹窗为 720×627.3，实际 390×844 窄屏弹窗为 358×759.6，内部滚动和可见 footer 正常；温度改为 0.85、top-p 改为 0.75、滚动到描述输入后取消，未提交产品。证据为 `ui-audit-rag-scope-desktop-open.txt`、`ui-audit-rag-scope-desktop-parameter.txt`、`ui-audit-rag-scope-narrow-fixed-viewport.txt`、`ui-audit-rag-scope-narrow-parameter.txt`、`ui-audit-rag-scope-narrow-scroll.txt` 和 `ui-audit-rag-scope-narrow-cancel.txt`。初次 mobile emulation 的实际布局宽 1560px，另一次测量已恢复桌面，这两份记录不充当 390px 证据。外层应用/table 横向溢出仍单独记录，不宣称整页响应式验收通过。

同轮逐元素读口复验：今日跟进三个 GET 均带 `owner_id=1`、HTTP200/code0；SOV 三个 GET HTTP200/code0 且未配置品牌时显示占位；活码选择启用后请求含 `status=1`、HTTP200，重置后移除状态参数且 HTTP200/code0；LLM 四个读取接口 HTTP200、三张图表挂载；消息旅程冷导航实际 GET HTTP200；模块详情离线平台提示正确；运维用户数为 1；链路业务健康显示 `0.00`；自动化切换 30 天 GET HTTP200/code0、`automation_rate=0` 显示 `0.0%`。证据文件统一使用 `ui-audit-f64552c73-` 前缀，分别为 `followups-refresh.txt`、`sov-refresh.txt`、`livecode-query-timeout-review.txt`、`livecode-reset.txt`、`llm-report-state.json`、`message-journey-settled.txt`、`module-core-detail.txt`、`ops-overview-settled.txt`、`trace-business-health.txt`、`automation-thirty-days.txt`。空数据未覆盖提醒完成/取消、非零趋势与悬浮提示，离线平台未覆盖连接分支，单实例未覆盖多租户统计隔离。

此轮浏览器使用新 SPA 和旧 `d9ca88bd4` 隔离 API，不能据此宣称最新组合 API 已通过。原 API 二十项失败、HTTP503 健康降级、其他负责人在途静态门及剩余页面验收仍阻断集成与发布；本轮尚未发布或线上从头验收。Graphify 规定重建命令仍因当前 Python 缺少模块失败，未声称图谱更新。冻结历史保持原样。

### 测试格式门与图谱刷新补记（2026-12-13）

完整格式门另发现三份未认领测试文件：`crawler_visit_tenant_test.go`、`conversion_funnel_zero_base_test.go`、`gateway_group_ai_policy_test.go`。逐文件修正格式并移除说明注释后，忽略位置与注释的 Go AST 比对均一致，原用例、数据和断言保留。三份定向 gofmt 通过；专用 `127.0.0.1:8217/user_db_test` 上的认证及相关测试退出 0，33 个通过事件、零失败零跳过。首轮运行器误用数据库凭证和 DSN 引号的失败仍保留，纠正运行环境后复验；没有改库或口令。完整 `make fmt-check` 仍退出 2，仅余其他负责人在途的 `internal/controller/feishu_account.go`，不计为全门通过。证据为前述临时目录的 `ui-audit-test-ast-equivalence.json`、`ui-audit-test-format-targeted-corrected.json/log`、`ui-audit-format-gate-after.log`。

本批代码修改后，既有 Python 3.10 的 Graphify 有界重建退出 0、耗时 29.004 秒：6482 份受支持受跟踪输入、62995 节点、106149 边、1605 社区。任务内适配仅收受跟踪源码，并将推荐问题的中心性排序改为固定种子 64 点采样；完整图拓扑和原生社区未采样。旧图保留后刷新本任务工作树的忽略产物，证据 `ui-audit-graphify-refresh-1f4d39dda-attempt3/result.json`。默认 Python 缺模块及原工具不支持 Vue/mjs/cjs/shell/SQL 的边界仍保留，不宣称全工作区语言覆盖。必要静态门、API、剩余页面及发布验收仍未闭环。

### 最新隔离 API、CRM 与 SC001（2026-12-13）

最新隔离运行时的源码快照为 `1f4d39dda518098cdca12b5300f5e14481693450`，后端生产输入仍对应 `f64552c7396cf469127b12aee0805c4f9520b041`，binary SHA256 为 `686d0681603681f2df9c1b59050cf11a379d1bebeaa8bc9ee326312ea3926069`。第一次原矩阵为 2096/2133；两套 API 的各 12 条连接池争用应用角色的 16 条连接限制，产生 17 个新增 HTTP500。停止并保留旧 API、将本任务连接池从 12 限为 8 后，保持矩阵 16 并发、数据库角色连接限制 16、数据库总连接限制 30 及原评分断言，复验为 2113/2133、20 失败、退出 1，失败集合与旧轮逐条一致。实际配置 SHA256 为 `d69d63c57e16977741c53c790fdeb46972d3c94648f1790ed576105bd51ff2e7`，旧 manifest 的配置哈希不代表修正后的运行输入。原争用失败、配置修正和补跑日志全部保留，证据位于前述临时目录的 `ui-audit-api-runtime-1f4d39dda/`，分别为 `api-matrix-summary.json`、`environment-pool-correction.json`、`api-matrix-pool-corrected-summary.json`。

| 剩余失败 | 数量 | 归因与解除条件 |
|---|---|---|
| 集成分类 HTTP500 | 1 | `is_built_in` JSON 字段与数据库列漂移；接收其他负责人已验证提交后复验原接口 |
| 商务读取 HTTP503 | 2 | 缺少会员与不存在资源的错误映射；接收同一负责人已验证提交后复验 |
| 租户 embedding/rerank HTTP403 | 2 | 当前单租户配置关闭；需对应授权配置和可用依赖，不改判据换取通过 |
| 订单草稿 HTTP503 | 2 | 当前功能关闭；需对应配置和受控环境验证 |
| 平台 HTTP502 | 8 | 隔离运行时无外部路由；需平台可达且授权验证 |
| 报价阶段 HTTP409 | 3 | 当前阶段关闭；需相应业务配置与受控样本 |
| 平台积分 HTTP403 | 1 | 平台权限关闭；需相应权限及平台依赖 |
| `/health` HTTP503 | 1 | 数据库、迁移正常，inference/embedding down、Redis not_configured；需依赖实际健康后复验，不能将降级计通过 |

其中三项为其他负责人在途代码，十七项为配置或依赖分支。最新 CRM 退出 0、78/78，三条合成客户及关联实体零残留，异步审计已等待；C16 仍明确记录外部 AI 画像降级，78/78 不代表真实模型验证。最新 SC001 退出 0、408/408，准确率 95%、TP50/FP5/TN45/FN0；独立核对 100 对标签，五个误报均为 N02-001 至 N02-005、action=review，auto 精度 100%、review 精度 50%，不删除误报或更改标签。证据为同目录 `crm-summary.json`、`sc001-summary.json`、`sc001-label-review.json` 及原始 evidence。

UTC 03:03:19 对三轮各 200 个精确 UUID、合计 600 个互不重叠 ID 执行独立只读 SQL，并确认事务只读：旧 e49 轮客户 0、保留审计 200；d9 轮与最新 1f 轮均客户 0、审计 0。此结果直接核实旧审计保留，没有沿用旧轮推断；证据 `sc001-all-runs-independent-postcheck.json`。API 本轮标签与快捷回复的零残留证据亦保留，未删除冻结审计。

### 页面复验补记与顶栏溢出修复（2026-12-13）

固定 `hivemtk-local` 空间逐元素验证 Pipeline 九种节点添加、类型切换和移除，空图及断链校验均有真实提示；没有保存或执行流程。域名池选择“不可访问”并搜索实际 GET 带 `status=2`、HTTP200，重置后移除参数、恢复占位；工具管理“客户工具”“已禁用”的 GET 带 `category=customer&enabled=false`、HTTP200，搜索及重置均取得真实响应，两个筛选控件各 180px、无文字裁剪。线索选择页关闭引导后输入唯一查询，过滤和重置均 HTTP200；观测页 GET `/api/observability/dashboard?window=7d` HTTP200，零数据各区有明确空态。证据使用 `ui-audit-1f4d39dda-` 前缀，包括 `pipeline-empty-validation.txt`、`pipeline-disconnected.txt`、`domain-search.txt`、`domain-reset.txt`、`tools-search.txt`、`tools-reset.txt`、`lead-reset-settled.json`、`observability-open.txt`。同轮安全审计日期、人员密码失焦校验与取消、短链空态证据继续保留。非零 LLM 悬浮提示、非空 SOV 归属、真实手机号、观测非空图表、平台连接和多租户分支仍未覆盖；全屏操作后实际仍为 `fullscreen=false`，不能声称成功进入或退出全屏。

RAG 外层溢出已独立定位：顶栏菜单的 `min-width: max-content` 覆盖可收缩规则，将用户区推至 x1616。修复 `Layout.vue` 的顶栏约束，菜单项保留宽度并在自身区域滚动；窄屏菜单独占一行、品牌允许缩略，主体使用剩余高度，保留手动侧栏收起和所有业务行为。按现行规范逐处移除该文件说明注释；三个 catch 末尾显式 return 与原隐式返回等价。修复前桌面可用宽 1417px、文档滚动宽 1616px，390px 窄屏文档仍为 1616px；修复后桌面 1425px、390px 窄屏的文档宽分别为 1425px、390px。桌面表格仍在自己的 1145px 容器内承载 1260px 列宽；没有用隐藏文档溢出掩盖内容。

实际 390×844 下，顶栏高 107px、菜单可用宽 366px，点击末端“系统管理”后菜单自身 scrollLeft=794，成功到达站点设置；手动收起侧栏后主区宽 326px，文档仍为 390px。RAG 弹窗为 358×759.6，内部描述输入可滚动到达、footer 可见，取消后关闭；桌面恢复侧栏 240px 后弹窗为 720×627.3，取消正常。RAG 读取 HTTP200，没有产品创建请求。证据使用 `ui-audit-shell-` 前缀，包括 `390-fixed.txt/png`、`390-collapse.txt`、`390-navigation-settled.txt`、`390-dialog.txt`、`390-description.txt`、`390-cancel.txt`、`desktop-expanded.txt`、`desktop-dialog.txt`、`desktop-cancel.txt`。误命名的 `narrow-fixed.txt` 实际为桌面测量，未充当窄屏证据；过期 ref 和过渡页面记录不充当成功证据。

菜单及 RAG 定向回归为 2 文件、9 项通过；完整前端为 198 文件、1858 项通过，完整 ESLint 和构建均退出 0。既有 NODE_ENV 配置提示、未使用翻译提示及未改动的侧栏选中条样式检测提示保留，未扩大门禁阈值或扩展无关重设计。`ui-audit-shell-validation-manifest.json` 绑定 Layout SHA256 `fd290a90c099b5f6df97477b3e58dfaddcef09d2f15945f20725e0b389b7e20b`、index SHA256 `94e8f8b125774c9f77b608a28c1e08a5e51c8d34b67479604d77a449ac671b2d`、全部检查及浏览器证据。实际 `/` 和 `/version.json` 均 HTTP200、字节与磁盘一致。完整 Vitest 随后加载 Vite 配置，仅刷新 version.json，实际服务 buildId 为 `56d31b728-1797130629617`；不将构建日志的旧 ID `56d31b728-1797130498881` 当作服务版本。

本次代码修改后 Graphify 再次刷新退出 0、35.626 秒，6482 份受支持输入、62995 节点、106149 边、1605 社区；旧产物保留，输入源码哈希与上次相同。仅推荐问题中心性排序使用固定种子 64 点采样，完整拓扑与社区保持原生；Vue 等工具不支持的输入不冒充已解析。证据 `ui-audit-graphify-refresh-56d31b728-attempt4/result.json`。浏览器已按 finish 规程收口，本地未保存草稿已取消，桌面视口和侧栏恢复。

Gmail 官方链接在 UTC 02:45:22 只读 GET 仍为 curl 28、HTTP000、8.010845 秒连接超时，没有响应头、重定向或标题。证据 `ui-audit-owned-fixes/b02-link-retry-20261213.json`；这是出站阻断，不能判定链接失效或可达。解除条件仍为相同官方地址可达后取得成功响应与标题；未改代理、调用 SMTP 或真实模型。

截至本次补记，其他负责人工作树仍为 `d3dff6e68932ca71f498b4fe7c89dd2a7282ed95`，相关修复未提交验证，未复制其在途内容。完整格式门仅余其 Feishu 控制器；十处错误回显、`kb_stale_processing_sweep` 租户任务登记和七项参数门仍未解除。接收已验证交接后须运行原门及受影响 API；配置和依赖分支须取得实际证据，跳过或健康降级不得计通过。最新已接受主干及双远端为 `dda18ece88b4ca6f04ef649779b2371866bf24ef`，相对当前候选新增仅线上拓扑文档十行，尚未纳入本轮候选。必要门未通过，仍未集成主干、推送、发布 API/SPA 或完成线上从头验收。

### 组合提交与资源收口补记（2026-12-13）

顶栏修复与本轮证据已定向提交 `baec998799c749858ffa01007d133a5fb37f626c`，随后将已接受主干 `dda18ece88b4ca6f04ef649779b2371866bf24ef` 无冲突合入任务分支，得到组合 `9893ba604f583e2196da18827cc5221e09629e5e`。这一步仅同步主干到任务候选；主干、双远端及线上未因本轮候选改变。相对组合第一父提交仅新增拓扑文档十行，`user-web/`、`user-server/`、`packages/`、`embed-sdk/`、`scripts/` 无差异；按测试规范复用未变输入的已有结果，不重跑文档变更无关的产品检查。

UTC 03:16:06 再次核对源码、产物与证据的 26 个哈希绑定全部一致；冻结历史 SHA256 仍为 `ed41948c82087520ce1f86a95e258e9598b38efe42d196adfba1c75cb449379e`，280 条历史路由完整且逐字节未改。证据 `ui-audit-9893ba604-combination-verification.json`。本节追加事实取代此前“最新主干尚未纳入候选”的时点状态，保留原记录。

核实进程命令及容器 ID 后，已停止自有 preview PID37649 和回环转发 PID54459，8204、8211 均不再接受连接；暂停保留 `ui-audit-api-1f4d39dda-p8207`、`ui-audit-api-1f4d39dda-verifier`、`ui-audit-api-d9ca88bd4-verifier`。tmpfs PostgreSQL `ui-audit-api-c009bc6c-pg` 仍运行、未暂停，未停止或移除，数据与原始证据保留。浏览器此前已 finish。证据 `ui-audit-shell-resource-closeout.json`；preview 的退出 143 为本次主动 SIGTERM，不是构建或测试失败。

收口时其他负责人仍无已验证提交交接；API 的三项代码失败、十七项配置或依赖失败及原静态门阻断继续有效。恢复验证时只恢复需要的 verifier、候选 API，再恢复本地转发与 preview；无需恢复旧 verifier。当前未将候选集成主干、推送或发布，线上从头逐元素验收仍待必要门通过后执行。

### 平台读取契约与发布边界复审补记（2026-12-13）

新增 `user-server/internal/controller/platform_read_contracts_test.go`，为八条平台 GET 验证 16 个非空成功场景与 56 个错误场景，覆盖分页和筛选参数、商户认证头、完整字段保留、HTTP 或业务拒绝、401 重试、限流、不可用及非法 JSON/数据。UTC 04:14:07 的定向验证退出 0：控制器新旧相关测试 92 个通过事件，平台客户端 5 个通过事件，均零失败、零跳过；受影响两包 build、vet 均退出 0。测试进程仅将 `PLATFORM_ENABLED=true` 指向本地 httptest，使用独立商户状态目录及专用 `127.0.0.1:8217/user_db_test`，GOMAXPROCS=2、包并行 1；未接触真实平台。源码 SHA256 为 `9a639c47c71be24ea01968599dda513f068ae171ffd00a1d66661767921e9971`，证据 `ui-audit-controlled-contracts/go-validation-enabled.json` 绑定四份完整日志。这些受控契约结果不解除原矩阵八项平台 502 或其他依赖失败。

保留两轮失败及修正原因：首轮新测试错误要求数值错误码，已改为仓库规定的精确字符串业务码；第二轮唯一失败来自运行器 `PLATFORM_ENABLED=''`，令旧商户注册测试失去本地测试地址，纠正测试进程开关后通过。没有为使测试通过而改产品实现、隔离 API 或生产配置。分层门扫描 1924 份生产 Go 文件，跨层违规 0；新增测试 gofmt 与缓存差异检查无输出。

新增测试暂存后 Graphify 刷新退出 0、30.668 秒，6483 份受支持输入、63002 节点、106165 边、1580 社区；旧图及报告保留。证据 `ui-audit-graphify-refresh-50f5af074-attemptplatform-contracts/result.json`，输入集合 SHA256 为 `416a425974dfa4a8e22be3f05eff73f29a9a81c9f90bced76cf6ca520a5602c4`。沿用已核实的任务内适配，只对推荐问题排序的中心性使用采样，拓扑及社区完整；Vue 等原工具不支持的输入不计为已解析。

独立只读集成复审确认候选不能直接发布；管理端变更同样触发 `user-server-ci`，不能用单独发布 SPA 绕过现存后端必要门。证据 `ui-audit-controlled-contracts/integration-boundary-review.md`。主干及双远端仍为 `dda18ece88b4ca6f04ef649779b2371866bf24ef`，其他负责人尚无已验证修复交接。UTC 04:12:44 线上只读预检的两个健康入口均 HTTP200/code0，API 租户模式 `on`；SPA buildId 仍为 `9a5363d9e-1796985440779`。该线上结果不替代租户模式 `off` 的隔离验收；候选未集成主干、推送或发布，线上从头逐元素验收尚未开始。

## 历史测试环境（2026-12-06）

| 项 | 值 |
|---|---|
| 前端 | `http://127.0.0.1:8211`（`npm run dev`，Vite 8，代理 `/api` → `127.0.0.1:8204`） |
| 后端 | `mtk-user-server-dev` 容器（air 热重载，源码 bind-mount `/app`） |
| 数据库 | `mtk-postgres` / `user_db`（498 张表，`system_users` 已初始化） |
| 部署形态 | `TENANT_MODE=off` / `edition=opensource`（私域独立部署） |
| 登录身份 | `uit_admin`（id=26，role=admin，tenant_id=1），本地 `cmd/minttoken` 铸 JWT |
| 浏览器 | ego lite（`ego-browser`，CDP 采集 + 页面级 error/unhandledrejection/非 2xx 采集器） |

状态图例：`[ ]` 未测 / `[x]` 已逐元素点击且控制台与 Network 干净 / `[~]` 设计内拒绝 / `[!]` 有缺陷待修

## 清单

| # | 状态 | 路径 | 名称 | 标题 | 需登录 | 组件 | 源文件 | 引导 |
|---|---|---|---|---|---|---|---|---|
| 1 | [~] | `/setup` | InitSetup | 系统初始化 | - | `views/setup/InitSetup.vue` | `src/router/index.js` | - |
| 2 | [x] | `/login` | Login | 登录 | - | `views/Login.vue` | `src/router/index.js` | - |
| 3 | [x] | `/help-center` | HelpCenter | 帮助中心 | 否 | `views/public/HelpCenter.vue` | `src/router/index.js` | - |
| 4 | [~] | `/chat/embed/default` | ChatEmbed | 在线客服 | 否 | `views/chat/embed/Index.vue` | `src/router/index.js` | - |
| 5 | [~] | `/chat/embed/:channel_ref` | ChatEmbedChannel | 在线客服 | 否 | `views/chat/embed/Index.vue` | `src/router/index.js` | - |
| 6 | [~] | `/` | Layout |  | - | `(loader:Layout)` | `src/router/index.js` | - |
| 7 | [x] | `profile` | Profile | 个人资料 | 是 | `views/Profile.vue` | `src/router/index.js` | - |
| 8 | [x] | `notifications` | Notifications | 通知中心 | 是 | `views/Notifications.vue` | `src/router/index.js` | - |
| 9 | [~] | `/:pathMatch(.*)*` | NotFound | 页面不存在 | - | `views/NotFound.vue` | `src/router/index.js` | - |
| 10 | [~] | `/chat/embed` | - |  | - | `-` | `src/router/index.js` | - |
| 11 | [~] | `/chat/embed/` | - |  | - | `-` | `src/router/index.js` | - |
| 12 | [~] | `/telegram/group` | - |  | - | `-` | `src/router/index.js` | - |
| 13 | [~] | `/oneid` | - |  | - | `-` | `src/router/index.js` | - |
| 14 | [x] | `/abExperiment/list` | AbExperimentList | A/B 实验 | 是 | `views/abExperiment/List.vue` | `src/router/modules/abExperiment.js` | - |
| 15 | [x] | `/aiAgent` | AIAgent | 智能体 | - | `(loader:loadList)` | `src/router/modules/aiAgent.js` | - |
| 16 | [x] | `/aiAgent/list` | AIAgentList | 智能体列表 | - | `(loader:loadList)` | `src/router/modules/aiAgent.js` | - |
| 17 | [x] | `/aiAgent/create` | AIAgentCreate | 创建智能体 | - | `(named-components)` | `src/router/modules/aiAgent.js` | - |
| 18 | [x] | `/aiAgent/edit/:id` | AIAgentEdit | 编辑智能体 | - | `(named-components)` | `src/router/modules/aiAgent.js` | - |
| 19 | [x] | `/aiAgent/integrations` | AICustomIntegration | 工具接入 | - | `views/aiAgent/CustomIntegration.vue` | `src/router/modules/aiAgent.js` | - |
| 20 | [x] | `/aiAgent/tools` | AIToolManagement | AI 工具管理 | - | `views/aiAgent/ToolManagement/ToolList.vue` | `src/router/modules/aiAgent.js` | - |
| 21 | [x] | `/aiInsightDraft/list` | AiInsightDraftList | AI洞察草稿 | 是 | `views/aiInsightDraft/List.vue` | `src/router/modules/aiInsightDraft.js` | - |
| 22 | [x] | `/aiProductivity/list` | AiProductivityList | AI产能分析 | 是 | `views/aiProductivity/List.vue` | `src/router/modules/aiProductivity.js` | - |
| 23 | [x] | `/analytics/cohort-path` | CohortPath | 留存与路径 | 是 | `views/analytics/CohortPath.vue` | `src/router/modules/analytics.js` | - |
| 24 | [x] | `/approvalTask/list` | ApprovalTaskList | 待办中心 | - | `views/approvalTask/List.vue` | `src/router/modules/approvalTask.js` | - |
| 25 | [x] | `/asset-bundle/list` | AssetBundleList | 资产包管理 | 是 | `(loader:loadList)` | `src/router/modules/assetBundle.js` | - |
| 26 | [x] | `/asset-bundle/playground` | AssetBundlePlayground | 开发者 Playground | 是 | `views/assetBundle/Playground.vue` | `src/router/modules/assetBundle.js` | - |
| 27 | [x] | `/asset-bundle/playground/:aid` | AssetBundlePlaygroundEdit | 开发者 Playground | 是 | `views/assetBundle/Playground.vue` | `src/router/modules/assetBundle.js` | - |
| 28 | [x] | `/asset-bundle/merchant-new` | AssetBundleMerchantNew | 商户新建话术包 | 是 | `(named-components)` | `src/router/modules/assetBundle.js` | - |
| 29 | [x] | `/asset-bundle/merchant/:aid` | AssetBundleMerchantEdit | 商户配置话术包 | 是 | `(named-components)` | `src/router/modules/assetBundle.js` | - |
| 30 | [x] | `/asset-market` | AssetMarket | 资产市场 | 是 | `views/assetMarket/Market.vue` | `src/router/modules/assetMarket.js` | - |
| 31 | [x] | `/asset-market/detail/:id` | AssetMarketDetail | 资产详情 | 是 | `views/assetMarket/Detail.vue` | `src/router/modules/assetMarket.js` | - |
| 32 | [~] | `/asset-market/my-assets` | AssetMyAssets | 我的资产 | 是 | `views/assetMarket/MyAssets.vue` | `src/router/modules/assetMarket.js` | - |
| 33 | [x] | `/asset-market/sync-log` | AssetSyncLog | 同步日志 | 是 | `views/assetMarket/SyncLog.vue` | `src/router/modules/assetMarket.js` | - |
| 34 | [x] | `/backup/list` | BackupList | 备份恢复 | 是 | `views/backup/List.vue` | `src/router/modules/backup.js` | - |
| 35 | [x] | `/badCase/list` | BadCaseList | Bad Case 队列 | - | `views/badCase/List.vue` | `src/router/modules/badCase.js` | - |
| 36 | [x] | `/batchOperation/list` | BatchOperationList | 批量操作 | 是 | `views/batchOperation/List.vue` | `src/router/modules/batchOperation.js` | - |
| 37 | [~] | `/bridge/extension` | BridgeExtensionPackage | 扩展安装包 | 是 | `views/bridge/ExtensionPackage.vue` | `src/router/modules/bridgeToken.js` | - |
| 38 | [~] | `/bridge` | BridgeRoot | 渠道接入 | - | `-` | `src/router/modules/bridgeToken.js` | - |
| 39 | [~] | `/bridge/token` | BridgeTokenManagement | 桥接凭证 | - | `-` | `src/router/modules/bridgeToken.js` | - |
| 40 | [~] | `/token` | - |  | - | `-` | `src/router/modules/bridgeToken.js` | - |
| 41 | [~] | `/browser-automation` | BrowserAutomation | 浏览器自动化 | 是 | `-` | `src/router/modules/browserAutomation.js` | - |
| 42 | [x] | `/browser-automation/tasks` | BrowserAutomationList | 任务列表 | 是 | `(loader:loadList)` | `src/router/modules/browserAutomation.js` | - |
| 43 | [x] | `/browser-automation/tasks/create` | BrowserAutomationCreate | 新建任务 | 是 | `(named-components)` | `src/router/modules/browserAutomation.js` | - |
| 44 | [x] | `/browser-automation/tasks/:id/edit` | BrowserAutomationEditor | 编辑任务 | 是 | `(named-components)` | `src/router/modules/browserAutomation.js` | - |
| 45 | [x] | `/browser-automation/tasks/:id` | BrowserAutomationDetail | 任务详情 | 是 | `views/browserAutomation/Detail.vue` | `src/router/modules/browserAutomation.js` | - |
| 46 | [x] | `/browser-automation/sessions/:id` | BrowserAutomationMonitor | 执行监控 | 是 | `views/browserAutomation/Monitor.vue` | `src/router/modules/browserAutomation.js` | - |
| 47 | [x] | `/browser-automation/cron` | BrowserAutomationCron | 定时触发器 | 是 | `views/browserAutomation/Cron.vue` | `src/router/modules/browserAutomation.js` | - |
| 48 | [x] | `/browser-automation/status` | BrowserAutomationStatus | Host 状态 | 是 | `views/browserAutomation/Status.vue` | `src/router/modules/browserAutomation.js` | - |
| 49 | [x] | `/browser-automation/ego/flows` | EgoFlows | 我的流程 | 是 | `views/browserAutomation/ego/Flows.vue` | `src/router/modules/browserAutomation.js` | - |
| 50 | [x] | `/browser-automation/ego/sessions` | EgoSessions | 通用会话 | 是 | `views/browserAutomation/ego/Sessions.vue` | `src/router/modules/browserAutomation.js` | - |
| 51 | [x] | `/browser-automation/ego/executions` | EgoExecutions | 执行监控 | 是 | `views/browserAutomation/ego/Executions.vue` | `src/router/modules/browserAutomation.js` | - |
| 52 | [x] | `/browser-automation/ego/runner` | EgoRunner | Runner 状态 | 是 | `views/browserAutomation/ego/Runner.vue` | `src/router/modules/browserAutomation.js` | - |
| 53 | [x] | `/browser-automation/ego/assets` | EgoAssets | 资产中心 | 是 | `views/browserAutomation/ego/Assets.vue` | `src/router/modules/browserAutomation.js` | - |
| 54 | [x] | `/browser-automation/ego/assets/admin` | EgoAssetAdmin | 资产发布台 | 是 | `views/browserAutomation/ego/AssetAdmin.vue` | `src/router/modules/browserAutomation.js` | - |
| 55 | [x] | `/browser-automation/ego/telemetry` | EgoTelemetry | 遥测看板 | 是 | `views/browserAutomation/ego/Telemetry.vue` | `src/router/modules/browserAutomation.js` | - |
| 56 | [x] | `/businessAccountAuth/list` | BusinessAccountAuthList | 业务账号授权 | 是 | `views/businessAccountAuth/List.vue` | `src/router/modules/businessAccountAuth.js` | - |
| 57 | [ ] | `/channels/access` | ChannelAccess | 渠道接入配置 | 是 | `views/channels/index.vue` | `src/router/modules/channels.js` | - |
| 58 | [x] | `/channels/accounts` | ChannelAccountManage | 渠道账号管理 | 是 | `views/channels/index.vue` | `src/router/modules/channels.js` | - |
| 59 | [x] | `/channels/manage` | ChannelManage | 渠道管理 | 是 | `views/channels/index.vue` | `src/router/modules/channels.js` | - |
| 60 | [x] | `/channels/identify-codes` | ChannelIdentifyCodeManage | 账号识别码管理 | 是 | `views/channels/index.vue` | `src/router/modules/channels.js` | - |
| 61 | [x] | `/chatChannel/list` | ChatChannelList | 客服渠道 | 是 | `(loader:loadList)` | `src/router/modules/chatChannel.js` | - |
| 62 | [x] | `/chatChannel/create` | ChatChannelCreate | 新建客服渠道 | 是 | `(named-components)` | `src/router/modules/chatChannel.js` | - |
| 63 | [x] | `/chatChannel/edit/:id` | ChatChannelEdit | 编辑客服渠道 | 是 | `(named-components)` | `src/router/modules/chatChannel.js` | - |
| 64 | [x] | `/chatChannel/install-guide/:id?` | ChatChannelInstallGuide | Widget 安装引导 | 是 | `views/chatChannel/InstallGuide.vue` | `src/router/modules/chatChannel.js` | - |
| 65 | [x] | `/churnPrediction/list` | ChurnPredictionList | 流失预警 | 是 | `views/churnPrediction/List.vue` | `src/router/modules/churnPrediction.js` | - |
| 66 | [x] | `/clue/list` | ClueList | 线索列表 | - | `views/clue/List.vue` | `src/router/modules/clue.js` | - |
| 67 | [x] | `/clue/statistics` | ClueStatistics | 线索统计 | - | `views/clue/Statistics.vue` | `src/router/modules/clue.js` | - |
| 68 | [x] | `/commerce/operations` | CommerceOperations | 电商操作工作台 | 是 | `views/commerce/OperationsPanel.vue` | `src/router/modules/commerce.js` | - |
| 69 | [x] | `/community/list` | CommunityList | 社群管理 | - | `views/community/List.vue` | `src/router/modules/community.js` | - |
| 70 | [x] | `/conversionFunnel/list` | ConversionFunnelList | 转化漏斗 | 是 | `views/conversionFunnel/List.vue` | `src/router/modules/conversionFunnel.js` | - |
| 71 | [x] | `/crm/list` | CrmCustomerList | 客户主数据 | 是 | `views/crm/List.vue` | `src/router/modules/crm.js` | - |
| 72 | [x] | `/crm/dedupe` | CrmDedupe | 客户去重合并 | 是 | `views/crm/Dedupe.vue` | `src/router/modules/crm.js` | - |
| 73 | [x] | `/crm/profile360/:id?` | CrmProfile360 | 客户 360 | 是 | `views/crm/Profile360.vue` | `src/router/modules/crm.js` | - |
| 74 | [x] | `/crm/import-export` | CrmImportExport | 客户导入导出 | 是 | `views/crm/ImportExport.vue` | `src/router/modules/crm.js` | - |
| 75 | [x] | `/crm/contacts` | CrmContacts | 客户联系人 | 是 | `views/crm/Entities.vue` | `src/router/modules/crm.js` | - |
| 76 | [x] | `/crm/suppliers` | CrmSuppliers | 客户供应商 | 是 | `views/crm/Entities.vue` | `src/router/modules/crm.js` | - |
| 77 | [x] | `/crm/service-providers` | CrmServiceProviders | 客户服务商 | 是 | `views/crm/Entities.vue` | `src/router/modules/crm.js` | - |
| 78 | [x] | `/crm/companies` | CrmCompanies | 公司主数据 | 是 | `views/crm/Companies.vue` | `src/router/modules/crm.js` | - |
| 79 | [x] | `/crossAccountSearch/list` | CrossAccountSearchList | 跨账号客户检索 | 是 | `views/crossAccountSearch/List.vue` | `src/router/modules/crossAccountSearch.js` | - |
| 80 | [x] | `/customReport/list` | CustomReportList | 自定义报表 | 是 | `views/customReport/List.vue` | `src/router/modules/customReport.js` | - |
| 81 | [x] | `/customer360/list` | Customer360List | 客户 360 | 是 | `views/customer360/List.vue` | `src/router/modules/customer360.js` | - |
| 82 | [x] | `/customer360/consents` | CustomerConsents | 客户同意与偏好 | 是 | `views/customer360/Consents.vue` | `src/router/modules/customer360.js` | - |
| 83 | [ ] | `/customer360/profile-agents` | CustomerProfileAgents | 客户画像智能体 | 是 | `views/customer360/ProfileAgents.vue` | `src/router/modules/customer360.js` | - |
| 84 | [x] | `/customerEvent/list` | CustomerEventList | 客户事件 | 是 | `views/customerEvent/List.vue` | `src/router/modules/customerEvent.js` | - |
| 85 | [x] | `/customerImportJob/list` | CustomerImportJobList | 客户导入任务 | 是 | `views/customerImportJob/List.vue` | `src/router/modules/customerImportJob.js` | - |
| 86 | [x] | `/customerJourney/dashboard` | CustomerJourneyDashboard | 客户旅程大屏 | 是 | `views/customerJourney/Dashboard.vue` | `src/router/modules/customerJourney.js` | - |
| 87 | [x] | `/customerService/agentStatus` | AgentStatus | 坐席状态 | 是 | `views/customerService/AgentStatus.vue` | `src/router/modules/customerService.js` | - |
| 88 | [x] | `/customerService/quickReply` | QuickReply | 快捷回复 | 是 | `views/customerService/QuickReply.vue` | `src/router/modules/customerService.js` | - |
| 89 | [x] | `/customerService/sessionTag` | SessionTag | 会话标签 | 是 | `views/customerService/SessionTag.vue` | `src/router/modules/customerService.js` | - |
| 90 | [x] | `/customerService/aiSuggestion` | AISuggestion | AI 建议 | 是 | `views/customerService/AISuggestion.vue` | `src/router/modules/customerService.js` | - |
| 91 | [x] | `/customerService/csat` | CsatDashboard | CSAT 看板 | 是 | `views/customerService/CsatDashboard.vue` | `src/router/modules/customerService.js` | - |
| 92 | [x] | `/customerSession/list` | CustomerSessionList | 客服会话 | 是 | `views/customerSession/List.vue` | `src/router/modules/customerSession.js` | - |
| 93 | [x] | `/dashboardScreen/list` | DashboardScreenList | 数据大屏 | 是 | `views/dashboardScreen/List.vue` | `src/router/modules/dashboardScreen.js` | - |
| 94 | [x] | `/dashboardScreen/builder` | DashboardScreenBuilder | 大屏构建 | 是 | `views/dashboardScreen/Builder.vue` | `src/router/modules/dashboardScreen.js` | - |
| 95 | [x] | `/dialogueMemory/list` | DialogueMemoryList | 对话记忆 | 是 | `views/dialogueMemory/List.vue` | `src/router/modules/dialogueMemory.js` | - |
| 96 | [x] | `/dingtalk-app` | DingtalkApp | 钉钉应用 | - | `views/dingtalkApp/DingtalkAppAccount.vue` | `src/router/modules/dingtalkApp.js` | - |
| 97 | [x] | `/domainPool` | DomainPool | 域名池管理 | 是 | `views/domainPool/List.vue` | `src/router/modules/domainPool.js` | - |
| 98 | [x] | `/douyinCard` | DouyinCard | 抖音卡片 | - | `views/douyinCard/List.vue` | `src/router/modules/douyinCard.js` | - |
| 99 | [x] | `/douyin/stats` | DouyinStats | 抖音卡片统计 | - | `views/douyinCard/Stats.vue` | `src/router/modules/douyinCard.js` | - |
| 100 | [x] | `/douyin-card-stats/:id` | DouyinCardStats | 抖音卡片详情统计 | - | `views/douyinCard/CardStats.vue` | `src/router/modules/douyinCard.js` | - |
| 101 | [x] | `/email` | Email | 邮件列表 | - | `views/email/EmailList.vue` | `src/router/modules/email.js` | - |
| 102 | [x] | `/email/drafts` | EmailDrafts | 我的草稿 | - | `views/email/Drafts.vue` | `src/router/modules/email.js` | - |
| 103 | [x] | `/email/jobs` | EmailJobs | 我的任务 | - | `views/email/Jobs.vue` | `src/router/modules/email.js` | - |
| 104 | [x] | `/email/smtp` | EmailSmtp | 邮件账号 | - | `views/email/Smtp.vue` | `src/router/modules/email.js` | - |
| 105 | [x] | `/email/info` | EmailInfo | 邮件代理 | - | `views/email/Info.vue` | `src/router/modules/email.js` | - |
| 106 | [x] | `/email/guide` | EmailGuide | 使用引导 | - | `views/email/Guide.vue` | `src/router/modules/email.js` | - |
| 107 | [x] | `/email/deliverability` | EmailDeliverability | 送达分析 | 是 | `views/email/Deliverability.vue` | `src/router/modules/email.js` | - |
| 108 | [x] | `/email/drag-editor` | EmailDragEditor | 拖拽编辑器 | 是 | `views/email/DragEditor.vue` | `src/router/modules/email.js` | - |
| 109 | [x] | `/faq` | FAQ | FAQ 知识库 | - | `views/faq/Index.vue` | `src/router/modules/faq.js` | - |
| 110 | [x] | `/faq/list` | FAQList |  | - | `views/faq/List.vue` | `src/router/modules/faq.js` | - |
| 111 | [x] | `/faq/editor` | FAQEditor | FAQ 编辑 | - | `views/faq/Editor.vue` | `src/router/modules/faq.js` | - |
| 112 | [x] | `/faq/editor/:id` | FAQEditorEdit | FAQ 编辑 | - | `views/faq/Editor.vue` | `src/router/modules/faq.js` | - |
| 113 | [x] | `/feishu/account` | FeishuAccount | 飞书账号 | - | `views/feishu/FeishuAccount.vue` | `src/router/modules/feishu.js` | - |
| 114 | [x] | `/feishu` | Feishu | 飞书 | - | `-` | `src/router/modules/feishu.js` | - |
| 115 | [~] | `/followups/today` | FollowUpToday | 今日跟进 | 是 | `views/followups/Today.vue` | `src/router/modules/followups.js` | - |
| 116 | [x] | `/followups/:id` | FollowUpDetail | 跟进详情 | 是 | `views/followups/Today.vue` | `src/router/modules/followups.js` | - |
| 117 | [x] | `/geo-tools/audit-center` | GeoAuditCenter | 审计中心 | 是 | `views/geo/AuditCenter.vue` | `src/router/modules/geoTools.js` | - |
| 118 | [x] | `/geo-tools/brand-config` | GeoBrandConfig | 品牌与域名 | 是 | `views/geo/BrandConfig.vue` | `src/router/modules/geoTools.js` | - |
| 119 | [x] | `/geo-tools/seo-infra` | GeoSeoInfra | SEO 基础设施 | 是 | `views/geo/SeoInfra.vue` | `src/router/modules/geoTools.js` | - |
| 120 | [x] | `/geo-tools/pusher-config` | GeoPusherConfig | 蜘蛛推送配置 | 是 | `views/geo/PusherConfig.vue` | `src/router/modules/geoTools.js` | - |
| 121 | [x] | `/geo-tools/site-config` | GeoSiteConfig | 静态站部署 | 是 | `views/geo/SiteConfig.vue` | `src/router/modules/geoTools.js` | - |
| 122 | [x] | `/geo-tools/schema-templates` | GeoSchemaTemplates | Schema 模板 | 是 | `views/geo/SchemaTemplates.vue` | `src/router/modules/geoTools.js` | - |
| 123 | [x] | `/geo-tools/competitors` | GeoCompetitors | 竞品管理 | 是 | `views/geo/CompetitorManage.vue` | `src/router/modules/geoTools.js` | - |
| 124 | [x] | `/geo-tools/config` | GeoConfigOptimizer | 配置优化 | 是 | `views/geo/ConfigOptimizer.vue` | `src/router/modules/geoTools.js` | - |
| 125 | [x] | `/geo-tools/autopilot` | GeoAutopilot | 自动驾驶（一键） | 是 | `views/geo/Autopilot.vue` | `src/router/modules/geoTools.js` | - |
| 126 | [x] | `/geo-tools/keyword-mining` | GeoKeywordMining | 关键词蒸馏 | 是 | `views/geo/KeywordMining.vue` | `src/router/modules/geoTools.js` | - |
| 127 | [x] | `/geo-tools/content-creation` | GeoContentCreation | 内容创作 | 是 | `views/geo/ContentCreation.vue` | `src/router/modules/geoTools.js` | - |
| 128 | [x] | `/geo-tools/content-optimize` | GeoContentOptimize | 文章优化 | 是 | `views/geo/ContentOptimize.vue` | `src/router/modules/geoTools.js` | - |
| 129 | [x] | `/geo-tools/site-publish` | GeoSitePublish | 发布到官网 | 是 | `views/geo/SitePublish.vue` | `src/router/modules/geoTools.js` | - |
| 130 | [x] | `/geo-tools/push-center` | GeoPushCenter | 蜘蛛推送 | 是 | `views/geo/PushCenter.vue` | `src/router/modules/geoTools.js` | - |
| 131 | [x] | `/geo-tools/platform-publish` | GeoPlatformPublish | 多平台发布 | 是 | `views/geo/PlatformPublish.vue` | `src/router/modules/geoTools.js` | - |
| 132 | [x] | `/geo-tools/workflow` | GeoWorkflow | 工作流 | 是 | `views/geo/WorkflowEditor.vue` | `src/router/modules/geoTools.js` | - |
| 133 | [x] | `/geo-tools/knowledge-base` | GeoKnowledgeBase | GEO 知识库 | 是 | `views/geo/KnowledgeBase.vue` | `src/router/modules/geoTools.js` | - |
| 134 | [x] | `/geo-tools/entity-graph` | GeoEntityGraph | 实体图谱 | 是 | `views/geo/EntityGraph.vue` | `src/router/modules/geoTools.js` | - |
| 135 | [x] | `/geo-tools/funnel-dashboard` | GeoFunnelDashboard | 漏斗总览 | 是 | `views/geo/FunnelDashboard.vue` | `src/router/modules/geoTools.js` | - |
| 136 | [x] | `/geo-tools/index-tracking` | GeoIndexTracking | 收录与引用 | 是 | `views/geo/IndexTracking.vue` | `src/router/modules/geoTools.js` | - |
| 137 | [x] | `/geo-tools/visibility` | GeoVisibilityBoard | 可见性趋势 | 是 | `views/geo/VisibilityBoard.vue` | `src/router/modules/geoTools.js` | - |
| 138 | [x] | `/geo-tools/sov-board` | GeoSovBoard | 竞品 SOV | 是 | `views/geo/SovBoard.vue` | `src/router/modules/geoTools.js` | - |
| 139 | [x] | `/geo-tools/crawler-stats` | GeoCrawlerStats | 爬虫统计 | 是 | `views/geo/CrawlerStats.vue` | `src/router/modules/geoTools.js` | - |
| 140 | [x] | `/geo-tools/verification` | GeoVerification | 多模型验证 | 是 | `views/geo/Verification.vue` | `src/router/modules/geoTools.js` | - |
| 141 | [x] | `/geo/decision-report` | GeoDecisionReport | 决策链报表 | 是 | `views/geo/DecisionReport.vue` | `src/router/modules/geoTools.js` | - |
| 142 | [x] | `/geo-tools/reports` | GeoReports | 成本报表 | 是 | `views/geo/Reports.vue` | `src/router/modules/geoTools.js` | - |
| 143 | [x] | `/geo-tools/dual-engine` | GeoDualEngine | 双端监测 | 是 | `views/geo/DualEngineBoard.vue` | `src/router/modules/geoTools.js` | - |
| 144 | [x] | `/geo-tools/capture-links` | GeoCaptureLinks | 承接链接 | 是 | `views/geo/CaptureLinks.vue` | `src/router/modules/geoTools.js` | - |
| 145 | [x] | `/geo-tools/alerts` | GeoAlertCenter | 告警中心 | 是 | `views/geo/AlertCenter.vue` | `src/router/modules/geoTools.js` | - |
| 146 | [x] | `/glossary` | GlossaryList | 术语表管理 | 是 | `views/glossary/List.vue` | `src/router/modules/glossary.js` | - |
| 147 | [x] | `/i18n/dashboard` | I18nDashboard | 多语言监控 | 是 | `views/i18n/Dashboard.vue` | `src/router/modules/i18nStats.js` | - |
| 148 | [x] | `/inbox/list` | InboxList | 统一收件箱 | - | `views/inbox/List.vue` | `src/router/modules/inbox.js` | - |
| 149 | [x] | `/integration/list` | IntegrationList | 第三方对接 | 是 | `views/integration/List.vue` | `src/router/modules/integration.js` | - |
| 150 | [x] | `/intentRecognition/list` | IntentRecognitionList | 意图识别 | 是 | `views/intentRecognition/List.vue` | `src/router/modules/intentRecognition.js` | - |
| 151 | [x] | `/intentRecognition/tool-flow` | IntentToolFlow | 意图工具流 | 是 | `views/intentRecognition/ToolFlow.vue` | `src/router/modules/intentRecognition.js` | - |
| 152 | [~] | `/kb/connectors` | KbConnectors | 外部知识源 | 是 | `views/KnowledgeWorkspace/ExternalSources.vue` | `src/router/modules/kbConnector.js` | - |
| 153 | [x] | `/cap/matrix` | CapabilityMatrix | 能力矩阵 | 是 | `views/cap/Matrix.vue` | `src/router/modules/kbConnector.js` | - |
| 154 | [x] | `/cap/diagnostics` | CapabilityDiagnostics | 能力运行诊断 | 是 | `views/cap/Diagnostics.vue` | `src/router/modules/kbConnector.js` | - |
| 155 | [x] | `/knowledge/management` | KnowledgeManagement | 知识库管理 | 是 | `(loader:loadList)` | `src/router/modules/knowledge.js` | - |
| 156 | [x] | `/knowledge/batch-import` | KnowledgeBatchImport | 批量导入 | 是 | `(named-components)` | `src/router/modules/knowledge.js` | - |
| 157 | [x] | `/knowledge/playground` | KnowledgePlayground | 检索 Playground | 是 | `views/KnowledgeWorkspace/Playground.vue` | `src/router/modules/knowledge.js` | - |
| 158 | [x] | `/knowledge/connectors` | KnowledgeConnectors | 外部知识源 | 是 | `views/KnowledgeWorkspace/ExternalSources.vue` | `src/router/modules/knowledge.js` | - |
| 159 | [~] | `/knowledge/crawler-sources` | KnowledgeCrawlerSources | 网站爬取 | 是 | `views/KnowledgeWorkspace/CrawlerSources.vue` | `src/router/modules/knowledge.js` | - |
| 160 | [x] | `/knowledge/qa-candidates` | KnowledgeQACandidates | QA 审核队列 | 是 | `views/KnowledgeWorkspace/QACandidates.vue` | `src/router/modules/knowledge.js` | - |
| 161 | [x] | `/knowledge/feedbacks` | KnowledgeFeedbacks | 反馈管理 | 是 | `views/KnowledgeWorkspace/FeedbackList.vue` | `src/router/modules/knowledge.js` | - |
| 162 | [x] | `/knowledge/tokens` | KnowledgeTokens | API Token | 是 | `views/KnowledgeWorkspace/ApiToken.vue` | `src/router/modules/knowledge.js` | - |
| 163 | [x] | `/knowledge/external` | KnowledgeExternal | 外部系统接入 | 是 | `views/KnowledgeWorkspace/ExternalImport.vue` | `src/router/modules/knowledge.js` | - |
| 164 | [x] | `/knowledge/statistics` | KnowledgeStatistics | 知识库统计 | 是 | `views/KnowledgeWorkspace/KnowledgeStatistics.vue` | `src/router/modules/knowledge.js` | - |
| 165 | [x] | `/knowledge/openapi` | KnowledgeOpenAPI | OpenAPI 集成 | 是 | `views/KnowledgeWorkspace/OpenAPIIntegration.vue` | `src/router/modules/knowledge.js` | - |
| 166 | [x] | `/knowledge/rag-eval` | RagEvaluation | RAG 评测 | 是 | `views/knowledge/RagEvaluation.vue` | `src/router/modules/knowledge.js` | - |
| 167 | [x] | `/knowledgeBase` | KnowledgeBase | 知识库管理 | - | `views/knowledgeBase/List.vue` | `src/router/modules/knowledgeBase.js` | - |
| 168 | [x] | `/knowledgeBase/list` | KnowledgeBaseList | 知识库列表 | - | `views/knowledgeBase/List.vue` | `src/router/modules/knowledgeBase.js` | - |
| 169 | [x] | `/knowledgeBase/create` | KnowledgeBaseCreate | 新建知识库 | - | `views/knowledgeBase/List.vue` | `src/router/modules/knowledgeBase.js` | - |
| 170 | [x] | `/knowledgeBase/edit/:id` | KnowledgeBaseEdit | 编辑知识库 | - | `views/knowledgeBase/List.vue` | `src/router/modules/knowledgeBase.js` | - |
| 171 | [x] | `/kuaishouCard` | KuaishouCard | 快手卡片 | - | `views/kuaishouCard/List.vue` | `src/router/modules/kuaishouCard.js` | - |
| 172 | [x] | `/kuaishou/stats` | KuaishouStats | 快手卡片统计 | - | `views/kuaishouCard/Stats.vue` | `src/router/modules/kuaishouCard.js` | - |
| 173 | [x] | `/kuaishou-card-stats/:id` | KuaishouCardStats | 快手卡片详情统计 | - | `views/kuaishouCard/CardStats.vue` | `src/router/modules/kuaishouCard.js` | - |
| 174 | [x] | `/leads/evidence` | LeadEvidence | 判定证据回放 | 是 | `views/leads/Evidence.vue` | `src/router/modules/leads.js` | - |
| 175 | [x] | `/leads/archive` | LeadArchive | 线索归档 | 是 | `views/leads/Archive.vue` | `src/router/modules/leads.js` | - |
| 176 | [x] | `/leads/scoped-list` | LeadScopedList | 权限内客户与消息 | 是 | `views/leads/ScopedList.vue` | `src/router/modules/leads.js` | - |
| 177 | [x] | `/leads/mining-agents` | LeadMiningAgents | 线索发现智能体 | 是 | `views/leads/MiningAgents.vue` | `src/router/modules/leads.js` | - |
| 178 | [x] | `/leads/notify-routes` | - |  | - | `-` | `src/router/modules/leads.js` | - |
| 179 | [x] | `/livecode` | LiveCodeManagement | 活码管理 | - | `views/livecode/LiveCodeManagement.vue` | `src/router/modules/livecode.js` | - |
| 180 | [x] | `/reports/llm` | LlmUsageDashboard | LLM用量报表 | 是 | `views/reports/LlmUsageDashboard.vue` | `src/router/modules/llmReport.js` | - |
| 181 | [x] | `/llmRouting/list` | LlmRoutingList | 模型与推理配置 | 是 | `views/llmRouting/List.vue` | `src/router/modules/llmRouting.js` | - |
| 182 | [x] | `/llmRouting/cost` | LlmRoutingCostDashboard | 成本看板 | 是 | `views/llmRouting/CostDashboard.vue` | `src/router/modules/llmRouting.js` | - |
| 183 | [x] | `/marketingFlow/list` | MarketingFlowList | 营销自动化 | 是 | `views/marketingFlow/List.vue` | `src/router/modules/marketingFlow.js` | - |
| 184 | [x] | `/mcp/credentials` | McpCredentials | MCP凭证 | 是 | `views/mcp/Credentials.vue` | `src/router/modules/mcpCredential.js` | - |
| 185 | [x] | `/messageHub/list` | MessageHubList | 消息中台 | - | `views/messageHub/List.vue` | `src/router/modules/messageHub.js` | - |
| 186 | [x] | `/messageHub/dashboard` | MessageHubDashboard | 消息总览 | - | `views/messageHub/Dashboard.vue` | `src/router/modules/messageHub.js` | - |
| 187 | [ ] | `/message-journey` | MessageJourney | 消息旅程监测 | 是 | `views/messageJourney/Index.vue` | `src/router/modules/messageJourney.js` | - |
| 188 | [ ] | `/message-journey/reviews` | MessageJourneyReviews | 质量复核 | 是 | `views/messageJourney/Reviews.vue` | `src/router/modules/messageJourney.js` | - |
| 189 | [x] | `/module-market` | ModuleMarket | 功能模块市场 | 否 | `views/moduleMarket/Market.vue` | `src/router/modules/moduleMarket.js` | - |
| 190 | [x] | `/module-market/detail/:key` | ModuleMarketDetail | 模块详情 | 否 | `views/moduleMarket/Detail.vue` | `src/router/modules/moduleMarket.js` | - |
| 191 | [x] | `/module-market/my` | ModuleMy | 我的模块 | 是 | `views/moduleMarket/MyModules.vue` | `src/router/modules/moduleMarket.js` | - |
| 192 | [x] | `/module-market/orders` | ModuleOrders | 我的订单 | 是 | `views/moduleMarket/Orders.vue` | `src/router/modules/moduleMarket.js` | - |
| 193 | [x] | `/subscription-wall` | SubscriptionWall | 订阅续费 | 是 | `views/subscription/Wall.vue` | `src/router/modules/moduleMarket.js` | - |
| 194 | [x] | `/register` | Register | 商户注册 | 否 | `views/register/Register.vue` | `src/router/modules/moduleMarket.js` | - |
| 195 | [x] | `/objection/list` | ObjectionList | 异议处理 | 是 | `views/objection/List.vue` | `src/router/modules/objection.js` | - |
| 196 | [x] | `/observability-dashboard` | ObservabilityDashboard | AI 观测与渠道健康 | - | `views/observabilityDashboard/Index.vue` | `src/router/modules/observabilityDashboard.js` | - |
| 197 | [x] | `/oneid/list` | OneIDList | OneID 列表 | 是 | `views/oneid/List.vue` | `src/router/modules/oneid.js` | - |
| 198 | [x] | `/oneid/conflicts` | OneIDConflicts | 身份冲突解决 | 是 | `views/oneid/Conflicts.vue` | `src/router/modules/oneid.js` | - |
| 199 | [x] | `/oneid/merge-rules` | OneIDMergeRules | 合并规则配置 | 是 | `views/oneid/MergeRuleConfig.vue` | `src/router/modules/oneid.js` | - |
| 200 | [x] | `/operationLog/list` | OperationLogList | 操作日志 | 是 | `views/operationLog/List.vue` | `src/router/modules/operationLog.js` | - |
| 201 | [x] | `/operationLog/enhanced` | OperationLogEnhanced | 操作日志(增强) | 是 | `views/operationLog/Enhanced.vue` | `src/router/modules/operationLog.js` | - |
| 202 | [x] | `/ops-overview` | OpsOverview | 运维总览 | - | `views/OpsOverview/Index.vue` | `src/router/modules/ops.js` | - |
| 203 | [x] | `/sales-cockpit` | SalesCockpitIndex | AI 销冠驾驶舱 | - | `views/SalesCockpit/Index.vue` | `src/router/modules/ops.js` | - |
| 204 | [x] | `/dashboard/drafts` | OrderDraftList | 订单草稿 | 是 | `views/orderDraft/List.vue` | `src/router/modules/orderDraft.js` | - |
| 205 | [x] | `/dashboard/drafts/:id` | OrderDraftDetail | 草稿详情 | 是 | `views/orderDraft/Detail.vue` | `src/router/modules/orderDraft.js` | - |
| 206 | [x] | `/system/permissions` | PermissionPanel | permission.title | 是 | `views/system/PermissionPanel.vue` | `src/router/modules/permission.js` | - |
| 207 | [x] | `/persona/list` | PersonaList | 销冠画像 | 是 | `views/persona/List.vue` | `src/router/modules/persona.js` | - |
| 208 | [~] | `/platformAccount/list` | PlatformAccountList | 渠道账号 | 是 | `-` | `src/router/modules/platformAccount.js` | - |
| 209 | [x] | `/qq/account` | QQAccount | 机器人账号 | - | `views/qq/account.vue` | `src/router/modules/qq.js` | - |
| 210 | [x] | `/qq` | QQBot | QQ 机器人 | - | `-` | `src/router/modules/qq.js` | - |
| 211 | [x] | `/system/rag-account` | RagProductAccountConfig | RAG 账号配置 | 是 | `views/RagProductConfig/AccountConfig.vue` | `src/router/modules/ragProductConfig.js` | - |
| 212 | [x] | `/system/rag-product` | RagProductManagement | RAG 产品管理 | 是 | `views/RagProductConfig/RagProductManagement.vue` | `src/router/modules/ragProductConfig.js` | - |
| 213 | [x] | `/reachPipeline/list` | ReachPipelineList | 触达Pipeline | - | `views/reachPipeline/List.vue` | `src/router/modules/reachPipeline.js` | - |
| 214 | [x] | `/reachPipeline/editor/:id?` | ReachPipelineEditor | Pipeline 编辑 | 是 | `views/reachPipeline/Editor.vue` | `src/router/modules/reachPipeline.js` | - |
| 215 | [x] | `/reachPipeline/deferred-outbound` | ReachDeferredOutbound | 延迟出站管理 | 是 | `views/reachPipeline/DeferredOutbound.vue` | `src/router/modules/reachPipeline.js` | - |
| 216 | [x] | `/system/roles` | RoleList | role.title | 是 | `views/system/RoleList.vue` | `src/router/modules/role.js` | - |
| 217 | [x] | `/sales-workbench` | SalesWorkbenchIndex | 销售工作台 | 是 | `views/salesWorkbench/Index.vue` | `src/router/modules/salesWorkbench.js` | - |
| 218 | [x] | `/scriptTemplate/list` | ScriptTemplateList | 话术库 | 是 | `views/scriptTemplate/List.vue` | `src/router/modules/scriptTemplate.js` | - |
| 219 | [x] | `/scriptTemplate/ab-stats` | ScriptTemplateAbStats | 话术AB测试 | 是 | `views/scriptTemplate/AbStats.vue` | `src/router/modules/scriptTemplate.js` | - |
| 220 | [x] | `/securityAudit/list` | SecurityAuditList | 安全审计 | 是 | `views/securityAudit/List.vue` | `src/router/modules/securityAudit.js` | - |
| 221 | [x] | `/shortLink` | ShortLink | 短链管理 | - | `views/shortLink/List.vue` | `src/router/modules/shortLink.js` | - |
| 222 | [x] | `/shortLink/stats` | ShortLinkStats | 短链统计 | - | `views/shortLink/Stats.vue` | `src/router/modules/shortLink.js` | - |
| 223 | [x] | `/sms/list` | SmsList | 短信列表 | - | `views/sms/List.vue` | `src/router/modules/sms.js` | - |
| 224 | [x] | `/sms/drafts` | SmsDrafts | 短信草稿 | - | `views/sms/Drafts.vue` | `src/router/modules/sms.js` | - |
| 225 | [x] | `/sms/jobs` | SmsJobs | 短信任务 | - | `views/sms/Jobs.vue` | `src/router/modules/sms.js` | - |
| 226 | [x] | `/sms/config` | SmsConfig | 短信配置 | - | `views/sms/Config.vue` | `src/router/modules/sms.js` | - |
| 227 | [x] | `/sopAgent/list` | SopAgentList | 销冠 SOP 智能体 | 是 | `views/sopAgent/List.vue` | `src/router/modules/sopAgent.js` | - |
| 228 | [x] | `/sop-template` | SOPTemplate | SOP 模板库 | - | `views/sopTemplate/Index.vue` | `src/router/modules/sopTemplateKb.js` | - |
| 229 | [x] | `/sop-template/list` | SOPTemplateList | SOP 模板列表 | - | `views/sopTemplate/List.vue` | `src/router/modules/sopTemplateKb.js` | - |
| 230 | [x] | `/sop-template/market` | SOPTemplateMarket | SOP 模板市场 | - | `views/sopTemplate/Market.vue` | `src/router/modules/sopTemplateKb.js` | - |
| 231 | [x] | `/sop-template/editor` | SOPTemplateEditor | SOP 模板编辑 | - | `views/sopTemplate/Editor.vue` | `src/router/modules/sopTemplateKb.js` | - |
| 232 | [x] | `/sop-template/editor/:id` | SOPTemplateEditorEdit | SOP 模板编辑 | - | `views/sopTemplate/Editor.vue` | `src/router/modules/sopTemplateKb.js` | - |
| 233 | [ ] | `/supplyChain/config` | SupplyChainConfig | 供应链智能体 | 是 | `views/supplyChain/SupplyChainConfig.vue` | `src/router/modules/supplyChain.js` | - |
| 234 | [x] | `/system/config` | SystemConfig | 站点设置 | 是 | `views/system/Config.vue` | `src/router/modules/system.js` | - |
| 235 | [~] | `/system/obs-config` | SystemObsConfig | 存储配置 | 是 | `views/system/ObsConfig.vue` | `src/router/modules/system.js` | - |
| 236 | [x] | `/system/material-library` | SystemMaterialLibrary | 素材库 | 是 | `views/system/MaterialLibrary.vue` | `src/router/modules/system.js` | - |
| 237 | [x] | `/system/monitor` | SystemMonitor | 监控 | 是 | `views/system/Monitor.vue` | `src/router/modules/system.js` | - |
| 238 | [x] | `/system/trace` | TraceMonitor | 链路追踪 | 是 | `views/system/TraceMonitor.vue` | `src/router/modules/system.js` | - |
| 239 | [x] | `/system/guide` | SystemGuide | 使用引导 | 是 | `views/system/Guide.vue` | `src/router/modules/system.js` | - |
| 240 | [x] | `/system/rag-overview` | RagOverview | RAG概览 | 是 | `views/system/RagOverview.vue` | `src/router/modules/system.js` | - |
| 241 | [x] | `/system/automation-hub` | AutomationHub | 自动化中心 | 是 | `views/system/AutomationHub.vue` | `src/router/modules/system.js` | - |
| 242 | [x] | `/system/config-params` | ConfigParams | 动态阈值参数 | 是 | `views/system/ConfigParams.vue` | `src/router/modules/system.js` | - |
| 243 | [x] | `/system/dictionaries` | SystemDictionaries | 业务字典 | 是 | `views/system/DictionaryManager.vue` | `src/router/modules/system.js` | - |
| 244 | [x] | `/system/feature-flags` | SystemFeatureFlags | 功能开关 | 是 | `views/system/FeatureFlags.vue` | `src/router/modules/system.js` | - |
| 245 | [x] | `/system/ltc-config` | LTCConfig | LTC 运营开关 | 是 | `views/system/LTCConfig.vue` | `src/router/modules/system.js` | - |
| 246 | [x] | `/system/users` | SystemUserList | systemUser.title | 是 | `views/system/UserList.vue` | `src/router/modules/systemUser.js` | - |
| 247 | [x] | `/tagSegmentation/list` | TagSegmentationList | 标签分层 | 是 | `views/tagSegmentation/List.vue` | `src/router/modules/tagSegmentation.js` | - |
| 248 | [x] | `/telegram/account` | TelegramAccount | 机器人账号 | - | `views/telegram/account.vue` | `src/router/modules/telegram.js` | - |
| 249 | [x] | `/telegram/gate` | TelegramGate | 入群管控 | - | `views/telegram/gate.vue` | `src/router/modules/telegram.js` | - |
| 250 | [x] | `/telegram` | Telegram | TG 机器人 | - | `-` | `src/router/modules/telegram.js` | - |
| 251 | [x] | `/template-market` | TemplateMarket | 模板/技能市场 | 否 | `views/templateMarket/Market.vue` | `src/router/modules/templateMarket.js` | - |
| 252 | [x] | `/template-market/my` | TemplateMarketMy | 我的发布/订单 | 是 | `views/templateMarket/MyWorkspace.vue` | `src/router/modules/templateMarket.js` | - |
| 253 | [x] | `/template-market/review` | TemplateMarketReview | 发布审核 | 是 | `views/templateMarket/ReviewConsole.vue` | `src/router/modules/templateMarket.js` | - |
| 254 | [x] | `/tiktok/list` | TikTokList | TikTok卡片 | 是 | `views/tiktokCard/List.vue` | `src/router/modules/tiktok.js` | - |
| 255 | [x] | `/tiktok/stats` | TikTokStats | TikTok统计 | 是 | `views/tiktokCard/Stats.vue` | `src/router/modules/tiktok.js` | - |
| 256 | [x] | `/tiktok-card-stats/:id` | TikTokCardStats | TikTok卡片统计 | 是 | `views/tiktokCard/CardStats.vue` | `src/router/modules/tiktok.js` | - |
| 257 | [x] | `/tiktok` | TikTok | TikTok | - | `-` | `src/router/modules/tiktok.js` | - |
| 258 | [x] | `/confidence/panel` | ConfidencePanel | 置信度运营 | 是 | `views/confidence/Panel.vue` | `src/router/modules/tuning.js` | - |
| 259 | [x] | `/humanize/panel` | HumanizePanel | 拟人度评估 | 是 | `views/humanize/Panel.vue` | `src/router/modules/tuning.js` | - |
| 260 | [x] | `/feedbackLoop/panel` | FeedbackLoopPanel | 反馈学习闭环 | 是 | `views/feedbackLoop/Panel.vue` | `src/router/modules/tuning.js` | - |
| 261 | [x] | `/unknown-questions` | UnknownQuestionList | 未知问题运营 | 是 | `views/unknownQuestion/List.vue` | `src/router/modules/unknownQuestion.js` | - |
| 262 | [x] | `/userSegment/list` | UserSegmentList | 用户分层 RFM | 是 | `views/userSegment/List.vue` | `src/router/modules/userSegment.js` | - |
| 263 | [x] | `/userSegment/rfm-matrix` | RfmMatrix | RFM 矩阵 | 是 | `views/userSegment/RfmMatrix.vue` | `src/router/modules/userSegment.js` | - |
| 264 | [x] | `/userSegment/builder` | UserSegmentBuilder | 分层规则构建 | 是 | `views/userSegment/Builder.vue` | `src/router/modules/userSegment.js` | - |
| 265 | [ ] | `/wecom/application` | WeComApplication | 企业微信自建应用 | 是 | `views/channels/WeComApplications.vue` | `src/router/modules/wecom.js` | - |
| 266 | [ ] | `/wecom` | WeCom | 企业微信自建应用 | 是 | `-` | `src/router/modules/wecom.js` | - |
| 267 | [x] | `/wecomAccount/list` | WecomAccountListLegacy | 渠道账号 | 是 | `-` | `src/router/modules/wecomAccount.js` | - |
| 268 | [x] | `/wecomAccount/data` | WecomAccountDataLegacy | 渠道账号 | 是 | `-` | `src/router/modules/wecomAccount.js` | - |
| 269 | [ ] | `/wecomcs/account` | WeComCSAccount | 企业微信客服 | 是 | `views/channels/WeComCSAccounts.vue` | `src/router/modules/wecomcs.js` | - |
| 270 | [ ] | `/wecomcs` | WeComCS | 企业微信客服 | 是 | `-` | `src/router/modules/wecomcs.js` | - |
| 271 | [x] | `/whatsapp/account` | WhatsappAccount | 账号管理 | - | `views/whatsapp/WhatsappAccount.vue` | `src/router/modules/whatsapp.js` | - |
| 272 | [x] | `/whatsapp/drafts` | WhatsappDrafts | 草稿箱 | - | `views/whatsapp/WhatsappDrafts.vue` | `src/router/modules/whatsapp.js` | - |
| 273 | [x] | `/whatsapp/jobs` | WhatsappJobs | 群发 | - | `views/whatsapp/WhatsappJobs.vue` | `src/router/modules/whatsapp.js` | - |
| 274 | [x] | `/whatsapp/lead-group-selection` | LeadGroupSelection | 从线索库选择群体 | 是 | `views/whatsappBot/LeadGroupSelection.vue` | `src/router/modules/whatsapp.js` | - |
| 275 | [x] | `/whatsapp/group-messaging` | BulkMessaging | 批量消息发送 | 是 | `views/whatsappBot/BulkMessaging.vue` | `src/router/modules/whatsapp.js` | - |
| 276 | [~] | `/whatsapp/bulk-matrix` | WhatsappBulkMatrix | 群发矩阵 | 是 | `views/whatsapp/BulkMatrix.vue` | `src/router/modules/whatsapp.js` | - |
| 277 | [x] | `/whatsapp` | Whatsapp | WhatsApp 社群 | - | `-` | `src/router/modules/whatsapp.js` | - |
| 278 | [x] | `/whatsapp-cloud` | WhatsappCloud | WhatsApp Cloud | - | `views/whatsappCloud/WhatsappCloudAccount.vue` | `src/router/modules/whatsappCloud.js` | - |
| 279 | [x] | `/workflow-orchestrator/list` | WorkflowOrchestratorList | 工作流编排 | 是 | `views/workflowOrchestrator/List.vue` | `src/router/modules/workflowOrchestrator.js` | - |
| 280 | [x] | `/workflow-orchestrator/editor/:workflow_id` | WorkflowOrchestratorEditor | 工作流编辑 | 是 | `views/workflowOrchestrator/Editor.vue` | `src/router/modules/workflowOrchestrator.js` | - |
| 281 | [x] | `/workflow-orchestrator/execution/:id` | WorkflowOrchestratorExecution | 执行详情 | 是 | `views/workflowOrchestrator/Execution.vue` | `src/router/modules/workflowOrchestrator.js` | - |
| 282 | [~] | `/xianyuCard` | XianyuCard | 闲鱼卡片 | - | `views/xianyuCard/List.vue` | `src/router/modules/xianyuCard.js` | - |
| 283 | [x] | `/xianyu/stats` | XianyuStats | 闲鱼卡片统计 | - | `views/xianyuCard/Stats.vue` | `src/router/modules/xianyuCard.js` | - |
| 284 | [x] | `/xianyu-card-stats/:id` | XianyuCardStats | 闲鱼卡片详情统计 | - | `views/xianyuCard/CardStats.vue` | `src/router/modules/xianyuCard.js` | - |
| 285 | [x] | `/xiaohongshuCard` | XiaohongshuCard | 小红书卡片 | - | `views/xiaohongshuCard/List.vue` | `src/router/modules/xiaohongshuCard.js` | - |
| 286 | [x] | `/xiaohongshu/stats` | XiaohongshuStats | 小红书卡片统计 | - | `views/xiaohongshuCard/Stats.vue` | `src/router/modules/xiaohongshuCard.js` | - |
| 287 | [x] | `/xiaohongshu-card-stats/:id` | XiaohongshuCardStats | 小红书卡片详情统计 | - | `views/xiaohongshuCard/CardStats.vue` | `src/router/modules/xiaohongshuCard.js` | - |

## 进度

- 已验证无错误 `[x]`：**256** 条
- 已验证·设计内拒绝 `[~]`：**22** 条
- 待点验 `[ ]`：**9** 条
- 已点出缺陷 `[!]`：**0** 条
- 任务六已写页面导览 `G`：**0** 条
