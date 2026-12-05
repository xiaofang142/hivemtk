# 验证边界

已观察 RED：20cae 的代理单项在继承 NO_PROXY/no_proxy=* 时失败；015649 的 Webhook 响应诊断单项因 example.com 解析失败而返回 400。原失败记录完整保留。

修复后依次执行相同单项、配置包与 Webhook 列表/创建相关测试，以及受影响包 build/vet；每项记录实际源码、patch、环境及原始终态，不把零用例、skip 或环境失败计为通过。组合内 B1、QQ 和最终全量另行验证，旧候选局部结果不得冒充本组合通过。

2026-12-05 实际结果：代理单项于 23:37:10 结束，1 run、1 pass；Webhook 创建单项于 23:37:22 结束，1 run、1 pass。23:37:52 配置包完成 174 run、174 pass；23:37:58 相关契约完成 7 run、7 pass，分别为列表/创建 2 项、公共 URL 校验 1 项及 URL 工具 4 项。上述执行均零 fail/skip，逐项 run 与终态已核对。受影响 config/controller 两包 build 于 23:38:24、vet 于 23:38:30 退出 0；二者是构建/静态检查，没有测试事件，不计测试用例。

上述执行固定 HEAD 为 `0156497b77089170557c930a9a5a73ce43480313` 加本次两文件 patch，执行前后源码稳定。代理测试 SHA256 为 `525decd6b6709a409a3d593a0e2deb5f047bbe456c3271c813290ec7dde031cf`，Webhook 测试为 `bbd59d82bd5e1a31861e91dc05d82043893d37d9ccf6de1a3a33a599d3c68684`。证据在工作区 `internal-docs/t2-acceptance-20261205/combined-015649-{proxy-green,webhook-secret-green,config-package-green,webhook-urlguard-green,fixture-build,fixture-vet}-20261205-*`。这不是新组合全量、实际主干或线上验收。

不执行真实消息、Webhook 投递、生产写入、历史 unknown 重放或 MSG-01 重放。不放开网络以让 DNS 成功，不放宽 SSRF 校验。最终结果以唯一任务清单及关联原始执行凭证为准。
