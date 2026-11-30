import { rtNum, rtDur } from '@/utils/runtimeConfig'
import { useUserStore } from '@/stores/user'
const STORAGE_KEY_PREFIX = 'chatSocket:lastSeq:';
// 同 agentSocket：五个 WS 旋钮改由参数中心下发（frontend_ws 组），常量只作兜底。

const MAX_RECONNECT_DELAY_MS = 30000
const INITIAL_RECONNECT_DELAY_MS = 1000
const PING_INTERVAL_MS = 25000
const ACK_BATCH_INTERVAL_MS = 200;
const MAX_RECONNECT_ATTEMPTS_DEFAULT = 50;


export class ChatSocket {
  constructor(options) {
    this.sessionId = options.sessionId
    this.visitorId = options.visitorId
    this.visitorToken = options.visitorToken || options.token || '';
    // 不回落 'default'：后端已删除 default 回落，空串会在 ws-ticket 阶段被拒，
    // 暴露「没拿到渠道」而不是悄悄连到一个不存在的渠道上。
    this.channelId = options.channelId || '';
    this.baseURL = options.baseURL || (typeof window !== 'undefined' ? window.location.origin : '')
    this.onMessage = options.onMessage || (() => {})
    this.onAgentJoined = options.onAgentJoined || (() => {})
    this.onSessionClosed = options.onSessionClosed || (() => {})
    this.onWelcome = options.onWelcome || (() => {})
    this.onOfflineMessages = options.onOfflineMessages || (() => {})
    this.onAITyping = options.onAITyping || (() => {})
    this.onError = options.onError || (() => {})
    this.onConnected = options.onConnected || (() => {})
    this.onDisconnected = options.onDisconnected || (() => {})
    this.onMaxAttempts = options.onMaxAttempts || (() => {})

    this.ws = null
    this.pingTimer = null
    this.reconnectTimer = null
    this.reconnectDelay = rtDur('frontend_ws', 'chat_initial_reconnect_delay_ms', INITIAL_RECONNECT_DELAY_MS)
    this.connected = false
    this.shouldReconnect = true
    this.reconnectAttempts = 0
    this.maxReconnectAttempts = options.maxReconnectAttempts || rtNum('frontend_ws', 'chat_max_reconnect_attempts', MAX_RECONNECT_ATTEMPTS_DEFAULT)

    this.lastSeq = this._loadLastSeq();
    this.seenSeqs = new Set();

    this.pendingAcks = new Set();
    this.ackFlushTimer = null

    this.frameBuffer = new Map();
    this.maxBufferSize = options.maxBufferSize || 500;
  }

  _storageKey() {
    return `${STORAGE_KEY_PREFIX}${this.sessionId}:${this.visitorId}`
  }

  _loadLastSeq() {
    try {
      if (typeof sessionStorage === 'undefined') return 0
      const v = sessionStorage.getItem(this._storageKey())
      return v ? Number(v) || 0 : 0
    } catch {
      return 0
    }
  }

  _saveLastSeq(seq) {
    if (seq <= this.lastSeq) return
    this.lastSeq = seq
    try {
      if (typeof sessionStorage !== 'undefined') {
        sessionStorage.setItem(this._storageKey(), String(seq))
      }
    } catch { /* 忽略：清理/存储/恢复类 best-effort 操作 */ }
  }

  async connect() {
    if (!this.shouldReconnect) return
    if (this.ws && (this.ws.readyState === WebSocket.OPEN || this.ws.readyState === WebSocket.CONNECTING)) {
      return
    }

    const protocol = this.baseURL.startsWith('https') ? 'wss' : 'ws'
    const host = this.baseURL.replace(/^https?:\/\//, '')
    const sinceSeqPart = this.lastSeq > 0 ? `&since_seq=${this.lastSeq}` : '';

    // 2026-11-15 审计 L7：visitor_token 不再进 URL query（access log 留痕面）。
    // 唯一凭证形态是经 /api/chat/public/ws-ticket（visitor_token 头）换的 60s 单次
    // 消费一次性 ticket；ticket 缺失/换票失败时不再回退 ?visitor_token= 形态（P3-3），
    // 直接拒绝建连并走下方既有的 onError + scheduleReconnect（重连上限）路径，
    // 下一次重连会重新尝试换票。
    let authPart = ''
    if (this.visitorToken) {
      let ticket = null
      try {
        const res = await fetch(`${this.baseURL}/api/chat/public/ws-ticket`, {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            'X-Chat-Visitor-Token': this.visitorToken,
          },
          body: JSON.stringify({
            channel_id: this.channelId,
            visitor_id: this.visitorId,
            session_id: this.sessionId,
            visitor_token: this.visitorToken,
          }),
        })
        if (res.ok) {
          const body = await res.json()
          ticket = body?.data?.ticket ?? body?.ticket ?? null
        }
      } catch { /* 换票失败按无 ticket 处理（见下方拒绝建连） */ }
      if (ticket) {
        authPart = `&ticket=${encodeURIComponent(ticket)}`
      } else {
        const err = new Error('[ChatSocket] ws-ticket unavailable, refusing to put visitor_token in URL')
        console.error('[ChatSocket] 创建失败：', err)
        this.onError(err)
        this.scheduleReconnect()
        return
      }
    }
    const url = `${protocol}://${host}/api/ws/visitor?session_id=${encodeURIComponent(this.sessionId)}&visitor_id=${encodeURIComponent(this.visitorId)}&channel_id=${encodeURIComponent(this.channelId)}${sinceSeqPart}${authPart}`

    try {
      this.ws = new WebSocket(url)
    } catch (err) {
      console.error('[ChatSocket] 创建失败')
      this.onError(err)
      this.scheduleReconnect()
      return
    }

    this.seenSeqs.clear();

    const ws = this.ws
    this.ws.onopen = () => {
      if (!this.shouldReconnect || this.ws !== ws) return
      this.connected = true
      this.reconnectDelay = rtDur('frontend_ws', 'chat_initial_reconnect_delay_ms', INITIAL_RECONNECT_DELAY_MS)
      this.reconnectAttempts = 0;
      this.onConnected()
      this.startPing()
      this._flushAcks(true);
      this.postConnectRecovery();
    }

    this.ws.onmessage = (event) => {
      if (!this.shouldReconnect || this.ws !== ws) return
      try {
        const msg = JSON.parse(event.data)
        this.handleMessage(msg)
      } catch {
        console.warn('[ChatSocket] 消息处理失败')
      }
    }

    this.ws.onerror = (err) => {
      if (!this.shouldReconnect || this.ws !== ws) return
      console.warn('[ChatSocket] 连接错误')
      this.onError(err)
    }

    this.ws.onclose = (event) => {
      if (!this.shouldReconnect || this.ws !== ws) return
      this.connected = false
      this.stopPing()
      this._flushAcks(true);
      if (event.code === 1006 || event.code === 4001) {
        // 4001 = 鉴权失败：强制换一次令牌；1006 = 网络闪断：令牌仍新鲜就直接重连，
        // 不再无条件打 refresh（旧实现每次断线都轮换一次，和请求拦截器并发时后端
        // 会拉黑另一路刚换到的令牌，表现为“用着用着被踢回登录页”）。
        this._tryRefreshTokenAndReconnect(event.code === 4001)
      } else {
        this.onDisconnected(event)
        if (this.shouldReconnect) {
          this.scheduleReconnect()
        }
      }
    }
  }

  async _tryRefreshTokenAndReconnect(authFailed = false) {
    if (!this.shouldReconnect) return
    // 1006（服务器重启/网络闪断）在访客侧最常见：浏览器无 close 帧，
    // 与"token 失效"无关。访客端没有 agent token，不能因缺少它而放弃重连
    // （否则聊天窗口永久冻结，访客以为客服不理人）；有 agent token 的坐席端
    // 才走 token 刷新路径。访客侧走普通指数退避重连，resume 依赖 since_seq 续传。
    // 坐席令牌取自内存 store（JWT 不再持久化进 localStorage）；刷新页面后内存为空
    // 时属 Cookie 兜底会话，走普通重连（无 Authorization 头的请求由服务端回落认证）。
    const hasAgentToken = !!useUserStore().token;
    if (!hasAgentToken) {
      if (this.shouldReconnect) {
        this.scheduleReconnect()
      } else {
        this.onError(new Error('auth_required'))
      }
      return
    }
    try {
      // 与 axios 拦截器共用同一把单飞锁；1006 且令牌未到期时不会发请求。
      const { refreshAccessToken } = await import('@/utils/request')
      if (!this.shouldReconnect) return
      const token = await refreshAccessToken({ force: authFailed })
      if (!this.shouldReconnect) return
      if (token) {
        this.connect()
        return
      }
    } catch (err) {
      if (!this.shouldReconnect) return
      // 明确 401 = 会话已失效，交给上层跳登录；网络类失败继续退避重连
      if (err?.response?.status === 401) {
        console.warn('[ChatSocket] token 刷新失败，需重新登录')
        this.onError(new Error('auth_required'))
        return
      }
      console.warn('[ChatSocket] token 刷新暂时失败，稍后重连')
    }
    if (this.shouldReconnect) {
      this.scheduleReconnect()
    } else {
      this.onError(new Error('auth_required'))
    }
  }

  handleMessage(msg) {
    const { type, payload, seq } = msg
    if (typeof seq === 'number' && seq > 0) {
      if (this.seenSeqs.has(seq)) {
        return
      }
      this.seenSeqs.add(seq)
      if (seq > this.lastSeq) {
        this._saveLastSeq(seq)
      }
      this._bufferFrame(seq, msg);
      if (this._isAckable(type)) {
        this._enqueueAck(seq)
      }
    }

    switch (type) {
      case 'welcome':
        this.onWelcome(payload)
        break
      case 'offline_messages':
        this.onOfflineMessages(payload);
        break
      case 'message':
        this.onMessage(payload)
        break
      case 'agent_joined':
        this.onAgentJoined(payload)
        break
      case 'session_closed':
        this.onSessionClosed(payload)
        break
      case 'ai_typing':
        this.onAITyping(payload);
        break
      case 'missed_ack':
        if (payload && Array.isArray(payload.pending)) {
          payload.pending.forEach((s) => this._enqueueAck(s))
        }
        break
      case 'pong':
        break;
      case 'error':
        this.onError(payload)
        break
      default:
        console.warn('[ChatSocket] 未知消息类型')
    }
  }

  _isAckable(type) {
    if (!type) return false
    return type !== 'pong' && type !== 'error' && type !== 'welcome' && type !== 'missed_ack';
  }

  _bufferFrame(seq, frame) {
    if (this.frameBuffer.size >= this.maxBufferSize) {
      const oldestSeq = Math.min(...this.frameBuffer.keys());
      this.frameBuffer.delete(oldestSeq)
    }
    this.frameBuffer.set(seq, frame)
  }

  flushBuffer() {
    if (this.frameBuffer.size === 0) return
    const sorted = Array.from(this.frameBuffer.keys()).sort((a, b) => a - b)
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return
    try {
      this.ws.send(JSON.stringify({
        type: 'recovery',
        last_seq: this.lastSeq,
        frames: sorted
      }))
    } catch {
      console.warn('[ChatSocket] 恢复消息发送失败')
    }
  }

  postConnectRecovery() {
    this.resume()
    this.flushBuffer()
  }

  _enqueueAck(seq) {
    if (typeof seq !== 'number' || seq <= 0) return
    this.pendingAcks.add(seq)
    if (this.ackFlushTimer) return
    this.ackFlushTimer = setTimeout(() => this._flushAcks(false), rtDur('frontend_ws', 'chat_ack_batch_interval_ms', ACK_BATCH_INTERVAL_MS))
  }

  _flushAcks(immediate) {
    if (this.ackFlushTimer) {
      clearTimeout(this.ackFlushTimer)
      this.ackFlushTimer = null
    }
    if (this.pendingAcks.size === 0) return
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      if (immediate)
        { /* no-op */ }
      return
    }
    const seqs = Array.from(this.pendingAcks).sort((a, b) => a - b)
    try {
      this.ws.send(JSON.stringify({ type: 'ack', seq: seqs }))
      // 本地传输失败保留原批次；成功也只删除快照，不清除随后新增的回执。
      seqs.forEach(seq => this.pendingAcks.delete(seq))
    } catch { console.warn('[ChatSocket] ACK发送失败') }
  }

  ackDelivered(messageIds) {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return
    if (!messageIds || messageIds.length === 0) return
    try {
      this.ws.send(JSON.stringify({ type: 'delivered', payload: { ids: messageIds } }))
    } catch { console.warn('[ChatSocket] 离线消息回执发送失败') }
  }

  resume() {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return
    try {
      this.ws.send(JSON.stringify({ type: 'resume', since_seq: this.lastSeq }))
    } catch { console.warn('[ChatSocket] 会话恢复发送失败') }
  }

  startPing() {
    this.stopPing()
    this.pingTimer = setInterval(() => {
      if (this.ws && this.ws.readyState === WebSocket.OPEN) {
        try { this.ws.send(JSON.stringify({ type: 'ping' })) } catch { /* 忽略：清理/存储/恢复类 best-effort 操作 */ }
      }
    }, rtDur('frontend_ws', 'chat_ping_interval_ms', PING_INTERVAL_MS))
  }

  stopPing() {
    if (this.pingTimer) {
      clearInterval(this.pingTimer)
      this.pingTimer = null
    }
  }

  scheduleReconnect() {
    if (this.reconnectAttempts >= this.maxReconnectAttempts) {
      this._emitMaxAttempts()
      return
    }
    if (this.reconnectTimer) return
    if (!this.shouldReconnect) return
    this.reconnectAttempts++
    const baseDelay = Math.min(this.reconnectDelay * Math.min(this.reconnectAttempts, 5), rtDur('frontend_ws', 'max_reconnect_delay_ms', MAX_RECONNECT_DELAY_MS));
    const delay = Math.floor(baseDelay * (0.5 + Math.random() * 0.5))
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null
      if (this.shouldReconnect) {
        this.connect()
      }
    }, delay)
  }

  _emitMaxAttempts() {
    console.warn(`[ChatSocket] 已达最大重连次数 ${this.maxReconnectAttempts}，停止重连`)
    this.onMaxAttempts(this.reconnectAttempts)
    this.onError(new Error(`重连失败：已达最大尝试次数 ${this.maxReconnectAttempts}`))
  }

  close() {
    this.shouldReconnect = false
    this.connected = false
    this.stopPing()
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer)
      this.reconnectTimer = null
    }
    if (this.ackFlushTimer) {
      clearTimeout(this.ackFlushTimer)
      this.ackFlushTimer = null
    }
    if (this.ws) {
      try {
        if (this.ws.readyState === WebSocket.OPEN) {
          this.ws.send(JSON.stringify({ type: 'close' }))
        }
      } catch { /* 忽略：清理/存储/恢复类 best-effort 操作 */ }
      try { this.ws.close() } catch { /* 忽略：清理/存储/恢复类 best-effort 操作 */ }
      this.ws = null
    }
  }
}

export default ChatSocket
