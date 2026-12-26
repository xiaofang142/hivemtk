# API 路由清单（SaaS 多租户 · 私域独立部署 双模式逐路由 curl 验证）

- 来源：`user-web/src/api/*.js`（130 个文件）
- 规模：**1198 条前端 API 出口**
- 生成方式：`scripts/gen_api_list.py`（只做索引，不发请求）
- 参数列：`path` 路径占位符 / `query` 查询参数 / `body` 请求体（从前端调用点实参归类）
- 响应列：逐条 curl 实测后回填（HTTP 状态 + 业务 `code` + 关键字段），未验为 `-`
- 校验口径：每条路由**逐条手工 curl**，分析 `code` 与 `data`；
  `code=0` 通过；`code!=0` 判定是调用错误还是业务错误，即时修复
- **本轮为全量重测**：旧轮勾选不再沿用（历史见 git），所有路由从 `[ ]` 重新验证

## 状态标记

| 标记 | 含义 |
|---|---|
| `[ ]` | 未验证 |
| `[x]` | 已验证通过（HTTP 200 且 `code=0`，或已确认是**正确**的业务错误响应） |
| `[~]` | 已验证但**存在待修问题**（见任务三结论与本轮修复记录） |

> 本次生成显式清零旧勾选：上一轮结论对应的是旧代码快照，
> 本轮要求每条路由重新 curl 取证后才置 `[x]`。
## 档位说明

| 档位 | 含义 |
|---|---|
| 公开 | 无需登录（登录、模块市场、公开聊天） |
| 用户端 | 需登录的普通业务接口 `/api/*` |
| 管理端 | 管理面接口 `/api/manage/*`、`/api/platform/*` |

## 清单

| # | 状态 | 方法 | 路径 | 档位 | 参数 | 响应 | 源文件 | 行 |
|---|---|---|---|---|---|---|---|---|
| 1 | [ ] | GET | `/api/ab-experiments` | 用户端 | query: params | - | `src/api/abExperiment.js` | 4 |
| 2 | [ ] | GET | `/api/ab-experiments/{id}` | 用户端 | path: id | - | `src/api/abExperiment.js` | 7 |
| 3 | [ ] | POST | `/api/ab-experiments` | 用户端 | body: data | - | `src/api/abExperiment.js` | 10 |
| 4 | [ ] | PUT | `/api/ab-experiments/{id}` | 用户端 | path: id / body: data | - | `src/api/abExperiment.js` | 13 |
| 5 | [ ] | DELETE | `/api/ab-experiments/{id}` | 用户端 | path: id | - | `src/api/abExperiment.js` | 16 |
| 6 | [ ] | POST | `/api/ab-experiments/{id}/start` | 用户端 | path: id | - | `src/api/abExperiment.js` | 19 |
| 7 | [ ] | POST | `/api/ab-experiments/{id}/pause` | 用户端 | path: id | - | `src/api/abExperiment.js` | 22 |
| 8 | [ ] | POST | `/api/ab-experiments/{id}/stop` | 用户端 | path: id | - | `src/api/abExperiment.js` | 25 |
| 9 | [ ] | GET | `/api/ab-experiments/{id}/results` | 用户端 | path: id | - | `src/api/abExperiment.js` | 28 |
| 10 | [ ] | GET | `/api/ab-experiments/{id}/conversion-events` | 用户端 | path: id | - | `src/api/abExperiment.js` | 31 |
| 11 | [ ] | GET | `/api/ab-experiments` | 用户端 | - | - | `src/api/abExperiment.js` | 41 |
| 12 | [ ] | GET | `/api/ab-experiments/{id}/stats` | 用户端 | path: id / query: method | - | `src/api/abExperimentPlus.js` | 6 |
| 13 | [ ] | GET | `/api/ab-experiments/{id}/diagnostics` | 用户端 | path: id | - | `src/api/abExperimentPlus.js` | 9 |
| 14 | [ ] | GET | `/api/ab-experiments/{id}/cuped` | 用户端 | path: id | - | `src/api/abExperimentPlus.js` | 12 |
| 15 | [ ] | POST | `/api/ab-experiments/{id}/sequential-test` | 用户端 | path: id / body: { alpha } | - | `src/api/abExperimentPlus.js` | 15 |
| 16 | [ ] | POST | `/api/ab-experiments/{id}/bayesian-test` | 用户端 | path: id / body: {} | - | `src/api/abExperimentPlus.js` | 18 |
| 17 | [ ] | GET | `/api/adapter-accounts` | 用户端 | query: params | - | `src/api/adapterAccount.js` | 9 |
| 18 | [ ] | GET | `/api/adapter-accounts/{groupPath(groupCode)}/{id}` | 用户端 | path: groupPath(groupCode), id | - | `src/api/adapterAccount.js` | 12 |
| 19 | [ ] | POST | `/api/adapter-accounts` | 用户端 | body: data | - | `src/api/adapterAccount.js` | 15 |
| 20 | [ ] | PUT | `/api/adapter-accounts/{groupPath(groupCode)}/{id}` | 用户端 | path: groupPath(groupCode), id / body: data | - | `src/api/adapterAccount.js` | 18 |
| 21 | [ ] | DELETE | `/api/adapter-accounts/{groupPath(groupCode)}/{id}` | 用户端 | path: groupPath(groupCode), id | - | `src/api/adapterAccount.js` | 21 |
| 22 | [ ] | PUT | `/api/adapter-accounts/{groupPath(groupCode)}/{id}/status` | 用户端 | path: groupPath(groupCode), id / body: { status } | - | `src/api/adapterAccount.js` | 24 |
| 23 | [ ] | POST | `/api/adapter-accounts/{groupPath(groupCode)}/{id}/test-send` | 用户端 | path: groupPath(groupCode), id / body: data | - | `src/api/adapterAccount.js` | 27 |
| 24 | [ ] | POST | `/api/adapter-accounts/{groupPath(groupCode)}/{id}/refresh-token` | 用户端 | path: groupPath(groupCode), id / body: {} | - | `src/api/adapterAccount.js` | 30 |
| 25 | [ ] | POST | `/api/adapter-accounts/{groupPath(groupCode)}/{id}/register-webhook` | 用户端 | path: groupPath(groupCode), id / body: data | - | `src/api/adapterAccount.js` | 33 |
| 26 | [ ] | POST | `/api/agent-kb-bindings` | 用户端 | body: data | - | `src/api/agentKBBinding.js` | 4 |
| 27 | [ ] | DELETE | `/api/agent-kb-bindings/{agentId}/{kbId}` | 用户端 | path: agentId, kbId | - | `src/api/agentKBBinding.js` | 8 |
| 28 | [ ] | GET | `/api/agent-kb-bindings/by-agent/{agentId}` | 用户端 | path: agentId | - | `src/api/agentKBBinding.js` | 12 |
| 29 | [ ] | GET | `/api/agent-kb-bindings/by-kb/{kbId}` | 用户端 | path: kbId | - | `src/api/agentKBBinding.js` | 16 |
| 30 | [ ] | PUT | `/api/agent-kb-bindings/by-agent/{agentId}` | 用户端 | path: agentId / body: { kb_ids: kbIds } | - | `src/api/agentKBBinding.js` | 20 |
| 31 | [ ] | GET | `/api/agent-quality/accounts/{accountId}/model-status` | 用户端 | path: accountId / query: params | - | `src/api/agentModelStatus.js` | 5 |
| 32 | [ ] | GET | `/api/agent-quality/reviews` | 用户端 | query: params | - | `src/api/agentQuality.js` | 4 |
| 33 | [ ] | POST | `/api/agent-quality/reviews/{reviewId}/verdicts` | 用户端 | path: reviewId / body: data | - | `src/api/agentQuality.js` | 8 |
| 34 | [ ] | GET | `/api/ai-agents` | 用户端 | query: params | - | `src/api/aiAgent.js` | 4 |
| 35 | [ ] | GET | `/api/ai-agents-enabled` | 用户端 | - | - | `src/api/aiAgent.js` | 8 |
| 36 | [ ] | GET | `/api/ai-agents/{id}` | 用户端 | path: id | - | `src/api/aiAgent.js` | 12 |
| 37 | [ ] | GET | `/api/ai-agents/by-code` | 用户端 | body: { agent_code: code } | - | `src/api/aiAgent.js` | 16 |
| 38 | [ ] | POST | `/api/ai-agents` | 用户端 | body: data | - | `src/api/aiAgent.js` | 20 |
| 39 | [ ] | PUT | `/api/ai-agents/{id}` | 用户端 | path: id / body: data | - | `src/api/aiAgent.js` | 24 |
| 40 | [ ] | DELETE | `/api/ai-agents/{id}` | 用户端 | path: id | - | `src/api/aiAgent.js` | 28 |
| 41 | [ ] | POST | `/api/ai-agents/{id}/toggle` | 用户端 | path: id / body: { status } | - | `src/api/aiAgent.js` | 32 |
| 42 | [ ] | POST | `/api/ai-agents/{id}/test` | 用户端 | path: id / body: data | - | `src/api/aiAgent.js` | 36 |
| 43 | [ ] | GET | `/api/ai-agents/{id}/context` | 用户端 | path: id | - | `src/api/aiAgent.js` | 40 |
| 44 | [ ] | GET | `/api/ai-insights/drafts` | 用户端 | query: params | - | `src/api/aiInsightDraft.js` | 8 |
| 45 | [ ] | GET | `/api/ai-insights/drafts/{id}` | 用户端 | path: id | - | `src/api/aiInsightDraft.js` | 11 |
| 46 | [ ] | POST | `/api/ai-insights/drafts` | 用户端 | body: data | - | `src/api/aiInsightDraft.js` | 14 |
| 47 | [ ] | POST | `/api/ai-insights/drafts/generate` | 用户端 | body: data | - | `src/api/aiInsightDraft.js` | 17 |
| 48 | [ ] | POST | `/api/ai-insights/drafts/{id}/confirm` | 用户端 | path: id / body: data | - | `src/api/aiInsightDraft.js` | 20 |
| 49 | [ ] | POST | `/api/ai-insights/drafts/{id}/reject` | 用户端 | path: id / body: data | - | `src/api/aiInsightDraft.js` | 23 |
| 50 | [ ] | GET | `/api/ai-productivity/overview` | 用户端 | query: params | - | `src/api/aiProductivity.js` | 5 |
| 51 | [ ] | GET | `/api/ai-productivity/trend` | 用户端 | query: params | - | `src/api/aiProductivity.js` | 8 |
| 52 | [ ] | GET | `/api/ai-tools` | 用户端 | query: params | - | `src/api/aiTool.js` | 4 |
| 53 | [ ] | GET | `/api/ai-tools/{name}` | 用户端 | path: name | - | `src/api/aiTool.js` | 8 |
| 54 | [ ] | PUT | `/api/ai-tools/{name}/status` | 用户端 | path: name / body: { is_enabled: enabled } | - | `src/api/aiTool.js` | 12 |
| 55 | [ ] | POST | `/api/ai-tools/batch-status` | 用户端 | body: { tools, is_enabled: enabled } | - | `src/api/aiTool.js` | 16 |
| 56 | [ ] | GET | `/api/ai-tools/{toolName}/accounts` | 用户端 | path: toolName | - | `src/api/aiTool.js` | 20 |
| 57 | [ ] | POST | `/api/ai-tools/{toolName}/accounts` | 用户端 | path: toolName / body: { account_type: accountType, account_id: accountId, is_primary: isPrimary } | - | `src/api/aiTool.js` | 24 |
| 58 | [ ] | DELETE | `/api/ai-tools/{toolName}/accounts/{accountType}/{accountId}` | 用户端 | path: toolName, accountType, accountId | - | `src/api/aiTool.js` | 32 |
| 59 | [ ] | GET | `/api/approvals/{id}` | 用户端 | path: id | - | `src/api/approval.js` | 19 |
| 60 | [ ] | POST | `/api/approvals/{id}/decide` | 用户端 | path: id / body: { verdict, note } | - | `src/api/approval.js` | 28 |
| 61 | [ ] | POST | `/api/asset-bundle` | 用户端 | body: data | - | `src/api/assetBundle.js` | 4 |
| 62 | [ ] | PUT | `/api/asset-bundle/{id}` | 用户端 | path: id / body: data | - | `src/api/assetBundle.js` | 7 |
| 63 | [ ] | GET | `/api/asset-bundle/{id}` | 用户端 | path: id | - | `src/api/assetBundle.js` | 10 |
| 64 | [ ] | GET | `/api/asset-bundle/by-aid/{aid}` | 用户端 | path: aid | - | `src/api/assetBundle.js` | 13 |
| 65 | [ ] | POST | `/api/asset-bundle/list` | 用户端 | body: data | - | `src/api/assetBundle.js` | 16 |
| 66 | [ ] | POST | `/api/asset-bundle/{id}/publish` | 用户端 | path: id | - | `src/api/assetBundle.js` | 19 |
| 67 | [ ] | POST | `/api/asset-bundle/{id}/submit-platform` | 用户端 | path: id | - | `src/api/assetBundle.js` | 22 |
| 68 | [ ] | POST | `/api/asset-bundle/{id}/platform-status/refresh` | 用户端 | path: id | - | `src/api/assetBundle.js` | 26 |
| 69 | [ ] | GET | `/api/asset-bundle/{id}/versions?limit={limit}` | 用户端 | path: id, limit | - | `src/api/assetBundle.js` | 30 |
| 70 | [ ] | POST | `/api/asset-bundle/{id}/archive` | 用户端 | path: id | - | `src/api/assetBundle.js` | 33 |
| 71 | [ ] | DELETE | `/api/asset-bundle/{id}` | 用户端 | path: id | - | `src/api/assetBundle.js` | 36 |
| 72 | [ ] | POST | `/api/asset-bundle/weave` | 用户端 | body: data | - | `src/api/assetBundle.js` | 39 |
| 73 | [ ] | POST | `/api/asset-bundle/sandbox-chat` | 用户端 | body: data | - | `src/api/assetBundle.js` | 42 |
| 74 | [ ] | POST | `/api/asset-bundle/merchant-save` | 用户端 | body: data | - | `src/api/assetBundle.js` | 45 |
| 75 | [ ] | POST | `/api/asset-bundle/merchant-parse/{aid}` | 用户端 | path: aid | - | `src/api/assetBundle.js` | 48 |
| 76 | [ ] | POST | `/api/asset-bundle/{id}/enable` | 用户端 | path: id | - | `src/api/assetBundle.js` | 51 |
| 77 | [ ] | POST | `/api/asset-bundle/{id}/disable` | 用户端 | path: id | - | `src/api/assetBundle.js` | 54 |
| 78 | [ ] | POST | `/api/asset-bundle/enabled/list` | 用户端 | - | - | `src/api/assetBundle.js` | 57 |
| 79 | [ ] | POST | `/api/upload` | 用户端 | body: fd | - | `src/api/assetBundle.js` | 62 |
| 80 | [ ] | GET | `/api/v1/asset-market/list` | 用户端 | query: params | - | `src/api/assetMarket.js` | 4 |
| 81 | [ ] | GET | `/api/v1/asset-market/detail/{id}` | 用户端 | path: id | - | `src/api/assetMarket.js` | 7 |
| 82 | [ ] | POST | `/api/v1/asset-market/purchase` | 用户端 | body: data | - | `src/api/assetMarket.js` | 10 |
| 83 | [ ] | POST | `/api/v1/asset-market/sync` | 用户端 | body: data | - | `src/api/assetMarket.js` | 13 |
| 84 | [ ] | GET | `/api/v1/asset-market/credits` | 用户端 | - | - | `src/api/assetMarket.js` | 17 |
| 85 | [ ] | POST | `/api/v1/asset-market/report-usage` | 用户端 | body: data | - | `src/api/assetMarket.js` | 20 |
| 86 | [ ] | GET | `/api/v1/local-assets` | 用户端 | query: params | - | `src/api/assetMarket.js` | 23 |
| 87 | [ ] | GET | `/api/v1/local-assets/{id}` | 用户端 | path: id | - | `src/api/assetMarket.js` | 26 |
| 88 | [ ] | POST | `/api/v1/local-assets` | 用户端 | body: data | - | `src/api/assetMarket.js` | 29 |
| 89 | [ ] | PUT | `/api/v1/local-assets/{id}` | 用户端 | path: id / body: data | - | `src/api/assetMarket.js` | 32 |
| 90 | [ ] | DELETE | `/api/v1/local-assets/{id}` | 用户端 | path: id | - | `src/api/assetMarket.js` | 35 |
| 91 | [ ] | PUT | `/api/v1/local-assets/{id}/toggle-active` | 用户端 | path: id / body: { active } | - | `src/api/assetMarket.js` | 38 |
| 92 | [ ] | GET | `/api/v1/local-assets/sync-log` | 用户端 | query: params | - | `src/api/assetMarket.js` | 41 |
| 93 | [ ] | GET | `/api/backups` | 用户端 | query: params | - | `src/api/backup.js` | 4 |
| 94 | [ ] | GET | `/api/backups/{id}` | 用户端 | path: id | - | `src/api/backup.js` | 8 |
| 95 | [ ] | POST | `/api/backups` | 用户端 | body: data | - | `src/api/backup.js` | 12 |
| 96 | [ ] | DELETE | `/api/backups/{id}` | 用户端 | path: id | - | `src/api/backup.js` | 16 |
| 97 | [ ] | POST | `/api/restore` | 用户端 | body: data | - | `src/api/backup.js` | 20 |
| 98 | [ ] | GET | `/api/restore/list` | 用户端 | query: params | - | `src/api/backup.js` | 24 |
| 99 | [ ] | GET | `/api/restore/last` | 用户端 | - | - | `src/api/backup.js` | 28 |
| 100 | [ ] | GET | `/api/bad-cases` | 用户端 | query: params | - | `src/api/badCase.js` | 44 |
| 101 | [ ] | GET | `/api/bad-cases/stats` | 用户端 | body: undefined | - | `src/api/badCase.js` | 50 |
| 102 | [ ] | GET | `/api/bad-cases/taxonomy` | 用户端 | body: undefined | - | `src/api/badCase.js` | 57 |
| 103 | [ ] | GET | `/api/bad-cases/{id}` | 用户端 | path: id | - | `src/api/badCase.js` | 61 |
| 104 | [ ] | POST | `/api/bad-cases` | 用户端 | body: input | - | `src/api/badCase.js` | 69 |
| 105 | [ ] | POST | `/api/bad-cases/{id}/label` | 用户端 | path: id / body: { label, note } | - | `src/api/badCase.js` | 76 |
| 106 | [ ] | POST | `/api/bad-cases/{id}/dismiss` | 用户端 | path: id / body: { reason } | - | `src/api/badCase.js` | 82 |
| 107 | [ ] | POST | `/api/bad-cases/export` | 用户端 | body: { labels, limit } | - | `src/api/badCase.js` | 89 |
| 108 | [ ] | GET | `/api/clues/list` | 用户端 | query: params | - | `src/api/batchOperation.js` | 86 |
| 109 | [ ] | POST | `/api/batch/import` | 用户端 | body: fd | - | `src/api/batchOperation.js` | 116 |
| 110 | [ ] | GET | `/api/batch/template` | 用户端 | query: type | - | `src/api/batchOperation.js` | 122 |
| 111 | [ ] | POST | `/api/batch/export` | 用户端 | body: new URLSearchParams({ type: data?.type \|\| 'clue', format: data?.format \|\| 'csv', ids: toIdList(data?.ids).join(',') }).toString() | - | `src/api/batchOperation.js` | 131 |
| 112 | [ ] | POST | `/api/batch/delete` | 用户端 | body: { ids: toIdList(data?.ids) } | - | `src/api/batchOperation.js` | 147 |
| 113 | [ ] | POST | `/api/batch/update` | 用户端 | body: { ids: toIdList(data?.ids), fields: toFieldMap(data?.fields) } | - | `src/api/batchOperation.js` | 172 |
| 114 | [ ] | GET | `/api/batch/tools` | 用户端 | - | - | `src/api/batchOperation.js` | 179 |
| 115 | [ ] | GET | `/api/batch/histories` | 用户端 | query: params | - | `src/api/batchOperation.js` | 222 |
| 116 | [ ] | POST | `/api/batch/histories/{id}/cancel` | 用户端 | path: id | - | `src/api/batchOperation.js` | 225 |
| 117 | [ ] | GET | `/api/batch/histories/{id}` | 用户端 | path: id | - | `src/api/batchOperation.js` | 228 |
| 118 | [ ] | POST | `/api/batch/preview` | 用户端 | body: { operation_type: tool, data_type: 'clue', ids } | - | `src/api/batchOperation.js` | 238 |
| 119 | [ ] | GET | `/api/bridge/extension/package` | 用户端 | body: undefined | - | `src/api/bridgeExtension.js` | 11 |
| 120 | [ ] | GET | `/api/browser-automation/tasks` | 用户端 | query: params | - | `src/api/browserAutomation.js` | 6 |
| 121 | [ ] | GET | `/api/browser-automation/tasks/{id}` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 9 |
| 122 | [ ] | POST | `/api/browser-automation/tasks` | 用户端 | body: data | - | `src/api/browserAutomation.js` | 12 |
| 123 | [ ] | PUT | `/api/browser-automation/tasks/{id}` | 用户端 | path: id / body: data | - | `src/api/browserAutomation.js` | 15 |
| 124 | [ ] | DELETE | `/api/browser-automation/tasks/{id}` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 18 |
| 125 | [ ] | POST | `/api/browser-automation/tasks/{id}/publish` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 21 |
| 126 | [ ] | POST | `/api/browser-automation/tasks/{id}/run` | 用户端 | path: id / body: {} | - | `src/api/browserAutomation.js` | 27 |
| 127 | [ ] | POST | `/api/browser-automation/tasks/{id}/pause` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 30 |
| 128 | [ ] | POST | `/api/browser-automation/tasks/{id}/resume` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 33 |
| 129 | [ ] | POST | `/api/browser-automation/tasks/{id}/archive` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 36 |
| 130 | [ ] | PUT | `/api/browser-automation/tasks/{id}/dependency` | 用户端 | path: id / body: data | - | `src/api/browserAutomation.js` | 39 |
| 131 | [ ] | GET | `/api/browser-automation/sessions` | 用户端 | query: params | - | `src/api/browserAutomation.js` | 44 |
| 132 | [ ] | GET | `/api/browser-automation/sessions/{id}` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 47 |
| 133 | [ ] | GET | `/api/browser-automation/sessions/{id}/steps` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 50 |
| 134 | [ ] | GET | `/api/browser-automation/tasks/{taskId}/sessions` | 用户端 | path: taskId / query: params | - | `src/api/browserAutomation.js` | 54 |
| 135 | [ ] | POST | `/api/browser-automation/sessions/{id}/stop` | 用户端 | path: id / body: { reason: reason \|\| '' } | - | `src/api/browserAutomation.js` | 57 |
| 136 | [ ] | GET | `/api/browser-automation/sessions/{id}/confirm-gate` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 62 |
| 137 | [ ] | POST | `/api/browser-automation/sessions/{id}/confirm` | 用户端 | path: id / body: { payload_hash: hash } | - | `src/api/browserAutomation.js` | 72 |
| 138 | [ ] | GET | `/api/browser-automation/sessions/{id}/logs` | 用户端 | path: id / body: direction ? { direction } : undefined | - | `src/api/browserAutomation.js` | 93 |
| 139 | [ ] | GET | `/api/browser-automation/sessions/{id}/export` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 97 |
| 140 | [ ] | GET | `/api/browser-automation/tasks/{taskId}/receipts` | 用户端 | path: taskId | - | `src/api/browserAutomation.js` | 102 |
| 141 | [ ] | GET | `/api/browser-automation/cron` | 用户端 | - | - | `src/api/browserAutomation.js` | 107 |
| 142 | [ ] | POST | `/api/browser-automation/cron` | 用户端 | body: data | - | `src/api/browserAutomation.js` | 110 |
| 143 | [ ] | PUT | `/api/browser-automation/cron/{id}` | 用户端 | path: id / body: data | - | `src/api/browserAutomation.js` | 113 |
| 144 | [ ] | DELETE | `/api/browser-automation/cron/{id}` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 116 |
| 145 | [ ] | POST | `/api/browser-automation/cron/{id}/enable` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 119 |
| 146 | [ ] | POST | `/api/browser-automation/cron/{id}/disable` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 122 |
| 147 | [ ] | GET | `/api/browser-automation/host/status` | 用户端 | - | - | `src/api/browserAutomation.js` | 127 |
| 148 | [ ] | POST | `/api/browser-automation/host/token/reset` | 用户端 | - | - | `src/api/browserAutomation.js` | 130 |
| 149 | [ ] | GET | `/api/browser-automation/platforms` | 用户端 | - | - | `src/api/browserAutomation.js` | 135 |
| 150 | [ ] | GET | `/api/browser-automation/platforms/{id}/locators` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 138 |
| 151 | [ ] | GET | `/api/v1/capabilities/cells` | 用户端 | body: undefined | - | `src/api/capabilityAdmin.js` | 3 |
| 152 | [ ] | GET | `/api/v1/capabilities/resolve` | 用户端 | query: params | - | `src/api/capabilityAdmin.js` | 4 |
| 153 | [ ] | GET | `/api/capabilities` | 用户端 | - | - | `src/api/capabilityDiagnostics.js` | 12 |
| 154 | [ ] | GET | `/api/channel-accounts` | 用户端 | query: params | - | `src/api/channelAccount.js` | 7 |
| 155 | [ ] | GET | `/api/channel-accounts/managed` | 用户端 | query: params | - | `src/api/channelAccount.js` | 10 |
| 156 | [ ] | GET | `/api/channel-accounts/options` | 用户端 | query: params | - | `src/api/channelAccount.js` | 13 |
| 157 | [ ] | GET | `/api/channel-accounts/{id}` | 用户端 | path: id | - | `src/api/channelAccount.js` | 16 |
| 158 | [ ] | POST | `/api/channel-accounts` | 用户端 | body: data | - | `src/api/channelAccount.js` | 19 |
| 159 | [ ] | PUT | `/api/channel-accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/channelAccount.js` | 22 |
| 160 | [ ] | DELETE | `/api/channel-accounts/{id}` | 用户端 | path: id | - | `src/api/channelAccount.js` | 25 |
| 161 | [ ] | GET | `/api/manage/lead-mining-agents` | 管理端 | query: params | - | `src/api/channelAccount.js` | 29 |
| 162 | [ ] | GET | `/api/conversation-context` | 用户端 | query: params | - | `src/api/channelAccount.js` | 33 |
| 163 | [ ] | GET | `/api/channel-agent-bindings` | 用户端 | query: params | - | `src/api/channelAgentBinding.js` | 4 |
| 164 | [ ] | GET | `/api/channel-agent-bindings/by-agent/{agentId}` | 用户端 | path: agentId | - | `src/api/channelAgentBinding.js` | 8 |
| 165 | [ ] | POST | `/api/channel-agent-bindings` | 用户端 | body: data | - | `src/api/channelAgentBinding.js` | 12 |
| 166 | [ ] | PUT | `/api/channel-agent-bindings/{id}` | 用户端 | path: id / body: data | - | `src/api/channelAgentBinding.js` | 16 |
| 167 | [ ] | DELETE | `/api/channel-agent-bindings/{id}` | 用户端 | path: id | - | `src/api/channelAgentBinding.js` | 20 |
| 168 | [ ] | GET | `/api/channel-groups/catalog` | 用户端 | - | - | `src/api/channelCatalog.js` | 5 |
| 169 | [ ] | PUT | `/api/channel-groups/{groupCode}/tenant-enabled` | 用户端 | path: groupCode / body: { enabled } | - | `src/api/channelCatalog.js` | 8 |
| 170 | [ ] | GET | `/api/channel-accounts/managed` | 用户端 | query: params | - | `src/api/channelCatalog.js` | 11 |
| 171 | [ ] | PUT | `/api/channel-accounts/{id}/managed` | 用户端 | path: id / body: data | - | `src/api/channelCatalog.js` | 14 |
| 172 | [ ] | PUT | `/api/channel-accounts/{id}/status` | 用户端 | path: id / body: { status } | - | `src/api/channelCatalog.js` | 17 |
| 173 | [ ] | GET | `/api/channel-groups` | 用户端 | query: params | - | `src/api/channelGroup.js` | 4 |
| 174 | [ ] | GET | `/api/channel-groups/options` | 用户端 | query: params | - | `src/api/channelGroup.js` | 8 |
| 175 | [ ] | GET | `/api/channel-groups/{groupCode}` | 用户端 | path: groupCode | - | `src/api/channelGroup.js` | 12 |
| 176 | [ ] | PUT | `/api/channel-groups/{groupCode}/tenant-enabled` | 用户端 | path: groupCode / body: { enabled } | - | `src/api/channelGroup.js` | 16 |
| 177 | [ ] | POST | `/api/channel-groups` | 用户端 | body: data | - | `src/api/channelGroup.js` | 20 |
| 178 | [ ] | PUT | `/api/channel-groups/{groupCode}` | 用户端 | path: groupCode / body: data | - | `src/api/channelGroup.js` | 24 |
| 179 | [ ] | DELETE | `/api/channel-groups/{groupCode}` | 用户端 | path: groupCode | - | `src/api/channelGroup.js` | 28 |
| 180 | [ ] | GET | `/api/identify-codes` | 用户端 | query: params | - | `src/api/channelIdentifyCode.js` | 5 |
| 181 | [ ] | POST | `/api/identify-codes/rotate-for-account` | 用户端 | body: { account_id: accountId } | - | `src/api/channelIdentifyCode.js` | 8 |
| 182 | [ ] | GET | `/api/chat-channels` | 用户端 | query: params | - | `src/api/chatChannel.js` | 4 |
| 183 | [ ] | GET | `/api/chat-channels/{channelId}` | 用户端 | path: channelId | - | `src/api/chatChannel.js` | 8 |
| 184 | [ ] | POST | `/api/chat-channels` | 用户端 | body: data | - | `src/api/chatChannel.js` | 19 |
| 185 | [ ] | PUT | `/api/chat-channels/{channelId}` | 用户端 | path: channelId / body: data | - | `src/api/chatChannel.js` | 23 |
| 186 | [ ] | DELETE | `/api/chat-channels/{channelId}` | 用户端 | path: channelId | - | `src/api/chatChannel.js` | 27 |
| 187 | [ ] | POST | `/api/chat-channels/{channelId}/rotate-key` | 用户端 | path: channelId | - | `src/api/chatChannel.js` | 31 |
| 188 | [ ] | POST | `/api/chat-channels/{channelId}/reset-secret` | 用户端 | path: channelId | - | `src/api/chatChannel.js` | 35 |
| 189 | [ ] | GET | `/api/churn/prediction` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 4 |
| 190 | [ ] | GET | `/api/churn-prediction` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 7 |
| 191 | [ ] | GET | `/api/churn-prediction/users` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 10 |
| 192 | [ ] | GET | `/api/churn-prediction/warnings` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 13 |
| 193 | [ ] | GET | `/api/churn/unhandled-warnings` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 16 |
| 194 | [ ] | POST | `/api/churn/warnings/{id}/handle` | 用户端 | path: id / body: data | - | `src/api/churnPrediction.js` | 19 |
| 195 | [ ] | GET | `/api/churn-prediction/model-config` | 用户端 | - | - | `src/api/churnPrediction.js` | 22 |
| 196 | [ ] | POST | `/api/churn-prediction/model-config` | 用户端 | body: data | - | `src/api/churnPrediction.js` | 25 |
| 197 | [ ] | GET | `/api/churn-prediction/statistics` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 28 |
| 198 | [ ] | GET | `/api/churn/risk-distribution` | 用户端 | - | - | `src/api/churnPrediction.js` | 31 |
| 199 | [ ] | POST | `/api/churn/warnings/intervene` | 用户端 | body: data | - | `src/api/churnPrediction.js` | 38 |
| 200 | [ ] | POST | `/api/user-segment/rfm/calculate` | 用户端 | body: data | - | `src/api/churnPrediction.js` | 50 |
| 201 | [ ] | DELETE | `/api/clues/delete/{id}` | 用户端 | path: id | - | `src/api/clue.js` | 5 |
| 202 | [ ] | GET | `/api/clues/list?{q}` | 用户端 | path: q | - | `src/api/clue.js` | 12 |
| 203 | [ ] | GET | `/api/clues/statistics` | 用户端 | - | - | `src/api/clue.js` | 15 |
| 204 | [ ] | GET | `/api/clues/statistics/range?{q}` | 用户端 | path: q | - | `src/api/clue.js` | 23 |
| 205 | [ ] | POST | `/api/clues/import` | 用户端 | body: data | - | `src/api/clue.js` | 26 |
| 206 | [ ] | PUT | `/api/clues/{id}` | 用户端 | path: id / body: data | - | `src/api/clue.js` | 30 |
| 207 | [ ] | GET | `/api/system/stats` | 用户端 | - | - | `src/api/cockpit.js` | 4 |
| 208 | [ ] | GET | `/api/monitor/health` | 用户端 | - | - | `src/api/cockpit.js` | 8 |
| 209 | [ ] | GET | `/api/monitor/node-health` | 用户端 | - | - | `src/api/cockpit.js` | 12 |
| 210 | [ ] | GET | `/api/monitor/anomalies` | 用户端 | body: { limit } | - | `src/api/cockpit.js` | 16 |
| 211 | [ ] | GET | `/api/ai/sales-cockpit` | 用户端 | - | - | `src/api/cockpit.js` | 24 |
| 212 | [ ] | GET | `/api/v1/commerce/profiles` | 用户端 | - | - | `src/api/commerce.js` | 6 |
| 213 | [ ] | GET | `/api/v1/commerce/orders` | 用户端 | query: params | - | `src/api/commerce.js` | 7 |
| 214 | [ ] | GET | `/api/v1/commerce/operations` | 用户端 | query: params | - | `src/api/commerce.js` | 8 |
| 215 | [ ] | POST | `/api/v1/commerce/operations` | 用户端 | body: data | - | `src/api/commerce.js` | 10 |
| 216 | [ ] | POST | `/api/v1/commerce/operations/{id}/preflight` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 11 |
| 217 | [ ] | POST | `/api/v1/commerce/operations/{id}/approve` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 12 |
| 218 | [ ] | POST | `/api/v1/commerce/operations/{id}/submit` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 13 |
| 219 | [ ] | POST | `/api/v1/commerce/operations/{id}/observe` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 14 |
| 220 | [ ] | POST | `/api/v1/commerce/operations/{id}/cancel` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 15 |
| 221 | [ ] | POST | `/api/v1/commerce/operations/{id}/claim` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 16 |
| 222 | [ ] | POST | `/api/v1/commerce/operations/{id}/evidence` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 17 |
| 223 | [ ] | POST | `/api/v1/commerce/operations/{id}/review` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 18 |
| 224 | [ ] | PUT | `/api/v1/commerce/policy` | 用户端 | body: data | - | `src/api/commerce.js` | 19 |
| 225 | [ ] | PUT | `/api/v1/commerce/members` | 用户端 | body: data | - | `src/api/commerce.js` | 20 |
| 226 | [ ] | GET | `/api/companies` | 用户端 | query: params | - | `src/api/company.js` | 7 |
| 227 | [ ] | GET | `/api/companies/{id}` | 用户端 | path: id | - | `src/api/company.js` | 10 |
| 228 | [ ] | POST | `/api/companies` | 用户端 | body: data | - | `src/api/company.js` | 13 |
| 229 | [ ] | PUT | `/api/companies/{id}` | 用户端 | path: id / body: data | - | `src/api/company.js` | 16 |
| 230 | [ ] | DELETE | `/api/companies/{id}` | 用户端 | path: id | - | `src/api/company.js` | 19 |
| 231 | [ ] | GET | `/api/companies/{companyId}/relations` | 用户端 | path: companyId | - | `src/api/company.js` | 22 |
| 232 | [ ] | GET | `/api/customers/{customerId}/company-relations` | 用户端 | path: customerId | - | `src/api/company.js` | 25 |
| 233 | [ ] | POST | `/api/customers/{customerId}/company-relations` | 用户端 | path: customerId / body: data | - | `src/api/company.js` | 28 |
| 234 | [ ] | DELETE | `/api/customers/{customerId}/company-relations/{relationId}` | 用户端 | path: customerId, relationId | - | `src/api/company.js` | 31 |
| 235 | [ ] | GET | `/api/manage/config-params` | 管理端 | query: group, include_deprecated | - | `src/api/configParams.js` | 8 |
| 236 | [ ] | GET | `/api/manage/config-params/groups` | 管理端 | - | - | `src/api/configParams.js` | 17 |
| 237 | [ ] | GET | `/api/manage/config-params/audit-logs` | 管理端 | query: limit | - | `src/api/configParams.js` | 21 |
| 238 | [ ] | PUT | `/api/manage/config-params/{group}/{key}` | 管理端 | path: group, key / body: { value } | - | `src/api/configParams.js` | 25 |
| 239 | [ ] | POST | `/api/manage/config-params/{group}/{key}/reset` | 管理端 | path: group, key | - | `src/api/configParams.js` | 29 |
| 240 | [ ] | POST | `/api/manage/config-params/{group}/reset` | 管理端 | path: group | - | `src/api/configParams.js` | 33 |
| 241 | [ ] | PUT | `/api/manage/platform-host` | 管理端 | body: { address } | - | `src/api/configParams.js` | 47 |
| 242 | [ ] | POST | `/api/manage/platform-host/connectivity` | 管理端 | body: { address: address \|\| '' } | - | `src/api/configParams.js` | 56 |
| 243 | [ ] | GET | `/api/contacts/{customerId}/consents` | 用户端 | path: customerId / query: params | - | `src/api/contactConsent.js` | 12 |
| 244 | [ ] | POST | `/api/contacts/{customerId}/consents` | 用户端 | path: customerId / body: data | - | `src/api/contactConsent.js` | 16 |
| 245 | [ ] | GET | `/api/contacts/{customerId}/preferences` | 用户端 | path: customerId | - | `src/api/contactConsent.js` | 20 |
| 246 | [ ] | PUT | `/api/contacts/{customerId}/preferences` | 用户端 | path: customerId / body: data | - | `src/api/contactConsent.js` | 24 |
| 247 | [ ] | GET | `/api/conversion-funnels` | 用户端 | query: params | - | `src/api/conversionFunnel.js` | 5 |
| 248 | [ ] | GET | `/api/conversion-funnels/stage` | 用户端 | query: stage | - | `src/api/conversionFunnel.js` | 8 |
| 249 | [ ] | GET | `/api/manage/crm/dictionaries/{parent}` | 管理端 | path: parent | - | `src/api/crm.js` | 7 |
| 250 | [ ] | GET | `/api/manage/crm/customers` | 管理端 | query: params | - | `src/api/crm.js` | 10 |
| 251 | [ ] | GET | `/api/manage/crm/customers/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 13 |
| 252 | [ ] | POST | `/api/manage/crm/customers` | 管理端 | body: data | - | `src/api/crm.js` | 16 |
| 253 | [ ] | PUT | `/api/manage/crm/customers/{id}` | 管理端 | path: id / body: data | - | `src/api/crm.js` | 19 |
| 254 | [ ] | DELETE | `/api/manage/crm/customers/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 22 |
| 255 | [ ] | POST | `/api/manage/crm/dedupe/scan` | 管理端 | body: data | - | `src/api/crm.js` | 25 |
| 256 | [ ] | POST | `/api/manage/crm/merge` | 管理端 | body: data | - | `src/api/crm.js` | 28 |
| 257 | [ ] | GET | `/api/manage/crm/merge/audit` | 管理端 | body: { customer_id: customerId } | - | `src/api/crm.js` | 31 |
| 258 | [ ] | POST | `/api/manage/crm/import` | 管理端 | body: data | - | `src/api/crm.js` | 34 |
| 259 | [ ] | GET | `/api/manage/crm/export` | 管理端 | query: params / body: config | - | `src/api/crm.js` | 48 |
| 260 | [ ] | GET | `/api/manage/crm/360/{id}` | 管理端 | path: id / query: params | - | `src/api/crm.js` | 51 |
| 261 | [ ] | GET | `/api/manage/crm/cross-industry` | 管理端 | query: params | - | `src/api/crm.js` | 54 |
| 262 | [ ] | POST | `/api/manage/crm/ai/analyze` | 管理端 | body: data | - | `src/api/crm.js` | 57 |
| 263 | [ ] | GET | `/api/manage/crm/contacts` | 管理端 | query: params | - | `src/api/crm.js` | 60 |
| 264 | [ ] | POST | `/api/manage/crm/contacts` | 管理端 | body: data | - | `src/api/crm.js` | 63 |
| 265 | [ ] | PUT | `/api/manage/crm/contacts/{id}` | 管理端 | path: id / body: data | - | `src/api/crm.js` | 66 |
| 266 | [ ] | DELETE | `/api/manage/crm/contacts/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 69 |
| 267 | [ ] | GET | `/api/manage/crm/suppliers` | 管理端 | query: params | - | `src/api/crm.js` | 72 |
| 268 | [ ] | POST | `/api/manage/crm/suppliers` | 管理端 | body: data | - | `src/api/crm.js` | 75 |
| 269 | [ ] | PUT | `/api/manage/crm/suppliers/{id}` | 管理端 | path: id / body: data | - | `src/api/crm.js` | 78 |
| 270 | [ ] | DELETE | `/api/manage/crm/suppliers/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 81 |
| 271 | [ ] | GET | `/api/manage/crm/service-providers` | 管理端 | query: params | - | `src/api/crm.js` | 84 |
| 272 | [ ] | POST | `/api/manage/crm/service-providers` | 管理端 | body: data | - | `src/api/crm.js` | 87 |
| 273 | [ ] | PUT | `/api/manage/crm/service-providers/{id}` | 管理端 | path: id / body: data | - | `src/api/crm.js` | 90 |
| 274 | [ ] | DELETE | `/api/manage/crm/service-providers/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 93 |
| 275 | [ ] | POST | `/api/manage/crm/clue/archive` | 管理端 | body: data | - | `src/api/crm.js` | 96 |
| 276 | [ ] | GET | `/api/cross-account-search/customers` | 用户端 | query: params | - | `src/api/crossAccountSearch.js` | 7 |
| 277 | [ ] | POST | `/api/customer-sessions/{sessionId}/csat` | 用户端 | path: sessionId / body: data | - | `src/api/csat.js` | 4 |
| 278 | [ ] | GET | `/api/csat/stats` | 用户端 | query: params | - | `src/api/csat.js` | 7 |
| 279 | [ ] | GET | `/api/csat/trend` | 用户端 | query: params | - | `src/api/csat.js` | 10 |
| 280 | [ ] | GET | `/api/csat/negative` | 用户端 | query: params | - | `src/api/csat.js` | 13 |
| 281 | [ ] | POST | `/api/customer-sessions/{sessionId}/csat/trigger` | 用户端 | path: sessionId / body: {} | - | `src/api/csat.js` | 16 |
| 282 | [ ] | GET | `/api/csat/template` | 用户端 | - | - | `src/api/csat.js` | 18 |
| 283 | [ ] | PUT | `/api/csat/template` | 用户端 | body: data | - | `src/api/csat.js` | 19 |
| 284 | [ ] | GET | `/api/custom-tools` | 用户端 | - | - | `src/api/customIntegration.js` | 6 |
| 285 | [ ] | POST | `/api/custom-tools/import` | 用户端 | body: payload | - | `src/api/customIntegration.js` | 10 |
| 286 | [ ] | DELETE | `/api/custom-tools/{id}` | 用户端 | path: id | - | `src/api/customIntegration.js` | 14 |
| 287 | [ ] | GET | `/api/mcp-servers` | 用户端 | - | - | `src/api/customIntegration.js` | 18 |
| 288 | [ ] | POST | `/api/mcp-servers` | 用户端 | body: payload | - | `src/api/customIntegration.js` | 22 |
| 289 | [ ] | DELETE | `/api/mcp-servers/{id}` | 用户端 | path: id | - | `src/api/customIntegration.js` | 26 |
| 290 | [ ] | PUT | `/api/mcp-servers/{id}/enabled` | 用户端 | path: id / body: { enabled } | - | `src/api/customIntegration.js` | 30 |
| 291 | [ ] | GET | `/api/mcp-servers/{id}/test` | 用户端 | path: id | - | `src/api/customIntegration.js` | 34 |
| 292 | [ ] | GET | `/api/custom-reports` | 用户端 | query: params | - | `src/api/customReport.js` | 4 |
| 293 | [ ] | GET | `/api/custom-reports/{id}` | 用户端 | path: id | - | `src/api/customReport.js` | 7 |
| 294 | [ ] | POST | `/api/custom-reports` | 用户端 | body: data | - | `src/api/customReport.js` | 10 |
| 295 | [ ] | PUT | `/api/custom-reports/{id}` | 用户端 | path: id / body: data | - | `src/api/customReport.js` | 13 |
| 296 | [ ] | DELETE | `/api/custom-reports/{id}` | 用户端 | path: id | - | `src/api/customReport.js` | 16 |
| 297 | [ ] | GET | `/api/custom-reports/templates` | 用户端 | - | - | `src/api/customReport.js` | 19 |
| 298 | [ ] | POST | `/api/custom-reports/templates/{id}/use` | 用户端 | path: id | - | `src/api/customReport.js` | 22 |
| 299 | [ ] | GET | `/api/custom-reports/{id}/data` | 用户端 | path: id / query: params | - | `src/api/customReport.js` | 25 |
| 300 | [ ] | GET | `/api/custom-reports/{id}/data?format=export` | 用户端 | path: id | - | `src/api/customReport.js` | 41 |
| 301 | [ ] | GET | `/api/custom-reports/{id}/data?format=run` | 用户端 | path: id | - | `src/api/customReport.js` | 44 |
| 302 | [ ] | POST | `/api/agent-quality/accounts/{accountId}/tag-suggestions/{suggestionId}/decision` | 用户端 | path: accountId, suggestionId / body: decision | - | `src/api/customer360.js` | 8 |
| 303 | [ ] | GET | `/api/customer-360/basic?user_id={id}` | 用户端 | path: id / body: undefined; { signal } | - | `src/api/customer360.js` | 11 |
| 304 | [ ] | GET | `/api/customer-360/events` | 用户端 | query: params / body: { signal } | - | `src/api/customer360.js` | 14 |
| 305 | [ ] | GET | `/api/customer-360/sessions` | 用户端 | query: params / body: { signal } | - | `src/api/customer360.js` | 17 |
| 306 | [ ] | GET | `/api/customer-360/tags?user_id={id}` | 用户端 | path: id / body: undefined; { signal } | - | `src/api/customer360.js` | 20 |
| 307 | [ ] | GET | `/api/customer-360/messages` | 用户端 | query: params / body: { signal } | - | `src/api/customer360.js` | 23 |
| 308 | [ ] | GET | `/api/customer-360/orders` | 用户端 | query: params / body: { signal } | - | `src/api/customer360.js` | 27 |
| 309 | [ ] | GET | `/api/customer-360/opportunities` | 用户端 | body: { customer_id: customerId, page, page_size: pageSize, unmatched } | - | `src/api/customer360.js` | 30 |
| 310 | [ ] | GET | `/api/customer-360/list` | 用户端 | query: params | - | `src/api/customer360.js` | 64 |
| 311 | [ ] | GET | `/api/customer-360/basic?user_id={id}` | 用户端 | path: id | - | `src/api/customer360.js` | 67 |
| 312 | [ ] | POST | `/api/customer/{id}/tags` | 用户端 | path: id / body: { tag } | - | `src/api/customer360.js` | 94 |
| 313 | [ ] | DELETE | `/api/customer/{id}/tags/{tag}${source ? ` | 用户端 | path: id, tag | - | `src/api/customer360.js` | 97 |
| 314 | [ ] | POST | `/api/events/track` | 用户端 | body: data | - | `src/api/customerEvent.js` | 4 |
| 315 | [ ] | POST | `/api/events/pageview` | 用户端 | body: data | - | `src/api/customerEvent.js` | 7 |
| 316 | [ ] | POST | `/api/events/click` | 用户端 | body: data | - | `src/api/customerEvent.js` | 10 |
| 317 | [ ] | POST | `/api/events/purchase` | 用户端 | body: data | - | `src/api/customerEvent.js` | 13 |
| 318 | [ ] | POST | `/api/events/signup` | 用户端 | body: data | - | `src/api/customerEvent.js` | 16 |
| 319 | [ ] | POST | `/api/events/login` | 用户端 | body: data | - | `src/api/customerEvent.js` | 19 |
| 320 | [ ] | POST | `/api/events/add-to-cart` | 用户端 | body: data | - | `src/api/customerEvent.js` | 22 |
| 321 | [ ] | GET | `/api/events/customer/{customerId}` | 用户端 | path: customerId / query: params | - | `src/api/customerEvent.js` | 25 |
| 322 | [ ] | GET | `/api/events/stats` | 用户端 | query: params | - | `src/api/customerEvent.js` | 28 |
| 323 | [ ] | DELETE | `/api/events/customer/{id}` | 用户端 | path: id | - | `src/api/customerEvent.js` | 40 |
| 324 | [ ] | GET | `/api/customer-events/list` | 用户端 | query: params | - | `src/api/customerEvent.js` | 44 |
| 325 | [ ] | GET | `/api/customer-import-jobs` | 用户端 | query: params | - | `src/api/customerImportJob.js` | 8 |
| 326 | [ ] | GET | `/api/customer-import-jobs/{id}` | 用户端 | path: id | - | `src/api/customerImportJob.js` | 11 |
| 327 | [ ] | GET | `/api/customer-import-jobs/template` | 用户端 | body: { entity_type: entityType } | - | `src/api/customerImportJob.js` | 14 |
| 328 | [ ] | UPLOAD | `/api/customer-import-jobs/precheck` | 用户端 | body: formData | - | `src/api/customerImportJob.js` | 17 |
| 329 | [ ] | POST | `/api/customer-import-jobs/{id}/execute` | 用户端 | path: id / body: confirmation | - | `src/api/customerImportJob.js` | 20 |
| 330 | [ ] | GET | `/api/customer-import-jobs/{id}/errors` | 用户端 | path: id | - | `src/api/customerImportJob.js` | 23 |
| 331 | [ ] | GET | `/api/customer-import-jobs/{id}/errors/download` | 用户端 | path: id / body: {} | - | `src/api/customerImportJob.js` | 26 |
| 332 | [ ] | POST | `/api/customer-import-jobs` | 用户端 | body: data | - | `src/api/customerImportJob.js` | 29 |
| 333 | [ ] | GET | `/api/customer-journey/overview` | 用户端 | - | - | `src/api/customerJourney.js` | 4 |
| 334 | [ ] | GET | `/api/customer-journey/overview?customer_id={customerId}` | 用户端 | path: customerId | - | `src/api/customerJourney.js` | 8 |
| 335 | [ ] | GET | `/api/customer-journey/stages` | 用户端 | - | - | `src/api/customerJourney.js` | 12 |
| 336 | [ ] | GET | `/api/customer-journey/by-stage?stage={stage}` | 用户端 | path: stage | - | `src/api/customerJourney.js` | 16 |
| 337 | [ ] | POST | `/api/customer-journey/transition` | 用户端 | body: data | - | `src/api/customerJourney.js` | 20 |
| 338 | [ ] | POST | `/api/customer-journey/touch` | 用户端 | body: data | - | `src/api/customerJourney.js` | 24 |
| 339 | [ ] | GET | `/api/manage/customer-profile-agents` | 管理端 | query: params | - | `src/api/customerProfileAgent.js` | 7 |
| 340 | [ ] | GET | `/api/manage/customer-profile-agents/{id}` | 管理端 | path: id | - | `src/api/customerProfileAgent.js` | 10 |
| 341 | [ ] | POST | `/api/manage/customer-profile-agents` | 管理端 | body: data | - | `src/api/customerProfileAgent.js` | 13 |
| 342 | [ ] | PUT | `/api/manage/customer-profile-agents/{id}` | 管理端 | path: id / body: data | - | `src/api/customerProfileAgent.js` | 16 |
| 343 | [ ] | DELETE | `/api/manage/customer-profile-agents/{id}` | 管理端 | path: id | - | `src/api/customerProfileAgent.js` | 19 |
| 344 | [ ] | POST | `/api/agents` | 用户端 | body: data | - | `src/api/customerService.js` | 4 |
| 345 | [ ] | GET | `/api/agents/{id}` | 用户端 | path: id | - | `src/api/customerService.js` | 7 |
| 346 | [ ] | GET | `/api/agents/online` | 用户端 | - | - | `src/api/customerService.js` | 10 |
| 347 | [ ] | GET | `/api/agents/all` | 用户端 | - | - | `src/api/customerService.js` | 13 |
| 348 | [ ] | PUT | `/api/agents/{id}/status` | 用户端 | path: id / body: data | - | `src/api/customerService.js` | 16 |
| 349 | [ ] | POST | `/api/agents/{id}/online` | 用户端 | path: id | - | `src/api/customerService.js` | 19 |
| 350 | [ ] | POST | `/api/agents/{id}/offline` | 用户端 | path: id | - | `src/api/customerService.js` | 22 |
| 351 | [ ] | GET | `/api/agents/{id}/sessions` | 用户端 | path: id | - | `src/api/customerService.js` | 25 |
| 352 | [ ] | GET | `/api/agents/me` | 用户端 | - | - | `src/api/customerService.js` | 28 |
| 353 | [ ] | GET | `/api/quick-replies` | 用户端 | query: params | - | `src/api/customerService.js` | 32 |
| 354 | [ ] | GET | `/api/quick-replies/categories` | 用户端 | - | - | `src/api/customerService.js` | 35 |
| 355 | [ ] | POST | `/api/quick-replies` | 用户端 | body: data | - | `src/api/customerService.js` | 38 |
| 356 | [ ] | PUT | `/api/quick-replies/{id}` | 用户端 | path: id / body: data | - | `src/api/customerService.js` | 41 |
| 357 | [ ] | DELETE | `/api/quick-replies/{id}` | 用户端 | path: id | - | `src/api/customerService.js` | 44 |
| 358 | [ ] | GET | `/api/session-tags` | 用户端 | - | - | `src/api/customerService.js` | 48 |
| 359 | [ ] | POST | `/api/session-tags` | 用户端 | body: data | - | `src/api/customerService.js` | 51 |
| 360 | [ ] | PUT | `/api/session-tags/{id}` | 用户端 | path: id / body: data | - | `src/api/customerService.js` | 54 |
| 361 | [ ] | DELETE | `/api/session-tags/{id}` | 用户端 | path: id | - | `src/api/customerService.js` | 57 |
| 362 | [ ] | GET | `/api/ai-suggestions` | 用户端 | body: { session_id: sessionId } | - | `src/api/customerService.js` | 61 |
| 363 | [ ] | POST | `/api/ai-suggestions/{id}/use` | 用户端 | path: id | - | `src/api/customerService.js` | 64 |
| 364 | [ ] | POST | `/api/customer-sessions/{sessionId}/tags` | 用户端 | path: sessionId / body: data | - | `src/api/customerService.js` | 68 |
| 365 | [ ] | GET | `/api/customer-sessions` | 用户端 | query: params | - | `src/api/customerSession.js` | 4 |
| 366 | [ ] | GET | `/api/customer-sessions/{id}/messages` | 用户端 | path: id / query: params | - | `src/api/customerSession.js` | 7 |
| 367 | [ ] | POST | `/api/customer-sessions/{data_sessionId}/messages` | 用户端 | path: data_sessionId / body: { content: data.content, request_id: data.requestId } | - | `src/api/customerSession.js` | 10 |
| 368 | [ ] | POST | `/api/customer-sessions` | 用户端 | body: data | - | `src/api/customerSession.js` | 16 |
| 369 | [ ] | POST | `/api/customer-sessions/{id}/close` | 用户端 | path: id | - | `src/api/customerSession.js` | 19 |
| 370 | [ ] | POST | `/api/customer-sessions/{id}/transfer` | 用户端 | path: id / body: data | - | `src/api/customerSession.js` | 22 |
| 371 | [ ] | POST | `/api/customer-sessions/{id}/takeover` | 用户端 | path: id / body: { reason } | - | `src/api/customerSession.js` | 26 |
| 372 | [ ] | POST | `/api/customer-sessions/{id}/release` | 用户端 | path: id | - | `src/api/customerSession.js` | 30 |
| 373 | [ ] | POST | `/api/customer-sessions/{id}/switch-handler` | 用户端 | path: id / body: { handler_type: handlerType, reason } | - | `src/api/customerSession.js` | 34 |
| 374 | [ ] | POST | `/api/customer-sessions/{id}/blacklist` | 用户端 | path: id / body: { reason, ttl_hours: ttlHours } | - | `src/api/customerSession.js` | 38 |
| 375 | [ ] | POST | `/api/customer-sessions/blacklist/remove` | 用户端 | body: { user_id: userId, platform } | - | `src/api/customerSession.js` | 42 |
| 376 | [ ] | GET | `/api/customer-sessions/blacklist/check` | 用户端 | query: user_id, platform | - | `src/api/customerSession.js` | 46 |
| 377 | [ ] | GET | `/api/customer-sessions/blacklist` | 用户端 | query: params | - | `src/api/customerSession.js` | 50 |
| 378 | [ ] | GET | `/api/customer-360?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 54 |
| 379 | [ ] | GET | `/api/customer-360/basic?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 57 |
| 380 | [ ] | GET | `/api/customer-360/stats?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 60 |
| 381 | [ ] | GET | `/api/customer-360/sessions?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 63 |
| 382 | [ ] | GET | `/api/customer-360/tags?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 66 |
| 383 | [ ] | GET | `/api/dashboards` | 用户端 | query: params | - | `src/api/dashboardScreen.js` | 4 |
| 384 | [ ] | GET | `/api/dashboards/{id}` | 用户端 | path: id | - | `src/api/dashboardScreen.js` | 7 |
| 385 | [ ] | POST | `/api/dashboards` | 用户端 | body: data | - | `src/api/dashboardScreen.js` | 10 |
| 386 | [ ] | PUT | `/api/dashboards/{id}` | 用户端 | path: id / body: data | - | `src/api/dashboardScreen.js` | 13 |
| 387 | [ ] | DELETE | `/api/dashboards/{id}` | 用户端 | path: id | - | `src/api/dashboardScreen.js` | 16 |
| 388 | [ ] | GET | `/api/dashboards/public/{code}` | 用户端 | path: code | - | `src/api/dashboardScreen.js` | 19 |
| 389 | [ ] | GET | `/api/dashboards/data` | 用户端 | - | - | `src/api/dashboardScreen.js` | 23 |
| 390 | [ ] | GET | `/api/dashboards/activities` | 用户端 | - | - | `src/api/dashboardScreen.js` | 26 |
| 391 | [ ] | GET | `/api/dashboards/data` | 用户端 | - | - | `src/api/dashboardScreen.js` | 29 |
| 392 | [ ] | GET | `/api/dashboards/data` | 用户端 | query: params | - | `src/api/dashboardScreen.js` | 32 |
| 393 | [ ] | GET | `/api/dashboards/data` | 用户端 | - | - | `src/api/dashboardScreen.js` | 35 |
| 394 | [ ] | GET | `/api/dashboards/data` | 用户端 | - | - | `src/api/dashboardScreen.js` | 38 |
| 395 | [ ] | POST | `/api/memory/messages` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 5 |
| 396 | [ ] | GET | `/api/memory/short` | 用户端 | query: params | - | `src/api/dialogueMemory.js` | 9 |
| 397 | [ ] | GET | `/api/memory/long` | 用户端 | query: params | - | `src/api/dialogueMemory.js` | 13 |
| 398 | [ ] | POST | `/api/memory/facts` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 17 |
| 399 | [ ] | POST | `/api/memory/objections` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 21 |
| 400 | [ ] | POST | `/api/memory/purchase-intent` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 25 |
| 401 | [ ] | POST | `/api/memory/intent-trail` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 29 |
| 402 | [ ] | POST | `/api/memory/sop-history` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 33 |
| 403 | [ ] | GET | `/api/memory/context` | 用户端 | query: params | - | `src/api/dialogueMemory.js` | 37 |
| 404 | [ ] | GET | `/api/memory/list` | 用户端 | query: params | - | `src/api/dialogueMemory.js` | 41 |
| 405 | [ ] | GET | `/api/domain-pool/health` | 用户端 | - | - | `src/api/domainPool.js` | 3 |
| 406 | [ ] | GET | `/api/domain-pool/{domain}/blacklist` | 用户端 | path: domain | - | `src/api/domainPool.js` | 4 |
| 407 | [ ] | POST | `/api/domain-pool/{id}/suspend` | 用户端 | path: id / body: {} | - | `src/api/domainPool.js` | 5 |
| 408 | [ ] | POST | `/api/domain-pool/{id}/rotate` | 用户端 | path: id / body: {} | - | `src/api/domainPool.js` | 6 |
| 409 | [ ] | GET | `/api/domain-pool/alerts` | 用户端 | query: params | - | `src/api/domainPool.js` | 7 |
| 410 | [ ] | POST | `/api/domain-pool/alerts/{id}/resolve` | 用户端 | path: id / body: {} | - | `src/api/domainPool.js` | 8 |
| 411 | [ ] | GET | `/api/domain-pool` | 用户端 | query: params | - | `src/api/domainPool.js` | 11 |
| 412 | [ ] | POST | `/api/domain-pool` | 用户端 | body: data | - | `src/api/domainPool.js` | 12 |
| 413 | [ ] | PUT | `/api/domain-pool/{data_id}` | 用户端 | path: data_id / body: data | - | `src/api/domainPool.js` | 13 |
| 414 | [ ] | DELETE | `/api/domain-pool/{id}` | 用户端 | path: id | - | `src/api/domainPool.js` | 14 |
| 415 | [ ] | POST | `/api/domain-pool/{id}/check` | 用户端 | path: id / body: {} | - | `src/api/domainPool.js` | 15 |
| 416 | [ ] | POST | `/api/domain-pool/check-all` | 用户端 | body: {} | - | `src/api/domainPool.js` | 16 |
| 417 | [ ] | GET | `/api/egolite/flows` | 用户端 | query: params | - | `src/api/egolite.js` | 12 |
| 418 | [ ] | GET | `/api/egolite/flows/{id}` | 用户端 | path: id | - | `src/api/egolite.js` | 14 |
| 419 | [ ] | POST | `/api/egolite/flows/{id}/rescan` | 用户端 | path: id | - | `src/api/egolite.js` | 20 |
| 420 | [ ] | POST | `/api/egolite/flows/{id}/publish` | 用户端 | path: id | - | `src/api/egolite.js` | 22 |
| 421 | [ ] | POST | `/api/egolite/flows/{id}/submit` | 用户端 | path: id | - | `src/api/egolite.js` | 24 |
| 422 | [ ] | POST | `/api/egolite/flows/{id}/dry-run` | 用户端 | path: id / body: data | - | `src/api/egolite.js` | 27 |
| 423 | [ ] | DELETE | `/api/egolite/flows/{id}` | 用户端 | path: id | - | `src/api/egolite.js` | 29 |
| 424 | [ ] | GET | `/api/egolite/flows/{id}/cron` | 用户端 | path: id | - | `src/api/egolite.js` | 32 |
| 425 | [ ] | POST | `/api/egolite/flows/{id}/cron` | 用户端 | path: id / body: data | - | `src/api/egolite.js` | 33 |
| 426 | [ ] | DELETE | `/api/egolite/flows/{id}/cron` | 用户端 | path: id | - | `src/api/egolite.js` | 34 |
| 427 | [ ] | GET | `/api/egolite/executions` | 用户端 | query: params | - | `src/api/egolite.js` | 38 |
| 428 | [ ] | GET | `/api/egolite/executions/{id}` | 用户端 | path: id | - | `src/api/egolite.js` | 40 |
| 429 | [ ] | GET | `/api/egolite/executions/{id}/events` | 用户端 | path: id / query: params | - | `src/api/egolite.js` | 43 |
| 430 | [ ] | POST | `/api/egolite/executions` | 用户端 | body: data | - | `src/api/egolite.js` | 112 |
| 431 | [ ] | POST | `/api/egolite/executions/{id}/abort` | 用户端 | path: id | - | `src/api/egolite.js` | 114 |
| 432 | [ ] | POST | `/api/egolite/executions/{id}/redispatch` | 用户端 | path: id / body: {} | - | `src/api/egolite.js` | 118 |
| 433 | [ ] | POST | `/api/egolite/executions/{id}/confirm` | 用户端 | path: id / body: { allow } | - | `src/api/egolite.js` | 121 |
| 434 | [ ] | GET | `/api/egolite/runner/status` | 用户端 | - | - | `src/api/egolite.js` | 125 |
| 435 | [ ] | GET | `/api/egolite/runner/tokens` | 用户端 | - | - | `src/api/egolite.js` | 128 |
| 436 | [ ] | POST | `/api/egolite/runner/tokens` | 用户端 | body: { label } | - | `src/api/egolite.js` | 131 |
| 437 | [ ] | POST | `/api/egolite/runner/tokens/{id}/revoke` | 用户端 | path: id | - | `src/api/egolite.js` | 134 |
| 438 | [ ] | GET | `/api/egolite/assets` | 用户端 | - | - | `src/api/egolite.js` | 139 |
| 439 | [ ] | GET | `/api/egolite/admin/assets` | 用户端 | query: params | - | `src/api/egolite.js` | 142 |
| 440 | [ ] | GET | `/api/egolite/admin/flows` | 用户端 | query: params | - | `src/api/egolite.js` | 144 |
| 441 | [ ] | POST | `/api/egolite/admin/assets/publish` | 用户端 | body: { flow_id: flowId } | - | `src/api/egolite.js` | 147 |
| 442 | [ ] | POST | `/api/egolite/admin/assets/pack` | 用户端 | body: data | - | `src/api/egolite.js` | 149 |
| 443 | [ ] | POST | `/api/egolite/admin/assets/{id}/offline` | 用户端 | path: id | - | `src/api/egolite.js` | 151 |
| 444 | [ ] | GET | `/api/egolite/sessions` | 用户端 | query: params | - | `src/api/egolite.js` | 155 |
| 445 | [ ] | GET | `/api/egolite/sessions/{id}` | 用户端 | path: id | - | `src/api/egolite.js` | 157 |
| 446 | [ ] | POST | `/api/egolite/sessions` | 用户端 | body: data | - | `src/api/egolite.js` | 159 |
| 447 | [ ] | POST | `/api/egolite/sessions/{id}/round` | 用户端 | path: id / body: data | - | `src/api/egolite.js` | 162 |
| 448 | [ ] | POST | `/api/egolite/sessions/{id}/observe` | 用户端 | path: id / body: { round } | - | `src/api/egolite.js` | 165 |
| 449 | [ ] | GET | `/api/egolite/sessions/{id}/rounds` | 用户端 | path: id / query: params | - | `src/api/egolite.js` | 168 |
| 450 | [ ] | POST | `/api/egolite/sessions/{id}/confirm` | 用户端 | path: id / body: { allow } | - | `src/api/egolite.js` | 171 |
| 451 | [ ] | POST | `/api/egolite/sessions/{id}/abort` | 用户端 | path: id / body: { reason } | - | `src/api/egolite.js` | 174 |
| 452 | [ ] | POST | `/api/egolite/sessions/{id}/finish` | 用户端 | path: id / body: { keep } | - | `src/api/egolite.js` | 177 |
| 453 | [ ] | GET | `/api/egolite/admin/telemetry/summary` | 用户端 | body: { hours } | - | `src/api/egolite.js` | 183 |
| 454 | [ ] | GET | `/api/egolite/sessions/{id}/export` | 用户端 | path: id / body: { format } | - | `src/api/egolite.js` | 187 |
| 455 | [ ] | POST | `/api/egolite/sessions/{id}/save-as-flow` | 用户端 | path: id / body: { name } | - | `src/api/egolite.js` | 191 |
| 456 | [ ] | GET | `/api/email/smtp` | 用户端 | - | - | `src/api/email.js` | 5 |
| 457 | [ ] | POST | `/api/email/smtp` | 用户端 | body: data | - | `src/api/email.js` | 9 |
| 458 | [ ] | PUT | `/api/email/smtp/{id}` | 用户端 | path: id / body: data | - | `src/api/email.js` | 13 |
| 459 | [ ] | DELETE | `/api/email/smtp/{id}` | 用户端 | path: id | - | `src/api/email.js` | 17 |
| 460 | [ ] | GET | `/api/email/drafts` | 用户端 | - | - | `src/api/email.js` | 21 |
| 461 | [ ] | GET | `/api/email/drafts/{id}` | 用户端 | path: id | - | `src/api/email.js` | 25 |
| 462 | [ ] | POST | `/api/email/drafts` | 用户端 | body: data | - | `src/api/email.js` | 29 |
| 463 | [ ] | PUT | `/api/email/drafts/{id}` | 用户端 | path: id / body: data | - | `src/api/email.js` | 33 |
| 464 | [ ] | DELETE | `/api/email/drafts/{id}` | 用户端 | path: id | - | `src/api/email.js` | 37 |
| 465 | [ ] | POST | `/api/upload` | 用户端 | body: formData | - | `src/api/email.js` | 41 |
| 466 | [ ] | POST | `/api/email/send` | 用户端 | body: data | - | `src/api/email.js` | 49 |
| 467 | [ ] | GET | `/api/email/list?page={page}&limit={limit}` | 用户端 | path: page, limit | - | `src/api/email.js` | 52 |
| 468 | [ ] | GET | `/api/email/jobs?page={page}&limit={limit}` | 用户端 | path: page, limit | - | `src/api/email.js` | 56 |
| 469 | [ ] | DELETE | `/api/email/jobs/{id}` | 用户端 | path: id | - | `src/api/email.js` | 59 |
| 470 | [ ] | GET | `/api/email/jobs/{id}` | 用户端 | path: id | - | `src/api/email.js` | 62 |
| 471 | [ ] | GET | `/api/email/lists/{id}/tracking` | 用户端 | path: id | - | `src/api/email.js` | 66 |
| 472 | [ ] | DELETE | `/api/email/list/{id}` | 用户端 | path: id | - | `src/api/email.js` | 70 |
| 473 | [ ] | POST | `/api/email/test-send` | 用户端 | body: message | - | `src/api/emailEditor.js` | 3 |
| 474 | [ ] | GET | `/api/faqs` | 用户端 | query: params | - | `src/api/faq.js` | 5 |
| 475 | [ ] | GET | `/api/faqs/{id}` | 用户端 | path: id | - | `src/api/faq.js` | 9 |
| 476 | [ ] | POST | `/api/faqs` | 用户端 | body: data | - | `src/api/faq.js` | 13 |
| 477 | [ ] | PUT | `/api/faqs/{id}` | 用户端 | path: id / body: data | - | `src/api/faq.js` | 17 |
| 478 | [ ] | PATCH | `/api/faqs/{id}/toggle` | 用户端 | path: id / body: { enabled } | - | `src/api/faq.js` | 21 |
| 479 | [ ] | DELETE | `/api/faqs/{id}` | 用户端 | path: id | - | `src/api/faq.js` | 25 |
| 480 | [ ] | POST | `/api/faqs/match` | 用户端 | body: data | - | `src/api/faq.js` | 29 |
| 481 | [ ] | GET | `/api/faqs/stats` | 用户端 | - | - | `src/api/faq.js` | 33 |
| 482 | [ ] | GET | `/api/feature-flags` | 用户端 | query: params | - | `src/api/featureFlags.js` | 15 |
| 483 | [ ] | GET | `/api/feature-flags/stale` | 用户端 | - | - | `src/api/featureFlags.js` | 21 |
| 484 | [ ] | GET | `/api/feature-flags/{id}` | 用户端 | path: id | - | `src/api/featureFlags.js` | 25 |
| 485 | [ ] | POST | `/api/feature-flags` | 用户端 | body: data | - | `src/api/featureFlags.js` | 29 |
| 486 | [ ] | PUT | `/api/feature-flags/{id}` | 用户端 | path: id / body: data | - | `src/api/featureFlags.js` | 33 |
| 487 | [ ] | DELETE | `/api/feature-flags/{id}` | 用户端 | path: id | - | `src/api/featureFlags.js` | 37 |
| 488 | [ ] | POST | `/api/feature-flags/{id}/enable` | 用户端 | path: id | - | `src/api/featureFlags.js` | 44 |
| 489 | [ ] | POST | `/api/feature-flags/{id}/disable` | 用户端 | path: id | - | `src/api/featureFlags.js` | 48 |
| 490 | [ ] | POST | `/api/feature-flags/{id}/rollout` | 用户端 | path: id / body: { percentage } | - | `src/api/featureFlags.js` | 54 |
| 491 | [ ] | GET | `/api/feature-flags/{id}/audit` | 用户端 | path: id | - | `src/api/featureFlags.js` | 58 |
| 492 | [ ] | GET | `/api/feature-flags/{id}/eval-log` | 用户端 | path: id | - | `src/api/featureFlags.js` | 62 |
| 493 | [ ] | POST | `/api/followups` | 用户端 | body: plan | - | `src/api/followup.js` | 10 |
| 494 | [ ] | PUT | `/api/followups/{id}/due` | 用户端 | path: id / body: { due_at: dueAt } | - | `src/api/followup.js` | 14 |
| 495 | [ ] | GET | `/api/followups/today` | 用户端 | query: params / body: SILENT | - | `src/api/followup.js` | 20 |
| 496 | [ ] | GET | `/api/followups/pending` | 用户端 | query: params / body: SILENT | - | `src/api/followup.js` | 26 |
| 497 | [ ] | GET | `/api/followups/overdue` | 用户端 | body: { owner_id: ownerId }; SILENT | - | `src/api/followup.js` | 30 |
| 498 | [ ] | POST | `/api/followups/{id}/complete` | 用户端 | path: id / body: { result: result \|\| '', note: note \|\| '' } | - | `src/api/followup.js` | 34 |
| 499 | [ ] | POST | `/api/followups/{id}/cancel` | 用户端 | path: id | - | `src/api/followup.js` | 38 |
| 500 | [ ] | GET | `/api/followup-records` | 用户端 | query: params | - | `src/api/followupRecord.js` | 8 |
| 501 | [ ] | GET | `/api/followup-records/options` | 用户端 | query: params | - | `src/api/followupRecord.js` | 11 |
| 502 | [ ] | GET | `/api/followup-records/{id}` | 用户端 | path: id | - | `src/api/followupRecord.js` | 14 |
| 503 | [ ] | POST | `/api/followup-records` | 用户端 | body: data | - | `src/api/followupRecord.js` | 17 |
| 504 | [ ] | PUT | `/api/followup-records/{id}` | 用户端 | path: id / body: data | - | `src/api/followupRecord.js` | 20 |
| 505 | [ ] | POST | `/api/geo/keywords/mine` | 用户端 | body: data | - | `src/api/geo.js` | 5 |
| 506 | [ ] | POST | `/api/geo/keywords/expand` | 用户端 | body: data | - | `src/api/geo.js` | 9 |
| 507 | [ ] | POST | `/api/geo/keywords/cluster` | 用户端 | body: data | - | `src/api/geo.js` | 13 |
| 508 | [ ] | GET | `/api/geo/keywords/list` | 用户端 | query: params | - | `src/api/geo.js` | 17 |
| 509 | [ ] | POST | `/api/geo/keyword-mining/crawl-suggest` | 用户端 | body: data | - | `src/api/geo.js` | 22 |
| 510 | [ ] | POST | `/api/geo/keyword-mining/longtail` | 用户端 | body: data | - | `src/api/geo.js` | 26 |
| 511 | [ ] | GET | `/api/geo/keyword-mining/funnel` | 用户端 | - | - | `src/api/geo.js` | 30 |
| 512 | [ ] | POST | `/api/geo/push/urls` | 用户端 | body: data | - | `src/api/geo.js` | 35 |
| 513 | [ ] | GET | `/api/geo/push/quota` | 用户端 | - | - | `src/api/geo.js` | 39 |
| 514 | [ ] | GET | `/api/geo/push/sitemap` | 用户端 | - | - | `src/api/geo.js` | 43 |
| 515 | [ ] | POST | `/api/geo/index-tracking/verify/{articleId}` | 用户端 | path: articleId | - | `src/api/geo.js` | 48 |
| 516 | [ ] | GET | `/api/geo/index-tracking/funnel` | 用户端 | - | - | `src/api/geo.js` | 52 |
| 517 | [ ] | POST | `/api/geo/index-tracking/verify-all` | 用户端 | - | - | `src/api/geo.js` | 56 |
| 518 | [ ] | GET | `/api/geo/citations/drift` | 用户端 | query: params | - | `src/api/geo.js` | 61 |
| 519 | [ ] | GET | `/api/geo/citations/domains` | 用户端 | body: { days } | - | `src/api/geo.js` | 65 |
| 520 | [ ] | GET | `/api/geo/citations/matrix` | 用户端 | body: { days, top_queries: topQueries, top_domains: topDomains } | - | `src/api/geo.js` | 69 |
| 521 | [ ] | POST | `/api/geo/site/export` | 用户端 | - | - | `src/api/geo.js` | 79 |
| 522 | [ ] | POST | `/api/geo/site/deploy` | 用户端 | body: undefined | - | `src/api/geo.js` | 83 |
| 523 | [ ] | POST | `/api/geo/site/full-pipeline` | 用户端 | body: undefined | - | `src/api/geo.js` | 87 |
| 524 | [ ] | GET | `/api/geo/site/llms-txt-preview` | 用户端 | body: domain ? { domain } : {} | - | `src/api/geo.js` | 91 |
| 525 | [ ] | GET | `/api/geo/site/robots-preview` | 用户端 | - | - | `src/api/geo.js` | 95 |
| 526 | [ ] | GET | `/api/geo/sites` | 用户端 | query: params | - | `src/api/geo.js` | 100 |
| 527 | [ ] | POST | `/api/geo/sites` | 用户端 | body: data | - | `src/api/geo.js` | 104 |
| 528 | [ ] | PUT | `/api/geo/sites/{id}` | 用户端 | path: id / body: data | - | `src/api/geo.js` | 108 |
| 529 | [ ] | DELETE | `/api/geo/sites/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 112 |
| 530 | [ ] | GET | `/api/geo/pushers` | 用户端 | query: params | - | `src/api/geo.js` | 117 |
| 531 | [ ] | POST | `/api/geo/pushers` | 用户端 | body: data | - | `src/api/geo.js` | 121 |
| 532 | [ ] | PUT | `/api/geo/pushers/{id}` | 用户端 | path: id / body: data | - | `src/api/geo.js` | 125 |
| 533 | [ ] | DELETE | `/api/geo/pushers/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 129 |
| 534 | [ ] | GET | `/api/geo/schema-templates` | 用户端 | query: params | - | `src/api/geo.js` | 134 |
| 535 | [ ] | POST | `/api/geo/schema-templates` | 用户端 | body: data | - | `src/api/geo.js` | 138 |
| 536 | [ ] | PUT | `/api/geo/schema-templates/{id}` | 用户端 | path: id / body: data | - | `src/api/geo.js` | 142 |
| 537 | [ ] | DELETE | `/api/geo/schema-templates/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 146 |
| 538 | [ ] | DELETE | `/api/geo/keywords/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 150 |
| 539 | [ ] | POST | `/api/geo/content/generate` | 用户端 | body: data | - | `src/api/geo.js` | 154 |
| 540 | [ ] | POST | `/api/geo/content/batch-generate` | 用户端 | body: data | - | `src/api/geo.js` | 159 |
| 541 | [ ] | POST | `/api/geo/content/score` | 用户端 | body: data | - | `src/api/geo.js` | 163 |
| 542 | [ ] | POST | `/api/geo/content/optimize` | 用户端 | body: data | - | `src/api/geo.js` | 167 |
| 543 | [ ] | POST | `/api/geo/content/eeat` | 用户端 | body: data | - | `src/api/geo.js` | 171 |
| 544 | [ ] | POST | `/api/geo/content/schema` | 用户端 | body: data; config | - | `src/api/geo.js` | 175 |
| 545 | [ ] | POST | `/api/geo/content/uniqueness` | 用户端 | body: data | - | `src/api/geo.js` | 179 |
| 546 | [ ] | GET | `/api/geo/content/list` | 用户端 | query: params | - | `src/api/geo.js` | 183 |
| 547 | [ ] | GET | `/api/geo/content/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 187 |
| 548 | [ ] | POST | `/api/geo/verification/verify` | 用户端 | body: data | - | `src/api/geo.js` | 191 |
| 549 | [ ] | POST | `/api/geo/verification/negative` | 用户端 | body: data | - | `src/api/geo.js` | 195 |
| 550 | [ ] | GET | `/api/geo/verification/results/{articleId}` | 用户端 | path: articleId | - | `src/api/geo.js` | 199 |
| 551 | [ ] | GET | `/api/geo/reports/summary` | 用户端 | query: params | - | `src/api/geo.js` | 203 |
| 552 | [ ] | GET | `/api/geo/reports/roi` | 用户端 | query: params | - | `src/api/geo.js` | 207 |
| 553 | [ ] | GET | `/api/geo/reports/api-costs` | 用户端 | query: params | - | `src/api/geo.js` | 211 |
| 554 | [ ] | GET | `/api/geo/reports/content-format` | 用户端 | query: params | - | `src/api/geo.js` | 216 |
| 555 | [ ] | GET | `/api/geo/reports/content-format` | 用户端 | query: params | - | `src/api/geo.js` | 218 |
| 556 | [ ] | GET | `/api/geo/config` | 用户端 | - | - | `src/api/geo.js` | 222 |
| 557 | [ ] | PUT | `/api/geo/config` | 用户端 | body: data | - | `src/api/geo.js` | 226 |
| 558 | [ ] | POST | `/api/geo/config/optimize` | 用户端 | body: data | - | `src/api/geo.js` | 230 |
| 559 | [ ] | GET | `/api/geo/alerts` | 用户端 | query: params | - | `src/api/geoAlert.js` | 4 |
| 560 | [ ] | GET | `/api/geo/alerts/unread-count` | 用户端 | body: undefined | - | `src/api/geoAlert.js` | 10 |
| 561 | [ ] | POST | `/api/geo/alerts/{id}/ack` | 用户端 | path: id / body: {} | - | `src/api/geoAlert.js` | 13 |
| 562 | [ ] | DELETE | `/api/geo/alerts/{id}` | 用户端 | path: id | - | `src/api/geoAlert.js` | 16 |
| 563 | [ ] | POST | `/api/geo/audit/site` | 用户端 | body: data | - | `src/api/geoAudit.js` | 4 |
| 564 | [ ] | POST | `/api/geo/audit/content` | 用户端 | body: data | - | `src/api/geoAudit.js` | 6 |
| 565 | [ ] | GET | `/api/geo/audit/runs` | 用户端 | query: params | - | `src/api/geoAudit.js` | 8 |
| 566 | [ ] | GET | `/api/geo/audit/runs/{id}` | 用户端 | path: id | - | `src/api/geoAudit.js` | 10 |
| 567 | [ ] | GET | `/api/geo/audit/compare` | 用户端 | body: { from, to } | - | `src/api/geoAudit.js` | 13 |
| 568 | [ ] | GET | `/api/geo/audit/runs/{id}/report` | 用户端 | path: id / body: { format } | - | `src/api/geoAudit.js` | 17 |
| 569 | [ ] | POST | `/api/geo/autopilot/runs` | 用户端 | body: data | - | `src/api/geoAutopilot.js` | 6 |
| 570 | [ ] | GET | `/api/geo/autopilot/runs/{id}` | 用户端 | path: id | - | `src/api/geoAutopilot.js` | 10 |
| 571 | [ ] | GET | `/api/geo/autopilot/runs` | 用户端 | query: params | - | `src/api/geoAutopilot.js` | 14 |
| 572 | [ ] | POST | `/api/geo/capture/links` | 用户端 | body: data | - | `src/api/geoCapture.js` | 3 |
| 573 | [ ] | GET | `/api/geo/capture/links` | 用户端 | query: params | - | `src/api/geoCapture.js` | 5 |
| 574 | [ ] | GET | `/api/geo/capture/links/{id}` | 用户端 | path: id | - | `src/api/geoCapture.js` | 7 |
| 575 | [ ] | DELETE | `/api/geo/capture/links/{id}` | 用户端 | path: id | - | `src/api/geoCapture.js` | 9 |
| 576 | [ ] | GET | `/api/geo/decision/report` | 用户端 | - | - | `src/api/geoDecision.js` | 3 |
| 577 | [ ] | GET | `/api/geo/decision/tasks` | 用户端 | body: { limit } | - | `src/api/geoDecision.js` | 6 |
| 578 | [ ] | POST | `/api/geo/decision/tasks/{id}/done` | 用户端 | path: id | - | `src/api/geoDecision.js` | 8 |
| 579 | [ ] | GET | `/api/geo/entity/list` | 用户端 | body: { type: type \|\| '', search: keyword \|\| '', page: page \|\| 1, limit: limit \|\| 20 } | - | `src/api/geoEntity.js` | 5 |
| 580 | [ ] | GET | `/api/geo/entity/{entityId}/graph` | 用户端 | path: entityId | - | `src/api/geoEntity.js` | 13 |
| 581 | [ ] | POST | `/api/geo/entities/extract` | 用户端 | body: { doc_id: docId } | - | `src/api/geoEntity.js` | 16 |
| 582 | [ ] | GET | `/api/geo/kb/documents` | 用户端 | body: { keyword: keyword \|\| '', source_level: sourceLevel \|\| '' } | - | `src/api/geoEntity.js` | 19 |
| 583 | [ ] | POST | `/api/geo/kb/documents` | 用户端 | body: data | - | `src/api/geoEntity.js` | 22 |
| 584 | [ ] | DELETE | `/api/geo/kb/documents/{id}` | 用户端 | path: id | - | `src/api/geoEntity.js` | 25 |
| 585 | [ ] | GET | `/api/geo/kb/documents/{id}` | 用户端 | path: id | - | `src/api/geoEntity.js` | 28 |
| 586 | [ ] | GET | `/api/geo/kb/search` | 用户端 | body: { q, limit } | - | `src/api/geoEntity.js` | 31 |
| 587 | [ ] | POST | `/api/geo/kb/ask` | 用户端 | body: { question } | - | `src/api/geoEntity.js` | 34 |
| 588 | [ ] | GET | `/api/geo/workflow/workflows` | 用户端 | - | - | `src/api/geoEntity.js` | 37 |
| 589 | [ ] | GET | `/api/geo/workflow/workflows/{id}` | 用户端 | path: id | - | `src/api/geoEntity.js` | 40 |
| 590 | [ ] | POST | `/api/geo/workflow/workflows` | 用户端 | body: data | - | `src/api/geoEntity.js` | 43 |
| 591 | [ ] | PUT | `/api/geo/workflow/workflows/{id}` | 用户端 | path: id / body: data | - | `src/api/geoEntity.js` | 46 |
| 592 | [ ] | DELETE | `/api/geo/workflow/workflows/{id}` | 用户端 | path: id | - | `src/api/geoEntity.js` | 49 |
| 593 | [ ] | POST | `/api/geo/workflow/workflows/{id}/run` | 用户端 | path: id / body: params \|\| {} | - | `src/api/geoEntity.js` | 52 |
| 594 | [ ] | GET | `/api/geo/workflow/workflows/{workflowId}/executions` | 用户端 | path: workflowId | - | `src/api/geoEntity.js` | 55 |
| 595 | [ ] | GET | `/api/geo/workflow/templates` | 用户端 | - | - | `src/api/geoEntity.js` | 58 |
| 596 | [ ] | POST | `/api/geo/workflow/templates` | 用户端 | body: data | - | `src/api/geoEntity.js` | 61 |
| 597 | [ ] | GET | `/api/geo/platform/platforms` | 用户端 | - | - | `src/api/geoPlatform.js` | 4 |
| 598 | [ ] | GET | `/api/geo/platform/accounts` | 用户端 | - | - | `src/api/geoPlatform.js` | 7 |
| 599 | [ ] | POST | `/api/geo/platform/accounts` | 用户端 | body: data | - | `src/api/geoPlatform.js` | 10 |
| 600 | [ ] | DELETE | `/api/geo/platform/accounts/{id}` | 用户端 | path: id | - | `src/api/geoPlatform.js` | 13 |
| 601 | [ ] | POST | `/api/geo/platform/publish` | 用户端 | body: { article_id: articleId, platform, ...opts } | - | `src/api/geoPlatform.js` | 16 |
| 602 | [ ] | GET | `/api/geo/platform/records` | 用户端 | body: { article_id: articleId \|\| '' } | - | `src/api/geoPlatform.js` | 19 |
| 603 | [ ] | GET | `/api/geo/probe/engines` | 用户端 | - | - | `src/api/geoProbe.js` | 4 |
| 604 | [ ] | GET | `/api/geo/probe/engines/meta` | 用户端 | - | - | `src/api/geoProbe.js` | 8 |
| 605 | [ ] | POST | `/api/geo/probe/import` | 用户端 | body: { rows } | - | `src/api/geoProbe.js` | 11 |
| 606 | [ ] | POST | `/api/geo/probe/test` | 用户端 | body: { engine, query } | - | `src/api/geoProbe.js` | 14 |
| 607 | [ ] | GET | `/api/geo/probe/runs` | 用户端 | body: { engine, limit } | - | `src/api/geoProbe.js` | 17 |
| 608 | [ ] | POST | `/api/geo/probe/run-negative` | 用户端 | - | - | `src/api/geoProbe.js` | 20 |
| 609 | [ ] | POST | `/api/geo/probe/run-source-sync` | 用户端 | - | - | `src/api/geoProbe.js` | 23 |
| 610 | [ ] | POST | `/api/geo/probe/all` | 用户端 | body: { engines, query } | - | `src/api/geoProbe.js` | 26 |
| 611 | [ ] | GET | `/api/geo/sov` | 用户端 | - | - | `src/api/geoProbe.js` | 29 |
| 612 | [ ] | GET | `/api/geo/crawler-stats` | 用户端 | - | - | `src/api/geoProbe.js` | 32 |
| 613 | [ ] | POST | `/api/geo/crawler/run` | 用户端 | - | - | `src/api/geoProbe.js` | 35 |
| 614 | [ ] | POST | `/api/geo/inaccurate-claims` | 用户端 | body: { brand_name: brandName } | - | `src/api/geoProbe.js` | 38 |
| 615 | [ ] | GET | `/api/geo/source-catalog/levels` | 用户端 | body: { url } | - | `src/api/geoProbe.js` | 41 |
| 616 | [ ] | GET | `/api/geo/competitors` | 用户端 | - | - | `src/api/geoProbe.js` | 44 |
| 617 | [ ] | GET | `/api/geo/competitors/{id}` | 用户端 | path: id | - | `src/api/geoProbe.js` | 47 |
| 618 | [ ] | POST | `/api/geo/competitors` | 用户端 | body: data | - | `src/api/geoProbe.js` | 50 |
| 619 | [ ] | PUT | `/api/geo/competitors/{id}` | 用户端 | path: id / body: data | - | `src/api/geoProbe.js` | 53 |
| 620 | [ ] | DELETE | `/api/geo/competitors/{id}` | 用户端 | path: id | - | `src/api/geoProbe.js` | 56 |
| 621 | [ ] | GET | `/api/geo/visibility/engine-compare` | 用户端 | body: { days, intent: intent \|\| '' } | - | `src/api/geoProbe.js` | 59 |
| 622 | [ ] | GET | `/api/geo/sov/trend` | 用户端 | body: { days, intent: intent \|\| '' } | - | `src/api/geoProbe.js` | 62 |
| 623 | [ ] | POST | `/api/geo/search-console/import` | 用户端 | body: payload | - | `src/api/geoSearchConsole.js` | 4 |
| 624 | [ ] | GET | `/api/geo/reports/dual-engine` | 用户端 | body: { days } | - | `src/api/geoSearchConsole.js` | 7 |
| 625 | [ ] | POST | `/api/glossaries` | 用户端 | body: data | - | `src/api/glossary.js` | 4 |
| 626 | [ ] | GET | `/api/glossaries` | 用户端 | query: params | - | `src/api/glossary.js` | 8 |
| 627 | [ ] | GET | `/api/glossaries/{termId}` | 用户端 | path: termId | - | `src/api/glossary.js` | 12 |
| 628 | [ ] | PUT | `/api/glossaries/{termId}` | 用户端 | path: termId / body: data | - | `src/api/glossary.js` | 16 |
| 629 | [ ] | DELETE | `/api/glossaries/{termId}` | 用户端 | path: termId | - | `src/api/glossary.js` | 20 |
| 630 | [ ] | POST | `/api/glossaries/validate` | 用户端 | body: data | - | `src/api/glossary.js` | 24 |
| 631 | [ ] | GET | `/api/human-tasks` | 用户端 | query: params | - | `src/api/humanTask.js` | 43 |
| 632 | [ ] | GET | `/api/human-tasks/counts` | 用户端 | body: undefined | - | `src/api/humanTask.js` | 49 |
| 633 | [ ] | GET | `/api/human-tasks/{id}` | 用户端 | path: id | - | `src/api/humanTask.js` | 53 |
| 634 | [ ] | POST | `/api/human-tasks/{id}/claim` | 用户端 | path: id | - | `src/api/humanTask.js` | 58 |
| 635 | [ ] | POST | `/api/human-tasks/{id}/release` | 用户端 | path: id | - | `src/api/humanTask.js` | 63 |
| 636 | [ ] | POST | `/api/human-tasks/{id}/complete` | 用户端 | path: id | - | `src/api/humanTask.js` | 68 |
| 637 | [ ] | POST | `/api/human-tasks/{id}/cancel` | 用户端 | path: id / body: { reason } | - | `src/api/humanTask.js` | 73 |
| 638 | [ ] | GET | `/api/i18n/stats` | 用户端 | - | - | `src/api/i18nStats.js` | 4 |
| 639 | [ ] | GET | `/api/i18n/stats/lang-dist` | 用户端 | query: days | - | `src/api/i18nStats.js` | 8 |
| 640 | [ ] | GET | `/api/i18n/stats/cache` | 用户端 | query: days | - | `src/api/i18nStats.js` | 12 |
| 641 | [ ] | GET | `/api/i18n/stats/glossary` | 用户端 | - | - | `src/api/i18nStats.js` | 16 |
| 642 | [ ] | GET | `/api/i18n/stats/quality` | 用户端 | query: days | - | `src/api/i18nStats.js` | 20 |
| 643 | [ ] | GET | `/api/i18n/stats/latency` | 用户端 | query: days | - | `src/api/i18nStats.js` | 24 |
| 644 | [ ] | GET | `/api/inbox/conversations` | 用户端 | query: params | - | `src/api/inbox.js` | 7 |
| 645 | [ ] | GET | `/api/inbox/conversations/{id}` | 用户端 | path: id | - | `src/api/inbox.js` | 12 |
| 646 | [ ] | GET | `/api/inbox/conversations/{id}/messages` | 用户端 | path: id / query: params | - | `src/api/inbox.js` | 17 |
| 647 | [ ] | GET | `/api/inbox/group-thread` | 用户端 | query: params | - | `src/api/inbox.js` | 22 |
| 648 | [ ] | POST | `/api/inbox/conversation-summary` | 用户端 | body: { conversation_id: conversationId, language } | - | `src/api/inbox.js` | 26 |
| 649 | [ ] | POST | `/api/inbox/conversations/{id}/read` | 用户端 | path: id | - | `src/api/inbox.js` | 34 |
| 650 | [ ] | POST | `/api/inbox/conversations/{id}/pin` | 用户端 | path: id / body: { pinned } | - | `src/api/inbox.js` | 39 |
| 651 | [ ] | POST | `/api/inbox/conversations/{id}/star` | 用户端 | path: id / body: { starred } | - | `src/api/inbox.js` | 43 |
| 652 | [ ] | POST | `/api/inbox/conversations/{id}/mute` | 用户端 | path: id / body: { muted } | - | `src/api/inbox.js` | 47 |
| 653 | [ ] | POST | `/api/inbox/conversations/{id}/tags` | 用户端 | path: id / body: { tag } | - | `src/api/inbox.js` | 52 |
| 654 | [ ] | DELETE | `/api/inbox/conversations/{id}/tags/{tag}` | 用户端 | path: id, tag | - | `src/api/inbox.js` | 56 |
| 655 | [ ] | DELETE | `/api/inbox/conversations/{id}/messages/{mid}?source={source}` | 用户端 | path: id, mid, source | - | `src/api/inbox.js` | 61 |
| 656 | [ ] | POST | `/api/inbox/assign` | 用户端 | body: data | - | `src/api/inbox.js` | 66 |
| 657 | [ ] | POST | `/api/inbox/assign/auto` | 用户端 | body: data | - | `src/api/inbox.js` | 71 |
| 658 | [ ] | GET | `/api/inbox/assignments` | 用户端 | query: params | - | `src/api/inbox.js` | 76 |
| 659 | [ ] | GET | `/api/inbox/stats` | 用户端 | - | - | `src/api/inbox.js` | 81 |
| 660 | [ ] | POST | `/api/inbox/reconcile?mode={mode}` | 用户端 | path: mode | - | `src/api/inbox.js` | 86 |
| 661 | [ ] | GET | `/api/inbox/staff/{staff}/load` | 用户端 | path: staff | - | `src/api/inbox.js` | 91 |
| 662 | [ ] | GET | `/api/inbox/agents` | 用户端 | - | - | `src/api/inbox.js` | 96 |
| 663 | [ ] | GET | `/api/integrations` | 用户端 | query: params | - | `src/api/integration.js` | 4 |
| 664 | [ ] | GET | `/api/integrations/{id}` | 用户端 | path: id | - | `src/api/integration.js` | 7 |
| 665 | [ ] | POST | `/api/integrations` | 用户端 | body: data | - | `src/api/integration.js` | 10 |
| 666 | [ ] | PUT | `/api/integrations/{id}` | 用户端 | path: id / body: data | - | `src/api/integration.js` | 13 |
| 667 | [ ] | DELETE | `/api/integrations/{id}` | 用户端 | path: id | - | `src/api/integration.js` | 16 |
| 668 | [ ] | POST | `/api/integrations/{id}/sync-customers` | 用户端 | path: id | - | `src/api/integration.js` | 19 |
| 669 | [ ] | POST | `/api/integrations/{id}/sync-products` | 用户端 | path: id | - | `src/api/integration.js` | 22 |
| 670 | [ ] | GET | `/api/integration/sync-logs` | 用户端 | query: params | - | `src/api/integration.js` | 25 |
| 671 | [ ] | GET | `/api/integration/external-customers` | 用户端 | - | - | `src/api/integration.js` | 28 |
| 672 | [ ] | GET | `/api/integration/external-orders` | 用户端 | - | - | `src/api/integration.js` | 31 |
| 673 | [ ] | GET | `/api/integration/external-orders-by-customer` | 用户端 | body: { customer_id: customerId, page, page_size: pageSize } | - | `src/api/integration.js` | 34 |
| 674 | [ ] | GET | `/api/integration/external-products` | 用户端 | - | - | `src/api/integration.js` | 37 |
| 675 | [ ] | POST | `/api/integrations/{id}/test` | 用户端 | path: id | - | `src/api/integration.js` | 56 |
| 676 | [ ] | POST | `/api/intent/recognize` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 5 |
| 677 | [ ] | POST | `/api/intent/recognize/batch` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 9 |
| 678 | [ ] | GET | `/api/intent/stats` | 用户端 | query: params | - | `src/api/intentRecognition.js` | 13 |
| 679 | [ ] | GET | `/api/intent/recent` | 用户端 | query: params | - | `src/api/intentRecognition.js` | 17 |
| 680 | [ ] | GET | `/api/intent/dict` | 用户端 | - | - | `src/api/intentRecognition.js` | 21 |
| 681 | [ ] | POST | `/api/intent/recognize/fine` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 25 |
| 682 | [ ] | GET | `/api/intent/logs` | 用户端 | query: params | - | `src/api/intentRecognition.js` | 29 |
| 683 | [ ] | GET | `/api/intent/stats/fine` | 用户端 | query: params | - | `src/api/intentRecognition.js` | 33 |
| 684 | [ ] | GET | `/api/intent/config` | 用户端 | - | - | `src/api/intentRecognition.js` | 37 |
| 685 | [ ] | PUT | `/api/intent/config` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 41 |
| 686 | [ ] | GET | `/api/intent-records/keywords-override` | 用户端 | - | - | `src/api/intentRecognition.js` | 45 |
| 687 | [ ] | PUT | `/api/intent-records/keywords-override` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 49 |
| 688 | [ ] | POST | `/api/intent/feedback/correct` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 54 |
| 689 | [ ] | GET | `/api/intent/feedback/override` | 用户端 | - | - | `src/api/intentRecognition.js` | 58 |
| 690 | [ ] | GET | `/api/intent/tool-chains` | 用户端 | query: params | - | `src/api/intentToolChain.js` | 6 |
| 691 | [ ] | POST | `/api/intent/tool-chains` | 用户端 | body: data | - | `src/api/intentToolChain.js` | 10 |
| 692 | [ ] | PUT | `/api/intent/tool-chains/{id}` | 用户端 | path: id / body: data | - | `src/api/intentToolChain.js` | 14 |
| 693 | [ ] | DELETE | `/api/intent/tool-chains/{id}` | 用户端 | path: id | - | `src/api/intentToolChain.js` | 18 |
| 694 | [ ] | GET | `/api/intent/tool-chains/vocab` | 用户端 | - | - | `src/api/intentToolChain.js` | 23 |
| 695 | [ ] | GET | `/api/intent/custom` | 用户端 | query: params | - | `src/api/intentToolChain.js` | 28 |
| 696 | [ ] | POST | `/api/intent/custom` | 用户端 | body: data | - | `src/api/intentToolChain.js` | 32 |
| 697 | [ ] | PUT | `/api/intent/custom/{id}` | 用户端 | path: id / body: data | - | `src/api/intentToolChain.js` | 36 |
| 698 | [ ] | DELETE | `/api/intent/custom/{id}` | 用户端 | path: id | - | `src/api/intentToolChain.js` | 40 |
| 699 | [ ] | GET | `/api/kb-connectors` | 用户端 | - | - | `src/api/kbConnector.js` | 5 |
| 700 | [ ] | POST | `/api/kb-connectors` | 用户端 | body: data | - | `src/api/kbConnector.js` | 6 |
| 701 | [ ] | PUT | `/api/kb-connectors/{id}` | 用户端 | path: id / body: data | - | `src/api/kbConnector.js` | 7 |
| 702 | [ ] | DELETE | `/api/kb-connectors/{id}` | 用户端 | path: id | - | `src/api/kbConnector.js` | 8 |
| 703 | [ ] | POST | `/api/kb-connectors/{id}/sync` | 用户端 | path: id | - | `src/api/kbConnector.js` | 9 |
| 704 | [ ] | GET | `/api/capabilities` | 用户端 | - | - | `src/api/kbConnector.js` | 14 |
| 705 | [ ] | GET | `/api/kb/crawler/sources` | 用户端 | query: params | - | `src/api/kbCrawler.js` | 7 |
| 706 | [ ] | POST | `/api/kb/crawler/sources` | 用户端 | body: data | - | `src/api/kbCrawler.js` | 11 |
| 707 | [ ] | PUT | `/api/kb/crawler/sources/{id}` | 用户端 | path: id / body: data | - | `src/api/kbCrawler.js` | 14 |
| 708 | [ ] | POST | `/api/kb/crawler/sources/{id}/pause` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 17 |
| 709 | [ ] | POST | `/api/kb/crawler/sources/{id}/resume` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 20 |
| 710 | [ ] | POST | `/api/kb/crawler/sources/{id}/verify` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 23 |
| 711 | [ ] | DELETE | `/api/kb/crawler/sources/{id}` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 26 |
| 712 | [ ] | POST | `/api/kb/crawler/sources/{id}/sync` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 30 |
| 713 | [ ] | GET | `/api/kb/crawler/batches` | 用户端 | query: params | - | `src/api/kbCrawler.js` | 34 |
| 714 | [ ] | POST | `/api/kb/crawler/batches/{id}/retry` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 37 |
| 715 | [ ] | GET | `/api/kb/qa/candidates` | 用户端 | query: params | - | `src/api/kbCrawler.js` | 44 |
| 716 | [ ] | POST | `/api/kb/qa/candidates/{id}/approve` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 47 |
| 717 | [ ] | POST | `/api/kb/qa/candidates/{id}/reject` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 50 |
| 718 | [ ] | POST | `/api/kb/qa/candidates/{id}/publish` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 53 |
| 719 | [ ] | POST | `/api/knowledge/import/upload` | 用户端 | body: formData | - | `src/api/knowledge.js` | 5 |
| 720 | [ ] | POST | `/api/knowledge/import/text` | 用户端 | body: data | - | `src/api/knowledge.js` | 10 |
| 721 | [ ] | POST | `/api/knowledge/import/url` | 用户端 | body: data | - | `src/api/knowledge.js` | 13 |
| 722 | [ ] | GET | `/api/knowledge/documents` | 用户端 | query: params | - | `src/api/knowledge.js` | 17 |
| 723 | [ ] | GET | `/api/knowledge/documents/{id}` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 20 |
| 724 | [ ] | GET | `/api/knowledge/documents/{id}/progress` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 23 |
| 725 | [ ] | GET | `/api/knowledge/documents/{id}/chunks` | 用户端 | path: id | - | `src/api/knowledge.js` | 26 |
| 726 | [ ] | PUT | `/api/knowledge/documents/{id}` | 用户端 | path: id / body: data | - | `src/api/knowledge.js` | 29 |
| 727 | [ ] | DELETE | `/api/knowledge/documents/{id}` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 32 |
| 728 | [ ] | POST | `/api/knowledge/documents/{id}/reindex` | 用户端 | path: id / query: params / body: { params } | - | `src/api/knowledge.js` | 35 |
| 729 | [ ] | POST | `/api/knowledge/products/{productId}/rebuild-index` | 用户端 | path: productId | - | `src/api/knowledge.js` | 39 |
| 730 | [ ] | GET | `/api/knowledge/products/{productId}/overview` | 用户端 | path: productId | - | `src/api/knowledge.js` | 42 |
| 731 | [ ] | POST | `/api/knowledge/search` | 用户端 | body: data | - | `src/api/knowledge.js` | 46 |
| 732 | [ ] | GET | `/api/knowledge/import-logs` | 用户端 | query: params | - | `src/api/knowledge.js` | 50 |
| 733 | [ ] | GET | `/api/knowledge/openapi/sources` | 用户端 | query: params | - | `src/api/knowledge.js` | 54 |
| 734 | [ ] | POST | `/api/knowledge/openapi/sources` | 用户端 | body: data | - | `src/api/knowledge.js` | 57 |
| 735 | [ ] | GET | `/api/knowledge/openapi/sources/{id}` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 60 |
| 736 | [ ] | PUT | `/api/knowledge/openapi/sources/{id}` | 用户端 | path: id / body: data | - | `src/api/knowledge.js` | 63 |
| 737 | [ ] | DELETE | `/api/knowledge/openapi/sources/{id}` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 66 |
| 738 | [ ] | POST | `/api/knowledge/openapi/sources/{id}/sync` | 用户端 | path: id / query: params / body: { params } | - | `src/api/knowledge.js` | 69 |
| 739 | [ ] | POST | `/api/knowledge/openapi/sources/{id}/test` | 用户端 | path: id / body: data | - | `src/api/knowledge.js` | 72 |
| 740 | [ ] | POST | `/api/knowledge/openapi/sources/{id}/toggle` | 用户端 | path: id / query: params / body: data; { params } | - | `src/api/knowledge.js` | 75 |
| 741 | [ ] | GET | `/api/knowledge/stats/overview` | 用户端 | query: params | - | `src/api/knowledge.js` | 79 |
| 742 | [ ] | GET | `/api/knowledge/stats/documents` | 用户端 | query: params | - | `src/api/knowledge.js` | 82 |
| 743 | [ ] | GET | `/api/knowledge/stats/searches` | 用户端 | query: params | - | `src/api/knowledge.js` | 85 |
| 744 | [ ] | GET | `/api/knowledge/stats/imports` | 用户端 | query: params | - | `src/api/knowledge.js` | 88 |
| 745 | [ ] | GET | `/api/knowledge/stats/openapi` | 用户端 | query: params | - | `src/api/knowledge.js` | 91 |
| 746 | [ ] | GET | `/api/knowledge-bases` | 用户端 | query: params | - | `src/api/knowledgeBase.js` | 4 |
| 747 | [ ] | GET | `/api/knowledge-bases/by-type/{kbType}` | 用户端 | path: kbType / query: params | - | `src/api/knowledgeBase.js` | 8 |
| 748 | [ ] | GET | `/api/knowledge-bases/{id}` | 用户端 | path: id | - | `src/api/knowledgeBase.js` | 12 |
| 749 | [ ] | POST | `/api/knowledge-bases` | 用户端 | body: data | - | `src/api/knowledgeBase.js` | 16 |
| 750 | [ ] | PUT | `/api/knowledge-bases/{id}` | 用户端 | path: id / body: data | - | `src/api/knowledgeBase.js` | 20 |
| 751 | [ ] | DELETE | `/api/knowledge-bases/{id}` | 用户端 | path: id | - | `src/api/knowledgeBase.js` | 24 |
| 752 | [ ] | GET | `/api/knowledge-bases/{id}/stats` | 用户端 | path: id | - | `src/api/knowledgeBase.js` | 28 |
| 753 | [ ] | POST | `/api/knowledge-merchant/batch/import` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 5 |
| 754 | [ ] | POST | `/api/knowledge-merchant/batch/upload` | 用户端 | body: formData | - | `src/api/knowledgeMerchant.js` | 8 |
| 755 | [ ] | POST | `/api/knowledge-merchant/playground` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 14 |
| 756 | [ ] | GET | `/api/knowledge-merchant/documents/{documentId}/chunks` | 用户端 | path: documentId / query: params | - | `src/api/knowledgeMerchant.js` | 18 |
| 757 | [ ] | PUT | `/api/knowledge-merchant/chunks/{chunkId}` | 用户端 | path: chunkId / body: data | - | `src/api/knowledgeMerchant.js` | 21 |
| 758 | [ ] | DELETE | `/api/knowledge-merchant/chunks/{chunkId}` | 用户端 | path: chunkId | - | `src/api/knowledgeMerchant.js` | 24 |
| 759 | [ ] | POST | `/api/knowledge-merchant/chunks/{chunkId}/split` | 用户端 | path: chunkId / body: data | - | `src/api/knowledgeMerchant.js` | 27 |
| 760 | [ ] | POST | `/api/knowledge-merchant/feedback` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 31 |
| 761 | [ ] | GET | `/api/knowledge-merchant/feedbacks` | 用户端 | query: params | - | `src/api/knowledgeMerchant.js` | 34 |
| 762 | [ ] | POST | `/api/knowledge-merchant/tokens` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 38 |
| 763 | [ ] | GET | `/api/knowledge-merchant/tokens` | 用户端 | query: params | - | `src/api/knowledgeMerchant.js` | 41 |
| 764 | [ ] | POST | `/api/knowledge-merchant/tokens/{tokenId}/revoke` | 用户端 | path: tokenId | - | `src/api/knowledgeMerchant.js` | 44 |
| 765 | [ ] | POST | `/api/knowledge-merchant/external/import` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 48 |
| 766 | [ ] | GET | `/api/knowledge-merchant/external/jobs` | 用户端 | query: params | - | `src/api/knowledgeMerchant.js` | 53 |
| 767 | [ ] | GET | `/api/lead-mining/status` | 用户端 | - | - | `src/api/leadMining.js` | 4 |
| 768 | [ ] | GET | `/api/lead-mining/clue-stats` | 用户端 | - | - | `src/api/leadMining.js` | 18 |
| 769 | [ ] | POST | `/api/lead-mining/notify-routes` | 用户端 | body: data | - | `src/api/leadMining.js` | 32 |
| 770 | [ ] | DELETE | `/api/lead-mining/notify-routes/{routeId}` | 用户端 | path: routeId | - | `src/api/leadMining.js` | 36 |
| 771 | [ ] | GET | `/api/lead-mining/judgements/{judgementId}` | 用户端 | path: judgementId / body: {}; config | - | `src/api/leadMining.js` | 40 |
| 772 | [ ] | POST | `/api/lead-mining/judgements/{judgementId}/feedback` | 用户端 | path: judgementId / body: data | - | `src/api/leadMining.js` | 44 |
| 773 | [ ] | GET | `/api/lead-mining/quality-stats?days={days}` | 用户端 | path: days | - | `src/api/leadMining.js` | 48 |
| 774 | [ ] | POST | `/api/clues/{clueId}/feedback` | 用户端 | path: clueId / body: data | - | `src/api/leadMining.js` | 52 |
| 775 | [ ] | GET | `/api/manage/lead-mining-agents` | 管理端 | query: params | - | `src/api/leadMiningAgent.js` | 8 |
| 776 | [ ] | GET | `/api/manage/lead-mining-agents/{id}` | 管理端 | path: id | - | `src/api/leadMiningAgent.js` | 11 |
| 777 | [ ] | POST | `/api/manage/lead-mining-agents` | 管理端 | body: data | - | `src/api/leadMiningAgent.js` | 14 |
| 778 | [ ] | PUT | `/api/manage/lead-mining-agents/{id}` | 管理端 | path: id / body: data | - | `src/api/leadMiningAgent.js` | 17 |
| 779 | [ ] | DELETE | `/api/manage/lead-mining-agents/{id}` | 管理端 | path: id | - | `src/api/leadMiningAgent.js` | 20 |
| 780 | [ ] | GET | `/api/manage/leads/notify-routes` | 管理端 | query: params | - | `src/api/leads.js` | 10 |
| 781 | [ ] | GET | `/api/manage/leads/notify-senders` | 管理端 | body: { channel } | - | `src/api/leads.js` | 13 |
| 782 | [ ] | POST | `/api/manage/leads/notify-routes` | 管理端 | body: data | - | `src/api/leads.js` | 16 |
| 783 | [ ] | DELETE | `/api/manage/leads/notify-routes/{routeId}` | 管理端 | path: routeId | - | `src/api/leads.js` | 19 |
| 784 | [ ] | GET | `/api/manage/leads/messages` | 管理端 | query: params | - | `src/api/leads.js` | 22 |
| 785 | [ ] | GET | `/api/manage/leads/customers` | 管理端 | query: params | - | `src/api/leads.js` | 25 |
| 786 | [ ] | GET | `/api/manage/leads/judgements/{judgementId}/hits` | 管理端 | path: judgementId | - | `src/api/leads.js` | 28 |
| 787 | [ ] | POST | `/api/manage/leads/archive` | 管理端 | body: data | - | `src/api/leads.js` | 31 |
| 788 | [ ] | GET | `/api/live-codes/list` | 用户端 | query: params | - | `src/api/livecode.js` | 4 |
| 789 | [ ] | GET | `/api/live-codes/{id}` | 用户端 | path: id | - | `src/api/livecode.js` | 8 |
| 790 | [ ] | POST | `/api/live-codes/create` | 用户端 | body: data | - | `src/api/livecode.js` | 12 |
| 791 | [ ] | PUT | `/api/live-codes/{id}/update` | 用户端 | path: id / body: data | - | `src/api/livecode.js` | 16 |
| 792 | [ ] | DELETE | `/api/live-codes/{id}/delete` | 用户端 | path: id | - | `src/api/livecode.js` | 20 |
| 793 | [ ] | GET | `/api/live-codes/{id}/stats` | 用户端 | path: id | - | `src/api/livecode.js` | 24 |
| 794 | [ ] | GET | `/api/live-codes/{liveCodeId}/qrcodes` | 用户端 | path: liveCodeId | - | `src/api/livecode.js` | 28 |
| 795 | [ ] | POST | `/api/live-codes/{liveCodeId}/qrcodes/create` | 用户端 | path: liveCodeId / body: data | - | `src/api/livecode.js` | 32 |
| 796 | [ ] | GET | `/api/live-codes/qrcodes/{qrId}/stats` | 用户端 | path: qrId | - | `src/api/livecode.js` | 36 |
| 797 | [ ] | POST | `/api/live-codes/{id}/share` | 用户端 | path: id / body: data | - | `src/api/livecode.js` | 40 |
| 798 | [ ] | DELETE | `/api/live-codes/qrcodes/{id}/delete` | 用户端 | path: id | - | `src/api/livecode.js` | 44 |
| 799 | [ ] | PUT | `/api/live-codes/qrcodes/{id}/update` | 用户端 | path: id / body: data | - | `src/api/livecode.js` | 48 |
| 800 | [ ] | GET | `/api/reports/llm/overview` | 用户端 | query: params | - | `src/api/llmReport.js` | 6 |
| 801 | [ ] | GET | `/api/reports/llm/timeseries` | 用户端 | query: params | - | `src/api/llmReport.js` | 10 |
| 802 | [ ] | GET | `/api/reports/llm/breakdown` | 用户端 | query: params | - | `src/api/llmReport.js` | 14 |
| 803 | [ ] | GET | `/api/reports/llm/errors` | 用户端 | query: params | - | `src/api/llmReport.js` | 18 |
| 804 | [ ] | GET | `/api/llm/usage/daily` | 用户端 | body: { window, group_by: groupBy } | - | `src/api/llmRouting.js` | 7 |
| 805 | [ ] | GET | `/api/llm/models` | 用户端 | query: params | - | `src/api/llmRouting.js` | 11 |
| 806 | [ ] | GET | `/api/llm/models/{name}` | 用户端 | path: name / query: params | - | `src/api/llmRouting.js` | 15 |
| 807 | [ ] | POST | `/api/llm/models` | 用户端 | body: data | - | `src/api/llmRouting.js` | 19 |
| 808 | [ ] | PUT | `/api/llm/models/{name}` | 用户端 | path: name / body: data | - | `src/api/llmRouting.js` | 23 |
| 809 | [ ] | DELETE | `/api/llm/models/{name}` | 用户端 | path: name | - | `src/api/llmRouting.js` | 27 |
| 810 | [ ] | PUT | `/api/llm/models/{name}` | 用户端 | path: name / body: { enabled: status } | - | `src/api/llmRouting.js` | 31 |
| 811 | [ ] | POST | `/api/llm/models/{name}/test` | 用户端 | path: name / body: body | - | `src/api/llmRouting.js` | 35 |
| 812 | [ ] | GET | `/api/llm/scene-routing` | 用户端 | - | - | `src/api/llmRouting.js` | 39 |
| 813 | [ ] | GET | `/api/llm/scenarios` | 用户端 | - | - | `src/api/llmRouting.js` | 43 |
| 814 | [ ] | PUT | `/api/llm/scene-routing` | 用户端 | body: payload | - | `src/api/llmRouting.js` | 48 |
| 815 | [ ] | GET | `/api/llm/fallback` | 用户端 | - | - | `src/api/llmRouting.js` | 52 |
| 816 | [ ] | GET | `/api/llm/audit` | 用户端 | query: params | - | `src/api/llmRouting.js` | 58 |
| 817 | [ ] | GET | `/api/llm/stats` | 用户端 | - | - | `src/api/llmRouting.js` | 62 |
| 818 | [ ] | GET | `/api/llm/usage` | 用户端 | body: { window } | - | `src/api/llmRouting.js` | 66 |
| 819 | [ ] | GET | `/api/llm/platform-usage` | 用户端 | query: params | - | `src/api/llmRouting.js` | 72 |
| 820 | [ ] | GET | `/api/llm/cost-stats` | 用户端 | body: { window } | - | `src/api/llmRouting.js` | 76 |
| 821 | [ ] | GET | `/api/llm/health` | 用户端 | - | - | `src/api/llmRouting.js` | 80 |
| 822 | [ ] | GET | `/api/llm/model-type-stats` | 用户端 | body: { window } | - | `src/api/llmRouting.js` | 84 |
| 823 | [ ] | GET | `/api/llm/egress-audit` | 用户端 | query: params | - | `src/api/llmRouting.js` | 88 |
| 824 | [ ] | GET | `/api/llm/egress-alerts` | 用户端 | query: params | - | `src/api/llmRouting.js` | 92 |
| 825 | [ ] | GET | `/api/llm/embedding-config/tenant` | 用户端 | query: params | - | `src/api/llmRouting.js` | 96 |
| 826 | [ ] | PUT | `/api/llm/embedding-config/tenant` | 用户端 | body: data | - | `src/api/llmRouting.js` | 100 |
| 827 | [ ] | GET | `/api/llm/rerank-config/tenant` | 用户端 | query: params | - | `src/api/llmRouting.js` | 104 |
| 828 | [ ] | PUT | `/api/llm/rerank-config/tenant` | 用户端 | body: data | - | `src/api/llmRouting.js` | 108 |
| 829 | [ ] | GET | `/api/llm/embedding-providers` | 用户端 | - | - | `src/api/llmRouting.js` | 112 |
| 830 | [ ] | GET | `/api/llm/rerank-providers` | 用户端 | - | - | `src/api/llmRouting.js` | 116 |
| 831 | [ ] | GET | `/api/llm/llm-providers` | 用户端 | - | - | `src/api/llmRouting.js` | 120 |
| 832 | [ ] | GET | `/api/manage/ltc/config` | 管理端 | - | - | `src/api/ltcConfig.js` | 11 |
| 833 | [ ] | PUT | `/api/manage/ltc/config` | 管理端 | body: cfg | - | `src/api/ltcConfig.js` | 21 |
| 834 | [ ] | GET | `/api/ltc-rates` | 用户端 | - | - | `src/api/ltcRates.js` | 5 |
| 835 | [ ] | GET | `/api/marketing-flows` | 用户端 | query: params | - | `src/api/marketingFlow.js` | 4 |
| 836 | [ ] | GET | `/api/marketing-flows/{id}` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 7 |
| 837 | [ ] | POST | `/api/marketing-flows` | 用户端 | body: data | - | `src/api/marketingFlow.js` | 10 |
| 838 | [ ] | PUT | `/api/marketing-flows/{id}` | 用户端 | path: id / body: data | - | `src/api/marketingFlow.js` | 13 |
| 839 | [ ] | DELETE | `/api/marketing-flows/{id}` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 16 |
| 840 | [ ] | POST | `/api/marketing-flows/{id}/activate` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 19 |
| 841 | [ ] | POST | `/api/marketing-flows/{id}/pause` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 22 |
| 842 | [ ] | POST | `/api/marketing-flows/{id}/stop` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 25 |
| 843 | [ ] | GET | `/api/marketing-flows/{id}/executions` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 28 |
| 844 | [ ] | GET | `/api/marketing-flows/{id}/stats` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 31 |
| 845 | [ ] | POST | `/api/marketing-flows/{id}/trigger` | 用户端 | path: id / body: {} | - | `src/api/marketingFlow.js` | 48 |
| 846 | [ ] | GET | `/api/material/list` | 用户端 | query: params | - | `src/api/material.js` | 4 |
| 847 | [ ] | UPLOAD | `/api/material/upload` | 用户端 | body: data | - | `src/api/material.js` | 8 |
| 848 | [ ] | DELETE | `/api/material/{id}` | 用户端 | path: id | - | `src/api/material.js` | 12 |
| 849 | [ ] | GET | `/api/material/categories` | 用户端 | query: params | - | `src/api/material.js` | 16 |
| 850 | [ ] | POST | `/api/material/categories` | 用户端 | body: data | - | `src/api/material.js` | 20 |
| 851 | [ ] | PUT | `/api/material/categories/{id}` | 用户端 | path: id / body: data | - | `src/api/material.js` | 24 |
| 852 | [ ] | DELETE | `/api/material/categories/{id}` | 用户端 | path: id | - | `src/api/material.js` | 28 |
| 853 | [ ] | GET | `/api/material/selector` | 用户端 | query: params | - | `src/api/material.js` | 32 |
| 854 | [ ] | POST | `/api/material/{id}/usage` | 用户端 | path: id | - | `src/api/material.js` | 36 |
| 855 | [ ] | GET | `/api/material/stats` | 用户端 | - | - | `src/api/material.js` | 40 |
| 856 | [ ] | GET | `/api/mcp/credentials` | 用户端 | - | - | `src/api/mcpCredential.js` | 5 |
| 857 | [ ] | POST | `/api/mcp/credentials` | 用户端 | body: data | - | `src/api/mcpCredential.js` | 6 |
| 858 | [ ] | PUT | `/api/mcp/credentials/{id}` | 用户端 | path: id / body: data | - | `src/api/mcpCredential.js` | 7 |
| 859 | [ ] | DELETE | `/api/mcp/credentials/{id}` | 用户端 | path: id | - | `src/api/mcpCredential.js` | 8 |
| 860 | [ ] | GET | `/api/menus` | 用户端 | - | - | `src/api/menu.js` | 12 |
| 861 | [ ] | GET | `/api/system/menus` | 用户端 | - | - | `src/api/menu.js` | 17 |
| 862 | [ ] | GET | `/api/system/roles/{code}/menus` | 用户端 | path: code | - | `src/api/menu.js` | 22 |
| 863 | [ ] | PUT | `/api/system/roles/{code}/menus` | 用户端 | path: code / body: { menu_keys: menuKeys } | - | `src/api/menu.js` | 27 |
| 864 | [ ] | GET | `/api/v1/integrations/merchant-connections` | 用户端 | body: { provider, shop_id } | - | `src/api/merchantConnection.js` | 5 |
| 865 | [ ] | POST | `/api/v1/integrations/merchant-connections/start` | 用户端 | body: { provider, shop_id } | - | `src/api/merchantConnection.js` | 6 |
| 866 | [ ] | POST | `/api/v1/integrations/merchant-connections/complete` | 用户端 | body: { provider, shop_id, code, state } | - | `src/api/merchantConnection.js` | 7 |
| 867 | [ ] | POST | `/api/v1/integrations/merchant-connections/refresh` | 用户端 | body: { provider, shop_id, credential_version } | - | `src/api/merchantConnection.js` | 8 |
| 868 | [ ] | POST | `/api/v1/integrations/merchant-connections/revoke` | 用户端 | body: { provider, shop_id } | - | `src/api/merchantConnection.js` | 9 |
| 869 | [ ] | POST | `/api/message-hub/push` | 用户端 | body: data | - | `src/api/messageHub.js` | 5 |
| 870 | [ ] | POST | `/api/message-hub/push-batch` | 用户端 | body: data | - | `src/api/messageHub.js` | 9 |
| 871 | [ ] | POST | `/api/message-hub/push-from-channel` | 用户端 | body: data | - | `src/api/messageHub.js` | 13 |
| 872 | [ ] | GET | `/api/message-hub/list` | 用户端 | query: params | - | `src/api/messageHub.js` | 17 |
| 873 | [ ] | GET | `/api/message-hub/{id}` | 用户端 | path: id | - | `src/api/messageHub.js` | 21 |
| 874 | [ ] | POST | `/api/message-hub/{ids[0]}/read` | 用户端 | path: ids[0] / body: { ids } | - | `src/api/messageHub.js` | 25 |
| 875 | [ ] | POST | `/api/message-hub/{id}/recall` | 用户端 | path: id / body: undefined; config | - | `src/api/messageHub.js` | 39 |
| 876 | [ ] | GET | `/api/message-hub/stats` | 用户端 | query: params | - | `src/api/messageHub.js` | 43 |
| 877 | [ ] | GET | `/api/message-hub/platforms` | 用户端 | - | - | `src/api/messageHub.js` | 47 |
| 878 | [ ] | GET | `/api/message-journey` | 用户端 | query: params | - | `src/api/messageJourney.js` | 6 |
| 879 | [ ] | GET | `/api/module-market/list` | 公开 | query: params / body: config | - | `src/api/moduleMarket.js` | 17 |
| 880 | [ ] | GET | `/api/module-market/detail/{key}` | 公开 | path: key | - | `src/api/moduleMarket.js` | 20 |
| 881 | [ ] | GET | `/api/module-market/payment-guide` | 公开 | body: undefined; config | - | `src/api/moduleMarket.js` | 23 |
| 882 | [ ] | GET | `/api/tenant/regulatory-notice` | 公开 | - | - | `src/api/moduleMarket.js` | 26 |
| 883 | [ ] | POST | `/api/module-market/order` | 公开 | body: data | - | `src/api/moduleMarket.js` | 31 |
| 884 | [ ] | GET | `/api/module-market/orders` | 公开 | query: params / body: config | - | `src/api/moduleMarket.js` | 36 |
| 885 | [ ] | GET | `/api/module-market/orders/{orderNo}` | 公开 | path: orderNo | - | `src/api/moduleMarket.js` | 39 |
| 886 | [ ] | GET | `/api/module-market/orders/{orderNo}/pay-status` | 公开 | path: orderNo / body: undefined; config | - | `src/api/moduleMarket.js` | 43 |
| 887 | [ ] | POST | `/api/module-market/orders/{orderNo}/pay` | 公开 | path: orderNo | - | `src/api/moduleMarket.js` | 48 |
| 888 | [ ] | GET | `/api/subscription/status` | 用户端 | body: undefined; config | - | `src/api/moduleMarket.js` | 56 |
| 889 | [ ] | POST | `/api/subscription/renew` | 用户端 | body: data | - | `src/api/moduleMarket.js` | 59 |
| 890 | [ ] | GET | `/api/modules/my` | 用户端 | - | - | `src/api/moduleMarket.js` | 64 |
| 891 | [ ] | POST | `/api/modules/sync` | 用户端 | body: undefined; config | - | `src/api/moduleMarket.js` | 67 |
| 892 | [ ] | GET | `/api/modules/sync-logs` | 用户端 | query: params / body: config | - | `src/api/moduleMarket.js` | 70 |
| 893 | [ ] | GET | `/api/llm/wallet` | 用户端 | body: undefined; config | - | `src/api/moduleMarket.js` | 78 |
| 894 | [ ] | GET | `/api/llm/plans` | 用户端 | body: undefined; config | - | `src/api/moduleMarket.js` | 81 |
| 895 | [ ] | POST | `/api/llm/recharge` | 用户端 | body: data | - | `src/api/moduleMarket.js` | 84 |
| 896 | [ ] | GET | `/api/monitor/trace-tree` | 用户端 | query: params | - | `src/api/monitor.js` | 5 |
| 897 | [ ] | GET | `/api/monitor/traces` | 用户端 | query: params | - | `src/api/monitor.js` | 8 |
| 898 | [ ] | GET | `/api/monitor/lifecycle` | 用户端 | query: params | - | `src/api/monitor.js` | 11 |
| 899 | [ ] | GET | `/api/monitor/health` | 用户端 | - | - | `src/api/monitor.js` | 14 |
| 900 | [ ] | GET | `/api/monitor/node-health` | 用户端 | - | - | `src/api/monitor.js` | 17 |
| 901 | [ ] | GET | `/api/monitor/latency` | 用户端 | - | - | `src/api/monitor.js` | 20 |
| 902 | [ ] | GET | `/api/monitor/anomalies` | 用户端 | - | - | `src/api/monitor.js` | 23 |
| 903 | [ ] | GET | `/api/monitor/trace-eval/logs` | 用户端 | query: params | - | `src/api/monitor.js` | 26 |
| 904 | [ ] | GET | `/api/monitor/knowledge-weights` | 用户端 | query: params | - | `src/api/monitor.js` | 29 |
| 905 | [ ] | POST | `/api/monitor/trace-eval/trigger` | 用户端 | query: params / body: { params } | - | `src/api/monitor.js` | 32 |
| 906 | [ ] | GET | `/api/rag/recall/snapshot` | 用户端 | - | - | `src/api/monitor.js` | 36 |
| 907 | [ ] | GET | `/api/rag/recall/snapshots` | 用户端 | query: params | - | `src/api/monitor.js` | 39 |
| 908 | [ ] | POST | `/api/rag/recall/collect` | 用户端 | body: params | - | `src/api/monitor.js` | 42 |
| 909 | [ ] | POST | `/api/rag/recall/start` | 用户端 | - | - | `src/api/monitor.js` | 45 |
| 910 | [ ] | POST | `/api/rag/recall/stop` | 用户端 | - | - | `src/api/monitor.js` | 48 |
| 911 | [ ] | GET | `/api/rag/recall/metrics` | 用户端 | query: params | - | `src/api/monitor.js` | 51 |
| 912 | [ ] | GET | `/api/rag/recall/low-recall` | 用户端 | query: params | - | `src/api/monitor.js` | 54 |
| 913 | [ ] | GET | `/api/auth/notifications` | 用户端 | query: params | - | `src/api/notification.js` | 9 |
| 914 | [ ] | POST | `/api/auth/notifications/{id}/read` | 用户端 | path: id | - | `src/api/notification.js` | 11 |
| 915 | [ ] | POST | `/api/auth/notifications/read-all` | 用户端 | - | - | `src/api/notification.js` | 13 |
| 916 | [ ] | GET | `/api/auth/notifications/unread-count` | 用户端 | - | - | `src/api/notification.js` | 15 |
| 917 | [ ] | POST | `/api/objection/handle` | 用户端 | body: data | - | `src/api/objection.js` | 4 |
| 918 | [ ] | POST | `/api/objection/classify` | 用户端 | body: data | - | `src/api/objection.js` | 8 |
| 919 | [ ] | GET | `/api/objection/categories` | 用户端 | - | - | `src/api/objection.js` | 12 |
| 920 | [ ] | POST | `/api/objection/usage` | 用户端 | body: data | - | `src/api/objection.js` | 16 |
| 921 | [ ] | GET | `/api/obs/config` | 用户端 | query: params | - | `src/api/obs.js` | 4 |
| 922 | [ ] | GET | `/api/obs/config/{id}` | 用户端 | path: id | - | `src/api/obs.js` | 8 |
| 923 | [ ] | POST | `/api/obs/config` | 用户端 | body: data | - | `src/api/obs.js` | 12 |
| 924 | [ ] | PUT | `/api/obs/config/{id}` | 用户端 | path: id / body: data | - | `src/api/obs.js` | 16 |
| 925 | [ ] | DELETE | `/api/obs/config/{id}` | 用户端 | path: id | - | `src/api/obs.js` | 20 |
| 926 | [ ] | POST | `/api/obs/config/{id}/test` | 用户端 | path: id | - | `src/api/obs.js` | 24 |
| 927 | [ ] | POST | `/api/obs/config/{id}/default` | 用户端 | path: id | - | `src/api/obs.js` | 28 |
| 928 | [ ] | GET | `/api/obs/config/default` | 用户端 | - | - | `src/api/obs.js` | 32 |
| 929 | [ ] | GET | `/api/observability/dashboard` | 用户端 | body: { window } | - | `src/api/observabilityDashboard.js` | 9 |
| 930 | [ ] | GET | `/api/customer/oneid/list` | 用户端 | query: params | - | `src/api/oneid.js` | 39 |
| 931 | [ ] | GET | `/api/customer/oneid/conflicts` | 用户端 | query: params | - | `src/api/oneid.js` | 43 |
| 932 | [ ] | POST | `/api/customer/oneid/merge` | 用户端 | body: data | - | `src/api/oneid.js` | 47 |
| 933 | [ ] | POST | `/api/customer/oneid/conflicts/{id}/resolve` | 用户端 | path: id / body: data | - | `src/api/oneid.js` | 51 |
| 934 | [ ] | GET | `/api/customer-oneid/{customerId}/identities` | 用户端 | path: customerId | - | `src/api/oneid.js` | 55 |
| 935 | [ ] | POST | `/api/customer-oneid/{customerId}/identities` | 用户端 | path: customerId / body: data | - | `src/api/oneid.js` | 59 |
| 936 | [ ] | POST | `/api/customer/oneid/resolve` | 用户端 | body: data | - | `src/api/oneid.js` | 63 |
| 937 | [ ] | GET | `/api/customer/oneid/stats` | 用户端 | - | - | `src/api/oneid.js` | 67 |
| 938 | [ ] | GET | `/api/oneid/merge-rules` | 用户端 | - | - | `src/api/oneid.js` | 71 |
| 939 | [ ] | POST | `/api/oneid/merge-rules` | 用户端 | body: data | - | `src/api/oneid.js` | 75 |
| 940 | [ ] | GET | `/api/operation-logs` | 用户端 | query: params | - | `src/api/operationLog.js` | 4 |
| 941 | [ ] | GET | `/api/operation-logs/{id}` | 用户端 | path: id | - | `src/api/operationLog.js` | 7 |
| 942 | [ ] | GET | `/api/operation-logs/statistics` | 用户端 | query: params | - | `src/api/operationLog.js` | 10 |
| 943 | [ ] | GET | `/api/operation-logs/export` | 用户端 | query: params | - | `src/api/operationLog.js` | 13 |
| 944 | [ ] | POST | `/api/operation-logs/clean` | 用户端 | body: { before_date: beforeDate } | - | `src/api/operationLog.js` | 18 |
| 945 | [ ] | GET | `/api/manage/order-drafts` | 管理端 | query: params / body: SILENT | - | `src/api/orderDraft.js` | 32 |
| 946 | [ ] | GET | `/api/manage/order-drafts/{id}` | 管理端 | path: id / body: undefined; SILENT | - | `src/api/orderDraft.js` | 36 |
| 947 | [ ] | PATCH | `/api/manage/order-drafts/{id}` | 管理端 | path: id / body: updates | - | `src/api/orderDraft.js` | 43 |
| 948 | [ ] | POST | `/api/manage/order-drafts/{id}/confirm` | 管理端 | path: id | - | `src/api/orderDraft.js` | 50 |
| 949 | [ ] | POST | `/api/manage/order-drafts/{id}/cancel` | 管理端 | path: id / body: { reason } | - | `src/api/orderDraft.js` | 55 |
| 950 | [ ] | GET | `/api/agent/order-drafts/stats` | 用户端 | body: undefined; SILENT | - | `src/api/orderDraft.js` | 62 |
| 951 | [ ] | GET | `/api/analytics/persona/staffs` | 用户端 | - | - | `src/api/persona.js` | 4 |
| 952 | [ ] | GET | `/api/analytics/persona/staffs/{staffId}` | 用户端 | path: staffId | - | `src/api/persona.js` | 8 |
| 953 | [ ] | POST | `/api/rag-config/products` | 用户端 | body: data | - | `src/api/ragProductConfig.js` | 12 |
| 954 | [ ] | GET | `/api/rag-config/products` | 用户端 | query: params | - | `src/api/ragProductConfig.js` | 21 |
| 955 | [ ] | GET | `/api/rag-config/products` | 用户端 | query: params | - | `src/api/ragProductConfig.js` | 25 |
| 956 | [ ] | PUT | `/api/rag-config/products/{id}` | 用户端 | path: id / body: data | - | `src/api/ragProductConfig.js` | 29 |
| 957 | [ ] | DELETE | `/api/rag-config/products/{id}` | 用户端 | path: id | - | `src/api/ragProductConfig.js` | 33 |
| 958 | [ ] | GET | `/api/rag-config/accounts/config` | 用户端 | query: params | - | `src/api/ragProductConfig.js` | 37 |
| 959 | [ ] | PUT | `/api/rag-config/accounts/config` | 用户端 | body: data | - | `src/api/ragProductConfig.js` | 41 |
| 960 | [ ] | POST | `/api/rag-config/process-message` | 用户端 | body: data | - | `src/api/ragProductConfig.js` | 45 |
| 961 | [ ] | GET | `/api/reach/pipelines` | 用户端 | query: params | - | `src/api/reachPipeline.js` | 5 |
| 962 | [ ] | POST | `/api/reach/pipelines` | 用户端 | body: data | - | `src/api/reachPipeline.js` | 8 |
| 963 | [ ] | GET | `/api/reach/pipelines/{id}` | 用户端 | path: id | - | `src/api/reachPipeline.js` | 11 |
| 964 | [ ] | PUT | `/api/reach/pipelines/{id}` | 用户端 | path: id / body: data | - | `src/api/reachPipeline.js` | 14 |
| 965 | [ ] | DELETE | `/api/reach/pipelines/{id}` | 用户端 | path: id | - | `src/api/reachPipeline.js` | 17 |
| 966 | [ ] | POST | `/api/reach/pipelines/{id}/pause` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 20 |
| 967 | [ ] | POST | `/api/reach/pipelines/{id}/resume` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 23 |
| 968 | [ ] | POST | `/api/reach/pipelines/{id}/archive` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 26 |
| 969 | [ ] | GET | `/api/reach/jobs` | 用户端 | query: params | - | `src/api/reachPipeline.js` | 30 |
| 970 | [ ] | POST | `/api/reach/jobs` | 用户端 | body: data | - | `src/api/reachPipeline.js` | 33 |
| 971 | [ ] | GET | `/api/reach/jobs/{id}` | 用户端 | path: id | - | `src/api/reachPipeline.js` | 36 |
| 972 | [ ] | POST | `/api/reach/jobs/{id}/cancel` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 39 |
| 973 | [ ] | POST | `/api/reach/jobs/{id}/retry` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 42 |
| 974 | [ ] | POST | `/api/reach/jobs/{id}/execute` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 45 |
| 975 | [ ] | GET | `/api/reach/stats` | 用户端 | query: params | - | `src/api/reachPipeline.js` | 49 |
| 976 | [ ] | POST | `/api/reach/rate-limit/reset` | 用户端 | query: channel / body: {}; { params: { channel } } | - | `src/api/reachPipeline.js` | 52 |
| 977 | [ ] | GET | `/api/reach/deferred-outbound` | 用户端 | query: params | - | `src/api/reachPipeline.js` | 58 |
| 978 | [ ] | POST | `/api/reach/deferred-outbound/{id}/cancel` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 63 |
| 979 | [ ] | GET | `/api/channel-accounts/{accountId}/reply-group-grants` | 用户端 | path: accountId | - | `src/api/replyAuthorization.js` | 4 |
| 980 | [ ] | POST | `/api/channel-accounts/{accountId}/reply-group-grants` | 用户端 | path: accountId / body: grant | - | `src/api/replyAuthorization.js` | 8 |
| 981 | [ ] | DELETE | `/api/channel-accounts/{accountId}/reply-group-grants/{grantId}` | 用户端 | path: accountId, grantId | - | `src/api/replyAuthorization.js` | 12 |
| 982 | [ ] | GET | `/api/system/roles` | 用户端 | - | - | `src/api/role.js` | 10 |
| 983 | [ ] | GET | `/api/system/roles/{code}` | 用户端 | path: code | - | `src/api/role.js` | 15 |
| 984 | [ ] | GET | `/api/system/roles/{code}/members` | 用户端 | path: code / query: params | - | `src/api/role.js` | 22 |
| 985 | [ ] | GET | `/api/config/runtime` | 用户端 | query: groups | - | `src/api/runtimeConfig.js` | 13 |
| 986 | [ ] | GET | `/api/config/dictionaries/{parent}` | 用户端 | path: parent | - | `src/api/runtimeConfig.js` | 23 |
| 987 | [ ] | GET | `/api/manage/dictionaries` | 管理端 | - | - | `src/api/runtimeConfig.js` | 28 |
| 988 | [ ] | GET | `/api/manage/dictionaries/{parent}` | 管理端 | path: parent | - | `src/api/runtimeConfig.js` | 29 |
| 989 | [ ] | PUT | `/api/manage/dictionaries/{parent}/items` | 管理端 | path: parent / body: item | - | `src/api/runtimeConfig.js` | 30 |
| 990 | [ ] | PUT | `/api/manage/dictionaries/{parent}/transitions` | 管理端 | path: parent / body: { transitions } | - | `src/api/runtimeConfig.js` | 32 |
| 991 | [ ] | GET | `/api/sales-workbench/overview` | 用户端 | body: { sales_id: salesId } | - | `src/api/salesWorkbench.js` | 24 |
| 992 | [ ] | GET | `/api/sales-workbench/team-dashboard` | 用户端 | body: { days } | - | `src/api/salesWorkbench.js` | 30 |
| 993 | [ ] | GET | `/api/sales-workbench/champion` | 用户端 | body: { days } | - | `src/api/salesWorkbench.js` | 37 |
| 994 | [ ] | GET | `/api/sales-workbench/quick-actions` | 用户端 | - | - | `src/api/salesWorkbench.js` | 43 |
| 995 | [ ] | GET | `/api/script-library/{scriptId}/versions` | 用户端 | path: scriptId | - | `src/api/scriptAb.js` | 4 |
| 996 | [ ] | POST | `/api/script-library/{scriptId}/versions` | 用户端 | path: scriptId / body: data | - | `src/api/scriptAb.js` | 5 |
| 997 | [ ] | PUT | `/api/script-library/{scriptId}/versions/{versionId}/activate` | 用户端 | path: scriptId, versionId | - | `src/api/scriptAb.js` | 7 |
| 998 | [ ] | POST | `/api/script-library/{scriptId}/expire` | 用户端 | path: scriptId / body: data | - | `src/api/scriptAb.js` | 8 |
| 999 | [ ] | GET | `/api/script-library/{scriptId}/ab-stats` | 用户端 | path: scriptId / query: params | - | `src/api/scriptAb.js` | 9 |
| 1000 | [ ] | PUT | `/api/script-library/{scriptId}/ab-config` | 用户端 | path: scriptId / body: data | - | `src/api/scriptAb.js` | 10 |
| 1001 | [ ] | POST | `/api/script-ab/conversion` | 用户端 | body: data | - | `src/api/scriptAb.js` | 11 |
| 1002 | [ ] | GET | `/api/scripts` | 用户端 | query: params | - | `src/api/scriptTemplate.js` | 4 |
| 1003 | [ ] | GET | `/api/scripts/{id}` | 用户端 | path: id | - | `src/api/scriptTemplate.js` | 7 |
| 1004 | [ ] | POST | `/api/scripts` | 用户端 | body: data | - | `src/api/scriptTemplate.js` | 10 |
| 1005 | [ ] | PUT | `/api/scripts/{id}` | 用户端 | path: id / body: data | - | `src/api/scriptTemplate.js` | 13 |
| 1006 | [ ] | DELETE | `/api/scripts/{id}` | 用户端 | path: id | - | `src/api/scriptTemplate.js` | 16 |
| 1007 | [ ] | GET | `/api/scripts/categories` | 用户端 | - | - | `src/api/scriptTemplate.js` | 19 |
| 1008 | [ ] | GET | `/api/scripts/search` | 用户端 | query: params | - | `src/api/scriptTemplate.js` | 22 |
| 1009 | [ ] | GET | `/api/scripts/public` | 用户端 | - | - | `src/api/scriptTemplate.js` | 25 |
| 1010 | [ ] | POST | `/api/scripts/recommend` | 用户端 | body: data | - | `src/api/scriptTemplate.js` | 28 |
| 1011 | [ ] | POST | `/api/security/audit` | 用户端 | body: data | - | `src/api/securityAudit.js` | 4 |
| 1012 | [ ] | GET | `/api/security/audit/list` | 用户端 | query: params | - | `src/api/securityAudit.js` | 8 |
| 1013 | [ ] | GET | `/api/security/audit/{id}` | 用户端 | path: id | - | `src/api/securityAudit.js` | 12 |
| 1014 | [ ] | GET | `/api/shortlink/list` | 用户端 | query: params | - | `src/api/shortLink.js` | 5 |
| 1015 | [ ] | GET | `/api/shortlink/{id}` | 用户端 | path: id | - | `src/api/shortLink.js` | 9 |
| 1016 | [ ] | POST | `/api/shortlink/create` | 用户端 | body: data | - | `src/api/shortLink.js` | 13 |
| 1017 | [ ] | PUT | `/api/shortlink/update` | 用户端 | body: data | - | `src/api/shortLink.js` | 17 |
| 1018 | [ ] | DELETE | `/api/shortlink/delete/{id}` | 用户端 | path: id | - | `src/api/shortLink.js` | 21 |
| 1019 | [ ] | POST | `/api/shortlink/access` | 用户端 | body: data | - | `src/api/shortLink.js` | 25 |
| 1020 | [ ] | POST | `/api/shortlink/generate` | 用户端 | body: data | - | `src/api/shortLink.js` | 29 |
| 1021 | [ ] | GET | `/api/shortlink/{id}/stats` | 用户端 | path: id / query: params | - | `src/api/shortLink.js` | 33 |
| 1022 | [ ] | GET | `/api/shortlink/stats/all` | 用户端 | query: params | - | `src/api/shortLink.js` | 37 |
| 1023 | [ ] | POST | `/api/shortlink/{id}/share` | 用户端 | path: id / body: data | - | `src/api/shortLink.js` | 41 |
| 1024 | [ ] | GET | `/api/sms/config` | 用户端 | - | - | `src/api/sms.js` | 5 |
| 1025 | [ ] | POST | `/api/sms/config` | 用户端 | body: data | - | `src/api/sms.js` | 8 |
| 1026 | [ ] | GET | `/api/sms/list` | 用户端 | query: params | - | `src/api/sms.js` | 12 |
| 1027 | [ ] | GET | `/api/sms/detail/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 15 |
| 1028 | [ ] | POST | `/api/sms/resend/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 18 |
| 1029 | [ ] | POST | `/api/sms/send` | 用户端 | body: data | - | `src/api/sms.js` | 21 |
| 1030 | [ ] | GET | `/api/sms/draft/list` | 用户端 | query: params | - | `src/api/sms.js` | 25 |
| 1031 | [ ] | GET | `/api/sms/draft/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 28 |
| 1032 | [ ] | POST | `/api/sms/draft` | 用户端 | body: data | - | `src/api/sms.js` | 31 |
| 1033 | [ ] | PUT | `/api/sms/draft/{id}` | 用户端 | path: id / body: data | - | `src/api/sms.js` | 34 |
| 1034 | [ ] | DELETE | `/api/sms/draft/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 37 |
| 1035 | [ ] | POST | `/api/sms/draft/{id}/send` | 用户端 | path: id / body: data | - | `src/api/sms.js` | 40 |
| 1036 | [ ] | GET | `/api/sms/job/list` | 用户端 | query: params | - | `src/api/sms.js` | 44 |
| 1037 | [ ] | GET | `/api/sms/job/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 47 |
| 1038 | [ ] | POST | `/api/sms/job/{id}/pause` | 用户端 | path: id | - | `src/api/sms.js` | 50 |
| 1039 | [ ] | POST | `/api/sms/job/{id}/resume` | 用户端 | path: id | - | `src/api/sms.js` | 53 |
| 1040 | [ ] | POST | `/api/sms/job/{id}/stop` | 用户端 | path: id | - | `src/api/sms.js` | 56 |
| 1041 | [ ] | POST | `/api/sms/job` | 用户端 | body: data | - | `src/api/sms.js` | 59 |
| 1042 | [ ] | DELETE | `/api/sms/job/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 62 |
| 1043 | [ ] | GET | `/api/sms/job/{id}/records` | 用户端 | path: id / query: params | - | `src/api/sms.js` | 65 |
| 1044 | [ ] | GET | `/api/sop` | 用户端 | query: params | - | `src/api/sopAgent.js` | 5 |
| 1045 | [ ] | POST | `/api/sop` | 用户端 | body: data | - | `src/api/sopAgent.js` | 9 |
| 1046 | [ ] | GET | `/api/sop/stats` | 用户端 | - | - | `src/api/sopAgent.js` | 13 |
| 1047 | [ ] | GET | `/api/sop/match` | 用户端 | query: params | - | `src/api/sopAgent.js` | 17 |
| 1048 | [ ] | GET | `/api/sop/executions` | 用户端 | query: params | - | `src/api/sopAgent.js` | 21 |
| 1049 | [ ] | GET | `/api/sop/executions/{id}` | 用户端 | path: id | - | `src/api/sopAgent.js` | 25 |
| 1050 | [ ] | POST | `/api/sop/executions/{id}/pause` | 用户端 | path: id | - | `src/api/sopAgent.js` | 29 |
| 1051 | [ ] | POST | `/api/sop/executions/{id}/resume` | 用户端 | path: id | - | `src/api/sopAgent.js` | 33 |
| 1052 | [ ] | POST | `/api/sop/executions/{id}/cancel` | 用户端 | path: id | - | `src/api/sopAgent.js` | 37 |
| 1053 | [ ] | GET | `/api/sop/{id}` | 用户端 | path: id | - | `src/api/sopAgent.js` | 41 |
| 1054 | [ ] | PUT | `/api/sop/{id}` | 用户端 | path: id / body: data | - | `src/api/sopAgent.js` | 45 |
| 1055 | [ ] | DELETE | `/api/sop/{id}` | 用户端 | path: id | - | `src/api/sopAgent.js` | 49 |
| 1056 | [ ] | POST | `/api/sop/{id}/activate` | 用户端 | path: id | - | `src/api/sopAgent.js` | 53 |
| 1057 | [ ] | POST | `/api/sop/{id}/deactivate` | 用户端 | path: id | - | `src/api/sopAgent.js` | 57 |
| 1058 | [ ] | POST | `/api/sop/execute` | 用户端 | body: data | - | `src/api/sopAgent.js` | 61 |
| 1059 | [ ] | POST | `/api/sop/step` | 用户端 | body: data | - | `src/api/sopAgent.js` | 65 |
| 1060 | [ ] | GET | `/api/sop-templates` | 用户端 | query: params | - | `src/api/sopTemplate.js` | 5 |
| 1061 | [ ] | GET | `/api/sop-templates/{id}` | 用户端 | path: id | - | `src/api/sopTemplate.js` | 9 |
| 1062 | [ ] | POST | `/api/sop-templates` | 用户端 | body: data | - | `src/api/sopTemplate.js` | 13 |
| 1063 | [ ] | PUT | `/api/sop-templates/{id}` | 用户端 | path: id / body: data | - | `src/api/sopTemplate.js` | 17 |
| 1064 | [ ] | PATCH | `/api/sop-templates/{id}/toggle` | 用户端 | path: id / body: { enabled } | - | `src/api/sopTemplate.js` | 21 |
| 1065 | [ ] | DELETE | `/api/sop-templates/{id}` | 用户端 | path: id | - | `src/api/sopTemplate.js` | 25 |
| 1066 | [ ] | POST | `/api/sop-templates/match` | 用户端 | body: data | - | `src/api/sopTemplate.js` | 29 |
| 1067 | [ ] | GET | `/api/system/info` | 用户端 | - | - | `src/api/stats.js` | 7 |
| 1068 | [ ] | GET | `/api/supply-chain/config/agents` | 用户端 | - | - | `src/api/supplyChain.js` | 4 |
| 1069 | [ ] | GET | `/api/llm/models` | 用户端 | body: { purpose: 'agent' } | - | `src/api/supplyChain.js` | 8 |
| 1070 | [ ] | POST | `/api/supply-chain/config/agents` | 用户端 | body: payload | - | `src/api/supplyChain.js` | 12 |
| 1071 | [ ] | PUT | `/api/supply-chain/config/agents` | 用户端 | body: payload | - | `src/api/supplyChain.js` | 16 |
| 1072 | [ ] | DELETE | `/api/supply-chain/config/agents/{payload_agent_id}` | 用户端 | path: payload_agent_id / body: undefined; { data: payload } | - | `src/api/supplyChain.js` | 20 |
| 1073 | [ ] | GET | `/api/supply-chain/config/bindings` | 用户端 | - | - | `src/api/supplyChain.js` | 24 |
| 1074 | [ ] | PUT | `/api/supply-chain/config/bindings` | 用户端 | body: payload | - | `src/api/supplyChain.js` | 28 |
| 1075 | [ ] | PUT | `/api/supply-chain/config/account-bindings` | 用户端 | body: payload | - | `src/api/supplyChain.js` | 32 |
| 1076 | [ ] | GET | `/api/supply-chain/config/quality-summary` | 用户端 | - | - | `src/api/supplyChain.js` | 36 |
| 1077 | [ ] | GET | `/api/supply-chain/config/bindings/preview` | 用户端 | body: { channel_account_id: channelAccountId } | - | `src/api/supplyChain.js` | 40 |
| 1078 | [ ] | GET | `/api/supply-chain/match-scopes` | 用户端 | - | - | `src/api/supplyChain.js` | 45 |
| 1079 | [ ] | GET | `/api/supply-chain/match-scopes` | 用户端 | query: params | - | `src/api/supplyChain.js` | 47 |
| 1080 | [ ] | POST | `/api/supply-chain/match-scopes` | 用户端 | body: payload | - | `src/api/supplyChain.js` | 51 |
| 1081 | [ ] | DELETE | `/api/supply-chain/match-scopes/{id}` | 用户端 | path: id / body: undefined; { data: payload } | - | `src/api/supplyChain.js` | 55 |
| 1082 | [ ] | GET | `/api/supply-chain/search` | 用户端 | query: params | - | `src/api/supplyChain.js` | 59 |
| 1083 | [ ] | GET | `/api/supply-chain/customer360` | 用户端 | query: params | - | `src/api/supplyChain.js` | 63 |
| 1084 | [ ] | GET | `/api/supply-chain/customer-tags` | 用户端 | query: params | - | `src/api/supplyChain.js` | 67 |
| 1085 | [ ] | GET | `/api/supply-chain/chat` | 用户端 | query: params | - | `src/api/supplyChain.js` | 71 |
| 1086 | [ ] | GET | `/api/supply-chain/items` | 用户端 | query: params | - | `src/api/supplyChain.js` | 75 |
| 1087 | [ ] | GET | `/api/supply-chain/notifications/{notificationId}/recipients/{recipientId}` | 用户端 | path: notificationId, recipientId | - | `src/api/supplyChain.js` | 79 |
| 1088 | [ ] | POST | `/api/supply-chain/notifications/{notificationId}/read` | 用户端 | path: notificationId / body: payload | - | `src/api/supplyChain.js` | 85 |
| 1089 | [ ] | POST | `/api/supply-chain/notifications/{notificationId}/actions` | 用户端 | path: notificationId / body: payload | - | `src/api/supplyChain.js` | 92 |
| 1090 | [ ] | GET | `/api/supply-chain/lead-marks` | 用户端 | body: { message_ids: ids } | - | `src/api/supplyChain.js` | 100 |
| 1091 | [ ] | POST | `/api/manage/crm/assistant/ask` | 管理端 | body: payload | - | `src/api/supplyChain.js` | 112 |
| 1092 | [ ] | GET | `/api/system/info` | 用户端 | body: config | - | `src/api/system.js` | 6 |
| 1093 | [ ] | GET | `/api/system/config` | 用户端 | - | - | `src/api/system.js` | 9 |
| 1094 | [ ] | POST | `/api/system/config` | 用户端 | body: data | - | `src/api/system.js` | 12 |
| 1095 | [ ] | GET | `/api/system/users` | 用户端 | query: params | - | `src/api/systemUser.js` | 4 |
| 1096 | [ ] | GET | `/api/system/users/{id}` | 用户端 | path: id | - | `src/api/systemUser.js` | 8 |
| 1097 | [ ] | GET | `/api/system/users/stats` | 用户端 | - | - | `src/api/systemUser.js` | 12 |
| 1098 | [ ] | POST | `/api/system/users` | 用户端 | body: data | - | `src/api/systemUser.js` | 16 |
| 1099 | [ ] | PUT | `/api/system/users/{id}` | 用户端 | path: id / body: data | - | `src/api/systemUser.js` | 20 |
| 1100 | [ ] | DELETE | `/api/system/users/{id}` | 用户端 | path: id | - | `src/api/systemUser.js` | 24 |
| 1101 | [ ] | PUT | `/api/system/users/{id}/enabled` | 用户端 | path: id / body: { enabled } | - | `src/api/systemUser.js` | 28 |
| 1102 | [ ] | PUT | `/api/system/users/{id}/password` | 用户端 | path: id / body: { password } | - | `src/api/systemUser.js` | 32 |
| 1103 | [ ] | GET | `/api/auth/notify-settings` | 用户端 | - | - | `src/api/systemUser.js` | 36 |
| 1104 | [ ] | PUT | `/api/auth/notify-settings` | 用户端 | body: data | - | `src/api/systemUser.js` | 40 |
| 1105 | [ ] | GET | `/api/system/users/notify-settings` | 用户端 | - | - | `src/api/systemUser.js` | 44 |
| 1106 | [ ] | PUT | `/api/system/users/notify-settings` | 用户端 | body: data | - | `src/api/systemUser.js` | 48 |
| 1107 | [ ] | GET | `/api/system/users/notify-settings/overview` | 用户端 | - | - | `src/api/systemUser.js` | 52 |
| 1108 | [ ] | GET | `/api/system/users/{id}/notify-settings` | 用户端 | path: id | - | `src/api/systemUser.js` | 56 |
| 1109 | [ ] | PUT | `/api/system/users/{id}/notify-settings` | 用户端 | path: id / body: data | - | `src/api/systemUser.js` | 60 |
| 1110 | [ ] | GET | `/api/system/users/notify-settings/identity-options` | 用户端 | query: query | - | `src/api/systemUser.js` | 75 |
| 1111 | [ ] | GET | `/api/system/users/notify-settings/identity-options` | 用户端 | - | - | `src/api/systemUser.js` | 76 |
| 1112 | [ ] | GET | `/api/auth/notify-settings/identity-options` | 用户端 | - | - | `src/api/systemUser.js` | 80 |
| 1113 | [ ] | GET | `/api/session-tags` | 用户端 | query: params | - | `src/api/tagSegmentation.js` | 5 |
| 1114 | [ ] | PUT | `/api/session-tags/{id}` | 用户端 | path: id / body: body | - | `src/api/tagSegmentation.js` | 12 |
| 1115 | [ ] | POST | `/api/session-tags` | 用户端 | body: data | - | `src/api/tagSegmentation.js` | 16 |
| 1116 | [ ] | DELETE | `/api/session-tags/{id}` | 用户端 | path: id | - | `src/api/tagSegmentation.js` | 20 |
| 1117 | [ ] | GET | `/api/customer-360/tag-rules` | 用户端 | query: params | - | `src/api/tagSegmentation.js` | 24 |
| 1118 | [ ] | POST | `/api/customer-360/tag-rules` | 用户端 | body: data | - | `src/api/tagSegmentation.js` | 28 |
| 1119 | [ ] | PUT | `/api/customer-360/tag-rules/{id}` | 用户端 | path: id / body: data | - | `src/api/tagSegmentation.js` | 32 |
| 1120 | [ ] | DELETE | `/api/customer-360/tag-rules/{id}` | 用户端 | path: id | - | `src/api/tagSegmentation.js` | 36 |
| 1121 | [ ] | GET | `/api/user-segment/layers` | 用户端 | - | - | `src/api/tagSegmentation.js` | 40 |
| 1122 | [ ] | GET | `/api/customer-360/tag-stats` | 用户端 | query: params | - | `src/api/tagSegmentation.js` | 44 |
| 1123 | [ ] | GET | `/api/template-market/list` | 用户端 | query: params / body: config | - | `src/api/templateMarket.js` | 15 |
| 1124 | [ ] | GET | `/api/template-market/categories` | 用户端 | body: undefined; config | - | `src/api/templateMarket.js` | 18 |
| 1125 | [ ] | GET | `/api/template-market/detail/{id}` | 用户端 | path: id | - | `src/api/templateMarket.js` | 22 |
| 1126 | [ ] | POST | `/api/template-market/entries` | 用户端 | body: data | - | `src/api/templateMarket.js` | 28 |
| 1127 | [ ] | GET | `/api/template-market/my/submissions` | 用户端 | body: undefined; config | - | `src/api/templateMarket.js` | 32 |
| 1128 | [ ] | GET | `/api/template-market/my/orders` | 用户端 | body: undefined; config | - | `src/api/templateMarket.js` | 36 |
| 1129 | [ ] | GET | `/api/template-market/my/owned` | 用户端 | body: undefined; config | - | `src/api/templateMarket.js` | 40 |
| 1130 | [ ] | POST | `/api/template-market/entries/{entryId}/order` | 用户端 | path: entryId / body: data \|\| {} | - | `src/api/templateMarket.js` | 44 |
| 1131 | [ ] | POST | `/api/template-market/orders/{orderNo}/cancel` | 用户端 | path: orderNo | - | `src/api/templateMarket.js` | 48 |
| 1132 | [ ] | GET | `/api/template-market/admin/entries` | 用户端 | query: params / body: config | - | `src/api/templateMarket.js` | 53 |
| 1133 | [ ] | POST | `/api/template-market/admin/entries/{entryId}/review` | 用户端 | path: entryId / body: data | - | `src/api/templateMarket.js` | 57 |
| 1134 | [ ] | GET | `/api/template-market/admin/orders` | 用户端 | query: params / body: config | - | `src/api/templateMarket.js` | 60 |
| 1135 | [ ] | POST | `/api/template-market/admin/orders/{orderNo}/mark-paid` | 用户端 | path: orderNo | - | `src/api/templateMarket.js` | 64 |
| 1136 | [ ] | GET | `/api/tenant/info` | 用户端 | - | - | `src/api/tenant.js` | 8 |
| 1137 | [ ] | GET | `/api/admin/tuning/confidence/signals` | 用户端 | query: params | - | `src/api/tuning.js` | 4 |
| 1138 | [ ] | GET | `/api/admin/tuning/confidence/signals/{id}` | 用户端 | path: id | - | `src/api/tuning.js` | 7 |
| 1139 | [ ] | GET | `/api/admin/tuning/confidence/signals/stats` | 用户端 | query: params | - | `src/api/tuning.js` | 10 |
| 1140 | [ ] | GET | `/api/admin/tuning/confidence/calibrations` | 用户端 | query: params | - | `src/api/tuning.js` | 13 |
| 1141 | [ ] | GET | `/api/admin/tuning/confidence/policies` | 用户端 | query: params | - | `src/api/tuning.js` | 16 |
| 1142 | [ ] | PUT | `/api/admin/tuning/confidence/policies` | 用户端 | body: data | - | `src/api/tuning.js` | 19 |
| 1143 | [ ] | GET | `/api/admin/tuning/humanize/scores` | 用户端 | query: params | - | `src/api/tuning.js` | 23 |
| 1144 | [ ] | GET | `/api/admin/tuning/humanize/scores/stats` | 用户端 | query: params | - | `src/api/tuning.js` | 26 |
| 1145 | [ ] | GET | `/api/admin/tuning/humanize/baselines` | 用户端 | query: params | - | `src/api/tuning.js` | 29 |
| 1146 | [ ] | GET | `/api/admin/tuning/humanize/low-quality` | 用户端 | query: params | - | `src/api/tuning.js` | 32 |
| 1147 | [ ] | GET | `/api/admin/tuning/feedback/events` | 用户端 | query: params | - | `src/api/tuning.js` | 36 |
| 1148 | [ ] | GET | `/api/admin/tuning/feedback/events/stats` | 用户端 | query: params | - | `src/api/tuning.js` | 39 |
| 1149 | [ ] | GET | `/api/admin/tuning/feedback/dialogues` | 用户端 | query: params | - | `src/api/tuning.js` | 42 |
| 1150 | [ ] | GET | `/api/admin/tuning/prompt/candidates` | 用户端 | query: params | - | `src/api/tuning.js` | 45 |
| 1151 | [ ] | PUT | `/api/admin/tuning/prompt/candidates/{id}/status` | 用户端 | path: id / body: data | - | `src/api/tuning.js` | 48 |
| 1152 | [ ] | GET | `/api/admin/tuning/bandit/arms` | 用户端 | query: params | - | `src/api/tuning.js` | 51 |
| 1153 | [ ] | GET | `/api/unknown-questions` | 用户端 | query: params | - | `src/api/unknownQuestion.js` | 7 |
| 1154 | [ ] | GET | `/api/unknown-questions/stats` | 用户端 | - | - | `src/api/unknownQuestion.js` | 10 |
| 1155 | [ ] | GET | `/api/unknown-questions/{id}` | 用户端 | path: id | - | `src/api/unknownQuestion.js` | 13 |
| 1156 | [ ] | POST | `/api/unknown-questions/{id}/submit` | 用户端 | path: id | - | `src/api/unknownQuestion.js` | 16 |
| 1157 | [ ] | POST | `/api/unknown-questions/{id}/review` | 用户端 | path: id / body: data | - | `src/api/unknownQuestion.js` | 19 |
| 1158 | [ ] | GET | `/api/unknown-questions/clusters` | 用户端 | query: params | - | `src/api/unknownQuestion.js` | 23 |
| 1159 | [ ] | GET | `/api/unknown-questions/clusters/{id}` | 用户端 | path: id | - | `src/api/unknownQuestion.js` | 26 |
| 1160 | [ ] | POST | `/api/unknown-questions/clusters/{id}/review` | 用户端 | path: id / body: data | - | `src/api/unknownQuestion.js` | 29 |
| 1161 | [ ] | GET | `/api/user-segment/rfm/list` | 用户端 | query: params | - | `src/api/userSegment.js` | 4 |
| 1162 | [ ] | GET | `/api/user-segment/rfm/rule` | 用户端 | - | - | `src/api/userSegment.js` | 7 |
| 1163 | [ ] | GET | `/api/user-segment/rfm/rules` | 用户端 | query: params | - | `src/api/userSegment.js` | 10 |
| 1164 | [ ] | POST | `/api/user-segment/rfm/rule` | 用户端 | body: rule | - | `src/api/userSegment.js` | 13 |
| 1165 | [ ] | PUT | `/api/user-segment/rfm/rule/{ruleId}` | 用户端 | path: ruleId / body: rule | - | `src/api/userSegment.js` | 16 |
| 1166 | [ ] | DELETE | `/api/user-segment/rfm/rule/{ruleId}` | 用户端 | path: ruleId | - | `src/api/userSegment.js` | 19 |
| 1167 | [ ] | GET | `/api/user-segment/rfm/user?user_id={userId}` | 用户端 | path: userId | - | `src/api/userSegment.js` | 22 |
| 1168 | [ ] | GET | `/api/user-segment/rfm/stats` | 用户端 | - | - | `src/api/userSegment.js` | 25 |
| 1169 | [ ] | POST | `/api/user-segment/rfm/calculate` | 用户端 | body: data | - | `src/api/userSegment.js` | 28 |
| 1170 | [ ] | GET | `/api/user-segment/layers` | 用户端 | - | - | `src/api/userSegment.js` | 31 |
| 1171 | [ ] | GET | `/api/user-segments` | 用户端 | query: params | - | `src/api/userSegment.js` | 35 |
| 1172 | [ ] | POST | `/api/user-segments` | 用户端 | body: segment | - | `src/api/userSegment.js` | 38 |
| 1173 | [ ] | GET | `/api/user-segments/rfm` | 用户端 | - | - | `src/api/userSegment.js` | 45 |
| 1174 | [ ] | GET | `/api/user-segments/rfm/stats` | 用户端 | - | - | `src/api/userSegment.js` | 48 |
| 1175 | [ ] | POST | `/api/user-segments` | 用户端 | body: snapshot | - | `src/api/userSegment.js` | 51 |
| 1176 | [ ] | GET | `/api/users` | 用户端 | query: params | - | `src/api/users.js` | 5 |
| 1177 | [ ] | GET | `/api/users/{id}` | 用户端 | path: id | - | `src/api/users.js` | 9 |
| 1178 | [ ] | POST | `/api/users` | 用户端 | body: data | - | `src/api/users.js` | 13 |
| 1179 | [ ] | PUT | `/api/users/{id}` | 用户端 | path: id / body: data | - | `src/api/users.js` | 17 |
| 1180 | [ ] | DELETE | `/api/users/{id}` | 用户端 | path: id | - | `src/api/users.js` | 21 |
| 1181 | [ ] | PUT | `/api/users/{id}/password` | 用户端 | path: id / body: data | - | `src/api/users.js` | 25 |
| 1182 | [ ] | POST | `/api/auth/login` | 公开 | body: data | - | `src/api/users.js` | 29 |
| 1183 | [ ] | POST | `/api/auth/mfa/verify` | 公开 | body: data | - | `src/api/users.js` | 34 |
| 1184 | [ ] | POST | `/api/auth/logout` | 用户端 | - | - | `src/api/users.js` | 40 |
| 1185 | [ ] | GET | `/api/workflows/versions` | 用户端 | body: {} | - | `src/api/workflowOrchestrator.js` | 6 |
| 1186 | [ ] | GET | `/api/workflows/versions` | 用户端 | body: { workflow_id: workflowIdOrParams } | - | `src/api/workflowOrchestrator.js` | 9 |
| 1187 | [ ] | GET | `/api/workflows/versions` | 用户端 | query: params | - | `src/api/workflowOrchestrator.js` | 18 |
| 1188 | [ ] | GET | `/api/workflows/versions/{id}` | 用户端 | path: id / body: undefined; config | - | `src/api/workflowOrchestrator.js` | 22 |
| 1189 | [ ] | POST | `/api/workflows/versions` | 用户端 | body: data | - | `src/api/workflowOrchestrator.js` | 26 |
| 1190 | [ ] | PUT | `/api/workflows/versions/{id}` | 用户端 | path: id / body: data; config | - | `src/api/workflowOrchestrator.js` | 30 |
| 1191 | [ ] | DELETE | `/api/workflows/versions/{id}` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 34 |
| 1192 | [ ] | POST | `/api/workflows/versions/{id}/publish` | 用户端 | path: id / body: body; config | - | `src/api/workflowOrchestrator.js` | 38 |
| 1193 | [ ] | POST | `/api/workflows/versions/{id}/archive` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 42 |
| 1194 | [ ] | POST | `/api/workflows/execute` | 用户端 | body: data | - | `src/api/workflowOrchestrator.js` | 46 |
| 1195 | [ ] | GET | `/api/workflows/executions` | 用户端 | query: params | - | `src/api/workflowOrchestrator.js` | 50 |
| 1196 | [ ] | GET | `/api/workflows/executions/{id}` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 54 |
| 1197 | [ ] | GET | `/api/workflows/executions/{executionId}/nodes` | 用户端 | path: executionId | - | `src/api/workflowOrchestrator.js` | 58 |
| 1198 | [ ] | POST | `/api/workflows/executions/{id}/stop` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 62 |
