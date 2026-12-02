# 修复记录

将 `LeadMiningHit.Complete` 的模型默认值从 `true` 改为 `false`。GORM 不再把调用者明确传入的 `false` 替换为 `true`，未明确声明完整的证据也保持不完整。

仓储接口、租户作用域、批量创建流程和生成 ID 的行为保持不变。`JSONPayload` 的序列化实现未改动。模型启动迁移负责更新数据库默认值；真实 PostgreSQL 升级测试证明已有 `complete=true` 的证据不会被改写。

没有修改共享迁移登记文件，也没有修补生产历史记录。降级标记和现有副作用门禁继续生效。
