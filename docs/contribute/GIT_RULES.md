# Git 协作规则（hivemtk）

> 本文件为仓库 git 规则的唯一说明。配套 `.githooks/commit-msg` 钩子会自动校验提交信息，
> `.gitattributes` 统一换行符，`.gitignore` 已覆盖依赖 / 密钥 / 构建产物 / IDE。

本文件是多会话分工、分支、提交、集成和推送的唯一事实源（2026-12-05）。验证分层见 [测试规范](../standards/TESTING-STANDARDS.md) §1；AGENTS、CLAUDE、贡献指南与技能统一引用这两份说明。

## 1. 分支模型

- `master` 为可部署主干。独立任务可以并行，每仓同时指定一个集成负责人串行操作主干；单人会话可兼任开发与集成。负责人交接、候选顺序和资源归属写在既有任务行或会话消息，不新增台账。
- 开工核对 `git status --short`、`git worktree list --porcelain` 与远端，明确负责人、文件、公共接口、基线 SHA 和验收条件。同文件、迁移、共享测试库和部署资源的写操作串行；注释清理避开其他会话正在修改的文件。
- 默认每个活跃任务一条短分支、一个工作树，任务内复用多次定向提交。分支可用 `feature/<名称>`、`fix/<名称>`、`docs/<名称>`；工作树放 `~/worktrees/hivemtk-<任务>-wt`，优先复用本会话已有隔离目录。任务的文件批次与 commit 不各建一棵树。
- 起步先 fetch 两个官方远端，核对与本地 `master` 的关系。从已验证且包含所需上游提交的主干 SHA 建分支；允许使用已验收但尚未推送的本地 `master`，不从其他会话未知 HEAD 或未验证提交起步。远端与本地主干分叉时先由集成负责人协调纳入上游并验证。
- 分支争取数小时、至少当日交付可验收小批次；不能当日完成则交接阻塞、依赖和下一同步条件，不把未完成行为合入主干。新任务重新确认范围与最新基线，避免长期混装无关任务。
- 仅低风险且文件完全不重叠的任务可共享目录，并须指定唯一 Git 操作者。其他会话只改认领文件；该操作者在暂存、验证、提交时冻结相应文件，独占 index 与 HEAD。checkout、pull、merge、rebase、stash 等共享状态操作串行；测试相互影响时改用工作树。

## 2. 提交信息规范（Conventional Commits）

格式：

```
<type>(<scope>): <subject>
```

- `type`（必填）：`feat` `fix` `docs` `style` `refactor` `perf` `test` `build` `ci` `chore` `revert`
- `scope`（可选）：受影响的模块，如 `user-server` `bridge` `platform-web`
- `subject`（必填）：中文简洁描述，**不以句号结尾**
- 破坏性变更用 `!`：`feat(api)!: 移除弃用字段`
- 正文 / 脚注可选，用空行分隔

示例：

```
feat(user-server): 新增 Telegram 私信桥接渠道
fix(bridge): 修复红点未读数解析错误
chore: 完善 git 规则与提交校验钩子
```

> 本地钩子和 CI 仅豁免以 `Merge ` 开头的标题。自定义合并标题使用 `chore` 等合规类型，压缩提交和回退提交也要检查标题。回退时可用 `revert(<scope>): <subject>` 并在正文保留原提交 SHA。

## 3. 启用本地钩子

```bash
git config core.hooksPath .githooks
```

克隆新仓库后执行一次即可，提交时自动校验提交信息。

## 4. 忽略策略（.gitignore）

- 依赖：`node_modules/` `vendor/` `go.sum` 之外由包管理器管理
- 密钥 / 证书：`*.env`（仅 `.env-example` 入库）、`*.pem` `*.key` `*.crt` **禁止提交**
- 构建产物：`dist/` `build/` Go 二进制、`*.zip` 发布包等
- 运行时数据：`logs/` `data/` `*.db` `pg_data/`
- IDE / OS：`.vscode/` `.idea/` `.DS_Store`

> 例外：`scripts/inference-host/models.env` 为非敏感模型定义，已在 `.gitignore` 显式保留。

## 5. 提交、集成队列与推送（禁用 PR）

- **只使用两个仓库**：`gitee.com/xhpmayun/hivemtk` 与 `github.com/xiaofang142/hivemtk`，其他 forks 一律不用。
- **禁止 PR 流程**：不发起 PR、不走评审合并。
- 每段通过相应检查后立即定向 `git add <file>...` 并 commit；提交前检查 `git diff --cached --stat` 与实际差异，正文记录文件审核范围及真实验证结果。保留其他会话工作，禁止无差别 `git add -A`。
- 达到可独立验收的小批次后进入集成队列，交接分支/提交范围、基线 SHA、文件范围、命令与验证结果。开发会话继续处理无依赖任务，不等待全工作区清单清空。
- 集成负责人 fetch 两个官方远端，核对主干与候选提交范围，在任务工作树验证「最新已接受主干 + 当前候选」组合。无分叉使用 `git merge --ff-only <候选分支>`；有分叉先在任务分支 merge 最新主干、逐处审查冲突并补测，再 fast-forward 更新主干。保留他人和已共享历史，不为保留形式额外创建可快进的 merge commit。
- 更新主干前再次核对 HEAD、工作区与所有权；主干已前进则重建组合并按影响补测，不能直接套用旧绿灯。必要检查通过后才更新 `master`；更新后核对提交和文件树、工作区状态，环境相关检查执行必要 smoke。
- 已验证文件树、依赖、配置、工具链与环境相同，可复用相应验证证据；主分支名称变化或 fast-forward 本身不要求重跑同一全量测试。具体失效条件见测试规范；外部状态测试不能凭文件树相同跳过。
- 主干回归失败时暂停后续集成与发布，优先修复或以新提交回退失败批次并复验。其他隔离会话可继续开发；不得强推、重置或丢弃他人工作。
- 每个已验收批次及时推送 `master` 到 `gitee-upstream` 与 `upstream`，不等待其他任务或所有模块结束；推送前 fetch。远端前进/拒绝推送时停止该轮推送，纳入新提交并验证后重试。部分远端成功时保留已推历史、补齐另一端，最终用 `git ls-remote <remote> refs/heads/master` 确认双端 SHA 一致；失败如实报告，不强推。
- 工作树在任务结束、HEAD 已是 `master` 祖先、相关验收通过且目录干净后，由归属会话执行 `git worktree remove <路径>`，分支用 `git branch -d <分支>` 安全清理。活跃或归属不明的工作树保留；detached HEAD 先查明归属，禁止删除未提交工作。
- 早期版本的 PR 条款已废止，仅保留 `.github/PULL_REQUEST_TEMPLATE.md` 文件本身以兼容历史。

## 6. 换行与编码

- 所有文本文件统一 **LF** 换行（见 `.gitattributes`），禁止 CRLF 提交。
- 源码与文档统一 UTF-8。
