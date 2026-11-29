// 沙箱推理端的出口闸（S124-02）。
//
// 背景：Playground 的「关联本地推理端」原来是一个自由文本框，`runSandbox` 直接
// `fetch(sandbox.endpoint)` 把织布后的完整 messages（商户 system prompt + few-shot +
// 变量）POST 过去。两条滥用路径都不需要攻击者先拿到账号：
//   1) 共享/导入的资产包或话术诱导运营把地址改到外部主机 —— 商户 IP 直接出网；
//   2) 把地址写成 http://<内网主机>:<端口>/… —— 浏览器被当成盲请求代理（CORS 拦不住
//      已经发出的请求），即客户端 SSRF。
//
// 因此把「允许打到哪」和「发多少内容」拆成两个显式决定，放在这个纯函数模块里：
//   - 地址：必须是 http(s)，且属于 同源 / 回环（localhost、127.0.0.0/8、::1）/
//     VITE_SANDBOX_ALLOWED_ORIGINS 显式放行的 origin；HTTPS 页面禁止 http:// 外部地址
//     （混合内容，浏览器本来也会拦，这里给出可照做的错误而不是静默失败）。
//   - 内容：默认只发一条最小探针消息；完整 system prompt / few-shot 必须勾选
//     「发送完整提示词」并在确认框里确认过一次（每个 origin 一次）。
//
// 纯函数（不读 import.meta.env、不碰 window）以便单测：调用方把 pageOrigin 与
// 放行清单传进来。

const LOOPBACK_HOSTS = new Set(['localhost', '127.0.0.1', '::1', '[::1]'])

export function parseAllowedOrigins(raw) {
  if (!raw) return []
  return String(raw)
    .split(/[,\s]+/)
    .map((item) => item.trim())
    .filter(Boolean)
    .map((item) => {
      try {
        return new URL(item).origin
      } catch {
        return item.replace(/\/+$/, '')
      }
    })
    .filter(Boolean)
}

export function isLoopbackHost(hostname) {
  const host = String(hostname || '').toLowerCase()
  if (LOOPBACK_HOSTS.has(host)) return true
  // 127.0.0.0/8 全是回环；用逐段数字判断，避免把 127.example.com 当成回环。
  return /^127(\.\d{1,3}){3}$/.test(host) && host.split('.').every((part) => Number(part) <= 255)
}

// resolveSandboxEndpoint 返回 { url, origin, loopback, sameOrigin }；不合法时抛错。
export function resolveSandboxEndpoint(rawEndpoint, { pageOrigin = '', allowedOrigins = [] } = {}) {
  const raw = String(rawEndpoint || '').trim()
  if (!raw) throw new Error('请填写推理端地址（例如 http://localhost:11434/v1/chat/completions）')

  let url
  try {
    url = new URL(raw)
  } catch {
    throw new Error('推理端地址不是合法 URL（需要包含 http:// 或 https:// 前缀）')
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    throw new Error('推理端地址只支持 http/https 协议')
  }
  if (url.username || url.password) {
    throw new Error('推理端地址不能内嵌用户名/密码')
  }
  if (!url.hostname) throw new Error('推理端地址缺少主机名')

  const loopback = isLoopbackHost(url.hostname)
  const sameOrigin = !!pageOrigin && url.origin === pageOrigin
  const allowed = sameOrigin || loopback || parseAllowedOriginsList(allowedOrigins).includes(url.origin)
  if (!allowed) {
    throw new Error(`推理端 ${url.origin} 不在允许清单内。只允许同源地址、本机回环（localhost/127.0.0.1）或由 VITE_SANDBOX_ALLOWED_ORIGINS 显式放行的地址`)
  }
  // 回环地址属于 potentially trustworthy origin，HTTPS 页面可以直连（Ollama 默认场景）；
  // 其它 http 外部地址在 HTTPS 部署下会被浏览器按混合内容拦掉，提前给出明确错误。
  if (pageOrigin.startsWith('https://') && url.protocol === 'http:' && !loopback && !sameOrigin) {
    throw new Error('当前页面是 HTTPS，禁止把提示词发往 http:// 外部推理端（混合内容）。请改走 https，或使用本机回环地址')
  }
  return { url, origin: url.origin, loopback, sameOrigin }
}

function parseAllowedOriginsList(allowedOrigins) {
  if (Array.isArray(allowedOrigins)) {
    return allowedOrigins.map((item) => String(item).trim()).filter(Boolean)
  }
  return parseAllowedOrigins(allowedOrigins)
}

// buildSandboxMessages 决定这一次真正离开浏览器的 messages。
// 默认（fullPrompt=false）只发用户输入的最小探针：商户 system prompt、few-shot、
// 变量都不出网；勾选完整提示词后才是织布结果原样发送。
export function buildSandboxMessages({ fullPrompt = false, wovenMessages = [], userQuery = '' } = {}) {
  if (!fullPrompt) {
    const probe = String(userQuery || '').trim()
    return probe ? [{ role: 'user', content: probe }] : []
  }
  if (!Array.isArray(wovenMessages) || wovenMessages.length === 0) {
    throw new Error('完整提示词为空：请先编排 messages 数组')
  }
  return wovenMessages
}
