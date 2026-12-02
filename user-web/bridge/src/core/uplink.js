import { postIngest, HTTP_INGEST_DEFAULTS } from './http-ingest.js';
import { DEFAULT_USER_SERVER, BRIDGE_THREE_CHANNEL } from './constants.js';
import { contentHash, typedContentHash, isMediaMsgType } from './types.js';
import { createLogger } from './logger.js';
import { DurableOutboxStore } from './uplink-outbox-store.js';

const log = createLogger('uplink');
const CONFIRMED_KEY = 'mtk_uplink_confirmed';
const ABANDONED_KEY = 'mtk_uplink_abandoned';
const OUTBOX_UNBOUND = Object.freeze({ serverUrl: '', tenantCode: '' });
const MAX_RETRY_DELAY_MS = 30000;

// 前端完成消息 hash（稳定幂等）：同一消息产出同一 id。
// 2026-11-10 审计 F7：媒体消息（msg_type 非 text）改用 typedContentHash（并入
// msg_type+media_url，与服务端 ContentHashMsgIDTyped 同构）——旧口径对「[图片]」
// 占位符 content 只算 content 维度，兜底生成的 event_id/content_hash 会让同会话
// 两张不同图共享身份。文本消息逐字节不变。
export function computeMsgID({ channel, accountId: _accountId, conversationId, content, msgType, mediaUrl }) {
  if (isMediaMsgType(msgType)) {
    return typedContentHash(channel, conversationId, msgType, mediaUrl || '', content || '');
  }
  return contentHash(channel, conversationId, content);
}

function scopeKey(identity) {
  return JSON.stringify([
    identity.channel || '',
    identity.accountId || '',
    identity.serverUrl || '',
    identity.tenantCode || '',
  ]);
}

function copyIdentity(identity) {
  return {
    channel: String(identity.channel || ''),
    accountId: String(identity.accountId || ''),
    serverUrl: String(identity.serverUrl || ''),
    tenantCode: String(identity.tenantCode || ''),
  };
}

function itemId(item) {
  return item && item.event_id ? String(item.event_id) : '';
}

function isSameScope(left, right) {
  if (!left || !right) return false;
  if (left.channel !== right.channel || left.accountId !== right.accountId) return false;
  if (left.serverUrl && left.serverUrl !== right.serverUrl) return false;
  if (left.tenantCode && left.tenantCode !== right.tenantCode) return false;
  return true;
}

// Uplink：统一上报队列。所有渠道经 enqueue(message) 推入，按 (accountId|conversationId)
// 短窗口合并为一次 POST，显著降低冗余请求；消息 hash 在此兜底补全。
export class Uplink {
  constructor({ channel, getConfig, retryOpts } = {}) {
    this.channel = channel;
    this.getConfig = getConfig || (async () => ({}));
    this.retryOpts = retryOpts || null;
    this.buffers = new Map();
    this.mergeWindowMs = BRIDGE_THREE_CHANNEL.uplinkMergeWindowMs;
    this.maxBatch = BRIDGE_THREE_CHANNEL.uplinkMaxBatch;
    this._confirmed = new Set();
    this._confirmedLoaded = false;
    // 明确拒绝是终态：同一身份下不再重传，但不影响其它账号/渠道。
    this._abandoned = new Set();
    this._abandonedLoaded = false;
    this._terminalScopeKey = '';
    this._saveChain = Promise.resolve();
    this._persistChain = Promise.resolve();
    this._outbox = new DurableOutboxStore();
    // 实例级计数（仓库暂无 metrics 基建）：
    // rejectedDropped 只统计逐条明确 rejected；4xx 没有逐条终态，不计为丢弃。
    this.metrics = { rejectedDropped: 0, requeued: 0 };
  }

  async _effectiveConfig() {
    let provided = {};
    try {
      provided = (await this.getConfig()) || {};
    } catch (_) {
      provided = {};
    }
    // content script 的旧 getConfig 只透传连接字段。这里补读 bridgeConfig 的
    // account/channel，作为切换身份的 fail-closed 栅栏；不覆盖调用方已解析的字段。
    let persisted = {};
    try {
      if (typeof chrome !== 'undefined' && chrome.storage && chrome.storage.local) {
        const result = await chrome.storage.local.get('bridgeConfig');
        persisted = result && result.bridgeConfig && typeof result.bridgeConfig === 'object'
          ? result.bridgeConfig : {};
      }
    } catch (_) {
      persisted = {};
    }
    return {
      ...persisted,
      ...provided,
      accountId: provided.accountId || persisted.accountId || '',
      channel: provided.channel || persisted.channel || '',
      serverUrl: provided.serverUrl || persisted.serverUrl || DEFAULT_USER_SERVER.baseUrl,
      tenantCode: typeof provided.tenantCode === 'string'
        ? provided.tenantCode.trim()
        : (typeof persisted.tenantCode === 'string' ? persisted.tenantCode.trim() : ''),
    };
  }

  _identityFor(item, cfg) {
    const channel = item.channel || this.channel || '';
    const accountId = item.account_id || '';
    if (!channel || !accountId) return null;
    if (cfg.accountId && cfg.accountId !== accountId) return null;
    if (cfg.channel && cfg.channel !== channel) return null;
    return copyIdentity({
      channel,
      accountId,
      serverUrl: cfg.serverUrl || DEFAULT_USER_SERVER.baseUrl,
      tenantCode: cfg.tenantCode || '',
    });
  }

  _unboundIdentity(item) {
    return copyIdentity({
      ...OUTBOX_UNBOUND,
      channel: item.channel || this.channel,
      accountId: item.account_id || '',
    });
  }

  _isSettled(item) {
    const eventId = typeof item === 'string' ? item : itemId(item);
    return !!eventId && (this._confirmed.has(eventId) || this._abandoned.has(eventId));
  }

  async _loadScopedSet(key, identity) {
    try {
      if (typeof chrome !== 'undefined' && chrome.storage && chrome.storage.local) {
        const result = await chrome.storage.local.get(key);
        const raw = result && result[key];
        // 旧版本是无身份数组，继续读取会把一个账号的 hash 误用于其它账号；
        // 忽略它但不删除，升级后由新格式逐步建立安全的 scoped map。
        if (raw && !Array.isArray(raw) && typeof raw === 'object') {
          const ids = raw[scopeKey(identity)];
          if (Array.isArray(ids)) return new Set(ids);
        }
      }
    } catch (_) {
    }
    return new Set();
  }

  async _loadTerminalSets(identity) {
    const key = scopeKey(identity);
    if (this._terminalScopeKey === key && this._confirmedLoaded && this._abandonedLoaded) return;
    this._terminalScopeKey = key;
    this._confirmed = await this._loadScopedSet(CONFIRMED_KEY, identity);
    this._abandoned = await this._loadScopedSet(ABANDONED_KEY, identity);
    this._confirmedLoaded = true;
    this._abandonedLoaded = true;
  }

  async _saveScopedSet(key, set, identity) {
    try {
      if (typeof chrome !== 'undefined' && chrome.storage && chrome.storage.local) {
        const write = async () => {
          const result = await chrome.storage.local.get(key);
          const raw = result && result[key];
          const scoped = raw && !Array.isArray(raw) && typeof raw === 'object' ? raw : {};
          scoped[scopeKey(identity)] = [...set].slice(-2000);
          if (Object.keys(scoped).length > 5000) {
            delete scoped[Object.keys(scoped)[0]];
          }
          await chrome.storage.local.set({ [key]: scoped });
          return true;
        };
        this._saveChain = this._saveChain.catch(() => {}).then(write);
        return await this._saveChain;
      }
    } catch (_) {
      log.warn(`uplink ${key} 持久化失败，保留内存终态`);
    }
    return false;
  }

  async _saveConfirmed(identity) {
    if (this._confirmed.size > 5000) this._confirmed = new Set([...this._confirmed].slice(-2000));
    return this._saveScopedSet(CONFIRMED_KEY, this._confirmed, identity);
  }

  async _saveAbandoned(identity) {
    if (this._abandoned.size > 5000) this._abandoned = new Set([...this._abandoned].slice(-2000));
    return this._saveScopedSet(ABANDONED_KEY, this._abandoned, identity);
  }

  async _persistItem(item) {
    const cfg = await this._effectiveConfig();
    const identity = this._identityFor(item, cfg);
    // 配置切换期间旧页面仍可能回调旧账号。先存到同 channel/account 的未绑定槽，
    // flush 会再做 active account 校验；绝不把旧事件绑定到新租户配置。
    const target = identity || this._unboundIdentity(item);
    item.__uplinkScope = target;
    const ok = await this._outbox.upsert(target, item);
    if (!ok) log.warn('uplink outbox 写入失败，保留内存待投递事件', { event_id: itemId(item).slice(-12) });
  }

  _queuePersist(item) {
    this._persistChain = this._persistChain
      .catch(() => {})
      .then(() => this._persistItem(item))
      .catch((error) => log.warn('uplink outbox 写入异常，保留内存待投递事件', String(error?.message || error)));
  }

  async _loadPersistentItems(buf, identity) {
    const unbound = this._unboundIdentity({ channel: identity.channel, account_id: identity.accountId });
    const [boundResult, unboundResult] = await Promise.all([
      this._outbox.load(identity),
      this._outbox.load(unbound),
    ]);
    if (!boundResult.ok || !unboundResult.ok) {
      log.warn('uplink outbox 读取失败，继续保留内存队列');
    }
    const currentIds = new Set(buf.items.map(itemId));
    const loaded = [
      ...(boundResult.ok ? boundResult.items : []).map((item) => ({ item, scope: identity })),
      ...(unboundResult.ok ? unboundResult.items : []).map((item) => ({ item, scope: null })),
    ];
    for (const entry of loaded) {
      const item = entry.item;
      if (!item || item.account_id !== identity.accountId || (item.channel || this.channel) !== identity.channel) continue;
      if (item.conversation_id !== buf.conversationId || currentIds.has(itemId(item))) continue;
      item.__uplinkScope = entry.scope || identity;
      buf.items.push(item);
      currentIds.add(itemId(item));
    }
  }

  async _removePersistent(identity, eventIds) {
    const unbound = copyIdentity({
      ...OUTBOX_UNBOUND,
      channel: identity.channel,
      accountId: identity.accountId,
    });
    const results = await Promise.all([
      this._outbox.remove(identity, eventIds),
      this._outbox.remove(unbound, eventIds),
    ]);
    if (results.some((ok) => !ok)) log.warn('uplink outbox 清理失败，保留安全重复记录');
  }

  // 逐条结果结算：只有明确终态才移除；缺失/未知/截断字段对应的事件全部 retry。
  _applyIngestResults(resp, items) {
    const acks = Array.isArray(resp && resp.acks)
      ? resp.acks
      : (Array.isArray(resp && resp.ingested) ? resp.ingested : []);
    const byEvent = new Map();
    for (const item of items) {
      if (itemId(item)) byEvent.set(itemId(item), item);
    }
    const confirmedIds = new Set();
    const abandonedIds = new Set();
    const retryIds = new Set(byEvent.keys());
    let confirmedNew = 0;
    const rejected = [];
    for (const result of acks) {
      if (!result || !result.event_id || !byEvent.has(result.event_id)) continue;
      const eventId = String(result.event_id);
      const status = String(result.status || '').toLowerCase();
      if (status === 'accepted' || status === 'duplicate' || result.accepted || result.duplicate) {
        this._confirmed.add(eventId);
        confirmedIds.add(eventId);
        retryIds.delete(eventId);
        confirmedNew++;
      } else if (status === 'rejected' || result.accepted === false) {
        this._abandoned.add(eventId);
        abandonedIds.add(eventId);
        retryIds.delete(eventId);
        rejected.push(result);
      } else if (status === 'retry') {
        // 保持 retryIds：服务端明确要求再次尝试。
      }
    }
    if (rejected.length) {
      this.metrics.rejectedDropped += rejected.length;
      log.warn(`uplink 服务端明确拒绝 ${rejected.length} 条，放弃重传（不回插）`, {
        reasons: rejected.slice(0, 5).map((result) => result.reason || '(无 reason)'),
        event_ids: rejected.slice(0, 5).map((result) => String(result.event_id).slice(-12)),
      });
    }
    // `truncated` / `dropped_event_ids` 不需要特殊放宽：它们都只能减少“已确认”集合，
    // 所有未进入终态的 event_id 已由 retryIds 保留，显式 dropped id 也因此必在其中。
    if (confirmedNew) void this._saveConfirmed(this._currentIdentity);
    if (abandonedIds.size) void this._saveAbandoned(this._currentIdentity);
    return {
      confirmedIds,
      abandonedIds,
      retryIds,
      retryItems: [...retryIds].map((id) => byEvent.get(id)).filter(Boolean),
    };
  }

  enqueue(message) {
    if (!message) return;
    const accountId = message.account_id || '';
    const conversationId = message.conversation_id || '';
    if (!accountId || !conversationId) return;
    if (!message.event_id) {
      message.event_id = computeMsgID({
        channel: message.channel || this.channel,
        accountId,
        conversationId,
        content: message.content,
        msgType: message.msg_type,
        mediaUrl: message.media_url,
      });
    }
    if (!message.content_hash) {
      message.content_hash = computeMsgID({
        channel: message.channel || this.channel,
        accountId,
        conversationId,
        content: message.content,
        msgType: message.msg_type,
        mediaUrl: message.media_url,
      });
    }
    const key = `${accountId}|${conversationId}`;
    let buf = this.buffers.get(key);
    if (!buf) {
      buf = { items: [], timer: null, inFlight: null, retryAttempt: 0, conversationId };
      this.buffers.set(key, buf);
    }
    buf.items.push(message);
    this._queuePersist(message);
    if (buf.items.length >= this.maxBatch && !buf.inFlight) {
      void this._flush(key);
    } else if (!buf.timer && !buf.inFlight) {
      buf.timer = setTimeout(() => {
        buf.timer = null;
        void this._flush(key);
      }, this.mergeWindowMs);
    }
  }

  _scheduleRetry(key, buf) {
    if (buf.timer || buf.inFlight || !buf.items.length) return;
    const configured = Number(this.retryOpts?.retryBaseMs ?? HTTP_INGEST_DEFAULTS.retryBaseMs);
    const base = Number.isFinite(configured) && configured > 0 ? configured : 1000;
    const delay = Math.min(MAX_RETRY_DELAY_MS, Math.max(1, base * (2 ** Math.min(buf.retryAttempt, 10))));
    buf.retryAttempt = Math.min(buf.retryAttempt + 1, 10);
    buf.timer = setTimeout(() => {
      buf.timer = null;
      void this._flush(key);
    }, delay);
  }

  async _flushOnce(key, buf) {
    await this._persistChain;
    if (this.buffers.get(key) !== buf) return;
    if (buf.timer) {
      clearTimeout(buf.timer);
      buf.timer = null;
    }
    if (!buf.items.length) {
      this.buffers.delete(key);
      return;
    }
    const sample = buf.items[0];
    const cfg = await this._effectiveConfig();
    const identity = this._identityFor(sample, cfg);
    if (!identity) {
      // 当前账号已切换：旧账号 pending 保留但绝不以新身份发送，也不启动热循环。
      log.warn('uplink 当前身份与待投递账号不一致，暂不发送', { account_id: sample.account_id });
      return;
    }
    this._currentIdentity = identity;
    await this._loadTerminalSets(identity);
    await this._loadPersistentItems(buf, identity);
    const pending = buf.items.filter((item) => {
      if (this._isSettled(item)) return false;
      return !item.__uplinkScope || isSameScope(item.__uplinkScope, identity);
    });
    const settled = new Set(buf.items.filter((item) => this._isSettled(item)).map(itemId));
    if (settled.size) {
      buf.items = buf.items.filter((item) => !settled.has(itemId(item)));
      await this._removePersistent(identity, settled);
    }
    if (!pending.length) {
      if (!buf.items.length) this.buffers.delete(key);
      return;
    }
    const accountId = sample.account_id || '';
    const conversationId = sample.conversation_id || '';
    const ch = sample.channel || this.channel;
    const body = {
      v: 2,
      action: 'report',
      schema_version: 'hivemtk.channel.v1',
      channel: ch,
      // 顶层 account_id 留空：识别码已证明内部账号，扩展手里只有第三方平台 ID，
      // 传外部 ID 会被 gateway 误判为 account_mismatch。账号仍由识别码解析。
      account_id: '',
      conversation_id: conversationId,
      account_name: '',
      agent_id: 0,
      messages: pending.map((item) => ({
        event_id: item.event_id || '',
        channel: item.channel || ch,
        account_id: accountId,
        conversation_id: conversationId,
        sender_id: item.sender_id || '',
        sender_name: item.sender_name || '',
        sender_avatar: item.sender_avatar || '',
        sender_type: item.sender_type || 'customer',
        msg_type: item.msg_type || 'text',
        content: item.content || '',
        media_url: item.media_url || '',
        timestamp: item.timestamp || Date.now(),
        is_group: !!item.is_group,
        group_id: item.group_id || '',
        group_name: item.group_name || '',
        extra: item.extra || {},
        history: Array.isArray(item.history) ? item.history : [],
        content_hash: item.content_hash || '',
      })),
      timeout_ms: HTTP_INGEST_DEFAULTS.longPollTimeoutMs,
    };
    const label = `[上行 ingest 合并 ×${pending.length}]`;
    try {
      const resp = await postIngest(
        {
          serverUrl: cfg.serverUrl || DEFAULT_USER_SERVER.baseUrl,
          channel: ch,
          accountId,
          conversationId,
          token: cfg.token || '',
          tenantCode: cfg.tenantCode || '',
        },
        body,
        {
          label,
          timeoutMs: HTTP_INGEST_DEFAULTS.longPollTimeoutMs + 5000,
          ...(this.retryOpts || {}),
        },
      );
      const result = this._applyIngestResults(resp, pending);
      const terminalIds = new Set([...result.confirmedIds, ...result.abandonedIds]);
      if (terminalIds.size) {
        buf.items = buf.items.filter((item) => !terminalIds.has(itemId(item)));
        await this._removePersistent(identity, terminalIds);
      }
      if (result.retryItems.length) {
        this.metrics.requeued += result.retryItems.length;
      } else {
        buf.retryAttempt = 0;
      }
      if (!buf.items.length) this.buffers.delete(key);
      // 请求期间新入队的消息也需继续投递；不同身份的记录仍留待身份恢复。
      return buf.items.some((item) => !this._isSettled(item)
        && (!item.__uplinkScope || isSameScope(item.__uplinkScope, identity)));
    } catch (error) {
      // 4xx 也没有逐条终态 ACK，不能把整批当作安全丢弃；统一保留并退避。
      const restored = buf.items.filter((item) => !this._isSettled(item));
      this.metrics.requeued += restored.length;
      log.warn(`uplink flush 失败，${restored.length} 条保留待重传`, String(error?.message || error));
      return restored.length > 0;
    }
  }

  _flush(key) {
    const buf = this.buffers.get(key);
    if (!buf) return Promise.resolve();
    if (buf.inFlight) return buf.inFlight;
    const run = this._flushOnce(key, buf);
    buf.inFlight = run.finally(() => {
      if (this.buffers.get(key) === buf) buf.inFlight = null;
    }).then((shouldRetry) => {
      if (shouldRetry && this.buffers.get(key) === buf) this._scheduleRetry(key, buf);
    });
    return buf.inFlight;
  }

  async flushAll() {
    const keys = [...this.buffers.keys()];
    await Promise.all(keys.map((key) => this._flush(key)));
  }
}
