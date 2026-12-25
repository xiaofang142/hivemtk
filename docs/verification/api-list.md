# 前端 API 工具输入

来源：`user-web/src/api/`。运行 `python3 scripts/gen_api_list.py` 可重新提取。
此表供现有 curl/标记脚本读取；旧轮响应记录已删除，原有标记不代表本次验证，接口契约以 router、controller 和测试为准。
本清单为历史生成结果；2026-12-25 渠道分组 P2 清理后，旧品牌前端封装（`/api/whatsapp/*`、`/api/community/*` 等）与已退役兼容路由条目仅作历史记录，渠道分组与账号以 `/api/channel-groups*`、`/api/channel-accounts*`、`/api/identify-codes*` 为准。

## 清单

| # | 状态 | 方法 | 路径 | 档位 | 参数 | 响应 | 源文件 | 行 |
|---|---|---|---|---|---|---|---|---|
| 1 | [x] | GET | `/api/ab-experiments` | 用户端 | query: params | - | `src/api/abExperiment.js` | 4 |
| 2 | [x] | GET | `/api/ab-experiments/{id}` | 用户端 | path: id | - | `src/api/abExperiment.js` | 7 |
| 3 | [x] | POST | `/api/ab-experiments` | 用户端 | body: data | - | `src/api/abExperiment.js` | 10 |
| 4 | [x] | PUT | `/api/ab-experiments/{id}` | 用户端 | path: id / body: data | - | `src/api/abExperiment.js` | 13 |
| 5 | [x] | DELETE | `/api/ab-experiments/{id}` | 用户端 | path: id | - | `src/api/abExperiment.js` | 16 |
| 6 | [x] | POST | `/api/ab-experiments/{id}/start` | 用户端 | path: id | - | `src/api/abExperiment.js` | 19 |
| 7 | [x] | POST | `/api/ab-experiments/{id}/pause` | 用户端 | path: id | - | `src/api/abExperiment.js` | 22 |
| 8 | [x] | POST | `/api/ab-experiments/{id}/stop` | 用户端 | path: id | - | `src/api/abExperiment.js` | 25 |
| 9 | [x] | GET | `/api/ab-experiments/{id}/results` | 用户端 | path: id | - | `src/api/abExperiment.js` | 28 |
| 10 | [x] | GET | `/api/ab-experiments/{id}/conversion-events` | 用户端 | path: id | - | `src/api/abExperiment.js` | 31 |
| 11 | [x] | GET | `/api/ab-experiments` | 用户端 | - | - | `src/api/abExperiment.js` | 41 |
| 12 | [x] | GET | `/api/ab-experiments/{id}/stats` | 用户端 | path: id / query: method | - | `src/api/abExperimentPlus.js` | 6 |
| 13 | [x] | GET | `/api/ab-experiments/{id}/diagnostics` | 用户端 | path: id | - | `src/api/abExperimentPlus.js` | 9 |
| 14 | [x] | GET | `/api/ab-experiments/{id}/cuped` | 用户端 | path: id | - | `src/api/abExperimentPlus.js` | 12 |
| 15 | [x] | POST | `/api/ab-experiments/{id}/sequential-test` | 用户端 | path: id / body: { alpha } | - | `src/api/abExperimentPlus.js` | 15 |
| 16 | [x] | POST | `/api/ab-experiments/{id}/bayesian-test` | 用户端 | path: id / body: {} | - | `src/api/abExperimentPlus.js` | 18 |
| 17 | [x] | POST | `/api/agent-kb-bindings` | 用户端 | body: data | - | `src/api/agentKBBinding.js` | 4 |
| 18 | [x] | DELETE | `/api/agent-kb-bindings/{agentId}/{kbId}` | 用户端 | path: agentId, kbId | - | `src/api/agentKBBinding.js` | 8 |
| 19 | [x] | GET | `/api/agent-kb-bindings/by-agent/{agentId}` | 用户端 | path: agentId | - | `src/api/agentKBBinding.js` | 12 |
| 20 | [x] | GET | `/api/agent-kb-bindings/by-kb/{kbId}` | 用户端 | path: kbId | - | `src/api/agentKBBinding.js` | 16 |
| 21 | [x] | PUT | `/api/agent-kb-bindings/by-agent/{agentId}` | 用户端 | path: agentId / body: { kb_ids: kbIds } | - | `src/api/agentKBBinding.js` | 20 |
| 22 | [x] | GET | `/api/ai-agents` | 用户端 | query: params | - | `src/api/aiAgent.js` | 4 |
| 23 | [x] | GET | `/api/ai-agents-enabled` | 用户端 | - | - | `src/api/aiAgent.js` | 8 |
| 24 | [x] | GET | `/api/ai-agents/{id}` | 用户端 | path: id | - | `src/api/aiAgent.js` | 12 |
| 25 | [ ] | GET | `/api/ai-agents/by-code` | 用户端 | body: { agent_code: code } | - | `src/api/aiAgent.js` | 16 |
| 26 | [x] | POST | `/api/ai-agents` | 用户端 | body: data | - | `src/api/aiAgent.js` | 20 |
| 27 | [x] | PUT | `/api/ai-agents/{id}` | 用户端 | path: id / body: data | - | `src/api/aiAgent.js` | 24 |
| 28 | [x] | DELETE | `/api/ai-agents/{id}` | 用户端 | path: id | - | `src/api/aiAgent.js` | 28 |
| 29 | [x] | POST | `/api/ai-agents/{id}/toggle` | 用户端 | path: id / body: { status } | - | `src/api/aiAgent.js` | 32 |
| 30 | [x] | POST | `/api/ai-agents/{id}/test` | 用户端 | path: id / body: data | - | `src/api/aiAgent.js` | 36 |
| 31 | [x] | GET | `/api/ai-agents/{id}/context` | 用户端 | path: id | - | `src/api/aiAgent.js` | 40 |
| 32 | [ ] | GET | `/api/ai-insights/drafts` | 用户端 | query: params | - | `src/api/aiInsightDraft.js` | 8 |
| 33 | [ ] | GET | `/api/ai-insights/drafts/{id}` | 用户端 | path: id | - | `src/api/aiInsightDraft.js` | 11 |
| 34 | [ ] | POST | `/api/ai-insights/drafts` | 用户端 | body: data | - | `src/api/aiInsightDraft.js` | 14 |
| 35 | [ ] | POST | `/api/ai-insights/drafts/generate` | 用户端 | body: data | - | `src/api/aiInsightDraft.js` | 17 |
| 36 | [ ] | POST | `/api/ai-insights/drafts/{id}/confirm` | 用户端 | path: id / body: data | - | `src/api/aiInsightDraft.js` | 20 |
| 37 | [ ] | POST | `/api/ai-insights/drafts/{id}/reject` | 用户端 | path: id / body: data | - | `src/api/aiInsightDraft.js` | 23 |
| 38 | [x] | GET | `/api/ai-productivity/overview` | 用户端 | query: params | - | `src/api/aiProductivity.js` | 5 |
| 39 | [x] | GET | `/api/ai-productivity/trend` | 用户端 | query: params | - | `src/api/aiProductivity.js` | 8 |
| 40 | [x] | GET | `/api/ai-tools` | 用户端 | query: params | - | `src/api/aiTool.js` | 4 |
| 41 | [x] | GET | `/api/ai-tools/{name}` | 用户端 | path: name | - | `src/api/aiTool.js` | 8 |
| 42 | [x] | PUT | `/api/ai-tools/{name}/status` | 用户端 | path: name / body: { is_enabled: enabled } | - | `src/api/aiTool.js` | 12 |
| 43 | [x] | POST | `/api/ai-tools/batch-status` | 用户端 | body: { tools, is_enabled: enabled } | - | `src/api/aiTool.js` | 16 |
| 44 | [x] | GET | `/api/ai-tools/{toolName}/accounts` | 用户端 | path: toolName | - | `src/api/aiTool.js` | 20 |
| 45 | [x] | POST | `/api/ai-tools/{toolName}/accounts` | 用户端 | path: toolName / body: { account_type: accountType, account_id: accountId, is_primary: isPrimary } | - | `src/api/aiTool.js` | 24 |
| 46 | [x] | DELETE | `/api/ai-tools/{toolName}/accounts/{accountType}/{accountId}` | 用户端 | path: toolName, accountType, accountId | - | `src/api/aiTool.js` | 32 |
| 47 | [x] | GET | `/api/approvals/{id}` | 用户端 | path: id | - | `src/api/approval.js` | 19 |
| 48 | [x] | POST | `/api/approvals/{id}/decide` | 用户端 | path: id / body: { verdict, note } | - | `src/api/approval.js` | 28 |
| 49 | [x] | POST | `/api/asset-bundle` | 用户端 | body: data | - | `src/api/assetBundle.js` | 4 |
| 50 | [x] | PUT | `/api/asset-bundle/{id}` | 用户端 | path: id / body: data | - | `src/api/assetBundle.js` | 7 |
| 51 | [x] | GET | `/api/asset-bundle/{id}` | 用户端 | path: id | - | `src/api/assetBundle.js` | 10 |
| 52 | [x] | GET | `/api/asset-bundle/by-aid/{aid}` | 用户端 | path: aid | - | `src/api/assetBundle.js` | 13 |
| 53 | [x] | POST | `/api/asset-bundle/list` | 用户端 | body: data | - | `src/api/assetBundle.js` | 16 |
| 54 | [x] | POST | `/api/asset-bundle/{id}/publish` | 用户端 | path: id | - | `src/api/assetBundle.js` | 19 |
| 55 | [x] | POST | `/api/asset-bundle/{id}/submit-platform` | 用户端 | path: id | - | `src/api/assetBundle.js` | 22 |
| 56 | [ ] | POST | `/api/asset-bundle/{id}/platform-status/refresh` | 用户端 | path: id | - | `src/api/assetBundle.js` | 26 |
| 57 | [ ] | GET | `/api/asset-bundle/{id}/versions?limit={limit}` | 用户端 | path: id, limit | - | `src/api/assetBundle.js` | 30 |
| 58 | [x] | POST | `/api/asset-bundle/{id}/archive` | 用户端 | path: id | - | `src/api/assetBundle.js` | 33 |
| 59 | [x] | DELETE | `/api/asset-bundle/{id}` | 用户端 | path: id | - | `src/api/assetBundle.js` | 36 |
| 60 | [x] | POST | `/api/asset-bundle/weave` | 用户端 | body: data | - | `src/api/assetBundle.js` | 39 |
| 61 | [x] | POST | `/api/asset-bundle/merchant-save` | 用户端 | body: data | - | `src/api/assetBundle.js` | 42 |
| 62 | [x] | POST | `/api/asset-bundle/merchant-parse/{aid}` | 用户端 | path: aid | - | `src/api/assetBundle.js` | 45 |
| 63 | [x] | POST | `/api/asset-bundle/{id}/enable` | 用户端 | path: id | - | `src/api/assetBundle.js` | 48 |
| 64 | [x] | POST | `/api/asset-bundle/{id}/disable` | 用户端 | path: id | - | `src/api/assetBundle.js` | 51 |
| 65 | [x] | POST | `/api/asset-bundle/enabled/list` | 用户端 | - | - | `src/api/assetBundle.js` | 54 |
| 66 | [x] | POST | `/api/upload` | 用户端 | body: fd | - | `src/api/assetBundle.js` | 59 |
| 67 | [x] | GET | `/api/v1/asset-market/list` | 用户端 | query: params | - | `src/api/assetMarket.js` | 4 |
| 68 | [x] | GET | `/api/v1/asset-market/detail/{id}` | 用户端 | path: id | - | `src/api/assetMarket.js` | 7 |
| 69 | [x] | POST | `/api/v1/asset-market/purchase` | 用户端 | body: data | - | `src/api/assetMarket.js` | 10 |
| 70 | [x] | POST | `/api/v1/asset-market/sync` | 用户端 | body: data | - | `src/api/assetMarket.js` | 13 |
| 71 | [x] | GET | `/api/v1/asset-market/credits` | 用户端 | - | - | `src/api/assetMarket.js` | 17 |
| 72 | [x] | POST | `/api/v1/asset-market/report-usage` | 用户端 | body: data | - | `src/api/assetMarket.js` | 20 |
| 73 | [x] | GET | `/api/v1/local-assets` | 用户端 | query: params | - | `src/api/assetMarket.js` | 23 |
| 74 | [x] | GET | `/api/v1/local-assets/{id}` | 用户端 | path: id | - | `src/api/assetMarket.js` | 26 |
| 75 | [x] | POST | `/api/v1/local-assets` | 用户端 | body: data | - | `src/api/assetMarket.js` | 29 |
| 76 | [x] | PUT | `/api/v1/local-assets/{id}` | 用户端 | path: id / body: data | - | `src/api/assetMarket.js` | 32 |
| 77 | [x] | DELETE | `/api/v1/local-assets/{id}` | 用户端 | path: id | - | `src/api/assetMarket.js` | 35 |
| 78 | [x] | PUT | `/api/v1/local-assets/{id}/toggle-active` | 用户端 | path: id / body: { active } | - | `src/api/assetMarket.js` | 38 |
| 79 | [x] | GET | `/api/v1/local-assets/sync-log` | 用户端 | query: params | - | `src/api/assetMarket.js` | 41 |
| 80 | [x] | GET | `/api/backups` | 用户端 | query: params | - | `src/api/backup.js` | 4 |
| 81 | [x] | GET | `/api/backups/{id}` | 用户端 | path: id | - | `src/api/backup.js` | 8 |
| 82 | [x] | POST | `/api/backups` | 用户端 | body: data | - | `src/api/backup.js` | 12 |
| 83 | [x] | DELETE | `/api/backups/{id}` | 用户端 | path: id | - | `src/api/backup.js` | 16 |
| 84 | [x] | POST | `/api/restore` | 用户端 | body: data | - | `src/api/backup.js` | 20 |
| 85 | [x] | GET | `/api/restore/list` | 用户端 | query: params | - | `src/api/backup.js` | 24 |
| 86 | [x] | GET | `/api/restore/last` | 用户端 | - | - | `src/api/backup.js` | 28 |
| 87 | [x] | GET | `/api/bad-cases` | 用户端 | query: params | - | `src/api/badCase.js` | 44 |
| 88 | [x] | GET | `/api/bad-cases/stats` | 用户端 | body: undefined | - | `src/api/badCase.js` | 50 |
| 89 | [x] | GET | `/api/bad-cases/taxonomy` | 用户端 | body: undefined | - | `src/api/badCase.js` | 57 |
| 90 | [x] | GET | `/api/bad-cases/{id}` | 用户端 | path: id | - | `src/api/badCase.js` | 61 |
| 91 | [x] | POST | `/api/bad-cases` | 用户端 | body: input | - | `src/api/badCase.js` | 69 |
| 92 | [x] | POST | `/api/bad-cases/{id}/label` | 用户端 | path: id / body: { label, note } | - | `src/api/badCase.js` | 76 |
| 93 | [x] | POST | `/api/bad-cases/{id}/dismiss` | 用户端 | path: id / body: { reason } | - | `src/api/badCase.js` | 82 |
| 94 | [x] | POST | `/api/bad-cases/export` | 用户端 | body: { labels, limit } | - | `src/api/badCase.js` | 89 |
| 95 | [x] | GET | `/api/clues/list` | 用户端 | query: params | - | `src/api/batchOperation.js` | 86 |
| 96 | [x] | POST | `/api/batch/import` | 用户端 | body: fd | - | `src/api/batchOperation.js` | 116 |
| 97 | [x] | GET | `/api/batch/template` | 用户端 | query: type | - | `src/api/batchOperation.js` | 122 |
| 98 | [x] | POST | `/api/batch/export` | 用户端 | body: new URLSearchParams({ type: data?.type \|\| 'clue', format: data?.format \|\| 'csv', ids: toIdList(data?.ids).join(',') }).toString() | - | `src/api/batchOperation.js` | 131 |
| 99 | [x] | POST | `/api/batch/delete` | 用户端 | body: { ids: toIdList(data?.ids) } | - | `src/api/batchOperation.js` | 147 |
| 100 | [x] | POST | `/api/batch/update` | 用户端 | body: { ids: toIdList(data?.ids), fields: toFieldMap(data?.fields) } | - | `src/api/batchOperation.js` | 172 |
| 101 | [x] | GET | `/api/batch/tools` | 用户端 | - | - | `src/api/batchOperation.js` | 179 |
| 102 | [x] | GET | `/api/batch/histories` | 用户端 | query: params | - | `src/api/batchOperation.js` | 222 |
| 103 | [x] | POST | `/api/batch/histories/{id}/cancel` | 用户端 | path: id | - | `src/api/batchOperation.js` | 225 |
| 104 | [x] | GET | `/api/batch/histories/{id}` | 用户端 | path: id | - | `src/api/batchOperation.js` | 228 |
| 105 | [x] | POST | `/api/batch/preview` | 用户端 | body: { operation_type: tool, data_type: 'clue', ids } | - | `src/api/batchOperation.js` | 238 |
| 106 | [x] | GET | `/api/bridge/extension/package` | 用户端 | body: undefined | - | `src/api/bridgeExtension.js` | 11 |
| 107 | [x] | GET | `/api/browser-automation/tasks` | 用户端 | query: params | - | `src/api/browserAutomation.js` | 6 |
| 108 | [x] | GET | `/api/browser-automation/tasks/{id}` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 9 |
| 109 | [x] | POST | `/api/browser-automation/tasks` | 用户端 | body: data | - | `src/api/browserAutomation.js` | 12 |
| 110 | [x] | PUT | `/api/browser-automation/tasks/{id}` | 用户端 | path: id / body: data | - | `src/api/browserAutomation.js` | 15 |
| 111 | [x] | DELETE | `/api/browser-automation/tasks/{id}` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 18 |
| 112 | [x] | POST | `/api/browser-automation/tasks/{id}/publish` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 21 |
| 113 | [x] | POST | `/api/browser-automation/tasks/{id}/run` | 用户端 | path: id / body: {} | - | `src/api/browserAutomation.js` | 27 |
| 114 | [x] | POST | `/api/browser-automation/tasks/{id}/pause` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 30 |
| 115 | [x] | POST | `/api/browser-automation/tasks/{id}/resume` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 33 |
| 116 | [x] | POST | `/api/browser-automation/tasks/{id}/archive` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 36 |
| 117 | [x] | PUT | `/api/browser-automation/tasks/{id}/dependency` | 用户端 | path: id / body: data | - | `src/api/browserAutomation.js` | 39 |
| 118 | [x] | GET | `/api/browser-automation/sessions` | 用户端 | query: params | - | `src/api/browserAutomation.js` | 44 |
| 119 | [x] | GET | `/api/browser-automation/sessions/{id}` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 47 |
| 120 | [x] | GET | `/api/browser-automation/sessions/{id}/steps` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 50 |
| 121 | [x] | GET | `/api/browser-automation/tasks/{taskId}/sessions` | 用户端 | path: taskId / query: params | - | `src/api/browserAutomation.js` | 54 |
| 122 | [x] | POST | `/api/browser-automation/sessions/{id}/stop` | 用户端 | path: id / body: { reason: reason \|\| '' } | - | `src/api/browserAutomation.js` | 57 |
| 123 | [x] | GET | `/api/browser-automation/sessions/{id}/confirm-gate` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 62 |
| 124 | [x] | POST | `/api/browser-automation/sessions/{id}/confirm` | 用户端 | path: id / body: { payload_hash: hash } | - | `src/api/browserAutomation.js` | 72 |
| 125 | [x] | GET | `/api/browser-automation/sessions/{id}/logs` | 用户端 | path: id / body: direction ? { direction } : undefined | - | `src/api/browserAutomation.js` | 93 |
| 126 | [x] | GET | `/api/browser-automation/sessions/{id}/export` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 97 |
| 127 | [x] | GET | `/api/browser-automation/tasks/{taskId}/receipts` | 用户端 | path: taskId | - | `src/api/browserAutomation.js` | 102 |
| 128 | [x] | GET | `/api/browser-automation/cron` | 用户端 | - | - | `src/api/browserAutomation.js` | 107 |
| 129 | [x] | POST | `/api/browser-automation/cron` | 用户端 | body: data | - | `src/api/browserAutomation.js` | 110 |
| 130 | [x] | PUT | `/api/browser-automation/cron/{id}` | 用户端 | path: id / body: data | - | `src/api/browserAutomation.js` | 113 |
| 131 | [x] | DELETE | `/api/browser-automation/cron/{id}` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 116 |
| 132 | [x] | POST | `/api/browser-automation/cron/{id}/enable` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 119 |
| 133 | [x] | POST | `/api/browser-automation/cron/{id}/disable` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 122 |
| 134 | [x] | GET | `/api/browser-automation/host/status` | 用户端 | - | - | `src/api/browserAutomation.js` | 127 |
| 135 | [x] | POST | `/api/browser-automation/host/token/reset` | 用户端 | - | - | `src/api/browserAutomation.js` | 130 |
| 136 | [x] | GET | `/api/browser-automation/platforms` | 用户端 | - | - | `src/api/browserAutomation.js` | 135 |
| 137 | [x] | GET | `/api/browser-automation/platforms/{id}/locators` | 用户端 | path: id | - | `src/api/browserAutomation.js` | 138 |
| 138 | [x] | GET | `/api/whatsapp/templates` | 用户端 | query: params | - | `src/api/bulkMessaging.js` | 4 |
| 139 | [x] | POST | `/api/whatsapp/templates` | 用户端 | body: data | - | `src/api/bulkMessaging.js` | 8 |
| 140 | [x] | PUT | `/api/whatsapp/templates/{id}` | 用户端 | path: id / body: data | - | `src/api/bulkMessaging.js` | 12 |
| 141 | [x] | DELETE | `/api/whatsapp/templates/{id}` | 用户端 | path: id | - | `src/api/bulkMessaging.js` | 16 |
| 142 | [x] | POST | `/api/whatsapp/group-messaging/send` | 用户端 | body: data | - | `src/api/bulkMessaging.js` | 20 |
| 143 | [x] | GET | `/api/whatsapp/group-messaging/status/{queueId}` | 用户端 | path: queueId | - | `src/api/bulkMessaging.js` | 24 |
| 144 | [x] | GET | `/api/whatsapp/group-messaging/records` | 用户端 | query: params | - | `src/api/bulkMessaging.js` | 28 |
| 145 | [ ] | GET | `/api/business-account-auths` | 用户端 | query: params | - | `src/api/businessAccountAuth.js` | 8 |
| 146 | [ ] | POST | `/api/business-account-auths` | 用户端 | body: data | - | `src/api/businessAccountAuth.js` | 11 |
| 147 | [ ] | DELETE | `/api/business-account-auths/{id}` | 用户端 | path: id | - | `src/api/businessAccountAuth.js` | 14 |
| 148 | [ ] | GET | `/api/v1/capabilities/cells` | 用户端 | body: undefined | - | `src/api/capabilityAdmin.js` | 3 |
| 149 | [ ] | GET | `/api/v1/capabilities/resolve` | 用户端 | query: params | - | `src/api/capabilityAdmin.js` | 4 |
| 150 | [x] | GET | `/api/capabilities` | 用户端 | - | - | `src/api/capabilityDiagnostics.js` | 12 |
| 151 | [ ] | GET | `/api/channels` | 用户端 | query: params | - | `src/api/channelAccount.js` | 7 |
| 152 | [ ] | POST | `/api/channels` | 用户端 | body: data | - | `src/api/channelAccount.js` | 11 |
| 153 | [ ] | PUT | `/api/channels/{id}` | 用户端 | path: id / body: data | - | `src/api/channelAccount.js` | 14 |
| 154 | [ ] | DELETE | `/api/channels/{id}` | 用户端 | path: id | - | `src/api/channelAccount.js` | 17 |
| 155 | [ ] | GET | `/api/channel-accounts` | 用户端 | query: params | - | `src/api/channelAccount.js` | 20 |
| 156 | [ ] | GET | `/api/channel-accounts/options` | 用户端 | query: params | - | `src/api/channelAccount.js` | 23 |
| 157 | [ ] | GET | `/api/channel-accounts/{id}` | 用户端 | path: id | - | `src/api/channelAccount.js` | 26 |
| 158 | [ ] | POST | `/api/channel-accounts` | 用户端 | body: data | - | `src/api/channelAccount.js` | 29 |
| 159 | [ ] | PUT | `/api/channel-accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/channelAccount.js` | 32 |
| 160 | [ ] | DELETE | `/api/channel-accounts/{id}` | 用户端 | path: id | - | `src/api/channelAccount.js` | 35 |
| 161 | [ ] | GET | `/api/manage/lead-mining-agents` | 管理端 | query: params | - | `src/api/channelAccount.js` | 39 |
| 162 | [ ] | GET | `/api/conversation-context` | 用户端 | query: params | - | `src/api/channelAccount.js` | 43 |
| 163 | [x] | GET | `/api/channel-agent-bindings` | 用户端 | query: params | - | `src/api/channelAgentBinding.js` | 4 |
| 164 | [x] | GET | `/api/channel-agent-bindings/by-agent/{agentId}` | 用户端 | path: agentId | - | `src/api/channelAgentBinding.js` | 8 |
| 165 | [x] | POST | `/api/channel-agent-bindings` | 用户端 | body: data | - | `src/api/channelAgentBinding.js` | 12 |
| 166 | [x] | PUT | `/api/channel-agent-bindings/{id}` | 用户端 | path: id / body: data | - | `src/api/channelAgentBinding.js` | 16 |
| 167 | [x] | DELETE | `/api/channel-agent-bindings/{id}` | 用户端 | path: id | - | `src/api/channelAgentBinding.js` | 20 |
| 168 | [ ] | GET | `/api/channels/catalog` | 用户端 | - | - | `src/api/channelCatalog.js` | 8 |
| 169 | [ ] | PUT | `/api/channels/{id}/tenant-enabled` | 用户端 | path: id / body: { enabled } | - | `src/api/channelCatalog.js` | 12 |
| 170 | [ ] | GET | `/api/channel-accounts/managed` | 用户端 | query: params | - | `src/api/channelCatalog.js` | 16 |
| 171 | [ ] | PUT | `/api/channel-accounts/{id}/managed` | 用户端 | path: id / body: data | - | `src/api/channelCatalog.js` | 19 |
| 172 | [ ] | PUT | `/api/channel-accounts/{id}/status` | 用户端 | path: id / body: { status } | - | `src/api/channelCatalog.js` | 22 |
| 173 | [ ] | GET | `/api/identify-codes` | 用户端 | query: params | - | `src/api/channelIdentifyCode.js` | 7 |
| 174 | [ ] | POST | `/api/identify-codes/{channelId}/rotate-for-account` | 用户端 | path: channelId / body: { account_id: accountId } | - | `src/api/channelIdentifyCode.js` | 11 |
| 175 | [x] | GET | `/api/chat-channels` | 用户端 | query: params | - | `src/api/chatChannel.js` | 4 |
| 176 | [x] | GET | `/api/chat-channels/{channelId}` | 用户端 | path: channelId | - | `src/api/chatChannel.js` | 8 |
| 177 | [x] | POST | `/api/chat-channels` | 用户端 | body: data | - | `src/api/chatChannel.js` | 12 |
| 178 | [x] | PUT | `/api/chat-channels/{channelId}` | 用户端 | path: channelId / body: data | - | `src/api/chatChannel.js` | 16 |
| 179 | [x] | DELETE | `/api/chat-channels/{channelId}` | 用户端 | path: channelId | - | `src/api/chatChannel.js` | 20 |
| 180 | [x] | POST | `/api/chat-channels/{channelId}/rotate-key` | 用户端 | path: channelId | - | `src/api/chatChannel.js` | 24 |
| 181 | [x] | POST | `/api/chat-channels/{channelId}/reset-secret` | 用户端 | path: channelId | - | `src/api/chatChannel.js` | 28 |
| 182 | [x] | GET | `/api/churn/prediction` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 4 |
| 183 | [x] | GET | `/api/churn-prediction` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 7 |
| 184 | [x] | GET | `/api/churn-prediction/users` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 10 |
| 185 | [x] | GET | `/api/churn-prediction/warnings` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 13 |
| 186 | [x] | GET | `/api/churn/unhandled-warnings` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 16 |
| 187 | [x] | POST | `/api/churn/warnings/{id}/handle` | 用户端 | path: id / body: data | - | `src/api/churnPrediction.js` | 19 |
| 188 | [x] | GET | `/api/churn-prediction/model-config` | 用户端 | - | - | `src/api/churnPrediction.js` | 22 |
| 189 | [x] | POST | `/api/churn-prediction/model-config` | 用户端 | body: data | - | `src/api/churnPrediction.js` | 25 |
| 190 | [x] | GET | `/api/churn-prediction/statistics` | 用户端 | query: params | - | `src/api/churnPrediction.js` | 28 |
| 191 | [x] | GET | `/api/churn/risk-distribution` | 用户端 | - | - | `src/api/churnPrediction.js` | 31 |
| 192 | [x] | POST | `/api/churn/warnings/intervene` | 用户端 | body: data | - | `src/api/churnPrediction.js` | 38 |
| 193 | [x] | POST | `/api/user-segment/rfm/calculate` | 用户端 | body: data | - | `src/api/churnPrediction.js` | 50 |
| 194 | [x] | DELETE | `/api/clues/delete/{id}` | 用户端 | path: id | - | `src/api/clue.js` | 5 |
| 195 | [x] | GET | `/api/clues/list?{q}` | 用户端 | path: q | - | `src/api/clue.js` | 12 |
| 196 | [x] | GET | `/api/clues/statistics` | 用户端 | - | - | `src/api/clue.js` | 15 |
| 197 | [ ] | GET | `/api/clues/statistics/range?{q}` | 用户端 | path: q | - | `src/api/clue.js` | 23 |
| 198 | [x] | POST | `/api/clues/import` | 用户端 | body: data | - | `src/api/clue.js` | 26 |
| 199 | [ ] | PUT | `/api/clues/{id}` | 用户端 | path: id / body: data | - | `src/api/clue.js` | 30 |
| 200 | [x] | GET | `/api/system/stats` | 用户端 | - | - | `src/api/cockpit.js` | 4 |
| 201 | [x] | GET | `/api/monitor/health` | 用户端 | - | - | `src/api/cockpit.js` | 8 |
| 202 | [x] | GET | `/api/monitor/node-health` | 用户端 | - | - | `src/api/cockpit.js` | 12 |
| 203 | [x] | GET | `/api/monitor/anomalies` | 用户端 | body: { limit } | - | `src/api/cockpit.js` | 16 |
| 204 | [x] | GET | `/api/ai/sales-cockpit` | 用户端 | - | - | `src/api/cockpit.js` | 24 |
| 205 | [ ] | GET | `/api/v1/commerce/profiles` | 用户端 | - | - | `src/api/commerce.js` | 6 |
| 206 | [ ] | GET | `/api/v1/commerce/orders` | 用户端 | query: params | - | `src/api/commerce.js` | 7 |
| 207 | [ ] | GET | `/api/v1/commerce/operations` | 用户端 | query: params | - | `src/api/commerce.js` | 8 |
| 208 | [ ] | POST | `/api/v1/commerce/operations` | 用户端 | body: data | - | `src/api/commerce.js` | 10 |
| 209 | [ ] | POST | `/api/v1/commerce/operations/{id}/preflight` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 11 |
| 210 | [ ] | POST | `/api/v1/commerce/operations/{id}/approve` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 12 |
| 211 | [ ] | POST | `/api/v1/commerce/operations/{id}/submit` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 13 |
| 212 | [ ] | POST | `/api/v1/commerce/operations/{id}/observe` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 14 |
| 213 | [ ] | POST | `/api/v1/commerce/operations/{id}/cancel` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 15 |
| 214 | [ ] | POST | `/api/v1/commerce/operations/{id}/claim` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 16 |
| 215 | [ ] | POST | `/api/v1/commerce/operations/{id}/evidence` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 17 |
| 216 | [ ] | POST | `/api/v1/commerce/operations/{id}/review` | 用户端 | path: id / body: data | - | `src/api/commerce.js` | 18 |
| 217 | [ ] | PUT | `/api/v1/commerce/policy` | 用户端 | body: data | - | `src/api/commerce.js` | 19 |
| 218 | [ ] | PUT | `/api/v1/commerce/members` | 用户端 | body: data | - | `src/api/commerce.js` | 20 |
| 219 | [x] | GET | `/api/community/groups` | 用户端 | query: params | - | `src/api/community.js` | 5 |
| 220 | [x] | POST | `/api/community/groups` | 用户端 | body: data | - | `src/api/community.js` | 9 |
| 221 | [x] | GET | `/api/community/groups/{id}` | 用户端 | path: id | - | `src/api/community.js` | 13 |
| 222 | [x] | PUT | `/api/community/groups/{id}` | 用户端 | path: id / body: data | - | `src/api/community.js` | 17 |
| 223 | [x] | DELETE | `/api/community/groups/{id}` | 用户端 | path: id | - | `src/api/community.js` | 21 |
| 224 | [x] | GET | `/api/community/members` | 用户端 | query: params | - | `src/api/community.js` | 25 |
| 225 | [x] | GET | `/api/community/messages` | 用户端 | query: params | - | `src/api/community.js` | 29 |
| 226 | [x] | GET | `/api/community/stats` | 用户端 | query: params | - | `src/api/community.js` | 33 |
| 227 | [x] | POST | `/api/community/import` | 用户端 | body: data | - | `src/api/community.js` | 37 |
| 228 | [x] | POST | `/api/community/export` | 用户端 | body: data | - | `src/api/community.js` | 41 |
| 229 | [ ] | GET | `/api/companies` | 用户端 | query: params | - | `src/api/company.js` | 8 |
| 230 | [ ] | GET | `/api/companies/{id}` | 用户端 | path: id | - | `src/api/company.js` | 11 |
| 231 | [ ] | POST | `/api/companies` | 用户端 | body: data | - | `src/api/company.js` | 14 |
| 232 | [ ] | PUT | `/api/companies/{id}` | 用户端 | path: id / body: data | - | `src/api/company.js` | 17 |
| 233 | [ ] | DELETE | `/api/companies/{id}` | 用户端 | path: id | - | `src/api/company.js` | 20 |
| 234 | [ ] | GET | `/api/companies/{companyId}/relations` | 用户端 | path: companyId | - | `src/api/company.js` | 23 |
| 235 | [ ] | GET | `/api/customers/{customerId}/company-relations` | 用户端 | path: customerId | - | `src/api/company.js` | 26 |
| 236 | [ ] | POST | `/api/customers/{customerId}/company-relations` | 用户端 | path: customerId / body: data | - | `src/api/company.js` | 29 |
| 237 | [x] | GET | `/api/manage/config-params` | 管理端 | query: group, include_deprecated | - | `src/api/configParams.js` | 8 |
| 238 | [x] | GET | `/api/manage/config-params/groups` | 管理端 | - | - | `src/api/configParams.js` | 17 |
| 239 | [x] | GET | `/api/manage/config-params/audit-logs` | 管理端 | query: limit | - | `src/api/configParams.js` | 21 |
| 240 | [x] | PUT | `/api/manage/config-params/{group}/{key}` | 管理端 | path: group, key / body: { value } | - | `src/api/configParams.js` | 25 |
| 241 | [x] | POST | `/api/manage/config-params/{group}/{key}/reset` | 管理端 | path: group, key | - | `src/api/configParams.js` | 29 |
| 242 | [x] | POST | `/api/manage/config-params/{group}/reset` | 管理端 | path: group | - | `src/api/configParams.js` | 33 |
| 243 | [x] | PUT | `/api/manage/platform-host` | 管理端 | body: { address } | - | `src/api/configParams.js` | 47 |
| 244 | [x] | POST | `/api/manage/platform-host/connectivity` | 管理端 | body: { address: address \|\| '' } | - | `src/api/configParams.js` | 56 |
| 245 | [x] | GET | `/api/contacts/{customerId}/consents` | 用户端 | path: customerId / query: params | - | `src/api/contactConsent.js` | 12 |
| 246 | [x] | POST | `/api/contacts/{customerId}/consents` | 用户端 | path: customerId / body: data | - | `src/api/contactConsent.js` | 16 |
| 247 | [x] | GET | `/api/contacts/{customerId}/preferences` | 用户端 | path: customerId | - | `src/api/contactConsent.js` | 20 |
| 248 | [x] | PUT | `/api/contacts/{customerId}/preferences` | 用户端 | path: customerId / body: data | - | `src/api/contactConsent.js` | 24 |
| 249 | [x] | GET | `/api/conversion-funnels` | 用户端 | query: params | - | `src/api/conversionFunnel.js` | 5 |
| 250 | [x] | GET | `/api/conversion-funnels/stage` | 用户端 | query: stage | - | `src/api/conversionFunnel.js` | 8 |
| 251 | [ ] | GET | `/api/manage/crm/customers` | 管理端 | query: params | - | `src/api/crm.js` | 8 |
| 252 | [ ] | GET | `/api/manage/crm/customers/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 11 |
| 253 | [ ] | POST | `/api/manage/crm/customers` | 管理端 | body: data | - | `src/api/crm.js` | 14 |
| 254 | [ ] | PUT | `/api/manage/crm/customers/{id}` | 管理端 | path: id / body: data | - | `src/api/crm.js` | 17 |
| 255 | [ ] | DELETE | `/api/manage/crm/customers/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 20 |
| 256 | [ ] | POST | `/api/manage/crm/dedupe/scan` | 管理端 | body: data | - | `src/api/crm.js` | 23 |
| 257 | [ ] | POST | `/api/manage/crm/merge` | 管理端 | body: data | - | `src/api/crm.js` | 26 |
| 258 | [ ] | GET | `/api/manage/crm/merge/audit` | 管理端 | body: { customer_id: customerId } | - | `src/api/crm.js` | 29 |
| 259 | [ ] | POST | `/api/manage/crm/import` | 管理端 | body: data | - | `src/api/crm.js` | 32 |
| 260 | [ ] | GET | `/api/manage/crm/export` | 管理端 | query: params / body: config | - | `src/api/crm.js` | 38 |
| 261 | [ ] | GET | `/api/manage/crm/360/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 41 |
| 262 | [ ] | GET | `/api/manage/crm/cross-industry` | 管理端 | query: params | - | `src/api/crm.js` | 44 |
| 263 | [ ] | POST | `/api/manage/crm/ai/analyze` | 管理端 | body: data | - | `src/api/crm.js` | 47 |
| 264 | [ ] | GET | `/api/manage/crm/contacts` | 管理端 | query: params | - | `src/api/crm.js` | 50 |
| 265 | [ ] | POST | `/api/manage/crm/contacts` | 管理端 | body: data | - | `src/api/crm.js` | 53 |
| 266 | [ ] | PUT | `/api/manage/crm/contacts/{id}` | 管理端 | path: id / body: data | - | `src/api/crm.js` | 56 |
| 267 | [ ] | DELETE | `/api/manage/crm/contacts/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 59 |
| 268 | [ ] | GET | `/api/manage/crm/suppliers` | 管理端 | query: params | - | `src/api/crm.js` | 62 |
| 269 | [ ] | POST | `/api/manage/crm/suppliers` | 管理端 | body: data | - | `src/api/crm.js` | 65 |
| 270 | [ ] | PUT | `/api/manage/crm/suppliers/{id}` | 管理端 | path: id / body: data | - | `src/api/crm.js` | 68 |
| 271 | [ ] | DELETE | `/api/manage/crm/suppliers/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 71 |
| 272 | [ ] | GET | `/api/manage/crm/service-providers` | 管理端 | query: params | - | `src/api/crm.js` | 74 |
| 273 | [ ] | POST | `/api/manage/crm/service-providers` | 管理端 | body: data | - | `src/api/crm.js` | 77 |
| 274 | [ ] | PUT | `/api/manage/crm/service-providers/{id}` | 管理端 | path: id / body: data | - | `src/api/crm.js` | 80 |
| 275 | [ ] | DELETE | `/api/manage/crm/service-providers/{id}` | 管理端 | path: id | - | `src/api/crm.js` | 83 |
| 276 | [ ] | POST | `/api/manage/crm/clue/archive` | 管理端 | body: data | - | `src/api/crm.js` | 86 |
| 277 | [ ] | GET | `/api/cross-account-search/customers` | 用户端 | query: params | - | `src/api/crossAccountSearch.js` | 7 |
| 278 | [x] | POST | `/api/customer-sessions/{sessionId}/csat` | 用户端 | path: sessionId / body: data | - | `src/api/csat.js` | 4 |
| 279 | [x] | GET | `/api/csat/stats` | 用户端 | query: params | - | `src/api/csat.js` | 7 |
| 280 | [x] | GET | `/api/csat/trend` | 用户端 | query: params | - | `src/api/csat.js` | 10 |
| 281 | [x] | GET | `/api/csat/negative` | 用户端 | query: params | - | `src/api/csat.js` | 13 |
| 282 | [x] | POST | `/api/customer-sessions/{sessionId}/csat/trigger` | 用户端 | path: sessionId / body: {} | - | `src/api/csat.js` | 16 |
| 283 | [x] | GET | `/api/csat/template` | 用户端 | - | - | `src/api/csat.js` | 18 |
| 284 | [x] | PUT | `/api/csat/template` | 用户端 | body: data | - | `src/api/csat.js` | 19 |
| 285 | [x] | GET | `/api/custom-tools` | 用户端 | - | - | `src/api/customIntegration.js` | 6 |
| 286 | [x] | POST | `/api/custom-tools/import` | 用户端 | body: payload | - | `src/api/customIntegration.js` | 10 |
| 287 | [x] | DELETE | `/api/custom-tools/{id}` | 用户端 | path: id | - | `src/api/customIntegration.js` | 14 |
| 288 | [x] | GET | `/api/mcp-servers` | 用户端 | - | - | `src/api/customIntegration.js` | 18 |
| 289 | [x] | POST | `/api/mcp-servers` | 用户端 | body: payload | - | `src/api/customIntegration.js` | 22 |
| 290 | [x] | DELETE | `/api/mcp-servers/{id}` | 用户端 | path: id | - | `src/api/customIntegration.js` | 26 |
| 291 | [x] | PUT | `/api/mcp-servers/{id}/enabled` | 用户端 | path: id / body: { enabled } | - | `src/api/customIntegration.js` | 30 |
| 292 | [x] | GET | `/api/mcp-servers/{id}/test` | 用户端 | path: id | - | `src/api/customIntegration.js` | 34 |
| 293 | [x] | GET | `/api/custom-reports` | 用户端 | query: params | - | `src/api/customReport.js` | 4 |
| 294 | [x] | GET | `/api/custom-reports/{id}` | 用户端 | path: id | - | `src/api/customReport.js` | 7 |
| 295 | [x] | POST | `/api/custom-reports` | 用户端 | body: data | - | `src/api/customReport.js` | 10 |
| 296 | [x] | PUT | `/api/custom-reports/{id}` | 用户端 | path: id / body: data | - | `src/api/customReport.js` | 13 |
| 297 | [x] | DELETE | `/api/custom-reports/{id}` | 用户端 | path: id | - | `src/api/customReport.js` | 16 |
| 298 | [x] | GET | `/api/custom-reports/templates` | 用户端 | - | - | `src/api/customReport.js` | 19 |
| 299 | [x] | POST | `/api/custom-reports/templates/{id}/use` | 用户端 | path: id | - | `src/api/customReport.js` | 22 |
| 300 | [x] | GET | `/api/custom-reports/{id}/data` | 用户端 | path: id / query: params | - | `src/api/customReport.js` | 25 |
| 301 | [x] | GET | `/api/custom-reports/{id}/data?format=export` | 用户端 | path: id | - | `src/api/customReport.js` | 41 |
| 302 | [x] | GET | `/api/custom-reports/{id}/data?format=run` | 用户端 | path: id | - | `src/api/customReport.js` | 44 |
| 303 | [x] | GET | `/api/customer-360/basic?user_id={id}` | 用户端 | path: id / body: undefined; { signal } | - | `src/api/customer360.js` | 4 |
| 304 | [x] | GET | `/api/customer-360/events` | 用户端 | query: params / body: { signal } | - | `src/api/customer360.js` | 7 |
| 305 | [x] | GET | `/api/customer-360/sessions` | 用户端 | query: params / body: { signal } | - | `src/api/customer360.js` | 10 |
| 306 | [x] | GET | `/api/customer-360/tags?user_id={id}` | 用户端 | path: id / body: undefined; { signal } | - | `src/api/customer360.js` | 13 |
| 307 | [x] | GET | `/api/customer-360/messages` | 用户端 | query: params / body: { signal } | - | `src/api/customer360.js` | 23 |
| 308 | [x] | GET | `/api/customer-360/orders` | 用户端 | query: params / body: { signal } | - | `src/api/customer360.js` | 27 |
| 309 | [x] | GET | `/api/customer-360/list` | 用户端 | query: params | - | `src/api/customer360.js` | 53 |
| 310 | [x] | GET | `/api/customer-360/basic?user_id={id}` | 用户端 | path: id | - | `src/api/customer360.js` | 56 |
| 311 | [x] | GET | `/api/customer-360/tags?user_id={id}` | 用户端 | path: id | - | `src/api/customer360.js` | 76 |
| 312 | [x] | PUT | `/api/customer-360/tags?user_id={id}` | 用户端 | path: id / body: { tags } | - | `src/api/customer360.js` | 85 |
| 313 | [x] | PUT | `/api/customer-360/tags?user_id={id}` | 用户端 | path: id / body: { tags } | - | `src/api/customer360.js` | 90 |
| 314 | [x] | POST | `/api/events/track` | 用户端 | body: data | - | `src/api/customerEvent.js` | 4 |
| 315 | [x] | POST | `/api/events/pageview` | 用户端 | body: data | - | `src/api/customerEvent.js` | 7 |
| 316 | [x] | POST | `/api/events/click` | 用户端 | body: data | - | `src/api/customerEvent.js` | 10 |
| 317 | [x] | POST | `/api/events/purchase` | 用户端 | body: data | - | `src/api/customerEvent.js` | 13 |
| 318 | [x] | POST | `/api/events/signup` | 用户端 | body: data | - | `src/api/customerEvent.js` | 16 |
| 319 | [x] | POST | `/api/events/login` | 用户端 | body: data | - | `src/api/customerEvent.js` | 19 |
| 320 | [x] | POST | `/api/events/add-to-cart` | 用户端 | body: data | - | `src/api/customerEvent.js` | 22 |
| 321 | [x] | GET | `/api/events/customer/{customerId}` | 用户端 | path: customerId / query: params | - | `src/api/customerEvent.js` | 25 |
| 322 | [x] | GET | `/api/events/stats` | 用户端 | query: params | - | `src/api/customerEvent.js` | 28 |
| 323 | [x] | DELETE | `/api/events/customer/{id}` | 用户端 | path: id | - | `src/api/customerEvent.js` | 40 |
| 324 | [x] | GET | `/api/customer-events/list` | 用户端 | query: params | - | `src/api/customerEvent.js` | 44 |
| 325 | [ ] | GET | `/api/customer-import-jobs` | 用户端 | query: params | - | `src/api/customerImportJob.js` | 8 |
| 326 | [ ] | GET | `/api/customer-import-jobs/{id}` | 用户端 | path: id | - | `src/api/customerImportJob.js` | 11 |
| 327 | [ ] | GET | `/api/customer-import-jobs/template` | 用户端 | body: { entity_type: entityType } | - | `src/api/customerImportJob.js` | 14 |
| 328 | [ ] | UPLOAD | `/api/customer-import-jobs/precheck` | 用户端 | body: formData | - | `src/api/customerImportJob.js` | 17 |
| 329 | [ ] | POST | `/api/customer-import-jobs/{id}/execute` | 用户端 | path: id | - | `src/api/customerImportJob.js` | 20 |
| 330 | [ ] | GET | `/api/customer-import-jobs/{id}/errors` | 用户端 | path: id | - | `src/api/customerImportJob.js` | 23 |
| 331 | [ ] | GET | `/api/customer-import-jobs/{id}/errors/download` | 用户端 | path: id / body: {} | - | `src/api/customerImportJob.js` | 26 |
| 332 | [ ] | POST | `/api/customer-import-jobs` | 用户端 | body: data | - | `src/api/customerImportJob.js` | 29 |
| 333 | [x] | GET | `/api/customer-journey/overview` | 用户端 | - | - | `src/api/customerJourney.js` | 4 |
| 334 | [x] | GET | `/api/customer-journey/overview?customer_id={customerId}` | 用户端 | path: customerId | - | `src/api/customerJourney.js` | 8 |
| 335 | [x] | GET | `/api/customer-journey/stages` | 用户端 | - | - | `src/api/customerJourney.js` | 12 |
| 336 | [x] | GET | `/api/customer-journey/by-stage?stage={stage}` | 用户端 | path: stage | - | `src/api/customerJourney.js` | 16 |
| 337 | [x] | POST | `/api/customer-journey/transition` | 用户端 | body: data | - | `src/api/customerJourney.js` | 20 |
| 338 | [x] | POST | `/api/customer-journey/touch` | 用户端 | body: data | - | `src/api/customerJourney.js` | 24 |
| 339 | [x] | POST | `/api/agents` | 用户端 | body: data | - | `src/api/customerService.js` | 4 |
| 340 | [x] | GET | `/api/agents/{id}` | 用户端 | path: id | - | `src/api/customerService.js` | 7 |
| 341 | [x] | GET | `/api/agents/online` | 用户端 | - | - | `src/api/customerService.js` | 10 |
| 342 | [x] | GET | `/api/agents/all` | 用户端 | - | - | `src/api/customerService.js` | 13 |
| 343 | [x] | PUT | `/api/agents/{id}/status` | 用户端 | path: id / body: data | - | `src/api/customerService.js` | 16 |
| 344 | [x] | POST | `/api/agents/{id}/online` | 用户端 | path: id | - | `src/api/customerService.js` | 19 |
| 345 | [x] | POST | `/api/agents/{id}/offline` | 用户端 | path: id | - | `src/api/customerService.js` | 22 |
| 346 | [x] | GET | `/api/agents/{id}/sessions` | 用户端 | path: id | - | `src/api/customerService.js` | 25 |
| 347 | [x] | GET | `/api/agents/me` | 用户端 | - | - | `src/api/customerService.js` | 28 |
| 348 | [x] | GET | `/api/quick-replies` | 用户端 | query: params | - | `src/api/customerService.js` | 32 |
| 349 | [x] | GET | `/api/quick-replies/categories` | 用户端 | - | - | `src/api/customerService.js` | 35 |
| 350 | [x] | POST | `/api/quick-replies` | 用户端 | body: data | - | `src/api/customerService.js` | 38 |
| 351 | [x] | PUT | `/api/quick-replies/{id}` | 用户端 | path: id / body: data | - | `src/api/customerService.js` | 41 |
| 352 | [x] | DELETE | `/api/quick-replies/{id}` | 用户端 | path: id | - | `src/api/customerService.js` | 44 |
| 353 | [x] | GET | `/api/session-tags` | 用户端 | - | - | `src/api/customerService.js` | 48 |
| 354 | [x] | POST | `/api/session-tags` | 用户端 | body: data | - | `src/api/customerService.js` | 51 |
| 355 | [x] | PUT | `/api/session-tags/{id}` | 用户端 | path: id / body: data | - | `src/api/customerService.js` | 54 |
| 356 | [x] | DELETE | `/api/session-tags/{id}` | 用户端 | path: id | - | `src/api/customerService.js` | 57 |
| 357 | [x] | GET | `/api/ai-suggestions/{sessionId}` | 用户端 | path: sessionId | - | `src/api/customerService.js` | 61 |
| 358 | [x] | POST | `/api/ai-suggestions/{id}/use` | 用户端 | path: id | - | `src/api/customerService.js` | 64 |
| 359 | [x] | POST | `/api/customer-sessions/{sessionId}/tags` | 用户端 | path: sessionId / body: data | - | `src/api/customerService.js` | 68 |
| 360 | [x] | GET | `/api/customer-sessions` | 用户端 | query: params | - | `src/api/customerSession.js` | 4 |
| 361 | [x] | GET | `/api/customer-sessions/{id}/messages` | 用户端 | path: id / query: params | - | `src/api/customerSession.js` | 7 |
| 362 | [x] | POST | `/api/customer-sessions/{data_sessionId}/messages` | 用户端 | path: data_sessionId / body: { content: data.content, sender_type: data.sender_type \|\| 'agent', sender_name: data.sender_name \|\| '客服', sender_id: String(data.sender_id \|\| '') } | - | `src/api/customerSession.js` | 10 |
| 363 | [x] | POST | `/api/customer-sessions` | 用户端 | body: data | - | `src/api/customerSession.js` | 18 |
| 364 | [x] | POST | `/api/customer-sessions/{id}/close` | 用户端 | path: id | - | `src/api/customerSession.js` | 21 |
| 365 | [x] | POST | `/api/customer-sessions/{id}/transfer` | 用户端 | path: id / body: data | - | `src/api/customerSession.js` | 24 |
| 366 | [x] | POST | `/api/customer-sessions/{id}/takeover` | 用户端 | path: id / body: { reason } | - | `src/api/customerSession.js` | 28 |
| 367 | [x] | POST | `/api/customer-sessions/{id}/release` | 用户端 | path: id | - | `src/api/customerSession.js` | 32 |
| 368 | [x] | POST | `/api/customer-sessions/{id}/switch-handler` | 用户端 | path: id / body: { handler_type: handlerType, reason } | - | `src/api/customerSession.js` | 36 |
| 369 | [x] | POST | `/api/customer-sessions/{id}/blacklist` | 用户端 | path: id / body: { reason, ttl_hours: ttlHours } | - | `src/api/customerSession.js` | 40 |
| 370 | [x] | POST | `/api/customer-sessions/blacklist/remove` | 用户端 | body: { user_id: userId, platform } | - | `src/api/customerSession.js` | 44 |
| 371 | [x] | GET | `/api/customer-sessions/blacklist/check` | 用户端 | query: user_id, platform | - | `src/api/customerSession.js` | 48 |
| 372 | [x] | GET | `/api/customer-sessions/blacklist` | 用户端 | query: params | - | `src/api/customerSession.js` | 52 |
| 373 | [x] | GET | `/api/customer-360?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 56 |
| 374 | [x] | GET | `/api/customer-360/basic?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 59 |
| 375 | [x] | GET | `/api/customer-360/stats?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 62 |
| 376 | [x] | GET | `/api/customer-360/sessions?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 65 |
| 377 | [x] | GET | `/api/customer-360/tags?user_id={id}` | 用户端 | path: id | - | `src/api/customerSession.js` | 68 |
| 378 | [x] | GET | `/api/dashboards` | 用户端 | query: params | - | `src/api/dashboardScreen.js` | 4 |
| 379 | [x] | GET | `/api/dashboards/{id}` | 用户端 | path: id | - | `src/api/dashboardScreen.js` | 7 |
| 380 | [x] | POST | `/api/dashboards` | 用户端 | body: data | - | `src/api/dashboardScreen.js` | 10 |
| 381 | [x] | PUT | `/api/dashboards/{id}` | 用户端 | path: id / body: data | - | `src/api/dashboardScreen.js` | 13 |
| 382 | [x] | DELETE | `/api/dashboards/{id}` | 用户端 | path: id | - | `src/api/dashboardScreen.js` | 16 |
| 383 | [x] | GET | `/api/dashboards/public/{code}` | 用户端 | path: code | - | `src/api/dashboardScreen.js` | 19 |
| 384 | [x] | GET | `/api/dashboards/data` | 用户端 | - | - | `src/api/dashboardScreen.js` | 23 |
| 385 | [x] | GET | `/api/dashboards/activities` | 用户端 | - | - | `src/api/dashboardScreen.js` | 26 |
| 386 | [x] | GET | `/api/dashboards/data` | 用户端 | - | - | `src/api/dashboardScreen.js` | 29 |
| 387 | [x] | GET | `/api/dashboards/data` | 用户端 | query: params | - | `src/api/dashboardScreen.js` | 32 |
| 388 | [x] | GET | `/api/dashboards/data` | 用户端 | - | - | `src/api/dashboardScreen.js` | 35 |
| 389 | [x] | GET | `/api/dashboards/data` | 用户端 | - | - | `src/api/dashboardScreen.js` | 38 |
| 390 | [x] | POST | `/api/memory/messages` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 5 |
| 391 | [x] | GET | `/api/memory/short` | 用户端 | query: params | - | `src/api/dialogueMemory.js` | 9 |
| 392 | [x] | GET | `/api/memory/long` | 用户端 | query: params | - | `src/api/dialogueMemory.js` | 13 |
| 393 | [x] | POST | `/api/memory/facts` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 17 |
| 394 | [x] | POST | `/api/memory/objections` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 21 |
| 395 | [x] | POST | `/api/memory/purchase-intent` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 25 |
| 396 | [x] | POST | `/api/memory/intent-trail` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 29 |
| 397 | [x] | POST | `/api/memory/sop-history` | 用户端 | body: data | - | `src/api/dialogueMemory.js` | 33 |
| 398 | [x] | GET | `/api/memory/context` | 用户端 | query: params | - | `src/api/dialogueMemory.js` | 37 |
| 399 | [x] | GET | `/api/memory/list` | 用户端 | query: params | - | `src/api/dialogueMemory.js` | 41 |
| 400 | [x] | GET | `/api/dingtalk-app/accounts` | 用户端 | query: params | - | `src/api/dingtalkApp.js` | 6 |
| 401 | [x] | GET | `/api/dingtalk-app/accounts/{id}` | 用户端 | path: id | - | `src/api/dingtalkApp.js` | 10 |
| 402 | [x] | POST | `/api/dingtalk-app/accounts` | 用户端 | body: data | - | `src/api/dingtalkApp.js` | 14 |
| 403 | [x] | PUT | `/api/dingtalk-app/accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/dingtalkApp.js` | 18 |
| 404 | [x] | DELETE | `/api/dingtalk-app/accounts/{id}` | 用户端 | path: id | - | `src/api/dingtalkApp.js` | 22 |
| 405 | [x] | POST | `/api/dingtalk-app/accounts/{id}/test` | 用户端 | path: id | - | `src/api/dingtalkApp.js` | 26 |
| 406 | [x] | GET | `/api/domain-pool/health` | 用户端 | - | - | `src/api/domainPool.js` | 3 |
| 407 | [x] | GET | `/api/domain-pool/{domain}/blacklist` | 用户端 | path: domain | - | `src/api/domainPool.js` | 4 |
| 408 | [x] | POST | `/api/domain-pool/{id}/suspend` | 用户端 | path: id / body: {} | - | `src/api/domainPool.js` | 5 |
| 409 | [x] | POST | `/api/domain-pool/{id}/rotate` | 用户端 | path: id / body: {} | - | `src/api/domainPool.js` | 6 |
| 410 | [x] | GET | `/api/domain-pool/alerts` | 用户端 | query: params | - | `src/api/domainPool.js` | 7 |
| 411 | [x] | POST | `/api/domain-pool/alerts/{id}/resolve` | 用户端 | path: id / body: {} | - | `src/api/domainPool.js` | 8 |
| 412 | [x] | GET | `/api/domain-pool` | 用户端 | query: params | - | `src/api/domainPool.js` | 11 |
| 413 | [x] | POST | `/api/domain-pool` | 用户端 | body: data | - | `src/api/domainPool.js` | 12 |
| 414 | [x] | PUT | `/api/domain-pool/{data_id}` | 用户端 | path: data_id / body: data | - | `src/api/domainPool.js` | 13 |
| 415 | [x] | DELETE | `/api/domain-pool/{id}` | 用户端 | path: id | - | `src/api/domainPool.js` | 14 |
| 416 | [x] | POST | `/api/domain-pool/{id}/check` | 用户端 | path: id / body: {} | - | `src/api/domainPool.js` | 15 |
| 417 | [x] | POST | `/api/domain-pool/check-all` | 用户端 | body: {} | - | `src/api/domainPool.js` | 16 |
| 418 | [x] | GET | `/api/douyin/list` | 用户端 | query: params | - | `src/api/douyinCard.js` | 4 |
| 419 | [x] | GET | `/api/douyin/{id}` | 用户端 | path: id | - | `src/api/douyinCard.js` | 8 |
| 420 | [x] | POST | `/api/douyin/create` | 用户端 | body: data | - | `src/api/douyinCard.js` | 12 |
| 421 | [x] | PUT | `/api/douyin/update` | 用户端 | body: data | - | `src/api/douyinCard.js` | 16 |
| 422 | [x] | DELETE | `/api/douyin/delete/{id}` | 用户端 | path: id | - | `src/api/douyinCard.js` | 20 |
| 423 | [x] | GET | `/api/douyin/view/{id}` | 用户端 | path: id | - | `src/api/douyinCard.js` | 24 |
| 424 | [x] | GET | `/api/douyin/stats/card/{id}` | 用户端 | path: id / query: params | - | `src/api/douyinCard.js` | 28 |
| 425 | [x] | GET | `/api/douyin/stats/overall` | 用户端 | query: params | - | `src/api/douyinCard.js` | 32 |
| 426 | [x] | POST | `/api/douyin/{id}/generate-short-link` | 用户端 | path: id | - | `src/api/douyinCard.js` | 36 |
| 427 | [x] | GET | `/api/egolite/flows` | 用户端 | query: params | - | `src/api/egolite.js` | 12 |
| 428 | [x] | GET | `/api/egolite/flows/{id}` | 用户端 | path: id | - | `src/api/egolite.js` | 14 |
| 429 | [x] | POST | `/api/egolite/flows/{id}/rescan` | 用户端 | path: id | - | `src/api/egolite.js` | 20 |
| 430 | [x] | POST | `/api/egolite/flows/{id}/publish` | 用户端 | path: id | - | `src/api/egolite.js` | 22 |
| 431 | [x] | POST | `/api/egolite/flows/{id}/submit` | 用户端 | path: id | - | `src/api/egolite.js` | 24 |
| 432 | [x] | POST | `/api/egolite/flows/{id}/dry-run` | 用户端 | path: id / body: data | - | `src/api/egolite.js` | 27 |
| 433 | [x] | DELETE | `/api/egolite/flows/{id}` | 用户端 | path: id | - | `src/api/egolite.js` | 29 |
| 434 | [x] | GET | `/api/egolite/flows/{id}/cron` | 用户端 | path: id | - | `src/api/egolite.js` | 32 |
| 435 | [x] | POST | `/api/egolite/flows/{id}/cron` | 用户端 | path: id / body: data | - | `src/api/egolite.js` | 33 |
| 436 | [x] | DELETE | `/api/egolite/flows/{id}/cron` | 用户端 | path: id | - | `src/api/egolite.js` | 34 |
| 437 | [x] | GET | `/api/egolite/executions` | 用户端 | query: params | - | `src/api/egolite.js` | 38 |
| 438 | [x] | GET | `/api/egolite/executions/{id}` | 用户端 | path: id | - | `src/api/egolite.js` | 40 |
| 439 | [x] | GET | `/api/egolite/executions/{id}/events` | 用户端 | path: id / query: params | - | `src/api/egolite.js` | 43 |
| 440 | [x] | POST | `/api/egolite/executions` | 用户端 | body: data | - | `src/api/egolite.js` | 112 |
| 441 | [x] | POST | `/api/egolite/executions/{id}/abort` | 用户端 | path: id | - | `src/api/egolite.js` | 114 |
| 442 | [x] | POST | `/api/egolite/executions/{id}/redispatch` | 用户端 | path: id / body: {} | - | `src/api/egolite.js` | 118 |
| 443 | [x] | POST | `/api/egolite/executions/{id}/confirm` | 用户端 | path: id / body: { allow } | - | `src/api/egolite.js` | 121 |
| 444 | [x] | GET | `/api/egolite/runner/status` | 用户端 | - | - | `src/api/egolite.js` | 125 |
| 445 | [x] | GET | `/api/egolite/runner/tokens` | 用户端 | - | - | `src/api/egolite.js` | 128 |
| 446 | [x] | POST | `/api/egolite/runner/tokens` | 用户端 | body: { label } | - | `src/api/egolite.js` | 131 |
| 447 | [x] | POST | `/api/egolite/runner/tokens/{id}/revoke` | 用户端 | path: id | - | `src/api/egolite.js` | 134 |
| 448 | [x] | GET | `/api/egolite/assets` | 用户端 | - | - | `src/api/egolite.js` | 139 |
| 449 | [x] | GET | `/api/egolite/admin/assets` | 用户端 | query: params | - | `src/api/egolite.js` | 142 |
| 450 | [x] | GET | `/api/egolite/admin/flows` | 用户端 | query: params | - | `src/api/egolite.js` | 144 |
| 451 | [x] | POST | `/api/egolite/admin/assets/publish` | 用户端 | body: { flow_id: flowId } | - | `src/api/egolite.js` | 147 |
| 452 | [x] | POST | `/api/egolite/admin/assets/pack` | 用户端 | body: data | - | `src/api/egolite.js` | 149 |
| 453 | [x] | POST | `/api/egolite/admin/assets/{id}/offline` | 用户端 | path: id | - | `src/api/egolite.js` | 151 |
| 454 | [x] | GET | `/api/egolite/sessions` | 用户端 | query: params | - | `src/api/egolite.js` | 155 |
| 455 | [x] | GET | `/api/egolite/sessions/{id}` | 用户端 | path: id | - | `src/api/egolite.js` | 157 |
| 456 | [x] | POST | `/api/egolite/sessions` | 用户端 | body: data | - | `src/api/egolite.js` | 159 |
| 457 | [x] | POST | `/api/egolite/sessions/{id}/round` | 用户端 | path: id / body: data | - | `src/api/egolite.js` | 162 |
| 458 | [x] | POST | `/api/egolite/sessions/{id}/observe` | 用户端 | path: id / body: { round } | - | `src/api/egolite.js` | 165 |
| 459 | [x] | GET | `/api/egolite/sessions/{id}/rounds` | 用户端 | path: id / query: params | - | `src/api/egolite.js` | 168 |
| 460 | [x] | POST | `/api/egolite/sessions/{id}/confirm` | 用户端 | path: id / body: { allow } | - | `src/api/egolite.js` | 171 |
| 461 | [x] | POST | `/api/egolite/sessions/{id}/abort` | 用户端 | path: id / body: { reason } | - | `src/api/egolite.js` | 174 |
| 462 | [x] | POST | `/api/egolite/sessions/{id}/finish` | 用户端 | path: id / body: { keep } | - | `src/api/egolite.js` | 177 |
| 463 | [x] | GET | `/api/egolite/admin/telemetry/summary` | 用户端 | body: { hours } | - | `src/api/egolite.js` | 183 |
| 464 | [x] | GET | `/api/egolite/sessions/{id}/export` | 用户端 | path: id / body: { format } | - | `src/api/egolite.js` | 187 |
| 465 | [x] | POST | `/api/egolite/sessions/{id}/save-as-flow` | 用户端 | path: id / body: { name } | - | `src/api/egolite.js` | 191 |
| 466 | [x] | GET | `/api/email/smtp` | 用户端 | - | - | `src/api/email.js` | 5 |
| 467 | [x] | POST | `/api/email/smtp` | 用户端 | body: data | - | `src/api/email.js` | 9 |
| 468 | [x] | PUT | `/api/email/smtp/{id}` | 用户端 | path: id / body: data | - | `src/api/email.js` | 13 |
| 469 | [x] | DELETE | `/api/email/smtp/{id}` | 用户端 | path: id | - | `src/api/email.js` | 17 |
| 470 | [x] | GET | `/api/email/drafts` | 用户端 | - | - | `src/api/email.js` | 21 |
| 471 | [x] | GET | `/api/email/drafts/{id}` | 用户端 | path: id | - | `src/api/email.js` | 25 |
| 472 | [x] | POST | `/api/email/drafts` | 用户端 | body: data | - | `src/api/email.js` | 29 |
| 473 | [x] | PUT | `/api/email/drafts/{id}` | 用户端 | path: id / body: data | - | `src/api/email.js` | 33 |
| 474 | [x] | DELETE | `/api/email/drafts/{id}` | 用户端 | path: id | - | `src/api/email.js` | 37 |
| 475 | [x] | POST | `/api/upload` | 用户端 | body: formData | - | `src/api/email.js` | 41 |
| 476 | [x] | POST | `/api/email/send` | 用户端 | body: data | - | `src/api/email.js` | 49 |
| 477 | [x] | GET | `/api/email/list?page={page}&limit={limit}` | 用户端 | path: page, limit | - | `src/api/email.js` | 52 |
| 478 | [x] | GET | `/api/email/jobs?page={page}&limit={limit}` | 用户端 | path: page, limit | - | `src/api/email.js` | 56 |
| 479 | [x] | DELETE | `/api/email/jobs/{id}` | 用户端 | path: id | - | `src/api/email.js` | 59 |
| 480 | [x] | GET | `/api/email/jobs/{id}` | 用户端 | path: id | - | `src/api/email.js` | 62 |
| 481 | [x] | GET | `/api/email/lists/{id}/tracking` | 用户端 | path: id | - | `src/api/email.js` | 66 |
| 482 | [x] | DELETE | `/api/email/list/{id}` | 用户端 | path: id | - | `src/api/email.js` | 70 |
| 483 | [x] | GET | `/api/faqs` | 用户端 | query: params | - | `src/api/faq.js` | 5 |
| 484 | [x] | GET | `/api/faqs/{id}` | 用户端 | path: id | - | `src/api/faq.js` | 9 |
| 485 | [x] | POST | `/api/faqs` | 用户端 | body: data | - | `src/api/faq.js` | 13 |
| 486 | [x] | PUT | `/api/faqs/{id}` | 用户端 | path: id / body: data | - | `src/api/faq.js` | 17 |
| 487 | [x] | PATCH | `/api/faqs/{id}/toggle` | 用户端 | path: id / body: { enabled } | - | `src/api/faq.js` | 21 |
| 488 | [x] | DELETE | `/api/faqs/{id}` | 用户端 | path: id | - | `src/api/faq.js` | 25 |
| 489 | [x] | POST | `/api/faqs/match` | 用户端 | body: data | - | `src/api/faq.js` | 29 |
| 490 | [x] | GET | `/api/faqs/stats` | 用户端 | - | - | `src/api/faq.js` | 33 |
| 491 | [x] | GET | `/api/feature-flags` | 用户端 | query: params | - | `src/api/featureFlags.js` | 15 |
| 492 | [x] | GET | `/api/feature-flags/stale` | 用户端 | - | - | `src/api/featureFlags.js` | 21 |
| 493 | [x] | GET | `/api/feature-flags/{id}` | 用户端 | path: id | - | `src/api/featureFlags.js` | 25 |
| 494 | [x] | POST | `/api/feature-flags` | 用户端 | body: data | - | `src/api/featureFlags.js` | 29 |
| 495 | [x] | PUT | `/api/feature-flags/{id}` | 用户端 | path: id / body: data | - | `src/api/featureFlags.js` | 33 |
| 496 | [x] | DELETE | `/api/feature-flags/{id}` | 用户端 | path: id | - | `src/api/featureFlags.js` | 37 |
| 497 | [x] | POST | `/api/feature-flags/{id}/enable` | 用户端 | path: id | - | `src/api/featureFlags.js` | 44 |
| 498 | [x] | POST | `/api/feature-flags/{id}/disable` | 用户端 | path: id | - | `src/api/featureFlags.js` | 48 |
| 499 | [x] | POST | `/api/feature-flags/{id}/rollout` | 用户端 | path: id / body: { percentage } | - | `src/api/featureFlags.js` | 54 |
| 500 | [x] | GET | `/api/feature-flags/{id}/audit` | 用户端 | path: id | - | `src/api/featureFlags.js` | 58 |
| 501 | [x] | GET | `/api/feature-flags/{id}/eval-log` | 用户端 | path: id | - | `src/api/featureFlags.js` | 62 |
| 502 | [x] | GET | `/api/feishu/accounts` | 用户端 | query: params | - | `src/api/feishu.js` | 4 |
| 503 | [x] | GET | `/api/feishu/accounts/{id}` | 用户端 | path: id | - | `src/api/feishu.js` | 8 |
| 504 | [x] | POST | `/api/feishu/accounts` | 用户端 | body: data | - | `src/api/feishu.js` | 12 |
| 505 | [x] | PUT | `/api/feishu/accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/feishu.js` | 16 |
| 506 | [x] | DELETE | `/api/feishu/accounts/{id}` | 用户端 | path: id | - | `src/api/feishu.js` | 20 |
| 507 | [x] | POST | `/api/feishu/accounts/{id}/test-send` | 用户端 | path: id / body: data | - | `src/api/feishu.js` | 24 |
| 508 | [x] | POST | `/api/feishu/accounts/{id}/refresh-token` | 用户端 | path: id | - | `src/api/feishu.js` | 28 |
| 509 | [x] | GET | `/api/followups/today` | 用户端 | query: params / body: SILENT | - | `src/api/followup.js` | 28 |
| 510 | [x] | GET | `/api/followups/pending` | 用户端 | query: params / body: SILENT | - | `src/api/followup.js` | 35 |
| 511 | [x] | GET | `/api/followups/overdue` | 用户端 | body: { owner_id: ownerId }; SILENT | - | `src/api/followup.js` | 39 |
| 512 | [x] | POST | `/api/followups/{id}/complete` | 用户端 | path: id / body: { result: result \|\| '', note: note \|\| '' } | - | `src/api/followup.js` | 46 |
| 513 | [x] | POST | `/api/followups/{id}/cancel` | 用户端 | path: id | - | `src/api/followup.js` | 50 |
| 514 | [ ] | GET | `/api/followup-records` | 用户端 | query: params | - | `src/api/followupRecord.js` | 8 |
| 515 | [ ] | GET | `/api/followup-records/{id}` | 用户端 | path: id | - | `src/api/followupRecord.js` | 11 |
| 516 | [ ] | POST | `/api/followup-records` | 用户端 | body: data | - | `src/api/followupRecord.js` | 14 |
| 517 | [ ] | PUT | `/api/followup-records/{id}` | 用户端 | path: id / body: data | - | `src/api/followupRecord.js` | 17 |
| 518 | [x] | POST | `/api/geo/keywords/mine` | 用户端 | body: data | - | `src/api/geo.js` | 5 |
| 519 | [x] | POST | `/api/geo/keywords/expand` | 用户端 | body: data | - | `src/api/geo.js` | 9 |
| 520 | [x] | POST | `/api/geo/keywords/cluster` | 用户端 | body: data | - | `src/api/geo.js` | 13 |
| 521 | [x] | GET | `/api/geo/keywords/list` | 用户端 | query: params | - | `src/api/geo.js` | 17 |
| 522 | [x] | POST | `/api/geo/keyword-mining/crawl-suggest` | 用户端 | body: data | - | `src/api/geo.js` | 22 |
| 523 | [x] | POST | `/api/geo/keyword-mining/longtail` | 用户端 | body: data | - | `src/api/geo.js` | 26 |
| 524 | [x] | GET | `/api/geo/keyword-mining/funnel` | 用户端 | - | - | `src/api/geo.js` | 30 |
| 525 | [x] | POST | `/api/geo/push/urls` | 用户端 | body: data | - | `src/api/geo.js` | 35 |
| 526 | [x] | GET | `/api/geo/push/quota` | 用户端 | - | - | `src/api/geo.js` | 39 |
| 527 | [x] | GET | `/api/geo/push/sitemap` | 用户端 | - | - | `src/api/geo.js` | 43 |
| 528 | [x] | POST | `/api/geo/index-tracking/verify/{articleId}` | 用户端 | path: articleId | - | `src/api/geo.js` | 48 |
| 529 | [x] | GET | `/api/geo/index-tracking/funnel` | 用户端 | - | - | `src/api/geo.js` | 52 |
| 530 | [x] | POST | `/api/geo/index-tracking/verify-all` | 用户端 | - | - | `src/api/geo.js` | 56 |
| 531 | [x] | GET | `/api/geo/citations/drift` | 用户端 | query: params | - | `src/api/geo.js` | 61 |
| 532 | [x] | GET | `/api/geo/citations/domains` | 用户端 | body: { days } | - | `src/api/geo.js` | 65 |
| 533 | [x] | GET | `/api/geo/citations/matrix` | 用户端 | body: { days, top_queries: topQueries, top_domains: topDomains } | - | `src/api/geo.js` | 69 |
| 534 | [x] | POST | `/api/geo/site/export` | 用户端 | - | - | `src/api/geo.js` | 79 |
| 535 | [x] | POST | `/api/geo/site/deploy` | 用户端 | body: undefined | - | `src/api/geo.js` | 83 |
| 536 | [x] | POST | `/api/geo/site/full-pipeline` | 用户端 | body: undefined | - | `src/api/geo.js` | 87 |
| 537 | [x] | GET | `/api/geo/site/llms-txt-preview` | 用户端 | body: domain ? { domain } : {} | - | `src/api/geo.js` | 91 |
| 538 | [x] | GET | `/api/geo/site/robots-preview` | 用户端 | - | - | `src/api/geo.js` | 95 |
| 539 | [x] | GET | `/api/geo/sites` | 用户端 | query: params | - | `src/api/geo.js` | 100 |
| 540 | [x] | POST | `/api/geo/sites` | 用户端 | body: data | - | `src/api/geo.js` | 104 |
| 541 | [x] | PUT | `/api/geo/sites/{id}` | 用户端 | path: id / body: data | - | `src/api/geo.js` | 108 |
| 542 | [x] | DELETE | `/api/geo/sites/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 112 |
| 543 | [x] | GET | `/api/geo/pushers` | 用户端 | query: params | - | `src/api/geo.js` | 117 |
| 544 | [x] | POST | `/api/geo/pushers` | 用户端 | body: data | - | `src/api/geo.js` | 121 |
| 545 | [x] | PUT | `/api/geo/pushers/{id}` | 用户端 | path: id / body: data | - | `src/api/geo.js` | 125 |
| 546 | [x] | DELETE | `/api/geo/pushers/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 129 |
| 547 | [x] | GET | `/api/geo/schema-templates` | 用户端 | query: params | - | `src/api/geo.js` | 134 |
| 548 | [x] | POST | `/api/geo/schema-templates` | 用户端 | body: data | - | `src/api/geo.js` | 138 |
| 549 | [x] | PUT | `/api/geo/schema-templates/{id}` | 用户端 | path: id / body: data | - | `src/api/geo.js` | 142 |
| 550 | [x] | DELETE | `/api/geo/schema-templates/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 146 |
| 551 | [x] | DELETE | `/api/geo/keywords/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 150 |
| 552 | [x] | POST | `/api/geo/content/generate` | 用户端 | body: data | - | `src/api/geo.js` | 154 |
| 553 | [x] | POST | `/api/geo/content/batch-generate` | 用户端 | body: data | - | `src/api/geo.js` | 159 |
| 554 | [x] | POST | `/api/geo/content/score` | 用户端 | body: data | - | `src/api/geo.js` | 163 |
| 555 | [x] | POST | `/api/geo/content/optimize` | 用户端 | body: data | - | `src/api/geo.js` | 167 |
| 556 | [x] | POST | `/api/geo/content/eeat` | 用户端 | body: data | - | `src/api/geo.js` | 171 |
| 557 | [x] | POST | `/api/geo/content/schema` | 用户端 | body: data | - | `src/api/geo.js` | 175 |
| 558 | [x] | POST | `/api/geo/content/uniqueness` | 用户端 | body: data | - | `src/api/geo.js` | 179 |
| 559 | [x] | GET | `/api/geo/content/list` | 用户端 | query: params | - | `src/api/geo.js` | 183 |
| 560 | [x] | GET | `/api/geo/content/{id}` | 用户端 | path: id | - | `src/api/geo.js` | 187 |
| 561 | [x] | POST | `/api/geo/verification/verify` | 用户端 | body: data | - | `src/api/geo.js` | 191 |
| 562 | [x] | POST | `/api/geo/verification/negative` | 用户端 | body: data | - | `src/api/geo.js` | 195 |
| 563 | [x] | GET | `/api/geo/verification/results/{articleId}` | 用户端 | path: articleId | - | `src/api/geo.js` | 199 |
| 564 | [x] | GET | `/api/geo/reports/summary` | 用户端 | query: params | - | `src/api/geo.js` | 203 |
| 565 | [x] | GET | `/api/geo/reports/roi` | 用户端 | query: params | - | `src/api/geo.js` | 207 |
| 566 | [x] | GET | `/api/geo/reports/api-costs` | 用户端 | query: params | - | `src/api/geo.js` | 211 |
| 567 | [x] | GET | `/api/geo/reports/content-format` | 用户端 | body: { days } | - | `src/api/geo.js` | 215 |
| 568 | [x] | GET | `/api/geo/config` | 用户端 | - | - | `src/api/geo.js` | 219 |
| 569 | [x] | PUT | `/api/geo/config` | 用户端 | body: data | - | `src/api/geo.js` | 223 |
| 570 | [x] | POST | `/api/geo/config/optimize` | 用户端 | body: data | - | `src/api/geo.js` | 227 |
| 571 | [x] | GET | `/api/geo/alerts` | 用户端 | query: params | - | `src/api/geoAlert.js` | 4 |
| 572 | [x] | GET | `/api/geo/alerts/unread-count` | 用户端 | body: undefined | - | `src/api/geoAlert.js` | 10 |
| 573 | [x] | POST | `/api/geo/alerts/{id}/ack` | 用户端 | path: id / body: {} | - | `src/api/geoAlert.js` | 13 |
| 574 | [x] | DELETE | `/api/geo/alerts/{id}` | 用户端 | path: id | - | `src/api/geoAlert.js` | 16 |
| 575 | [x] | POST | `/api/geo/audit/site` | 用户端 | body: data | - | `src/api/geoAudit.js` | 4 |
| 576 | [x] | POST | `/api/geo/audit/content` | 用户端 | body: data | - | `src/api/geoAudit.js` | 6 |
| 577 | [x] | GET | `/api/geo/audit/runs` | 用户端 | query: params | - | `src/api/geoAudit.js` | 8 |
| 578 | [x] | GET | `/api/geo/audit/runs/{id}` | 用户端 | path: id | - | `src/api/geoAudit.js` | 10 |
| 579 | [x] | GET | `/api/geo/audit/compare` | 用户端 | body: { from, to } | - | `src/api/geoAudit.js` | 13 |
| 580 | [x] | GET | `/api/geo/audit/runs/{id}/report` | 用户端 | path: id / body: { format } | - | `src/api/geoAudit.js` | 17 |
| 581 | [x] | POST | `/api/geo/autopilot/runs` | 用户端 | body: data | - | `src/api/geoAutopilot.js` | 6 |
| 582 | [x] | GET | `/api/geo/autopilot/runs/{id}` | 用户端 | path: id | - | `src/api/geoAutopilot.js` | 10 |
| 583 | [x] | GET | `/api/geo/autopilot/runs` | 用户端 | query: params | - | `src/api/geoAutopilot.js` | 14 |
| 584 | [x] | POST | `/api/geo/capture/links` | 用户端 | body: data | - | `src/api/geoCapture.js` | 3 |
| 585 | [x] | GET | `/api/geo/capture/links` | 用户端 | query: params | - | `src/api/geoCapture.js` | 5 |
| 586 | [x] | GET | `/api/geo/capture/links/{id}` | 用户端 | path: id | - | `src/api/geoCapture.js` | 7 |
| 587 | [x] | DELETE | `/api/geo/capture/links/{id}` | 用户端 | path: id | - | `src/api/geoCapture.js` | 9 |
| 588 | [x] | GET | `/api/geo/decision/report` | 用户端 | - | - | `src/api/geoDecision.js` | 3 |
| 589 | [x] | GET | `/api/geo/decision/tasks` | 用户端 | body: { limit } | - | `src/api/geoDecision.js` | 6 |
| 590 | [x] | POST | `/api/geo/decision/tasks/{id}/done` | 用户端 | path: id | - | `src/api/geoDecision.js` | 8 |
| 591 | [x] | GET | `/api/geo/entity/list` | 用户端 | body: { type: type \|\| '', search: keyword \|\| '', page: page \|\| 1, limit: limit \|\| 20 } | - | `src/api/geoEntity.js` | 5 |
| 592 | [x] | GET | `/api/geo/entity/{entityId}/graph` | 用户端 | path: entityId | - | `src/api/geoEntity.js` | 13 |
| 593 | [x] | POST | `/api/geo/entities/extract` | 用户端 | body: { doc_id: docId } | - | `src/api/geoEntity.js` | 16 |
| 594 | [x] | GET | `/api/geo/kb/documents` | 用户端 | body: { keyword: keyword \|\| '', source_level: sourceLevel \|\| '' } | - | `src/api/geoEntity.js` | 19 |
| 595 | [x] | POST | `/api/geo/kb/documents` | 用户端 | body: data | - | `src/api/geoEntity.js` | 22 |
| 596 | [x] | DELETE | `/api/geo/kb/documents/{id}` | 用户端 | path: id | - | `src/api/geoEntity.js` | 25 |
| 597 | [x] | GET | `/api/geo/kb/documents/{id}` | 用户端 | path: id | - | `src/api/geoEntity.js` | 28 |
| 598 | [x] | GET | `/api/geo/kb/search` | 用户端 | body: { q, limit } | - | `src/api/geoEntity.js` | 31 |
| 599 | [x] | POST | `/api/geo/kb/ask` | 用户端 | body: { question } | - | `src/api/geoEntity.js` | 34 |
| 600 | [x] | GET | `/api/geo/workflow/workflows` | 用户端 | - | - | `src/api/geoEntity.js` | 37 |
| 601 | [x] | GET | `/api/geo/workflow/workflows/{id}` | 用户端 | path: id | - | `src/api/geoEntity.js` | 40 |
| 602 | [x] | POST | `/api/geo/workflow/workflows` | 用户端 | body: data | - | `src/api/geoEntity.js` | 43 |
| 603 | [x] | PUT | `/api/geo/workflow/workflows/{id}` | 用户端 | path: id / body: data | - | `src/api/geoEntity.js` | 46 |
| 604 | [x] | DELETE | `/api/geo/workflow/workflows/{id}` | 用户端 | path: id | - | `src/api/geoEntity.js` | 49 |
| 605 | [x] | POST | `/api/geo/workflow/workflows/{id}/run` | 用户端 | path: id / body: params \|\| {} | - | `src/api/geoEntity.js` | 52 |
| 606 | [x] | GET | `/api/geo/workflow/workflows/{workflowId}/executions` | 用户端 | path: workflowId | - | `src/api/geoEntity.js` | 55 |
| 607 | [x] | GET | `/api/geo/workflow/templates` | 用户端 | - | - | `src/api/geoEntity.js` | 58 |
| 608 | [x] | POST | `/api/geo/workflow/templates` | 用户端 | body: data | - | `src/api/geoEntity.js` | 61 |
| 609 | [x] | GET | `/api/geo/platform/platforms` | 用户端 | - | - | `src/api/geoPlatform.js` | 4 |
| 610 | [x] | GET | `/api/geo/platform/accounts` | 用户端 | - | - | `src/api/geoPlatform.js` | 7 |
| 611 | [x] | POST | `/api/geo/platform/accounts` | 用户端 | body: data | - | `src/api/geoPlatform.js` | 10 |
| 612 | [x] | DELETE | `/api/geo/platform/accounts/{id}` | 用户端 | path: id | - | `src/api/geoPlatform.js` | 13 |
| 613 | [x] | POST | `/api/geo/platform/publish` | 用户端 | body: { article_id: articleId, platform, ...opts } | - | `src/api/geoPlatform.js` | 16 |
| 614 | [x] | GET | `/api/geo/platform/records` | 用户端 | body: { article_id: articleId \|\| '' } | - | `src/api/geoPlatform.js` | 19 |
| 615 | [x] | GET | `/api/geo/probe/engines` | 用户端 | - | - | `src/api/geoProbe.js` | 4 |
| 616 | [x] | GET | `/api/geo/probe/engines/meta` | 用户端 | - | - | `src/api/geoProbe.js` | 8 |
| 617 | [x] | POST | `/api/geo/probe/import` | 用户端 | body: { rows } | - | `src/api/geoProbe.js` | 11 |
| 618 | [x] | POST | `/api/geo/probe/test` | 用户端 | body: { engine, query } | - | `src/api/geoProbe.js` | 14 |
| 619 | [x] | GET | `/api/geo/probe/runs` | 用户端 | body: { engine, limit } | - | `src/api/geoProbe.js` | 17 |
| 620 | [x] | POST | `/api/geo/probe/run-negative` | 用户端 | - | - | `src/api/geoProbe.js` | 20 |
| 621 | [x] | POST | `/api/geo/probe/run-source-sync` | 用户端 | - | - | `src/api/geoProbe.js` | 23 |
| 622 | [x] | POST | `/api/geo/probe/all` | 用户端 | body: { engines, query } | - | `src/api/geoProbe.js` | 26 |
| 623 | [x] | GET | `/api/geo/sov` | 用户端 | - | - | `src/api/geoProbe.js` | 29 |
| 624 | [x] | GET | `/api/geo/crawler-stats` | 用户端 | - | - | `src/api/geoProbe.js` | 32 |
| 625 | [x] | POST | `/api/geo/crawler/run` | 用户端 | - | - | `src/api/geoProbe.js` | 35 |
| 626 | [x] | POST | `/api/geo/inaccurate-claims` | 用户端 | body: { brand_name: brandName } | - | `src/api/geoProbe.js` | 38 |
| 627 | [x] | GET | `/api/geo/source-catalog/levels` | 用户端 | body: { url } | - | `src/api/geoProbe.js` | 41 |
| 628 | [x] | GET | `/api/geo/competitors` | 用户端 | - | - | `src/api/geoProbe.js` | 44 |
| 629 | [x] | GET | `/api/geo/competitors/{id}` | 用户端 | path: id | - | `src/api/geoProbe.js` | 47 |
| 630 | [x] | POST | `/api/geo/competitors` | 用户端 | body: data | - | `src/api/geoProbe.js` | 50 |
| 631 | [x] | PUT | `/api/geo/competitors/{id}` | 用户端 | path: id / body: data | - | `src/api/geoProbe.js` | 53 |
| 632 | [x] | DELETE | `/api/geo/competitors/{id}` | 用户端 | path: id | - | `src/api/geoProbe.js` | 56 |
| 633 | [x] | GET | `/api/geo/visibility/engine-compare` | 用户端 | body: { days, intent: intent \|\| '' } | - | `src/api/geoProbe.js` | 59 |
| 634 | [x] | GET | `/api/geo/sov/trend` | 用户端 | body: { days, intent: intent \|\| '' } | - | `src/api/geoProbe.js` | 62 |
| 635 | [x] | POST | `/api/geo/search-console/import` | 用户端 | body: payload | - | `src/api/geoSearchConsole.js` | 4 |
| 636 | [x] | GET | `/api/geo/reports/dual-engine` | 用户端 | body: { days } | - | `src/api/geoSearchConsole.js` | 7 |
| 637 | [x] | POST | `/api/glossaries` | 用户端 | body: data | - | `src/api/glossary.js` | 4 |
| 638 | [x] | GET | `/api/glossaries` | 用户端 | query: params | - | `src/api/glossary.js` | 8 |
| 639 | [x] | GET | `/api/glossaries/{termId}` | 用户端 | path: termId | - | `src/api/glossary.js` | 12 |
| 640 | [x] | PUT | `/api/glossaries/{termId}` | 用户端 | path: termId / body: data | - | `src/api/glossary.js` | 16 |
| 641 | [x] | DELETE | `/api/glossaries/{termId}` | 用户端 | path: termId | - | `src/api/glossary.js` | 20 |
| 642 | [x] | POST | `/api/glossaries/validate` | 用户端 | body: data | - | `src/api/glossary.js` | 24 |
| 643 | [x] | GET | `/api/human-tasks` | 用户端 | query: params | - | `src/api/humanTask.js` | 43 |
| 644 | [x] | GET | `/api/human-tasks/counts` | 用户端 | body: undefined | - | `src/api/humanTask.js` | 49 |
| 645 | [x] | GET | `/api/human-tasks/{id}` | 用户端 | path: id | - | `src/api/humanTask.js` | 53 |
| 646 | [x] | POST | `/api/human-tasks/{id}/claim` | 用户端 | path: id | - | `src/api/humanTask.js` | 58 |
| 647 | [x] | POST | `/api/human-tasks/{id}/release` | 用户端 | path: id | - | `src/api/humanTask.js` | 63 |
| 648 | [x] | POST | `/api/human-tasks/{id}/complete` | 用户端 | path: id | - | `src/api/humanTask.js` | 68 |
| 649 | [x] | POST | `/api/human-tasks/{id}/cancel` | 用户端 | path: id / body: { reason } | - | `src/api/humanTask.js` | 73 |
| 650 | [x] | GET | `/api/i18n/stats` | 用户端 | - | - | `src/api/i18nStats.js` | 4 |
| 651 | [x] | GET | `/api/i18n/stats/lang-dist` | 用户端 | query: days | - | `src/api/i18nStats.js` | 8 |
| 652 | [x] | GET | `/api/i18n/stats/cache` | 用户端 | query: days | - | `src/api/i18nStats.js` | 12 |
| 653 | [x] | GET | `/api/i18n/stats/glossary` | 用户端 | - | - | `src/api/i18nStats.js` | 16 |
| 654 | [x] | GET | `/api/i18n/stats/quality` | 用户端 | query: days | - | `src/api/i18nStats.js` | 20 |
| 655 | [x] | GET | `/api/i18n/stats/latency` | 用户端 | query: days | - | `src/api/i18nStats.js` | 24 |
| 656 | [x] | GET | `/api/inbox/conversations` | 用户端 | query: params | - | `src/api/inbox.js` | 7 |
| 657 | [x] | GET | `/api/inbox/conversations/{id}` | 用户端 | path: id | - | `src/api/inbox.js` | 12 |
| 658 | [x] | GET | `/api/inbox/conversations/{id}/messages` | 用户端 | path: id / query: params | - | `src/api/inbox.js` | 17 |
| 659 | [ ] | GET | `/api/inbox/group-thread` | 用户端 | query: params | - | `src/api/inbox.js` | 22 |
| 660 | [x] | POST | `/api/inbox/conversations/{id}/read` | 用户端 | path: id | - | `src/api/inbox.js` | 27 |
| 661 | [x] | POST | `/api/inbox/conversations/{id}/pin` | 用户端 | path: id / body: { pinned } | - | `src/api/inbox.js` | 32 |
| 662 | [x] | POST | `/api/inbox/conversations/{id}/star` | 用户端 | path: id / body: { starred } | - | `src/api/inbox.js` | 36 |
| 663 | [x] | POST | `/api/inbox/conversations/{id}/mute` | 用户端 | path: id / body: { muted } | - | `src/api/inbox.js` | 40 |
| 664 | [x] | POST | `/api/inbox/conversations/{id}/tags` | 用户端 | path: id / body: { tag } | - | `src/api/inbox.js` | 45 |
| 665 | [x] | DELETE | `/api/inbox/conversations/{id}/tags/{tag}` | 用户端 | path: id, tag | - | `src/api/inbox.js` | 49 |
| 666 | [x] | DELETE | `/api/inbox/conversations/{id}/messages/{mid}?source={source}` | 用户端 | path: id, mid, source | - | `src/api/inbox.js` | 54 |
| 667 | [x] | POST | `/api/inbox/assign` | 用户端 | body: data | - | `src/api/inbox.js` | 59 |
| 668 | [x] | POST | `/api/inbox/assign/auto` | 用户端 | body: data | - | `src/api/inbox.js` | 64 |
| 669 | [x] | GET | `/api/inbox/assignments` | 用户端 | query: params | - | `src/api/inbox.js` | 69 |
| 670 | [x] | GET | `/api/inbox/stats` | 用户端 | - | - | `src/api/inbox.js` | 74 |
| 671 | [x] | POST | `/api/inbox/reconcile?mode={mode}` | 用户端 | path: mode | - | `src/api/inbox.js` | 79 |
| 672 | [x] | GET | `/api/inbox/staff/{staff}/load` | 用户端 | path: staff | - | `src/api/inbox.js` | 84 |
| 673 | [x] | GET | `/api/inbox/agents` | 用户端 | - | - | `src/api/inbox.js` | 89 |
| 674 | [x] | GET | `/api/integrations` | 用户端 | query: params | - | `src/api/integration.js` | 4 |
| 675 | [x] | GET | `/api/integrations/{id}` | 用户端 | path: id | - | `src/api/integration.js` | 7 |
| 676 | [x] | POST | `/api/integrations` | 用户端 | body: data | - | `src/api/integration.js` | 10 |
| 677 | [x] | PUT | `/api/integrations/{id}` | 用户端 | path: id / body: data | - | `src/api/integration.js` | 13 |
| 678 | [x] | DELETE | `/api/integrations/{id}` | 用户端 | path: id | - | `src/api/integration.js` | 16 |
| 679 | [x] | POST | `/api/integrations/{id}/sync-customers` | 用户端 | path: id | - | `src/api/integration.js` | 19 |
| 680 | [x] | POST | `/api/integrations/{id}/sync-products` | 用户端 | path: id | - | `src/api/integration.js` | 22 |
| 681 | [x] | GET | `/api/integration/sync-logs` | 用户端 | query: params | - | `src/api/integration.js` | 25 |
| 682 | [x] | GET | `/api/integration/external-customers` | 用户端 | - | - | `src/api/integration.js` | 28 |
| 683 | [x] | GET | `/api/integration/external-orders` | 用户端 | - | - | `src/api/integration.js` | 31 |
| 684 | [x] | GET | `/api/integration/external-orders-by-customer` | 用户端 | query: phone, name | - | `src/api/integration.js` | 34 |
| 685 | [x] | GET | `/api/integration/external-products` | 用户端 | - | - | `src/api/integration.js` | 37 |
| 686 | [x] | POST | `/api/integrations/{id}/test` | 用户端 | path: id | - | `src/api/integration.js` | 56 |
| 687 | [x] | POST | `/api/intent/recognize` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 5 |
| 688 | [x] | POST | `/api/intent/recognize/batch` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 9 |
| 689 | [x] | GET | `/api/intent/stats` | 用户端 | query: params | - | `src/api/intentRecognition.js` | 13 |
| 690 | [x] | GET | `/api/intent/recent` | 用户端 | query: params | - | `src/api/intentRecognition.js` | 17 |
| 691 | [x] | GET | `/api/intent/dict` | 用户端 | - | - | `src/api/intentRecognition.js` | 21 |
| 692 | [x] | POST | `/api/intent/recognize/fine` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 25 |
| 693 | [x] | GET | `/api/intent/logs` | 用户端 | query: params | - | `src/api/intentRecognition.js` | 29 |
| 694 | [x] | GET | `/api/intent/stats/fine` | 用户端 | query: params | - | `src/api/intentRecognition.js` | 33 |
| 695 | [x] | GET | `/api/intent/config` | 用户端 | - | - | `src/api/intentRecognition.js` | 37 |
| 696 | [x] | PUT | `/api/intent/config` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 41 |
| 697 | [x] | GET | `/api/intent-records/keywords-override` | 用户端 | - | - | `src/api/intentRecognition.js` | 45 |
| 698 | [x] | PUT | `/api/intent-records/keywords-override` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 49 |
| 699 | [x] | POST | `/api/intent/feedback/correct` | 用户端 | body: data | - | `src/api/intentRecognition.js` | 54 |
| 700 | [x] | GET | `/api/intent/feedback/override` | 用户端 | - | - | `src/api/intentRecognition.js` | 58 |
| 701 | [x] | GET | `/api/intent/tool-chains` | 用户端 | query: params | - | `src/api/intentToolChain.js` | 6 |
| 702 | [x] | POST | `/api/intent/tool-chains` | 用户端 | body: data | - | `src/api/intentToolChain.js` | 10 |
| 703 | [x] | PUT | `/api/intent/tool-chains/{id}` | 用户端 | path: id / body: data | - | `src/api/intentToolChain.js` | 14 |
| 704 | [x] | DELETE | `/api/intent/tool-chains/{id}` | 用户端 | path: id | - | `src/api/intentToolChain.js` | 18 |
| 705 | [x] | GET | `/api/intent/tool-chains/vocab` | 用户端 | - | - | `src/api/intentToolChain.js` | 23 |
| 706 | [x] | GET | `/api/intent/custom` | 用户端 | query: params | - | `src/api/intentToolChain.js` | 28 |
| 707 | [x] | POST | `/api/intent/custom` | 用户端 | body: data | - | `src/api/intentToolChain.js` | 32 |
| 708 | [x] | PUT | `/api/intent/custom/{id}` | 用户端 | path: id / body: data | - | `src/api/intentToolChain.js` | 36 |
| 709 | [x] | DELETE | `/api/intent/custom/{id}` | 用户端 | path: id | - | `src/api/intentToolChain.js` | 40 |
| 710 | [x] | GET | `/api/kb-connectors` | 用户端 | - | - | `src/api/kbConnector.js` | 5 |
| 711 | [x] | POST | `/api/kb-connectors` | 用户端 | body: data | - | `src/api/kbConnector.js` | 6 |
| 712 | [x] | PUT | `/api/kb-connectors/{id}` | 用户端 | path: id / body: data | - | `src/api/kbConnector.js` | 7 |
| 713 | [x] | DELETE | `/api/kb-connectors/{id}` | 用户端 | path: id | - | `src/api/kbConnector.js` | 8 |
| 714 | [x] | POST | `/api/kb-connectors/{id}/sync` | 用户端 | path: id | - | `src/api/kbConnector.js` | 9 |
| 715 | [x] | GET | `/api/capabilities` | 用户端 | - | - | `src/api/kbConnector.js` | 14 |
| 716 | [x] | GET | `/api/kb/crawler/sources` | 用户端 | query: params | - | `src/api/kbCrawler.js` | 7 |
| 717 | [x] | POST | `/api/kb/crawler/sources` | 用户端 | body: data | - | `src/api/kbCrawler.js` | 11 |
| 718 | [x] | PUT | `/api/kb/crawler/sources/{id}` | 用户端 | path: id / body: data | - | `src/api/kbCrawler.js` | 14 |
| 719 | [x] | POST | `/api/kb/crawler/sources/{id}/pause` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 17 |
| 720 | [x] | POST | `/api/kb/crawler/sources/{id}/resume` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 20 |
| 721 | [x] | POST | `/api/kb/crawler/sources/{id}/verify` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 23 |
| 722 | [x] | DELETE | `/api/kb/crawler/sources/{id}` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 26 |
| 723 | [x] | POST | `/api/kb/crawler/sources/{id}/sync` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 30 |
| 724 | [x] | GET | `/api/kb/crawler/batches` | 用户端 | query: params | - | `src/api/kbCrawler.js` | 34 |
| 725 | [x] | POST | `/api/kb/crawler/batches/{id}/retry` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 37 |
| 726 | [x] | GET | `/api/kb/qa/candidates` | 用户端 | query: params | - | `src/api/kbCrawler.js` | 44 |
| 727 | [x] | POST | `/api/kb/qa/candidates/{id}/approve` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 47 |
| 728 | [x] | POST | `/api/kb/qa/candidates/{id}/reject` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 50 |
| 729 | [x] | POST | `/api/kb/qa/candidates/{id}/publish` | 用户端 | path: id | - | `src/api/kbCrawler.js` | 53 |
| 730 | [x] | POST | `/api/knowledge/import/upload` | 用户端 | body: formData | - | `src/api/knowledge.js` | 5 |
| 731 | [x] | POST | `/api/knowledge/import/text` | 用户端 | body: data | - | `src/api/knowledge.js` | 10 |
| 732 | [x] | POST | `/api/knowledge/import/url` | 用户端 | body: data | - | `src/api/knowledge.js` | 13 |
| 733 | [x] | GET | `/api/knowledge/documents` | 用户端 | query: params | - | `src/api/knowledge.js` | 17 |
| 734 | [x] | GET | `/api/knowledge/documents/{id}` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 20 |
| 735 | [x] | GET | `/api/knowledge/documents/{id}/progress` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 23 |
| 736 | [x] | GET | `/api/knowledge/documents/{id}/chunks` | 用户端 | path: id | - | `src/api/knowledge.js` | 26 |
| 737 | [x] | PUT | `/api/knowledge/documents/{id}` | 用户端 | path: id / body: data | - | `src/api/knowledge.js` | 29 |
| 738 | [x] | DELETE | `/api/knowledge/documents/{id}` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 32 |
| 739 | [x] | POST | `/api/knowledge/documents/{id}/reindex` | 用户端 | path: id / query: params / body: { params } | - | `src/api/knowledge.js` | 35 |
| 740 | [x] | POST | `/api/knowledge/products/{productId}/rebuild-index` | 用户端 | path: productId | - | `src/api/knowledge.js` | 39 |
| 741 | [x] | GET | `/api/knowledge/products/{productId}/overview` | 用户端 | path: productId | - | `src/api/knowledge.js` | 42 |
| 742 | [x] | POST | `/api/knowledge/search` | 用户端 | body: data | - | `src/api/knowledge.js` | 46 |
| 743 | [x] | GET | `/api/knowledge/import-logs` | 用户端 | query: params | - | `src/api/knowledge.js` | 50 |
| 744 | [x] | GET | `/api/knowledge/openapi/sources` | 用户端 | query: params | - | `src/api/knowledge.js` | 54 |
| 745 | [x] | POST | `/api/knowledge/openapi/sources` | 用户端 | body: data | - | `src/api/knowledge.js` | 57 |
| 746 | [x] | GET | `/api/knowledge/openapi/sources/{id}` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 60 |
| 747 | [x] | PUT | `/api/knowledge/openapi/sources/{id}` | 用户端 | path: id / body: data | - | `src/api/knowledge.js` | 63 |
| 748 | [x] | DELETE | `/api/knowledge/openapi/sources/{id}` | 用户端 | path: id / query: params | - | `src/api/knowledge.js` | 66 |
| 749 | [x] | POST | `/api/knowledge/openapi/sources/{id}/sync` | 用户端 | path: id / query: params / body: { params } | - | `src/api/knowledge.js` | 69 |
| 750 | [x] | POST | `/api/knowledge/openapi/sources/{id}/test` | 用户端 | path: id / body: data | - | `src/api/knowledge.js` | 72 |
| 751 | [x] | POST | `/api/knowledge/openapi/sources/{id}/toggle` | 用户端 | path: id / query: params / body: data; { params } | - | `src/api/knowledge.js` | 75 |
| 752 | [x] | GET | `/api/knowledge/stats/overview` | 用户端 | query: params | - | `src/api/knowledge.js` | 79 |
| 753 | [x] | GET | `/api/knowledge/stats/documents` | 用户端 | query: params | - | `src/api/knowledge.js` | 82 |
| 754 | [x] | GET | `/api/knowledge/stats/searches` | 用户端 | query: params | - | `src/api/knowledge.js` | 85 |
| 755 | [x] | GET | `/api/knowledge/stats/imports` | 用户端 | query: params | - | `src/api/knowledge.js` | 88 |
| 756 | [x] | GET | `/api/knowledge/stats/openapi` | 用户端 | query: params | - | `src/api/knowledge.js` | 91 |
| 757 | [x] | GET | `/api/knowledge-bases` | 用户端 | query: params | - | `src/api/knowledgeBase.js` | 4 |
| 758 | [x] | GET | `/api/knowledge-bases/by-type/{kbType}` | 用户端 | path: kbType / query: params | - | `src/api/knowledgeBase.js` | 8 |
| 759 | [x] | GET | `/api/knowledge-bases/{id}` | 用户端 | path: id | - | `src/api/knowledgeBase.js` | 12 |
| 760 | [x] | POST | `/api/knowledge-bases` | 用户端 | body: data | - | `src/api/knowledgeBase.js` | 16 |
| 761 | [x] | PUT | `/api/knowledge-bases/{id}` | 用户端 | path: id / body: data | - | `src/api/knowledgeBase.js` | 20 |
| 762 | [x] | DELETE | `/api/knowledge-bases/{id}` | 用户端 | path: id | - | `src/api/knowledgeBase.js` | 24 |
| 763 | [x] | GET | `/api/knowledge-bases/{id}/stats` | 用户端 | path: id | - | `src/api/knowledgeBase.js` | 28 |
| 764 | [x] | POST | `/api/knowledge-merchant/batch/import` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 5 |
| 765 | [x] | POST | `/api/knowledge-merchant/batch/upload` | 用户端 | body: formData | - | `src/api/knowledgeMerchant.js` | 8 |
| 766 | [x] | POST | `/api/knowledge-merchant/playground` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 14 |
| 767 | [x] | GET | `/api/knowledge-merchant/documents/{documentId}/chunks` | 用户端 | path: documentId / query: params | - | `src/api/knowledgeMerchant.js` | 18 |
| 768 | [x] | PUT | `/api/knowledge-merchant/chunks/{chunkId}` | 用户端 | path: chunkId / body: data | - | `src/api/knowledgeMerchant.js` | 21 |
| 769 | [x] | DELETE | `/api/knowledge-merchant/chunks/{chunkId}` | 用户端 | path: chunkId | - | `src/api/knowledgeMerchant.js` | 24 |
| 770 | [x] | POST | `/api/knowledge-merchant/chunks/{chunkId}/split` | 用户端 | path: chunkId / body: data | - | `src/api/knowledgeMerchant.js` | 27 |
| 771 | [x] | POST | `/api/knowledge-merchant/feedback` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 31 |
| 772 | [x] | GET | `/api/knowledge-merchant/feedbacks` | 用户端 | query: params | - | `src/api/knowledgeMerchant.js` | 34 |
| 773 | [x] | POST | `/api/knowledge-merchant/tokens` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 38 |
| 774 | [x] | GET | `/api/knowledge-merchant/tokens` | 用户端 | query: params | - | `src/api/knowledgeMerchant.js` | 41 |
| 775 | [x] | POST | `/api/knowledge-merchant/tokens/{tokenId}/revoke` | 用户端 | path: tokenId | - | `src/api/knowledgeMerchant.js` | 44 |
| 776 | [x] | POST | `/api/knowledge-merchant/external/import` | 用户端 | body: data | - | `src/api/knowledgeMerchant.js` | 48 |
| 777 | [x] | GET | `/api/knowledge-merchant/external/jobs` | 用户端 | query: params | - | `src/api/knowledgeMerchant.js` | 53 |
| 778 | [x] | GET | `/api/kuaishou/list` | 用户端 | query: params | - | `src/api/kuaishouCard.js` | 4 |
| 779 | [x] | GET | `/api/kuaishou/{id}` | 用户端 | path: id | - | `src/api/kuaishouCard.js` | 8 |
| 780 | [x] | POST | `/api/kuaishou/create` | 用户端 | body: data | - | `src/api/kuaishouCard.js` | 12 |
| 781 | [x] | PUT | `/api/kuaishou/update` | 用户端 | body: data | - | `src/api/kuaishouCard.js` | 16 |
| 782 | [x] | DELETE | `/api/kuaishou/delete/{id}` | 用户端 | path: id | - | `src/api/kuaishouCard.js` | 20 |
| 783 | [x] | GET | `/api/kuaishou/view/{id}` | 用户端 | path: id | - | `src/api/kuaishouCard.js` | 24 |
| 784 | [x] | POST | `/api/kuaishou/like/{id}` | 用户端 | path: id | - | `src/api/kuaishouCard.js` | 28 |
| 785 | [x] | POST | `/api/kuaishou/share/{id}` | 用户端 | path: id | - | `src/api/kuaishouCard.js` | 32 |
| 786 | [x] | GET | `/api/kuaishou/stats/card/{id}` | 用户端 | path: id / query: params | - | `src/api/kuaishouCard.js` | 36 |
| 787 | [x] | GET | `/api/kuaishou/stats/overall` | 用户端 | query: params | - | `src/api/kuaishouCard.js` | 40 |
| 788 | [x] | POST | `/api/kuaishou/{id}/generate-short-link` | 用户端 | path: id | - | `src/api/kuaishouCard.js` | 44 |
| 789 | [ ] | GET | `/api/lead-mining/status` | 用户端 | - | - | `src/api/leadMining.js` | 4 |
| 790 | [ ] | GET | `/api/lead-mining/clue-stats` | 用户端 | - | - | `src/api/leadMining.js` | 18 |
| 791 | [ ] | POST | `/api/lead-mining/notify-routes` | 用户端 | body: data | - | `src/api/leadMining.js` | 32 |
| 792 | [ ] | DELETE | `/api/lead-mining/notify-routes/{routeId}` | 用户端 | path: routeId | - | `src/api/leadMining.js` | 36 |
| 793 | [ ] | GET | `/api/lead-mining/judgements/{judgementId}` | 用户端 | path: judgementId | - | `src/api/leadMining.js` | 40 |
| 794 | [ ] | POST | `/api/lead-mining/judgements/{judgementId}/feedback` | 用户端 | path: judgementId / body: data | - | `src/api/leadMining.js` | 44 |
| 795 | [ ] | GET | `/api/lead-mining/quality-stats?days={days}` | 用户端 | path: days | - | `src/api/leadMining.js` | 48 |
| 796 | [ ] | POST | `/api/clues/{clueId}/feedback` | 用户端 | path: clueId / body: data | - | `src/api/leadMining.js` | 52 |
| 797 | [ ] | GET | `/api/manage/lead-mining-agents` | 管理端 | query: params | - | `src/api/leadMiningAgent.js` | 8 |
| 798 | [ ] | GET | `/api/manage/lead-mining-agents/{id}` | 管理端 | path: id | - | `src/api/leadMiningAgent.js` | 11 |
| 799 | [ ] | POST | `/api/manage/lead-mining-agents` | 管理端 | body: data | - | `src/api/leadMiningAgent.js` | 14 |
| 800 | [ ] | PUT | `/api/manage/lead-mining-agents/{id}` | 管理端 | path: id / body: data | - | `src/api/leadMiningAgent.js` | 17 |
| 801 | [ ] | DELETE | `/api/manage/lead-mining-agents/{id}` | 管理端 | path: id | - | `src/api/leadMiningAgent.js` | 20 |
| 802 | [ ] | GET | `/api/manage/leads/rules` | 管理端 | query: params | - | `src/api/leads.js` | 8 |
| 803 | [ ] | POST | `/api/manage/leads/rules` | 管理端 | body: data | - | `src/api/leads.js` | 11 |
| 804 | [ ] | DELETE | `/api/manage/leads/rules/{id}` | 管理端 | path: id | - | `src/api/leads.js` | 14 |
| 805 | [ ] | GET | `/api/manage/leads/notify-routes` | 管理端 | query: params | - | `src/api/leads.js` | 17 |
| 806 | [ ] | POST | `/api/manage/leads/notify-routes` | 管理端 | body: data | - | `src/api/leads.js` | 20 |
| 807 | [ ] | DELETE | `/api/manage/leads/notify-routes/{routeId}` | 管理端 | path: routeId | - | `src/api/leads.js` | 23 |
| 808 | [ ] | GET | `/api/manage/leads/messages` | 管理端 | query: params | - | `src/api/leads.js` | 26 |
| 809 | [ ] | GET | `/api/manage/leads/customers` | 管理端 | query: params | - | `src/api/leads.js` | 29 |
| 810 | [ ] | GET | `/api/manage/leads/judgements/{judgementId}/hits` | 管理端 | path: judgementId | - | `src/api/leads.js` | 32 |
| 811 | [ ] | POST | `/api/manage/leads/archive` | 管理端 | body: data | - | `src/api/leads.js` | 35 |
| 812 | [x] | GET | `/api/live-codes/list` | 用户端 | query: params | - | `src/api/livecode.js` | 4 |
| 813 | [x] | GET | `/api/live-codes/{id}` | 用户端 | path: id | - | `src/api/livecode.js` | 8 |
| 814 | [x] | POST | `/api/live-codes/create` | 用户端 | body: data | - | `src/api/livecode.js` | 12 |
| 815 | [x] | PUT | `/api/live-codes/{id}/update` | 用户端 | path: id / body: data | - | `src/api/livecode.js` | 16 |
| 816 | [x] | DELETE | `/api/live-codes/{id}/delete` | 用户端 | path: id | - | `src/api/livecode.js` | 20 |
| 817 | [x] | GET | `/api/live-codes/{id}/stats` | 用户端 | path: id | - | `src/api/livecode.js` | 24 |
| 818 | [x] | GET | `/api/live-codes/{liveCodeId}/qrcodes` | 用户端 | path: liveCodeId | - | `src/api/livecode.js` | 28 |
| 819 | [x] | POST | `/api/live-codes/{liveCodeId}/qrcodes/create` | 用户端 | path: liveCodeId / body: data | - | `src/api/livecode.js` | 32 |
| 820 | [x] | GET | `/api/live-codes/qrcodes/{qrId}/stats` | 用户端 | path: qrId | - | `src/api/livecode.js` | 36 |
| 821 | [x] | POST | `/api/live-codes/{id}/share` | 用户端 | path: id / body: data | - | `src/api/livecode.js` | 40 |
| 822 | [x] | DELETE | `/api/live-codes/qrcodes/{id}/delete` | 用户端 | path: id | - | `src/api/livecode.js` | 44 |
| 823 | [x] | PUT | `/api/live-codes/qrcodes/{id}/update` | 用户端 | path: id / body: data | - | `src/api/livecode.js` | 48 |
| 824 | [x] | GET | `/api/reports/llm/overview` | 用户端 | query: params | - | `src/api/llmReport.js` | 7 |
| 825 | [x] | GET | `/api/reports/llm/timeseries` | 用户端 | query: params | - | `src/api/llmReport.js` | 11 |
| 826 | [x] | GET | `/api/reports/llm/breakdown` | 用户端 | query: params | - | `src/api/llmReport.js` | 15 |
| 827 | [x] | GET | `/api/reports/llm/errors` | 用户端 | query: params | - | `src/api/llmReport.js` | 19 |
| 828 | [x] | GET | `/api/llm/usage/daily` | 用户端 | body: { window, group_by: groupBy } | - | `src/api/llmRouting.js` | 7 |
| 829 | [x] | GET | `/api/llm/models` | 用户端 | query: params | - | `src/api/llmRouting.js` | 11 |
| 830 | [x] | GET | `/api/llm/models/{name}` | 用户端 | path: name | - | `src/api/llmRouting.js` | 15 |
| 831 | [x] | POST | `/api/llm/models` | 用户端 | body: data | - | `src/api/llmRouting.js` | 19 |
| 832 | [x] | PUT | `/api/llm/models/{name}` | 用户端 | path: name / body: data | - | `src/api/llmRouting.js` | 23 |
| 833 | [x] | DELETE | `/api/llm/models/{name}` | 用户端 | path: name | - | `src/api/llmRouting.js` | 27 |
| 834 | [x] | PUT | `/api/llm/models/{name}` | 用户端 | path: name / body: { enabled: status } | - | `src/api/llmRouting.js` | 31 |
| 835 | [x] | POST | `/api/llm/models/{name}/test` | 用户端 | path: name / body: body | - | `src/api/llmRouting.js` | 35 |
| 836 | [x] | GET | `/api/llm/scene-routing` | 用户端 | - | - | `src/api/llmRouting.js` | 39 |
| 837 | [x] | GET | `/api/llm/scenarios` | 用户端 | - | - | `src/api/llmRouting.js` | 43 |
| 838 | [x] | PUT | `/api/llm/scene-routing` | 用户端 | body: payload | - | `src/api/llmRouting.js` | 48 |
| 839 | [x] | GET | `/api/llm/fallback` | 用户端 | - | - | `src/api/llmRouting.js` | 52 |
| 840 | [x] | GET | `/api/llm/audit` | 用户端 | query: params | - | `src/api/llmRouting.js` | 58 |
| 841 | [x] | GET | `/api/llm/stats` | 用户端 | - | - | `src/api/llmRouting.js` | 62 |
| 842 | [x] | GET | `/api/llm/usage` | 用户端 | body: { window } | - | `src/api/llmRouting.js` | 66 |
| 843 | [x] | GET | `/api/llm/platform-usage` | 用户端 | query: params | - | `src/api/llmRouting.js` | 72 |
| 844 | [x] | GET | `/api/llm/cost-stats` | 用户端 | body: { window } | - | `src/api/llmRouting.js` | 76 |
| 845 | [x] | GET | `/api/llm/health` | 用户端 | - | - | `src/api/llmRouting.js` | 80 |
| 846 | [x] | GET | `/api/llm/model-type-stats` | 用户端 | body: { window } | - | `src/api/llmRouting.js` | 84 |
| 847 | [x] | GET | `/api/llm/egress-audit` | 用户端 | query: params | - | `src/api/llmRouting.js` | 88 |
| 848 | [x] | GET | `/api/llm/egress-alerts` | 用户端 | query: params | - | `src/api/llmRouting.js` | 92 |
| 849 | [x] | GET | `/api/manage/ltc/config` | 管理端 | - | - | `src/api/ltcConfig.js` | 11 |
| 850 | [x] | PUT | `/api/manage/ltc/config` | 管理端 | body: cfg | - | `src/api/ltcConfig.js` | 21 |
| 851 | [x] | GET | `/api/ltc-rates` | 用户端 | - | - | `src/api/ltcRates.js` | 5 |
| 852 | [x] | GET | `/api/marketing-flows` | 用户端 | query: params | - | `src/api/marketingFlow.js` | 4 |
| 853 | [x] | GET | `/api/marketing-flows/{id}` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 7 |
| 854 | [x] | POST | `/api/marketing-flows` | 用户端 | body: data | - | `src/api/marketingFlow.js` | 10 |
| 855 | [x] | PUT | `/api/marketing-flows/{id}` | 用户端 | path: id / body: data | - | `src/api/marketingFlow.js` | 13 |
| 856 | [x] | DELETE | `/api/marketing-flows/{id}` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 16 |
| 857 | [x] | POST | `/api/marketing-flows/{id}/activate` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 19 |
| 858 | [x] | POST | `/api/marketing-flows/{id}/pause` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 22 |
| 859 | [x] | POST | `/api/marketing-flows/{id}/stop` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 25 |
| 860 | [x] | GET | `/api/marketing-flows/{id}/executions` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 28 |
| 861 | [x] | GET | `/api/marketing-flows/{id}/stats` | 用户端 | path: id | - | `src/api/marketingFlow.js` | 31 |
| 862 | [x] | POST | `/api/marketing-flows/{id}/trigger` | 用户端 | path: id / body: {} | - | `src/api/marketingFlow.js` | 48 |
| 863 | [x] | GET | `/api/material/list` | 用户端 | query: params | - | `src/api/material.js` | 4 |
| 864 | [x] | UPLOAD | `/api/material/upload` | 用户端 | body: data | - | `src/api/material.js` | 8 |
| 865 | [x] | DELETE | `/api/material/{id}` | 用户端 | path: id | - | `src/api/material.js` | 12 |
| 866 | [x] | GET | `/api/material/categories` | 用户端 | - | - | `src/api/material.js` | 16 |
| 867 | [x] | POST | `/api/material/categories` | 用户端 | body: data | - | `src/api/material.js` | 20 |
| 868 | [x] | PUT | `/api/material/categories/{id}` | 用户端 | path: id / body: data | - | `src/api/material.js` | 24 |
| 869 | [x] | DELETE | `/api/material/categories/{id}` | 用户端 | path: id | - | `src/api/material.js` | 28 |
| 870 | [x] | GET | `/api/material/selector` | 用户端 | query: params | - | `src/api/material.js` | 32 |
| 871 | [x] | POST | `/api/material/{id}/usage` | 用户端 | path: id | - | `src/api/material.js` | 36 |
| 872 | [x] | GET | `/api/material/stats` | 用户端 | - | - | `src/api/material.js` | 40 |
| 873 | [x] | GET | `/api/mcp/credentials` | 用户端 | - | - | `src/api/mcpCredential.js` | 5 |
| 874 | [x] | POST | `/api/mcp/credentials` | 用户端 | body: data | - | `src/api/mcpCredential.js` | 6 |
| 875 | [x] | PUT | `/api/mcp/credentials/{id}` | 用户端 | path: id / body: data | - | `src/api/mcpCredential.js` | 7 |
| 876 | [x] | DELETE | `/api/mcp/credentials/{id}` | 用户端 | path: id | - | `src/api/mcpCredential.js` | 8 |
| 877 | [x] | GET | `/api/menus` | 用户端 | - | - | `src/api/menu.js` | 12 |
| 878 | [x] | GET | `/api/system/menus` | 用户端 | - | - | `src/api/menu.js` | 17 |
| 879 | [x] | GET | `/api/system/roles/{code}/menus` | 用户端 | path: code | - | `src/api/menu.js` | 22 |
| 880 | [x] | PUT | `/api/system/roles/{code}/menus` | 用户端 | path: code / body: { menu_keys: menuKeys } | - | `src/api/menu.js` | 27 |
| 881 | [ ] | GET | `/api/v1/integrations/merchant-connections` | 用户端 | body: { provider, shop_id } | - | `src/api/merchantConnection.js` | 5 |
| 882 | [ ] | POST | `/api/v1/integrations/merchant-connections/start` | 用户端 | body: { provider, shop_id } | - | `src/api/merchantConnection.js` | 6 |
| 883 | [ ] | POST | `/api/v1/integrations/merchant-connections/complete` | 用户端 | body: { provider, shop_id, code, state } | - | `src/api/merchantConnection.js` | 7 |
| 884 | [ ] | POST | `/api/v1/integrations/merchant-connections/refresh` | 用户端 | body: { provider, shop_id, credential_version } | - | `src/api/merchantConnection.js` | 8 |
| 885 | [ ] | POST | `/api/v1/integrations/merchant-connections/revoke` | 用户端 | body: { provider, shop_id } | - | `src/api/merchantConnection.js` | 9 |
| 886 | [x] | POST | `/api/message-hub/push` | 用户端 | body: data | - | `src/api/messageHub.js` | 5 |
| 887 | [x] | POST | `/api/message-hub/push-batch` | 用户端 | body: data | - | `src/api/messageHub.js` | 9 |
| 888 | [x] | POST | `/api/message-hub/push-from-channel` | 用户端 | body: data | - | `src/api/messageHub.js` | 13 |
| 889 | [x] | GET | `/api/message-hub/list` | 用户端 | query: params | - | `src/api/messageHub.js` | 17 |
| 890 | [x] | GET | `/api/message-hub/{id}` | 用户端 | path: id | - | `src/api/messageHub.js` | 21 |
| 891 | [x] | POST | `/api/message-hub/{ids[0]}/read` | 用户端 | path: ids[0] / body: { ids } | - | `src/api/messageHub.js` | 25 |
| 892 | [x] | POST | `/api/message-hub/{id}/recall` | 用户端 | path: id / body: undefined; config | - | `src/api/messageHub.js` | 39 |
| 893 | [x] | GET | `/api/message-hub/stats` | 用户端 | query: params | - | `src/api/messageHub.js` | 43 |
| 894 | [x] | GET | `/api/message-hub/platforms` | 用户端 | - | - | `src/api/messageHub.js` | 47 |
| 895 | [x] | GET | `/api/module-market/list` | 公开 | query: params / body: config | - | `src/api/moduleMarket.js` | 17 |
| 896 | [x] | GET | `/api/module-market/detail/{key}` | 公开 | path: key | - | `src/api/moduleMarket.js` | 20 |
| 897 | [x] | GET | `/api/module-market/payment-guide` | 公开 | body: undefined; config | - | `src/api/moduleMarket.js` | 23 |
| 898 | [x] | GET | `/api/tenant/regulatory-notice` | 公开 | - | - | `src/api/moduleMarket.js` | 26 |
| 899 | [x] | POST | `/api/module-market/order` | 公开 | body: data | - | `src/api/moduleMarket.js` | 31 |
| 900 | [x] | GET | `/api/module-market/orders` | 公开 | query: params / body: config | - | `src/api/moduleMarket.js` | 36 |
| 901 | [x] | GET | `/api/module-market/orders/{orderNo}` | 公开 | path: orderNo | - | `src/api/moduleMarket.js` | 39 |
| 902 | [x] | GET | `/api/module-market/orders/{orderNo}/pay-status` | 公开 | path: orderNo / body: undefined; config | - | `src/api/moduleMarket.js` | 43 |
| 903 | [x] | POST | `/api/module-market/orders/{orderNo}/pay` | 公开 | path: orderNo | - | `src/api/moduleMarket.js` | 48 |
| 904 | [x] | GET | `/api/subscription/status` | 用户端 | body: undefined; config | - | `src/api/moduleMarket.js` | 56 |
| 905 | [x] | POST | `/api/subscription/renew` | 用户端 | body: data | - | `src/api/moduleMarket.js` | 59 |
| 906 | [x] | GET | `/api/modules/my` | 用户端 | - | - | `src/api/moduleMarket.js` | 64 |
| 907 | [x] | POST | `/api/modules/sync` | 用户端 | body: undefined; config | - | `src/api/moduleMarket.js` | 67 |
| 908 | [x] | GET | `/api/modules/sync-logs` | 用户端 | query: params / body: config | - | `src/api/moduleMarket.js` | 70 |
| 909 | [x] | GET | `/api/llm/wallet` | 用户端 | body: undefined; config | - | `src/api/moduleMarket.js` | 78 |
| 910 | [x] | GET | `/api/llm/plans` | 用户端 | body: undefined; config | - | `src/api/moduleMarket.js` | 81 |
| 911 | [x] | POST | `/api/llm/recharge` | 用户端 | body: data | - | `src/api/moduleMarket.js` | 84 |
| 912 | [x] | GET | `/api/monitor/trace-tree` | 用户端 | query: params | - | `src/api/monitor.js` | 5 |
| 913 | [x] | GET | `/api/monitor/traces` | 用户端 | query: params | - | `src/api/monitor.js` | 8 |
| 914 | [x] | GET | `/api/monitor/lifecycle` | 用户端 | query: params | - | `src/api/monitor.js` | 11 |
| 915 | [x] | GET | `/api/monitor/health` | 用户端 | - | - | `src/api/monitor.js` | 14 |
| 916 | [x] | GET | `/api/monitor/node-health` | 用户端 | - | - | `src/api/monitor.js` | 17 |
| 917 | [x] | GET | `/api/monitor/latency` | 用户端 | - | - | `src/api/monitor.js` | 20 |
| 918 | [x] | GET | `/api/monitor/anomalies` | 用户端 | - | - | `src/api/monitor.js` | 23 |
| 919 | [x] | GET | `/api/monitor/trace-eval/logs` | 用户端 | query: params | - | `src/api/monitor.js` | 26 |
| 920 | [x] | GET | `/api/monitor/knowledge-weights` | 用户端 | query: params | - | `src/api/monitor.js` | 29 |
| 921 | [x] | POST | `/api/monitor/trace-eval/trigger` | 用户端 | query: params / body: { params } | - | `src/api/monitor.js` | 32 |
| 922 | [x] | GET | `/api/rag/recall/snapshot` | 用户端 | - | - | `src/api/monitor.js` | 36 |
| 923 | [x] | GET | `/api/rag/recall/snapshots` | 用户端 | query: params | - | `src/api/monitor.js` | 39 |
| 924 | [x] | POST | `/api/rag/recall/collect` | 用户端 | body: params | - | `src/api/monitor.js` | 42 |
| 925 | [x] | POST | `/api/rag/recall/start` | 用户端 | - | - | `src/api/monitor.js` | 45 |
| 926 | [x] | POST | `/api/rag/recall/stop` | 用户端 | - | - | `src/api/monitor.js` | 48 |
| 927 | [x] | GET | `/api/rag/recall/metrics` | 用户端 | query: params | - | `src/api/monitor.js` | 51 |
| 928 | [x] | GET | `/api/rag/recall/low-recall` | 用户端 | query: params | - | `src/api/monitor.js` | 54 |
| 929 | [x] | GET | `/api/auth/notifications` | 用户端 | query: params | - | `src/api/notification.js` | 9 |
| 930 | [x] | POST | `/api/auth/notifications/{id}/read` | 用户端 | path: id | - | `src/api/notification.js` | 11 |
| 931 | [x] | POST | `/api/auth/notifications/read-all` | 用户端 | - | - | `src/api/notification.js` | 13 |
| 932 | [x] | GET | `/api/auth/notifications/unread-count` | 用户端 | - | - | `src/api/notification.js` | 15 |
| 933 | [x] | POST | `/api/objection/handle` | 用户端 | body: data | - | `src/api/objection.js` | 4 |
| 934 | [x] | POST | `/api/objection/classify` | 用户端 | body: data | - | `src/api/objection.js` | 8 |
| 935 | [x] | GET | `/api/objection/categories` | 用户端 | - | - | `src/api/objection.js` | 12 |
| 936 | [x] | POST | `/api/objection/usage` | 用户端 | body: data | - | `src/api/objection.js` | 16 |
| 937 | [x] | GET | `/api/obs/config` | 用户端 | query: params | - | `src/api/obs.js` | 4 |
| 938 | [x] | GET | `/api/obs/config/{id}` | 用户端 | path: id | - | `src/api/obs.js` | 8 |
| 939 | [x] | POST | `/api/obs/config` | 用户端 | body: data | - | `src/api/obs.js` | 12 |
| 940 | [x] | PUT | `/api/obs/config/{id}` | 用户端 | path: id / body: data | - | `src/api/obs.js` | 16 |
| 941 | [x] | DELETE | `/api/obs/config/{id}` | 用户端 | path: id | - | `src/api/obs.js` | 20 |
| 942 | [x] | POST | `/api/obs/config/{id}/test` | 用户端 | path: id | - | `src/api/obs.js` | 24 |
| 943 | [x] | POST | `/api/obs/config/{id}/default` | 用户端 | path: id | - | `src/api/obs.js` | 28 |
| 944 | [x] | GET | `/api/obs/config/default` | 用户端 | - | - | `src/api/obs.js` | 32 |
| 945 | [x] | GET | `/api/observability/dashboard` | 用户端 | body: { window } | - | `src/api/observabilityDashboard.js` | 9 |
| 946 | [x] | GET | `/api/customer/oneid/list` | 用户端 | query: params | - | `src/api/oneid.js` | 4 |
| 947 | [x] | GET | `/api/customer/oneid/conflicts` | 用户端 | query: params | - | `src/api/oneid.js` | 8 |
| 948 | [x] | POST | `/api/customer/oneid/merge` | 用户端 | body: data | - | `src/api/oneid.js` | 12 |
| 949 | [x] | POST | `/api/customer/oneid/conflicts/{id}/resolve` | 用户端 | path: id / body: data | - | `src/api/oneid.js` | 16 |
| 950 | [x] | GET | `/api/customer-oneid/{customerId}/identities` | 用户端 | path: customerId | - | `src/api/oneid.js` | 20 |
| 951 | [x] | POST | `/api/customer-oneid/{customerId}/identities` | 用户端 | path: customerId / body: data | - | `src/api/oneid.js` | 24 |
| 952 | [x] | POST | `/api/customer/oneid/resolve` | 用户端 | body: data | - | `src/api/oneid.js` | 28 |
| 953 | [x] | GET | `/api/customer/oneid/stats` | 用户端 | - | - | `src/api/oneid.js` | 32 |
| 954 | [x] | GET | `/api/oneid/merge-rules` | 用户端 | - | - | `src/api/oneid.js` | 36 |
| 955 | [x] | POST | `/api/oneid/merge-rules` | 用户端 | body: data | - | `src/api/oneid.js` | 40 |
| 956 | [x] | GET | `/api/operation-logs` | 用户端 | query: params | - | `src/api/operationLog.js` | 4 |
| 957 | [x] | GET | `/api/operation-logs/{id}` | 用户端 | path: id | - | `src/api/operationLog.js` | 7 |
| 958 | [x] | GET | `/api/operation-logs/statistics` | 用户端 | query: params | - | `src/api/operationLog.js` | 10 |
| 959 | [x] | GET | `/api/operation-logs/export` | 用户端 | query: params | - | `src/api/operationLog.js` | 13 |
| 960 | [x] | POST | `/api/operation-logs/clean` | 用户端 | body: { before_date: beforeDate } | - | `src/api/operationLog.js` | 18 |
| 961 | [x] | GET | `/api/manage/order-drafts` | 管理端 | query: params / body: SILENT | - | `src/api/orderDraft.js` | 32 |
| 962 | [x] | GET | `/api/manage/order-drafts/{id}` | 管理端 | path: id / body: undefined; SILENT | - | `src/api/orderDraft.js` | 36 |
| 963 | [x] | PATCH | `/api/manage/order-drafts/{id}` | 管理端 | path: id / body: updates | - | `src/api/orderDraft.js` | 43 |
| 964 | [x] | POST | `/api/manage/order-drafts/{id}/confirm` | 管理端 | path: id | - | `src/api/orderDraft.js` | 50 |
| 965 | [x] | POST | `/api/manage/order-drafts/{id}/cancel` | 管理端 | path: id / body: { reason } | - | `src/api/orderDraft.js` | 55 |
| 966 | [x] | GET | `/api/agent/order-drafts/stats` | 用户端 | body: undefined; SILENT | - | `src/api/orderDraft.js` | 62 |
| 967 | [x] | PUT | `/api/system/permissions/{id}/enabled` | 用户端 | path: id / body: { enabled } | - | `src/api/permission.js` | 4 |
| 968 | [x] | PUT | `/api/system/permissions/{id}/password` | 用户端 | path: id / body: { password } | - | `src/api/permission.js` | 8 |
| 969 | [x] | GET | `/api/system/permissions/audit-logs` | 用户端 | query: params | - | `src/api/permission.js` | 12 |
| 970 | [x] | GET | `/api/analytics/persona/staffs` | 用户端 | - | - | `src/api/persona.js` | 4 |
| 971 | [x] | GET | `/api/analytics/persona/staffs/{staffId}` | 用户端 | path: staffId | - | `src/api/persona.js` | 8 |
| 972 | [x] | GET | `/api/platform-accounts` | 用户端 | query: params | - | `src/api/platformAccount.js` | 5 |
| 973 | [x] | GET | `/api/platform-accounts/platforms` | 用户端 | - | - | `src/api/platformAccount.js` | 9 |
| 974 | [x] | GET | `/api/platform-accounts/{id}` | 用户端 | path: id | - | `src/api/platformAccount.js` | 13 |
| 975 | [x] | POST | `/api/platform-accounts` | 用户端 | body: data | - | `src/api/platformAccount.js` | 17 |
| 976 | [x] | PUT | `/api/platform-accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/platformAccount.js` | 21 |
| 977 | [x] | DELETE | `/api/platform-accounts/{id}` | 用户端 | path: id | - | `src/api/platformAccount.js` | 25 |
| 978 | [x] | POST | `/api/platform-accounts/{id}/login` | 用户端 | path: id / body: data | - | `src/api/platformAccount.js` | 29 |
| 979 | [x] | GET | `/api/platform-accounts/{id}/status` | 用户端 | path: id / body: undefined | - | `src/api/platformAccount.js` | 35 |
| 980 | [x] | GET | `/api/qq/accounts` | 用户端 | query: params | - | `src/api/qqBot.js` | 4 |
| 981 | [x] | GET | `/api/qq/accounts/{id}` | 用户端 | path: id | - | `src/api/qqBot.js` | 8 |
| 982 | [x] | POST | `/api/qq/accounts` | 用户端 | body: data | - | `src/api/qqBot.js` | 12 |
| 983 | [x] | PUT | `/api/qq/accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/qqBot.js` | 16 |
| 984 | [x] | DELETE | `/api/qq/accounts/{id}` | 用户端 | path: id | - | `src/api/qqBot.js` | 20 |
| 985 | [x] | POST | `/api/qq/accounts/{id}/test-send` | 用户端 | path: id / body: data | - | `src/api/qqBot.js` | 24 |
| 986 | [x] | POST | `/api/qq/accounts/{id}/verify-callback` | 用户端 | path: id / body: {} | - | `src/api/qqBot.js` | 28 |
| 987 | [x] | POST | `/api/rag-config/products` | 用户端 | body: data | - | `src/api/ragProductConfig.js` | 12 |
| 988 | [x] | GET | `/api/rag-config/products` | 用户端 | query: params | - | `src/api/ragProductConfig.js` | 21 |
| 989 | [x] | GET | `/api/rag-config/products` | 用户端 | query: params | - | `src/api/ragProductConfig.js` | 25 |
| 990 | [x] | PUT | `/api/rag-config/products/{id}` | 用户端 | path: id / body: data | - | `src/api/ragProductConfig.js` | 29 |
| 991 | [x] | DELETE | `/api/rag-config/products/{id}` | 用户端 | path: id | - | `src/api/ragProductConfig.js` | 33 |
| 992 | [x] | GET | `/api/rag-config/accounts/config` | 用户端 | query: params | - | `src/api/ragProductConfig.js` | 37 |
| 993 | [x] | PUT | `/api/rag-config/accounts/config` | 用户端 | body: data | - | `src/api/ragProductConfig.js` | 41 |
| 994 | [x] | POST | `/api/rag-config/process-message` | 用户端 | body: data | - | `src/api/ragProductConfig.js` | 45 |
| 995 | [x] | GET | `/api/reach/pipelines` | 用户端 | query: params | - | `src/api/reachPipeline.js` | 5 |
| 996 | [x] | POST | `/api/reach/pipelines` | 用户端 | body: data | - | `src/api/reachPipeline.js` | 8 |
| 997 | [x] | GET | `/api/reach/pipelines/{id}` | 用户端 | path: id | - | `src/api/reachPipeline.js` | 11 |
| 998 | [x] | PUT | `/api/reach/pipelines/{id}` | 用户端 | path: id / body: data | - | `src/api/reachPipeline.js` | 14 |
| 999 | [x] | DELETE | `/api/reach/pipelines/{id}` | 用户端 | path: id | - | `src/api/reachPipeline.js` | 17 |
| 1000 | [x] | POST | `/api/reach/pipelines/{id}/pause` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 20 |
| 1001 | [x] | POST | `/api/reach/pipelines/{id}/resume` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 23 |
| 1002 | [x] | POST | `/api/reach/pipelines/{id}/archive` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 26 |
| 1003 | [x] | GET | `/api/reach/jobs` | 用户端 | query: params | - | `src/api/reachPipeline.js` | 30 |
| 1004 | [x] | POST | `/api/reach/jobs` | 用户端 | body: data | - | `src/api/reachPipeline.js` | 33 |
| 1005 | [x] | GET | `/api/reach/jobs/{id}` | 用户端 | path: id | - | `src/api/reachPipeline.js` | 36 |
| 1006 | [x] | POST | `/api/reach/jobs/{id}/cancel` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 39 |
| 1007 | [x] | POST | `/api/reach/jobs/{id}/retry` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 42 |
| 1008 | [x] | POST | `/api/reach/jobs/{id}/execute` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 45 |
| 1009 | [x] | GET | `/api/reach/stats` | 用户端 | query: params | - | `src/api/reachPipeline.js` | 49 |
| 1010 | [x] | POST | `/api/reach/rate-limit/reset` | 用户端 | query: channel / body: {}; { params: { channel } } | - | `src/api/reachPipeline.js` | 52 |
| 1011 | [x] | GET | `/api/reach/deferred-outbound` | 用户端 | query: params | - | `src/api/reachPipeline.js` | 58 |
| 1012 | [x] | POST | `/api/reach/deferred-outbound/{id}/cancel` | 用户端 | path: id / body: {} | - | `src/api/reachPipeline.js` | 63 |
| 1013 | [x] | GET | `/api/system/roles` | 用户端 | - | - | `src/api/role.js` | 10 |
| 1014 | [x] | GET | `/api/system/roles/{code}` | 用户端 | path: code | - | `src/api/role.js` | 15 |
| 1015 | [x] | GET | `/api/system/roles/{code}/members` | 用户端 | path: code / query: params | - | `src/api/role.js` | 22 |
| 1016 | [x] | GET | `/api/config/runtime` | 用户端 | query: groups | - | `src/api/runtimeConfig.js` | 13 |
| 1017 | [x] | GET | `/api/config/dictionaries/{parent}` | 用户端 | path: parent | - | `src/api/runtimeConfig.js` | 23 |
| 1018 | [x] | GET | `/api/manage/dictionaries` | 管理端 | - | - | `src/api/runtimeConfig.js` | 28 |
| 1019 | [x] | GET | `/api/manage/dictionaries/{parent}` | 管理端 | path: parent | - | `src/api/runtimeConfig.js` | 29 |
| 1020 | [x] | PUT | `/api/manage/dictionaries/{parent}/items` | 管理端 | path: parent / body: item | - | `src/api/runtimeConfig.js` | 30 |
| 1021 | [x] | PUT | `/api/manage/dictionaries/{parent}/transitions` | 管理端 | path: parent / body: { transitions } | - | `src/api/runtimeConfig.js` | 32 |
| 1022 | [x] | GET | `/api/sales-workbench/overview` | 用户端 | body: { sales_id: salesId } | - | `src/api/salesWorkbench.js` | 24 |
| 1023 | [x] | GET | `/api/sales-workbench/team-dashboard` | 用户端 | body: { days } | - | `src/api/salesWorkbench.js` | 30 |
| 1024 | [x] | GET | `/api/sales-workbench/champion` | 用户端 | body: { days } | - | `src/api/salesWorkbench.js` | 37 |
| 1025 | [x] | GET | `/api/sales-workbench/quick-actions` | 用户端 | - | - | `src/api/salesWorkbench.js` | 43 |
| 1026 | [x] | GET | `/api/script-library/{scriptId}/versions` | 用户端 | path: scriptId | - | `src/api/scriptAb.js` | 4 |
| 1027 | [x] | POST | `/api/script-library/{scriptId}/versions` | 用户端 | path: scriptId / body: data | - | `src/api/scriptAb.js` | 5 |
| 1028 | [x] | PUT | `/api/script-library/{scriptId}/versions/{versionId}/activate` | 用户端 | path: scriptId, versionId | - | `src/api/scriptAb.js` | 7 |
| 1029 | [x] | POST | `/api/script-library/{scriptId}/expire` | 用户端 | path: scriptId / body: data | - | `src/api/scriptAb.js` | 8 |
| 1030 | [x] | GET | `/api/script-library/{scriptId}/ab-stats` | 用户端 | path: scriptId / query: params | - | `src/api/scriptAb.js` | 9 |
| 1031 | [x] | PUT | `/api/script-library/{scriptId}/ab-config` | 用户端 | path: scriptId / body: data | - | `src/api/scriptAb.js` | 10 |
| 1032 | [x] | POST | `/api/script-ab/conversion` | 用户端 | body: data | - | `src/api/scriptAb.js` | 11 |
| 1033 | [x] | GET | `/api/scripts` | 用户端 | query: params | - | `src/api/scriptTemplate.js` | 4 |
| 1034 | [x] | GET | `/api/scripts/{id}` | 用户端 | path: id | - | `src/api/scriptTemplate.js` | 7 |
| 1035 | [x] | POST | `/api/scripts` | 用户端 | body: data | - | `src/api/scriptTemplate.js` | 10 |
| 1036 | [x] | PUT | `/api/scripts/{id}` | 用户端 | path: id / body: data | - | `src/api/scriptTemplate.js` | 13 |
| 1037 | [x] | DELETE | `/api/scripts/{id}` | 用户端 | path: id | - | `src/api/scriptTemplate.js` | 16 |
| 1038 | [x] | GET | `/api/scripts/categories` | 用户端 | - | - | `src/api/scriptTemplate.js` | 19 |
| 1039 | [x] | GET | `/api/scripts/search` | 用户端 | query: params | - | `src/api/scriptTemplate.js` | 22 |
| 1040 | [x] | GET | `/api/scripts/public` | 用户端 | - | - | `src/api/scriptTemplate.js` | 25 |
| 1041 | [x] | POST | `/api/scripts/recommend` | 用户端 | body: data | - | `src/api/scriptTemplate.js` | 28 |
| 1042 | [x] | POST | `/api/security/audit` | 用户端 | body: data | - | `src/api/securityAudit.js` | 4 |
| 1043 | [x] | GET | `/api/security/audit/list` | 用户端 | query: params | - | `src/api/securityAudit.js` | 8 |
| 1044 | [x] | GET | `/api/security/audit/{id}` | 用户端 | path: id | - | `src/api/securityAudit.js` | 12 |
| 1045 | [x] | GET | `/api/shortlink/list` | 用户端 | query: params | - | `src/api/shortLink.js` | 5 |
| 1046 | [x] | GET | `/api/shortlink/{id}` | 用户端 | path: id | - | `src/api/shortLink.js` | 9 |
| 1047 | [x] | POST | `/api/shortlink/create` | 用户端 | body: data | - | `src/api/shortLink.js` | 13 |
| 1048 | [x] | PUT | `/api/shortlink/update` | 用户端 | body: data | - | `src/api/shortLink.js` | 17 |
| 1049 | [x] | DELETE | `/api/shortlink/delete/{id}` | 用户端 | path: id | - | `src/api/shortLink.js` | 21 |
| 1050 | [x] | POST | `/api/shortlink/access` | 用户端 | body: data | - | `src/api/shortLink.js` | 25 |
| 1051 | [x] | POST | `/api/shortlink/generate` | 用户端 | body: data | - | `src/api/shortLink.js` | 29 |
| 1052 | [x] | GET | `/api/shortlink/{id}/stats` | 用户端 | path: id / query: params | - | `src/api/shortLink.js` | 33 |
| 1053 | [x] | GET | `/api/shortlink/stats/all` | 用户端 | query: params | - | `src/api/shortLink.js` | 37 |
| 1054 | [x] | POST | `/api/shortlink/{id}/share` | 用户端 | path: id / body: data | - | `src/api/shortLink.js` | 41 |
| 1055 | [x] | GET | `/api/sms/config` | 用户端 | - | - | `src/api/sms.js` | 5 |
| 1056 | [x] | POST | `/api/sms/config` | 用户端 | body: data | - | `src/api/sms.js` | 8 |
| 1057 | [x] | GET | `/api/sms/list` | 用户端 | query: params | - | `src/api/sms.js` | 12 |
| 1058 | [x] | GET | `/api/sms/detail/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 15 |
| 1059 | [x] | POST | `/api/sms/resend/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 18 |
| 1060 | [x] | POST | `/api/sms/send` | 用户端 | body: data | - | `src/api/sms.js` | 21 |
| 1061 | [x] | GET | `/api/sms/draft/list` | 用户端 | query: params | - | `src/api/sms.js` | 25 |
| 1062 | [x] | GET | `/api/sms/draft/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 28 |
| 1063 | [x] | POST | `/api/sms/draft` | 用户端 | body: data | - | `src/api/sms.js` | 31 |
| 1064 | [x] | PUT | `/api/sms/draft/{id}` | 用户端 | path: id / body: data | - | `src/api/sms.js` | 34 |
| 1065 | [x] | DELETE | `/api/sms/draft/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 37 |
| 1066 | [x] | POST | `/api/sms/draft/{id}/send` | 用户端 | path: id / body: data | - | `src/api/sms.js` | 40 |
| 1067 | [x] | GET | `/api/sms/job/list` | 用户端 | query: params | - | `src/api/sms.js` | 44 |
| 1068 | [x] | GET | `/api/sms/job/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 47 |
| 1069 | [x] | POST | `/api/sms/job/{id}/pause` | 用户端 | path: id | - | `src/api/sms.js` | 50 |
| 1070 | [x] | POST | `/api/sms/job/{id}/resume` | 用户端 | path: id | - | `src/api/sms.js` | 53 |
| 1071 | [x] | POST | `/api/sms/job/{id}/stop` | 用户端 | path: id | - | `src/api/sms.js` | 56 |
| 1072 | [x] | POST | `/api/sms/job` | 用户端 | body: data | - | `src/api/sms.js` | 59 |
| 1073 | [x] | DELETE | `/api/sms/job/{id}` | 用户端 | path: id | - | `src/api/sms.js` | 62 |
| 1074 | [x] | GET | `/api/sms/job/{id}/records` | 用户端 | path: id / query: params | - | `src/api/sms.js` | 65 |
| 1075 | [x] | GET | `/api/sop` | 用户端 | query: params | - | `src/api/sopAgent.js` | 5 |
| 1076 | [x] | POST | `/api/sop` | 用户端 | body: data | - | `src/api/sopAgent.js` | 9 |
| 1077 | [x] | GET | `/api/sop/stats` | 用户端 | - | - | `src/api/sopAgent.js` | 13 |
| 1078 | [x] | GET | `/api/sop/match` | 用户端 | query: params | - | `src/api/sopAgent.js` | 17 |
| 1079 | [x] | GET | `/api/sop/executions` | 用户端 | query: params | - | `src/api/sopAgent.js` | 21 |
| 1080 | [x] | GET | `/api/sop/executions/{id}` | 用户端 | path: id | - | `src/api/sopAgent.js` | 25 |
| 1081 | [x] | POST | `/api/sop/executions/{id}/pause` | 用户端 | path: id | - | `src/api/sopAgent.js` | 29 |
| 1082 | [x] | POST | `/api/sop/executions/{id}/resume` | 用户端 | path: id | - | `src/api/sopAgent.js` | 33 |
| 1083 | [x] | POST | `/api/sop/executions/{id}/cancel` | 用户端 | path: id | - | `src/api/sopAgent.js` | 37 |
| 1084 | [x] | GET | `/api/sop/{id}` | 用户端 | path: id | - | `src/api/sopAgent.js` | 41 |
| 1085 | [x] | PUT | `/api/sop/{id}` | 用户端 | path: id / body: data | - | `src/api/sopAgent.js` | 45 |
| 1086 | [x] | DELETE | `/api/sop/{id}` | 用户端 | path: id | - | `src/api/sopAgent.js` | 49 |
| 1087 | [x] | POST | `/api/sop/{id}/activate` | 用户端 | path: id | - | `src/api/sopAgent.js` | 53 |
| 1088 | [x] | POST | `/api/sop/{id}/deactivate` | 用户端 | path: id | - | `src/api/sopAgent.js` | 57 |
| 1089 | [x] | POST | `/api/sop/execute` | 用户端 | body: data | - | `src/api/sopAgent.js` | 61 |
| 1090 | [x] | POST | `/api/sop/step` | 用户端 | body: data | - | `src/api/sopAgent.js` | 65 |
| 1091 | [x] | GET | `/api/sop-templates` | 用户端 | query: params | - | `src/api/sopTemplate.js` | 5 |
| 1092 | [x] | GET | `/api/sop-templates/{id}` | 用户端 | path: id | - | `src/api/sopTemplate.js` | 9 |
| 1093 | [x] | POST | `/api/sop-templates` | 用户端 | body: data | - | `src/api/sopTemplate.js` | 13 |
| 1094 | [x] | PUT | `/api/sop-templates/{id}` | 用户端 | path: id / body: data | - | `src/api/sopTemplate.js` | 17 |
| 1095 | [x] | PATCH | `/api/sop-templates/{id}/toggle` | 用户端 | path: id / body: { enabled } | - | `src/api/sopTemplate.js` | 21 |
| 1096 | [x] | DELETE | `/api/sop-templates/{id}` | 用户端 | path: id | - | `src/api/sopTemplate.js` | 25 |
| 1097 | [x] | POST | `/api/sop-templates/match` | 用户端 | body: data | - | `src/api/sopTemplate.js` | 29 |
| 1098 | [x] | GET | `/api/system/info` | 用户端 | - | - | `src/api/stats.js` | 7 |
| 1099 | [x] | GET | `/api/system/info` | 用户端 | body: config | - | `src/api/system.js` | 6 |
| 1100 | [x] | GET | `/api/system/config` | 用户端 | - | - | `src/api/system.js` | 9 |
| 1101 | [x] | POST | `/api/system/config` | 用户端 | body: data | - | `src/api/system.js` | 12 |
| 1102 | [x] | GET | `/api/system/users` | 用户端 | query: params | - | `src/api/systemUser.js` | 4 |
| 1103 | [x] | GET | `/api/system/users/{id}` | 用户端 | path: id | - | `src/api/systemUser.js` | 8 |
| 1104 | [x] | POST | `/api/system/users` | 用户端 | body: data | - | `src/api/systemUser.js` | 12 |
| 1105 | [x] | PUT | `/api/system/users/{id}` | 用户端 | path: id / body: data | - | `src/api/systemUser.js` | 16 |
| 1106 | [x] | DELETE | `/api/system/users/{id}` | 用户端 | path: id | - | `src/api/systemUser.js` | 20 |
| 1107 | [x] | GET | `/api/session-tags` | 用户端 | query: params | - | `src/api/tagSegmentation.js` | 5 |
| 1108 | [x] | PUT | `/api/session-tags/{id}` | 用户端 | path: id / body: body | - | `src/api/tagSegmentation.js` | 12 |
| 1109 | [x] | POST | `/api/session-tags` | 用户端 | body: data | - | `src/api/tagSegmentation.js` | 16 |
| 1110 | [x] | DELETE | `/api/session-tags/{id}` | 用户端 | path: id | - | `src/api/tagSegmentation.js` | 20 |
| 1111 | [x] | GET | `/api/customer-360/tag-rules` | 用户端 | query: params | - | `src/api/tagSegmentation.js` | 24 |
| 1112 | [x] | POST | `/api/customer-360/tag-rules` | 用户端 | body: data | - | `src/api/tagSegmentation.js` | 28 |
| 1113 | [x] | PUT | `/api/customer-360/tag-rules/{id}` | 用户端 | path: id / body: data | - | `src/api/tagSegmentation.js` | 32 |
| 1114 | [x] | DELETE | `/api/customer-360/tag-rules/{id}` | 用户端 | path: id | - | `src/api/tagSegmentation.js` | 36 |
| 1115 | [x] | GET | `/api/user-segment/layers` | 用户端 | - | - | `src/api/tagSegmentation.js` | 40 |
| 1116 | [x] | GET | `/api/customer-360/tag-stats` | 用户端 | query: params | - | `src/api/tagSegmentation.js` | 44 |
| 1117 | [x] | GET | `/api/telegram/accounts` | 用户端 | query: params | - | `src/api/telegram.js` | 4 |
| 1118 | [x] | GET | `/api/telegram/accounts/{id}` | 用户端 | path: id | - | `src/api/telegram.js` | 8 |
| 1119 | [x] | POST | `/api/telegram/accounts` | 用户端 | body: data | - | `src/api/telegram.js` | 12 |
| 1120 | [x] | PUT | `/api/telegram/accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/telegram.js` | 16 |
| 1121 | [x] | DELETE | `/api/telegram/accounts/{id}` | 用户端 | path: id | - | `src/api/telegram.js` | 20 |
| 1122 | [x] | POST | `/api/telegram/accounts/{id}/register-webhook` | 用户端 | path: id / body: data | - | `src/api/telegram.js` | 24 |
| 1123 | [x] | POST | `/api/telegram/accounts/{id}/test-send` | 用户端 | path: id / body: data | - | `src/api/telegram.js` | 28 |
| 1124 | [x] | GET | `/api/telegram/gates` | 用户端 | query: params | - | `src/api/telegram.js` | 34 |
| 1125 | [x] | POST | `/api/telegram/gates` | 用户端 | body: data | - | `src/api/telegram.js` | 38 |
| 1126 | [x] | PUT | `/api/telegram/gates/{id}` | 用户端 | path: id / body: data | - | `src/api/telegram.js` | 42 |
| 1127 | [x] | DELETE | `/api/telegram/gates/{id}` | 用户端 | path: id | - | `src/api/telegram.js` | 46 |
| 1128 | [x] | GET | `/api/telegram/gates/{id}/members` | 用户端 | path: id / query: params | - | `src/api/telegram.js` | 50 |
| 1129 | [x] | POST | `/api/telegram/gates/{id}/members/{memberId}/authorize` | 用户端 | path: id, memberId | - | `src/api/telegram.js` | 54 |
| 1130 | [x] | GET | `/api/template-market/list` | 用户端 | query: params / body: config | - | `src/api/templateMarket.js` | 15 |
| 1131 | [x] | GET | `/api/template-market/categories` | 用户端 | body: undefined; config | - | `src/api/templateMarket.js` | 18 |
| 1132 | [x] | GET | `/api/template-market/detail/{id}` | 用户端 | path: id | - | `src/api/templateMarket.js` | 22 |
| 1133 | [x] | POST | `/api/template-market/entries` | 用户端 | body: data | - | `src/api/templateMarket.js` | 28 |
| 1134 | [x] | GET | `/api/template-market/my/submissions` | 用户端 | body: undefined; config | - | `src/api/templateMarket.js` | 32 |
| 1135 | [x] | GET | `/api/template-market/my/orders` | 用户端 | body: undefined; config | - | `src/api/templateMarket.js` | 36 |
| 1136 | [x] | GET | `/api/template-market/my/owned` | 用户端 | body: undefined; config | - | `src/api/templateMarket.js` | 40 |
| 1137 | [x] | POST | `/api/template-market/entries/{entryId}/order` | 用户端 | path: entryId / body: data \|\| {} | - | `src/api/templateMarket.js` | 44 |
| 1138 | [x] | POST | `/api/template-market/orders/{orderNo}/cancel` | 用户端 | path: orderNo | - | `src/api/templateMarket.js` | 48 |
| 1139 | [x] | GET | `/api/template-market/admin/entries` | 用户端 | query: params / body: config | - | `src/api/templateMarket.js` | 53 |
| 1140 | [x] | POST | `/api/template-market/admin/entries/{entryId}/review` | 用户端 | path: entryId / body: data | - | `src/api/templateMarket.js` | 57 |
| 1141 | [x] | GET | `/api/template-market/admin/orders` | 用户端 | query: params / body: config | - | `src/api/templateMarket.js` | 60 |
| 1142 | [x] | POST | `/api/template-market/admin/orders/{orderNo}/mark-paid` | 用户端 | path: orderNo | - | `src/api/templateMarket.js` | 64 |
| 1143 | [x] | GET | `/api/tenant/info` | 用户端 | - | - | `src/api/tenant.js` | 8 |
| 1144 | [x] | GET | `/api/tiktok-card/list` | 用户端 | query: params | - | `src/api/tiktokCard.js` | 4 |
| 1145 | [x] | GET | `/api/tiktok-card/{id}` | 用户端 | path: id | - | `src/api/tiktokCard.js` | 8 |
| 1146 | [x] | POST | `/api/tiktok-card` | 用户端 | body: data | - | `src/api/tiktokCard.js` | 12 |
| 1147 | [x] | PUT | `/api/tiktok-card/{data_id}` | 用户端 | path: data_id / body: data | - | `src/api/tiktokCard.js` | 16 |
| 1148 | [x] | DELETE | `/api/tiktok-card/{id}` | 用户端 | path: id | - | `src/api/tiktokCard.js` | 20 |
| 1149 | [x] | POST | `/api/tiktok-card/generate-short-link` | 用户端 | body: { card_id: cardId } | - | `src/api/tiktokCard.js` | 24 |
| 1150 | [x] | GET | `/api/tiktok-card/stats/overall` | 用户端 | query: params | - | `src/api/tiktokCard.js` | 28 |
| 1151 | [x] | GET | `/api/tiktok-card/{cardId}/stats` | 用户端 | path: cardId / query: params | - | `src/api/tiktokCard.js` | 32 |
| 1152 | [x] | GET | `/api/admin/tuning/confidence/signals` | 用户端 | query: params | - | `src/api/tuning.js` | 4 |
| 1153 | [x] | GET | `/api/admin/tuning/confidence/signals/{id}` | 用户端 | path: id | - | `src/api/tuning.js` | 7 |
| 1154 | [x] | GET | `/api/admin/tuning/confidence/signals/stats` | 用户端 | query: params | - | `src/api/tuning.js` | 10 |
| 1155 | [x] | GET | `/api/admin/tuning/confidence/calibrations` | 用户端 | query: params | - | `src/api/tuning.js` | 13 |
| 1156 | [x] | GET | `/api/admin/tuning/confidence/policies` | 用户端 | query: params | - | `src/api/tuning.js` | 16 |
| 1157 | [x] | PUT | `/api/admin/tuning/confidence/policies` | 用户端 | body: data | - | `src/api/tuning.js` | 19 |
| 1158 | [x] | GET | `/api/admin/tuning/humanize/scores` | 用户端 | query: params | - | `src/api/tuning.js` | 23 |
| 1159 | [x] | GET | `/api/admin/tuning/humanize/scores/stats` | 用户端 | query: params | - | `src/api/tuning.js` | 26 |
| 1160 | [x] | GET | `/api/admin/tuning/humanize/baselines` | 用户端 | query: params | - | `src/api/tuning.js` | 29 |
| 1161 | [x] | GET | `/api/admin/tuning/humanize/low-quality` | 用户端 | query: params | - | `src/api/tuning.js` | 32 |
| 1162 | [x] | GET | `/api/admin/tuning/feedback/events` | 用户端 | query: params | - | `src/api/tuning.js` | 36 |
| 1163 | [x] | GET | `/api/admin/tuning/feedback/events/stats` | 用户端 | query: params | - | `src/api/tuning.js` | 39 |
| 1164 | [x] | GET | `/api/admin/tuning/feedback/dialogues` | 用户端 | query: params | - | `src/api/tuning.js` | 42 |
| 1165 | [x] | GET | `/api/admin/tuning/prompt/candidates` | 用户端 | query: params | - | `src/api/tuning.js` | 45 |
| 1166 | [x] | PUT | `/api/admin/tuning/prompt/candidates/{id}/status` | 用户端 | path: id / body: data | - | `src/api/tuning.js` | 48 |
| 1167 | [x] | GET | `/api/admin/tuning/bandit/arms` | 用户端 | query: params | - | `src/api/tuning.js` | 51 |
| 1168 | [x] | GET | `/api/unknown-questions` | 用户端 | query: params | - | `src/api/unknownQuestion.js` | 7 |
| 1169 | [x] | GET | `/api/unknown-questions/stats` | 用户端 | - | - | `src/api/unknownQuestion.js` | 10 |
| 1170 | [x] | GET | `/api/unknown-questions/{id}` | 用户端 | path: id | - | `src/api/unknownQuestion.js` | 13 |
| 1171 | [x] | POST | `/api/unknown-questions/{id}/submit` | 用户端 | path: id | - | `src/api/unknownQuestion.js` | 16 |
| 1172 | [x] | POST | `/api/unknown-questions/{id}/review` | 用户端 | path: id / body: data | - | `src/api/unknownQuestion.js` | 19 |
| 1173 | [x] | GET | `/api/unknown-questions/clusters` | 用户端 | query: params | - | `src/api/unknownQuestion.js` | 23 |
| 1174 | [x] | GET | `/api/unknown-questions/clusters/{id}` | 用户端 | path: id | - | `src/api/unknownQuestion.js` | 26 |
| 1175 | [x] | POST | `/api/unknown-questions/clusters/{id}/review` | 用户端 | path: id / body: data | - | `src/api/unknownQuestion.js` | 29 |
| 1176 | [x] | GET | `/api/user-segment/rfm/list` | 用户端 | query: params | - | `src/api/userSegment.js` | 4 |
| 1177 | [x] | GET | `/api/user-segment/rfm/rule` | 用户端 | - | - | `src/api/userSegment.js` | 7 |
| 1178 | [x] | POST | `/api/user-segment/rfm/rule` | 用户端 | body: data | - | `src/api/userSegment.js` | 10 |
| 1179 | [x] | PUT | `/api/user-segment/rfm/rule/{id}` | 用户端 | path: id / body: data | - | `src/api/userSegment.js` | 13 |
| 1180 | [x] | GET | `/api/user-segment/rfm/user?user_id={userId}` | 用户端 | path: userId | - | `src/api/userSegment.js` | 16 |
| 1181 | [x] | GET | `/api/user-segment/rfm/stats` | 用户端 | - | - | `src/api/userSegment.js` | 19 |
| 1182 | [x] | POST | `/api/user-segment/rfm/calculate` | 用户端 | body: data | - | `src/api/userSegment.js` | 22 |
| 1183 | [x] | GET | `/api/user-segment/layers` | 用户端 | - | - | `src/api/userSegment.js` | 25 |
| 1184 | [x] | GET | `/api/user-segments` | 用户端 | query: params | - | `src/api/userSegment.js` | 29 |
| 1185 | [x] | DELETE | `/api/user-segment/rfm/rule/{id}` | 用户端 | path: id | - | `src/api/userSegment.js` | 71 |
| 1186 | [x] | GET | `/api/user-segment/rfm/list?segment_id={id}` | 用户端 | path: id / query: params | - | `src/api/userSegment.js` | 74 |
| 1187 | [x] | GET | `/api/users` | 用户端 | query: params | - | `src/api/users.js` | 5 |
| 1188 | [x] | GET | `/api/users/{id}` | 用户端 | path: id | - | `src/api/users.js` | 9 |
| 1189 | [x] | POST | `/api/users` | 用户端 | body: data | - | `src/api/users.js` | 13 |
| 1190 | [x] | PUT | `/api/users/{id}` | 用户端 | path: id / body: data | - | `src/api/users.js` | 17 |
| 1191 | [x] | DELETE | `/api/users/{id}` | 用户端 | path: id | - | `src/api/users.js` | 21 |
| 1192 | [x] | PUT | `/api/users/{id}/password` | 用户端 | path: id / body: data | - | `src/api/users.js` | 25 |
| 1193 | [x] | POST | `/api/auth/login` | 公开 | body: data | - | `src/api/users.js` | 29 |
| 1194 | [x] | POST | `/api/auth/mfa/verify` | 公开 | body: data | - | `src/api/users.js` | 34 |
| 1195 | [ ] | POST | `/api/auth/logout` | 用户端 | - | - | `src/api/users.js` | 40 |
| 1196 | [x] | GET | `/api/wecom/health/accounts` | 用户端 | - | - | `src/api/wecomAccount.js` | 5 |
| 1197 | [x] | GET | `/api/wecom/health/accounts/risks` | 用户端 | - | - | `src/api/wecomAccount.js` | 9 |
| 1198 | [x] | GET | `/api/wecom/health/accounts/select` | 用户端 | - | - | `src/api/wecomAccount.js` | 13 |
| 1199 | [x] | GET | `/api/wecom/health/accounts/summary` | 用户端 | - | - | `src/api/wecomAccount.js` | 17 |
| 1200 | [x] | GET | `/api/wecom/health/accounts/{id}` | 用户端 | path: id | - | `src/api/wecomAccount.js` | 21 |
| 1201 | [x] | GET | `/api/wecom/health/accounts/{id}/history` | 用户端 | path: id / query: params | - | `src/api/wecomAccount.js` | 25 |
| 1202 | [x] | POST | `/api/wecom/health/accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/wecomAccount.js` | 29 |
| 1203 | [x] | POST | `/api/wecom/health/accounts/{id}/status` | 用户端 | path: id / body: data | - | `src/api/wecomAccount.js` | 33 |
| 1204 | [x] | POST | `/api/wecom/health/accounts/{id}/quota/consume` | 用户端 | path: id / body: { count } | - | `src/api/wecomAccount.js` | 37 |
| 1205 | [x] | POST | `/api/wecom/health/accounts/quota/reset` | 用户端 | - | - | `src/api/wecomAccount.js` | 41 |
| 1206 | [x] | POST | `/api/wecom/messages/ingest` | 用户端 | body: data | - | `src/api/wecomAccount.js` | 45 |
| 1207 | [x] | POST | `/api/wecom/messages/send` | 用户端 | body: data | - | `src/api/wecomAccount.js` | 49 |
| 1208 | [x] | POST | `/api/wecom/accounts` | 用户端 | body: data | - | `src/api/wecomAccount.js` | 53 |
| 1209 | [x] | PUT | `/api/wecom/accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/wecomAccount.js` | 57 |
| 1210 | [x] | DELETE | `/api/wecom/accounts/{id}` | 用户端 | path: id | - | `src/api/wecomAccount.js` | 61 |
| 1211 | [x] | GET | `/api/wecom/customers` | 用户端 | query: params | - | `src/api/wecomAccount.js` | 65 |
| 1212 | [x] | GET | `/api/wecom/groups` | 用户端 | query: params | - | `src/api/wecomAccount.js` | 69 |
| 1213 | [x] | GET | `/api/wecom/tags` | 用户端 | - | - | `src/api/wecomAccount.js` | 73 |
| 1214 | [x] | GET | `/api/wecom/messages` | 用户端 | query: params | - | `src/api/wecomAccount.js` | 77 |
| 1215 | [x] | POST | `/api/wecom/accounts/{id}/sync-customers` | 用户端 | path: id | - | `src/api/wecomAccount.js` | 81 |
| 1216 | [x] | POST | `/api/wecom/accounts/{id}/sync-groups` | 用户端 | path: id | - | `src/api/wecomAccount.js` | 85 |
| 1217 | [x] | POST | `/api/wecom/accounts/{id}/sync-tags` | 用户端 | path: id | - | `src/api/wecomAccount.js` | 89 |
| 1218 | [x] | POST | `/api/wecom/accounts/{id}/refresh` | 用户端 | path: id | - | `src/api/wecomAccount.js` | 93 |
| 1219 | [x] | POST | `/api/wecom/accounts/{id}/send-message` | 用户端 | path: id / body: data | - | `src/api/wecomAccount.js` | 97 |
| 1220 | [x] | GET | `/api/whatsapp/accounts` | 用户端 | query: params | - | `src/api/whatsapp.js` | 3 |
| 1221 | [x] | POST | `/api/whatsapp/accounts` | 用户端 | body: data | - | `src/api/whatsapp.js` | 5 |
| 1222 | [x] | POST | `/api/whatsapp/accounts/{id}/login/start` | 用户端 | path: id | - | `src/api/whatsapp.js` | 6 |
| 1223 | [x] | GET | `/api/whatsapp/accounts/{id}/login/status` | 用户端 | path: id | - | `src/api/whatsapp.js` | 7 |
| 1224 | [x] | PUT | `/api/whatsapp/accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/whatsapp.js` | 8 |
| 1225 | [x] | DELETE | `/api/whatsapp/accounts/{id}` | 用户端 | path: id | - | `src/api/whatsapp.js` | 9 |
| 1226 | [x] | GET | `/api/whatsapp/drafts` | 用户端 | query: params | - | `src/api/whatsapp.js` | 11 |
| 1227 | [x] | POST | `/api/whatsapp/drafts` | 用户端 | body: data | - | `src/api/whatsapp.js` | 12 |
| 1228 | [x] | PUT | `/api/whatsapp/drafts/{id}` | 用户端 | path: id / body: data | - | `src/api/whatsapp.js` | 13 |
| 1229 | [x] | DELETE | `/api/whatsapp/drafts/{id}` | 用户端 | path: id | - | `src/api/whatsapp.js` | 14 |
| 1230 | [x] | GET | `/api/whatsapp/jobs` | 用户端 | query: params | - | `src/api/whatsapp.js` | 16 |
| 1231 | [x] | POST | `/api/whatsapp/jobs` | 用户端 | body: data | - | `src/api/whatsapp.js` | 17 |
| 1232 | [x] | GET | `/api/whatsapp/jobs/{id}` | 用户端 | path: id | - | `src/api/whatsapp.js` | 18 |
| 1233 | [x] | DELETE | `/api/whatsapp/jobs/{id}` | 用户端 | path: id | - | `src/api/whatsapp.js` | 19 |
| 1234 | [x] | GET | `/api/whatsapp-cloud/accounts` | 用户端 | query: params | - | `src/api/whatsappCloud.js` | 6 |
| 1235 | [x] | GET | `/api/whatsapp-cloud/accounts/{id}` | 用户端 | path: id | - | `src/api/whatsappCloud.js` | 10 |
| 1236 | [x] | POST | `/api/whatsapp-cloud/accounts` | 用户端 | body: data | - | `src/api/whatsappCloud.js` | 14 |
| 1237 | [x] | PUT | `/api/whatsapp-cloud/accounts/{id}` | 用户端 | path: id / body: data | - | `src/api/whatsappCloud.js` | 18 |
| 1238 | [x] | DELETE | `/api/whatsapp-cloud/accounts/{id}` | 用户端 | path: id | - | `src/api/whatsappCloud.js` | 22 |
| 1239 | [x] | POST | `/api/whatsapp-cloud/accounts/{id}/test-send` | 用户端 | path: id / body: data | - | `src/api/whatsappCloud.js` | 26 |
| 1240 | [x] | GET | `/api/workflows/versions` | 用户端 | body: {} | - | `src/api/workflowOrchestrator.js` | 6 |
| 1241 | [x] | GET | `/api/workflows/versions` | 用户端 | body: { workflow_id: workflowIdOrParams } | - | `src/api/workflowOrchestrator.js` | 9 |
| 1242 | [x] | GET | `/api/workflows/versions` | 用户端 | query: params | - | `src/api/workflowOrchestrator.js` | 17 |
| 1243 | [x] | GET | `/api/workflows/versions/{id}` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 21 |
| 1244 | [x] | POST | `/api/workflows/versions` | 用户端 | body: data | - | `src/api/workflowOrchestrator.js` | 25 |
| 1245 | [x] | PUT | `/api/workflows/versions/{id}` | 用户端 | path: id / body: data | - | `src/api/workflowOrchestrator.js` | 29 |
| 1246 | [x] | DELETE | `/api/workflows/versions/{id}` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 33 |
| 1247 | [x] | POST | `/api/workflows/versions/{id}/publish` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 37 |
| 1248 | [x] | POST | `/api/workflows/versions/{id}/archive` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 41 |
| 1249 | [x] | POST | `/api/workflows/execute` | 用户端 | body: data | - | `src/api/workflowOrchestrator.js` | 45 |
| 1250 | [x] | GET | `/api/workflows/executions` | 用户端 | query: params | - | `src/api/workflowOrchestrator.js` | 49 |
| 1251 | [x] | GET | `/api/workflows/executions/{id}` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 53 |
| 1252 | [x] | GET | `/api/workflows/executions/{executionId}/nodes` | 用户端 | path: executionId | - | `src/api/workflowOrchestrator.js` | 57 |
| 1253 | [x] | POST | `/api/workflows/executions/{id}/stop` | 用户端 | path: id | - | `src/api/workflowOrchestrator.js` | 61 |
| 1254 | [x] | GET | `/api/xianyu/list` | 用户端 | query: params | - | `src/api/xianyuCard.js` | 4 |
| 1255 | [x] | GET | `/api/xianyu/{id}` | 用户端 | path: id | - | `src/api/xianyuCard.js` | 8 |
| 1256 | [x] | POST | `/api/xianyu/create` | 用户端 | body: data | - | `src/api/xianyuCard.js` | 12 |
| 1257 | [x] | PUT | `/api/xianyu/update` | 用户端 | body: data | - | `src/api/xianyuCard.js` | 16 |
| 1258 | [x] | DELETE | `/api/xianyu/delete/{id}` | 用户端 | path: id | - | `src/api/xianyuCard.js` | 20 |
| 1259 | [x] | GET | `/api/xianyu/view/{id}` | 用户端 | path: id | - | `src/api/xianyuCard.js` | 24 |
| 1260 | [x] | GET | `/api/xianyu/stats/card/{id}` | 用户端 | path: id / query: params | - | `src/api/xianyuCard.js` | 28 |
| 1261 | [x] | GET | `/api/xianyu/stats/overall` | 用户端 | query: params | - | `src/api/xianyuCard.js` | 32 |
| 1262 | [x] | POST | `/api/xianyu/{id}/generate-short-link` | 用户端 | path: id | - | `src/api/xianyuCard.js` | 36 |
| 1263 | [x] | GET | `/api/xiaohongshu/list` | 用户端 | query: params | - | `src/api/xiaohongshuCard.js` | 4 |
| 1264 | [x] | GET | `/api/xiaohongshu/{id}` | 用户端 | path: id | - | `src/api/xiaohongshuCard.js` | 8 |
| 1265 | [x] | POST | `/api/xiaohongshu/create` | 用户端 | body: data | - | `src/api/xiaohongshuCard.js` | 12 |
| 1266 | [x] | PUT | `/api/xiaohongshu/update` | 用户端 | body: data | - | `src/api/xiaohongshuCard.js` | 16 |
| 1267 | [x] | DELETE | `/api/xiaohongshu/delete/{id}` | 用户端 | path: id | - | `src/api/xiaohongshuCard.js` | 20 |
| 1268 | [x] | GET | `/api/xiaohongshu/view/{id}` | 用户端 | path: id | - | `src/api/xiaohongshuCard.js` | 24 |
| 1269 | [x] | GET | `/api/xiaohongshu/stats/card/{id}` | 用户端 | path: id / query: params | - | `src/api/xiaohongshuCard.js` | 28 |
| 1270 | [x] | GET | `/api/xiaohongshu/stats/overall` | 用户端 | query: params | - | `src/api/xiaohongshuCard.js` | 32 |
| 1271 | [x] | POST | `/api/xiaohongshu/{id}/generate-short-link` | 用户端 | path: id | - | `src/api/xiaohongshuCard.js` | 36 |
