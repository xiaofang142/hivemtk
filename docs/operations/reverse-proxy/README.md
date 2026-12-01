# 反代配置模板

> 长连接（SSE / WebSocket）必须命中模板里对应的 location，否则会落进反代默认值
> （nginx `proxy_buffering on`、`proxy_read_timeout 60s`），表现为看板流式更新卡顿、
> 座席 WebSocket 连不上。

## 一、当前在跑的长连接

| 类型 | 路径 | 注册位置 |
|---|---|---|
| SSE | `/api/dashboard/sse` | `user-server/internal/router/service_routes.go` |
| SSE | `/api/chat/typing-predict/sse` | `user-server/internal/router/business_routes.go` |
| WS | `/api/ws/agent` | `user-server/internal/router/service_routes.go` |
| WS | `/api/browser/host-ws` | `user-server/internal/router/browser_automation_routes.go` |

访客会话与渠道扩展出站都不再使用长连接：访客走 `/api/chat/public/*` 轮询，
渠道扩展走 `/api/channelbus/outbox` 轮询 + `/outbox/ack` 回执。

`/api/sse/*` 不是有效前缀；看板 SSE 的真实路径是 `/api/dashboard/sse`。
`/ws/chat` 也不是 WebSocket 端点，`RegisterWSRoutes` 没有调用方。

重取清单（改路由后执行）：

```bash
cd user-server
grep -rn -E '\.(GET|Any)\("[^"]*(sse|ws)' internal/router/ | grep -v _test
```

## 二、心跳节奏

| 端点 | 建连后 | 空闲保活 | 出处 |
|---|---|---|---|
| `/api/dashboard/sse` | 立即一帧 `event: dashboard_update` | 每 2s 推数据，每 15s 推 `event: heartbeat` | `internal/controller/dashboard_sse.go` |
| `/api/chat/typing-predict/sse` | 立即一帧 | 每 30s 一帧 `type: ping` | `internal/controller/typing_predict.go` |

流式写入点自行发送 `X-Accel-Buffering: no`；反代侧仍配置无缓冲，不依赖上游实现。

## 三、HTTP/2 与 SSE

SSE 要求 HTTP/1.1 持久连接、响应不缓冲、读超时大于心跳间隔。模板已按各反代能力配置。

## 四、模板清单

| 反代 | 模板 | 强制 HTTP/1.1 的方式 |
|---|---|---|
| nginx | `nginx.conf.template` | `http2 off;` |
| Caddy | `caddy.Caddyfile.template` | `transport http { versions 1.1 }` |
| Traefik | `traefik.yml.template` | 长连接配置 `transport.respondingtimeouts.*` |
| FRP | `frpc.toml.template` | 默认 HTTP/1.1，无需额外配置 |

nginx 模板用模式匹配覆盖流式端点：

- `location ~ ^/api/.+/sse$` 覆盖看板与输入预测 SSE。
- `location ~ ^/api/(ws/|browser/host-ws$)` 覆盖座席 WebSocket 与浏览器宿主 WebSocket。

## 五、验证

```bash
# 看板 SSE 需要后台登录态；未登录返回 401 属正常
curl -N -H "Authorization: Bearer $TOKEN" \
  "http://127.0.0.1:8204/api/dashboard/sse"

# 输入预测 SSE
curl -N "http://127.0.0.1:8204/api/chat/typing-predict/sse?session_id=probe"
```

判读：

| 现象 | 结论 |
|---|---|
| 404 | 路径不存在 |
| 401 | 路径正确，凭证缺失 |
| 200 但迟迟没有字节 | 反代缓冲，检查是否命中 SSE location |
| 200 且心跳均匀到达 | 正常 |

WebSocket 用浏览器或 `websocat` 连接 `/api/ws/agent`，确认握手返回 101。
