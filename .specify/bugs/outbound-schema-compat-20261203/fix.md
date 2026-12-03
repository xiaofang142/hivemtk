# Bug Fix: canonical 出站统一账号身份

- **Slug**: outbound-schema-compat-20261203（从本轮 assessment 上下文解析）
- **Fixed**: 2026-12-03（仅静态施工日期，未验证修复）
- **Assessment**: ./assessment.md
- **Status**: partial

以下原始条目保留 b600 首检查点记录；本轮 F1 继续施工与验证结果追加在文末，不覆盖首检查点历史。

## Summary

PrepareOutbound 的前查、冲突目标、冲突后重读统一为六列账号身份，读取到的 canonical 行均复核 correlation 与群聊范围。实现、回归测试代码和无损条件回退操作稿已写；原始故障复现、编译、真实 PostgreSQL 验证及旧二进制演练全部 not-run，F1 尚未验收。

## Changes

| File | Change | Notes |
| --- | --- | --- |
| `user-server/internal/repository/outbound_lifecycle.go` | modified | 唯一运行文件；复用同一六列查询和校验，以 RowsAffected 判定 DO NOTHING；保留数据库错误链。逐行删除本文件既有说明性注释，其他结算逻辑未改。 |
| `user-server/internal/repository/outbound_lifecycle_account_scope_test.go` | updated tests | 保留已有账号用例，增加身份隔离、确定触发冲突重读及不兼容 schema 拒写断言。 |
| `user-server/internal/pkg/db/message_hub_schema_rollback_test.go` | added test | 使用 NewTestDB 租赁槽位和 ResetSchema，直接执行本 spec 的两个 SQL，比较全部合成行与最终索引。 |
| `.specify/bugs/outbound-schema-compat-20261203/assessment.md` | added before implementation | assessment 合约保持原样。 |
| `.specify/bugs/outbound-schema-compat-20261203/legacy-rollback.sql` | added | 停写后事务持 ACCESS EXCLUSIVE 锁，拒绝未知索引及旧键重复，无业务行 DML。 |
| `.specify/bugs/outbound-schema-compat-20261203/verify-message-schema.sql` | added | 只读索引 flags/列序及聚合计数，不输出客户正文或密钥。 |
| `.specify/bugs/outbound-schema-compat-20261203/rollback.md` | added | 升级/失败边界、fd7 回退条件、逐步命令及未验证项。 |
| 本目录 `fix.md`、`test.md` | added reports | 串行记录施工与验证状态；静态检查不能代替红绿测试。 |

所有路径均在 assessment 最小清单内。没有修改迁移、模型、main、部署器、service、lead 周期或 channelgw，也没有引入依赖。`.specify/` 被主仓 `.git/info/exclude` 排除，提交时只定向强制纳入本目录六个产物，不改排除规则。

## Tests Added or Updated

- `TestPrepareOutbound_AccountScopedIdentity`：原有用例保持；不同账号可共用消息/会话/相关性、同账号重放及漂移拒绝。
- `TestPrepareOutbound_IdentityDimensions`：tenant on 下逐一改变租户、平台、账号、会话、方向后仍独立；拒绝输入租户与上下文不符。
- `TestPrepareOutbound_ConflictReloadValidatesIdentity`：首次未查到后提交竞争行，确定进入 DO NOTHING 和第二次查询；较早 ID 的其他账号行不能被返回，correlation/group 漂移必须拒绝，不覆盖竞争行。
- `TestPrepareOutbound_IncompatibleSchemaRejectsWrite`：目标索引缺失或仅旧五列时，新建必须返回原始 SQLSTATE 42P10 且行数为 0。
- `TestMessageHubAccountIndex_LegacyRollback`：无旧键碰撞时恢复五列且可重入；跨账号旧键碰撞及未知形状时原子拒绝；前后完整比较合成行，成功后验证旧冲突目标。
- 复用既有 `TestMessageHubAccountIndex_UpgradeExistingScope`、`FailedUpgradePreservesLegacyGuard`，不改其实现。新回退用例在自身租赁槽位内重建模型起点，避免既有失败迁移测试留下旧索引影响用例顺序。

上述测试代码均未运行，不能标为 passed 或已证明可捕获回归。

## Local Verification

- `gofmt -l` 三个改动 Go 文件：exit 0、无输出；只证明语法可解析且排版一致，未类型检查。
- `git diff --check`、`git diff --cached --check`：均 exit 0、无输出；后者包含本模块九个文件及全部新增产物。
- `python3 scripts/check-layer-boundary.py`：exit 0；扫描 1873 个非测试 Go 文件，跨层违规 0、新增 0。
- 对 rollback.md 两个 bash 代码块逐块运行 `bash -n`：均 exit 0；只检查 shell 语法，没有执行 SSH、SQL 或重建容器。
- test.md 三个 bash 代码块通过 `bash -n`，其中 Python 片段通过 `ast.parse`；命令本身与 overlay 生成器都未执行。
- 暂存清单仅本模块九个文件，全部 UTF-8/LF 且末尾换行；工作树没有 `.specify/extensions.yml`，另核对主仓配置为 `hooks: {}`，没有阶段 hook。
- 原只读报告 SHA256 仍为 `72d5178ef3b2c4c52d8a0e570cfe99df566baf72be1d5446a7d834deadb3e7d5`。
- 静态逐文件审核了三个 Go 文件及本目录 SQL/文档；本轮不运行 Go build/test/vet、DB、npm、浏览器或部署。SQL 尚未经 PostgreSQL 解析执行。

## Deviations from Assessment

文件范围和仓储方案无扩展。主后补的验收边界要求解释“索引迁移失败如何阻止不兼容 writer 运行”：本补丁仅添加新建操作拒写的回归代码，尚无实测证据；现役启动钩子仍 warning 后继续，**没有启动阻断实现**。这是本静态检查点明确未满足的验收项，不以 42P10 或 health 代替启动门。

原发布器的二进制自动回退也没有修改；rollback.md 给出 F1 条件回退操作稿，但不是已验证的自动回退实现。需要触碰发布器时按 assessment 返回主评估，不自行扩部署工程。

## Follow-ups

本轮按用户要求在静态可审查点移交；不继续其他模块，不合并、不推送、不发布。主智能体接收资源后按 test.md 的命令进行真实红绿、迁移和回退验证，并就上述启动阻断及最小 rollback 分支作主评估；在这些验收项收口前保留 partial。

## F1 Continuation — 2026-12-03

### Implemented

- `user-server/internal/pkg/db/message_hub_identity.go`：message_hub 专用事务迁移；锁内读取 PostgreSQL 索引目录，只接受已知有效旧形状或目标六列，删除窄旧键、升级/创建唯一索引并严格复核最终 flags、列序及索引形状。错误原样包裹返回。
- `user-server/internal/pkg/db/migrate.go`：启动钩子将迁移错误 panic，`DB == nil` 也拒启；其他域迁移不变。
- `user-server/internal/pkg/db/message_hub_account_index_test.go`、`message_hub_startup_gate_test.go`、`index_shape_batchm7_test.go`：失败保旧改为拒启断言；新增索引形状、事务失败、真实 AutoMigrate 接线及部署 SQL 快照测试。
- `deploy/message_hub_schema.sql`、`message_hub_schema.sh`：只读返回数据库、目标唯一索引列/flags/定义指纹及全部 message_hub 唯一索引定义摘要；只允许已知五列/六列的完整身份。
- `deploy/deploy-api.sh`：部署前读取并留存 schema 身份与 SHA256、校验备份二进制 hash；回滚先停服务，只在身份完全相同时恢复，恢复/构建/健康失败均再次停服务并失败；移除无效镜像 fallback，不执行生产 DDL/DML。
- `deploy/deploy_api_rollback_test.sh`：隔离目录及 PATH stub 执行完整部署脚本入口，覆盖成功接线和回退失败分支，不连接真实 SSH、Docker、PG 或生产环境。

### Scope and boundary

仅实施授权的 message_hub 启动迁移拒启与部署脚本自动回退兼容门。没有自动生成生产 DDL、没有清理/改写消息数据、没有执行真实部署或生产数据库操作；没有改 F2/F3、service/channelgw、浏览器或 npm 范围。准确旧二进制 fd7 的实际启动演练仍未执行。

### Continuation evidence

真实命令、退出码、运行时长和完整输出记录见 `../outbound-f1-evidence-20261203/`（工作树外，不纳入提交）。截至目前，聚焦 message_hub 迁移/启动用例、仓储定向红绿、条件回退 SQL、标准 repository 包和部署器 stub 矩阵均取得实际输出；标准 db 包运行结果及编译/vet 门状态见 `test.md` 最新追加记录。F1 仍为 partial，禁止据此合并、推送或发布。

## Independent Review Follow-up — C1/I1/I2

本段只处理独立审查报告 C1/I1/I2，保留前述记录，不变更 F2/F3 或其它审查项。

### Implemented

- `user-server/internal/pkg/db/migrate.go`：将 message_hub DDL/catalog 迁移实现放在既有启动迁移文件的 GORM-only 豁免范围内；专用入口保留现有 DB context 并添加 `tenant.WithSystemScope`，使启动期迁移在租户 callback 已注册、`TENANT_MODE=on` 时可以合法执行，同时保留取消/截止信号。目录状态独立读取 `pg_constraint` backing 关系；任何 constraint-backed 的目标索引（延迟或非延迟）在任何 DDL 前明确拒绝，事务回滚并由既有启动钩子 fail-closed。
- `user-server/internal/pkg/db/message_hub_identity.go`：保留 message_hub identity shape 常量、状态结构及纯索引判定函数，不在新文件引入额外裸 SQL。
- `user-server/internal/pkg/db/message_hub_startup_gate_test.go`：新增真实租赁 PG 的 tenant-mode-on/plain-DB/租户登记/callback 接线用例；新增非延迟 UNIQUE constraint-backed 旧五列拒绝用例并断言约束保留；部署 SQL snapshot 用真实普通索引和 constraint-backed 索引分别断言目录身份属性。
- `deploy/message_hub_schema.sql` / `deploy/message_hub_schema.sh`：身份格式升级到 v2，记录 constraint-backed 布尔字段；allowlist 与 Go 的五个旧列序完全一致并继续包括 canonical 六列，且拒绝约束支撑索引。
- `deploy/deploy_api_rollback_test.sh`：覆盖每个已知旧三/四/五列形状可进入部署，以及部署前/回退时 constraint-backed 状态被拒绝；未知 shape 仍拒绝。

### Deviations from Review Assessment

I2 选择审查报告允许的“明确拒绝该形状”，不尝试自动 DROP constraint 或重建 constraint。旧目标索引若由 constraint 支撑，应用启动拒绝；部署前及回退的 schema compatibility gate 也拒绝此状态，契约两侧一致。没有增加清理数据或其它数据库变更路径。

### Verification

本轮真实 PostgreSQL 的 C1/I2 聚焦回归和完整 `internal/pkg/db` 包均通过；旧实现 overlay 对 I2 的拒绝原因断言先失败，错误为 PostgreSQL SQLSTATE `2BP01`。I1 旧 allowlist 隔离 red 确认代码认可的旧三列形状曾被发布器拒绝；更新后部署器全入口 stub 矩阵 27/27 通过。所有数据库测试仅连接专用 `127.0.0.1:8217`，没有生产连接、合并、推送或发布；完整退出码与时长见 `test.md`。
