import { getOutbox, ackOutbox } from './http-ingest.js';
import { sanitizeForDisplay, stripMarkdownForDM } from './sanitize.js';
import { contentHash } from './types.js';
import { BRIDGE_THREE_CHANNEL, RATE_LIMIT_DEFAULTS, BRIDGE_PROTOCOL_V2, DEFAULT_USER_SERVER, outboundStepTimeoutMs } from './constants.js';
import { createLogger } from './logger.js';

const log = createLogger('downlink');

// 本地已发缓存：防刷新 / SW 冻结重开后重复下发同一条消息给用户。
// 按 channel 隔离，持久化到 chrome.storage.local。
//
// 批20d-A4：条目带写入时刻，装载/追加时按 sentCacheTtlMs 回收，超上限按「最旧的时间戳」淘汰。
// 两件事都必要：
//   - 时间界：界之后的记录既不防任何在途重推（服务端早已不再重投这条），还占着条数名额；
//   - 按时间而非插入序淘汰：旧实现是 `[...set].slice(len-max)`，而 Set 命中已有键不刷新位置
//     —— 一条「今天还在被重推」的记录可能因为插入位靠前被挤掉，最该留的最先丢。
// 落盘形状由 ['id'] 变为 [['id', ts]]；load 兼容老形状，见下方续期注释。
class SentCache {
  constructor(channel) {
    this.channel = channel;
    this.key = `bridge_sent_${channel}`;
    this.mem = new Map();
    this.dirty = false;
    this.loaded = false;
  }

  async load() {
    if (this.loaded) return;
    const now = Date.now();
    try {
      const v = await chrome.storage.local.get([this.key]);
      const arr = v && v[this.key];
      if (Array.isArray(arr)) {
        for (const e of arr) {
          if (Array.isArray(e) && e.length === 2 && Number.isFinite(Number(e[1]))) {
            this.mem.set(String(e[0]), Number(e[1]));
          } else {
            // 老版本写的纯字符串：真实年龄未知。判成「已过期」= 升级那一刻把在途的重复消息
            // 全放出去（发出去的私信不可撤回），所以按「刚写过」续一个完整 TTL，之后再自然回收。
            this.mem.set(String(e), now);
            this.dirty = true;
          }
        }
        // 混合来源（老记录被续成 now、插在原位）后必须重排，否则 add() 里
        // 「过期项是头部前缀」这个快路径前提不成立，会留下过期的尾部条目。
        this.mem = new Map([...this.mem.entries()].sort((a, b) => a[1] - b[1]));
      }
    } catch (_) {
    }
    this.evict(now);
    this.loaded = true;
  }

  // refresh：把存储里其他标签页新写入的条目并进内存。
  // 同一渠道的多个聊天页各有一份内存缓存；不并存储的话，A 页发完 B 页仍看不见，
  // 同一条下行会被第二个页面再发一遍（客户收到两遍）。
  async refresh() {
    if (!this.loaded) return this.load();
    const now = Date.now();
    try {
      const v = await chrome.storage.local.get([this.key]);
      const arr = v && v[this.key];
      if (Array.isArray(arr)) {
        let merged = false;
        for (const e of arr) {
          if (!Array.isArray(e) || e.length !== 2 || !Number.isFinite(Number(e[1]))) continue;
          const id = String(e[0]);
          const ts = Number(e[1]);
          const cur = this.mem.get(id);
          if (cur !== undefined && cur >= ts) continue;
          this.mem.delete(id);
          this.mem.set(id, ts);
          merged = true;
        }
        // 并进来的条目时间戳可能比本地尾部更旧，恢复「头部即最旧」才能让 evict 的前缀扫描成立。
        if (merged) this.mem = new Map([...this.mem.entries()].sort((a, b) => a[1] - b[1]));
      }
    } catch (_) {
    }
    this.evict(now);
  }

  has(id) {
    const ts = this.mem.get(id);
    return ts !== undefined && Date.now() - ts <= BRIDGE_THREE_CHANNEL.sentCacheTtlMs;
  }

  add(id, at = Date.now()) {
    // 先删后设：Map 保留插入序，命中已有键时也要把这条挪到「最新」端，
    // 这样 evict 才能用「头部即最旧」的线性扫描代替排序。
    this.mem.delete(id);
    this.mem.set(id, at);
    this.dirty = true;
    this.evict(at);
  }

  // evict 回收：过期条目（时间序下是头部前缀）先整段走，仍超上限再掐头部最旧的。
  evict(now) {
    const ttl = BRIDGE_THREE_CHANNEL.sentCacheTtlMs;
    for (const [k, ts] of this.mem) {
      if (now - ts <= ttl) break;
      this.mem.delete(k);
    }
    while (this.mem.size > BRIDGE_THREE_CHANNEL.sentCacheMax) {
      this.mem.delete(this.mem.keys().next().value);
    }
  }

  async flush() {
    if (!this.dirty) return;
    // 落盘必须是读-并-写：直接 set([...mem]) 会把另一个标签页刚写入的条目整表抹掉，
    // 抹掉的那条下一轮就会被重新下发（重复发送的另一种来源）。
    // 读和写之间用按渠道的锁串起来，防两个标签页同时「读旧值→各自写」各丢一条。
    const write = async () => {
      try {
        const now = Date.now();
        const merged = new Map(this.mem);
        const v = await chrome.storage.local.get([this.key]);
        const arr = v && v[this.key];
        if (Array.isArray(arr)) {
          for (const e of arr) {
            if (!Array.isArray(e) || e.length !== 2 || !Number.isFinite(Number(e[1]))) continue;
            const id = String(e[0]);
            const ts = Number(e[1]);
            const cur = merged.get(id);
            if (cur === undefined || ts > cur) merged.set(id, ts);
          }
        }
        this.mem = new Map([...merged.entries()].sort((a, b) => a[1] - b[1]));
        this.evict(now);
        await chrome.storage.local.set({ [this.key]: [...this.mem] });
        this.dirty = false;
      } catch (_) {
      }
    };
    const locks = typeof navigator !== 'undefined' && navigator ? navigator.locks : null;
    if (locks && typeof locks.request === 'function') {
      try {
        return await locks.request(`bridge-sent-cache:${this.channel}`, write);
      } catch (_) {
        return;
      }
    }
    return write();
  }
}

const caches = {};
function getCache(channel) {
  if (!caches[channel]) caches[channel] = new SentCache(channel);
  return caches[channel];
}

// withOutboundLock：跨标签页互斥同一 key 的下发临界区。
// 同一渠道可能同时开着多个聊天页，每个页面都跑自己的下行循环；只靠各自的 SentCache
// 内存判重挡不住并发（A 页写完存储前 B 页已判过缓存）。Web Locks 按 key 串行，
// 拿到锁之后再 refresh + 判缓存，保证同一条消息只有一个页面真正调用 sendOutbound。
// 没有 navigator.locks（非浏览器环境/老内核）时直接执行，退化为原有行为。
export async function withOutboundLock(key, fn) {
  const locks = typeof navigator !== 'undefined' && navigator ? navigator.locks : null;
  if (!locks || typeof locks.request !== 'function') return fn();
  return locks.request(`bridge-outbound:${key}`, fn);
}

// _pendingAckByChannel：按渠道维护"待重试 ack"的 Map<msg_id, { attempts, firstSeenAt, lastTryAt, lastError }>。
//   sendOutbound 已成功 = 用户已收到，这是"用户是否收到"的唯一权威。
//   ack 只是后端记账的副作用——若 ack 失败（网络/服务暂时不可用），
//   必须 (a) 立刻写本地已发缓存防重发 (b) 记入此队列等下轮重发 ack。
//   - 最大重试次数（MAX_ACK_RETRY_ATTEMPTS=10），超过则放弃重试但仍保留 cache
//     （用户已收到，后端状态机不一致无影响；避免永久重试导致队列膨胀）
//   - 指数退避（baseMs=1000 → 1s, 2s, 4s, 8s, 16s, 32s, 60s, 60s, 60s, 60s）
//   - 条目级 TTL（MAX_ACK_ENTRY_AGE_MS=24h），超过则清理（防永久残留）
const MAX_ACK_RETRY_ATTEMPTS = 10;
const MAX_PENDING_ACK_PER_CHANNEL = 1000;
const ACK_RETRY_BACKOFF_BASE_MS = 1000;     
const ACK_RETRY_BACKOFF_CAP_MS = 60_000;    
const MAX_ACK_ENTRY_AGE_MS = 24 * 60 * 60 * 1000; 
const _pendingAckByChannel = {};
function this_pendingAckFor(channel) {
  if (!_pendingAckByChannel[channel]) _pendingAckByChannel[channel] = new Map();
  const m = _pendingAckByChannel[channel];
  if (m.size > MAX_PENDING_ACK_PER_CHANNEL) {
    // 容量保护：Map 保持插入序（FIFO），直接遍历迭代器删除前 N 个最早条目。
    // 优化前：构造 [...entries()] 全量数组 + sort（O(n log n)）+ 截取；现 O(n) 一遍过。
    const iter = m.keys();
    const evictCount = m.size - MAX_PENDING_ACK_PER_CHANNEL;
    for (let i = 0; i < evictCount; i++) m.delete(iter.next().value);
  }
  return m;
}

// ackRetryBackoffMs 计算指定 attempt 次数（从 1 开始）的退避时长（毫秒）。
// 第 1 次：baseMs=1000；第 2 次：2000；第 3 次：4000；...；第 7 次及之后：capMs=60000。
export function ackRetryBackoffMs(attempt) {
  if (attempt < 1) return ACK_RETRY_BACKOFF_BASE_MS;
  const ms = ACK_RETRY_BACKOFF_BASE_MS * Math.pow(2, attempt - 1);
  return Math.min(ms, ACK_RETRY_BACKOFF_CAP_MS);
}

// addPendingAck 添加 msg_id 到重试队列（首次入队时设置 firstSeenAt=now, attempts=0）。
// B2（2026-09-19）：条目携带 conversationId（DB 行的原始 conversation_id，非 DM 重映射后的
// 会话键），重试 ack 时走 v2 items[] 按会话精确翻转。同 msg_id 跨会话入队极少见，
// 以最后一次入队的 conv 为准（重试幂等，最坏退化为 legacy 翻转范围）。
export function addPendingAck(channel, msgId, lastError, conversationId) {
  const m = this_pendingAckFor(channel);
  if (m.has(msgId)) {
    const entry = m.get(msgId);
    entry.lastTryAt = Date.now();
    if (lastError) entry.lastError = lastError;
    if (conversationId) entry.conversationId = conversationId;
    return entry;
  }
  const now = Date.now();
  const entry = { attempts: 0, firstSeenAt: now, lastTryAt: 0, lastError: lastError || '', conversationId: conversationId || '' };
  m.set(msgId, entry);
  if (m.size > MAX_PENDING_ACK_PER_CHANNEL) {
    const sorted = [...m.entries()].sort((a, b) => a[1].firstSeenAt - b[1].firstSeenAt);
    const evictCount = m.size - MAX_PENDING_ACK_PER_CHANNEL;
    for (let i = 0; i < evictCount; i++) m.delete(sorted[i][0]);
  }
  return entry;
}

// claimDuePendingAck 提取本轮可重试的 msg_id（已达退避时长 且 未超最大次数 且 未超 TTL）。
export function claimDuePendingAck(channel) {
  const m = this_pendingAckFor(channel);
  const now = Date.now();
  const due = [];
  for (const [msgId, entry] of m) {
    if (now - entry.firstSeenAt > MAX_ACK_ENTRY_AGE_MS) {
      m.delete(msgId);
      continue;
    }
    if (entry.attempts >= MAX_ACK_RETRY_ATTEMPTS) {
      m.delete(msgId);
      log.warn(`下行 ack 达到最大重试次数 ${MAX_ACK_RETRY_ATTEMPTS}，放弃重试（cache 保留防内容重发）`,
        { channel, msg_id: msgId, attempts: entry.attempts, last_error: entry.lastError });
      continue;
    }
    const backoff = ackRetryBackoffMs(entry.attempts + 1);
    if (entry.lastTryAt && now - entry.lastTryAt < backoff) continue;
    due.push({ msgId, conversationId: entry.conversationId || '', entry });
  }
  return due;
}

// markPendingAckTried 在重试后更新 attempts/lastTryAt。
export function markPendingAckTried(channel, msgId, success, error) {
  const m = this_pendingAckFor(channel);
  if (success) {
    m.delete(msgId);
    return;
  }
  const entry = m.get(msgId);
  if (!entry) return;
  entry.attempts += 1;
  entry.lastTryAt = Date.now();
  if (error) entry.lastError = error;
}

// getPendingAckStats 用于监控/调试（外部可读取重试队列状态）。
export function getPendingAckStats(channel) {
  const m = _pendingAckByChannel[channel];
  if (!m) return { size: 0 };
  let maxAttempts = 0;
  let oldest = 0;
  const now = Date.now();
  for (const [, entry] of m) {
    if (entry.attempts > maxAttempts) maxAttempts = entry.attempts;
    const age = now - entry.firstSeenAt;
    if (age > oldest) oldest = age;
  }
  return { size: m.size, maxAttempts, oldestAgeMs: oldest };
}

// drainPendingAcks 消化本渠道到期的 _pendingAck（ack 失败 / 补确认失败的条目），返回本轮读数。
//
// 只允许有一份实现：下行只剩轮询一条通道，退避、attempts++、"与正常下发
// 同接口"这些语义各写一份就会漂移。R22 §6-4 实测到的正是漂移的极端形态——SSE 形态从没被挂上
// 排水，队列只在页面刷新前存在，而刷新即清空。
// cred = { serverUrl, accountId, token }，由调用方按自己那一侧的连接参数给。
export async function drainPendingAcks(channel, cred) {
  const duePending = claimDuePendingAck(channel);
  const out = { retried: duePending.length, success: 0, fail: 0 };
  if (!duePending.length) return out;
  for (const { msgId, conversationId } of duePending) {
    try {
      const reAck = await ackOutbox(
        { serverUrl: cred.serverUrl, channel, accountId: cred.accountId, token: cred.token, tenantCode: cred.tenantCode },
        [msgId],
        {
          label: `[下行 ack 重试] ${channel}:${msgId}`,
          // B2：条目带会话归属时走 v2，按会话精确翻转；无归属（老数据）回退 legacy。
          conversationId,
        }
      );
      // 详细 ack 响应：acked/duplicate 视为成功，not_found/not_in_scope 也视为"已处理（无需再发）"
      const handled = processAckDetailedResult(reAck, [msgId], channel, 'reAck');
      const ok = handled.acked + handled.duplicate + handled.not_found + handled.not_in_scope;
      if (ok > 0) {
        markPendingAckTried(channel, msgId, true);
        out.success++;
      } else {
        markPendingAckTried(channel, msgId, false,
          reAck && reAck.status === 'ok' ? 'retriable' : 'response_not_ok');
        out.fail++;
      }
    } catch (e) {
      markPendingAckTried(channel, msgId, false, String(e && e.message || e));
      out.fail++;
    }
  }
  if (out.success || out.fail) {
    log.info(`pendingAck 重发 ack 完成`, {
      channel, success: out.success, fail: out.fail, retried: out.retried,
    });
  }
  return out;
}

// 初始化：预加载各渠道已发缓存 + 待重试 ack 集合（在轮询开始前调用一次）
export async function initDownlink(channels) {
  for (const ch of channels) {
    await getCache(ch).load();
    this_pendingAckFor(ch); 
  }
}

// dmAwareConvId 计算"投递定位用"的会话键：主动私信（extra.dm_target==='member'）用 receiver_id，
// 其余用行原始 conversation_id。
//
// 所有下行路径必须同源：若只在某一处重映射，同一条主动私信会被填进群会话的输入框
// ——发错对象且不可撤回。
// extra 可能是对象（新服务端）或 JSON 字符串（老 payload 直传 DB 列），两种都吃。
export function dmAwareConvId(row, fallbackConvId) {
  let convId = fallbackConvId;
  if (row && row.receiver_id && row.receiver_id !== row.conversation_id) {
    let ex = row.extra;
    if (typeof ex === 'string') { try { ex = JSON.parse(ex); } catch (_) { ex = null; } }
    if (ex && ex.dm_target === 'member') convId = row.receiver_id;
  }
  return convId;
}

// pollDownlink 通道C·下发轮询 + 通道B·状态确认。
// 拉取本渠道待发消息 → 按 conversation_id 分组并行转发到对应网页会话 → 成功后批量 ack delivered。
//
//   下发按 conversation_id 分组并行、会话内串行：
//   ① 回复谁的消息就应该在谁的消息输入框——每个会话独立 tryAcquire/markSent/rate-limit，
//      会话 A 限速拦截不影响会话 B；同一会话内按原顺序串行（保留单会话限速语义）。
//   ② 并行处理 + 会话内串行减少总等待时间。
//   ③ 每次下发转发消息先清空输入框内容——见 xhs.js sendText fillContentEditable 调用前先清空。
export async function pollDownlink(channel, accountId, getConfig, options = {}) {
  const sendOutbound = options && typeof options.sendOutbound === 'function' ? options.sendOutbound : null;
  // M-6：follow_user 动作行执行器（adapter.followUser）；未提供 = 旧调用方，动作行留 pending。
  const followAction = options && typeof options.followAction === 'function' ? options.followAction : null;
  const followActionTimeoutMs = (options && options.followActionTimeoutMs) || BRIDGE_THREE_CHANNEL.sendOutboundTimeoutMs;
  // 下发转发超时（实现 BRIDGE_THREE_CHANNEL.sendOutboundTimeoutMs）：sendOutbound 卡死时
  // 不应永久阻塞整个轮询，超时则视为失败，下个周期重试。
  const sendTimeoutMs = options && options.sendOutboundTimeoutMs
    ? options.sendOutboundTimeoutMs
    : BRIDGE_THREE_CHANNEL.sendOutboundTimeoutMs;
  const outboxBatchSize = options && options.outboxBatchSize
    ? options.outboxBatchSize
    : BRIDGE_THREE_CHANNEL.outboxBatchSize;
  const cache = getCache(channel);
  await cache.load();
  let cfg;
  try {
    cfg = (await getConfig()) || {};
  } catch (_) {
    cfg = {};
  }
  const serverUrl = cfg.serverUrl || '';
  const token = cfg.token || '';
  const tenantCode = cfg.tenantCode || '';
  if (!serverUrl) return;

  // 2026-08-15 P0-9：先消化上轮残留的 _pendingAck（带退避，attempts<MAX_ACK_RETRY_ATTEMPTS）。
  // 必要性：ack 是"后端记账"，失败不能让"用户已收到"这件事回滚。排水语义见 drainPendingAcks。
  await drainPendingAcks(channel, { serverUrl, accountId, token, tenantCode });

  // 【对抗审查回退 2026-11-14 18:30】曾在此加 hidden 页跳过认领——**错误改动，已回退**：
  // 本扩展的常态运行形态就是后台/不可见页（ego 隔离窗口恒 hidden、用户切走的页签），
  // 6 小时 14 条 delivered 全部发生在 hidden 页上（CDP 拟人键入在 hidden 页有效）。
  // hidden 跳过认领 = 全渠道下发静默死亡（生产回归实证 18:05-18:30）。B站 hidden 页
  // 空转的真因是实验渠道会话列表定位失败，20 次重投预算本身就是它的收敛机制。

  const res = await getOutbox(
    { serverUrl, channel, accountId, token, tenantCode },
    { label: `[下行 outbox] ${channel}`, batchSize: outboxBatchSize }
  );
  const messages = (res && res.messages) || [];
  log.info(`[下行诊断] GET n=${messages.length}`);
  // B4（批3）：裸 console.log 全文泄露私信内容（控制台可被同浏览器其他扩展读取）
  // → 降为 verbose-gated debug 且不再携带 content 字段（脱敏=不进参数，而非事后打码）。
  log.debug('pollDownlink 分组前', {
    channel, count: messages.length, ids: messages.map((m) => m.msg_id),
  });

  // —— 按 conversation_id 分组（同会话内保留原顺序以维持单会话限速语义）——
  const groups = new Map();
  // M-6：follow_user 动作行不进文本下发队列（不阻塞 AI 回复主链路），单独收集，
  // 文本组全部处理完后再执行（文本优先）。
  const followRows = [];
  // 批11：cache 命中但服务端仍下发的行 → 补确认（见 reAckSentDuplicates 注释）
  const dupEntries = [];
  for (const m of messages) {
    if (!m || !m.msg_id) continue;
    // M-6：动作行分型（先于 !raw 判空——动作行 content 为空，走文本路径会被静默跳过）
    if (((m.msg_type || '').toLowerCase()) === FOLLOW_ACTION_MSG_TYPE) {
      followRows.push(m);
      continue;
    }
    // SentCache key 必须用 msg_id|conversation_id 复合键：
    //   AI 回复 msg_id = contentHash(channel, content)，不含 conversation_id（patrol 回环去重需要）。
    //   跨会话同 content 的 AI 回复 msg_id 相同，若只用 msg_id 做 key，
    //   第一会话 ack 后 cache.add(msg_id) → 第二会话 cache.has(msg_id) 命中 → 跳过，永远不下发！
    //   复合键保证不同会话的同 msg_id 消息各自独立去重。
    // 主动私信场景（后端 Extra.dm_target==='member'）：以 receiver_id（成员标识）为会话定位键，
    // 而非原群会话 conversation_id——抖音私信会话 id 即成员标识，列表匹配可打开已有私信会话。
    const convId = dmAwareConvId(m, m.conversation_id || '_unknown_');
    const cacheKey = `${m.msg_id}|${convId}`;
    const cacheHit = cache.has(cacheKey);
    log.info(`[下行诊断] 行 ${m.msg_id} conv=${convId} cacheHit=${cacheHit}`);
    if (cacheHit) {
      dupEntries.push({ msg_id: m.msg_id, conversation_id: m.conversation_id || '' });
      continue;
    }
    const raw = m.content || '';
    // 002-multi-type-messages：媒体出站（msg_type 非 text 且带 media_url）content 可为
    // 空或占位符——不能按 `!raw` 整条丢弃（原先图片出站行在这里被静默跳过、行永远 pending）。
    const outType = (m.msg_type || '').toLowerCase();
    const isMediaOut = !!m.media_url && outType !== '' && outType !== 'text' && outType !== 'system' && outType !== 'recall';
    if (!raw && !isMediaOut) continue;
    // XSS 防护：净化内容（控制长度、去控制字符）
    // Markdown 剥除（与服务端 bridge_outbound_markdown.go 双保险）：纯文本输入框
    // 直发前再剥一遍语法标记，服务端旧版本/离线重放旧信封时仍有兜底。
    const dmText = sanitizeForDisplay ? sanitizeForDisplay(raw) : raw;
    const safeContent = stripMarkdownForDM ? stripMarkdownForDM(dmText) : dmText;
    if (!groups.has(convId)) groups.set(convId, []);
    // 002-multi-type-messages：媒体出站的类型与 URL 随组透传，sendOutbound 侧分派
    // （原生 sendMedia 或降级 URL 文本）。空正文媒体消息 content 允许为空串。
    groups.get(convId).push({ msg: m, sanitized: safeContent, mediaOpts: isMediaOut ? { msgType: outType, mediaUrl: m.media_url } : null });
  }

  if (dupEntries.length) {
    await reAckSentDuplicates(
      { serverUrl, channel, accountId, token, tenantCode },
      dupEntries,
      `[下行重复补确认] ${channel}`
    );
  }

  // —— 按 conversation_id 串行转发（核心修复：杜绝跨会话污染）——
  // 背景：桥接内容脚本运行在单个 SPA 页（小红书/抖音聊天页），多个会话共用同一页面 DOM。
  //   sendOutbound 内部会 openConversation(convId) 切换右侧会话再 fillAndSend。若多个会话
  //   并行 openConversation，页面导航会相互竞争，导致 A 会话的文案被填进 B 会话的输入框——
  //   即"下发给 A 的消息却发给了 B/所有人"。故必须按会话串行，保证"切会话→填发→完成"原子，
  //   单会话内也串行（同会话限速语义）。
  // 限速处理：全局 minInterval 会让"紧接其后的另一会话"首条被 rateLimited。此时就地等待后
  //   重试（有限次），而非 break 丢弃——既保留拟人限速，又确保每会话都最终下发（不丢消息）。
  const allAckIds = [];
  const MAX_RATE_RETRIES = 3; 
  for (const [convId, group] of groups) {
    const sentIds = [];
    // B2：ack 必须带 DB 行的原始 conversation_id（不是 DM 重映射后的 convId），
    // 服务端 v2 items[] 按 (msg_id, conversation_id) 精确翻转，防跨会话同 msg_id 误翻。
    const sentEntries = [];
    const recordSent = (msg) => {
      sentIds.push(msg.msg_id);
      sentEntries.push({
        msg_id: msg.msg_id,
        conversation_id: msg.conversation_id || '',
        claimed_at: msg.claimed_at || null,
        push_attempts: msg.push_attempts || 0,
      });
    };
    for (const { msg, sanitized, mediaOpts } of group) {
      // 跨标签页：同一渠道可能同时开着多个聊天页，两边都会看到同一条 outbox。
      // 按消息键加锁，进临界区后重新读存储再判缓存：先到的页面发送并落盘，
      // 后到的页面看到缓存命中就只补 ack，客户不会收到两遍。
      const cacheKey = `${msg.msg_id}|${convId}`;
      const outcome = await withOutboundLock(cacheKey, async () => {
        await cache.refresh();
        if (cache.has(cacheKey)) return { skipped: true };
        let result = null;
        log.info(`[下行诊断] 临界区 ${cacheKey}`);
        try {
          if (sendOutbound) {
            // 002-multi-type-messages：媒体出站透传 msgType/mediaUrl（sendOutbound 内分派）。
            result = await withTimeout(
              sendOutbound(sanitized, convId, { viaAdapter: channel, ...(mediaOpts || {}) }),
              outboundStepTimeoutMs(sanitized, sendTimeoutMs),
              `sendOutbound(${channel}:${convId})`
            );
          } else {
            log.warn('pollDownlink: 未提供 sendOutbound，跳过下发', channel);
          }
        } catch  {
          result = null;
        }
        log.info(`[下行诊断] send结果 ${msg.msg_id} ${JSON.stringify({ ok: !!(result && result.ok), nf: !!(result && result.notFound), rl: !!(result && result.rateLimited) })}`);
        // B4：同上——结果日志只带键与状态位，不带私信内容（verbose-gated）
        log.debug('sendOutbound 结果', {
          channel, conv_id: convId, msg_id: msg.msg_id,
          ok: !!(result && result.ok), rateLimited: !!(result && result.rateLimited),
          notFound: !!(result && result.notFound),
          // 批24：与 ok 同行的只有「点了」这一件事；sendVerified 才是「窗口里见着自己的气泡」。
          // 原样打印不做 `!!`：没走到回查的出路必须是 undefined，折成 false 就是把三态洗成二态。
          sendVerified: result && result.sendVerified,
          // M-3：媒体下行路径标记（sendMedia 原生 / text-fallback:no-hook|sendmedia-failed|
          // sendmedia-error）——纯文本出站为 undefined，降级口径在结果日志可见。
          via: result && result.via,
        });
        if (result && result.ok) {
          cache.add(cacheKey);
          await cache.flush();
          return { sent: true };
        }
        if (result && result.notFound) return { notFound: true };
        if (result && result.rateLimited) {
          for (let attempt = 0; attempt < MAX_RATE_RETRIES; attempt++) {
            const waitMs =
              options.rateRetryWaitMs != null ? options.rateRetryWaitMs : rateRetryBaseMs();
            await sleep(waitMs);
            try {
              const r2 = await withTimeout(
                sendOutbound(sanitized, convId, { viaAdapter: channel, ...(mediaOpts || {}) }),
                outboundStepTimeoutMs(sanitized, sendTimeoutMs),
                `sendOutbound-retry(${channel}:${convId})`
              );
              if (r2 && r2.ok) {
                cache.add(cacheKey);
                await cache.flush();
                return { sent: true };
              }
              if (r2 && r2.notFound) return { notFound: true };
              if (r2 && !r2.rateLimited) return {};
            } catch  {  }
          }
          return { rateLimited: true };
        }
        return {};
      });
      log.info(`[下行诊断] outcome ${JSON.stringify(outcome)}`);
      if (outcome.sent || outcome.skipped) { recordSent(msg); continue; }
      if (outcome.notFound) {
        log.debug(`下行目标会话不存在: ${convId}`, { msg_id: msg.msg_id });
        if (!pageIsHidden()) {
          const acked = await ackTargetMissing(
            { serverUrl, channel, accountId, token, tenantCode },
            msg.msg_id,
            msg.conversation_id || '',
            `[下行目标不存在 ack failed] ${channel}:${convId}`
          );
          if (!acked) {
            log.warn(`下行目标会话不存在但 failed ack 未成功，保留 pending 等重推`, {
              channel, convId, msg_id: msg.msg_id,
            });
          }
        }
        continue;
      }
      if (outcome.rateLimited) {
        log.warn(`下行会话持续限速，放弃本会话剩余并留 pending`, {
          channel, convId, pending: group.length - sentIds.length,
        });
        break;
      }
    }
    if (sentIds.length) {
      // 第 2 步：尝试 ack 服务端（副作用：让 server 知道这条已下发）
      // B2：全量条目都带原始 conversation_id 时走 v2 items[]（按会话精确翻转）；
      // 有缺失（老服务端 payload 无该字段）→ 保守回退 legacy msg_ids（维持旧行为）。
      const origConvOf = new Map(sentEntries.map((e) => [e.msg_id, e.conversation_id]));
      const allHaveConv = sentEntries.every((e) => !!e.conversation_id);
      const ackOpts = allHaveConv
        ? { label: `[下行 ack] ${channel}:${convId}`, items: sentEntries }
        : { label: `[下行 ack] ${channel}:${convId}` };
      const ackRes = await ackOutbox(
        { serverUrl, channel, accountId, token, tenantCode },
        sentIds,
        ackOpts
      );
      if (ackRes && ackRes.status === 'ok') {
        // 2026-08-15 P3-D + P4-3.4 修复：详细 ack 响应——精确处理每条 msg_id
        //   - status='acked' / 'duplicate' → 已处理完成，不入 _pendingAck
        //   - status='not_found' → 服务端明确"不可能再 ack 成功"，立即停止重发（不写 cache 后续删除由后端）
        //   - items 中无对应 msg_id（响应不完整）→ 入 _pendingAck 下轮重试
        //   - items[].status 缺失或未知 → 入 _pendingAck 下轮重试（保守 retriable）
        //   - 整体响应 ok 但 items 字段缺失（老版本）→ 全量视为成功，不入 pending
        const items = Array.isArray(ackRes.items) ? ackRes.items : null;
        if (items) {
          const itemByMsgID = new Map(items.map((it) => [it.msg_id, it]));
          for (const id of sentIds) {
            const it = itemByMsgID.get(id);
            if (!it) {
              addPendingAck(channel, id, 'ack_response_missing_item', origConvOf.get(id));
              log.warn(`下行 ack 详情缺失 item: 入 _pendingAck 下轮重试`, { channel, conv_id: convId, msg_id: id });
              continue;
            }
            if (it.status === BRIDGE_PROTOCOL_V2.RESPONSE_STATUS.ACKED || it.status === BRIDGE_PROTOCOL_V2.RESPONSE_STATUS.DUPLICATE) {
              // acked / duplicate：已确认送达，无需任何动作，移出重试队列
            } else if (it.status === BRIDGE_PROTOCOL_V2.RESPONSE_STATUS.NOT_FOUND) {
              log.warn(`下行 ack 详情: not_found 停止重发`, { channel, conv_id: convId, msg_id: id });
            } else if (it.status === BRIDGE_PROTOCOL_V2.RESPONSE_STATUS.NOT_IN_SCOPE) {
              // P0-6：存在但归属其他账号/方向 → 服务端明确"不归我管"，立即停止重发（防越权探测）
              log.warn(`下行 ack 详情: not_in_scope 停止重发（归属他账号/方向）`, { channel, conv_id: convId, msg_id: id });
            } else {
              addPendingAck(channel, id, `unknown_status_${it.status}`, origConvOf.get(id));
              log.warn(`下行 ack 详情未知 status: 入 _pendingAck`, { channel, conv_id: convId, msg_id: id, status: it.status });
            }
          }
        }
        allAckIds.push(...sentIds);
      } else {
        for (const id of sentIds) {
          addPendingAck(channel, id, 'ack_request_failed', origConvOf.get(id));
        }
        log.warn(`下行单会话 ack 失败（已发已写 cache 防重发，纳入下轮 ack 重试队列）`, {
          channel, convId, count: sentIds.length,
        });
      }
    }
  }
  // —— M-6：follow_user 动作行（文本组全部处理完后执行；文本优先 = 不阻塞主链路）——
  for (const m of followRows) {
    const convId = dmAwareConvId(m, m.conversation_id || '_unknown_');
    try {
      await processFollowActionRow({
        cred: { serverUrl, channel, accountId, token, tenantCode },
        msgId: m.msg_id,
        conversationId: m.conversation_id || '',
        convId,
        followAction,
        cache,
        cacheKey: `${m.msg_id}|${convId}`,
        label: `[follow_user] ${channel}:${convId}`,
        timeoutMs: followActionTimeoutMs,
      });
    } catch (e) {
      log.warn(`follow_user 动作行处理异常（留 pending 重推）`, { channel, conv_id: convId, err: String(e && e.message || e) });
    }
  }

  await cache.flush();
  if (allAckIds.length) log.info(`下行完成: ${channel} 共 ${allAckIds.length} 条已 ack`, { convs: groups.size });
}

export async function withTimeout(promise, ms, label) {
  if (!ms || ms <= 0) return promise;
  let timer = null;
  const timeout = new Promise((_, rej) => {
    timer = setTimeout(() => rej(new Error(`${label} timeout after ${ms}ms`)), ms);
  });
  try {
    return await Promise.race([promise, timeout]);
  } finally {
    if (timer) clearTimeout(timer);
  }
}

// sleep：限速重试等待（拟人节奏，避免被识别为机器人）。
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// rateRetryBaseMs：单行限速重试的等待时长（对齐三层风控的拟人节奏）。
// 取全局最小间隔 + 随机抖动，使"紧接其后的另一会话"在等待后能通过 minInterval 校验。
function rateRetryBaseMs() {
  const { minIntervalMs, jitterMinMs, jitterMaxMs } = RATE_LIMIT_DEFAULTS;
  const jitter = jitterMinMs + Math.random() * Math.max(0, jitterMaxMs - jitterMinMs);
  return minIntervalMs + jitter;
}

// processAckDetailedResult 处理服务端详细 ack 响应（P3-D 2026-08-15 + P0-6 2026-08-15）。
//
// 输入：ackRes（{status, acked, duplicate_count, not_found_count, items: [...]}}）+ ackIds（请求的 msg_ids）
// 输出：{ acked, duplicate, not_found, not_in_scope, retriable }
//   - acked        本次成功翻转行数（status='acked'）
//   - duplicate    幂等跳过行数（status='duplicate'，本地无需重发）
//   - not_found    不存在行数（status='not_found'，本地无需再尝试）
//   - not_in_scope 归属其他账号/方向行数（status='not_in_scope'，本地无需再尝试，防越权探测）
//   - retriable    需进入下轮 _pendingAck 重试的行数（status 缺失或响应未含详情）
//
// 设计原则：
//   - status='acked' / 'duplicate' 都视为"已处理"，不应再入 pendingAck
//   - status='not_found' / 'not_in_scope' 视为"不可能再 ack 成功"，也不应入 pendingAck
//   - 响应无 items 字段（老版本）按"全量成功"处理（保持兼容）
//   - 响应 ok 但部分 msg_id 没有对应 item（极少见）→ 入 pendingAck 下轮重试
export function processAckDetailedResult(ackRes, ackIds, _channel = '', _label = 'ack') {
  const result = { acked: 0, duplicate: 0, not_found: 0, not_in_scope: 0, retriable: 0 };
  if (!ackRes || ackRes.status !== 'ok') {
    result.retriable = Array.isArray(ackIds) ? ackIds.length : 0;
    return result;
  }
  const items = Array.isArray(ackRes.items) ? ackRes.items : null;
  if (!items) {
    result.acked = Array.isArray(ackIds) ? ackIds.length : 0;
    return result;
  }
  // 新版本响应：per-msg-id 分类
  const itemByMsgID = new Map(items.map((it) => [it.msg_id, it]));
  for (const id of ackIds || []) {
    if (!id) continue;
    const it = itemByMsgID.get(id);
    if (!it || !it.status) {
      result.retriable++;
      continue;
    }
    if (it.status === BRIDGE_PROTOCOL_V2.RESPONSE_STATUS.ACKED) result.acked++;
    else if (it.status === BRIDGE_PROTOCOL_V2.RESPONSE_STATUS.DUPLICATE) result.duplicate++;
    else if (it.status === BRIDGE_PROTOCOL_V2.RESPONSE_STATUS.NOT_FOUND) result.not_found++;
    else if (it.status === BRIDGE_PROTOCOL_V2.RESPONSE_STATUS.NOT_IN_SCOPE) result.not_in_scope++;
    else result.retriable++; 
  }
  return result;
}

// reAckSentDuplicates 补确认：本地 SentCache 已命中、服务端却仍然把这条交给我们。
//
// 批11（B 链路领取语义）出现该情形的三种真实原因：
//   (a) 上次 ack 请求失败/非 ok（行仍 pending）；
//   (b) 服务端先给行打了 inflight 领取标记，ack 丢失 → 可见性超时后重推；
//   (c) 页面/SW 重启把 _pendingAck（纯内存队列）清空，而已发缓存（chrome.storage）还在
//       → 重试机制彻底失效，这是唯一还能了结该行的路径。
// 旧行为是直接 continue：行永远留在"欠投递"集合里，服务端每 claimTimeout 重推一次，
// 客户端每次都命中缓存再跳过——同一条文案在用户聊天窗里被反复打开→放弃，且无一处日志能看出
// 这是"其实已经发出去了"。补一次 delivered 确认让行翻终态，重推循环当场收敛。
//
// 失败不抛错：退到 _pendingAck 队列（轮询模式下轮由 claimDuePendingAck 消化）；
// 服务端超时重推会再次进入本函数，仍能闭环。
// 无 DB 会话归属的条目不走 v2 items（服务端会整单 400），也不能走 legacy
// （legacy 按 msg_id 翻所有会话，会误翻其他会话尚未投递的同 msg_id 行）→ 只记 warn。
async function reAckSentDuplicates(cred, entries, label) {
  const withConv = [];
  for (const e of entries) {
    if (e.conversation_id && e.conversation_id !== '_unknown_') withConv.push(e);
    else log.warn(`${label} 缺少会话归属，无法安全补确认`, { channel: cred.channel, msg_id: e.msg_id });
  }
  if (!withConv.length) return;
  const ids = withConv.map((e) => e.msg_id);
  const res = await ackOutbox(cred, ids, { label, items: withConv });
  const S = BRIDGE_PROTOCOL_V2.RESPONSE_STATUS;
  const items = res && res.status === 'ok' && Array.isArray(res.items) ? res.items : null;
  if (!items) {
    if (res && res.status === 'ok') {
      // items 缺失 = 老服务端按全量成功处理（与正常下发 ack 同口径），不入重试队列
      log.info(`${label} 已补确认`, { channel: cred.channel, count: ids.length });
      return;
    }
    for (const e of withConv) addPendingAck(cred.channel, e.msg_id, 'duplicate_reack_failed', e.conversation_id);
    log.warn(`${label} 失败，转入重试队列`, { channel: cred.channel, count: ids.length });
    return;
  }
  const byID = new Map(items.map((it) => [it.msg_id, it]));
  let settled = 0;
  for (const e of withConv) {
    const it = byID.get(e.msg_id);
    const st = it && it.status;
    // acked/duplicate：记账完成；not_found/not_in_scope：不可能再成功（已终态或归属他人）
    if (st === S.ACKED || st === S.DUPLICATE || st === S.NOT_FOUND || st === S.NOT_IN_SCOPE) { settled++; continue; }
    addPendingAck(cred.channel, e.msg_id, `duplicate_reack_${st || 'missing_item'}`, e.conversation_id);
  }
  log.info(`${label} 已补确认`, {
    channel: cred.channel, total: ids.length, settled, retried: ids.length - settled,
  });
}

// pageIsHidden：后台标签页可能不渲染会话 DOM，openConversation 的精确匹配会假失败。
// 隐藏页上的 notFound 不能当结论——误翻 failed 就是永久丢掉一条客户消息。
function pageIsHidden() {
  return typeof document !== 'undefined' && !!document && document.visibilityState === 'hidden';
}

// ackTargetMissing 目标会话确认不存在 → 翻 failed 终态，服务端停止重推。
// 只走 v2 items[]：legacy 按 msg_id 会翻转所有会话的同 msg_id 行（AI 回复同文本即同 msg_id）。
// 没有会话归属时宁可不 ack，让行留在 pending 等服务端下次重推。
async function ackTargetMissing(cred, msgId, conversationId, label) {
  if (!msgId || !conversationId || conversationId === '_unknown_') return false;
  try {
    const res = await ackOutbox(cred, [msgId], {
      label,
      items: [{ msg_id: msgId, conversation_id: conversationId }],
      status: BRIDGE_PROTOCOL_V2.TERMINAL.FAILED,
    });
    return !!(res && res.status === 'ok');
  } catch (_) {
    return false;
  }
}

// =============================================================
// M-6（2026-11-11）：follow_user 动作行（自动关注/回关）
// =============================================================
// 服务端策略（参数中心 bridge/follow_user_enabled，默认关）经 DeliverBridgeOutbound
// 入队 msg_type=follow_user、content 为空的 outbox 行。轮询下行按同一
// helper 收口：SentCache/跨页互斥 → adapter.followUser（开关/风控/冷却在 adapter 内）
// → ack delivered / failed。动作不进文本下发队列，不阻塞 AI 回复主链路。
export const FOLLOW_ACTION_MSG_TYPE = 'follow_user';

// follow_user 终态失败 ack（与 ackTargetMissing 同形：status=failed 停止重推，留痕）。
async function ackFollowTerminal(cred, msgId, conversationId, label) {
  if (!msgId) return false;
  try {
    const res = await ackOutbox(cred, [msgId], {
      label,
      ...(conversationId && conversationId !== '_unknown_'
        ? { items: [{ msg_id: msgId, conversation_id: conversationId }] }
        : {}),
      status: BRIDGE_PROTOCOL_V2.TERMINAL.FAILED,
    });
    return !!(res && res.status === 'ok');
  } catch (_) {
    return false;
  }
}

// processFollowActionRow 处理一条 follow_user 动作行（两种传输共用）。
// 返回值仅用于日志/测试：{ delivered | skipped | failed | rateLimited | noExecutor | ackFailed }
export async function processFollowActionRow({
  cred, msgId, conversationId, convId, followAction, cache, cacheKey, label, timeoutMs,
}) {
  const outcome = await withOutboundLock(cacheKey, async () => {
    await cache.refresh();
    if (cache.has(cacheKey)) return { skipped: true };
    if (!followAction) {
      log.warn('follow_user 动作行无执行器（旧扩展/未接线），留 pending（与未知行同形）', {
        channel: cred.channel, conv_id: convId, msg_id: msgId,
      });
      return { noExecutor: true };
    }
    let result = null;
    try {
      result = await withTimeout(
        Promise.resolve(followAction(convId)),
        timeoutMs || BRIDGE_THREE_CHANNEL.sendOutboundTimeoutMs,
        `followAction(${cred.channel}:${convId})`
      );
    } catch (_) {
      // result 保持 null（超时/异常 = 视为失败，走 failed ack 留痕）
    }
    // B4 同口径：日志只带键与状态位，不带内容（动作行本无内容）。
    log.debug('followAction 结果', {
      channel: cred.channel, conv_id: convId, msg_id: msgId,
      ok: !!(result && result.ok),
      skipped: result && result.skipped,
      rateLimited: !!(result && result.rateLimited),
      notFound: !!(result && result.notFound),
      error: result && result.error,
    });
    if (result && result.ok) {
      cache.add(cacheKey);
      await cache.flush();
      return { delivered: true };
    }
    if (result && result.skipped) {
      // adapter 明确跳过（disabled/no-hook/channel-not-allowed/busy/cooldown）：
      // 决策已定，重推不会改变结果 → 原样收口 delivered 防重推死循环（warn 已留痕）。
      cache.add(cacheKey);
      await cache.flush();
      return { skipped: true };
    }
    if (result && result.rateLimited) return { rateLimited: true }; // 留 pending 重推（与文本行一致）
    if (result && result.notFound) return { notFound: true };
    return { failed: true, reason: (result && result.error) || 'follow_action_failed' };
  });

  if (outcome.delivered || outcome.skipped) {
    const ackRes = await ackOutbox(cred, [msgId], {
      label,
      ...(conversationId && conversationId !== '_unknown_'
        ? { items: [{ msg_id: msgId, conversation_id: conversationId }] }
        : {}),
    });
    if (!ackRes || ackRes.status !== 'ok') {
      addPendingAck(cred.channel, msgId, 'follow_ack_failed', conversationId || '');
      return { ...outcome, ackFailed: true };
    }
    return outcome;
  }
  if (outcome.notFound || outcome.failed) {
    const acked = await ackFollowTerminal(cred, msgId, conversationId, `${label || '[follow_user failed]'} ${cred.channel}:${convId}`);
    if (!acked) {
      addPendingAck(cred.channel, msgId, `follow_failed_ack_${outcome.notFound ? 'notfound' : 'failed'}`, conversationId || '');
      return { ...outcome, ackFailed: true };
    }
    return outcome;
  }
  // rateLimited / noExecutor：不 ack（留 pending 重推）
  return outcome;
}
