import { createLogger } from './logger.js';
import { BRIDGE_THREE_CHANNEL, DEFAULT_USER_SERVER } from './constants.js';
import { pollDownlink, initDownlink } from './downlink.js';
import { applyTenantCode, bridgeFetch, buildAuthHeaders } from './http-ingest.js';
import { throwIfAborted, untilAborted } from './abort.js';

const log = createLogger('bridge', 'bg');

function parseUnreadFirstChannels(data) {
  try {
    let raw = data ? data.patrol_unread_first_channels : null;
    if (typeof raw === 'string') {
      try { raw = JSON.parse(raw); } catch (_) { return []; }
    }
    if (!Array.isArray(raw)) return [];
    return raw.filter((ch) => typeof ch === 'string' && ch);
  } catch (_) { return []; }
}

function parseFollowUserCapabilities(data) {
  const fallback = { follow_user_enabled: false, follow_user_channels: [] };
  try {
    let channels = data ? data.follow_user_channels : null;
    if (typeof channels === 'string') {
      try { channels = JSON.parse(channels); } catch (_) { channels = []; }
    }
    if (!Array.isArray(channels)) channels = [];
    return {
      follow_user_enabled: !!(data && data.follow_user_enabled === true),
      follow_user_channels: channels.filter((ch) => typeof ch === 'string' && ch),
    };
  } catch (_) { return fallback; }
}

export async function getServerCapabilities(cfg) {
  const baseUrl = (cfg && cfg.serverUrl) || DEFAULT_USER_SERVER.baseUrl;
  const url = applyTenantCode(`${baseUrl}/api/channelbus/capabilities`, cfg && cfg.tenantCode);
  const timeoutMs = 5000;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);

  try {
    const resp = await bridgeFetch(url, {
      method: 'GET',
      headers: buildAuthHeaders(cfg && cfg.token),
      signal: controller.signal,
    });

    if (!resp.ok) {
      log.warn(`capabilities 响应非 OK: ${resp.status}`);
      return {
        poll_interval_ms: BRIDGE_THREE_CHANNEL.outboxPollIntervalMs,
        patrol_unread_first_channels: [],
        follow_user_enabled: false,
        follow_user_channels: [],
      };
    }
    const data = await resp.json();
    return {
      poll_interval_ms: (data && data.poll_interval_ms) || BRIDGE_THREE_CHANNEL.outboxPollIntervalMs,
      patrol_unread_first_channels: parseUnreadFirstChannels(data),
      ...parseFollowUserCapabilities(data),
    };
  } catch (err) {
    log.warn('capabilities 查询失败，使用 fallback', err && err.message);
    return {
      poll_interval_ms: BRIDGE_THREE_CHANNEL.outboxPollIntervalMs,
      patrol_unread_first_channels: [],
      follow_user_enabled: false,
      follow_user_channels: [],
    };
  } finally {
    clearTimeout(timer);
  }
}

export class PollingLoop {
  constructor({ channels, getConfig, getMeta, getAdapter, uplinks }) {
    this.channels = channels || [];
    this.getConfig = getConfig;
    this.getMeta = getMeta;
    this.getAdapter = getAdapter;
    this.uplinks = uplinks || new Map();
    this._running = false;
    this._downlinkTimer = null;
    this._downlinkInFlight = false;
    this._downlinkPending = null;
    this._downlinkController = null;
    this._activeAccountId = null;
  }

  _followActionFor(adapter) {
    if (adapter && typeof adapter.followUser === 'function') {
      return (convId, options) => adapter.followUser({ ...options, conversationId: convId });
    }
    return undefined;
  }

  async start() {
    if (this._running) return;
    this._running = true;

    if (typeof document !== 'undefined' && document.addEventListener) {
      this._visibilityHandler = () => {
        if (document.visibilityState === 'visible') this._downlinkSafe();
      };
      document.addEventListener('visibilitychange', this._visibilityHandler);
    }

    initDownlink(this.channels);

    this._downlinkTimer = setInterval(
      () => this._downlinkSafe(),
      BRIDGE_THREE_CHANNEL.outboxPollIntervalMs
    );
    log.info(`下发轮询已启动：每 ${BRIDGE_THREE_CHANNEL.outboxPollIntervalMs}ms`);
  }

  stop() {
    this._running = false;
    this.cancelPendingOutbound();
    this._downlinkPending = null;
    if (this._visibilityHandler && typeof document !== 'undefined' && document.removeEventListener) {
      document.removeEventListener('visibilitychange', this._visibilityHandler);
      this._visibilityHandler = null;
    }

    if (this._downlinkTimer) {
      clearInterval(this._downlinkTimer);
      this._downlinkTimer = null;
    }
    log.info('下发调度已停止');
  }

  cancelPendingOutbound() {
    this._downlinkController?.abort();
    for (const channel of this.channels) this.getAdapter?.(channel)?.cancelPendingOutbound?.();
  }

  _accountId() {
    try { return this.getMeta?.()?.accountId || ''; }
    catch (_) { return ''; }
  }

  async _downlinkSafe() {
    if (!this._running) return;
    if (this._downlinkInFlight) {
      if (this._accountId() !== this._activeAccountId) this.cancelPendingOutbound();
      this._downlinkPending = true;
      return;
    }
    this._downlinkInFlight = true;
    const controller = new AbortController();
    this._downlinkController = controller;
    this._activeAccountId = this._accountId();
    try {
      await this._downlink(controller.signal);
    } catch (e) {
      if (!controller.signal.aborted) log.error('下发轮询失败', e);
    } finally {
      controller.abort();
      this._downlinkController = null;
      this._activeAccountId = null;
      this._downlinkInFlight = false;
      const pending = this._downlinkPending;
      this._downlinkPending = null;
      if (pending && this._running) void this._downlinkSafe();
    }
  }

  async _downlink(signal) {
    const cfg = await untilAborted(this.getConfig(), signal);
    if (!cfg) return;
    throwIfAborted(signal);
    const accountId = this._activeAccountId || this._accountId();
    const assertIdentity = () => this._running && !signal?.aborted && this._accountId() === accountId;
    for (const ch of this.channels) {
      throwIfAborted(signal);
      if (!assertIdentity()) return;
      try {
        const adapter = this.getAdapter ? this.getAdapter(ch) : null;
        const sendOutbound = adapter && typeof adapter.sendOutbound === 'function'
          ? (text, convId, opts) => adapter.sendOutbound(text, convId, opts)
          : undefined;
        await untilAborted(pollDownlink(ch, accountId, () => this.getConfig(), {
          signal,
          assertIdentity,
          sendOutbound,
          followAction: this._followActionFor(adapter),
          sendOutboundTimeoutMs: BRIDGE_THREE_CHANNEL.sendOutboundTimeoutMs,
          outboxBatchSize: BRIDGE_THREE_CHANNEL.outboxBatchSize,
        }), signal);
      } catch (e) {
        throwIfAborted(signal);
        log.error(`下发轮询 [${ch}] 异常`, e);
      }
    }
  }
}
