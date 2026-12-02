# 网关群消息 AI 策略修复

日期：2026-12-03。范围：恢复缺失的 gateway 群消息 AI 策略，并隔离策略测试。

## 修改

- 新增 `gateway_group_ai_policy.go`：私聊、无 gateway 标记的官方入口及无策略渠道保持放行；带 gateway 标记的群消息仅在 mention 或显式群 AI opt-in 为布尔 `true` 或字符串 `true` 时放行。
- 策略使用自己的 gateway 群渠道集合（WeCom、飞书、Telegram、WhatsApp、QQ、PersonalWX、抖音、小红书），没有扩展 `channelHasAIAgentSwitch`，避免影响 `triggerSalesEngine` 的账号级 AI 开关判断。
- `inbox_ingress.go` 保留现有策略调用签名，新实现恢复该调用的定义。
- 将 `TestGatewayGroupAIAllowed` 移入独立测试文件，以便不编译当前仍有其他缺失声明的整个 service 包，直接验证策略源码。

## 与评估方案的差异

评估方案建议策略不接收渠道参数。对照现存测试和父分支历史后，保留渠道参数及专属渠道集合，明确 gateway 群策略适用范围；共享 `channelHasAIAgentSwitch` 保持不变。根因判断未变。

## 红绿记录

- RED：策略测试先于生产实现运行，编译失败：`undefined: gatewayGroupAIAllowed`。
- GREEN：专属策略文件与测试文件组合编译并运行，所有策略场景通过。最终场景数、命令及完整 service 包受阻情况记录在 `test.md`。

未触碰真实客户、未发送消息、未部署。
