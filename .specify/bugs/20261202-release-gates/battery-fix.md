# 电池证据归属清单修复

删除已不在证据目录中的 `b-phase` 非电池登记。保留归属检查的过期条目拒绝条件，未扩大任何豁免。逐项移除本文件说明性注释，保留解释器指令与作为测试输入的注释、文档字符串。

2026-12-02 09:31:48–09:31:54+08:00 验证：

- 对比提交版本与工作文件的可执行 AST，除上述登记项外完全一致。
- `python3 scripts/check-battery-identity.py --selftest`：实际运行 59 项，失败 0。
- `python3 scripts/check-battery-identity.py --quiet-ok`：23 枚驱动、18 枚树外登记、41 枚候选、23 个产物族、22 个磁盘族，不合格 0。
- `git diff --check` 通过。

结果文件位于本轮隔离验证目录的 `battery-validation.json`，不替代完整发布检查。
