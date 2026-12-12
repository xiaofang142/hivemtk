# 隔离 API/CRM 验收操作说明

## 目的与边界

本文是仓内稳定的操作说明，不是某次 API 验收的结果报告。它只覆盖产品仓根目录下 `scripts/api_verify_full.py` 的隔离子命令，供复现 API/CRM 契约和 SC-001 合成去重检查使用。它不替代真实环境验收，也不把降级项写成通过。

脚本的写入验收必须使用专用测试库端口 `8217`。`api`、`crm`、`sc001` 的守卫在登录、HTTP 或 SQL 前只检查解析后的数据库端口：优先 `HIVEMTK_DB_PORT`，其次 `DB_PORT`，都未设置则默认 `8232`；解析结果不是 `8217` 时以 `DB-SAFE` 失败并停止。守卫不验证数据库主机、库名或 API 服务的实际连接。**不得把 `HIVEMTK_DB_PORT=8217` 单独视为隔离已成立；API 服务也必须连接同一个 8217 测试库。**不得把业务库或共享开发库当作验收库。

## 凭证与输出安全

脚本只从环境变量读取凭证，不在源码中保存口令：

- `HIVEMTK_DB_PASSWORD`，或脚本支持的别名 `POSTGRES_PASSWORD`：8217 测试库口令。
- `HIVEMTK_ADMIN_PASS`：专用 `e2e_admin` 管理员登录口令；不要使用人工管理员账号。
- `HIVEMTK_BRIDGE_TOKEN` 只供 bridge 链路；隔离 API/CRM/SC-001 命令不应为规避检查而配置它。

先进入 `hivemtk-user/` 产品仓根目录或当前任务工作树根目录，以 `deploy/deploy-api.sh` 和 `scripts/api_verify_full.py` 为判据。预先通过已有的秘密注入提供 `POSTGRES_TEST_USER`、`POSTGRES_TEST_DBNAME`、`POSTGRES_TEST_PASSWORD`、`HIVEMTK_ADMIN_PASS`，并导出已经核实同库的本地测试 API 地址 `HIVEMTK_BASE`。不要直接加载业务 `.env` 替代测试连接配置；`POSTGRES_TEST_*` 不由此 Python 脚本自动读取，以下显式映射到 `HIVEMTK_DB_*`。

以下准备命令不连接数据库或 API，变量缺失即停止且不打印其值：

```bash
set +x
test -f deploy/deploy-api.sh || exit 1
test -f scripts/api_verify_full.py || exit 1
: "${POSTGRES_TEST_USER:?缺少测试库用户名}"
: "${POSTGRES_TEST_DBNAME:?缺少测试库名}"
: "${POSTGRES_TEST_PASSWORD:?缺少测试库口令}"
: "${HIVEMTK_ADMIN_PASS:?缺少专用测试管理员口令}"
: "${HIVEMTK_BASE:?缺少已核实同库的本地测试 API 地址}"
export HIVEMTK_DB_HOST=127.0.0.1
export HIVEMTK_DB_PORT=8217
export HIVEMTK_DB_USER="$POSTGRES_TEST_USER"
export HIVEMTK_DB_NAME="$POSTGRES_TEST_DBNAME"
export HIVEMTK_DB_PASSWORD="$POSTGRES_TEST_PASSWORD"
export HIVEMTK_ADMIN=e2e_admin
export HIVEMTK_ADMIN_PASS HIVEMTK_BASE
unset HIVEMTK_ALLOW_EXTERNAL_AI
umask 077
: "${TMPDIR:?缺少已批准的本地临时目录}"
export HIVEMTK_EVIDENCE_DIR="$(mktemp -d "$TMPDIR/api-crm-acceptance.XXXXXX")"
test -d "$HIVEMTK_EVIDENCE_DIR" || exit 1
```

不要把上述环境变量值写入命令、文档、截图或验收报告；不使用 shell trace（例如 `set -x`）。脚本对请求和响应中的敏感字段执行脱敏，但这不是把秘密放进命令行或日志的许可。缺失凭证时只报告变量名并退出，不用临时明文值替代。

## 可执行的隔离命令

从 `hivemtk-user/` 产品仓根目录逐条执行，不要并行运行：

```bash
python3 scripts/api_verify_full.py api
python3 scripts/api_verify_full.py crm
python3 scripts/api_verify_full.py sc001
```

每条命令完成后立即记录退出码，再执行下一条；任一失败应先查看该次输出与清理结果。归档到批准的取证目录时，保留各子命令的完整脱敏输出、退出码、代码版本与非敏感连接信息，不使用会掩盖退出码的日志管道。

`api` 是 API 矩阵与精选四维深测，会创建并清理带随机后缀的测试标签和快捷回复；`crm` 是 CRM scoped 四维验收；`sc001` 创建 100 对合成客户、扫描去重候选、写入取证文件并在默认模式清理合成客户。默认不使用 `--keep`，让脚本执行清理；只有排查残留时才保留数据，并须单独登记清理责任。

SC-001 取证目录通过 `HIVEMTK_EVIDENCE_DIR` 指向批准的本地目录；未设置时由脚本创建临时目录。目录中只能保存合成数据、字段和统计摘要，不保存凭证、真实客户资料或真实渠道消息。

脚本按数据库主机、端口和库名生成串行锁，锁文件位于本机临时目录中的 `opencode/`。同一锁已有运行实例时，当前运行失败并停止；不同机器、不同临时目录或不同主机别名不受同一把锁保护。禁止并行运行这些写验收，须协调同一测试库的所有运行方，避免审计捕获、数据清理和证据互相污染。

## 禁止真实链路与外发

- 不得运行 `all`/`chain`：这两个入口仍包含旧 bridge token、真实 AI 或出站链路。禁止为“全链路”名义把它们用于本验收。
- `crm` 和 `sc001` 的脚本契约是不触发真实渠道外发；它们使用管理 API、专用测试库和合成客户数据。不得把 `expect_reply`、真实渠道账号或真实消息拼入测试数据。
- `HIVEMTK_ALLOW_EXTERNAL_AI` 默认不设置，脚本默认不发起有效 AI 画像调用。只有该值去除首尾空白后严格等于 `1` 才会调用；仅在明确授权本地 mock 或外发时设置为 `1`，这不是普通 API/CRM 验收的默认步骤。
- CRM 线索归档调用前会查询测试管理员所属租户的启用通知路由；发现任何启用路由就拒绝调用归档 API。无路由时响应中的 `notified` 只表示 notifier 没有返回错误，不是客户收到消息的证据。
- 当 AI dispatcher 不可用、端点返回 `503` 或未授权外部 AI 时，脚本把 AI 结论/evidence 记为降级；路由或鉴权可被核对，但降级不等于 API 验收通过。
- 服务已有 disabled/degraded 配置时，先记录实际配置和影响范围，不为变绿临时放开停机开关、外发策略或安全门。脚本不会替服务修改这些配置。

使用上述命令前，须确认被测服务的通知、自动任务和模型路由使用本地 mock 或保持关闭，并隔离真实渠道凭证与外部网络；脚本的端口守卫和 AI 画像开关不代替服务自身的外发隔离。仅在服务配置已核实后运行，不能仅凭子命令名称推断无外发。

## 结果判读与收尾

验收结果必须同时区分：

1. `PASS/FAIL`：脚本实际断言的入参、返回、预期和数据库证据。
2. `DEGRADED`：环境或外部依赖导致只能验证形态、路由或状态的项目；不得改写成 PASS。
3. 清理状态：默认运行应报告测试数据已删除；清理失败即为失败，不得只看前面的接口结果。SC-001 默认清理合成客户并记录剩余行数。

`finish()` 仅根据 `REPORT` 中失败断言决定退出码；`DEGRADED` 单独打印，不自动造成非零退出码。因此退出码为 `0` 仍需逐项说明未验证的 AI 结论/evidence。SC-001 还需核对取证目录中的 `summary.json`、逐对标签和清理状态，不能把文件已写入当成分类或清理已通过。

运行后核对输出不含口令、JWT、bridge token、真实客户内容或真实外发回执。保留命令、代码版本、测试库端口、非敏感结果摘要和取证目录位置；不要归档环境变量值。本文与[测试规范](../standards/TESTING-STANDARDS.md)和[密钥轮换指南](secret_rotation.md)的安全口径一致。
