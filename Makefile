# =============================================================================
# HiveMtk 用户端 - Makefile（2026-08-17 宿主机部署重构版）
# =============================================================================
# 架构：Docker 仅提供数据层（PG + Redis）；user-server / 推理栈 / 前端均跑宿主机。
# LLM 配置通过后台「LLM 路由」页面写入数据库表 llm_providers，不落配置文件。

.PHONY: help install init up down restart logs ps build user-build web-build
.PHONY: db-up db-down db-logs db-ps db-backup db-restore verify-restore
.PHONY: inference-host-install inference-host-models inference-host-up inference-host-down
.PHONY: inference-host-warmup inference-host-logs inference-host-ps inference-host-test inference-host-status
.PHONY: laya-models laya-up laya-down laya-warmup laya-test laya-logs
.PHONY: dev dev-install dev-stop dev-all dev-down dev-clean dev-help

# 旧容器时代幽灵目标：只有 .PHONY 声明、没有规则——敲了会打 "Nothing to be done"
# 假成功。给每个加显式失败规则，让人立刻知道该用什么。
up down restart logs ps build:
	@echo "❌ 无此目标（旧容器时代遗留）。数据层用 make db-up/db-down/db-logs；应用为宿主机进程"
	@exit 1

# 默认目标
help:
	@echo "==================================="
	@echo "HiveMtk 用户端 - 命令清单（2026-08-17 宿主机部署）"
	@echo "==================================="
	@echo ""
	@echo "【首次部署】"
	@echo "  make install              - 一键安装：生成 .env + 拉起数据层 + 下载模型 + 启动推理栈"
	@echo ""
	@echo "【数据层（Docker：仅 PG + Redis）】"
	@echo "  make db-up                - 启动 PG + Redis 容器"
	@echo "  make db-down              - 停止 PG + Redis 容器"
	@echo "  make db-ps                - 查看 PG + Redis 容器状态"
	@echo "  make db-logs              - 查看 PG + Redis 容器日志"
	@echo "  make db-backup            - 备份 PG"
	@echo "  make db-restore FILE=...  - 恢复 PG（指定 .sql 文件）"
	@echo "  make verify-restore FILE=... - 恢复演练：备份→scratch 库→三体检→丢弃（不碰源库）"
	@echo ""
	@echo "【宿主机推理栈（llama.cpp / MLX）】"
	@echo "  make inference-host-install  - 安装 llama.cpp 二进制（首次）"
	@echo "  make inference-host-models   - 下载 dev 档模型（首次）"
	@echo "  make inference-host-up       - 启动 LLM + Embedding + Rerank 三个推理服务"
	@echo "  make inference-host-down     - 停止三服务"
	@echo "  make inference-host-warmup   - 预热三端点（避免首请求慢）"
	@echo "  make inference-host-test     - 端到端 smoke test"
	@echo "  make inference-host-status   - 统一查看数据层+推理栈+user-server 状态"
	@echo "  make inference-host-logs     - tail 三个推理服务日志"
	@echo "  make inference-host-ps       - ps aux | grep llama-server"
	@echo "  make inference-host-models-prod  - 下载 prod 档模型（16G+ 内存机器）"
	@echo ""
	@echo "【Laya 决策服务（:8210，可选）】"
	@echo "  make laya-models          - 下载 Laya 决策模型（首次，ModelScope 优先）"
	@echo "  make laya-up              - 启动 Laya 决策服务（POST /v1/decide）"
	@echo "  make laya-down            - 停止 Laya 决策服务"
	@echo "  make laya-warmup          - 预热 Laya 决策端点"
	@echo "  make laya-test            - Laya 端到端 smoke test"
	@echo "  make laya-logs            - tail Laya 服务日志"
	@echo ""
	@echo "【user-server（宿主机 Go 服务）】"
	@echo "  make user-build           - 编译 user-server 二进制到 user-server/bin/"
	@echo "  make dev                  - 启动 user-server 热更新（air，开发用，无需手动重编）"
	@echo "  make dev-install          - 一次性安装 air（已装则跳过）"
	@echo "  make dev-stop             - 停止 air 进程"
	@echo "  make dev-clean            - 清理 air 临时二进制 + 日志"
	@echo "  make dev-help             - 打印热重载工作流速查"
	@echo ""
	@echo "【一键全栈】"
	@echo "  make dev-all              - 拉起数据层 + 推理栈（再手动 make dev）"
	@echo "  make dev-down             - 停止数据层 + 推理栈 + air"
	@echo ""
	@echo "【前端构建】"
	@echo "  make web-build            - 构建 user-web 前端"
	@echo "  make sdk-build            - 构建 embed-sdk"
	@echo ""
	@echo "【代码质量】"
	@echo "  make lint                 - golangci-lint 架构护栏"
	@echo "  make lint-config-verify   - 校验 .golangci.yml 本身（JSON Schema，重试 3 次）"
	@echo "  make vet                  - go vet"
	@echo "  make test-go              - go test ./..."
	@echo "  make test-service         - 只跑 internal/service（该包实测 648s，默认 600s 会超时，故 -timeout 30m）"
	@echo "  make go-cache-trim        - Go 构建缓存按分配量封顶（默认 dry-run；CAP=8 APPLY=1 才删）"

# =============================================================================
# 首次安装
# =============================================================================
install:
	@if [ ! -f .env ]; then \
		cp .env-example .env; \
		echo "✅ 已生成 .env，请编辑敏感字段（POSTGRES_PASSWORD / JWT_SECRET 等）"; \
		echo "🔑 生成密钥: openssl rand -hex 32"; \
	else \
		echo "⚠️  .env 已存在，跳过生成"; \
	fi
	@make web-build
	@make sdk-build
	@make inference-host-install
	@make inference-host-models
	@make db-up
	@sleep 5
	@make inference-host-up
	@make inference-host-warmup
	@echo ""
	@echo "=========================================="
	@echo "✅ 首次安装完成！"
	@echo "  PG         : 127.0.0.1:8202"
	@echo "  Redis      : 127.0.0.1:8203"
	@echo "  LLM        : 127.0.0.1:8207/v1"
	@echo "  Embedding  : 127.0.0.1:8208/v1"
	@echo "  Rerank     : 127.0.0.1:8209"
	@echo "  user-server: 127.0.0.1:8204（make dev 或 make user-build 后启动）"
	@echo "  user-web   : 127.0.0.1:8211（cd user-web && npm run dev）"
	@echo "=========================================="
	@echo "下一步："
	@echo "  make dev           # 启动 user-server 热更新"
	@echo "  cd user-web && npm run dev  # 启动前端"

# =============================================================================
# 数据层（PG + Redis，Docker）
# =============================================================================
db-up:
	docker compose up -d

db-down:
	docker compose down

db-logs:
	docker compose logs -f

db-ps:
	docker compose ps

db-backup:
	docker compose exec -T mtk-postgres \
		pg_dump -U $${POSTGRES_USER:-admin} -p 8202 $${USER_DB_NAME:-user_db} > backup_$$(date +%Y%m%d_%H%M%S).sql
	@echo "✅ 备份完成"

db-restore:
	@if [ -z "$(FILE)" ]; then \
		echo "用法: make db-restore FILE=backup_20260101_120000.sql"; \
		exit 1; \
	fi
	@test -f "$(FILE)" || { echo "文件不存在: $(FILE)"; exit 1; }
	docker compose exec -T mtk-postgres \
		psql -U $${POSTGRES_USER:-admin} -p 8202 -v ON_ERROR_STOP=1 -d $${USER_DB_NAME:-user_db} < $(FILE)
	@echo "✅ 恢复完成"

# 恢复演练（产品能力，非内部待办）：把备份恢复进一次性 scratch 库做三项体检
# （零 SQL 错误/表数比对/Top-N 大表行数抽查），全程不触碰 user_db，结束必丢 scratch。
# 出处：《功能模块多角度评估-2026-10-25》§运维——自托管产品"备份可恢复"必须可验证。
verify-restore:
	@if [ -n "$(FILE)" ]; then \
		./scripts/ops/verify_restore.sh "$(FILE)"; \
	else \
		./scripts/ops/verify_restore.sh; \
	fi

# =============================================================================
# 宿主机推理栈（llama.cpp 三件套）
# =============================================================================
inference-host-install:
	bash scripts/inference-host/install-llama-cpp.sh

inference-host-models:
	bash scripts/inference-host/download-models.sh

inference-host-models-prod:
	HIVEMTK_PROFILE=prod bash scripts/inference-host/download-models.sh

inference-host-up:
	bash scripts/inference-host/start-all.sh

inference-host-down:
	bash scripts/inference-host/stop-all.sh

inference-host-warmup:
	bash scripts/inference-host/warmup.sh

inference-host-test:
	bash scripts/inference-host/smoke-test.sh

inference-host-logs:
	@tail -F $${HIVEMTK_RUNTIME_DIR:-$$HOME/.hivemtk/runtime}/llm.log \
		$${HIVEMTK_RUNTIME_DIR:-$$HOME/.hivemtk/runtime}/embedding.log \
		$${HIVEMTK_RUNTIME_DIR:-$$HOME/.hivemtk/runtime}/rerank.log

inference-host-ps:
	@ps aux | grep -E "llama-server" | grep -v grep

inference-host-status: db-ps inference-host-ps
	@echo ""
	@echo "=== 端点连通性 ==="
	@for p in 8207 8208 8209; do \
		code=$$(curl -s -o /dev/null -w "%{http_code}" --max-time 3 http://127.0.0.1:$$p/health || echo 000); \
		if [ "$$code" = "200" ]; then \
			echo "  ✅ 127.0.0.1:$$p (200)"; \
		else \
			echo "  ❌ 127.0.0.1:$$p ($$code)"; \
		fi; \
	done
	@code=$$(curl -s -o /dev/null -w "%{http_code}" --max-time 3 http://127.0.0.1:8204/health || echo 000); \
	if [ "$$code" = "200" ]; then \
		echo "  ✅ 127.0.0.1:8204 user-server (200)"; \
	else \
		echo "  ❌ 127.0.0.1:8204 user-server ($$code)"; \
	fi

# =============================================================================
# Laya 决策服务（ModernBERT-large 421M，host-only torch，可选组件）
# -----------------------------------------------------------------------------
# 与 llama.cpp 三件套独立：端点 POST 127.0.0.1:8210/v1/decide
# =============================================================================
laya-models:
	bash scripts/inference-host/download-laya.sh

laya-up:
	bash scripts/inference-host/start-laya.sh

laya-down:
	bash scripts/inference-host/stop-laya.sh

laya-warmup:
	bash scripts/inference-host/warmup-laya.sh

laya-test:
	bash scripts/inference-host/smoke-laya.sh

laya-logs:
	@tail -F $${HIVEMTK_RUNTIME_DIR:-$$HOME/.hivemtk/runtime}/laya.log

# =============================================================================
# user-server 宿主机二进制构建
# =============================================================================
user-build:
	@echo "🔨 编译 user-server 二进制..."
	@mkdir -p user-server/bin
	cd user-server && CGO_ENABLED=0 $(GO_BUDGET_RUNNER) build -o bin/user-server ./cmd/api
	@echo "✅ user-server 二进制已构建到 user-server/bin/user-server"
	@echo "运行：cd user-server && ./bin/user-server"

# =============================================================================
# 前端构建
# =============================================================================
web-build:
	cd user-web && npm install && npm run build && cd ..
	@echo "✅ user-web 已构建"

sdk-build:
	cd embed-sdk && npm install && npm run build && cd ..
	@echo "✅ embed-sdk 已构建"

# =============================================================================
# 本地开发 - air 热更新（2026-08-18 约束化）
# -----------------------------------------------------------------------------
# 工作流：
#   1) cp .env-example .env && 编辑敏感字段（首次或换机）
#   2) make dev-install   一次性安装 air（已装则跳过）
#   3) make dev           air 监听 .go / .yaml / .html / ../.env → 自动重编+重启
#
# 改 .go 文件 → 1~2s 后浏览器刷新即生效
# 改 ../.env / config.yaml → 1~2s 后自动重启（配置热重载，无需手动）
# 改 .html 模板 / .yaml / .json → 同样触发重编
#
# 不需要：go build / go run / docker compose restart user-server
# =============================================================================
USER_SERVER_DIR = user-server
# air-verse/air 是 cosmtrek/air 2024 后的新家（github.com/cosmtrek/air 仍能 install，
# 但新版本已合并到 air-verse/air；这里用 air-verse 路径以避免被废弃警告）
AIR_PKG = github.com/air-verse/air@latest

dev-install:
	@if ! command -v air >/dev/null 2>&1; then \
		echo "📦 正在安装 air 热更新工具..."; \
		go install $(AIR_PKG); \
		echo "✅ air 安装完成（位于 \$$HOME/go/bin/）"; \
		echo "💡 如未在 PATH，请执行:  export PATH=\$$HOME/go/bin:\$$PATH"; \
	else \
		echo "✅ air 已安装：$$(air -v 2>&1)"; \
	fi

# 守护式 dev 入口：
#   - 自动 install air
#   - 自动 source ../.env（air.cmd 内部已 source；本 target 仅打印可读的启动提示）
#   - 启动 air，监听 user-server/ 工作目录
dev: dev-install
	@echo "=========================================="
	@echo "🚀 user-server 热更新模式（air）"
	@echo "=========================================="
	@echo "  工作目录  : $$(pwd)/$(USER_SERVER_DIR)"
	@echo "  监听文件  : *.go *.yaml *.html *.json ../.env"
	@echo "  触发动作  : 重新编译 ./cmd/api → 杀掉旧进程 → 拉起新进程"
	@echo "  性能      : 首次冷编 ~6s，增量热编 ~1.5s（Mac M1 16GB 经验值）"
	@echo "  停止      : Ctrl+C 或另起终端 make dev-stop"
	@echo "=========================================="
	@echo "💡 第一次跑请先："
	@echo "     cp .env-example .env && 编辑敏感字段"
	@echo "     make db-up                       # 启动 PG + Redis（数据层）"
	@echo "     make inference-host-up           # 启动 llama.cpp 推理栈（可选）"
	@echo ""
	@if [ ! -f .env ]; then \
		echo "⚠️  未发现 .env，将使用 config.yaml 中的默认值启动（DB/Redis/LLM 可能连不上）"; \
		echo "   建议先: cp .env-example .env"; \
		echo ""; \
	fi
	@cd $(USER_SERVER_DIR) && air

dev-stop:
	@pkill -f "air -c" 2>/dev/null || true
	@pkill -f "air$" 2>/dev/null || true
	@pkill -f "$(USER_SERVER_DIR)/tmp/main" 2>/dev/null || true
	@pkill -f "tmp/main" 2>/dev/null || true
	@echo "✅ air 进程已停止"

# 清理 air 临时产物（重新冷启动时建议先跑）
dev-clean:
	@rm -rf $(USER_SERVER_DIR)/tmp
	@echo "✅ 已清理 $(USER_SERVER_DIR)/tmp/（air 临时二进制 + 日志）"

# 打印热重载工作流自检清单
dev-help:
	@echo "=========================================="
	@echo "user-server 热重载工作流速查"
	@echo "=========================================="
	@echo ""
	@echo "  1. make dev-install    一次性安装 air（已装跳过）"
	@echo "  2. cp .env-example .env   配置敏感字段（首次）"
	@echo "  3. make db-up          启动 PG + Redis"
	@echo "  4. make inference-host-up  启动 LLM/Embedding/Rerank（可选）"
	@echo "  5. make dev            启动 user-server + 热重载"
	@echo ""
	@echo "日常开发只需要 step 5：保存 .go → 1~2s 自动重启 → 浏览器刷新"
	@echo ""
	@echo "故障排查："
	@echo "  - air 不重启    : tail -f user-server/tmp/air.log"
	@echo "  - 编译失败      : air 停止在错误状态，修复后保存文件即继续"
	@echo "  - 端口被占用    : lsof -i :8204 ; make dev-stop"
	@echo "  - 完全卡死      : make dev-clean && make dev"
	@echo "  - 不监听 .env   : 确认 user-server/.air.toml 中 include_file 含 ../.env"

# =============================================================================
# 一键全栈（开发模式）
# =============================================================================
dev-all:
	@echo "=========================================="
	@echo "🚀 一键启动开发全栈"
	@echo "=========================================="
	@make db-up
	@sleep 3
	@make inference-host-up
	@make inference-host-warmup
	@echo ""
	@echo "=========================================="
	@echo "✅ 数据层 + 推理栈已启动"
	@echo ""
	@echo "现在请在另一个终端执行："
	@echo "  make dev         # user-server 热更新"
	@echo "  cd user-web && npm run dev   # 前端"
	@echo "=========================================="

dev-down:
	@make inference-host-down || true
	@make db-down || true
	@make dev-stop || true
	@echo "✅ 全栈已停止"

# =============================================================================
# 代码质量护栏（P0-1：架构依赖规则见 user-server/.golangci.yml depguard）
# =============================================================================
.PHONY: lint lint-config-verify lint-install lint-install-force lint-version-check vet test-go test-service test-go-fast test-service-fast test-db-fast-up test-db-fast-down fmt fmt-check test-db-prune go-cache-trim audit audit-artifacts audit-secrets wire-contract

# 必须与 .github/workflows/user-server-ci.yml 里 golangci-lint-action 的 version 同步。
# 上一版是死 pin v2.1.6：它由 go1.24 构建，跑本仓声明的 go1.25 直接
# `can't load config: the Go language version ... is lower than the targeted Go version`，
# 于是 `make lint` 从来没真正分析过任何东西，却仍然"退出 0"（第二十五轮实测）。
GOLANGCI_LINT_VERSION := v2.14.0

# 编译器和内嵌解析器都必须兼容项目工具链。v2.10.0 即使用 go1.27.4 重编，
# 其 x/tools v0.42.0 仍只能读 V2，导入 unicode 的 Go1.27.4 V5 数据会 typecheck 失败。
# v2.13.2 的 x/tools v0.49.0 也只到 V4；固定 v2.14.0 的 v0.50.0 才支持 V5。
# 安装和执行均使用 go.mod 的 toolchain，并核对二进制自身的构建版本；
# 只在执行时设置 GOTOOLCHAIN 无法替换已编入二进制的分析器。
# 命令行 --timeout 覆盖 .golangci.yml 的 5m（大仓全量 typechecking 慢，负载下 5m/10m 实测都不够）。
GOLANGCI_TOOLCHAIN := $(shell awk '$$1=="toolchain"{print $$2; exit}' user-server/go.mod)

lint-install:
	@which golangci-lint >/dev/null 2>&1 || GOTOOLCHAIN=$(GOLANGCI_TOOLCHAIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# lint-install 只在"PATH 上完全没有二进制"时才装，版本漂移到这里强制对齐
lint-install-force:
	@GOTOOLCHAIN=$(GOLANGCI_TOOLCHAIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# 版本守卫：CI 按 workflow 的 pin 跑分析，本地按 PATH 上的二进制跑，两边不一致
# 等于两套护栏 —— "本地绿 / CI 红"就是这么来的。所以 lint 前先把两边对一次。
lint-version-check:
	@ci=$$(awk '/^ +version: v[0-9]+\.[0-9]+\.[0-9]+/ {sub(/^ +version: v/, ""); print; exit}' .github/workflows/user-server-ci.yml); \
	version_output=$$(golangci-lint --version 2>/dev/null); \
	local_ver=$$(printf '%s\n' "$$version_output" | awk '{for (i = 1; i <= NF; i++) if ($$i == "version") {print $$(i+1); exit}}'); \
	build_go=$$(printf '%s\n' "$$version_output" | awk '{for (i = 1; i <= NF; i++) if ($$i == "with") {print $$(i+1); exit}}'); \
	if [ -z "$$ci" ]; then \
		echo "❌ 解析不到 CI 的 golangci-lint 版本 pin（workflow 里那行 version: vA.B.C 被改了？）"; exit 1; \
	fi; \
	if [ "v$$ci" != "$(GOLANGCI_LINT_VERSION)" ]; then \
		printf '%s\n' "❌ golangci-lint 安装版本漂移：Makefile=$(GOLANGCI_LINT_VERSION) CI=v$${ci}，请同步固定版本"; exit 1; \
	fi; \
	if [ -z "$$local_ver" ]; then \
		echo "❌ 本机没有 golangci-lint，执行 make lint-install-force（装 $$ci）"; exit 1; \
	fi; \
	if [ "$$ci" != "$$local_ver" ]; then \
		printf '%s\n' "❌ golangci-lint 版本漂移：CI=$${ci} 本机=$${local_ver}，执行 make lint-install-force"; exit 1; \
	fi; \
	if [ -z "$(GOLANGCI_TOOLCHAIN)" ] || [ "$$build_go" != "$(GOLANGCI_TOOLCHAIN)" ]; then \
		printf '%s\n' "❌ golangci-lint 构建工具链不匹配：项目=$(GOLANGCI_TOOLCHAIN) 本机=$${build_go}，执行 make lint-install-force"; exit 1; \
	fi; \
	printf '%s\n' "✅ golangci-lint 版本与 CI 一致：$${ci}，构建工具链=$${build_go}"

# 架构护栏：分层依赖方向 + depguard 规则（提交前必跑）
lint: lint-install lint-version-check
	cd user-server && GOTOOLCHAIN=$(GOLANGCI_TOOLCHAIN) golangci-lint run ./... --timeout 20m

# 配置文件自身的校验门：写歪时唯一会出声的地方，所以它不能摘。
# 为什么单独成一步并自带重试：v2.10.0 的 `golangci-lint config verify` 要先 HTTPS
# 拉一次 JSON Schema（URL 由版本号拼出来，二进制里没有离线开关；配置文件顶部也不能
# 声明 `$schema` 指向本地文件——实测写 `$schema:` 会被 v2 schema 判成
# "additional properties '$schema' not allowed"）。原先这一步由 golangci-lint-action
# 内部的 verify 顺带完成，一次请求不重试：实测出现过 runner 侧
# `context deadline exceeded` 把整个 static-gates 作业带红，而同一份 .golangci.yml
# 在前两笔提交上都校验通过——红因是网络抖动，不是配置。
# 为什么不干脆 verify:false：`golangci-lint run` 对未知配置键是静默忽略的。实测在
# run: 块里塞一行 totallyBogusKey: 1，config verify 退 3 并点名该键，run 却照常
# 输出 "0 issues."——配置写歪时 depguard 可以无声失效，能报警的只有这道门。
# 重试只吸收抖动：真配置错三次都红，每次的红因都由命令原样打出来。
# ⚠️ 本 recipe 里读 shell 变量必须写 $${attempt}：`${attempt}` 会被 make 先展开成
# 它自己的（空）变量，于是退出条件 [ "" -ge 3 ] 恒为假——三次上限根本不开火，
# 配置真错时这里会无限重试。
lint-config-verify: lint-install lint-version-check
	@cd user-server; \
	attempt=1; \
	while true; do \
		if golangci-lint config verify; then \
			echo "OK: .golangci.yml 通过 JSON Schema 校验（第 $${attempt} 次尝试）"; \
			exit 0; \
		fi; \
		echo "WARN: 第 $${attempt} 次 config verify 未通过（红因见上一条命令输出）"; \
		if [ "$${attempt}" -ge 3 ]; then \
			echo "FAIL: .golangci.yml 三次校验均未通过"; \
			exit 1; \
		fi; \
		attempt=$$((attempt + 1)); \
		sleep 3; \
	done

vet:
	cd user-server && go vet ./...

# 自动格式化（gofmt 语义等价，可放心批量执行）
fmt:
	cd user-server && gofmt -w $$(gofmt -l . | grep -v '^vendor/')

# 格式门禁：gofmt -l 非空即失败，与 CI 同口径。
# 为什么必须独立于 golangci-lint：user-server/.golangci.yml 的 run.tests=false，
# 其 formatters.gofmt 只覆盖**生产代码**，测试文件完全不被 lint。
# 历史上因此积累 34 个未格式化文件（见 TASKS_AUDIT_2026-09-16.md · FMT-01）。
#
# ⚠️ 2026-09-16 更正：gofmt **不能**写进 .golangci.yml 的 linters.enable。
# v2 报 `gofmt is a formatter` 并拒绝加载整个配置 —— 那会让 govet 与 depguard
# 一道失效，等于把架构护栏静默关掉（FMT-01 首版正是踩了这个坑，现已修）。
# ⚠️ 2026-09-20 更正（A7）：原来只比 gofmt -l 的 **stdout**，是有洞的 ——
# 文件根本解析不了时，文件名既不进 stdout、`-e` 也不补进 stdout，报错只出现在
# stderr 且 rc=2 ⇒ 这个门对着语法坏掉的文件照样打 ✅（canary 实测复现：
# 一个缺右括号的 .go 让 make fmt-check 退出 0）。现在把 stderr 也当失败。
fmt-check:
	@cd user-server && gofmt_out=$$(gofmt -l . 2>/dev/null | grep -v '^vendor/'); \
	gofmt_err=$$(gofmt -l . 2>&1 >/dev/null); \
	if [ -n "$$gofmt_err" ]; then \
		echo "❌ 以下文件 gofmt 无法解析（语法已坏，格式门原先看不见它）："; \
		echo "$$gofmt_err"; \
		exit 1; \
	fi; \
	if [ -n "$$gofmt_out" ]; then \
		echo "❌ 以下文件未通过 gofmt（执行 make fmt 修复）："; \
		echo "$$gofmt_out"; \
		exit 1; \
	fi; \
	echo "✅ gofmt 检查通过"

# 本地全量 Go 测试。
#
# -p 1 保留为保守默认，与 .github/workflows/user-server-ci.yml:562-566 保持一致。
# 2026-11-05 修复了 testutil 槽位咨询锁的生命周期 bug：维护连接曾是局部变量，
# GC 后连接关闭、会话级锁提前释放，另一个测试进程会抢到同一槽位并 DROP 正在
# 使用的库（旧注释把它误记成 reply_guard/delayed-<id> 的跨包串味）。
# 同树实测：service+repository+pkg/db 三包 `-p 3` 并发全绿（service 490.8s /
# repository 124.9s / pkg/db 207.6s）。controller 当时被另一分支在途 import cycle
# 阻塞未参与，故本轮不改 CI/默认值；本地需要提速可显式 -p 3（前提是 controller 可编译）。
# -timeout 1800s：全量跑时 service 在累积 I/O 负载下实测 727s（2026-11-05 同树
# 全量门禁，149 包全绿），900s 只剩 173s 余量；CI 的 service 分片用 2400s，本地取 1800s。
#
# 与 CI 的有意差异：本地不加 -short（跳过 Short() 门控用例会漏问题）、不加 -race
# （全量耗时数倍拉长，本地不适用）。
# EMBEDDING_ALLOW_FALLBACK=true 与 CI workflow 的全局 env 同名同值：不设时
# knowledge 流水线会去连未启动的 8208，单包实测 199.3s→75.1s（全耗在 HTTP 超时）。
# 需要更快时用 make test-go-fast（连 fsync=off 专用测试库，见 docker-compose.test.yml）。
#
# [AV-02 接手] 认证预检门（加固⑤）：全量之前先只读验证测试实例可达且凭证有效
# （TestTestDBAuthenticationPreflight：SELECT 1 + current_database，不建库不建表，
# 配置缺失时是 Fatal 而不是 Skip）。预检失败（缺配置/坏口令/不可达）直接失败不进
# 全量 —— 坏密码快速退出且不回退空口令/业务端口，由 testutil 配置门 + 本门共同保证。
TESTDB_AUTH_GATE := go test ./internal/pkg/testutil -count=1 -run '^TestTestDBAuthenticationPreflight$$'
MAKEFILE_DIR := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))
GO_BUDGET_RUNNER := bash $(MAKEFILE_DIR)/scripts/check-build-budget.sh go

# A-13 DX：本地跑测试前自动从 hivemtk/.env 导出 POSTGRES_TEST_PASSWORD
# （已在环境里的不覆盖；不写死密钥，仅转发）。test-go-fast/test-service-fast
# 已自带凭证获取，无需此段。
test-env:
	@if [ -z "$$POSTGRES_TEST_PASSWORD" ] && [ -f .env ]; then \
		_password=$$(grep -E "^POSTGRES_PASSWORD=" .env | head -1 | cut -d= -f2-); \
		if [ -n "$$_password" ]; then \
			printf '%s\n' '[test-env] .env 中已找到口令；请在当前 shell 执行下面的命令（不显示口令）：' \
			'  export POSTGRES_TEST_PASSWORD="$$(grep -E "^POSTGRES_PASSWORD=" .env | head -1 | cut -d= -f2-)"'; \
		else echo "[test-env] .env 无 POSTGRES_PASSWORD"; fi; \
	elif [ -n "$$POSTGRES_TEST_PASSWORD" ]; then echo "[test-env] POSTGRES_TEST_PASSWORD 已设置"; \
	else echo "[test-env] 未找到 .env 且 POSTGRES_TEST_PASSWORD 未设置"; fi

test-go:
	cd user-server && EMBEDDING_ALLOW_FALLBACK=true $(TESTDB_AUTH_GATE) && \
	EMBEDDING_ALLOW_FALLBACK=true $(GO_BUDGET_RUNNER) test ./... -count=1 -p 1 -timeout 3000s

# 单跑 `internal/service` 一包。
#
# 2026-11-05 本机 `-p 1` 实测 372.3s（同一工作树优化前 729.0s，-48.9%）；
# 默认 10m0s 现在通常够用，但历史负载波动可到 700-880s，30m 宽余量保留。
# 慢因已从每用例 DropTable+AutoMigrate（旧：AutoMigrate 311s + Normalize 115.6s /
# 2375 次建库）降为 TRUNCATE 的 PG 文件 fsync（新：151.9s / 2375 次）；
# 用 fsync=off 专用库再降到 245.0s（setup 仅 39.7s = 16.1%，truncate 18.4s）：
# make test-db-fast-up + make test-service-fast（docker-compose.test.yml，端口 8217；
# 业务库 mtk-postgres 不动）。
test-service:
	cd user-server && EMBEDDING_ALLOW_FALLBACK=true $(TESTDB_AUTH_GATE) && \
	EMBEDDING_ALLOW_FALLBACK=true $(GO_BUDGET_RUNNER) test ./internal/service -count=1 -p 1 -timeout 30m

# 专用 fsync=off 测试库（见 docker-compose.test.yml）。
# 只给 go test 用，数据可丢；与业务库 mtk-postgres 完全隔离。
test-db-fast-up:
	docker compose -f docker-compose.test.yml up -d mtk-postgres-test
	@for i in $$(seq 1 30); do \
	  s=$$(docker inspect -f '{{.State.Health.Status}}' mtk-postgres-test 2>/dev/null || true); \
	  if [ "$$s" = "healthy" ]; then \
	    echo "mtk-postgres-test 就绪（127.0.0.1:$${USER_POSTGRES_TEST_HOST_PORT:-8217}）"; exit 0; \
	  fi; \
	  sleep 1; \
	done; \
	echo "mtk-postgres-test 未就绪：docker logs mtk-postgres-test" >&2; exit 1

test-db-fast-down:
	docker compose -f docker-compose.test.yml down

# 快速测试目标：连 fsync=off 专用库（默认 127.0.0.1:8217），
# 密码从容器读，不落盘。使用前先 make test-db-fast-up。
# [AV-02 接手] 环境统一 export 后先跑 $(TESTDB_AUTH_GATE) 认证预检门再放行全量
# （加固⑤：预检失败不进任何 DDL/全量套件；POSTGRES_TEST_DSN 显式置空，
# 防继承的业务 DSN 把连接重定向到未预检实例）。
# 2026-11-05 实测：service 245.0s（4097 PASS / 0 FAIL，setup 39.7s / 2375 次调用）。
# -p 3：跨包并行，靠槽位咨询锁给每个包进程独立测试库（锁生命周期 bug 已修）。
# 全量实测 12.9 分钟（149 包 0 失败；-p 1 各包合计 1804s，约 30 分钟；
# 未开降级时 -p 3 也要 21.7 分钟）。service 是主长杆（-p 3 下约 312s）；
# knowledge/service 未开降级时 471s，开 EMBEDDING_ALLOW_FALLBACK 后约 82s。
# CI 仍用 -p 1 保持资源可预期。
test-go-fast:
	@set -eu; \
	  password="$$(docker exec mtk-postgres-test printenv POSTGRES_PASSWORD)"; \
	  user="$$(docker exec mtk-postgres-test printenv POSTGRES_USER)"; \
	  test -n "$$password" && test -n "$$user" || { echo '测试容器凭证缺失，拒绝运行测试' >&2; exit 1; }; \
	  cd user-server; \
	  export POSTGRES_TEST_DSN= POSTGRES_TEST_HOST=127.0.0.1 \
	    POSTGRES_TEST_PORT=$${USER_POSTGRES_TEST_HOST_PORT:-8217} \
	    POSTGRES_TEST_USER="$$user" POSTGRES_TEST_PASSWORD="$$password" \
	    POSTGRES_TEST_DBNAME=user_db_test EMBEDDING_ALLOW_FALLBACK=true; \
	  $(TESTDB_AUTH_GATE); \
	  $(GO_BUDGET_RUNNER) test ./... -count=1 -p 3 -timeout 1800s

test-service-fast:
	@set -eu; \
	  password="$$(docker exec mtk-postgres-test printenv POSTGRES_PASSWORD)"; \
	  user="$$(docker exec mtk-postgres-test printenv POSTGRES_USER)"; \
	  test -n "$$password" && test -n "$$user" || { echo '测试容器凭证缺失，拒绝运行测试' >&2; exit 1; }; \
	  cd user-server; \
	  export POSTGRES_TEST_DSN= POSTGRES_TEST_HOST=127.0.0.1 \
	    POSTGRES_TEST_PORT=$${USER_POSTGRES_TEST_HOST_PORT:-8217} \
	    POSTGRES_TEST_USER="$$user" POSTGRES_TEST_PASSWORD="$$password" \
	    POSTGRES_TEST_DBNAME=user_db_test EMBEDDING_ALLOW_FALLBACK=true; \
	  $(TESTDB_AUTH_GATE); \
	  $(GO_BUDGET_RUNNER) test ./internal/service -count=1 -p 1 -timeout 30m

# 跨端线上契约清单（SaaS 审计 A10）
#
# 两个仓各自定义同一批跨端结构（开户登记 / 心跳 / 订单 / 模块下发）。Go 编译器看不见
# 另一侧，所以"一边改了 json tag、两边都能编译、两边用例都能绿"是常态，线上表现是
# 对面的键被静默忽略、字段永远是零值。两道判据：
#   1. 本仓 struct ⇄ `user-server/docs/contracts/cross-repo-wire.json`（反射生成）；
#   2. 本仓清单 ⇄ 平台仓 `platform-server/docs/contracts/cross-repo-wire.json`
#      （类型集相等 + 租户字段 ⊆ 平台字段 + 平台必填 ⊆ 租户）。
# 第 2 条要平台仓在场；单仓 CI 是 `.github/workflows/wire-contract.yml`，那里用
# `--allow-missing-platform` 显式降级并响亮打印。
#
# 重新生成清单：cd user-server && UPDATE_WIRE_MANIFEST=1 go test ./internal/pkg/wirecontract/
wire-contract:
	cd user-server && go test ./internal/pkg/wirecontract/ -count=1
	@python3 user-server/scripts/check-wire-contract.py

# 清理 testutil **旧版**遗留的进程级测试库（user_db_test_<pid> / user_db_test_bench_<pid>）。
#
# 背景：testutil 曾每个测试进程建一个独立库且**从不 DROP**（Go 无进程退出钩子），
# 实测累积 1466 个孤儿库 / 19 GB。详见 docs/architecture/TASKS_AUDIT_2026-09-16.md · RISK-07/HYG-02。
#
# ⚠️ 2026-09-18：根因已由 HYG-02 修复（改为固定槽位库 user_db_test_slot<N>）。
# 槽位库是**合法常驻资产**，不得删除 —— 过滤条件据此从
# `LIKE 'user_db_test_%'`（会把 8 个槽位库误报为孤儿）收紧为仅匹配 PID 数字后缀。
#
# 默认只列出（安全）；确认无误后加 APPLY=1 才真正 DROP。
#   make test-db-prune            # 只列
#   make test-db-prune APPLY=1    # 真删
test-db-prune:
	@cd user-server && set -a && . ../.env && set +a; \
	PW="$$POSTGRES_PASSWORD"; \
	ORPHAN_RE="^user_db_test(_bench)?_[0-9]+$$"; \
	if [ "$$APPLY" = "1" ]; then \
		echo "⚠️  APPLY=1：即将 DROP 全部 PID 形态孤儿库（不含 slot 槽位库）"; \
		docker exec -e PGPASSWORD="$$PW" mtk-postgres psql -U admin -p 8202 -d postgres -tAc \
			"SELECT 'DROP DATABASE IF EXISTS \"'||datname||'\";' FROM pg_database WHERE datname ~ '$$ORPHAN_RE';" \
			| docker exec -i -e PGPASSWORD="$$PW" mtk-postgres psql -U admin -p 8202 -d postgres; \
		echo "✅ 清理完成"; \
	else \
		echo "（只列不删。确认后执行 make test-db-prune APPLY=1）"; \
		docker exec -e PGPASSWORD="$$PW" mtk-postgres psql -U admin -p 8202 -d postgres -tAc \
			"SELECT count(*)||' 个孤儿测试库，共 '||coalesce(pg_size_pretty(sum(pg_database_size(datname))),'0 bytes') FROM pg_database WHERE datname ~ '$$ORPHAN_RE';"; \
	fi

# 给 Go 构建缓存按分配量封顶（默认只报数，CAP/apply 才动手）。
#
# 登记本目标的原因：Go 侧**没有**容量上限这个东西 —— `go env -w GOCACHE` 只能换目录，
# 缓存按内容寻址只增不减，唯一内建的收缩手段是 `go clean -cache`（整体清空，下一次全量
# 构建从零开始）。实测两个缓存分别长到 55 GB / 33 GB，而共享盘只剩 14 GB 时，门禁会因
# 写不下而报出与代码无关的红 —— 那时"红"读起来像缺陷，实际是磁盘。
# 按年龄裁无效（大对象与新条目混在一起），故按大小排序删、够数即停；条目删了只会重编，不影响正确性。
#   make go-cache-trim                 # dry-run：只报每个目标的分配量与"够数要删几条"
#   make go-cache-trim CAP=8 APPLY=1   # 每个缓存封顶 8 GB
go-cache-trim:
	@args="--cap $${CAP:-8}"; \
	if [ "$${APPLY:-0}" = "1" ]; then args="$$args --apply"; fi; \
	for d in $${EXTRA_CACHE:-}; do args="$$args --cache $$d"; done; \
	bash scripts/trim-go-cache.sh $$args

# =============================================================================
# 静态审计护栏（本地与 CI 同口径）
#
# 2026-09-16 审计（TOOL-05）：audit_api_contract.py 与 audit-cross-package-ports.sh
# **此前均未接入任何 workflow** —— 等于"写了检查但从不执行"。其中前者是
# 「功能连贯性」维度唯一的自动化检查：它不在 CI 里，前端调用一个不存在的
# 后端路由就能一路合入而无人拦截。
#
# 现已接入 .github/workflows/api-contract.yml；本目标用于本地同口径预检。
#
# 注：check-architecture.sh 不在本目标内 ——
#   ① 它已由 user-server-ci.yml 单独执行（无需重复）；
#   ② 它是全部静态检查里结构上最重的：对 internal/ 下 715 个 *_test.go 逐文件 spawn 3 个 grep、
#      再对 internal/service 下 634 个 .go 逐文件 spawn 2 个 grep（合计约 3400 次进程创建），
#      故不适合放进"改一行前端就顺手跑一下"的目标。
#   需要时直接 `bash scripts/check-architecture.sh`。
# =============================================================================
audit:
	@echo "── env-example 覆盖闸（N-7：安全键必查+Getenv 读点棘轮）──"
	@python3 scripts/check-env-example-coverage.py
	@echo "── 第三方清单对账闸（O-1：go.mod/lock 变更须同步刷新 THIRD_PARTY_LICENSES.md）──"
	@bash scripts/gen-third-party-notice.sh --check
	@echo "── 前后端 API 契约（UNMATCHED 必须为 0，且不得出现通配 key）──"
	@python3 scripts/audit_api_contract.py --strict
	@echo "── 对外错误原文棘轮（存量逐项对账，不许新增）──"
	@python3 scripts/test_check_error_leak.py
	@python3 scripts/check-error-leak.py user-server
	@echo "── GORM-only 门禁（业务包禁 Exec/Raw，strict：违规即红）──"
	@bash user-server/scripts/check-gorm-only.sh
	@echo "── 后台任务租户归属门（新增后台任务必须显式声明扇出/租户无关；纯静态）──"
	@python3 scripts/check-tenant-ctx-writes.py
	@echo "── 事件发布租户门（租户域事件只能经 event.PublishCtx 盖章）──"
	@python3 scripts/check-event-publish-tenant.py
	@echo "── 服务面禁 stdout 直出门（fmt.Print 绕 zerolog=丢租户上下文/脱敏链；migration/cmd/_test 按口径排除）──"
	@python3 scripts/check-stdout-print.py
	@echo "── 跨包端口单一源 ──"
	@bash scripts/audit-cross-package-ports.sh
	@echo "── 组件类型声明不得指向已删除的组件 ──"
	@python3 scripts/check_component_types.py
	@echo "── 已退役渠道符号不得在生成代码回潮（自测 python3 scripts/test_check_retired_channel_symbols.py）──"
	@python3 scripts/test_check_retired_channel_symbols.py
	@python3 scripts/check-retired-channel-symbols.py
	@echo "── 有写入路径的模型必须登记 AutoMigrate ──"
	@python3 scripts/check_model_migration.py
	@echo "── 文档相对链接在干净 checkout 里必须可解析 ──"
	@python3 scripts/check-md-links-offline.py .
	@echo "── workflow 引用完整性（with.file/steps.id/needs/artifact 配对）──"
	@python3 scripts/check_workflow_refs.py --repo .
	@echo "── action 运行时（runs.using）：node16/node20 站点必须已迁或有对上账本的豁免 ──"
	@python3 scripts/check-action-runtime.py --repo .
	@echo "── 被作业实际执行的门，其脚本与判据文件必须在该工作流的 paths 触发面里 ──"
	@python3 scripts/check-ci-gate-paths.py --repo .
	@echo "── CI 的 PG 名额必须显式声明、被现测、且 ≥ 代码侧池上界之和（两边同源，改一边就红）──"
	@python3 scripts/check-ci-pg-capacity.py --repo .
	@echo "── 生产代码读取的 env 键必须在文档面/工具豁免/基线里可发现 ──"
	@python3 scripts/check-env-coverage.py
	@echo "── 参数中心登记的每条动态参数要么真有人读、要么文案自己承认未接线（接线后不撤标注也红）──"
	@python3 scripts/check-config-param-readpoints.py
	@echo "── 种子默认值必须与代码兜底常量一致（读侧与校验侧共用同一口径）──"
	@python3 scripts/check-config-param-defaults.py
	@echo "── 新增的可调旋钮常量必须入库；已是 Get*() 兜底实参的算已接线 ──"
	@python3 scripts/check-hardcode-tunable.py
	@echo "── 参数 key/group 命名规范、组内唯一、runtime 白名单无幽灵组 ──"
	@python3 scripts/check-config-param-keystyle.py
	@echo "── i18n 真接入占比只许涨不许跌（含 $$t() 形态），各语言包齐整 ──"
	@python3 scripts/check-i18n-coverage.py
	@echo "── 文本编码：非 UTF-8 字节 / U+FFFD 替身字符 / 双重编码签名（替身只放行 text-encoding.baseline 登记的刻意用法）──"
	@python3 scripts/check-text-encoding.py
	@echo "── SQL 种子/迁移不得含明文凭证（T-P0-0023：merchant_key/appKey/私钥/高熵串；反向测试 bash scripts/check-sql-secrets.test.sh）──"
	@python3 scripts/check-sql-secrets.py
	@echo "── 已清零的假性未完成资产（假回执/假状态/零装配点）不得长回来 ──"
	@bash scripts/check-cleared-fake-assets.sh --repo .
	@echo "── 用例不得在被调函数能交回 (nil, nil) 的返回值上未判空即解引用 ──"
	@python3 scripts/check-test-nil-deref.py
	@echo "── 协程体不得直读「测试会改写」的包级注入点（进协程前快照成本地值）──"
	@python3 scripts/check-async-global-read.py
	@echo "── 裸 go 语句门（不带 recover 的 go 站点数棘轮：请求路径已清零，存量见 scripts/bare-go.baseline；自测 bash scripts/check-bare-go.test.sh）──"
	@python3 scripts/check-bare-go.py --repo .
	@echo "── 第二跳：被异步链经默认实现读到的全局，读写必须各走自己的 accessor（注册表 seam-guard.registry）──"
	@python3 scripts/check-seam-guard.py
	@echo "── 业务面裸 go func( 收口门（CC-01 刀2）：spawn 闭包体须自带 recover 或带 gospawn-ok 豁免标记；cmd/_test/测试基建/async 实现层按口径排除 ──"
	@python3 scripts/check-naked-goroutine.py
	@echo "── 全仓 shell 文件：shellcheck error 级零容忍 ──"
	@bash scripts/check-shellcheck.sh
	@echo "── bash 3.2 + UTF-8：变量紧跟中文的展开形状闸 ──"
	@bash scripts/check-shell-cjk-expansion.sh
	@echo "── 全仓 shell 文件必须被 mac 出厂那版 bash（3.2）读通；解析器不是 3.x 时本门自报 SKIP，不冒充绿 ──"
	@bash scripts/check-bash32-parse.sh
	@echo "── 常驻变异电池的每份产物都必须写着「这轮读的是哪一笔字节」（轴一形状含 A5 归属／A6 口径对账，A7 名字轴拦「编译绿、跑到那行才 NameError」的悬空调用，轴二实测最近一轮；两份台账 D0–D4／O1–O5 各带上界与过期判据）──"
	@python3 scripts/check-battery-identity.py --quiet-ok
	@echo "── RouteSurface 电池锚点前置（12 格）：守卫源码搬家后锚点会静默失效，本档只验锚点不装架、不跑 go ⇒ 绿≠有牙（四刀真杀要会编 Go 的执行点，仍留本地）──"
	@python3 scripts/mut_route_surface.py --check
	@echo "── 路由消费面取证器的口径自检（10 枚控制，含两条极性对：夹具锚点与模块说明符都不许算消费方）──"
	@python3 scripts/route-consumer-triage.py --self-check
	@echo "── 菜单×路由×守卫三方对账器的口径自检（40 枚控制：两向错配各自开火且有极性对、BLOCK 拆两档的挂载区间正反两枪、UNROUTED 的调用点抽取覆盖面）──"
	@python3 scripts/menu-route-role-audit.py --self-check
	@echo "── vite 主版本守卫：7 个 pin 必须同主版本，锁文件不得落后一个 minor（OPT-FE-07）──"
	@bash scripts/check-vite-version.sh
	@echo "── 依赖策略门（弃维护库引用面 / 声明形状 / 禁入名单；不重复 govulncheck 与 npm audit 的 CVE 面）──"
	@python3 scripts/check-dependency-policy.py
	@echo "── SBOM 产物断言·工作流段（三份 SPDX 都被生成、都被上传；产物级断言在 sbom.yml 里跑，需要 syft）──"
	@python3 scripts/check-sbom-artifacts.py --workflow
	@echo "── 核心域分档覆盖率（每个核心包自己的底线，棘轮只许涨）──"
	@# 本地 profile 不是每台机器都有：没有时**大声跳过**而不是伪造绿，也不阻断
	@# 「改一行前端顺手跑一下 audit」的场景。CI 的 coverage 作业无条件跑本门
	@# （那里 profile 一定有），所以这里的跳过不会让门变成没人跑的空门。
	@if [ -s user-server/coverage/go-cover.out ]; then \
		python3 scripts/check-core-coverage.py --profile user-server/coverage/go-cover.out; \
	else \
		echo "  SKIP(未判定)：没有 user-server/coverage/go-cover.out —— 先跑"; \
		echo "  go test ./internal/... -p 1 -short -coverprofile=user-server/coverage/go-cover.out -covermode=atomic"; \
		echo "  本门在 CI 的 Coverage (user-server) 作业里无条件执行，本地跳过不等于通过"; \
	fi
	@# ── 默认口令探针（2026-11-16 审计 P1-2）：本机实例在跑才发请求；公开 seed 口令仍能登录⇒audit 红。
	@# 不可达 ⇒ 大声 SKIP 不冒充绿（rc=2 口径见 scripts/check-admin-default-credential.sh 头注；
	@# 部署链 deploy-api.sh 验收段无条件跑本探针，红灯记台账并阻断下一轮变更门）。
	@if curl -sf --max-time 2 "http://127.0.0.1:$${USER_SERVER_PORT:-8204}/api/health" >/dev/null 2>&1; then \
		bash scripts/check-admin-default-credential.sh || [ $$? -eq 2 ]; \
	else \
		echo "  SKIP(未判定)：127.0.0.1:$${USER_SERVER_PORT:-8204} 无响应——本机没起实例，探针这一维未跑（部署验收段无条件跑）"; \
	fi
	@echo "✅ 静态审计通过"

# 交付前专用：构建产物里的凭证扫描。**不在 audit / CI 里** ——
#   ① CI 的 checkout 里没有 */dist（.gitignore 排除），也没有 .env；
#   ② 现有两道秘密门都扫不到这一刻：check-secrets.sh 看 git 索引（产物永不进索引），
#      check-secrets-workspace.sh 的 find 里 `-path '*/dist/*' -prune` 主动跳过产物；
#      于是从 .env.local 之类（同样不入仓）被 vite 编进 bundle 的真凭证无人拦截。
#   产物是"秘密真正对外公开"的那一步，只能在本地构建完、上传/发布前跑。
#   缺 dist 目录或缺凭证键时脚本 rc=2（宁可报错，不静默零扫描）。
#   website/dist 是 2026-09-21 官网迁入本仓时补进来的：Pages 发布的就是这份产物，
#   而它比另外四个更"公开"（另外四份交给客户，这份推上公网 CDN），却一度不在清单里。
audit-artifacts:
	@bash scripts/check-secrets-artifacts.sh .env \
		user-web/dist user-web/browser_automation/dist embed-sdk/dist \
		website/dist

# 提交前专用：待纳管文件（已跟踪 + 未跟踪，即"正要进仓"的那一批）的明文凭证闸门。
# **不在 audit 里** —— A 项要把本机 .env 的真实凭证值逐个搜进待纳管文件，
# CI 既没有 .env、也绝不该有（把真凭证推上 runner 等于第二次泄露）；缺 .env 时
# 脚本 rc=2，而不是静默零扫描。
#
# 三个执行点，各守一层，缺一层就退回"只有作者手动跑"：
#   ① 本机自动层：.githooks/pre-push → scripts/pre-push-secrets.sh，
#      跑 full 模式 + scripts/check-secret-containment.py（真值×五面包含闸）。
#      启用前提 `git config core.hooksPath .githooks`；未设置时这一层不存在，
#      故冷启动文档与 scripts/pre-push-secrets.sh 头部都写了怎么确认。
#   ② CI 形状层：.github/workflows/secret-patterns.yml 只跑 `--patterns-only`
#      （B 段字面量模式，不需要 .env）+ 常驻反向测试，另有一步断言"CI 上 full
#      模式必须退 2"，防止哪天 A 段在 runner 上静默空跑冒充绿。
#   ③ 本目标：手动／单点复跑，也是给脚本改参数前的兜底入口。
#   gitleaks（.github/workflows/gitleaks-config.yml）是第四层，抓公开高置信度
#   模式，覆盖不到本仓自定义键名的字面量赋值。
# 登记本目标的直接原因：这道门自 81955cfc 起长期没有任何执行入口（无 CI、无 hook、
# 无 make 目标；`git log -S` 在 .github/ 与 Makefile 里都找不到第二处引用），只有各卡
# 作者手动跑一遍 —— 手动跑的代价是"红是不是常态"没人说得清：064c6a21 起 HEAD 上就挂着
# 一条 nm-host 测试夹具的命中，被两轮卡片验收看见并写下"非本卡文件、未代改"放行。
# 恒红的门与坏掉的门长得一样，故逐值豁免那条、并把入口固定在这三处。
audit-secrets:
	@bash scripts/check-secrets.sh

# 菜单 × live 路由守卫 × 前端调用图 三方对账（跨栈读数，需要测试库）。
#
# 真读数：live 守卫档位由 internal/router 的导出用例现打（ROUTE_GUARD_DUMP_FILE，
# 脚本自己去调 go test），再与 model/menu.go 的注册表面、user-web 的调用图对账。
#
# 它拦的三样编译／单测／lint 全都不会红：
#   ① 生成件 user-server/internal/model/menu_capability_routes.go 与再生成结果不一致
#      （改了菜单注册／路由守卫／前端调用图却没重跑 `--emit-go`，或手改了那份表）；
#   ② BLOCK 两档：整页死冒出一条，或页内残余与 scripts/menu-block-residual.baseline 对不上；
#   ③ UNROUTED：user-web/src/api 在打一条 live 路由表里没有的口（页面一调就 404）。
# CI 侧的执行点是 user-server-ci.yml 的 `test-race-core` 末步（带库那两片作业之一），
# 名册写 $RUNNER_TEMP；本地写进 docs/superpowers/specs/ledger/logs/MenuRouteAudit/<时间戳>/，
# 那份留痕就是这一轮的取证。
#
# 前提：本机库起着、.env 在位（缺库时脚本退 2 并抄出 go test 的红因，不静默零读数）。
#   make audit-rbac-surface
audit-rbac-surface:
	@set -a && . ./.env && set +a; \
	EMBEDDING_ALLOW_FALLBACK=true \
		python3 scripts/menu-route-role-audit.py \
		--check-go user-server/internal/model/menu_capability_routes.go
