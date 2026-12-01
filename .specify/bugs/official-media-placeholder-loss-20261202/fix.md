# Bug Fix: 官方媒体下载前留存与类型别名一致性

- 日期：2026-12-02
- 评估：./assessment.md
- 状态：已实施，最终提交门禁见独立 test.md。

## 修改

- `message_kind.go` 在过滤占位正文时区分桥接标记：没有桥接标记或标记为 false/空字符串的类型化媒体可以先入库；布尔 true 或非空旧字符串的桥接空占位继续过滤。真实 MediaURL 存在时仍保留。
- 非文本识别复用既有 `InboundHubMsgType` 类型映射，覆盖 WhatsApp document→file 及 user_local_image / user_local_video；保留 generic media 兼容，避免与持久化词表不一致。
- `message_kind_test.go` 覆盖类型、来源及别名边界；`inbox_ingress_media_source_test.go` 使用真实 PG 验证六个渠道、七种媒体输入的类型和引用留存、不触发 AI，以及桥接空占位不入库。

## 失败优先与过程证据

1. 修改实现之前，六种官方媒体真实 PG 用例全部因缺行失败，桥接空占位反例通过；历史时间回归同时验证了另一项根因。
2. 首次实现后，六项新增顶层回归通过且零跳过；voice→audio、sticker→image 的夹具期望已按现有规范化修正，未改变类型映射。
3. 扩大回归首次为 114 通过、1 失败、零跳过。唯一 WhatsApp 文档失败证明原始类型 document 未进入媒体识别，而异步下载已执行却无行可回填。
4. 为 document / user_local_image / user_local_video 补充单元断言，观察失败后才改用既有类型映射。最终扩大回归和精确提交结果在 test.md 记录。

证据目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/msg/`，对应 `second-review-regressions-red.log`、`second-review-regressions-final.log`、`second-review-expanded.log`、`second-review-alias-red.log`。

## 保持的边界

没有修改渠道适配器、未知身份拦截、正文内容、资源下载实现或租户规则；不恢复非文本 AI 触发，不编造 URL，不回写历史生产记录。工作树包含其他会话修复，需在干净提交上重新验证，不能把工作树通过等同于发布验收。
