# 管理员配置一致性执行计划

基线 `a3fc36934`。由本会话在 `fix/admin-config-integrity` 独立工作树顺序完成。范围为 Vue、Go API、开发库迁移和配置引用完整性。生产环境不选择收件人、不触发外发、不重播、不删除业务数据。前后端统一验收。

| 顺序 | 改动及反例 | 验收条件 |
|---|---|---|
| 1 | `channels/account-manage.vue` 线索开启且无人负责 | 清楚标明仅采集，选择负责人后撤销提示；保留采集能力 |
| 2 | `supply_chain_owner_notify.go` 和账号页提交旧绑定版本 | 同目标重试不变，第三值和改回原值均不得覆盖，新增用版本 0 |
| 3 | `aiAgent/Edit.vue`、`agent_kb_binding.go` 整组替换 | 编辑时保留初始集合，写时锁住智能体比较集合，冲突保留草稿 |
| 4 | `v3_206_0_legacy_brand_columns_drop_migration.go` 旧键碰撞 | 验证新键与历史渠道映射，副本先演练，不任意选择一条记录 |
| 5 | `ai_agent.go` 删除智能体 | 关联失效与删除同事务，保留历史记录，防止再次写入无效引用 |
| 6 | `channel_account.go` 生成识别码失败 | 账号创建失败没有空码残留，再次创建可用 |
| 7 | `employee_notify.go` 偏好写失败、回读失败 | 身份与偏好共同提交或回滚，回执异常可核对 |
| 8 | `knowledge_merchant_external.go` 和 `ExternalImport.vue` 丢失导入回执 | 重试复用请求标识，可查原结果，租户隔离 |
| 9 | 同一导入任务超时 | 终态使用独立时限提交，失败可追踪 |
| 10 | `InferenceConfigPanel.vue` 和配置仓储提交过期模型编辑 | 服务端最后校验，密钥轮换也产生冲突，响应不暴露密钥 |

各段先运行反例，再验证实现并按文件提交。管理端执行 `npm run test`、`npm run lint:check`、`npm run build` 和严格翻译检查。服务端使用 `mtk-postgres-test`、`WECOM_DISABLE_OUTBOUND=1`，运行仓储、服务和控制器用例，执行架构、构建、静态及全量门禁。双端主干对齐后按链 A、D 发布，核对版本、回滚点和健康检查。

## 2026-12-29 验收记录

10 项修复均已在 `fix/admin-config-integrity` 提交，定向回归通过。全量门禁仍有失败，暂停合入、双远端推送和链 A、D 发布。未写入生产库，未发送或重放消息。

基线 `a3fc36934`，被测提交 `d22d4fca0`，文件树 `9c9cbf98d379aa767f7616d6e25ea967d7b910cf`。第 1–3 项对应 `97083c876`，第 4–5 项对应 `af64de858`，第 6、7 项分别对应 `feee7457a`、`a8e8033f3`，第 8–9 项对应 `3cbe7581b`、`26d0fc707`，第 10 项对应 `0c49c8b0a`。审计发现第 3 项的冲突响应直出底层错误，`d22d4fca0` 改为固定的 409 提示，已复核错误泄漏检查。

### 已执行的验证

Go 1.27.5、golangci-lint 2.14.0、Node 24.22.2。Go 测试连接 `mtk-postgres-test` 的 `127.0.0.1:8217/user_db_test`，设置 `IS_TEST_MODE=1`、`WECOM_DISABLE_OUTBOUND=1`、`GOMAXPROCS=3`。

| 范围 | 命令与结果 |
| --- | --- |
| 后端定向回归 | `go test -mod=readonly -json -p 1 -count=1 -run …`：8 个包的 19 个变更用例、另两个测试文件中受辅助函数变动影响的 16 个用例，共 35 个通过，无跳过。 |
| 编译及静态检查 | `go build -mod=readonly ./...`、`make vet`、`gofmt`、`git diff --check a3fc36934 d22d4fca0` 通过。`bash scripts/check-architecture.sh` 通过，`python3 scripts/check-layer-boundary.py` 检查 2108 个文件，违规 0。 |
| 接口契约 | `python3 scripts/audit_api_contract.py --strict` 匹配全部 1214 个调用，无通配项。 |
| 管理端 | `npm run test` 通过 306 个文件、3330 个用例；另对 4 个变更测试文件定向执行，85 个用例通过。`npm run lint:check` 为 0 错误、46 警告（上限 80）。`npm run prebuild:strict` 非中文翻译缺失 0。`npm run build` 通过，本地产物 `d22d4fca0-1798509566935`。 |

### 未通过的门禁与复现方式

| 门禁 | 候选结果及基线对照 | 责任范围 |
| --- | --- | --- |
| `make test-go` | 168 个不同的包通过，3 个包内 5 个用例失败。日志中 169 行 `ok` 包含一次单独的 `internal/pkg/testutil` 测试库预检。在未修改的 `a3fc36934` 上单独复跑这 5 个用例，失败一致。 | 浏览器自动化保留期计算、路由看门狗、配置参数及输入校验的维护方 |
| `make lint` | 基线和候选均有 18 条相同诊断：gofmt 2、ineffassign 1、staticcheck 1、unused 14。`golangci-lint run --new-from-rev=a3fc36934 --timeout 20m ./...` 新增 0 条。 | 诊断所列 Go 包的维护方 |
| `python3 scripts/check-i18n-coverage.py` | 分项执行的 43 个静态审计命令中 42 个通过。此项检出 58 个未引用翻译键，门限为 0；与基线逐键比对集合相同。本批新增 5 个键均有引用。 | 管理端国际化维护方 |

在上述隔离测试环境的 `user-server/` 执行以下命令可复现 5 个失败：

```sh
go test -mod=readonly -p 1 -count=1 -run '^(TestR23PruneOncePassesSourceToRepo|TestEgoWatchdogUsesSystemScope|TestParamGroupCoversEverySeedGroup|TestDefaultParamDefsCount|TestNormalize_InvalidPlatform)$' ./internal/browser_automation/service ./internal/router ./internal/service
```

对应差异依次为保留期时间边界相差微秒、看门狗测试期望 `govSvc.SweepRetention(ctx)`、缺少 `egolite` 参数组标签、种子参数预期 295 项而实际 299 项、预期平台校验错误而实际先返回 `group_code` 错误。

`d22d4fca0` 这轮未生成覆盖率报告，未执行默认凭据探测、涉及额外业务写入或外发的动态 API 验证及浏览器验收。静态审计分项结果不代表完整 `make audit` 通过。

按测试规范 §1.1 和 Git 协作规则 §5，以上基线问题由对应维护方处理。本批次不改无关模块或放宽门限。基线修复后，由集成负责人重新核对双远端主干，在最新组合上复跑全量门禁并补齐适用验收；通过后再集成、推送和发布，核对回滚点、线上版本、哈希和健康状态。

## 第 8 项补验：刷新后找回外部导入回执

被测提交 `7917d3779`，文件树 `aab07b18abbca7dc837ba28d005580cf21a0bd70`。管理端提交 `93a60a163`、`125343fdd`，`user-web` 子树 `8d799adc2592f42f7f4940aa5f84623f066c75cb`。沿用上文隔离库和禁止外发的测试环境。

| 复现与原因 | 修复和验证 |
| --- | --- |
| 刷新后丢失请求号；账号切换时旧响应可覆盖当前账号。 | 在当前标签页按租户和账号保存待核对的请求号，单租户缺少租户编号时按账号区分。回执记录不含导入正文。刷新只查询原请求，忽略已切换账号的返回值。存储不可用时阻止提交。旧版未按账号区分的令牌不自动沿用，首次使用需重新输入。 |
| 服务端忽略 `request_id`，按旧请求查第一页时返回了其他任务，总数为 2。 | 在租户范围内先按产品和请求号过滤，再计数、分页。验证原任务、第二页、无匹配、跨产品、跨租户及普通历史查询。响应不含正文、请求指纹、内部结果和错误详情。 |
| 文档已写入，保存终态时底层错误含 `invalid input`，被识别成参数错误并返回 400。 | 注入同一错误后返回不含内部详情的 500。用原请求号重试返回同一任务，库内仍为 1 份文档。前端仅在明确拒绝时允许更正重提，超时、回执不匹配及同步任务仍为 `pending` 或 `running` 时保留请求号。 |
| 测试使用默认向量服务时，重试未结束测试库就已关闭。 | 两个写文档的用例为合成产品配置进程内 HTTP 向量服务，等待处理任务结束并核对索引数量。三个控制器用例连续跑两轮，6 次通过，未再出现外部向量服务请求或关库后写入。 |

在 `user-web/` 单独运行 `npm run test -- tests/unit/knowledge_external_template.test.js`，47 个用例全部通过。页面刷新后按原请求号查询回执，不重新发送导入。同步任务要等到终态才能解除保护；后台任务收到匹配的受理回执后即可解除保护。历史查询无匹配、返回其他请求或网关错误码与响应状态不符时，页面继续阻止重复提交。上述测试模拟接口响应，浏览器验收仍待补齐。

在 `user-server/` 连接上文隔离测试库，可复跑三个控制器用例：

```sh
bash ../scripts/check-build-budget.sh go test -mod=readonly -p 1 -count=2 -v -run '^TestKM_(FullFlow_TokenValidate_ExternalImport|ListExternalJobsRecoversOnlyRequestedReceipt|ExternalImportTerminalWriteFailureKeepsOriginalReceipt)$' ./internal/aiagent/knowledge/controller
```

### 组合验证

- `7917d3779` 的 `user-server` 子树为 `b4267df52bbd3e4b1604626eeca68788d743bb93`。`make test-go` 先执行测试库预检，再以 `GOMAXPROCS=2` 运行 `go test ./... -count=1 -p 1 -timeout 3000s`。去掉重复的预检记录，168 个包通过（含知识库全部 6 个有测试的包），34 个包无测试文件。3 个包的 5 个失败用例与上文 `a3fc36934` 复现清单逐项一致。全量测试日志 SHA-256：`9c7ad58e25e3af4952a4cc6faf947cc4b6387c4125c77e284826bb0c43889404`。
- 第 4 项开发库演练前的备份位于工作区 `backup/admin-integrity-20261228/user_db_before206.dump`，SHA-256 为 `e36e2a8f0e29c37e3e065773c28eb860ff8fcbff861873a4851c45ae4f5dcd4f`。使用 PostgreSQL 16.16 的 `pg_restore --list` 只读复核，目录包含 5946 条记录；该检查只验证目录可读。迁移代码自 `af64de858` 后未变，隔离库中的 3 个迁移用例通过。遇到同键且指向不同智能体的有效绑定时，迁移保留记录并报错，需由业务负责人确认归属。
- 在开发库 `mtk-postgres`（`127.0.0.1:8202/user_db`）以只读事务对照演练前的归档与当前记录，`v3.206.0` 状态为 `completed`。17 条绑定的 ID、租户和智能体均与归档一致。演练时单独停用了 1 条 `chat_id` 为空的重复绑定，归档标识以 `archived-v3206-` 开头；按迁移前后的默认路由规则分别查询，仍命中原智能体。11 条客户记录的 ID 和渠道映射均可对应，其中 5 条的 `legacy_source` 与旧渠道一致。停用重复绑定仅发生在这次开发库演练中，通用迁移不会替业务方选定归属。本次复核没有写入开发库或生产库。
- 后端定向回归 `go test -json -mod=readonly -count=1 -p 1 -run …`：变更用例 21 个、受影响的辅助函数用例 16 个，全部通过，无跳过。变更 Go 文件的 `gofmt -l` 无输出，`git diff --check a3fc36934 HEAD`、`go build -mod=readonly -p 1 ./...`、`make vet` 通过。构建有第三方依赖 `go-m1cpu@v0.1.6` 的两条数组长度编译警告。
- 架构检查通过，分层检查扫描 2108 个文件，违规 0。API 严格契约匹配 1214/1214。43 个静态审计分项中 42 个通过；跨包端口审计用 `--workspace` 指向含平台和桥接仓的工作区，0 错误、4 条提示。
- `make lint` 仍有 18 条诊断，逐条对照基线，只有 `containsEmployeeChannel` 的位置从第 516 行移至第 514 行。`golangci-lint run --new-from-rev=a3fc36934 --timeout 20m ./...` 为 0 条。`check-i18n-coverage.py` 仍有 58 个未引用键，与基线集合完全相同，本批累计新增 7 个键均有引用。
- 管理端 4 个文件定向 102/102；`npm run test` 全量 306 个文件、3347/3347。`npm run lint:check` 为 0 错误、46 警告。`npm run prebuild:strict` 非中文翻译缺失 0。`npm run build` 成功，本地构建号 `125343fdd-1798516264592`。
- 端口 8204、8211 的服务来自 `hivemtk-channel-group-wt`，`hivemtk-local` 浏览器空间归用户持有；未接管该空间，未将其他工作树的页面计入验收。动态 API 脚本无本次回执查询场景且包含范围外业务操作，未执行；控制器验证使用隔离库及 `httptest`。未执行完整 `make audit`。

### 覆盖率对照

先前从 `cb1fda94a` 启动的 `go test -mod=readonly ./internal/... -p 1 -short -count=1 -timeout 3000s -covermode=atomic -coverprofile=…` 有 155 个包通过、4 个包失败。`python3 scripts/check-core-coverage.py --profile …` 统计 59 个核心包，合计 59.2%。该报告只用于定位门禁问题，不能代表 `7917d3779` 的全量覆盖率。

在 `7917d3779` 上设置 `GOMAXPROCS=2`，通过 `bash ../scripts/check-build-budget.sh` 执行上述覆盖率命令，156 个包通过、3 个包失败。失败的 5 个用例与全量 Go 测试及基线复现清单一致。日志中含 `panic:` 的 5 行均为应用日志，未发现以 `panic:` 或 `fatal error:` 开头的进程崩溃记录。按 Go 测试输出的用例和包结果核对失败清单。

对候选的 `go-cover.out` 执行 `python3 scripts/check-core-coverage.py --profile …`，59 个核心包共覆盖 105248/177809 条语句（59.2%）。测试与覆盖率检查的退出码均为 1，合计值仅供定位。下表 3 个包的覆盖语句数和总语句数与基线逐项一致，均低于门限。覆盖率文件 SHA-256：`45ee840c5f8423b137b595d5ef01ce531684e7e8fb375114e8b601d46f807188`。

| 包 | `cb1fda94a` | `7917d3779` | 未修改的 `a3fc36934` 单独复跑 | 最低要求 |
| --- | ---: | ---: | ---: | ---: |
| `internal/model` | 31.7% | 31.7% | 31.7% | 40% |
| `internal/service/cards` | 53.8% | 53.8% | 53.8% | 56% |
| `internal/service/sop` | 57.4% | 57.5% | 57.5% | 58% |

基线复现命令为 `go test -mod=readonly -short -p 1 -count=1 -covermode=atomic -coverprofile=… ./internal/model ./internal/service/cards ./internal/service/sop`。按表中顺序，基线分别覆盖 523/1652、785/1460 和 1605/2792 条语句。对比 `a3fc36934` 与 `7917d3779`，`cards` 和 `sop` 的目录内容一致，`model` 仅调整了 `ExternalImportJob` 结构体的字段。覆盖率检查脚本和 `scripts/core-coverage.baseline` 均未改动。

在 `cb1fda94a` 的覆盖率运行中，除上文 5 个失败外，`TestFollowFlush_MarkDueByConversation` 有一次期望 1 行而实际 0 行。基线和任务分支分别用 `go test -short -mod=readonly -p 1 -count=5 -run '^TestFollowFlush_MarkDueByConversation$' ./internal/repository` 复跑均通过。`7917d3779` 的覆盖率运行也未复现，原因尚未确定。

### 放行条件

`7917d3779` 仍受 Go 全量测试、Go 静态检查、核心包覆盖率和未引用翻译键四项门禁阻断。对应维护方修复后，按上文流程在最新主干与候选的组合上复跑。浏览器验收需连接候选前后端，在可用的本地验收空间逐项验证刷新后找回回执、账号切换和重复提交保护，并补齐适用的动态验收。所有必需门禁通过前，保持任务分支隔离，暂停合入、推送和发布。
