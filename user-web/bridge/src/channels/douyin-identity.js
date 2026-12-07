// MAIN/ISOLATED 共用的数据接口；页面可篡改这些标记，不能作为身份授权。
// 2026-11-26 抖音私信面板改版：会话行从 [data-e2e="conversation-item"] 变成
// .semi-list-item-body-main，气泡从 .MessageItemTextcontainer 变成 .box-item-message-*。
// 旧选择器仍在（兼容老页面），新增候选保证真机新面板也能打上证据属性。
const ROW = '[data-e2e="conversation-item"], .semi-list-item-body-main, [class*="conversation-item" i]';
const MESSAGE = '.MessageItemTextcontainer, .box-item-message-r0L2l6, .box-item-W0TV01, div[data-e2e="msg-item-content"]';
const PEER = 'data-hivebridge-peer-id';
const DIRECTION = 'data-hivebridge-direction';
const CONVERSATION = 'data-hivebridge-message-conversation';
const STALE = 'data-hivebridge-message-stale';
const REFRESH = 'hivebridge:douyin-identity-refresh';
const MESSAGE_REFRESH = 'hivebridge:douyin-message-refresh';
const STOP = 'hivebridge:douyin-identity-stop';
const messageBindings = new WeakMap();

function validPeer(value) {
  return typeof value === 'string' && /^MS4w[A-Za-z0-9_-]{12,96}$/.test(value) ? value : '';
}

// 新版面板拿不到 sec_uid 时，以「规范化昵称」作会话标识（conv:<name>）。
// 它不是身份授权，只用于本页会话归属判定；服务端仍按 identify_code + 账号绑定授权。
function validLoosePeer(value) {
  if (validPeer(value)) return value;
  return typeof value === 'string' && /^conv:.{1,120}$/.test(value) ? value : '';
}

// 仅访问白名单自有数据字段，绝不调用React对象上的getter或业务方法。
function ownValue(object, key) {
  if (!object || typeof object !== 'object') return undefined;
  const descriptor = Object.getOwnPropertyDescriptor(object, key);
  return descriptor && Object.prototype.hasOwnProperty.call(descriptor, 'value') ? descriptor.value : undefined;
}

function reactEntity(element, property) {
  for (let node = element, depth = 0; node && depth < 4; node = node.parentElement, depth += 1) {
    const key = Object.getOwnPropertyNames(node).find((name) => name.startsWith('__reactFiber$'));
    let fiber = key ? ownValue(node, key) : null;
    for (let i = 0; fiber && i < 8; i += 1, fiber = ownValue(fiber, 'return')) {
      const props = ownValue(fiber, 'memoizedProps');
      const data = ownValue(props, property);
      if (!data) continue;
      // 最近的对应实体优先，不能从更远处混入其他会话/消息。
      return data;
    }
  }
  return null;
}

function reactValues(element, property, fieldNames) {
  const data = reactEntity(element, property);
  return fieldNames.map((field) => ownValue(data, field)).filter((value) => value !== undefined);
}

function setEvidence(element, name, value) {
  if (!element) return;
  if (!value) element.removeAttribute(name);
  else if (element.getAttribute(name) !== value) element.setAttribute(name, value);
}

function isActiveRow(row) {
  try {
    const li = row.closest && row.closest('li, [role="listitem"]');
    if (li && (li.classList.contains('active-BApUO3') || li.getAttribute('aria-selected') === 'true')) return true;
  } catch (_) {  }
  return row.getAttribute('aria-selected') === 'true'
    || row.classList.contains('conversationConversationItemcurConversation')
    || String(row.className || '').includes('curConversation');
}

// 会话行昵称 → conv:<name>。只读元素自身的可见文本属性，不触碰正文/网页 DOM 以外的能力。
// peerNameFromRow：会话行没有稳定 secUid 时的兜底标识。
//
// 真机取证（2026-12-07）：群聊行没有 toParticipantSecUserId，走本兜底会抓到
// 整行 innerText 的第一行——而群聊行首行是「Hivemtk 17分钟前」，时间文本被
// 拼进会话 ID（`conv:Hivemtk 17分钟前`）。这个 ID 随时间变化，同一群每次刷新
// 都不一样：上行会把同一群的每条消息算成不同会话，下行按它找不到目标会话。
//
// 修正：先剥掉末尾的时间/在线状态片段，再取名称；无可剥片段时用群图标 URL
// 的稳定段作为群标识（群图标走独立资源域，与群名解耦）。
function peerNameFromRow(row) {
  const nameEl = row.querySelector && row.querySelector(
    '.item-header-name-eukBdz, [class*="header-name" i], [class*="nickname" i], [class*="name" i], [class*="title" i]'
  );
  // 只读名称元素的可见文本，绝不读整行：整行会带出消息正文（安全测试口径）。
  // innerText 依赖布局，非渲染环境返回 undefined；此时用 title/aria-label 等
  // 结构化属性兜底，仍不触碰正文。
  const readNameText = (el) => {
    if (!el) return '';
    const inner = typeof el.innerText === 'string' ? el.innerText : '';
    if (inner.trim()) return inner;
    const attrs = ['aria-label', 'title', 'data-name'];
    for (const attr of attrs) {
      const value = el.getAttribute && el.getAttribute(attr);
      if (value && value.trim()) return value;
    }
    return '';
  };
  const raw = readNameText(nameEl);
  const name = stripConversationSuffix(String(raw || '').replace(/\s+/g, ' ').trim());
  if (name) return validLoosePeer('conv:' + name.slice(0, 80));
  const avatarId = groupAvatarIdentity(row);
  return avatarId ? validLoosePeer('conv-avatar:' + avatarId) : '';
}

// stripConversationSuffix 去掉会话行名称尾部的相对时间与在线状态。
//
// 与 core/dom.js 的 sanitizePeerName 同源规则，但本文件运行在 MAIN world 读器里、
// 不能依赖 DOM 模块（安全边界：只读自有 data-* 属性，不碰业务方法）。因此这里保留
// 一份最小实现，覆盖真机实际出现的后缀形态：
//   「Hivemtk 09:53」「Hivemtk 17分钟前」「说缘 昨天」「好吃嘴辰辰 周二 今天在线」
//   「做点吃的也不是很难啊 昨天 22:08」「Tutui 2小时内在线」
// 全部剥净则返回空串，由调用方放弃该标识（宁可用群图标指纹，也不用会变的时间）。
const CONV_SUFFIX_RE = /(\s+(刚刚|\d+\s*(分钟|小时|天)前|昨天|今天|前天|周[一二三四五六日]|\d{1,2}月\d{1,2}日|\d{1,2}:\d{2}|\d+\s*分钟内在线|\d+\s*小时内在线|今天在线|昨天在线|当前在线))+$/;
const TIME_ONLY_RE = /^(刚刚|\d+\s*(分钟|小时|天)前|\d{1,2}:\d{2}|昨天|今天|前天|\d{1,2}月\d{1,2}日)$/;
function stripConversationSuffix(text) {
  let out = String(text || '').trim();
  for (let i = 0; i < 4; i++) {
    const next = out.replace(CONV_SUFFIX_RE, '').trim();
    if (next === out) break;
    out = next;
  }
  // 剥完只剩时间/状态本身：这不是名称，不能当会话标识（否则同一群每刻一个 ID）。
  return TIME_ONLY_RE.test(out) ? '' : out;
}

// groupAvatarIdentity 取群图标 URL 的稳定身份段。
// 群图标走 `msg-img.xhscdn.com/im-avatar/` 或抖音 `aweme-avatar/` 之外的 IM 资源，
// 与群名解耦，改名不失效。
function groupAvatarIdentity(row) {
  try {
    const img = row.querySelector('img[src]');
    const src = img ? (img.getAttribute('src') || '') : '';
    const marker = src.includes('/im-avatar/') ? '/im-avatar/' : (src.includes('/aweme-avatar/') ? '/aweme-avatar/' : '');
    if (!marker) return '';
    const tail = src.split(marker)[1] || '';
    const id = tail.split('~')[0].split('?')[0].replace(/\.\w+$/, '');
    return id.length >= 8 ? id : '';
  } catch (_) {
    return '';
  }
}

function refreshRows(root) {
  const rows = [...root.querySelectorAll(ROW)].slice(0, 500);
  for (const row of rows) {
    const values = reactValues(row, 'conversation', [
      'toParticipantSecUserId', '_toParticipantSecUserId', 'secUid', 'sec_uid',
    ]);
    const peers = values.map(validPeer).filter(Boolean);
    let id = '';
    if (peers.length && peers.every((peer) => peer === peers[0])) id = peers[0];
    else if (!values.length) id = peerNameFromRow(row);
    setEvidence(row, PEER, id);
    // 新版可点节点是外层 li；把同一身份证据挂上去，供 getConversationId() 读取活动会话。
    const li = row.closest && row.closest('li, [role="listitem"]');
    if (li) setEvidence(li, PEER, id);
  }
  const active = rows.filter(isActiveRow);
  return active.length === 1 ? readDouyinPeerIdentityLoose(active[0]) : '';
}

// 方向判据的权威来源是布局，不是 React 的 isMyMessage。
// 2026-12-07 真机校准（www.douyin.com 私信，账号 Hivemtk）：同一会话内客户的
// 「我在成都如何联系你」「回复问题」「内容太多了，简短一点」与自己的消息，
// isMyMessage 全部为 true；仅凭该字段无法区分，旧实现因此把客户消息判成 self，
// 服务端入库为 outbound，客户再发同一句就被回环中间件吞掉（表现为永远不回复）。
//
// 真机可用的证据只有两类，且方向不同：
//   - 指向 self：.MessageItemTextisFromMe（文本节点）、.MessageBoxContentcolumnBox.isFromMe、
//     .messageMessageBoxisFromMe（容器），任一命中即为自己。
//   - 指向 customer：所在行 flexDirection=row（自己那行恒为 row-reverse）。
// 「没有 self 类」不能当作 customer 证据——平台在多种结构下根本不标注该侧，
// 把缺失当证据会把客户消息判成自己。
function readSelfClassEvidence(item) {
  if (hasClass(item, 'MessageItemTextisFromMe')) return true;
  const column = closestByClass(item, 'MessageBoxContentcolumnBox');
  if (column && hasClass(column, 'isFromMe')) return true;
  const messageBox = closestByClass(item, 'messageMessageBox');
  return !!(messageBox && hasClass(messageBox, 'isFromMe'));
}

function readRowLayoutDirection(item) {
  const row = closestByClass(item, 'MessageBoxContentrowBox');
  if (!row || typeof getComputedStyle !== 'function') return '';
  try {
    const flexDirection = getComputedStyle(row).flexDirection;
    if (flexDirection === 'row-reverse') return 'self';
    if (flexDirection === 'row') return 'customer';
  } catch (_) {  }
  return '';
}

function readLayoutDirection(item) {
  const selfClass = readSelfClassEvidence(item);
  const layoutDirection = readRowLayoutDirection(item);
  if (selfClass && layoutDirection === 'customer') return 'unknown';
  if (selfClass) return 'self';
  return layoutDirection;
}

function hasClass(element, name) {
  try {
    return !!element && !!element.classList && element.classList.contains(name);
  } catch (_) {
    return false;
  }
}

function closestByClass(element, fragment) {
  for (let node = element; node && node.classList !== undefined; node = node.parentElement) {
    try {
      for (const name of node.classList) {
        if (name.includes(fragment)) return node;
      }
    } catch (_) {  }
  }
  return null;
}

function refreshMessage(item, current) {
  const entity = reactEntity(item, 'message');
  const value = ownValue(entity, 'isMyMessage');
  const previous = messageBindings.get(item);
  // 活动行先改变而旧气泡尚未替换时，不能把旧实体绑定到新客户。
  const stale = previous && previous.conversation !== current && previous.entity === (entity || item);
  if (current && !stale) messageBindings.set(item, { conversation: current, entity: entity || item });
  // isMyMessage 只在明确取到 false 时补充客户判定：真机实测它对客户消息也返回 true，
  // 因此 true 不可作为 self 证据，否则会把客户消息当自己发出去。
  let direction = readLayoutDirection(item);
  if (!direction && value === false) direction = 'customer';
  setEvidence(item, DIRECTION, current && !stale && direction !== 'unknown' ? direction : '');
  // 会话证据与方向证据分开：方向不确定时仍要证明气泡属于当前会话，
  // readDouyinDirection 才能安全地用 isFromMe 容器类补 self。
  setEvidence(item, CONVERSATION, current && !stale ? current : '');
  setEvidence(item, STALE, current && stale ? current : '');
}

export function refreshDouyinIdentity(root = document) {
  const current = refreshRows(root);
  for (const item of [...root.querySelectorAll(MESSAGE)].slice(0, 1000)) {
    refreshMessage(item, current);
  }
}

// 严格口径：只接受真实 sec_uid（供既有安全测试与外部调用使用）。
export function readDouyinPeerIdentity(row) {
  return validPeer(row?.getAttribute(PEER));
}

// 宽松口径：新版面板无 sec_uid 时接受 conv:<昵称>，仅作当前页会话归属。
export function readDouyinPeerIdentityLoose(row) {
  return validLoosePeer(row?.getAttribute(PEER));
}

export function readDouyinDirection(item, conversationId) {
  const element = item?.matches(MESSAGE) ? item : item?.querySelector(MESSAGE) || item?.closest(MESSAGE);
  if (!validLoosePeer(conversationId)) return 'unknown';
  if (!element || element.getAttribute(CONVERSATION) !== conversationId) return 'unknown';
  const direction = element.getAttribute(DIRECTION);
  if (direction === 'customer') return 'customer';
  // 「我的」气泡只认元素自身的 isFromMe 类。祖先类可能落在会话容器上，
  // 曾把客户气泡误判成 self 并回灌 outbox；宁可 unknown 也不误判。
  try {
    if (element.classList?.contains('MessageItemTextisFromMe')) return 'self';
  } catch (_) {  }
  return direction === 'self' ? 'self' : 'unknown';
}

export function requestDouyinIdentityRefresh(root = document) {
  root.dispatchEvent(new Event(REFRESH));
}

export function requestDouyinMessageRefresh(item) {
  const element = item?.matches(MESSAGE) ? item : item?.querySelector(MESSAGE) || item?.closest(MESSAGE);
  element?.dispatchEvent(new Event(MESSAGE_REFRESH, { bubbles: true }));
}

export function isDouyinMessageStale(item, conversationId) {
  const element = item?.matches(MESSAGE) ? item : item?.querySelector(MESSAGE) || item?.closest(MESSAGE);
  return !!validLoosePeer(conversationId) && element?.getAttribute(STALE) === conversationId;
}

export function installDouyinIdentityReader(root = document) {
  // 重注入只保留一个读器；固定事件无参数、无执行/网络/凭证能力。
  root.dispatchEvent(new Event(STOP));
  let timer;
  const refresh = () => refreshDouyinIdentity(root);
  const refreshIdentity = () => refreshRows(root);
  const refreshOneMessage = (event) => {
    if (event.target?.matches?.(MESSAGE)) refreshMessage(event.target, refreshRows(root));
  };
  const observer = new MutationObserver(() => {
    if (timer !== undefined) return;
    timer = setTimeout(() => { timer = undefined; refresh(); }, 50);
  });
  const cleanup = () => {
    observer.disconnect();
    clearTimeout(timer);
    root.removeEventListener(REFRESH, refreshIdentity);
    root.removeEventListener(MESSAGE_REFRESH, refreshOneMessage);
    root.removeEventListener(STOP, cleanup);
  };
  root.addEventListener(REFRESH, refreshIdentity);
  root.addEventListener(MESSAGE_REFRESH, refreshOneMessage);
  root.addEventListener(STOP, cleanup);
  if (root.documentElement) observer.observe(root.documentElement, { childList: true, subtree: true, attributes: true, attributeFilter: ['class', 'aria-selected'] });
  refresh();
  return cleanup;
}
