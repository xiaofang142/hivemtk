# F1 升级与条件回退操作

状态：操作稿及 SQL 已写，数据库执行、旧 fd7 二进制启动、实际回退均 **not-run**。这里只处理 F1 消息身份合约，不能据此宣称整个 master 到 fd7 的数据库/任务兼容性已验收。以下命令没有在本轮执行；不得直接对生产试跑 DDL。

以上为首检查点的操作计划历史；资源移交后的隔离 PostgreSQL SQL 用例和部署器 stub 验证结果追加在本文件末尾。生产步骤仍未执行。

## 新版正常路径

目标唯一键保持六列 `(tenant_id,platform,account_id,msg_id,conversation_id,direction)`。已有 `postMigrateMessageHubUniqueIndex` 将旧三/四/五列替换为六列，事务失败保留旧索引。此次不改变迁移行为。

资源移交后先用 NewTestDB 的 advisory lock 租赁槽位隔离库运行 `TestMessageHubAccountIndex_UpgradeExistingScope`；其中包含生产旧五列。再跑仓储 TestPrepareOutbound，证明新建、不同账号、同账号重放、另一租户及冲突重读。不得手动重建共享库，不能把生产/业务 PG 8202 当测试实例。

迁移失败的验证分两部分：既有 `FailedUpgradePreservesLegacyGuard` 证明失败保旧；新增 `IncompatibleSchemaRejectsWrite/legacy_five_columns` 证明旧五列上新建 writer 返回 42P10、不生成 canonical 行。它们尚未运行。现役 service 的 Begin 错误会在网络投递前返回，见基线 `service/webhook_outbound.go:849`、`:860`；该 service 集成链本轮未运行。

本补丁没有新增启动 fail-closed 门：旧钩子仍仅 warning，health 可能返回 ok。不应混淆“仓储拒绝不兼容的新建写入”和“整个服务拒绝启动”。上线前必须检查索引并验证实际 canonical 新建/重放；若主要求启动层阻断，需要另行审查现有 F1 迁移范围，不能假称本补丁已提供。

`verify-message-schema.sql` 只读，输出索引 flags/列序、总行数、旧五列重复组数、六列重复组数，不输出消息内容、账号/租户 ID 或密钥。新版要求一行元数据、全部 flags 为 true、identity_columns 为六列且 account_duplicate_groups=0；legacy_duplicate_groups 可大于 0，这是新版允许的跨账号身份。

## 能回退与不能回退的边界

| 状态 | F1 回退决定 |
| --- | --- |
| 当前索引六列；停写后锁内旧五列重复组为 0；确实接受暂时回到旧版能力；准确 fd7 备份可用 | 可按下述事务恢复五列，再启动旧二进制；必须先在隔离测试库演练。 |
| 当前已是有效五列且重复组为 0 | SQL 可重入，不更改消息行；仍须核验旧二进制与 schema。 |
| 旧五列重复组大于 0，哪怕六列重复组为 0 | **不能无损回到 fd7**。保留全部行及六列索引，使用已验证的六列兼容二进制/向前修复；不删行、不合并账号、不改 msg_id、不删除账号键换取回退。 |
| 未知/缺失/非唯一/无效/partial/表达式索引、锁/语句超时、不能确认全部 writer 已停 | 停止回退，不启动旧二进制。修复确认后重新判断。 |
| 仍要求跨账号同键能力 | 不走五列回退，保持六列及兼容代码。 |

先前生产采样“重复组 0”只描述当时数据，不能作为未来回退许可。事务会锁住 public.message_hub，重新核验唯一索引及旧键重复，再先创建可用五列替代索引、删除六列同名索引并将替代索引改为原名；任何失败整事务回滚。脚本没有业务表 INSERT/UPDATE/DELETE/TRUNCATE，不修改迁移版本簿记、不恢复旧 dump、不丢掉升级后新增消息。五列只用于真正退出新版能力的旧版恢复，不能与新版 writer 混用。

## 停写和恢复步骤

1. 在专用测试槽位完成下文演练，保存命令退出码与聚合输出。确认准确 fd7 备份二进制，用户给定 SHA256 为 `2b8f6dbcc0a44b190c868b581ebb601cda52a652250357d208697bf5349127b2`。缺文件、hash 不符或整版本回退评估未完成时不能进入生产步骤。
2. 暂停外部流量与所有消息写入者，停止 `mtk-user-server`；若有额外 API 副本、worker、脚本或其他消息 writer，须一并停止。仅 docker stop 这一台不证明全部 writer 已停。不得让原发布器的 rollback 分支同时运行。
3. 用只读 SQL 记录停写后的行数和索引形状。然后单次连接执行 legacy-rollback.sql；任一错误保持停写，连接结束即撤回未提交事务，不继续恢复旧二进制。
4. 再跑只读 SQL：应为五列、所有 flags=true、两种重复组 0，总行数必须与步骤 3 一致。读取完成后仍保持停写。
5. 按已核验 hash 的备份恢复旧二进制并重建；确认容器实际二进制 hash、健康及五列索引未变。执行合成消息的 fd7 canonical 新建/同账号重放演练；生产不能通过发送客户消息来验证。只有整版本回退已评估、专项演练通过后才恢复流量。若失败，再停服务，保留全部数据继续处理，不能仅 health ok 报成功。

以下是步骤 2–4 的具体命令骨架，工作目录为本 spec 所在仓库根。它不会自动恢复旧二进制，防止 SQL/对账失败后继续启动。writer 清单和停流操作由实际拓扑决定；两者未落实不能执行后续步骤。

```bash
ssh -o BatchMode=yes -o ConnectTimeout=10 mtk-prod 'docker stop mtk-user-server'

production_psql() {
  ssh -o BatchMode=yes -o ConnectTimeout=10 mtk-prod \
    'docker exec -i mtk-postgres sh -c '\''exec psql -X -v ON_ERROR_STOP=1 -p 8202 -U "$POSTGRES_USER" -d "$POSTGRES_DB"'\'''
}

production_psql < .specify/bugs/outbound-schema-compat-20261203/verify-message-schema.sql
production_psql < .specify/bugs/outbound-schema-compat-20261203/legacy-rollback.sql
production_psql < .specify/bugs/outbound-schema-compat-20261203/verify-message-schema.sql
```

逐条检查退出码和预期输出，上一条失败就停止。不要把以上块无条件整块粘贴执行。锁超时为 5 秒、每语句上限 60 秒，超时应调查而非去掉 guard。证据只记录 hash、状态、行数及索引元数据。

完成步骤 4 且已核对所有条件后，旧备份的具体恢复命令如下；ROLLBACK_STAMP 必须来自真实部署台账，不从“最新备份”猜测。下面的 hash 是执行门；hash 不符不会复制或启动。它不替代步骤 4 的人工核对。

```bash
: "${ROLLBACK_STAMP:?set the exact rollback stamp from the deployment record}"
[[ "$ROLLBACK_STAMP" =~ ^[0-9]{8}-[0-9]{6}$ ]] || exit 1
ssh -o BatchMode=yes -o ConnectTimeout=10 mtk-prod \
  "cd /www/wwwroot/hivemtk/user-server && printf '%s  %s\\n' '2b8f6dbcc0a44b190c868b581ebb601cda52a652250357d208697bf5349127b2' 'user-server.bak-${ROLLBACK_STAMP}' | sha256sum -c - && cp -p user-server.bak-${ROLLBACK_STAMP} user-server && docker compose up -d --build user-server"
ssh -o BatchMode=yes -o ConnectTimeout=10 mtk-prod \
  'docker exec mtk-user-server sha256sum /app/user-server'
ssh -o BatchMode=yes -o ConnectTimeout=10 mtk-prod \
  'curl -fsS --max-time 5 http://127.0.0.1:8204/api/health'
production_psql < .specify/bugs/outbound-schema-compat-20261203/verify-message-schema.sql
```

`/app/user-server` 来自仓库 `docs/operations/PROD_TOPOLOGY_CHANGES.md` 中既有部署取证路径，本轮没有重新读取生产镜像；若实际镜像布局改变，应按实际路径核对，不能跳过 hash。此处 health 只是进程证据，canonical 写入验证仍不可省。

## 隔离测试与二进制验证

本轮已写 TestMessageHubAccountIndex_LegacyRollback，使用现有 testutil.NewTestDB，不碰共享/业务库。用例只在其租赁槽位内通过 testutil.ResetSchema 建立六列起点并收尾，避免既有失败升级用例残留的旧键污染本用例；不手动建库或重建共享库。测试执行本目录的原始 SQL，而非另一份实现；覆盖零碰撞成功且可重入、跨账号碰撞拒绝、未知形状拒绝，前后完整比较合成行，并验证恢复后的旧五列 ON CONFLICT DO NOTHING 能匹配索引。两个 SQL 的实际执行均待资源移交。

fd7 真二进制尚未在新 schema 上启动；SQL 合约测试不能替代该验证。需要受控二进制演练时，使用隔离实例配置和合成数据：新建库模拟旧五列 → 新版升级六列 → 新版写入/重放 → 停写 → 零碰撞条件回退 → fd7 启动及新建/重放。另做跨账号碰撞例：回退必须拒绝，全部行与六列索引保留，不启动 fd7。不得用生产数据库或客户正文建立演练证据。

## 发布器交回主评估

现 `deploy/deploy-api.sh:169` 不执行上述停写/检查/索引切换，自动回退 fd7 仍不安全；本补丁不能直接由这个发布路径宣称可发布。所需最小评估范围是 rollback 分支及其定向测试：恢复旧二进制前执行 schema 合约判断、可回退时走受控步骤、不可回退时保持停写并明确失败，成功标准包含索引与 canonical 写入证据。此次不改发布器、不扩部署架构、不修 F2/F3。

## F1 Continuation Verification

- 新启动迁移只在真实专用测试 PostgreSQL 租赁槽位运行；覆盖旧形状升级、非法/非唯一/partial/expression/include/deferrable/未知列拒启、事务取消错误链、AutoMigrate 真启动拒启，并对迁移前后合成消息行做完整比较。证据见 `../outbound-f1-evidence-20261203/startup-green3.log`，exit 0。
- 条件回退 SQL 由 `TestMessageHubAccountIndex_LegacyRollback` 从本目录原文件读取并在专用测试槽位执行，exit 0；覆盖无冲突成功可重入、合法跨账号重复拒绝、未知形状拒绝和消息行保全。它不触及 production PG。
- 部署器 stub 矩阵真实调用 `deploy-api.sh`，但将 git/go/ssh/scp/docker/psql/curl/sleep 隔离替身注入 PATH；覆盖 21 种成功或拒绝路径，全部通过。没有实际 SSH、Docker、服务、生产 schema、fd7 二进制、消息数据读写或发布。
- 自动 rollback 只接受部署前 schema identity 与当前 identity **逐字一致**的五列或六列有效唯一索引，并校验备份二进制 SHA256；不做自动 schema DDL。schema 发生五转六或任何读取失败/未知/无效形状时，停止目标 API、拒绝恢复旧二进制；重建/健康检查失败时再次停止。
- 上述测试只验证实现的判据与脚本接线，不替代真实 fd7 启动演练、全部 writer 停写证明、生产操作批准或整体版本兼容评估。F1 当前仍 partial。

## X04 真实二进制隔离演练 — 2026-12-03

- 旧版：从运行中的容器只读取得 `fd7a8989f91e81015699dfaf42af8aaf9da4cfdd`，本地 SHA256 与远端 `/proc/1/exe` 一致：`2b8f6dbcc0a44b190c868b581ebb601cda52a652250357d208697bf5349127b2`。新版：干净提交 `8ef1a89e6642028976bb0a44ce7dddf85dfa6d53` 编译 Linux amd64，SHA256 `58544f4cc0bde83c5cab8b57dde5aa7f2b81c4e2fd2ac1296792e33f19ed8f73`。
- 环境：内部 Docker 网络、无主机映射端口，测试 PostgreSQL 15.18 与 Redis 7，合成租户、账号与消息，观测期间仅一个 API 实例写库。无生产数据库读写或外部渠道发送。
- 无碰撞：旧版健康为 200，实际入站接受、重放去重；新版健康为 200，五列迁移为六列，保留消息可去重且新写入可去重。停止新版后运行回退 SQL，锁获取约 0.211ms、包含建索引的 `DO` 约 80.305ms、提交约 0.584ms。切回五列前后 3 条完整合成行摘要均为 `aebf7b449218c215f6ea88cb66646713`。再次启动原 fd7，健康为 200，保留行重放去重、新消息入站及重放正常；合成抖音出站领取一次、ACK 影响一行，持久状态为 `delivered`。这里只核对 API 和持久状态。
- 有碰撞：重新升级后，两个合成 QQ 账号通过实际网关各写入一条旧键相同的消息，六列重复组为 0，五列重复组为 1。停止新版后执行回退，SQLSTATE 为 `P0001`，`psql` 退出 3；修订后的 SQL 复验同样拒绝。9 条完整合成行摘要 `77540872f1aaf2806fd743e4aff0153c` 和六列索引均保留，未启动旧版。
- 人工门禁回归：`TestMessageHubAccountIndex_LegacyRollback/deferrable_legacy_identity` 先以 `unsafe rollback was not rejected: <nil>` 失败。人工回退与核验 SQL 加入存活、即时、B-tree 和索引无所属约束的判据后，真实 PostgreSQL 聚焦集 9 个顶层用例通过，部署器替身矩阵 27/27 通过。
- 合成库锁耗时只适用于此次样本。尚需核对生产全部 writer、生产规模锁预算与发布候选全量门；人工回退只有在停写、数据与索引检查通过时才可用。碰撞分支保持新版索引，部署器不自动更改 schema。
