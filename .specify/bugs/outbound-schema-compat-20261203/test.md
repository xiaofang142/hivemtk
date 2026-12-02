# Bug Verification: canonical 出站账号身份

- **Slug**: outbound-schema-compat-20261203（沿用 assessment/fix 上下文）
- **Tested**: 2026-12-03（仅静态检查）
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: partial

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
