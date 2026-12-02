# Bug Assessment: 退役线索方法残留阻断生产编译

- Slug: lead-mining-retired-method-residue-20261203
- Created: 2026-12-03
- Verdict: valid
- Severity: blocking
- Source: 主控授权的最小编译依赖修复；只读诊断 outbound-service-dependency-diagnosis-20261203.md 全文131行已审阅。

## 根因与复现

f38305fc3 随持久分析周期配套删除旧字段与方法；f3801d1d5 合并旧分支时恢复旧 lead_mining.go，d17ac30ee 恢复周期入口及服务字段，却保留旧 fetchHistory、persistLead、recordLeadMiningJudgement 方法体。它们没有生产调用者，仍引用不存在的 historyFetcher、persistLocks、resolveCustomerForHub、judgementRepo、strictJudgement。原始生产构建及真实 router 包在 service 依赖编译阶段报上述缺符号。

## 处置边界

仅逐函数删除这三个退役方法及专用 targetChannelAccountOf，不补旧字段、旧身份转调或统一消息接口。保留 loadHistoryHubs 及现役 processCycle、冻结快照、Complete 原子消费、ApplyEffect 事务和 resolveLeadCycleCustomer。a6a430237 已清理 webhook 旧 retry，此次同步保留，不重复恢复。

旧 P1 测试依赖同一退役接口，迁移到持久周期的队列补扫、精确消费、判定写入失败不消费、归档关联字段及事务恢复。保留 SageX 数组规范化和真实证据引用测试。工作台配置来源的变化另行提交；不修改微信在途测试或第9项能力设计。

## 验证

先生产 go build，再真实 router 包；随后 service/repository 周期、接收恢复与工作台定向测试，使用127.0.0.1:8217的受保护测试凭据。build 恢复后用当前路由执行 make audit-rbac-surface 生成真实审计产物，再跑完整 audit。静态守卫不能替代运行期验收。任何新增阻断先定位根因并限制范围。
