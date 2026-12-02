
import { SECURITY } from './constants.js';

const HTML_ESCAPE_MAP = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
  '/': '&#x2F;',
  '`': '&#x60;',
  '=': '&#x3D;',
};

export function escapeHTML(s) {
  if (s == null) return '';
  return String(s).replace(/[&<>"'`=/]/g, (ch) => HTML_ESCAPE_MAP[ch] || ch);
}

export const MAX_BODY_BYTES = SECURITY.maxReplyContentBytes;

export function sanitizeForDisplay(text, maxBytes = MAX_BODY_BYTES) {
  if (text == null) return '';
  // eslint-disable-next-line no-control-regex
  const clean = String(text).replace(/[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F]/g, '');
  const budget = Number.isFinite(maxBytes) ? Math.max(0, Math.floor(maxBytes)) : 0;
  let bytes = 0;
  let result = '';
  for (const char of clean) {
    const point = char.codePointAt(0);
    const width = point <= 0x7f ? 1 : point <= 0x7ff ? 2 : point <= 0xffff ? 3 : 4;
    if (bytes + width > budget) break;
    result += point >= 0xd800 && point <= 0xdfff ? '\ufffd' : char;
    bytes += width;
  }
  return result;
}

export function stripNonBmpChars(text) {
  if (text == null) return '';
  // eslint-disable-next-line no-control-regex
  return String(text).replace(/[^\u0000-\uFFFF]/gu, '');
}

export function stripMarkdownForDM(text) {
  if (text == null) return '';
  let s = String(text);
  if (!/[*_`~#[\]\n-]/.test(s)) return s;
  s = s.replace(/^```[a-zA-Z0-9]*[ \t]*\r?\n?/gm, '').replace(/```/g, '');
  s = s.replace(/\[([^\]\n]*)\]\(([^)\s]+)\)/g, (_m, text2, url) => {
    const t = String(text2).trim();
    return t === '' || t === url ? url : `${t}（${url}）`;
  });
  s = s.replace(/\*\*([^*\n]+)\*\*/g, '$1');
  s = s.replace(/__([^_\n]+)__/g, '$1');
  s = s.replace(/~~([^~\n]+)~~/g, '$1');
  s = s.replace(/`([^`\n]+)`/g, '$1');
  s = s.replace(/\*([^*\n]+)\*/g, '$1');
  s = s.replace(/^[ \t]{0,3}#{1,6}[ \t]+/gm, '');
  s = s.replace(/^[ \t]{0,3}>[ \t]?/gm, '');
  s = s.replace(/^[ \t]{0,3}-[ \t]+/gm, '· ');
  s = s.replace(/^[ \t]{0,3}\*[ \t]+/gm, '· ');
  return s.replace(/\n+$/, '');
}

export function safeSetContent(node, text) {
  if (!node) return;
  const safe = sanitizeForDisplay(text);
  node.textContent = safe;
  node.dispatchEvent(new Event('input', { bubbles: true }));
}

export function safeSetValue(el, text) {
  if (!el) return;
  const safe = sanitizeForDisplay(text);
  const proto =
    el.tagName === 'TEXTAREA'
      ? window.HTMLTextAreaElement.prototype
      : el.tagName === 'INPUT'
        ? window.HTMLInputElement.prototype
        : null;
  if (proto) {
    const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
    if (setter) setter.call(el, safe);
    else el.value = safe;
  } else {
    el.value = safe;
  }
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
}
