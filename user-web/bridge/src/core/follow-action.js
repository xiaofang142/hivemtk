import { humanDelay } from './humanize.js';
import { throwIfAborted, untilAborted } from './abort.js';
import { prepareSubmission } from './submission.js';

const FOLLOW_ACTIONABLE_TEXTS = Object.freeze([
  '关注', '+ 关注', '+关注', '关注一下', '回关', '加关注',
  'follow', '+ follow', 'follow back', 'follow back?',
]);

const FOLLOW_FOLLOWED_TEXTS = Object.freeze([
  '已关注', '互相关注', '已互相关注', '取消关注', '已添加',
  'following', 'following back', 'friends', 'friend', 'pending', 'requested', 'unfollow',
]);

function normalizeBtnText(el) {
  try { return String(el.textContent || '').trim().toLowerCase(); }
  catch (_) { return ''; }
}

function classifyCandidates(candidates) {
  let action = null;
  let followed = null;
  for (const el of candidates || []) {
    if (!el || !el.offsetParent) continue;
    const text = normalizeBtnText(el);
    if (!action && FOLLOW_ACTIONABLE_TEXTS.includes(text)) action = el;
    if (!followed && FOLLOW_FOLLOWED_TEXTS.includes(text)) followed = el;
    if (action) break;
  }
  return { action, followed };
}

export function createFollowUserHook({ channelKey, channelLabel, findCandidates, clickFn, delayFn, log }) {
  if (typeof findCandidates !== 'function' || typeof clickFn !== 'function') throw new Error('createFollowUserHook: findCandidates/clickFn required');
  const delay = delayFn || (opts => humanDelay('click', opts));
  return async function followUser(opts = {}) {
    throwIfAborted(opts.signal);
    const { action, followed } = classifyCandidates(safeCandidates(findCandidates));
    if (!action) {
      if (followed) {
        await prepareSubmission(null, opts);
        return { ok: true, skipped: 'already_followed', via: 'follow_user' };
      }
      return { ok: false, error: 'follow_button_not_found', via: 'follow_user' };
    }
    await untilAborted(delay({ channel: channelKey, signal: opts.signal }), opts.signal);
    await prepareSubmission(null, opts);
    const current = classifyCandidates(safeCandidates(findCandidates));
    if (current.action !== action || !FOLLOW_ACTIONABLE_TEXTS.includes(normalizeBtnText(action))) {
      return { ok: false, error: 'follow_button_changed', via: 'follow_user' };
    }
    try { clickFn(action); }
    catch (error) {
      log.warn(`[${channelLabel}] followUser: 点击异常`, error?.message);
      return { ok: false, error: 'click_error', unknown: true, via: 'follow_user' };
    }
    log.info(`[${channelLabel}] followUser: 已模拟点击关注按钮`);
    return { ok: true, via: 'follow_user' };
  };
}

function safeCandidates(fn) {
  try { const out = fn(); return Array.isArray(out) ? out : []; }
  catch (_) { return []; }
}
