import { DEFAULT_USER_SERVER, isExperimentalChannel } from '../core/constants.js';
import { createLogger } from '../core/logger.js';
import { hydrateSelectors, SELECTOR_UPDATE_MSG } from '../core/selector-ai.js';
import { Uplink } from '../core/uplink.js';
import { PollingLoop, getServerCapabilities } from '../core/polling-loop.js';

const log = createLogger('content', 'bridge');

const _rateLimitWarnAt = new Map(); 
const RATE_LIMIT_WARN_INTERVAL_MS = 15000;

function handleSelfcheck(adapter, sendResponse, diag) {
  try {
    const items = adapter.getMessageItems();
    const parsed = items.slice(-5).map((it) => adapter.parseMessageItem(it)).filter(Boolean);
    sendResponse({
      channel: adapter.channel,
      matched: adapter.match(),
      matchMode: adapter.matchMode(), 
      accountId: adapter.getAccountId() || '',
      conversationId: adapter.getConversationId() || null,
      msgItemCount: items.length,
      selectors: adapter.SEL || null,
      sample: parsed.map((p) => ({ sender: p.sender_type, text: (p.text || '').slice(0, 60) })),
      bridgeActive: diag ? diag.active : null,
      stats: diag ? diag.stats : null,
    });
  } catch (e) {
    sendResponse({ error: String(e) });
  }
}

function handleDeepSelfcheck(sendResponse) {
  Promise.resolve()
    .then(() => scanDomSnapshot())
    .then((snapshot) => {
      try {
        sendResponse({ ok: true, ...snapshot });
      } catch (e) {
        log.warn('deepSelfcheck sendResponse 失败（port 已关闭？）', e);
      }
    })
    .catch((e) => {
      try {
        sendResponse({ ok: false, error: String(e && e.message || e) });
      } catch (sendErr) {
        log.warn('deepSelfcheck 错误回传失败（port 已关闭）', sendErr);
      }
    });
}

export function scanDomSnapshot() {
  const inputs = collectElements((root) => {
    const sels = [
      'div[contenteditable="true"]',
      'textarea',
      '[role="textbox"]',
      '[contenteditable=""]',
      '.sendbox textarea',
      'textarea.ant-input',
    ];
    return uniqueQueryAll(root, sels);
  });
  const visibleInputs = inputs.filter((el) => isVisible(el));

  const sendBtns = collectElements((root) => {
    const sels = [
      'button[type="button"]',
      'button[type="submit"]',
      '[role="button"]',
      '[class*="e2e-send-msg-btn"]',
      '[class*="send-msg"]',
      'svg[class*="send"]',
      '.sendbox button',
      '[class*="sendbox" i] button',
    ];
    return uniqueQueryAll(root, sels);
  });
  const visibleSendBtns = sendBtns
    .filter((el) => isVisible(el))
    .filter((el) => isLikelySendButton(el))
    .slice(0, 10);

  const listRoots = collectElements((root) => {
    const sels = [
      '[class*="chat-"]',
      '[class*="message-"]',
      '[class*="msg-"]',
      '[class*="conversation"]',
      '[class*="contact"]',
      '[class*="list"]',
      '[class*="recycle"]',
      '[class*="sidebar"]',
      '[class*="conv-list"]',
      '[id*="conv-list"]',
      '[id*="message-list"]',
      '[data-e2e*="message"]',
      '[data-e2e*="chat"]',
    ];
    return uniqueQueryAll(root, sels);
  });
  const chatMainRegex = /chat-main|chat-main|ChatMain|ant-layout-content/i;
  const prioritized = listRoots.filter((el) => {
    const cls = el.className || '';
    return /conversation-list|conv-list|sider|chat-list/i.test(cls) && !chatMainRegex.test(cls);
  });
  const visibleListRoots = (prioritized.length ? prioritized : listRoots)
    .filter((el) => isVisible(el))
    .slice(0, 8);

  const accountLinks = uniqueQueryAll(document, ['a[href*="/user/"]', 'a[href*="/@"]', 'a[href*="profile"]', 'a[href*="personal?userId="]'])
    .filter((el) => isVisible(el))
    .slice(0, 5);
  const accountHints = accountLinks.map((a) => ({
    text: (a.textContent || '').trim().slice(0, 30),
    href: a.getAttribute('href') || '',
  }));

  const msgItemCandidates = [
    'div[data-e2e="msg-item-content"]',
    '[data-e2e*="msg-item"]',
    '[class*="msg-item-content"]',
    '[class*="msg-content"]',
    '[class*="bubble"]',
    '[class*="Bubble"]',
    '[class*="messageText"]',
    '[class*="MessageText"]',
    '[class*="chatMsgItem"]',
    '[class*="MessageItem"]',
    '[class*="messageItem"]',
    '[class*="msgBubble"]',
    '[class*="MsgBubble"]',
    '[class*="imMessage"]',
    '[class*="ImMessage"]',
    '[class*="dialogItem"]',
    '[class*="chatItem"]',
    '[class*="ChatItem"]',
    '[class*="messageBubble"]',
    '[class*="message-row"]',
    '[class*="MessageRow"]',
    '[class*="message-text"]',
  ];
  const msgItems = uniqueQueryAll(document, msgItemCandidates).filter((el) => isVisible(el));
  const msgItemSample = msgItems.slice(0, 5).map((el) => elementSummary(el));
  const hitMsgSelector = msgItemCandidates.find((s) => document.querySelector(s)) || null;

  const threadRoot = document.querySelector(
    '#message-list-scrollable, .im-chat-window, [class*="xhs-im-chat-window"], [class*="chat-window"], [class*="ChatWindow"], [class*="chat-content"], [class*="ChatContent"], [class*="im-chat"], [class*="ImChat"], [class*="chat-main"], [class*="ChatMain"], [class*="message-list-reverse"]'
  );
  const threadTree = [];
  if (threadRoot) {
    const walk = (el, depth) => {
      if (!el || depth > 4 || threadTree.length >= 12) return;
      const cls = (el.className && typeof el.className === 'string') ? el.className.trim().slice(0, 60) : '';
      const txt = (el.textContent || '').trim().slice(0, 24);
      if (cls && txt) {
        threadTree.push({ depth, cls, txt });
      }
      for (const child of el.children) walk(child, depth + 1);
    };
    for (const child of threadRoot.children) walk(child, 1);
  }

  return {
    url: location.href,
    hostname: location.hostname,
    title: document.title,
    inputCount: visibleInputs.length,
    inputSample: visibleInputs.slice(0, 5).map((el) => elementSummary(el)),
    sendBtnCount: visibleSendBtns.length,
    sendBtnSample: visibleSendBtns.map((el) => elementSummary(el)),
    listRootCount: visibleListRoots.length,
    listRootSample: visibleListRoots.map((el) => elementSummary(el)),
    accountHints,
    recommendedSelector: pickRecommendedSelector(visibleInputs),
    msgItemCount: msgItems.length,
    msgItemSample,
    recommendedMsgSelector: hitMsgSelector || '（未匹配到消息气泡，请把本快照 msgItemSample 发到 issue 校准 SEL.MSG_ITEM）',
    threadRootFound: !!threadRoot,
    threadTree,
  };
}

function uniqueQueryAll(root, sels) {
  const out = new Set();
  for (const sel of sels) {
    try {
      const list = root.querySelectorAll(sel);
      for (const n of list) out.add(n);
    } catch (_) {
    }
  }
  return Array.from(out);
}

function collectElements(producer) {
  return producer(document.body || document);
}

export function isVisible(el) {
  if (!el) return false;
  const style = getComputedStyle(el);
  if (style.display === 'none' || style.visibility === 'hidden') return false;
  const isSvg = typeof SVGElement !== 'undefined' && el instanceof SVGElement;
  if (!isSvg && el.offsetParent === null && style.position !== 'fixed') return false;
  const rect = el.getBoundingClientRect();
  if (rect.width === 0 || rect.height === 0) return false;
  return true;
}

function isLikelySendButton(el) {
  const cls = (el.getAttribute('class') || '').toLowerCase();
  if (/e2e-send-msg-btn|send-msg|sendmsg/.test(cls)) return true; 
  const aria = (el.getAttribute('aria-label') || '').toLowerCase();
  const text = (el.textContent || '').trim().toLowerCase();
  if (/发送|send|发 送|發送/.test(aria) || /发送|send|发 送/.test(text)) return true;
  if (el.querySelector('svg[fill*="FE2C55"], svg[fill*="fe2c55"]')) return true;
  return false;
}

function elementSummary(el) {
  const tag = el.tagName.toLowerCase();
  const id = el.id ? `#${el.id}` : '';
  const cls = (el.getAttribute('class') || '').trim().slice(0, 80);
  const clsPart = cls ? `.${cls.split(/\s+/).slice(0, 3).join('.')}` : '';
  const dataE2E = el.getAttribute('data-e2e');
  const dataE2EPart = dataE2E ? `[data-e2e="${dataE2E}"]` : '';
  const role = el.getAttribute('role');
  const rolePart = role ? `[role="${role}"]` : '';
  const placeholder = el.getAttribute('placeholder') || '';
  const ce = el.getAttribute('contenteditable');
  const cePart = ce !== null ? `[contenteditable="${ce || 'true'}"]` : '';
  const text = (el.textContent || '').trim().slice(0, 40);
  return {
    tag,
    selectorHint: `${tag}${id}${clsPart}${dataE2EPart}${rolePart}${cePart}`.slice(0, 200),
    placeholder: placeholder.slice(0, 50),
    text: text,
  };
}

function pickRecommendedSelector(visibleInputs) {
  if (!visibleInputs.length) return null;
  for (const el of visibleInputs) {
    if (el.tagName.toLowerCase() === 'textarea') {
      const ph = el.getAttribute('placeholder');
      if (ph) return `textarea[placeholder*="${ph.slice(0, 12)}"]`;
    }
  }
  for (const el of visibleInputs) {
    const ce = el.getAttribute('contenteditable');
    if (ce === 'true') {
      const dataE2E = el.getAttribute('data-e2e');
      if (dataE2E) return `[data-e2e="${dataE2E}"]`;
    }
  }
  for (const el of visibleInputs) {
    const role = el.getAttribute('role');
    if (role === 'textbox') {
      const cls = (el.getAttribute('class') || '').split(/\s+/).filter(Boolean).slice(0, 2).join('.');
      if (cls) return `.${cls}`;
    }
  }
  for (const el of visibleInputs) {
    if (el.getAttribute('contenteditable') === 'true') {
      return 'div[contenteditable="true"]';
    }
  }
  return null;
}

export function startBridge(channel, buildAdapter) {
  if (window.__bridgeStarted) {
    log.info('桥接已启动（重复注入忽略）', channel);
    return () => {};
  }
  window.__bridgeStarted = true;
  const adapter = buildAdapter();
  const diag = { active: false, stats: { inbound: 0, history: 0, outbound: 0, dropped: 0 } };
  try { log.info('已注入 content script', channel, location.host, 'match=' + adapter.match()); } catch (_) {  }

  try { hydrateSelectors(); } catch (_) {  }

  const getConfig = () => new Promise((resolve) => {
    if (!chrome || !chrome.storage || !chrome.storage.local) {
      resolve({ serverUrl: DEFAULT_USER_SERVER.baseUrl, token: '', tenantCode: '' });
      return;
    }
    try {
      chrome.storage.local.get('bridgeConfig', (res) => {
        const err = (chrome.runtime && chrome.runtime.lastError) ? chrome.runtime.lastError : null;
        if (err) {
          log.warn('getConfig 失败（fallback 默认）', err.message);
          resolve({ serverUrl: DEFAULT_USER_SERVER.baseUrl, token: '', tenantCode: '' });
          return;
        }
        const cfg = (res && res.bridgeConfig) || {};
        resolve({
          serverUrl: cfg.serverUrl || DEFAULT_USER_SERVER.baseUrl,
          token: cfg.token || '',
          tenantCode: typeof cfg.tenantCode === 'string' ? cfg.tenantCode.trim() : '',
        });
      });
    } catch (e) {
      log.warn('getConfig 异常（fallback 默认）', e && e.message);
      resolve({ serverUrl: DEFAULT_USER_SERVER.baseUrl, token: '', tenantCode: '' });
    }
  });

  chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
    if (!msg || !msg.type) return false;
    const safeMatch = () => {
      try { return adapter.match(); } catch (e) { return { error: String(e && e.message || e) }; }
    };
    if (msg.type === 'ping') {
      const m = safeMatch();
      const isObj = m && typeof m === 'object' && !Array.isArray(m);
      sendResponse({ pong: true, channel, matched: m === true, matchError: isObj ? m.error : null, matchMode: adapter.matchMode() });
      return false;
    }
    if (msg.type === 'selfcheck') {
      const m = safeMatch();
      const isObj = m && typeof m === 'object' && !Array.isArray(m);
      if (m !== true) {
        sendResponse({
          channel,
          matched: false,
          matchMode: null,
          matchError: isObj ? m.error : null,
          accountId: '',
          conversationId: null,
          msgItemCount: 0,
          selectors: adapter.SEL || null,
          sample: [],
          hint: '当前页面不是私信/消息页；请打开目标会话的【私信/聊天】界面（不是首页/feed）后再次校准',
        });
        return false;
      }
      handleSelfcheck(adapter, sendResponse, diag);
      return false;
    }
    if (msg.type === 'deepSelfcheck') {
      handleDeepSelfcheck(sendResponse);
      return true;
    }
    if (msg.type === 'syncAllConversations') {
      if (!adapter.match()) {
        sendResponse({ ok: false, error: '当前页面不是私信页，无法遍历' });
        return false;
      }
      adapter.syncAllConversations({ throttleMs: 1000 }).then((r) => {
        try { sendResponse({ ok: true, ...r }); } catch (_) {  }
      }).catch((e) => {
        try { sendResponse({ ok: false, error: String((e && e.message) || e) }); } catch (_) {  }
      });
      return true;
    }
    if (msg.type === SELECTOR_UPDATE_MSG) {
      hydrateSelectors().then(() => { try { sendResponse({ ok: true }); } catch (_) {  } });
      return true;
    }
    if (msg.type === 'patrolStart') {
      if (!adapter.startPatrol) { sendResponse({ ok: false, error: '适配器不支持巡检' }); return false; }
      const r = adapter.startPatrol({ intervalMs: msg.intervalMs });
      sendResponse(r);
      return false;
    }
    if (msg.type === 'patrolStop') {
      if (!adapter.stopPatrol) { sendResponse({ ok: false, error: '适配器不支持巡检' }); return false; }
      sendResponse(adapter.stopPatrol());
      return false;
    }
    if (msg.type === 'patrolNow') {
      if (!adapter.patrol) { sendResponse({ ok: false, error: '适配器不支持巡检' }); return false; }
      adapter.patrol().then((r) => {
        try { sendResponse({ ok: true, ...r }); } catch (_) {  }
      }).catch((e) => {
        try { sendResponse({ ok: false, error: String((e && e.message) || e) }); } catch (_) {  }
      });
      return true;
    }
    if (msg.type === 'patrolStatus') {
      sendResponse(adapter.patrolStatus ? adapter.patrolStatus() : { ok: false, error: '适配器不支持巡检' });
      return false;
    }
    return false;
  });

  const stats = diag.stats;

  const reportRuntimeStatus = (online) => {
    try {
      chrome.runtime.sendMessage({
        type: 'bridge:runtimeStatus', channel, online,
        accountId: adapter.getAccountId?.() || '',
        conversationId: adapter.getConversationId?.() || '',
      }, () => { void chrome.runtime.lastError; });
    } catch (_) {  }
  };

  let active = false;
  let deactivateBridge = null;
  let pollTimer = null;

  let lastSyncAt = 0;
  const SYNC_THROTTLE_MS = 3000;      

  const activateBridge = () => {
    let _closed = false;
    let capabilityGeneration = 0;


    const resolveAccountId = () => (typeof adapter.getAccountId === 'function' && adapter.getAccountId()) || 'default';
    const uplink = new Uplink({ channel, getConfig });
    const submitIngest = (message) => {
      if (!message) return;
      if (!message.account_id) message.account_id = resolveAccountId();
      uplink.enqueue(message);
    };

    const refreshCapabilities = () => {
      const generation = ++capabilityGeneration;
      try {
        getConfig().then((cfg) => getServerCapabilities(cfg))
          .then((caps) => {
            if (_closed || generation !== capabilityGeneration) return;
            try { adapter.setPatrolUnreadFirstChannels(caps.patrol_unread_first_channels || []); } catch (_) {  }
            try { adapter.setFollowUserEnabled(caps.follow_user_enabled === true, caps.follow_user_channels || []); } catch (_) {  }
          })
          .catch(() => {  });
      } catch (_) {  }
    };
    refreshCapabilities();

    adapter.start({
      onMessage: (message) => {
        stats.inbound++;
        const len = (message && message.content ? message.content.length : 0);
        log.info('[上行 message] #' + stats.inbound, {
          conv: message && message.conversation_id,
          sender: message && message.sender_type,
          len,
        });
        submitIngest(message);
      },
      onRateLimited: (decision) => {
        const now = Date.now();
        const last = _rateLimitWarnAt.get(decision.reason) || 0;
        if (now - last >= RATE_LIMIT_WARN_INTERVAL_MS) {
          _rateLimitWarnAt.set(decision.reason, now);
          log.warn('下行被风控拦截:', decision.reason);
        }
      },
    });

    const pollingLoop = new PollingLoop({
      getAdapter: () => adapter,
      getConfig,
      getMeta: () => ({ accountId: resolveAccountId() }),
      channels: [channel],
      pageContext: true,
    });
    pollingLoop.start();

    const onConfigChanged = (changes, area) => {
      if (area !== 'local' || !changes?.bridgeConfig || _closed) return;
      pollingLoop.cancelPendingOutbound?.();
      try { adapter.setFollowUserEnabled(false, []); } catch (_) {  }
      refreshCapabilities();
    };
    chrome.storage?.onChanged?.addListener(onConfigChanged);

    const cleanup = () => {
      if (_closed) return;
      _closed = true;
      diag.active = false;
      reportRuntimeStatus(false);
      try { pollingLoop.stop(); } catch (_) {  }
      try { adapter.stop(); } catch (_) {  }
      chrome.storage?.onChanged?.removeListener(onConfigChanged);
      window.removeEventListener('beforeunload', cleanup);
      window.removeEventListener('pagehide', cleanup);
    };
    window.addEventListener('beforeunload', cleanup, { once: true });
    window.addEventListener('pagehide', cleanup, { once: true });

    window.__bridgeAdapter = adapter;
    if (isExperimentalChannel(channel)) {
      log.warn(`实验渠道 ${channel}：选择器未经真机校准，读漏/发偏时请在配置面板覆盖选择器`);
    }
    log.info('桥接已启动（HTTP-only）', channel);
    return cleanup;
  };

  const sync = () => {
    const now = Date.now();
    if (now - lastSyncAt < SYNC_THROTTLE_MS) return;
    lastSyncAt = now;
    let matched = false;
    try { matched = !!adapter.match(); } catch (e) { log.warn('match() 异常，跳过本轮', e && e.message); }
    if (!active && matched) {
      log.info('私信面板已匹配', channel, '，启动桥接');
      deactivateBridge = activateBridge();
      active = true;
      diag.active = true;
      reportRuntimeStatus(true);
    } else if (active && !matched) {
      log.info('私信面板已关闭', channel, '，停止桥接');
      if (deactivateBridge) { deactivateBridge(); deactivateBridge = null; }
      active = false;
      diag.active = false;
    }
  };

  sync();
  if (!active) {
    log.info('当前页面不匹配', channel, '，启动轮询等待私信面板打开…');
  }
  pollTimer = setInterval(sync, 1500);

  let statsTimer = setInterval(() => {
    if (diag.active) reportRuntimeStatus(true);
    log.info('桥接统计', {
      channel,
      active,
      inbound: stats.inbound,
      history: stats.history,
      outbound: stats.outbound,
      dropped: stats.dropped,
    });
  }, 15000);

  const stopPoll = () => {
    if (pollTimer) { clearInterval(pollTimer); pollTimer = null; }
    if (statsTimer) { clearInterval(statsTimer); statsTimer = null; }
  };
  window.addEventListener('beforeunload', stopPoll, { once: true });
  window.addEventListener('pagehide', stopPoll, { once: true });
}
