# 正常部署复用完整 Go 测试入口

2026-12-02 10:44:31–11:02:42+08:00，精确候选 `2bfe3ea9362207380477654c3383632c51fc027d` 的正常 `./deploy/deploy-api.sh` 在本地测试阶段退出 1。完整失败日志显示 `internal/service` 达到 Go 默认的单包十分钟上限：`panic: test timed out after 10m0s`，包耗时 600.359 秒；没有业务断言失败标记，也没有缺失测试数据库凭证的门禁失败。超时时列出的 `TestJobStateMachine_PendingToSuccess` 刚开始运行，不能据此认定该测试自身卡死。

同一候选此前通过仓库完整 `make test-go`，其中 service 包耗时 433.625 秒。两条入口存在差异：部署脚本直接调用 `go test ./internal/... ./cmd/...`，使用默认并发、缓存及十分钟单包预算；仓库标准入口先执行真实 PostgreSQL 认证预检，再执行 `go test ./... -count=1 -p 1 -timeout 1800s`。本次修复让正常部署从仓库根目录调用既有 `make test-go`，统一完整包范围、禁用结果缓存、包间串行和既定三十分钟单包预算；不修改 Makefile 预算、测试断言或门禁分类器。

仍然使用测试管道首命令的真实退出码。业务失败、进程失败以及没有有效执行证据继续阻断，完整失败日志保留；缺失数据库环境的既有 UNVERIFIED 分类不等于验收通过。本轮真实发布必须提供测试数据库凭证，并取得完整测试 GREEN。未使用 `--skip-tests`、`--force` 或其他绕过选项。

新回归通过隔离目录和命令边界替身执行实际发布脚本，不连接生产：

- 完整测试成功才进入交叉构建；替身在创建构建产物前主动停止。
- 完整测试存在业务失败时，在交叉构建和网络访问之前阻断。
- 即使日志包含成功包，只要完整测试进程退出非零，仍然阻断。

11:10:27 的 RED 记录确认旧执行器没有调用标准入口；11:11:48 的修复后记录确认上述三项及原有七项分类器回归通过，脚本语法、帮助输出与差异空白检查通过。首次修复后测试因临时目录双斜杠造成测试夹具路径比较失败，随后仅归一化夹具路径并完成补验，该失败记录保留。

本次按仓库规则逐段审阅并移除了修改脚本中的说明性注释；保留解释器与 ShellCheck 实际使用的指令。帮助内容改为原生运行时输出，发布与状态降级说明同步至 `docs/operations/RELEASE-PIPELINE.md`。账号、发送方、方向、群消息与智能体授权门禁均不涉及本次改动。

证据位于仓外 `production-journey-20261202/release-repair-20261202-090743/`：`chain-a-normal-deployment-result.json`、`chain-a-normal-deployment.log`、`normal-deploy-failure-index.json`、`deploy-entrypoint-regression-red.json` 与 `deploy-entrypoint-regression-green-verified.json`。失败执行器在交叉构建、上传、备份和重建容器之前停止，没有产生生产变更；新候选完整检查、正常部署及部署后只读自然消息验收须分别记录，不能用本回归替代。

提交前再次实跑三项执行器回归、七项分类器回归、语法与差异检查，均通过。按工作区要求调用 graphify 刷新时，当前 Python 环境报告 `ModuleNotFoundError: No module named 'graphify'`，未生成图谱；该环境缺口单独保留在 `entrypoint-precommit-checks.json`，不记为图谱刷新成功，也不据此改动运行环境或安装依赖。
