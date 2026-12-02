/**
 * PollingLoop —— 下发轮询调度器
 *
 * 巡检（遍历会话列表）由 ChannelAdapter.startPatrol 自循环负责
 * （PATROL_DEFAULTS 风控节奏：30s 间隔、maxPerRound=6、3-5s 切换、会话冷却 120s）。
 * 本类只负责 downlink outbox 下发轮询，避免双套巡检导致 0ms 空转。
 *
 * 下行形态：**只有轮询**。扩展按固定间隔拉取 /api/channelbus/outbox，
 * 收到消息后通过 /api/channelbus/outbox/ack 回执。
 */
import { createLogger } from './logger.js';
import { BRIDGE_THREE_CHANNEL, DEFAULT_USER_SERVER } from './constants.js';
import { pollDownlink, initDownlink } from './downlink.js';
import { applyTenantCode, bridgeFetch, buildAuthHeaders } from './http-ingest.js';
import { throwIfAborted, untilAborted } from './abort.js';

const log = createLogger('bridge', 'bg');

// ---- 服务端能力查询 ----

/**
 * 解析 capabilities 里的「巡检未读优先渠道清单」。
 * 服务端（参数中心 bridge/patrol_unread_first_channels）下发 JSON 字符串数组；
 * 字段缺失（旧服务端）/非数组/解析失败 → 空数组 = 扩展侧开关全关（现行顺序遍历）。
 * 兼容两种形状：直接数组（容错）与 JSON 字符串（服务端实际形状）。
 */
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

/**
 * M-6：解析 capabilities 里的 followUser 自动关注配置。
 *   follow_user_enabled  bool（参数中心 bridge/follow_user_enabled，默认 false）
 *   follow_user_channels JSON 字符串数组（bridge/follow_user_channels）
 * 字段缺失/解析失败 = 默认关（扩展侧永不执行关注动作）。
 */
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

/**
 * getServerCapabilities 查询服务端下发配置。
 * 请求 GET /api/channelbus/capabilities，
 * 返回 { poll_interval_ms, patrol_unread_first_channels,
 *        follow_user_enabled, follow_user_channels }（M-6）。
 * 请求失败时返回保守的 fallback（未读优先清单 = 空 = 开关关；
 * follow_user_enabled = false = 关注动作永不执行）。
 *
 * 注意：**没有** sse_enabled —— SSE 出站通道已下线，服务端不再上报该键。
 *
 * @param {object} [cfg] 可选配置 { serverUrl, token, tenantCode }
 * @returns {Promise<{poll_interval_ms: number, patrol_unread_first_channels: string[], follow_user_enabled: boolean, follow_user_channels: string[]}>}
 */
export async function getServerCapabilities(cfg) {
  const baseUrl = (cfg && cfg.serverUrl) || DEFAULT_USER_SERVER.baseUrl;
  const url = applyTenantCode(`${baseUrl}/api/channelbus/capabilities`, cfg && cfg.tenantCode);
  const timeoutMs = 5000;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);

  try {
    // 页面源直连会被 CORS 拦截；与 gateway/outbox 一样走后台中转，
    // 扩展页面则由 bridgeFetch 保留直连，认证头也使用统一构造器。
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
      // M-5：参数中心下发的未读优先巡检渠道清单（缺失/解析失败 = 空 = 现行行为）
      patrol_unread_first_channels: parseUnreadFirstChannels(data),
      // M-6：followUser 自动关注配置（缺失/解析失败 = 默认关）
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

  // M-6：follow_user 动作行执行器（adapter.followUser 统一开关/风控/冷却）。
  // adapter 缺方法（老渠道/测试桩）= 无执行器，动作行留 pending（与未知行同形）。
  _followActionFor(adapter) {
    if (adapter && typeof adapter.followUser === 'function') {
      return (convId, options) => adapter.followUser({ ...options, conversationId: convId });
    }
    return undefined;
  }

  async start() {
    if (this._running) return;
    this._running = true;

    // visible 恢复补偿（2026-11-14，配套 downlink 的 hidden 页跳过认领）：页面切回
    // 可见时立即补一轮下发，不等下一个轮询周期——hidden 期间挂起的行最快路径接手。
    if (typeof document !== 'undefined' && document.addEventListener) {
      this._visibilityHandler = () => {
        if (document.visibilityState === 'visible') this._downlinkSafe();
        else this.cancelPendingOutbound();
      };
      document.addEventListener('visibilitychange', this._visibilityHandler);
    }

    // 初始化下发缓存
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
    if (!this._running || (typeof document !== 'undefined' && document.visibilityState === 'hidden')) return;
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
    const assertIdentity = () => this._running && !signal?.aborted && this._accountId() === accountId
      && (typeof document === 'undefined' || document.visibilityState !== 'hidden');
    for (const ch of this.channels) {
      throwIfAborted(signal);
      if (!assertIdentity()) return;
      try {
        const adapter = this.getAdapter ? this.getAdapter(ch) : null;
        const sendOutbound = adapter && typeof adapter.sendOutbound === 'function'
          ? (text, convId, opts) => adapter.sendOutbound(text, convId, opts)
          : undefined;
        await pollDownlink(ch, accountId, () => this.getConfig(), {
          signal,
          assertIdentity,
          sendOutbound,
          followAction: this._followActionFor(adapter),
          sendOutboundTimeoutMs: BRIDGE_THREE_CHANNEL.sendOutboundTimeoutMs,
          outboxBatchSize: BRIDGE_THREE_CHANNEL.outboxBatchSize,
        });
      } catch (e) {
        throwIfAborted(signal);
        log.error(`下发轮询 [${ch}] 异常`, e);
      }
    }
  }
}
