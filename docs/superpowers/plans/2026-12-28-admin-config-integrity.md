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
| `make test-go` | 169 个包通过，3 个包内 5 个用例失败。在未修改的 `a3fc36934` 上单独复跑这 5 个用例，失败一致。 | 浏览器自动化保留期计算、路由看门狗、配置参数及输入校验的维护方 |
| `make lint` | 基线和候选均有 18 条相同诊断：gofmt 2、ineffassign 1、staticcheck 1、unused 14。`golangci-lint run --new-from-rev=a3fc36934 --timeout 20m ./...` 新增 0 条。 | 诊断所列 Go 包的维护方 |
| `python3 scripts/check-i18n-coverage.py` | 分项执行的 43 个静态审计命令中 42 个通过。此项检出 58 个未引用翻译键，门限为 0；与基线逐键比对集合相同。本批新增 5 个键均有引用。 | 管理端国际化维护方 |

在上述隔离测试环境的 `user-server/` 执行以下命令可复现 5 个失败：

```sh
go test -mod=readonly -p 1 -count=1 -run '^(TestR23PruneOncePassesSourceToRepo|TestEgoWatchdogUsesSystemScope|TestParamGroupCoversEverySeedGroup|TestDefaultParamDefsCount|TestNormalize_InvalidPlatform)$' ./internal/browser_automation/service ./internal/router ./internal/service
```

对应差异依次为保留期时间边界相差微秒、看门狗测试期望 `govSvc.SweepRetention(ctx)`、缺少 `egolite` 参数组标签、种子参数预期 295 项而实际 299 项、预期平台校验错误而实际先返回 `group_code` 错误。

未生成覆盖率报告，未执行默认凭据探测、涉及额外业务写入或外发的动态 API 验证及浏览器验收。静态审计分项结果不代表完整 `make audit` 通过。

按测试规范 §1.1 和 Git 协作规则 §5，以上基线问题由对应维护方处理。本批次不改无关模块或放宽门限。基线修复后，由集成负责人重新核对双远端主干，在最新组合上复跑全量门禁并补齐适用验收；通过后再集成、推送和发布，核对回滚点、线上版本、哈希和健康状态。
