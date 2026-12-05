# 全量门禁补充范围

全量测试在 `test/p3h-e2e.test.js:39` 加载失败：Vitest 5.0.3 的 `describe.skipIf(...)` 返回值没有 `sequential` 方法，导致本地 ACK 用例也无法运行。这是发布门禁的真实失败，与状态修复代码无关。

定向修复该文件的套件声明，使用 `describe` 的 `skip`、`sequential` 选项保留原有条件跳过及顺序语义。没有配置时继续跳过七项需要隔离 HTTP 夹具的用例，执行两项本地 ACK 用例。失败证据：`sh_243bb7353001KqHKu0Zrke4TNS.out`。验证范围增加该文件，随后重跑扩展全包、lint 和 build。
