# 账号策略接口兼容契约

沿用现有账号创建/更新/管理端接口与统一响应信封。

新增JSON字段：`group_reply_enabled: boolean`、`group_lead_enabled: boolean`、`group_lead_message_threshold: integer`、`private_reply_enabled: boolean`、`private_lead_enabled: boolean`、`private_lead_message_threshold: integer`。

创建省略取false/20/2；更新省略保留已存值；显式false必须保存。阈值为整数1至10000，非法请求走现有参数错误通道。读取和列表返回实际策略。关闭介入不抹除阈值，重新开启继续使用已存值。

配置开关与绑定独立，只有账号启用、绑定正确且相应开关开启才允许对应智能体处理。群开关不影响单聊，回复不影响线索。对不可可靠代发的采集客户端不得伪装成已发送。
