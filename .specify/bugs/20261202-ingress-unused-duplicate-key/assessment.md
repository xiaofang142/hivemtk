# 入站重复键旧助手阻断发布

## 现象与复现

候选 6b0d9e24b 的 make lint 在 inbox_ingress_ingest.go:328 报 isDuplicateKey 未使用。全仓搜索仅找到函数定义与 TestIsDuplicateKey，生产链路已不调用它。旧助手按错误字符串把事务 rollback 等情况视作重复，现有完整事件身份持久化判据不再依赖它。

## 根因与影响

删除旧生产调用时遗留了助手、只为该助手存在的 errors/GORM 导入和对应测试。属于发布阻断的死代码，不需要恢复调用或放宽去重规则。当前真实去重行为由持久化结果及事件身份回归测试保护。

## 允许修改

- user-server/internal/service/inbox_ingress_ingest.go：移除未调用助手及专用导入，按最高规则逐段移除该文件说明性注释，保持其余语句不变。
- user-server/internal/service/inbox_ingress_ai_test.go：移除只测试已删除助手的测试及专用导入，移除说明性注释；保留两个现有 AI 场景和其他会话添加的三个 SenderType 字段。
- 本目录 fix.md、test.md：记录实际修改、验证和边界。

## 验证与协作

已有失败证据为 lint.log 中的 unused 检查。修改后运行现有入站重复、回声和身份回归、service lint、构建与 vet。完整发布门仍须在干净已提交候选重跑，不能用本次定向检查替代。

测试文件已有其他会话修改：保存编辑前版本，仅把本次删除形成的差异加入索引；核对其他会话差异仍留工作区。不得把他们的三个 SenderType 插入混入本次提交。
