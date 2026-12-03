# Bug Assessment: canonical 出站身份与消息索引不一致

- **Slug**: outbound-schema-compat-20261203（采用本轮分支用途，原目录不存在）
- **Created**: 2026-12-03
- **Source**: 用户原 11 项任务授权；主代码审查确认 F1 技术结论并指定先施工 F1；原只读报告 eleven-release-migration-review-20261203.md 保持不变
- **Verdict**: valid（静态证据确定，运行复现 not-run）
- **Severity**: high / P1
- **Baseline**: master `8ea74ef0ddfab1f9a15344e500d2a4d5d9c6122a`
- **Branch**: fix/outbound-schema-compat-20261203
- **Worktree**: /private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/outbound-schema-compat-20261203

## Report

用户原 11 项授权是任务来源；F1/F2 成立及先形成 F1 可审查模块是主代码审查的技术判断，不记作用户另行确认。F2/F3 不施工。保持跨账号同 msg_id 的独立性，前查、冲突与重读范围必须一致；旧二进制自动回滚不恢复六列索引，必须提供具体、无丢数据的条件回退操作与验证。第一检查点禁止生产 DDL/DML、重 Go、测试 DB、npm、浏览器及继续派 agent；后续资源移交见下方追加评估。

## Symptom

生产旧五列唯一索引在启动时升级为 `(tenant_id, platform, account_id, msg_id, conversation_id, direction)` 后，PrepareOutbound 仍使用旧五列 ON CONFLICT，首次创建报 42P10。已有别的账号同消息时，旧前查又会取到错误账号并拒绝正常发送；冲突后的旧重读还绕过 correlation/group 校验。

## Reproduction

1. 在专用测试库建立 MessageHub 模型并规范化为六列索引，调用 PrepareOutbound 创建新出站消息；旧实现的 INSERT 应报 42P10。
2. 两个账号共用平台、msg_id、conversation_id、direction；分别创建并重放，必须产生两行且重放返回各自行。
3. 首次查询返回不存在后，安排另一写入提交同账号 canonical 行；本次 INSERT DO NOTHING 后必须重读同账号，并拒绝 correlation 或群聊范围漂移。
4. 专用测试库模拟旧三/四/五列索引，运行既有升级用例，确认六列索引、跨账号写入和原行完整保留。
5. 专用测试库分别验证零旧键重复时条件回退成功、有跨账号旧键重复时原子拒绝且所有行及六列索引保留。

本轮以上数据库复现全部 not-run，等待主智能体移交资源；不是 observed red/green。

## Suspected Code Paths

- `user-server/internal/repository/outbound_lifecycle.go:45`：PrepareOutbound；`:61`、`:79`、`:89` 三处身份均缺 account_id；重读未校验。
- `user-server/internal/pkg/db/migrate.go:1138`：已有事务式旧索引升级，`:1158` 目标六列，失败仅 warning 并保留旧索引。
- `user-server/internal/pkg/db/message_hub_account_index_test.go:31`：现有四种旧形状升级、重入及保留数据测试；本轮复用，不改迁移行为。
- `deploy/deploy-api.sh:169`：只回退二进制/镜像，health ok 不证明出站兼容。
- `user-server/internal/repository/outbound_lifecycle_account_scope_test.go:13`：现有新建、跨账号、重放与前查拒绝漂移用例。

## Root Cause Hypothesis

置信度 high。账号键已经进入模型、索引迁移及延迟出站，但 canonical 出站的冲突推断和读取身份没有同步。PostgreSQL 无法用六列唯一性推断五列冲突目标；只改 ON CONFLICT 仍会保留错误前查与不安全重读。

## Proposed Remediation

**Preferred**：只改现役 repository 一个运行文件。前查与重读共用一个局部查询，显式六列等值条件；两条路径统一校验 correlation、account、IsGroup、GroupID。ON CONFLICT 采用同一六列；以 RowsAffected 判断 DO NOTHING，并重读验证，不吞任何数据库错误。不改传输、service、main、模型或租户登记。

已有迁移覆盖旧三/四/五列到六列的升级及事务回滚，本模块不需要改变索引定义。若升级失败而保留旧索引，新仓储仍应原样返回 42P10，不能用五列 fallback 掩盖失败。发布必须检查真实索引形状及新建/重放，而不能只看健康接口。

**Alternatives**：保留或补回更强五列键会重新破坏跨账号身份，拒绝；无目标 DO NOTHING 或捕获 42P10 后继续发送不能修复 schema 合约，拒绝。重写整个迁移框架、部署流程不是当前最小修复范围。

**Files likely to change**：

- `user-server/internal/repository/outbound_lifecycle.go`
- `user-server/internal/repository/outbound_lifecycle_account_scope_test.go`
- `user-server/internal/pkg/db/message_hub_schema_rollback_test.go`（新增，只验证条件回退 SQL）
- 本目录的 `assessment.md`、`fix.md`、`test.md`、`rollback.md`、`legacy-rollback.sql`、`verify-message-schema.sql`

**Tests to add or update**：

- 保留现有 AccountScopedIdentity 用例，补 tenant/platform/conversation/direction 隔离与输入租户拒绝。
- 用真实 PG 写入与 GORM 查询完成后的单次插入屏障，确定触发 DO NOTHING/重读，覆盖匹配、correlation 漂移、group 漂移及更早 ID 的别账号行。
- 删除测试库目标索引，确认原始 SQLSTATE 42P10 通过错误链返回；清理恢复测试 schema。
- 执行同一回退 SQL：零旧键重复成功且可重复执行；合法跨账号重复或非预期索引时失败回滚，不删不改业务行。
- 既有 MessageHubAccountIndex 升级和失败保旧测试一并列入移交命令。

## Risks & Considerations

- 旧迁移仍有锁等待/DDL 失败与 warning 后继续启动的既有风险；本轮不宣称解决启动 schema gate。
- 旧二进制 fd7a8989 不能直接搭配六列索引。无损降到旧五列只允许在全体消息写入者停写后、同一 ACCESS EXCLUSIVE 事务内重新检查旧键无重复并切换索引。不得删除/合并/重写消息以凑出可回退状态。
- 这个五列回退是暂时放弃新版能力的旧版本恢复操作，绝不作为新版兼容层。新能力仍必需时，或旧键已有重复时，只能保留六列并使用经过验证的账号兼容二进制/向前修复；没有通用无损五列降级。
- 必须停掉所有写入者并保持停写至旧二进制和索引验证完毕；SQL 的锁只覆盖事务，不能替代停写。
- 发布器需要主评估：至少在恢复旧二进制之前停止目标 API/全部写入者、执行受控条件回退并验证；遇到重复/未知形状/锁超时必须保持停写，禁止继续旧二进制自动回退，禁止以 health ok 报成功。建议触碰范围限 `deploy/deploy-api.sh` 的 rollback 分支及其定向测试，先评估再授权施工。本轮不改发布器，现发布命令暂不可据此判安全。
- 其他会话独占 Go/测试 PG/ego；本轮先写测试再实现，红绿均未执行，整体结果必须 partial。只运行 gofmt 只读、git diff 和轻量静态检查。
- 每个修改文件全文审阅并用 patch 编辑；仅人工删除 outbound_lifecycle.go 自身的说明性注释，不扩全仓清理。

## Open Questions

无阻塞实现的产品问题。运行红绿、升级/回退实测、发布器范围评估与主分支集成由主智能体在资源移交后续接；本轮不合并、不推送、不发布。

## Assessment Checks

已读取 assess/fix/test 命令体；`.specify/extensions.yml` 不存在，无阶段 hooks。已 git fetch --all --prune；两远端 master 均为 fea3b8ddb，本地 master 包含它们并为上述基线。主仓仅他人 webhook_wechat_fix_test.go 修改，未带入工作树。

## F1 追加评估：启动拒绝与自动回退边界（2026-12-03）

主已全文审查固定提交 b60016cbc 的九个文件，允许继续仓储方案，明确当前不能合入或发布。本追加仍是同一个 F1 的 assess 阶段，保留上述首检查点评估记录；不是 F2 或整个发布框架重写。主已授权下列最小扩展，无需再次审批。

### 根因与调用链

- `cmd/api/main.go` 在启动任务和 HTTP 服务之前同步调用 `db.AutoMigrate()`，没有吞掉该调用的 panic。现有 AutoMigrate 的不可容忍失败、租户索引规范化与登记表失败均 panic；F1 可沿用这个出口，不必改 main。
- `postMigrateMessageHubUniqueIndex` 将事务错误记 warning；verifyUniqueIndex/未知形状分支甚至返回 nil，允许提交已经删除旧约束的事务。现 `indexShapeMatches` 去掉 tenant_id 后比较列，不能严格证明六列，也不核验 valid/ready/表达式/include。
- `deploy-api.sh` 没有记录部署前消息索引身份，失败后直接 cp 旧二进制并启动。镜像 fallback 又执行 `compose --build`，实际重建自磁盘二进制，不能证明恢复了旧镜像。

静态置信度 high；尚无运行复现。迁移任一事务/目录读取错误必须沿错误链返回并 panic；任何最终缺失、不唯一、无效、不就绪、非立即、partial、表达式、include 或未知列集必须拒启。已知旧三至五列允许事务升级，初始缺失允许创建，但最终重新读取必须严格为含 tenant_id/account_id 的六列，不能把未创建成功的缺失状态当成功。

### 最小方案与取舍

1. 新增 message_hub 专用迁移函数，锁内检查目录、只接受已知有效旧形状或准确六列，事务内清除两把已知窄旧键、必要时换六列，并重新校验。所有错误返回；启动钩子统一 panic，成功才记 ready。失败事务保旧、保行，无数据清重。不改其他域迁移、main、模型或传输。
2. 选择“拒绝自动跨 schema 回退 + 既有人工条件回退”，不实现自动生产 DDL。发布前从既有 mtk-postgres/user_db 路径只读取得实际身份及唯一索引定义指纹，与备份二进制 SHA256 一起留存。rollback 先停目标服务，再只读核对当前身份；只允许已知五列/六列且与部署前记录完全一致时恢复同一备份。未知、缺失、读取失败或身份变化时保持目标服务停止并明确失败，绝不复制/启动旧二进制。
3. 旧镜像 fallback 无独立有效恢复语义，删除该分支；备份恢复、重建或健康失败均再次停止目标服务并失败。脚本不执行 message_hub DDL/DML、不清历史数据。外部写入者及全版本兼容性继续由既有条件回退文档约束。

自动切回五列需要全 writer 停写、数据碰撞判断、旧二进制演练等，扩大自动化边界且不能总是无损；本轮选择保数据、拒绝跨 schema 的方案。精确相等是保守兼容条件，可能拒绝实际兼容的变化，但不会以猜测放行。

### 追加 Files likely to change

- `user-server/internal/pkg/db/migrate.go`：仅 message_hub 钩子与专用旧形状函数。
- `user-server/internal/pkg/db/message_hub_identity.go`（新增）：事务迁移与严格目录校验。
- `user-server/internal/pkg/db/message_hub_account_index_test.go`：升级及失败保旧用例改为断言拒启。
- `user-server/internal/pkg/db/message_hub_startup_gate_test.go`（新增）：成功、错误链、非法形状及真实启动接线回归；真实执行部署只读 SQL。
- `user-server/internal/pkg/db/index_shape_batchm7_test.go`：只更新与新启动拒绝契约冲突的同名非唯一索引断言及清理路径。
- `deploy/deploy-api.sh`：部署前 schema 留证、rollback 接线及无效 fallback 收口。
- `deploy/message_hub_schema.sh`、`deploy/message_hub_schema.sql`（新增）：只读身份采样与精确比较。
- `deploy/deploy_api_rollback_test.sh`（新增）：在隔离目录通过 stub 执行完整原部署入口，验证先后顺序及拒绝/停止分支。
- 本目录 `assessment.md`、`fix.md`、`test.md`、`rollback.md`：追加过程与真实证据，不覆盖首检查点历史。

### 验证与资源

先写回归再实现。shell 用受控 PATH stub，真实入口走到 rollback，不调用真实 Go、SSH、Docker、网络或发布；覆盖相同五列/六列可回退、五转六拒绝、前后读取失败、未知形状、停服务/备份/恢复/重建/健康失败，证明旧复制及启动始终在 guard 之后。

Go/PG 已收到主明确独占移交；实际运行前仍检查进程，并按 Makefile 模式安全加载主仓 .env 或现有测试容器密码到子进程、运行既有认证预检。仅 127.0.0.1:8217、testutil 租赁槽位；GOMAXPROCS=2、-p 1、命令串行、共享 GOCACHE，不手动重建共享库。先 test.md 的真实 red/green、升级、条件回退与新启动用例，再标准 repository/db 包相应范围。编译若被在途基线阻断，保留精确日志交主协调，不能改他人文件或用文件白名单冒充全包。未执行项仍 not-run，整体 partial，禁止生产操作、npm、ego、merge/push/deploy。

## F1 Continuation Result — 2026-12-03

已按授权实现 message_hub 启动迁移 fail-closed 与部署器 schema compatibility guard。真实专用 PG 认证预检 exit 0；旧仓储 overlay red 为 PostgreSQL `42P10`，当前仓储定向 green exit 0；message_hub 启动门聚焦集最终 exit 0；条件回退 SQL exit 0；标准 repository 包串行重跑 exit 0（92.74s）；标准 db 包修正后串行重跑 exit 0（325.34s）；部署器隔离全入口 stub 21/21 通过。所有上述数据库操作限定 `127.0.0.1:8217` 租赁槽位，未连接业务/生产实例。

完整 `go build -p 1 ./...` exit 1（18.86s）与正确 `go vet -p 1 ./...` exit 1（26.99s），诊断均来自本轮未触碰的在途 `internal/service/lead_mining.go` Service 字段缺失；vet 还报告未触碰的 `sagex_upload_test.go`、`account_message_gate_entry_test.go`、`lead_mining_p1_closure_test.go` 基线错误。此前两次 wrapper 参数误传实际执行 `go test ./...`，均保留原始日志，不作为 build/vet 证据；第一次耗时 987.65s，第二次 9.63s。首次 db 包重跑的唯一失败是新增测试错误期待，修正为已知旧五列升级后完整 db 包通过；过程详见 `test.md`。

当前 F1 代码与授权范围的专用验证已收口，但因完整 build/vet 被他人未提交基线阻断、fd7 真二进制/生产回退未执行、且没有合并/推送/发布，判定仍为 **partial**。保留所有未执行项为 not-run，不把局部绿测表述为整仓可合并或可发布。

## F1 Review Continuation Assessment — C1/I1/I2 — 2026-12-03

本次续作仅复核和处理独立只读审查报告中的 C1、I1、I2；不扩展到报告中的其它事项。原报告结论经当前分支代码核对成立：

- **C1**：`AutoMigrate` 注册租户 callback 后，将未标记 system scope 的包级 `DB` 传给 message_hub 迁移。隔离 callback 对引用租户表的 Raw/Exec 拒绝非 system scope；现有启动门测试预先给测试 DB 加了 system scope，不能复现该接线问题。修复应在迁移入口加 system scope，同时保留原 DB context 的取消/错误语义；新增租户模式 on、普通 DB 句柄、callbacks 已注册且 message_hub 在租户登记表中的真实专用 PG 测试。
- **I1**：部署器 allowlist 只承认 tenant 前缀的五列旧形状和 canonical 六列；与 Go 迁移列出的五种旧三/四/五列形状不一致。部署隔离矩阵应分别覆盖每个允许旧形状，并保持未知形状拒绝。
- **I2**：Go 目录状态仅记录 `condeferrable`，非延迟 UNIQUE constraint backing index 与普通唯一索引无法区分。迁移会将已知列形状判为可升级后执行 `DROP INDEX`，但 PostgreSQL 禁止直接删除 constraint-owned index。采用最小 fail-closed 方案：目录状态增加 constraint-backed 判据，应用迁移拒绝该索引形状并保留事务原状；部署 schema identity 同步记录该属性，deployer known allowlist 排除 constraint-backed index。新增真实租赁 PG 非延迟约束形状测试，断言启动拒绝且约束/index 保留。

### Continuation Files in Scope

- `user-server/internal/pkg/db/message_hub_identity.go`
- `user-server/internal/pkg/db/migrate.go`
- `user-server/internal/pkg/db/message_hub_startup_gate_test.go`
- `deploy/message_hub_schema.sh`
- `deploy/message_hub_schema.sql`
- `deploy/deploy_api_rollback_test.sh`
- 本目录 `assessment.md`、`fix.md`、`test.md`

当前检查发现主仓另有 Go compile 进程，且它正在使用不同的主仓路径；不终止、不干扰它，也不并发执行 Go。先完成 F1 范围内的评估/测试编辑及非 Go 隔离验证；真实 PG red/green 与本地 Go 包测试需在再次确认没有其它 Go compile/test/vet 进程后串行运行。仅允许使用既有专用测试实例 `127.0.0.1:8217`；禁止生产数据库、fd7 回退、merge、push、deploy、browser。整体状态仍为 partial，直至实际验证日志证实结果。

### Continuation Verification Result

Go red/green 与 `TestMessageHubAccountIndex_` 专项真实租赁 PG 回归均已按串行纪律完成；迁移代码归位后的专项回归 exit 0（56.44s）。部署脚本隔离矩阵 27/27 通过，架构边界、GORM-only、格式与 shell 语法检查均通过，证据见 `test.md`。没有执行生产 DDL/DML、fd7 回退、merge、push 或 deploy。C1/I1/I2 实现已验证；F1 整体仍为 partial，完整 build/vet 的既有未触碰错误及 fd7 真实回退演练仍未解决/未运行。
