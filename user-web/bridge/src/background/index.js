import { DEFAULT_USER_SERVER } from '../core/constants.js';
import { createLogger } from '../core/logger.js';
import { autoInjectOnCommit, injectContentScript, scriptingAvailable } from './injector.js';
import {
  buildSelectorHealthRequest,
  mergeSelectorHealthItems,
  postSelectorHealth,
  subtractSelectorHealthItems,
} from '../core/selector-health.js';
import { cancelHttpRelay, relayHttpRequest } from './http-relay.js';
import { readRuntimeStatuses, recordRuntimeStatus } from './runtime-status.js';

const log = createLogger('bg', 'bg');

const KEY = 'bridgeConfig';
const MEDIA_PROXY_MAX_BYTES = 25 * 1024 * 1024;
const MEDIA_PROXY_TIMEOUT_MS = 10000;
const KEY_ACTIVE = 'bridgeActiveByChannel';
const KEY_HEALTH = 'bridgeHealthByChannel';
const KEY_SELECTOR_HEALTH = 'bridgeSelectorHealthPending';
const SELECTOR_HEALTH_ALARM = 'bridgeSelectorHealthFlush';

function lastError() {
  try {
    if (!chrome.runtime.lastError) return null;
    return chrome.runtime.lastError.message || '(无错误详情)';
  } catch (_) { return null; }
}

function getConfig() {
  return new Promise((resolve) => {
    chrome.storage.local.get(KEY, (res) => {
      resolve(
        res[KEY] || {
          serverUrl: DEFAULT_USER_SERVER.baseUrl,
          token: '',
          tenantCode: '',
          autoConnect: true,
        }
      );
    });
  });
}

function setConfig(cfg) {
  return new Promise((resolve) => {
    chrome.storage.local.set({ [KEY]: cfg }, () => {
      const err = lastError();
      if (err) {
        resolve({ ok: false, error: err });
        return;
      }
      resolve({ ok: true });
    });
  });
}

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (msg && msg.type === 'bridge:runtimeStatus') {
    recordRuntimeStatus(msg, _sender).then(sendResponse);
    return true;
  }
  if (msg && msg.type === 'bridgeFetch') {
    relayHttpRequest(msg, _sender).then(sendResponse);
    return true;
  }
  if (msg && msg.type === 'bridgeFetchCancel') {
    sendResponse({ ok: true, cancelled: cancelHttpRelay(msg.requestId, _sender) });
    return true;
  }
  if (msg && msg.type === 'getStatus') {
    chrome.storage.local.get([KEY_ACTIVE, KEY_HEALTH], async (res) => {
      const statuses = await readRuntimeStatuses(res[KEY_ACTIVE] || {}).catch(() => ({}));
      const healthByChannel = res[KEY_HEALTH] || {};
      const unhealthy = [];
      for (const ch of Object.keys(healthByChannel)) {
        const h = healthByChannel[ch];
        if (h.errorRate && h.errorRate > 0.5) {
          unhealthy.push({ channel: ch, errorRate: h.errorRate, lastError: h.lastError });
        }
      }
      sendResponse({ statuses, health: healthByChannel, unhealthy, routes: 0, connStats: null });
    });
    return true;
  }
  if (msg && msg.type === 'setConfig') {
    setConfig(msg.config).then((r) => sendResponse(r));
    return true;
  }
  if (msg && msg.type === 'injectContentScript') {
    const { tabId, url, allFrames } = msg;
    if (typeof tabId !== 'number') {
      sendResponse({ ok: false, reason: 'invalid_tabId' });
      return false;
    }
    injectContentScript(tabId, url, { allFrames: !!allFrames }, (r) => {
      sendResponse(r);
    });
    return true;
  }
  if (msg && msg.type === 'reportHealth') {
    const { channel, snapshot } = msg;
    if (!channel || !snapshot) {
      sendResponse({ ok: false, reason: 'invalid_payload' });
      return false;
    }
    chrome.storage.local.get(KEY_HEALTH, (res) => {
      const cur = res[KEY_HEALTH] || {};
      cur[channel] = { ...snapshot, reportedAt: Date.now() };
      chrome.storage.local.set({ [KEY_HEALTH]: cur }, () => {
        const err = lastError();
        if (err) sendResponse({ ok: false, error: err });
        else sendResponse({ ok: true });
        if (snapshot.errorRate > 0.7) {
          console.warn(`[bg] channel ${channel} 错误率 ${(snapshot.errorRate * 100).toFixed(0)}%，自动暂停`);
          broadcastToAllTabs({ type: 'emergencyStop', reason: 'high_error_rate', channel });
        }
      });
    });
    return true;
  }
  if (msg && msg.type === 'reportSelectorHealth') {
    const { channel, items } = msg;
    if (!channel || !Array.isArray(items) || items.length === 0) {
      sendResponse({ ok: false, reason: 'invalid_payload' });
      return false;
    }
    chrome.storage.local.get(KEY_SELECTOR_HEALTH, (res) => {
      const cur = res[KEY_SELECTOR_HEALTH] || {};
      cur[channel] = mergeSelectorHealthItems(cur[channel], items);
      chrome.storage.local.set({ [KEY_SELECTOR_HEALTH]: cur }, () => {
        const err = lastError();
        if (err) { sendResponse({ ok: false, error: err }); return; }
        sendResponse({ ok: true, pending: cur[channel].length });
      });
    });
    return true;
  }
  if (msg && msg.type === 'flushSelectorHealth') {
    flushSelectorHealthPending().then((r) => sendResponse(r));
    return true;
  }
  if (msg && msg.type === 'bridge:fetchMedia') {
    const url = typeof msg.url === 'string' ? msg.url : '';
    if (!/^https?:\/\//i.test(url)) {
      sendResponse({ ok: false, error: 'invalid_url' });
      return false;
    }
    proxyFetchMedia(url, Math.min(Number(msg.maxBytes) || MEDIA_PROXY_MAX_BYTES, MEDIA_PROXY_MAX_BYTES))
      .then((r) => sendResponse(r))
      .catch((e) => sendResponse({ ok: false, error: String((e && e.message) || e) }));
    return true;
  }
  if (msg && msg.type === 'emergencyStop') {
    broadcastToAllTabs({ type: 'emergencyStop', reason: msg.reason || 'manual' });
    sendResponse({ ok: true, broadcast: true });
    return false;
  }
  if (msg && msg.type === 'resumeBridge') {
    broadcastToAllTabs({ type: 'resumeBridge' });
    sendResponse({ ok: true, broadcast: true });
    return false;
  }
  if (msg && msg.type === 'getAccounts') {
    chrome.storage.local.get([KEY_ACTIVE, KEY_HEALTH], async (res) => {
      sendResponse({
        accounts: await readRuntimeStatuses(res[KEY_ACTIVE] || {}).catch(() => ({})),
        health: res[KEY_HEALTH] || {},
      });
    });
    return true;
  }
  if (msg && msg.type === 'bridge:setAccountEnabled') {
    const { channel, accountId, enabled } = msg;
    if (!channel || !accountId) {
      sendResponse({ ok: false, error: 'bridge:setAccountEnabled 缺少 channel/accountId' });
      return false;
    }
    getConfig().then((cfg) => {
      const accounts = cfg.accounts && typeof cfg.accounts === 'object' && !Array.isArray(cfg.accounts)
        ? cfg.accounts : {};
      const ch = accounts[channel] && typeof accounts[channel] === 'object' && !Array.isArray(accounts[channel])
        ? accounts[channel] : {};
      ch[accountId] = { enabled: !!enabled, pausedAt: enabled ? null : Date.now() };
      accounts[channel] = ch;
      return setConfig({ ...cfg, accounts });
    }).then((r) => {
      if (!r.ok) { sendResponse({ ok: false, error: r.error || '持久化失败' }); return; }
      broadcastToAllTabs({ type: 'bridge:accountsUpdated', channel, accountId, enabled: !!enabled });
      sendResponse({ ok: true });
    });
    return true;
  }
  if (msg && msg.type === 'bridge:switchAccount') {
    const { channel, accountId, conversationId } = msg;
    if (!channel || !accountId) {
      sendResponse({ ok: false, error: 'bridge:switchAccount 缺少 channel/accountId' });
      return false;
    }
    getConfig().then((cfg) =>
      setConfig({ ...cfg, channel, accountId, conversationId: conversationId || '' })
    ).then((r) => {
      if (!r.ok) { sendResponse({ ok: false, error: r.error || '持久化失败' }); return; }
      broadcastToAllTabs({ type: 'bridge:accountsUpdated', channel, accountId });
      sendResponse({ ok: true });
    });
    return true;
  }
  return false;
});

function broadcastToAllTabs(payload) {
  try {
    if (!chrome.tabs || !chrome.tabs.query) return;
    chrome.tabs.query({}, (tabs) => {
      const list = Array.isArray(tabs) ? tabs : [];
      for (const t of list) {
        if (!t || !t.id || !t.url) continue;
        if (!/douyin\.com|xiaohongshu\.com|tiktok\.com|goofish\.com|xianyu\.com|kuaishou\.com|jdm\.jd\.com|dongdong\.jd\.com|chat\.jd\.com|im\.jd\.com|message\.bilibili\.com|www\.bilibili\.com|weibo\.com|pinduoduo\.com/i.test(t.url)) continue;
        try {
          chrome.tabs.sendMessage(t.id, payload, () => { try { void chrome.runtime.lastError; } catch (_) {} });
        } catch (_) {  }
      }
    });
  } catch (e) {
    log.warn('broadcastToAllTabs 失败：' + (e && e.message ? e.message : String(e)));
  }
}

setInterval(() => {
  chrome.storage.local.get(KEY_HEALTH, (res) => {
    const cur = res[KEY_HEALTH] || {};
    const now = Date.now();
    let changed = false;
    for (const ch of Object.keys(cur)) {
      if (now - (cur[ch].reportedAt || 0) > 600000) { 
        delete cur[ch];
        changed = true;
      }
    }
    if (changed) chrome.storage.local.set({ [KEY_HEALTH]: cur });
  });
}, 60000); 

async function proxyFetchMedia(url, maxBytes) {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), MEDIA_PROXY_TIMEOUT_MS);
  try {
    const resp = await fetch(url, { signal: ctrl.signal });
    if (!resp.ok) return { ok: false, error: `HTTP ${resp.status}` };
    const lenHeader = Number(resp.headers.get('content-length') || 0);
    if (lenHeader > maxBytes) return { ok: false, error: `too_large(content-length ${lenHeader})` };
    const buf = await resp.arrayBuffer();
    if (buf.byteLength > maxBytes) return { ok: false, error: `too_large(${buf.byteLength})` };
    const bytes = new Uint8Array(buf);
    let bin = '';
    const CHUNK = 0x8000;
    for (let i = 0; i < bytes.length; i += CHUNK) {
      bin += String.fromCharCode.apply(null, bytes.subarray(i, i + CHUNK));
    }
    return {
      ok: true,
      base64: btoa(bin),
      mime: resp.headers.get('content-type') || '',
      bytes: bytes.byteLength,
    };
  } finally {
    clearTimeout(timer);
  }
}

function subtractSelectorHealthPending(channel, sent) {
  return new Promise((resolve) => {
    chrome.storage.local.get(KEY_SELECTOR_HEALTH, (res) => {
      const cur = res[KEY_SELECTOR_HEALTH] || {};
      const left = subtractSelectorHealthItems(cur[channel], sent);
      if (left.length) cur[channel] = left;
      else delete cur[channel];
      chrome.storage.local.set({ [KEY_SELECTOR_HEALTH]: cur }, () => resolve());
    });
  });
}

async function flushSelectorHealthPending() {
  let snapshot = {};
  try {
    snapshot = await new Promise((resolve) => {
      chrome.storage.local.get(KEY_SELECTOR_HEALTH, (res) => resolve(res[KEY_SELECTOR_HEALTH] || {}));
    });
  } catch  {
    return { ok: false, reason: 'storage_unavailable' };
  }
  const channels = Object.keys(snapshot);
  if (!channels.length) return { ok: true, sent: 0, failed: 0 };
  const cfg = await getConfig();
  const results = [];
  for (const channel of channels) {
    const items = snapshot[channel] || [];
    if (!items.length) continue;
    let req;
    try {
      req = buildSelectorHealthRequest({
        serverUrl: cfg.serverUrl || DEFAULT_USER_SERVER.baseUrl,
        token: cfg.token,
        tenantCode: cfg.tenantCode,
        channel,
        accountId: '',
        items,
      });
    } catch (e) {
      results.push({ channel, ok: false, error: e && e.message ? e.message : String(e) });
      continue;
    }
    const r = await postSelectorHealth(req);
    results.push({ channel, ok: r.ok, status: r.status, error: r.error, degraded: r.degraded });
    if (r.ok) await subtractSelectorHealthPending(channel, items);
  }
  const failed = results.filter((x) => !x.ok);
  if (failed.length) log.warn('选择器健康上报失败：' + JSON.stringify(failed));
  else if (results.length) log.info(`选择器健康已上报 ${results.length} 个渠道`);
  return { ok: failed.length === 0, sent: results.length, failed: failed.length, results };
}

if (chrome.alarms && typeof chrome.alarms.create === 'function') {
  try {
    chrome.alarms.create(SELECTOR_HEALTH_ALARM, { periodInMinutes: 1 });
    chrome.alarms.onAlarm.addListener((a) => {
      if (a && a.name === SELECTOR_HEALTH_ALARM) void flushSelectorHealthPending();
    });
  } catch (e) {
    log.warn('选择器健康定时上报未挂上：' + (e && e.message ? e.message : String(e)));
  }
}

if (chrome.webNavigation && chrome.webNavigation.onCommitted) {
  chrome.webNavigation.onCommitted.addListener(autoInjectOnCommit);
  log.info('webNavigation.onCommitted 已接入：自动注入兜底');
} else {
  log.warn('webNavigation API 不可用，依赖 manifest content_scripts 静态注入');
}

if (scriptingAvailable()) {
  log.info('chrome.scripting 可用：popup 侧可触发自愈注入');
}

log.info('background 已就绪（HTTP-only 模式，0 WS）');
