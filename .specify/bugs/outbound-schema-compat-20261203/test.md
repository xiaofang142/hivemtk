# Bug Verification: canonical 出站账号身份

- **Slug**: outbound-schema-compat-20261203（沿用 assessment/fix 上下文）
- **Tested**: 2026-12-03（仅静态检查）
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: partial

以下 Checks/输出摘录是 b600 首检查点的历史记录。后续 F1 资源移交后的真实命令、退出码与当前边界追加在文末；整体结果仍 partial。

## Summary

静态实现、测试代码及条件回退稿可供审查；本轮遵守 Go/DB/ego 资源占用限制，没有复现原始错误，也没有运行新增测试。不能判断修复生效、编译通过、数据库迁移成功、回退安全或可发布。

## Checks Performed

| Check | Command / Action | Result | Notes |
| --- | --- | --- | --- |
| Go 语法与格式 | `gofmt -l` 三个改动 Go 文件 | pass | exit 0，无输出；不是编译或类型检查。 |
| 补丁空白 | `git diff --check`、`git diff --cached --check` | pass | 均 exit 0、无输出；暂存包含全部九个文件。 |
| 分层静态门 | `python3 scripts/check-layer-boundary.py` | pass | exit 0；1873 个非测试 Go 文件，违规 0。 |
| 回退命令语法 | rollback.md 两个 bash 代码块分别送入 `bash -n` | pass | 两次 exit 0；未执行其中命令。 |
| 移交命令语法 | test.md 三个 bash 代码块 `bash -n`、Python 片段 `ast.parse` | pass | 只解析文本，未执行 overlay 生成器或任何 Go 命令。 |
| 暂存范围与编码 | 对照 assessment 路径清单、检查 UTF-8/LF/末尾换行 | pass | 仅本模块九个文件。 |
| spec-kit 阶段 hooks | 工作树配置不存在；主仓配置 `hooks: {}` | pass | 没有要执行的 before/after hook。 |
| 原只读报告保全 | `shasum -a 256` 原报告 | pass | 与既有哈希一致，见下文。 |
| 实现及测试人工复核 | 全文读三个改动 Go 文件与本目录产物 | partial | 前查/冲突/重读为同一六列；无运行证据。 |
| 原始错误红测及修复后绿测 | 下文 red overlay / green 命令 | not-run | 用户要求等待原施工者释放 Go/测试 PG 资源。 |
| 索引升级、失败保旧、条件回退 SQL | `TestMessageHubAccountIndex_*` | not-run | 仅写用例；未连接数据库，SQL 尚未被 PostgreSQL 解析执行。 |
| Go build / vet、service/channelgw 集成 | 由主智能体接收资源后统筹 | not-run | 没有触碰并行施工文件或占用资源。 |
| 迁移失败阻止服务启动 | 现役 migrate.go 人工复核 | not-run / 未实现 | 钩子 warning 后继续，补丁没有新增启动门。仓储新建拒写不等价于启动被阻断。 |
| fd7 真二进制回退 | rollback.md 的隔离演练 | not-run | SQL 合约验证不能代替旧二进制演练；完整版本回退兼容性未评估完成。 |
| 生产 DDL/DML、发布器、浏览器、npm | 无 | not-run | 本轮静态开发范围不包含这些动作。 |

## Output Excerpts

```text
gofmt -l: exit 0; stdout empty
git diff --check: exit 0; stdout empty
git diff --cached --check: exit 0; stdout empty
分层静态门: 扫描 1873 个非测试 .go；跨层违规命中 0、基线豁免 0、新增 0
rollback command block 1: bash -n PASS (syntax only; commands not executed)
rollback command block 2: bash -n PASS (syntax only; commands not executed)
original review SHA256: 72d5178ef3b2c4c52d8a0e570cfe99df566baf72be1d5446a7d834deadb3e7d5
staging scope: exactly 9 F1 files; UTF-8/LF and final newline verified
```

## Resource Handoff Commands — Not Executed

只在主智能体明确移交 Go/测试 DB 资源后执行。先检查其他会话的 Go/compile/link/test 进程和内存压力；以下命令串行运行，均限制 GOMAXPROCS=2、包并行 1、用例并行 1。不得额外启动重任务或换独立 GOCACHE。每条保存实际退出码和关键输出，缺凭证、连接失败、skip、编译失败都不能充当预期 red 或 green。

工作目录为本分支工作树 `user-server/`；使用主移交的既有测试环境配置，不回显凭证或 DSN。NewTestDB 通过 advisory lock 租赁 `user_db_test_slotN`，readTestDBConfig 限制 loopback:8217 / 既定白名单基名；不用手动重建共享库、修改业务实例或自行拼接测试 DSN。用例内 ResetSchema 只处理本进程租赁槽位的 MessageHub 模型。

先复现 red：下面只为测试创建 Go overlay，取固定基线运行文件，保留本分支的测试与工作树源码；不会恢复旧传输或改主仓。临时产物放本工作树的父目录（已批准的 opencode 临时目录），保留用于核对。

```bash
python3 - <<'PY'
from pathlib import Path
import json
import subprocess
import tempfile

server_root = Path.cwd().resolve()
if not (server_root / 'go.mod').is_file() or not (server_root / 'internal/repository/outbound_lifecycle.go').is_file():
    raise SystemExit('run from this worktree user-server directory')
red_directory = Path(tempfile.mkdtemp(prefix='outbound-f1-red-', dir=server_root.parent.parent))
baseline_file = red_directory / 'outbound_lifecycle_baseline.go'
baseline_file.write_bytes(subprocess.check_output([
    'git', 'show', '8ea74ef0ddfab1f9a15344e500d2a4d5d9c6122a:user-server/internal/repository/outbound_lifecycle.go'
]))
overlay_file = server_root.parent / '.specify/bugs/outbound-schema-compat-20261203/red-overlay.json'
overlay_file.write_text(json.dumps({'Replace': {
    str(server_root / 'internal/repository/outbound_lifecycle.go'): str(baseline_file)
}}, indent=2) + '\n')
print('red overlay created; source files unchanged')
PY
GOMAXPROCS=2 go test -p 1 -parallel 1 -count=1 -timeout 15m \
  -overlay ../.specify/bugs/outbound-schema-compat-20261203/red-overlay.json \
  -run '^TestPrepareOutbound_AccountScopedIdentity$/^create$' ./internal/repository
```

预期 red 是 create 子用例收到 PostgreSQL 42P10；实际原因必须从输出核对。本轮没有生成 overlay 或运行该命令。overlay JSON 是后续本地验证产物，不提交；测试后移出本任务目录留作证据。后续 green 不传 overlay：

```bash
GOMAXPROCS=2 go test -p 1 -parallel 1 -count=1 -timeout 15m \
  -run '^Test(PrepareOutbound_|DelayedOutboundMessageHub_AccountScopedWrites$)' ./internal/repository
```

仓储 green 后串行运行真实索引升级、失败与回退测试：

```bash
GOMAXPROCS=2 go test -p 1 -parallel 1 -count=1 -timeout 15m \
  -run '^TestMessageHubAccountIndex_' ./internal/pkg/db
```

验收证据应逐项覆盖：同租户/平台/消息/会话而账号不同可各建、同账号幂等、另一租户隔离、确定触发冲突重读及 correlation/group 漂移拒绝；旧五列到六列升级、升级失败保旧且新建 42P10 不吞错；零旧键碰撞恢复五列且不改行、有跨账号旧键碰撞拒绝回退且保留六列和全部行。两个 SQL 由回退测试读取原文件执行，确保测试对象与操作稿一致。

启动阻断实现与验证仍需主评估，不能用上述 green 代替；fd7 真二进制需按 rollback.md 做受控演练。后续主分支回归及 service/channelgw 集成由主统筹，本静态分支不自行合并或抢占其他会话工作。

## Residual Risks

- 迁移失败时服务仍可能健康但 schema 不兼容；补丁不包含启动层 fail-closed，F1 此验收项未收口。
- 发布器仍自动回退旧二进制而不还原消息索引；当前发布路径不能据此判安全，最小变更范围已在 assessment 交回主评估。
- 回退 SQL 依赖全部 writer 已停，事务锁不能替代完整停写；未知索引、重复、超时必须拒绝且保持停写。
- 旧五列键已有合法跨账号重复时，无无损 fd7 回退，必须保留六列和全部行并使用兼容二进制/向前修复。
- 当前只做静态检查，未验证测试编译、真实 PostgreSQL、锁等待、service 发送前拒绝、旧二进制或生产回退。

## Recommendation

保持 partial，移交可审查静态补丁及本报告。先完成代码审查与启动/最小回退范围主评估，再由资源持有者安排上述真实验证；本轮不宣称 F1 已修复、可合并或可发布。

## F1 Continuation — 资源移交后的真实验证

记录目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/outbound-f1-evidence-20261203/`。`run_go.py` 将秘密从子进程环境传入但不打印，写出每条 Go 命令的参数、工作目录、exit code、耗时和日志；专用测试实例为 `127.0.0.1:8217`，`GOMAXPROCS=2`、`-p 1`、`-parallel 1`。

| Check | Command / output | Result | Boundary |
| --- | --- | --- | --- |
| 专用 PG 认证预检 | `auth-preflight.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 5m -v -run '^TestTestDBAuthenticationPreflight$' ./internal/pkg/testutil` | pass, exit 0, 3.9s | 通过既有认证安全门；只连接 loopback 8217。 |
| 旧仓储 red | `repository-red-correct.log/json`；旧基线 `outbound_lifecycle.go` 经 Go overlay 执行 `TestPrepareOutbound_AccountScopedIdentity/create` | expected red, exit 1, 19.29s | 输出为 PostgreSQL SQLSTATE `42P10`；overlay 不改工作树源码。第一次错误 overlay 路径的命令 `repository-red.log` exit 1，因 overlay 文件路径不存在、测试未启动，不计作 red。 |
| 当前仓储 green | `repository-green.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 20m -v -run '^Test(PrepareOutbound_|DelayedOutboundMessageHub_AccountScopedWrites$)' ./internal/repository` | pass, exit 0, 16.54s | 当前 canonical 六列实现的定向回归。 |
| 启动迁移聚焦集 | `startup-green3.log/json`；升级、失败保旧并拒启、形状矩阵、取消事务错误链、真实 AutoMigrate 拒启、真实执行部署只读 SQL | pass, exit 0, 7.77s | 全部在租赁测试槽位；合成数据。 |
| 条件回退 SQL | `rollback-green.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 20m -v -run '^TestMessageHubAccountIndex_LegacyRollback$' ./internal/pkg/db` | pass, exit 0, 3.59s | 执行 spec 原始 SQL 于 NewTestDB 租赁槽位；未连接业务/生产 DB。 |
| 标准 repository 包 | `repository-package.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 30m ./internal/repository` | pass, exit 0, 130.34s | 命令与 db 包存在并发重叠，见“资源纪律偏差”；虽 exit 0，不作为串行资源约束完全满足的证据。 |
| 部署脚本全入口 stub 矩阵 | `bash deploy/deploy_api_rollback_test.sh` | pass, 21/21 cases | 含五/六列精确相等成功、跨 schema/指纹拒绝、schema 读取/形状错误、停止/备份/恢复/重建/健康失败、无效镜像 fallback 缺席及成功部署留存身份。全程隔离目录和 stub，无真实 SSH/Docker/PG/发布。 |
| 标准 db 包 | `db-package.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 30m ./internal/pkg/db` | **待记录** | 启动后仍有 `db.test` 进程；不重复执行，不提前判定。 |
| `go build ./...`、`go vet ./...` | 未执行 | not-run | 尚未运行完整构建与 vet。 |
| fd7 真二进制/线上 schema 回退 | 未执行 | not-run | 无真实生产连接、DDL/DML、部署、发布或旧二进制启动。 |

### Red/green 调试记录

- `startup-red.log/json` exit 1：旧启动钩子只 warning 返回，修改后的拒启断言红，符合预期根因。
- `startup-red2.log/json` exit 1：实施后发现 PostgreSQL catalog 查询字段别名与 GORM 结构映射不一致，目标索引读取成全零；修正显式列别名后再测。
- `startup-green1.log/json` exit 1：同一 catalog 映射问题，未记绿。
- `startup-green2.log/json` exit 1：修复映射后，快照用例把“非唯一索引仍有一行描述”错误当成 `sql.ErrNoRows`；改为断言 `indisunique=false` 后复测。
- 最终 `startup-green3.log/json` exit 0，聚焦迁移用例全绿。
- `startup-red2`、`startup-green1/2` 的真实日志均保存在证据目录，供审阅，未删除或改写。

### 资源纪律偏差

仓储包命令启动后尚未收到退出通知时，我异步启动了 db 包命令；因此两条 Go 命令有重叠，违反本任务要求的严格串行约束。进程检查确认当时仍有唯一 `db.test` 进程；未终止它，也未再启动 Go 任务。保留两条原始日志和退出码；若 db 包通过，需在资源空闲后按串行方式重跑标准 repository/db 包验证，才能关闭该偏差。

### 当前结果

局部真实 PG 迁移、启动拒绝、条件回退及仓储红绿有成功证据；部署器隔离 stub 矩阵也通过。由于标准 db 包未确认、repository/db 包命令曾重叠、构建/vet 和 fd7 演练未运行，整体继续标记 **partial**，不得宣称 F1 完整验收、可合并或可发布。

## Latest Verification Update — 2026-12-03

| Check | Command / output | Result | Notes |
| --- | --- | --- | --- |
| 启动门修正聚焦集 | `startup-green4.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 20m -v -run '^TestMessageHubAccountIndex_StartupGate$' ./internal/pkg/db` | pass, exit 0, 6.34s | 确认无 tenant 的已知旧五列形状应升级而非拒启。 |
| 标准 repository 包串行重跑 | `repository-package-serial.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 30m ./internal/repository` | pass, exit 0, 92.74s | 已在 db 包之前单独完成，无并发重叠。 |
| 标准 db 包第一次完整重跑 | `db-package-serial.log/json` | fail, exit 1, 331.13s | 唯一失败是新增测试错误把已知旧五列夹具当成不兼容；日志第 28–30 行。 |
| 标准 db 包修正后串行重跑 | `db-package-serial2.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 30m ./internal/pkg/db` | pass, exit 0, 325.34s | 修正后的完整 db 包全绿；未与其他 Go 命令重叠。 |
| 正确完整 build | `build-all-correct.log/json`；`go build -p 1 ./...` | fail, exit 1, 18.86s | 未触碰的在途 `internal/service/lead_mining.go` 引用当前 `Service` 不存在的 `historyFetcher`、`persistLocks`、`resolveCustomerForHub`、`judgementRepo`、`strictJudgement`；未修改该文件。 |
| 误传参数的完整测试 | `build-all.log/json`；实际为 `go test -p 1 -timeout 30m ./...` | fail, exit 1, 987.65s | 非预期命令，不能替代 build/vet；`internal/repository`、`internal/pkg/db` 仍通过，其他失败由同一 lead_mining 编译错误传播。 |
| 误传参数的第二次完整测试 | `vet-all.log/json`；实际为 `go test -p 1 -timeout 30m ./...` | fail, exit 1, 9.63s | 非预期命令，不能替代 vet；保留日志，不修改他人代码。 |
| 正确完整 vet | `vet-all-correct.log/json`；`go vet -p 1 ./...` | fail, exit 1, 26.99s | 同一未触碰的 `lead_mining.go` Service 字段错误；另有未触碰 service 测试的 SageX/返回值/结构字段错误，详见日志。 |

标准 repository/db 包已按串行要求重新验证，早先重叠运行仅保留为历史偏差，不再作为当前包级结论。完整 build/vet 的阻断属于他人未提交/在途 service 代码，F1 文件未涉及；fd7 真二进制与生产回退仍未运行，因此继续保持 partial。

## Independent Review Follow-up — C1/I1/I2

| Check | Command / output | Result | Evidence |
| --- | --- | --- | --- |
| C1 + I2 首轮 red | `review-c1-i2-red.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 15m -v -run '^(TestMessageHubAccountIndex_StartupGate|TestMessageHubAccountIndex_TenantModeMigrationUsesSystemScope)$' ./internal/pkg/db` | expected fail, exit 1, 6.75s | C1 失败由 `[tenant] ...预构建 SQL 引用租户表 message_hub 被拒绝` 导致；I2 旧通用 panic 用例先通过。仅租赁 PG `127.0.0.1:8217`。 |
| I2 根因断言 red | `review-i2-cause-red.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 15m -v -run '^TestMessageHubAccountIndex_StartupGate/non_deferrable_constraint_backed_legacy$' ./internal/pkg/db` | expected fail, exit 1, 4.31s | PostgreSQL 明确返回 `SQLSTATE 2BP01`: cannot drop index because constraint requires it；因此断言“constraint-backed”未满足。 |
| C1/I2/schema snapshot green | `review-c1-i2-green2.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 15m -v -run '^(TestMessageHubAccountIndex_StartupGate|TestMessageHubAccountIndex_TenantModeMigrationUsesSystemScope|TestMessageHubAccountIndex_DeploymentSchemaSnapshot)$' ./internal/pkg/db` | pass, exit 0, 15.94s | 包含实际 `TENANT_MODE=on` 初始化、plain DB、已注册租户 callback 与登记表；非延迟约束形状显式拒绝且保留；部署 SQL 查询真实普通/约束 backing 索引状态。 |
| I1 known old shapes + I2 deploy gate | `bash deploy/deploy_api_rollback_test.sh` | pass, 27/27 | 隔离完整入口 stub；分别覆盖代码 allowlist 的五种旧三/四/五列、canonical 六列、未知 shape 与部署前/回退 constraint-backed 拒绝；无真实 SSH、Docker、PG 或生产写入。 |
| F1 message_hub 专项回归 | `review-message-hub-suite.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 15m -v -run '^TestMessageHubAccountIndex_' ./internal/pkg/db` | pass, exit 0, 32.22s | 全部 `TestMessageHubAccountIndex_` 通过，包括 tenant-mode 系统 scope、constraint-backed 拒绝、部署 snapshot 与 AutoMigrate 接线；实际用例结果见日志。 |
| GORM-only 文件边界复核 | 初次 strict 检查发现 `message_hub_identity.go` 中迁移 DDL 不在现有豁免表；迁移实现归入 `migrate.go` 后重跑 `bash user-server/scripts/check-gorm-only.sh` | pass | 没有扩展门禁 allowlist；现有迁移生命周期豁免涵盖迁移 DDL。 |
| 移动迁移实现后的 F1 PG 专项复测 | `review-message-hub-suite-final.log/json`；`go test -p 1 -parallel 1 -count=1 -timeout 15m -v -run '^TestMessageHubAccountIndex_' ./internal/pkg/db` | pass, exit 0, 56.44s | 对最终 Go 源文件布局重新验证全部 `TestMessageHubAccountIndex_`；runner 注入 `GOMAXPROCS=2`，只连接 loopback `127.0.0.1:8217`。 |
| 架构边界检查 | `python3 scripts/check-layer-boundary.py` | pass | 扫描 1873 个非测试 Go 文件，跨层违规 0、新增 0。 |

所有 Go 验证由 runner 注入 `GOMAXPROCS=2`，限制 `-p 1 -parallel 1`，只连接专用 loopback 测试实例。未运行生产 DDL/DML、fd7 回退、merge/push/deploy/browser。专项回归已结束并通过；整体仍标记 partial，因为完整 build/vet 有未触碰文件的既有基线错误，且 fd7 真二进制/生产回退未执行。
