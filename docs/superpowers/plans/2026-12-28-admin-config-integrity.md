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
