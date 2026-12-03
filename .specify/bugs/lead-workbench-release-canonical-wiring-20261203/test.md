# Bug Test: canonical channelbus 装配

- Slug: lead-workbench-release-canonical-wiring-20261203
- Tested: 2026-12-03
- Result: source guards passed; package runtime tests blocked during compilation
- Evidence directory: /private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/lead-workbench-fallback-evidence-20261203

## Red/Green Evidence

修改前的 router-red.log、router-wiring-red.log 记录 canonical 路由和账号授权器装配缺失；router-ack-red.log 记录共享处置仓储、ACK setter、canonical 限流豁免、双管理档 migration 与退役 SSE CORS 断言失败。router-visitor-ws-red.log 记录未定义的访客 WS 装配回潮断言失败。均为真实测试退出 1。

在 user-server/internal/router 执行：

```sh
GOMAXPROCS=2 go test -p 1 source_guard_test.go ingress_unification_test.go channelbus_wiring_test.go -count=1 -v
```

router-complete-green.log：12 项 PASS，`ok command-line-arguments`，退出 0。覆盖 canonical 路由与守卫注册顺序、账号授权器、commit 依赖、共享处置仓储、ACK setter、迁移参数、限流豁免以及退役传输禁止回潮。

`gofmt -l router.go channelbus_wiring_test.go route_policy_gate_test.go` 无输出；`git diff --check` 退出 0；`python3 scripts/check-layer-boundary.py` 输出跨层违规 0、基线豁免 0、新增 0。

## Runtime Verification Blocked

同步 master 31965f54b 后，在 user-server 执行：

```sh
GOMAXPROCS=2 go test -p 1 ./internal/router -run '^TestRouteGuardChain_(ExternalCredentialRoutesKeepTheirOwnGuards|RetiredRoutesStayUnregistered)$' -count=1
```

router-runtime-blocked.log：退出 1，`FAIL hivemtk-user/internal/router [build failed]`。Service 缺失 historyFetcher、persistLocks、resolveCustomerForHub、judgementRepo、strictJudgement，WebhookService 残留 retryDelaysFor、ToUnifiedMessage、dispatchToUnified 引用。编译在 service 层停止，未执行任何路由 Setup 断言。此前完整 `GOMAXPROCS=2 go build -p 1 ./...` 同样失败，证据 backend-build-red.log。

文件级测试只编译指定测试文件并读取源码，不编译 router.go、service 或生产包；不能作为运行期守卫或完整构建成功的证据。完整 vet、受影响包回归、本地 HTTP 路由验证、生产切换与真实发送 ACK 均未验证。本轮未启 fake/debug 运行实例，未新增能力 verifier。

## Scope

新增运行期断言已写入 route_policy_gate_test.go：commit 使用渠道身份守卫，旧 bridge/WS 路径不得注册；其执行仍受上述编译阻塞。master 本次新增仅为 website 文档模块，已无冲突同步且保留主仓 webhook_wechat_fix_test.go 在途修改。未把整仓注释、既有前端 warning 或第 9 项能力设计作为前置。
