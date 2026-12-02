# Bug Assessment: canonical 出站身份与消息索引不一致

- **Slug**: outbound-schema-compat-20261203（采用本轮分支用途，原目录不存在）
- **Created**: 2026-12-03
- **Source**: 用户确认的 F1；原只读报告 eleven-release-migration-review-20261203.md 保持不变
- **Verdict**: valid（静态证据确定，运行复现 not-run）
- **Severity**: high / P1
- **Baseline**: master `8ea74ef0ddfab1f9a15344e500d2a4d5d9c6122a`
- **Branch**: fix/outbound-schema-compat-20261203
- **Worktree**: /private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/outbound-schema-compat-20261203

## Report

用户确认 F1/F2 成立，仅授权 F1 先形成可审查模块；F2/F3 不施工。保持跨账号同 msg_id 的独立性，前查、冲突与重读范围必须一致；旧二进制自动回滚不恢复六列索引，必须提供具体、无丢数据的条件回退操作与验证。禁止生产 DDL/DML、重 Go、测试 DB、npm、浏览器及继续派 agent。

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
