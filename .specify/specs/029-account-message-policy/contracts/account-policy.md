# 账号策略接口兼容契约

沿用现有账号创建/更新/管理端接口与统一响应信封。

策略JSON字段：`group_reply_enabled: boolean`、`group_reply_message_threshold: integer`、`group_lead_enabled: boolean`、`group_lead_message_threshold: integer`、`private_reply_enabled: boolean`、`private_reply_message_threshold: integer`、`private_lead_enabled: boolean`、`private_lead_message_threshold: integer`。

创建省略取开关false、回复阈值1、线索阈值20/2；更新省略保留已存值；显式false必须保存。阈值为整数1至10000，非法请求走现有参数错误通道。读取和列表返回实际策略。关闭开关不抹除对应阈值，重新开启继续使用已存值。旧客户端省略新增回复阈值时保持既有值；历史行由数据库迁移设置为1。

配置开关与绑定独立，只有账号启用、绑定正确且相应开关开启才允许对应智能体处理。群开关不影响单聊，回复不影响线索。对不可可靠代发的采集客户端不得伪装成已发送。
