# Bridge 运行状态修复

依据 assessment.md 实现内容脚本报告及后台聚合。启动和每 15 秒上报白名单身份元数据；停止立即离线。后台采用真实 sender 标签页和文档身份、串行写入及 60 秒有效期，保留同渠道其他标签页，旧文档离线不能删除新文档。

版本 package、manifest、CHANGELOG 同步至 1.3.23。范围补充见 validation-scope.md：修正现有 Vitest 套件声明兼容性，保留条件跳过和顺序语义。未改消息接入、发送、推理、模型或业务数据库。

先运行新增回归，7 失败、5 通过；实现后 12 项通过。全包 114 文件、1485 通过、7 按隔离夹具条件跳过；lint 0 错误，5 条历史渠道文件 unused log 警告；build 通过。原始证据与外部 embedding 阻塞在 docs/operations/2026-12-05-bridge-online-acceptance.md。
