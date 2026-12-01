# Bug Assessment: 官方媒体下载前被占位过滤丢弃

- 日期：2026-12-02
- 来源：用户要求的消息旅程二次审核与优化，自动生成 slug。
- 判定：valid，严重度 high。

## 事实与根因

`isPlaceholderOnlyMessage` 对内容属于固定占位集合、MediaURL 为空的事件一律返回 true。实时入口在落库前调用该函数。钉钉将 downloadCode 交给入站服务后才下载回填，微信公众号同样先入站后按 MediaID 下载，因此合法媒体在下载前没有记录可供回填。

先前精确提交 f2259cc80 的完整套件已出现钉钉、微信、Telegram、QQ、飞书、WhatsApp 等媒体留存或回填失败。父版本代表性复现证明问题先于 bridge 投影修复。新增来源边界测试还需在修改实现前观察失败。

## 协议依据

- Telegram 官方 getFile：以 file_id 获取文件信息并准备下载，初次事件缺少最终 URL 是合法中间态。https://core.telegram.org/bots/api/methods/getfile.md
- 钉钉官方开发者百科：机器人接收的非文本消息通过 DownloadCode、pictureDownloadCode 或 fileId 获取文件下载信息。https://open-dingtalk.github.io/developerpedia/docs/learn/bot/message/

## 选定修复与边界

保留非桥接、具有非文本类型的媒体记录，允许既有异步下载或失败留痕继续工作。正式 bridge=true 和旧式非空字符串标记的空资源占位继续过滤；有 MediaURL 的记录继续保留。未知类型或普通文本形式占位保持原过滤行为。

不改动其他会话的渠道适配器，不放宽未知身份安全门，不恢复非文本 AI 推理，不伪造媒体 URL，不修改生产数据。原始资源引用继续由既有事件 Extra 和持久化路径保留。

## 验证方向

来源矩阵单元测试先 RED 后 GREEN；真实 PG 验证官方媒体入库且不触发 AI、桥接占位不入库；既有多渠道回填、缺凭证、下载失败用例回归；最后对精确提交执行完整发布门。
