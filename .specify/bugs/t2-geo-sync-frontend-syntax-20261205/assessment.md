# GEO 同步主干时发现的测试语法回归

## 版本与范围

GEO 原提交为 `538e4d782c4388d3facc795ff821ac57b41feacb`。主干 `c9f9c5285ebbb89610634cceffda0740c9d9cf8c` 已无冲突同步到隔离分支，当前合成提交为 `c4e21fc885c642a3611d20a107da72e0cc0c6f49`。2026-12-05 14:12:56 +08 两远端刷新均成功，主干及隔离工作树 clean；本步骤没有修改主干。

## 根因与红灯

完整审阅 `08dccfc16..c9f9c5285` 的五文件差异后，发现 `frontend_url_params_test.go` 第 30 行被引入 `ctx := context.Background() {`。左花括号不是合法语句的一部分，来自 `288c21881`，并非说明性注释变更。已完整阅读该文件 82 行；其他四文件差异没有相同语法变化。

`user-geo-sync-frontend-syntax-red.json` 保存了对实际 clean 主干字节的本地 Go 1.27.4 gofmt 解析：退出 2，报告 `30:30: expected ';', found '{'`。同一解析器读取 `08dccfc16` 原文件退出 0。这是解析红灯，尚不是 Go 测试执行结果。

## 最小修复与验证

只删除 `user-server/internal/service/frontend_url_params_test.go` 中 `context.Background()` 后多出的空格和左花括号；保留两个已有测试、专用数据库夹具、租户隔离及断言。此处是 GEO 同步后的编译前置修复，不扩展到知识库或 cron 模块。

先验证同一解析器绿灯，再执行该文件现有测试及同步版本的 GEO 整包、vet 和受影响用例 race。所有 Go 阶段仍使用原资源门、私有缓存、子进程回环沙箱和专用测试库。完成定向提交后，才可集成主干并执行精确版本的实际主干回归。

## 工作流说明

已读取仓库的 bug 工作流规则；先前尝试的三个 `.specify/extensions/bug/commands/speckit.bug.*.md` 文件不存在。本步骤按公开的 assessment、fix、test 顺序保留独立记录，不调用未注册命令，不覆盖 GEO 原报告。
