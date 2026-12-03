# Implementation Plan：渠道账号消息策略与可靠交付

日期：2026-12-02。规格：[spec.md](spec.md)。沿用当前工作树，定向提交本轮文件，不移动并行会话的feature指针。

## Summary

先补账号策略的数据与界面闭环，再统一回复门禁、实现线索持久周期，随后修复Bridge下行状态机并验证SageX契约、服务端承载和收件箱。已有outbox保持唯一发送权威。先做独立故障审查，再按故事实现与验证。

## Technical Context

- 语言与依赖：仓库锁定的Go/GORM/PostgreSQL、Vue3/Element Plus/Vitest、MV3原生JavaScript、SageX Kotlin/Room/WorkManager。
- 存储：账号策略八字段；线索周期与消息收据；Bridge chrome.storage耐久提交记录和ACK信封。
- 测试：Go单元与隔离PostgreSQL集成、Vitest、Gradle单测、ego-browser逐元素验收、隔离并发压测。
- 性能边界：数据库事务只做领取/落库，不持锁调用LLM；创建任务前执行全局及租户admission，持久待办承接满载，不创建溢出goroutine，空闲会话worker回收。消息落库与ACK不等待模型槽位。交付报告写实测延迟、吞吐、错误及资源，不能臆定生产容量。

## Constitution Check

保持五层职责；service不写SQL；repository使用GORM、显式tenant scope；模型为纯数据；并发使用SafeGo；新代码无功能性注释。所有新用户文案进入i18n，账号策略提供页面导览、空态指引、字段提示。不得覆盖已存在的未提交变更，不发送真实客户测试消息。

## Phase 1：账号策略

`model/channel_account.go`、`dto/channel.go`、`dto/channel_catalog.go`提供八字段，保存请求用指针。`service/channel_account.go`及`channel_account_mgmt.go`共享校验与映射，避免两保存口漂移。新增版本迁移，按现有registry注册；存量布尔默认false、回复阈值默认1、线索阈值默认20/2。群聊与单聊的回复、线索阈值各自仅在对应开关开启时显示，关闭后保留值。

`user-web/src/views/channels/account-manage.vue`展示四开关及条件阈值，表单重置与编辑填充保留false和自定义值。引导与全部现有locale同步；不重写整份locale，保留其他会话修改。既有六字段闭环已验证；2026-12-03 增补的两个独立回复阈值需另做红绿测试与往返验证。

## Phase 2：统一门禁与线索周期

新增账号策略服务，输入显式包含namespace、platform、canonical account、IsGroup。平台账号必须经持久关联解析到渠道账号，禁止把两个命名空间相同数字视为同一账号。已解析账号必须状态启用、相应agent绑定且对应群/单聊开关开启。直连webhook、中台、channel-owned及recheck触发都执行同一判断；解析失败停止自动触发，不做legacy放行。SageX当前仅采集上报，没有可靠代发执行器，不因打开回复开关而承诺其自动代发。

新增线索周期repository，scope为tenant+canonical channel account+platform+group/DM+conversation。每条真实MessageHub收据唯一；登记与阈值判断短事务串行化，同一scope只有一个在途周期。稳定cycle_id作为判定及副作用幂等身份，lease_token每次接管轮换，二者不得混用。领取冻结消息ID清单与策略/绑定配置，失败重试保持同一周期与冻结集合，期间新消息留下一轮。续租必须检查scope+cycle_id+lease_token；失租取消模型请求，旧响应不得发布结果。模型接口不支持幂等时可能重做计算，但只允许当前租约提交一次结果。

恢复机制以合格权威消息和receipt的anti-join重建遗漏收据，不依赖最大ID、新鲜度窗口或进程内queue。资格保存live/history、方向、系统标记及策略生效边界；历史补录和关闭期间消息不累计，重新开启只接纳新到的合格消息。真实同内容不同事件分别计数。完整有效判定（含正常无线索）才消费精确冻结集合；模型错误产生的degraded judgement仅审计，不消费。判定唯一键、收据消费和副作用恢复检查点在同一事务提交；业务结果按cycle_id幂等恢复，persistLead必须返回错误，旧租约不得落库。异步Enqueue成功与Bridge task completed均不等于分析成功。内容去抖、forced tail及旧60秒尾判不得绕过条数门禁。

新增按冻结ID集合构造不可变快照的接口，读取本周期全部消息并加此前多轮背景；prompt、检测、证据及ContextView共用快照，禁止分别取最近20/100条。超预算按覆盖ID分块分析并合并，或持久分层摘要及原文证据映射；不得由assembler静默裁掉周期消息。群名和昵称以结构化低信任数据传递，不插入指令。群消息移除无条件skip，但保留所有权、媒体及系统消息过滤。

## Phase 3：Bridge交付状态机

`downlink.js`使用完整ACK信封逐项保存msg_id、原始ACK会话、platform、账号、status、claim标识和attempt，按服务端/tenant/渠道/账号隔离持久键。不能仅按msg_id建fence map。缺失、部分缺失或冲突的scope/claim不降级写入；旧客户端必须升级才可自动代发，服务端不得继续发出其无法安全确认的任务。重试保持failed/unknown等原始状态；缓存补ACK与动作路径也传递当前认领信息。

复用服务端现有outbox增加fenced提交许可：pending→inflight→committing→sent/failed/unknown。客户端发送前耐久写入intent，再以完整scope+当前claim申请committing，许可成功后才允许点击/Enter。只有未进入committing的过期领取可回pending；committing过期转unknown，SSE和轮询均不得重新认领，解决另一个实例重复发送。确认提交后保存submitted；恢复遇到intent/结果不明时不自动重发。配置代次绑定在途任务，身份变化中止尚未提交的操作。传递AbortSignal到排队、打开会话、输入与提交前，超时阻止迟到操作继续点击。已经进入不可逆提交的超时记unknown，保留对账证据。

`dom.js`一次enhancedClick只产生一次click；明确目标时空会话/断言异常均停止提交。暂时定位不到与已证实目标不存在分开。`sanitize.js`按UTF-8字节预算保留完整码点，补中文、emoji、换行边界测试，不改变平台DOM选择器。

## Phase 4：服务端与收件箱、SageX

核验既有outbox所有ACK路径的完整身份与栅栏，旧租约ACK不终结新认领；使用现有状态字段表达未知，禁止失联自动重发不可逆动作。核验上报持久化/去重/限流顺序，补并发和失败重试测试。WebSocket事件补足平台+账号+会话身份并核对前端按同一scope更新、断线补拉。

SageX两应用先运行现有Room/ACK/配置栅栏单测；补通知快照重叠、安装身份隔离与乱序到达的缺失测试。通知无法提供真实账号/会话身份时显式保留来源与置信边界，不用昵称冒充可验证唯一ID，不修改无依据的渠道标识。

## Verification

每故事先补失败行为用例，再实现，运行相关测试并定向提交。最终运行Go build/vet及层次/gorm/goroutine/架构门、Go相关与全量测试；SPA与Bridge各自lint/test/build；两应用Gradle单测。数据库只用隔离测试端口8217。API验证脚本存在则执行。UI只用ego-browser逐元素、留下快照/截图证据。

故障矩阵覆盖重复上报、同ID不同scope、ACK丢失/迟到/栅栏缺失、重启、账号切换、存储失败、超时迟到、模型失败、在途新消息、并发阈值、长周期上下文、中文emoji、断线恢复。二审与converge发现的问题记录在本feature任务内，全部完成后更新验证报告、定向提交并按仓库发布流程交付。

## Complexity Tracking

持久周期表与逐消息收据为跨进程条数语义所需；只用内存map或最大ID无法覆盖重启与晚提交。Bridge本地提交记录为UI不可逆动作的恢复保护，不构成第二个服务端发送权威。

二审修订及验收落点见[design-review.md](design-review.md)，七项P1必须逐项关闭；测试建议不是已通过证据。
