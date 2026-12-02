import { createLogger } from './logger.js';
import { planTypingBursts, shouldInterjectMouse } from '../../../../packages/browser-core/index.js';
import { abortableSleep, throwIfAborted } from './abort.js';

export { createLogger };

export const qs = (sel, root = document) => root.querySelector(sel);
export const qsa = (sel, root = document) => Array.from(root.querySelectorAll(sel));

export async function waitFor(selector, { timeout = 8000, root = document, signal } = {}) {
  const deadline = Date.now() + timeout;
  while (true) {
    throwIfAborted(signal);
    const found = qs(selector, root);
    if (found) return found;
    if (Date.now() >= deadline) return null;
    await abortableSleep(Math.min(200, deadline - Date.now()), signal);
  }
}

export function simulateRealClick(element) {
  if (!element) return;
  const rect = element.getBoundingClientRect();
  const x = rect.left + rect.width / 2;
  const y = rect.top + rect.height / 2;
  const opts = (_type) => ({
    view: window,
    bubbles: true,
    cancelable: true,
    clientX: x,
    clientY: y,
    screenX: x,
    screenY: y,
    button: 0,
    buttons: 1,
    composed: true,
    pointerId: 1,
    pointerType: 'mouse',
    isPrimary: true,
  });
  element.dispatchEvent(new PointerEvent('pointerdown', opts('pointerdown')));
  element.dispatchEvent(new MouseEvent('mousedown', opts('mousedown')));
  element.dispatchEvent(new PointerEvent('pointerup', opts('pointerup')));
  element.dispatchEvent(new MouseEvent('mouseup', opts('mouseup')));
  element.dispatchEvent(new MouseEvent('click', opts('click')));
}

export function enhancedClick(element) {
  if (!element) return;
  element.click();
}

export function setValue(el, value) {
  if (!el) return;
  const tag = String(el.tagName || '').toUpperCase();
  if (tag === 'TEXTAREA' || tag === 'INPUT') {
    const proto = tag === 'TEXTAREA' ? window.HTMLTextAreaElement.prototype : window.HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
    if (setter) setter.call(el, value);
    else el.value = value;
  } else {
    el.value = value;
  }
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
}

export function fillContentEditable(el, text, { clearBefore = false, signal, assertConv } = {}) {
  if (!el) return;
  throwIfAborted(signal);
  assertConvOrAbort(el, assertConv);
  el.focus();
  if (clearBefore) clearEditable(el);
  try {
    document.execCommand('insertText', false, text);
  } catch  {
  }
  if ((el.innerText || el.value || '').toString().trim() !== text.trim()) {
    if (el.tagName === 'TEXTAREA' || el.tagName === 'INPUT') {
      el.value = text;
    } else {
      el.innerText = text;
    }
    el.dispatchEvent(new InputEvent('input', { bubbles: true }));
    el.dispatchEvent(new Event('input', { bubbles: true }));
  }
}

function clearEditable(el) {
  try {
    if (el.tagName === 'TEXTAREA' || el.tagName === 'INPUT') {
      el.value = '';
    } else {
      while (el.firstChild) el.removeChild(el.firstChild);
      el.dispatchEvent(new InputEvent('input', { bubbles: true }));
    }
  } catch (_) {  }
}

function appendEditable(el, chunk) {
  if (el.tagName === 'TEXTAREA' || el.tagName === 'INPUT') {
    el.value = (el.value || '') + chunk;
  } else {
    el.innerText = (el.innerText || '') + chunk;
  }
  el.dispatchEvent(new InputEvent('input', { inputType: 'insertText', data: chunk, bubbles: true }));
}

export async function fillContentEditableHumanized(el, text, { clearBefore = false, signal, assertConv } = {}) {
  if (!el || !text) return;
  throwIfAborted(signal);
  assertConvOrAbort(el, assertConv);
  el.focus();
  if (clearBefore) clearEditable(el);
  for (const burst of planTypingBursts(text)) {
    throwIfAborted(signal);
    assertConvOrAbort(el, assertConv);
    let ok;
    try {
      ok = document.execCommand('insertText', false, burst.text);
    } catch  {
      ok = false;
    }
    if (!ok) appendEditable(el, burst.text);
    if (shouldInterjectMouse()) {
      try {
        const r = el.getBoundingClientRect();
        el.dispatchEvent(new MouseEvent('mousemove', {
          bubbles: true, view: typeof window !== 'undefined' ? window : undefined,
          clientX: r.left + Math.random() * r.width, clientY: r.top + Math.random() * r.height,
        }));
      } catch (_) {  }
    }
    if (burst.delayMs > 0) await abortableSleep(Math.round(burst.delayMs), signal);
  }
  throwIfAborted(signal);
  assertConvOrAbort(el, assertConv);
  const expect = String(text).trim();
  if ((el.innerText || el.value || '').toString().trim() !== expect) {
    fillContentEditable(el, text, { clearBefore: true, signal, assertConv });
  }
}


export async function humanType(el, text, { interval = 20, signal, assertConv } = {}) {
  if (!el) return;
  throwIfAborted(signal);
  assertConvOrAbort(el, assertConv);
  el.focus();
  for (const char of String(text)) {
    throwIfAborted(signal);
    assertConvOrAbort(el, assertConv);
    try {
      if (!document.execCommand('insertText', false, char)) appendEditable(el, char);
    } catch (_) {
      appendEditable(el, char);
    }
    await abortableSleep(interval, signal);
  }
}

export async function simulateTyping(el, text, { interval = 25, signal, assertConv } = {}) {
  if (!el) return;
  throwIfAborted(signal);
  assertConvOrAbort(el, assertConv);
  el.focus();
  let acc = '';
  for (const char of String(text)) {
    throwIfAborted(signal);
    assertConvOrAbort(el, assertConv);
    acc += char;
    if (el.tagName === 'TEXTAREA' || el.tagName === 'INPUT') {
      setValue(el, acc);
    } else {
      try {
        if (!document.execCommand('insertText', false, char)) el.innerText = acc;
      } catch (_) { el.innerText = acc; }
    }
    el.dispatchEvent(new InputEvent('input', { bubbles: true }));
    await abortableSleep(interval, signal);
  }
}

export function simulateEnterKey(el) {
  if (!el) return;
  const ev = (type) =>
    new KeyboardEvent(type, { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true, cancelable: true });
  el.dispatchEvent(ev('keydown'));
  el.dispatchEvent(ev('keypress'));
  el.dispatchEvent(ev('keyup'));
}

export function cleanText(el) {
  if (!el) return '';
  return (el.innerText || el.textContent || '').replace(/\s+/g, ' ').trim();
}

export function absoluteMediaUrl(src) {
  const s = String(src == null ? '' : src).trim();
  if (!s) return '';
  if (/^(https?:|blob:|data:)/i.test(s)) return s;
  let base = 'https://localhost/';
  try {
    if (typeof location !== 'undefined' && location.href) base = location.href;
  } catch (_) { }
  try {
    return new URL(s, base).href;
  } catch (_) {
    return s;
  }
}

export function avatarImgUrl(img) {
  if (!img || !img.getAttribute) return '';
  const src = img.getAttribute('src') || img.getAttribute('data-src') || '';
  return absoluteMediaUrl(src);
}

export function extractVoiceSrc(item, audioEls) {
  try {
    const direct = item.querySelector && item.querySelector('audio[src], audio[data-src]');
    if (direct) return direct.getAttribute('src') || direct.getAttribute('data-src') || '';
    for (const el of audioEls || []) {
      if (!el || !el.getAttribute) continue;
      const s = el.getAttribute('data-src') || el.getAttribute('src');
      if (s) return s;
    }
  } catch (_) {  }
  return '';
}

export function extractEmojiSrc(emojiEls) {
  try {
    for (const el of emojiEls || []) {
      if (!el) continue;
      const self = el.getAttribute && (el.getAttribute('src') || el.getAttribute('data-src'));
      if (self) return self;
      const inner = el.querySelector && el.querySelector('img[src], img[data-src]');
      if (inner) return inner.getAttribute('src') || inner.getAttribute('data-src') || '';
    }
  } catch (_) {  }
  return '';
}


export function clearMessageInput(el) {
  if (!el) return;
  try {
    if (el.tagName === 'TEXTAREA' || el.tagName === 'INPUT') {
      setValue(el, '');
    } else {
      while (el.firstChild) el.removeChild(el.firstChild);
      el.dispatchEvent(new InputEvent('input', { bubbles: true }));
    }
  } catch (_) {  }
}

export function assertConvOrAbort(el, assertConv) {
  if (typeof assertConv !== 'function') return;
  let ok;
  try { ok = assertConv() === true; } catch (_) { ok = false; }
  if (ok) return;
  clearMessageInput(el);
  const err = new Error('conv-drift');
  err.code = 'conv-drift';
  throw err;
}

export function sanitizePeerName(text) {
  if (!text) return '';
  let s = String(text).replace(/\s+/g, ' ').trim();
  if (isVolatileToken(s)) return '';
  let prev;
  let iter = 0;
  do {
    prev = s;
    s = s.replace(/\s+(刚刚|\d+分钟前|\d+小时前|\d+天前)$/i, '');
    s = s.replace(/\s+(昨天|前天|今天)(\s+\d{1,2}:\d{2})?$/i, '');
    s = s.replace(/\s+\d{1,2}:\d{2}$/, '');
    s = s.replace(/\s+\d{4}[/年-]\d{1,2}[/月-]\d{1,2}日?$/, '');
    s = s.replace(/\s+\d{1,2}月\d{1,2}日$/, '');
    s = s.replace(/\s+\d{1,2}[/-]\d{1,2}$/, '');
    s = s.replace(/\s+(交易成功|有新交易评价|已发货|待发货|待付款|等待买家付款|交易关闭|退款成功|退款中|已退款|已读|未读)$/i, '');
    s = s.replace(/\s+\[\d+\]$/, '');
    s = s.replace(/\s+$/, '');
    if (s && isVolatileToken(s)) s = '';
    iter++;
  } while (s !== prev && iter < 8 && s.length > 0);
  return s.trim();
}

function isVolatileToken(s) {
  if (!s) return false;
  if (/^\d{1,2}:\d{2}$/.test(s)) return true;
  if (/^(刚刚|\d+分钟前|\d+小时前|\d+天前)$/i.test(s)) return true;
  if (/^(昨天|前天|今天)(\s+\d{1,2}:\d{2})?$/i.test(s)) return true;
  if (/^\d{4}[/年-]\d{1,2}[/月-]\d{1,2}日?$/.test(s)) return true;
  if (/^\d{1,2}月\d{1,2}日$/.test(s)) return true;
  if (/^\d{1,2}[/-]\d{1,2}$/.test(s)) return true;
  if (/^(交易成功|有新交易评价|已发货|待发货|待付款|等待买家付款|交易关闭|退款成功|退款中|已退款|已读|未读)$/i.test(s)) return true;
  return false;
}

export function observe(root, cb, options = { childList: true, subtree: true }) {
  if (!root) return null;
  const obs = new MutationObserver(cb);
  obs.observe(root, options);
  return obs;
}


export function isLikelyVisible(el) {
  if (!el) return false;
  if (el.offsetParent === null && getComputedStyle(el).position !== 'fixed') return false;
  const rect = el.getBoundingClientRect();
  if (rect.width === 0 || rect.height === 0) return false;
  return true;
}

export function findAnyMessageInput() {
  const all = (sel) => {
    try { return Array.from(document.querySelectorAll(sel)); }
    catch (_) { return []; }
  };
  const candidates = [];
  const vh = window.innerHeight || 800;

  const EXCLUDE_KEYWORDS = /comment|Comment|editor-kit|editorContainer|searchInput|searchBar|searchBox|SearchInput/i;

  const hasExcludedAncestor = (el) => {
    let cur = el;
    let depth = 0;
    while (cur && depth < 6) {
      const cls = (cur.className && typeof cur.className === 'string') ? cur.className : '';
      if (EXCLUDE_KEYWORDS.test(cls)) return true;
      cur = cur.parentElement;
      depth += 1;
    }
    return false;
  };

  const score = (el) => {
    if (!isLikelyVisible(el)) return -1;
    if (hasExcludedAncestor(el)) return -1; 
    const r = el.getBoundingClientRect();
    if (r.width < 20 || r.height < 10) return -1;
    if (el.tagName === 'TEXTAREA' && r.width < 60) return -1;
    const lowerHalfBonus = r.top > vh * 0.4 ? 2 : 0;
    return lowerHalfBonus;
  };

  const push = (el, base) => {
    const s = score(el);
    if (s < 0) return;
    candidates.push({ el, score: base + s });
  };

  for (const el of all('div[contenteditable="true"], div[contenteditable=""], [contenteditable="true"], [contenteditable=""]')) {
    push(el, 10);
  }
  for (const el of all('[role="textbox"]')) {
    push(el, 8);
  }
  for (const el of all('textarea')) {
    const ph = (el.getAttribute('placeholder') || '').toLowerCase();
    const aria = (el.getAttribute('aria-label') || '').toLowerCase();
    if (/消息|留言|回复|reply|message|input|comment|chat|say|send|content/.test(ph + ' ' + aria)) {
      push(el, 7);
    }
  }
  for (const sel of [
    '[data-e2e*="message-input"]',
    '[data-e2e*="chat-input"]',
    '[data-e2e*="input"]',
    '[data-e2e*="editor"]',
  ]) {
    for (const el of all(sel)) push(el, 6);
  }
  for (const sel of [
    '[data-testid*="message"]',
    '[data-testid*="input"]',
    '[data-testid*="editor"]',
  ]) {
    for (const el of all(sel)) push(el, 5);
  }
  for (const el of all('[aria-label]')) {
    const aria = (el.getAttribute('aria-label') || '');
    if (/消息|留言|回复|send a message|type a message|new message/.test(aria.toLowerCase() + ' ' + aria)) {
      push(el, 4);
    }
  }

  if (!candidates.length) return null;
  candidates.sort((a, b) => {
    if (b.score !== a.score) return b.score - a.score;
    const ar = a.el.getBoundingClientRect();
    const br = b.el.getBoundingClientRect();
    return (br.width * br.height) - (ar.width * ar.height);
  });
  return candidates[0].el;
}

export function looksLikeMessagePage() {
  try {
    const url = (location.href || '').toLowerCase();

    const EXCLUDE_URL_PATTERNS = [
      /\/jingxuan\b/i,           
      /\/discover\b/i,           
      /\/explore\b/i,            
      /\/search\b/i,             
      /\/hot\b/i,                
      /\/follow\b/i,             
      /\/recommend\b/i,          
      /\/feed\b/i,               
      /\/trending\b/i,           
      /\/user\/[^/?#]+/,         
      /\/video\/\d+/,            
      /\/note\//,                
      /\/explore\?/,             
    ];
    for (const re of EXCLUDE_URL_PATTERNS) {
      if (re.test(url)) return false;
    }

    if (/\/(messages?|chats?|msg|direct|im|inbox|conversation|private|dm)(\/|\?|$|#)/.test(url)) return true;
    if (/[?&](conversation_id|message_id|session_id|chat_id|user_id)=/.test(url)) return true;
    if (/\/messages\/@?[\w.]+/.test(url)) return true;            
    if (/\/im\b/.test(url)) return true;                          
    if (/\/im\/chat\b/.test(url)) return true;                    

    const hasMessageList = !!document.querySelector(
      '[class*="MessageList"], [class*="message-list"], [class*="messageList"], ' +
      '[class*="MessageContainer"], [class*="message-container"]'
    );
    const hasChatContainer = !!document.querySelector(
      '[class*="ChatWindow"], [class*="chat-window"], [class*="chatWindow"], ' +
      '[class*="ImChat"], [class*="im-chat"], [class*="IMChat"]'
    );
    if (hasMessageList && hasChatContainer) return true;

    const hasChatItems = document.querySelectorAll(
      '[data-e2e*="chat-item"], [data-e2e*="message-item"]'
    ).length >= 2;
    if (hasChatItems) return true;

    return false;
  } catch (_) {
    return false;
  }
}
