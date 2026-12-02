# 实施计划

## 技术上下文

Vue 3 / Vite 静态官网，沿用 `/docs` 六段目录、现有主题与 vue-i18n。新增纯数据模块和有语义表头的参考内容组件，不引入依赖。模块目录单源同时服务文档页和模块页。事实来源为 Go 注册表、协议 DTO、Bridge HTTP handler、出站 controller/service、Chat public controller、EventBus 及 MESSAGE_BUS.md。

## 决策与边界

1. 模块依赖保存为稳定 key，渲染时翻译名称，消除重复清单和换语言不更新问题。
2. 技术细节分组追加至对应六类，包含源码链接、字段表、状态表和可解析 JSON 示例；代码片段独立横向滚动，正文窄屏换行。
3. 进程内 EventBus 的可靠性按实现描述，不沿用注释中的不实保证。外部调用取决于启用的模型、渠道与平台配置。
4. Node 原生测试核对官网目录与 Go 注册表、关键协议常量/线路字段及 JSON 示例；四语 key parity 与实际译文另验。

## 执行与验证

基线 `npm ci --ignore-scripts && npm run build` 已通过。实现后运行官网测试、构建、i18n 检查、Impeccable 检测和 ego-browser 桌面/窄屏逐元素验证。定向提交后先同步远端，再合入 master，运行主分支对应回归，最后推送两个远端。

## 规格流程

隔离树没有 `.specify/scripts/bash/`、模板或 feature 指针，不能运行 setup-plan/setup-tasks/check-prerequisites。按现有 `.specify/specs/` 目录人工完成 specify → plan → tasks → implement → converge，保留可核查验收记录。不安装额外脚手架，不修改其他规格。

## 规则核对

保留别人已有改动；本任务独立工作树；不添加说明性代码注释；不改业务分层、共享配置或发布链；一个可独立验收的官网模块完成后立即集成并回归。
