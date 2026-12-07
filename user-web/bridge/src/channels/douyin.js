import { BaseAdapter } from '../core/channel-adapter.js';
import { CHANNELS, SENDER } from '../core/types.js';
import { qs, qsa, cleanText, enhancedClick, fillContentEditableHumanized, createLogger, findAnyMessageInput, looksLikeMessagePage, sanitizePeerName, absoluteMediaUrl, avatarImgUrl, extractVoiceSrc, extractEmojiSrc } from '../core/dom.js';
import { humanDelay } from '../core/humanize.js';
import { assertSubmissionActive, prepareSubmission } from '../core/submission.js';
import { makeSendMediaHook } from '../core/media-inject.js';
import { SelectorEngine } from '../core/selector-engine.js';
import { mergeSelectors, customConversationListSelectors } from '../core/selector-ai.js';
import { FRONTEND_DEFAULT_SENDER_TYPE } from '../core/fallback.js';
import { buildMentionSignal, resolveMentionAliases } from '../core/mention-signal.js';
import { readDouyinPeerIdentityLoose, readDouyinDirection, requestDouyinIdentityRefresh, requestDouyinMessageRefresh, isDouyinMessageStale } from './douyin-identity.js';
// M-6 新用户（非关注好友）识别：系统文案命中打标（随消息 extra 上报，不改 system 归类）
import { applyFollowSignal, followSignalFromSystemText } from '../core/follow-signal.js';
// M-6 followUser 渠道 hook 工厂（真机未校准，fixture 口径；默认开关关）
import { createFollowUserHook } from '../core/follow-action.js';

const log = createLogger('douyin', CHANNELS.DOUYIN);

// 可见性判定：真机新版私信面板用 fixed 定位，offsetParent 为 null，
// 必须用 getClientRects；jsdom 夹具里 getClientRects 恒空，回退 offsetParent。
function isVisibleElement(el) {
  if (!el) return false;
  try {
    if (typeof el.getClientRects === 'function' && el.getClientRects().length > 0) return true;
  } catch (_) {  }
  return el.offsetParent !== null;
}

// 合并选择器：用户配置优先（chrome.storage），SEL 默认兜底。
// UI 选择器配置面板修改后，mergeSelectors 自动优先使用用户配置值。
function mergedSelectors() {
  const fb = {
    itemSelectors: SEL.MSG_ITEM.split(',').map((s) => s.trim()).filter(Boolean),
    listSelectors: SEL.MSG_LIST.split(',').map((s) => s.trim()).filter(Boolean),
    textSelectors: SEL.TEXT.split(',').map((s) => s.trim()).filter(Boolean),
    inputSelectors: SEL.INPUT.split(',').map((s) => s.trim()).filter(Boolean),
    sendSelectors: SEL.SEND.split(',').map((s) => s.trim()).filter(Boolean),
  };
  return mergeSelectors(CHANNELS.DOUYIN, fb);
}

// —— 选择器定义（2026-08 验证可用）——
// 每个字段的候选按优先级排列。⚠️ [class*="..."] 均带 i 标志（大小写不敏感），
// 因为平台常用 CSS module 大写类名（如 Unread / ConversationItem 等）。
// 平台改版导致选择器失效时，通过 UI 配置面板覆盖对应字段即可，无需修改代码。
export const SEL = {
  CHAT_LIST: '#island_b69f5, [data-e2e="conversation-list"], .semi-list-items, .ReactVirtualized__Grid.ReactVirtualized__List',
  MSG_LIST: '[class*="messageList" i], [data-e2e="chat-msg-list"], [class*="chat-content" i], .box-content-qyCVPY',
  MSG_ITEM: '.MessageItemTextcontainer, div[data-e2e="msg-item-content"], .box-item-message-r0L2l6, .box-item-W0TV01, [class*="chatMessageItemSelf" i], [class*="chatMessageItemOther" i], [class*="messageMessageItem" i], [class*="chatMessageItem" i], [class*="msg-content" i]',
  TEXT: '.MessageItemTextcontainer p, [data-e2e="msg-item-content"], pre.text-item-message-zUNhSB, [class*="text-item-message" i], [class*="msg-content" i]',
  INPUT: 'div.messageEditorinputArea.editor-kit-container, div[contenteditable="true"][role="textbox"], .chat-input-nSWBco',
  SEND: '[class*="e2e-send-msg-btn" i], button[aria-label*="发送"], button.chat-btn',
  MSG_TYPE: '[data-msg-type], [data-message-type]',
  CARD: '[class*="card-container" i], [class*="goods-card" i]',
  CONV_ITEM: '[data-e2e="conversation-item"], .semi-list-item-body-main, [class*="conversation-item" i], [class*="conv-item" i]',
  SYSTEM: '[class*="system-msg" i], [class*="notice" i], [class*="divider" i], [class*="time-stamp" i], [class*="recalled" i]',
  PEER_NAME: '[data-e2e="chat-header-title"], [class*="chat-header" i] [class*="title" i], .item-header-name-eukBdz',
  UNREAD: '[class*="unread" i], [class*="red-dot" i], [data-unread="1"]',
  EDITOR: 'div.messageEditorinputArea.editor-kit-container, div[contenteditable="true"][role="textbox"], .chat-input-nSWBco',
};

// 抖音输入框（strict）：优先用户配置选择器 → SEL 默认
function strictEditorBox() {
  const m = mergedSelectors();
  for (const sel of m.inputSelectors) {
    try {
      const el = qs(sel);
      if (el) return el;
    } catch (_) {  }
  }
  return qs(SEL.INPUT) || qs(SEL.EDITOR);
}

// 抖音输入框：优先真实 editor，再通用扫描容错
function editorBox() {
  let box = strictEditorBox();
  if (!box) {
    const boxes = qsa('div[contenteditable="true"]').filter((b) => b.offsetParent !== null);
    box = boxes[boxes.length - 1] || null;
  }
  return box;
}

// 抖音输入框（容错版）：先 strict editor，再 findAnyMessageInput 通用扫描
function findInputEl() {
  return editorBox() || findAnyMessageInput();
}

// 抖音发送按钮：优先用户配置选择器 → SEL 默认 → 红色路径兜底
function getRealSendButton() {
  const m = mergedSelectors();
  for (const sel of m.sendSelectors) {
    try {
      const el = qs(sel);
      if (el) {
        if (el.tagName === 'SVG') return el.closest('button, [role="button"], div, span') || el;
        return el;
      }
    } catch (_) {  }
  }
  const btn = qs('[class*="e2e-send-msg-btn"]');
  if (btn) {
    if (btn.tagName === 'SVG') {
      return btn.closest('button, [role="button"], div, span') || btn;
    }
    return btn;
  }
  const redPaths = qsa('path').filter((p) => (p.getAttribute('fill') || '').toUpperCase() === '#FE2C55');
  for (const path of redPaths) {
    const clickable = path.closest('button, div, span, svg');
    if (clickable && clickable.offsetParent !== null) return clickable;
  }
  return qs('[class*="send"], [aria-label*="发送"]') || null;
}

// 最近的可滚动祖先（用于定位消息线程容器 / 对齐判定容器）
function closestScrollable(el) {
  let cur = el;
  while (cur && cur !== document.body) {
    const style = getComputedStyle(cur);
    const scrollable = style.overflowY === 'auto' || style.overflowY === 'scroll' || cur.scrollHeight > cur.clientHeight + 50;
    if (scrollable) return cur;
    cur = cur.parentElement;
  }
  return null;
}


// 当前登录的抖音账号 id。
// 多层兜底（2026-11-13 重排优先级，真机实证）：
//   0) window.SSR_RENDER_DATA.app.user.info.secUid —— **当前登录用户**，最高优先级；
//   1) 左导航/header 「我的」链接；
//   2) 全页 /user/ 链接；
//   3) 会话列表项 /user/ 链接（**指向对端用户**，仅作末位兜底）；
//   4) chrome.storage 缓存；最后空串（fail-loud，不造占位账号行）。
// 重排依据（P2-6 升级为「账号身份错误」）：/chat 页零「我的」/header 个人链接，旧口径把
// 会话项链接当头号候选，而会话项链接指向**对端**用户 → 首个候选即污染缓存。真机实证：
//   localStorage hivebridge:account:douyin=MS4wLjABAAAABBUWE3vvGspw8V3XnrK33HwpFUOgq5Ay33HSYfunpW4
//   与现网 window.SSR_RENDER_DATA.app.user.info.secUid=MS4wLjABAAAAizL-ZXZsdIxqxP65DyHdUJnw7j7ogvrnFTJA8yhlKP-...
//   完全不同，且该陈旧值在全页 HTML 与全部 window 对象路径零出现（只在 localStorage 自身）
//   → 缓存已被对端 secUid 污染，上行账号身份错。
function getAccountId() {
  // 0) SSR_RENDER_DATA 当前登录用户（真机实证 /chat 页存在，secUid 形如 MS4wLjABAAAA…）
  try {
    const ssr = typeof window !== 'undefined' ? window.SSR_RENDER_DATA : null;
    const info = ssr && ssr.app && ssr.app.user && ssr.app.user.info;
    const secUid = info && (info.secUid || info.sec_uid);
    if (secUid && /^MS4wLjABAAAA/.test(String(secUid))) {
      const v = String(secUid).trim();
      try { localStorage.setItem(`hivebridge:account:${CHANNELS.DOUYIN}`, v); } catch (_) {  }
      return v;
    }
  } catch (_) {  }
  const candidates = [];
  // 1) 左导航/header 「我的」链接
  const self = qs('aside a[href*="/user/"], header a[href*="/user/"]') || qs('a[href*="/user/"]');
  if (self) {
    const m = self.getAttribute('href')?.match(/\/user\/([^/?#]+)/);
    if (m && m[1] && m[1] !== 'self') candidates.push(m[1]);
  }
  // 2) 全页 /user/ 链接
  qsa('a[href*="/user/"]').forEach((a) => {
    const m = a.getAttribute('href')?.match(/\/user\/([^/?#]+)/);
    if (m && m[1] && m[1] !== 'self') candidates.push(m[1]);
  });
  // 3) 会话列表项里的用户链接（降级为末位：链接指向**对端**用户，见文件头注释）
  //    注意：SEL.CHAT_LIST 含逗号，直接拼接后代选择器只有最后一项生效——
  //    故拆成独立候选逐项 query（避免 /chat 页漏取账号）。
  const convLinkSelectors = [
    '#island_b69f5 a[href*="/user/"]',
    '[data-e2e="conversation-list"] a[href*="/user/"]',
    '[class*="conversation-list"] a[href*="/user/"]',
    '[class*="ConversationList"] a[href*="/user/"]',
    '[class*="conversation-item"] a[href*="/user/"]',
    '[class*="ConversationItem"] a[href*="/user/"]',
  ];
  for (const sel of convLinkSelectors) {
    try {
      qsa(sel).forEach((a) => {
        const m = a.getAttribute('href')?.match(/\/user\/([^/?#]+)/);
        if (m && m[1] && m[1] !== 'self') candidates.push(m[1]);
      });
    } catch (_) {  }
  }
  for (const c of candidates) {
    if (c && c.trim()) {
      try { localStorage.setItem(`hivebridge:account:${CHANNELS.DOUYIN}`, c.trim()); } catch  {  }
      return c.trim();
    }
  }
  try {
    const ls = localStorage.getItem(`hivebridge:account:${CHANNELS.DOUYIN}`);
    if (ls) return ls;
  } catch  {  }
  // 2026-08-17 治本：DOM 兜底失败时返回空串（不返回 douyin-unknown 占位值）。
  // types.js buildMessage 在 account_id 为空时 delete 该字段，后端层0 改用
  // (platform+sender_name+content) 三元组命中 outbound，避免占位值污染入库链路。
  // 口径注记（2026-11-12）：空串在服务端会命中 ingest/outbox 的「account_id required」
  // 400（fail-loud：宁可丢这条也不造占位账号行）；weibo/bilibili 走的是另一种有意
  // 取舍（稳定占位保传输链路），双方注释互相引用，改动任一口径需同步评估另一侧。
  return '';
}

// —— 非文字消息提取（问题 3）——
// 抖音气泡可能含图片 / 视频 / 语音 / 表情 / 链接。统一归为 msg_type：
//   text | image | voice | video | emoji | link | recall | system
// 文本优先；含 <img>/视频则记为 image/video（content 留可读描述或 media_url）。
//
// 防拼接重复保护（2026-08-17 回环止血）：
//   cleanText(item) 在 item 粒度过大（SelectorEngine 返回线程容器而非单气泡）时，
//   会把整个会话线程的所有气泡文本拼成一整条，导致同一句子重复 N 次 →
//   dedupKey 每次不同（重复次数随会话增长）→ 绕过前端去重 + 后端 self-echo →
//   AI 收到超长重复消息再生成新回复 → DOM 新增气泡 → 下次拼接更多 → 无限回环。
//   修复1：按句切分，保留每种句子的首次出现。
//   修复2（2026-08-17 深查）：DOM 把同一段无标点块（如 CSS/JS 注入代码）抓取两次
//   拼接成 inbound → content 长度翻倍但无句号分隔 → 修复1 切不动 →
//   后端 self-echo 精确匹配 content = ? 失败 → AI 回环。增加"前半==后半"折叠。
function dedupeRepeatedText(raw) {
  if (!raw) return '';
  const parts = raw.split(/(?<=[。！？!?\n])\s*/).map((s) => s.trim()).filter(Boolean);
  let text;
  if (parts.length <= 1) {
    text = raw.trim();
  } else {
    const seen = new Set();
    const out = [];
    for (const p of parts) {
      const key = p.replace(/\s+/g, '');
      if (!key || seen.has(key)) continue;
      seen.add(key);
      out.push(p);
    }
    text = out.length ? out.join('') : raw.trim();
  }
  const half = Math.floor(text.length / 2);
  if (half >= 20 && text.slice(0, half) === text.slice(half, half * 2)) {
    return text.slice(0, half);
  }
  // 连接空格错位补口（2026-11-14 二次论证）：双写以空白连接时（生产实证
  // 「蜂桥下行手动L 732783 蜂桥下行手动L 732783」，总长奇数=14+1+14），
  // 上面的对半比较从连接空白起头错位 1 字节必不命中 → 双写原样上行，
  // 服务端自回显精确匹配 content 失败。改用去空白串做对半判定，命中后取
  // 原串前半（即第一份拷贝，天然甩掉连接空白与第二份拷贝）。
  // 启发式风险：真实文本去空白后恰好成对半（如「AABB」型）会被折叠一次——
  // 概率极低且该形态本就是重复语义，与既有「前半==后半」守卫同一取舍。
  const flat = text.replace(/\s+/g, '');
  if (flat.length >= 20 && flat.length % 2 === 0) {
    const fh = flat.length / 2;
    if (flat.slice(0, fh) === flat.slice(fh)) {
      return text.slice(0, half).trimEnd();
    }
  }
  return text;
}

function extractMessageContent(item) {
  const rawText = cleanText(item.querySelector(SEL.TEXT) || item);
  const text = dedupeRepeatedText(rawText);
  if (text && /^(\d{1,2}:\d{2}|(昨天|前天)?\s*\d{1,2}月\d{1,2}日?\s*\d{1,2}:\d{2}|\d{4}-\d{2}-\d{2})$/.test(text)) {
    return { msgType: 'text', mediaUrl: '', text: '' };
  }
  // 头像过滤（2026-11-10 审计 F4，与 xhs/xianyu/tiktok 同口径）：气泡节点里若含
  // 头像 <img>，原 `imgs[0]` 会把头像 URL 当图片消息的 media_url 上报。
  const imgs = Array.from(item.querySelectorAll('img')).filter(
    (img) => !(img.closest && img.closest('[class*="avatar" i], [class*="Avatar" i]'))
  );
  const vids = item.querySelectorAll('video, [class*="video"], [class*="Video"]');
  const audio = item.querySelectorAll('[class*="voice"], [class*="Voice"], [class*="audio"], [class*="Audio"]');
  const emoji = item.querySelectorAll('[class*="emoji"], [class*="Emoji"], [draggable="false"][alt]');
  const links = item.querySelectorAll('a[href*="http"]');
  // 撤回 / 系统消息（如「撤回了一条消息」「你已添加为好友」）
  const sysTxt = text || '';
  if (/撤回了?一条消息|撤回了一条|recalled a message/i.test(sysTxt)) {
    return { msgType: 'recall', mediaUrl: '', text: sysTxt };
  }
  if (/^((你|他|她|对方)?(已?)?(添加|关注|拍了拍|邀请).*|系统|system)/i.test(sysTxt) && !vids.length && !imgs.length) {
    return { msgType: 'system', mediaUrl: '', text: sysTxt };
  }
  let mediaUrl = '';
  let msgType = 'text';
  // 媒体 URL 统一绝对化（2026-11-10 审计 F5）：协议相对 src（//p3-sign…）落库后必须是
  // 可独立解析的完整 URL，不能依赖页面上下文。
  if (vids.length) {
    msgType = 'video';
    mediaUrl = absoluteMediaUrl(vids[0].getAttribute('src') || vids[0].querySelector('video')?.getAttribute('src') || '');
  } else if (imgs.length) {
    msgType = 'image';
    mediaUrl = absoluteMediaUrl(imgs[0].getAttribute('src') || '');
  } else if (audio.length) {
    msgType = 'voice';
    // M-4：语音 URL 尽力提取（audio[src] > 容器 data-src），提取不到保持类型标注。
    //   此前 media_url 恒空 ⇒ 同会话连续语音 dedupKey/event_id 全同，第二条起被
    //   客户端 _hasSent 与服务端 msg_id 幂等双重吞掉（审计 F3 只放了行，没解决键碰撞）。
    mediaUrl = absoluteMediaUrl(extractVoiceSrc(item, audio));
  } else if (emoji.length && !text) {
    msgType = 'emoji';
    // M-4：表情 URL 尽力提取（emoji img/容器 data-src）；imgs 分支优先的口径下
    //   表情 <img> 已归 image，本分支主要覆盖 font-icon/容器形态，提取不到保持类型标注。
    mediaUrl = absoluteMediaUrl(extractEmojiSrc(emoji));
  } else if (links.length && !text) {
    msgType = 'link';
    mediaUrl = absoluteMediaUrl(links[0].getAttribute('href') || '');
  }
  return { msgType, mediaUrl, text };
}

// —— 系统消息识别（漏斗 5 层，与 xianyu 同款；抖音没有专属 class 字段，靠内容模式兜底）——
// 命中任一层即视为系统消息，返回 true。parseMessageItem 优先判定，避免触发 AI 误回复。
const SYSTEM_TEXT_PATTERNS = [
  /你(已)?添加.*为好友/,
  /已添加.*为好友/,
  /撤回了?一条消息/,
  /recalled a message/i,
  /对方正在输入/,
  /typing/i,
  /互相关注/,
  /以下为新消息/,
  /^={3,}$/,
  /^-{3,}$/,
  /对方已开启.*验证/,
  /消息发送失败/,
  /消息已发出.*被对方拒收/,
  /我已收到你的消息/,
  /请等待卖家回复/,
];
function isTimeText(text) {
  if (!text) return false;
  const t = text.trim();
  if (/^\d{1,2}:\d{2}$/.test(t)) return true;
  if (/^(今天|昨天|前天)\s*\d{1,2}:\d{2}$/.test(t)) return true;
  if (/^\d{1,2}月\d{1,2}日(\s+\d{1,2}:\d{2})?$/.test(t)) return true;
  if (/^\d{4}[-/]\d{1,2}[-/]\d{1,2}$/.test(t)) return true;
  if (/^(上午|下午|凌晨)\s*\d{1,2}:\d{2}$/.test(t)) return true;
  return false;
}
function isSystemText(text) {
  if (!text) return false;
  const t = text.trim();
  return SYSTEM_TEXT_PATTERNS.some((re) => re.test(t));
}
function isCenterAligned(el) {
  if (!el) return false;
  try {
    const ta = getComputedStyle(el).textAlign;
    if (ta === 'center' || ta === '-webkit-center') return true;
    const parent = el.parentElement;
    if (parent) {
      const jc = getComputedStyle(parent).justifyContent;
      if (jc === 'center') return true;
    }
  } catch (_) {  }
  return false;
}
function isSystemMessage(item) {
  if (!item) return false;
  if (isCenterAligned(item)) return true;
  try {
    if (item.matches && item.matches(SEL.SYSTEM)) return true;
    if (item.querySelector && item.querySelector(SEL.SYSTEM)) return true;
  } catch (_) {  }
  try {
    if (item.matches && (
      item.matches('[role="status"]') ||
      item.matches('[role="alert"]') ||
      item.matches('[aria-live="polite"]') ||
      item.matches('[aria-live="assertive"]')
    )) return true;
  } catch (_) {  }
  // ④ 内容模式
  const text = cleanText(item);
  if (isTimeText(text) || isSystemText(text)) return true;
  if (text && text.length < 60) {
    const hasAvatar = !!item.querySelector('[class*="avatar" i]');
    const hasBubble = item.matches('.MessageItemTextcontainer') || !!item.querySelector('[class*="bubble" i], [class*="Bubble" i], [class*="msg-content" i], .MessageItemTextcontainer');
    if (!hasAvatar && !hasBubble) return true;
  }
  return false;
}

// —— 聊天对象昵称（发件人 / 对方昵称）——
// 需求③/修复：1v1 私信「一个会话=一条消息」需把对方昵称作为系统客户名称/发件人。
// 从右侧聊天页上方 header 内的标题元素（含对方昵称或群名）抽取文本，多层兜底。
function getPeerName() {
  for (const sel of String(SEL.PEER_NAME || '').split(',').map((s) => s.trim()).filter(Boolean)) {
    try {
      const el = qs(sel);
      if (el) {
        const t = cleanText(el);
        if (t && !/私信|消息|抖音|聊天|会话|contact/i.test(t)) return t;
      }
    } catch (_) {  }
  }
  // 2) 聊天 header 内带 /user/ 链接的可见文字（对方昵称），排除「我」
  const myAccount = getAccountId();
  const headerLinks = qsa('[class*="chat-header"] a[href*="/user/"], [class*="ChatHeader"] a[href*="/user/"]');
  for (const link of headerLinks) {
    const href = link.getAttribute('href') || '';
    const m = href.match(/\/user\/([^/?#]+)/);
    if (!m || !m[1]) continue;
    if (myAccount && m[1] === myAccount) continue; 
    const t = cleanText(link);
    if (t && !/私信|消息|抖音|聊天/i.test(t)) return t;
  }
  // 3) 活动会话列表项里的昵称元素
  let active = qsa(
    '#island_b69f5 [class*="curConversation"], [data-e2e="conversation-list"] [class*="curConversation"], [class*="conversation-list"] [class*="curConversation"], [class*="ConversationList"] [class*="curConversation"], [aria-selected="true"], [class*="curConversation"], .semi-list-item.active-BApUO3'
  ).find(isVisibleElement);
  if (!active) {
    active = qsa('.semi-list-item-body-main').find((el) => {
      const li = el.closest('li');
      return isVisibleElement(el) && li && (li.classList.contains('active-BApUO3') || li.getAttribute('aria-selected') === 'true');
    }) || null;
  }
  if (active) {
    const nameEl = active.querySelector('.item-header-name-eukBdz, .conversationConversationItemtitle') || active.querySelector(
      '[class*="title" i], [class*="Title" i], [class*="name" i], [class*="nickname" i], [class*="Nickname" i]'
    );
    // sanitizePeerName 剥离会话项里的时间戳/状态徽章等易变后缀
    // （2026-08-07 第十一轮修复：避免 "好吃嘴辰辰 12:31" 这种带时间的脏昵称污染会话 id）
    const raw = nameEl ? cleanText(nameEl) : cleanText(active);
    const t = sanitizePeerName(raw);
    if (t && t !== 'self' && !/私信|消息|抖音|聊天/i.test(t)) return t;
  }
  return '';
}

// —— 对方头像（M-2 客户头像链路，2026-11-11）——
// 1v1 私信客户头像 = 「对方」头像，与 getPeerName 同一语义（只抓对方，不区分气泡侧）：
//   ① 聊天 header 头像 img（chat-header 容器内，昵称标题旁）
//   ② 活动会话列表项头像 img（curConversation / aria-selected，候选与 getConversationId 同源）
//   ③ 都取不到 → 空串（提取不到保持为空，不报错；选择器以 fixture 口径实现，真机校准缺口见 M-2 报告）
// 不读消息项内头像：1v1 气泡两侧各有头像（自己/对方），前端不分侧别，抓消息项头像可能
// 抓到自己的头像，与 sender_name 的「对方」语义不一致。
// readBubbleAvatar 取本条气泡真实渲染的头像 URL，作为服务端自他判定的身份指纹。
//
// 真机实测（2026-12-07）抖音气泡头像为 img[src*="aweme-avatar"]，同一侧头像完全
// 一致（账号自身 tos-cn-i-0813c001_o03DS89H2...，对方 tos-cn-avt-0015_1f63eab5...）。
// 注意约四成消息不渲染头像，取不到时返回空串，服务端据此回落名称判据或 unknown。
// 只读本气泡内的头像，不向上借：气泡之间会互相污染身份。
// readBubbleAvatar 取本条气泡真实渲染的头像 URL，作为服务端自他判定的身份指纹。
//
// 真机取证（2026-12-07）：抖音群聊每条消息的发送者头像在消息盒内，
// 同一侧头像完全一致（账号自身 tos-cn-i-0813c001_o03DS89H2...，
// 群成员 tos-cn-avt-0015_1f63eab5...）。约四成单聊消息不渲染头像，取不到返回空。
//
// 选择器必须锚定**外层**消息盒 `messageMessageBoxmessageBox`：
//   `[class*="messageMessageBox"]` 会先命中外层盒内部的 contentBox
//   （messageMessageBoxcontentBox），而单聊的 contentBox 常带 hideAvatar，
//   在其中取 img 会拿到相邻消息的头像 → 身份指错人。
// 群聊里外层盒内的 avatarName 昵称行与头像是成对的，取外层盒才不会串。
function readBubbleAvatar(item) {
  const box = findOuterMessageBox(item);
  if (!box) return '';
  const img = box.querySelector('img[src*="aweme-avatar"]') || box.querySelector('img');
  if (!img) return '';
  const src = img.getAttribute('src') || '';
  return absoluteMediaUrl(src) || src;
}

// findOuterMessageBox 向上找带 `messageMessageBoxmessageBox` 类的外层消息盒。
// 从 item 自身开始逐级比较完整类名，绝不使用 [class*=] 模糊匹配（会命中外层盒里的子盒）。
function findOuterMessageBox(item) {
  for (let node = item; node && node.classList; node = node.parentElement) {
    try {
      if (node.classList.contains('messageMessageBoxmessageBox')) return node;
    } catch (_) {  }
  }
  return null;
}

function getPeerAvatar() {  for (const sel of ['[class*="chat-header" i] img', '[data-e2e="chat-header"] img', '[class*="ChatHeader" i] img']) {
    try {
      const u = avatarImgUrl(qs(sel));
      if (u) return u;
    } catch (_) {  }
  }
  try {
    let active = qsa(
      '#island_b69f5 [class*="curConversation"], [data-e2e="conversation-list"] [class*="curConversation"], [class*="conversation-list"] [class*="curConversation"], [class*="ConversationList"] [class*="curConversation"], [aria-selected="true"], [class*="curConversation"], .semi-list-item.active-BApUO3'
    ).find(isVisibleElement);
    if (!active) {
      active = qsa('.semi-list-item-body-main').find((el) => {
        const li = el.closest('li');
        return isVisibleElement(el) && li && (li.classList.contains('active-BApUO3') || li.getAttribute('aria-selected') === 'true');
      }) || null;
    }
    const u = avatarImgUrl(active && active.querySelector('img'));
    if (u) return u;
  } catch (_) {  }
  return '';
}

// —— 群聊识别（问题 2）——
// 抖音群聊判定。
//
// 真机取证（2026-12-07，账号 Hivemtk）：
//   群聊标题 = 「Hivemtk(3)」——不含「群/家族/同学」等任何关键字，旧实现靠标题
//   关键字必然漏判；且群主发的普通消息「大家好」既无 `@昵称` 前缀也无 `[昵称]`
//   结构，文本兜底同样失效，整条群会话被当成单聊上报。
//
// 可靠的**结构判据**（群聊独有、单聊不存在）：
//   每条消息的 messageMessageBox 内存在 `MessageBoxMessageTitletitleWrapper`
//   （发送者昵称行），群聊还会带 `MessageBoxMessageTitleroleTag`（群主/管理员）。
//   昵称行本身就是群聊的语义特征：单聊里对方身份由会话头承载，气泡上不重复。
//
// 判定顺序：结构判据优先（跨改版稳定）→ 标题关键字 → 文本 @/[昵称] → URL 参数。
function detectGroup(item) {
  let isGroup = false;
  let groupId = '';
  let groupName = '';
  let senderName = '';
  const headerText = getPeerName() || '';
  // 1) 结构判据：本会话消息里出现发送者昵称行。
  try {
    const listRoot = item.closest('[class*="MessageList"], [class*="messageList"]') || document;
    const titleRows = listRoot.querySelectorAll('.MessageBoxMessageTitletitleWrapper');
    if (titleRows.length) {
      isGroup = true;
      const nameEl = titleRows[0].querySelector('.MessageBoxMessageTitleavatarName');
      if (nameEl) senderName = cleanText(nameEl);
    }
  } catch (_) {  }
  // 2) 标题关键字兜底（部分群名确实带「群」字）。
  if (headerText && /群|家族|同学|同事|粉丝|俱乐部|team|group/i.test(headerText)) {
    isGroup = true;
    groupName = headerText;
  }
  // 3) 文本结构兜底：@昵称 前缀 / [群成员昵称]。
  const inner = cleanText(item);
  const atMatch = inner.match(/^@([^\s,，：:]+)[\s,，：:]/);
  const bracketMatch = inner.match(/^\[([^\]]+)\]/);
  if (atMatch || bracketMatch) {
    isGroup = true;
    senderName = (atMatch && atMatch[1]) || (bracketMatch && bracketMatch[1]) || senderName;
  }
  // 4) URL 参数兜底。
  const gid = (location.href.match(/[?&](group|conversation)_id=([^&]+)/) || [])[2];
  if (gid) {
    groupId = gid;
    isGroup = true;
  }
  if (isGroup && !groupName) groupName = headerText;
  return { isGroup, groupId, groupName, senderName };
}

// 当前会话 id：活动会话（深度自检显示活动项含 curConversation class）
function getConversationId() {
  requestDouyinIdentityRefresh();
  // 群聊 URL 优先取 group/conversation_id
  const fromUrl = (location.href.match(/[?&](group|conversation)_id=([^&]+)/) || [])[2];
  if (fromUrl) return fromUrl;
  if (/[?&]conversation_id=/.test(location.href)) {
    return new URLSearchParams(location.search).get('conversation_id');
  }
  const visible = isVisibleElement;
  let active = qsa(
    '#island_b69f5 [class*="curConversation"], [data-e2e="conversation-list"] [class*="curConversation"], [class*="conversation-list"] [class*="curConversation"], [class*="ConversationList"] [class*="curConversation"], [class*="conversation-item"][class*="curConversation"], [class*="ConversationItem"][class*="curConversation"], [aria-selected="true"], [class*="curConversation"], .semi-list-item.active-BApUO3'
  ).find(visible);
  if (!active) {
    // 新版面板：活动标记在外层 li 上，内层 body 才是身份证据载体。
    active = qsa('.semi-list-item-body-main').find((el) => {
      const li = el.closest('li');
      return visible(el) && li && (li.classList.contains('active-BApUO3') || li.getAttribute('aria-selected') === 'true');
    }) || null;
  }
  // ConversationShortID 优先（与后端 webhook conversation_id 格式一致），
  // 避免 URL /chat/<sec_uid> 与列表 /user/<sec_uid> 链接格式不一致导致 openConversation 错配
  const dataConv = active?.getAttribute('data-conversation-id') || active?.getAttribute('data-conv-id') || active?.getAttribute('data-id');
  if (dataConv) return dataConv;
  // /chat/{id} 专用路由路径解析（与小红书对称）：抖音 /chat 也可能带会话 id 路径，
  // 如群聊 /chat/{group_id} 或深链 /chat/{sec_uid}。不解析则返回 null → 守卫拦截全部消息。
  const pathMatch = (location.pathname || '').match(/\/chat\/([^/?#]+)/);
  if (pathMatch && pathMatch[1]) {
    return decodeURIComponent(pathMatch[1]);
  }
  const link = active?.querySelector('a[href*="/user/"]') || qs('[class*="chat-header"] a[href*="/user/"]');
  // 兼容 /user/<数字id> 与 /user/MS4w...（token 形式）；命中后切换会话会重新回填历史
  const m = link?.getAttribute('href')?.match(/\/user\/([^/?#]+)/);
  if (m && m[1]) return m[1];
  // 只读 MAIN 身份读器写入的证据属性；证据缺失时宁可返回 null，
  // 绝不从裸昵称派生会话身份（安全测试与跨会话防串台口径）。
  return readDouyinPeerIdentityLoose(active) || null;
}

// 会话列表项（含联系人昵称）不应被当成消息气泡。
// 命中条件：① 位于会话列表容器内；② 内部含指向 /user/ 的个人主页链接
// （真实私信气泡一般不含这类链接，而会话列表行 / 联系人卡片都含）。
// 旧版缺失此过滤，导致私信列表视图下把联系人昵称当成「聊天内容」无限上行
// （表现：conv:null + 钓点王/小马哥不空军/吴小小 等昵称循环）。
//
// ⚠️ 重要修正（解「几十个只上行 2 个」次因）：原 isListNoise 把「文本命中会话列表」
// 的条目一律丢弃，导致大量历史纯文本消息被误杀。新版仅剔除「会话列表节点」与
// 「含个人主页链接的卡片」，不再因文本命中列表而丢弃真实气泡（气泡内也可能含文本）。
function isConversationListNode(el) {
  return !!(el.closest && el.closest(SEL.CHAT_LIST) && (el.matches('[class*="conversation-item"]') || el.matches('[class*="ConversationItem"]') || el.querySelector('[class*="conversation-item"]')));
}
function hasUserProfileLink(el) {
  // 仅当该节点本身是「联系人卡片」（含头像+昵称+链接）而非消息气泡时才剔除。
  // 消息气泡极少同时含 /user/ 链接且自身就是列表行，故加结构约束避免误删。
  const link = el.querySelector && el.querySelector('a[href*="/user/"]');
  if (!link) return false;
  const isCardLike = !!el.querySelector('[class*="avatar" i]') && !!el.querySelector('[class*="name" i], [class*="Nickname" i], [class*="nickname" i]');
  return isCardLike;
}
// 仅剔除明确的会话列表节点 / 联系人卡片；真实消息气泡一律保留（含非文字消息）。
function isListNoise(item) {
  return isConversationListNode(item) || hasUserProfileLink(item);
}

// 抖音 IM 结构特征（来自深度自检 DOM 快照）：
//   - 输入框 messageEditorinputArea（contenteditable，无 role=textbox）
//   - 会话列表 conversationConversationListwrapper / data-e2e="conversation-item"
//   - 发送 e2e-send-msg-btn
// 私信常作浮层覆盖在 /jingxuan 等页，URL 不切 /message，故以结构命中为主。
function isDouyinMessagePage() {
  // 真实私信输入框：同一元素同时含 messageEditorinputArea + editor-kit-container
  const hasEditor = !!document.querySelector(
    'div.messageEditorinputArea.editor-kit-container, div.zone-container.editor-kit-container.messageEditorinputArea'
  );
  // 真实会话列表：含 conversation-item 行（jingxuan 侧栏推荐列表只有 wrapper、无 item）
  const hasConvList = !!document.querySelector('div[data-e2e="conversation-item"], #island_b69f5 li');
  const hasSend = !!document.querySelector('[class*="e2e-send-msg-btn"]');
  if (hasEditor && hasConvList) return true;
  if (hasEditor && hasSend) return true;
  return false;
}

// 会话列表枚举（供适配器「遍历所有私信」全量同步）：
// 返回 [{ id, name, el }]，其中 id 为私信对方的用户标识（/user/<id> 链接或 data 属性），
// el 为可点击打开该会话的列表项 DOM。遍历器逐个点击 el → 打开线程 → 回填历史。
// 仅计入可见且有稳定 id 的会话项（虚拟列表回收节点会被 offsetParent 过滤）。
function getConversationList() {
  requestDouyinIdentityRefresh();
  const _container = qs(SEL.CHAT_LIST);
  // 用户自定义「会话列表项」选择器优先（人工识别 HTML 填写即生效）；无则用默认特征。
  const customSels = customConversationListSelectors(CHANNELS.DOUYIN);
  let items = [];
  if (customSels.length) {
    for (const sel of customSels) {
      try {
        items = items.concat(qsa(sel));
      } catch (_) {  }
    }
  }
  if (!items.length) {
    items = qsa(
      '#island_b69f5 li, [data-e2e="conversation-item"], .semi-list-item-body-main, [class*="conversation-item"], [data-e2e="conversation-list-item"], [class*="conversationListItem"], [class*="ConversationListItem"]'
    );
  }
  if (!items.length) return [];
  const out = [];
  const ids = new Set();
  for (const item of items) {
    if (!item || !item.offsetParent) continue; 
    // 会话 id：优先 data-conversation-id（ConversationShortID，与后端 webhook 格式一致）；
    // 其次用户链接或受限MAIN读器的稳定peer；昵称只能展示，不能派生身份。
    let id = item.getAttribute('data-conversation-id') || item.getAttribute('data-sec_uid') || item.getAttribute('data-id') || null;
    if (!id) {
      const link = item.querySelector('a[href*="/user/"]');
      if (link) {
        const m = link.getAttribute('href')?.match(/\/user\/([^/?#]+)/);
        if (m && m[1] && m[1] !== 'self') id = m[1];
      }
    }
    // 昵称：会话项内的昵称/名称元素（sanitizePeerName 剥离时间戳/状态后缀，
    // 否则同会话不同时刻的 name 不同 → id 不同 → 重复枚举/下行错配）
    const nameEl = item.querySelector('.item-header-name-eukBdz, .conversationConversationItemtitle') || item.querySelector(
      '[class*="name" i], [class*="nickname" i], [class*="Nickname" i], [class*="title" i], [class*="Title" i]'
    );
    const name = sanitizePeerName(nameEl ? cleanText(nameEl) : '');
    // 会话身份只能来自 MAIN 身份读器写下的 evidence 属性；昵称仅作展示。
    // 新版面板无 sec_uid 时读器会以 conv:<规范化昵称> 落证据，仍不在此处猜测。
    if (!id) id = readDouyinPeerIdentityLoose(item);
    if (!id) continue;
    if (ids.has(id)) continue;
    ids.add(id);
    // 巡检用：是否标记为有未读新消息（红点/未读 badge）。用于 patrol 优先巡检有新消息的会话。
    const unread = detectUnread(item);
    out.push({ id, name, el: item, unread });
  }
  return out;
}

// 未读检测：会话项自身带未读 class，或其内部含未读红点/badge，即视为有新消息。
// 红点可能在会话项内（头像角标）或会话项本身加 --unread class。
function detectUnread(item) {
  if (!item) return false;
  try {
    if (item.matches && item.matches(SEL.UNREAD)) return true;
    if (item.querySelector && item.querySelector(SEL.UNREAD)) return true;
  } catch (_) {  }
  return false;
}

const hooks = {
  match() {
    if (!location.hostname.includes('douyin.com')) return false;
    if (location.pathname.startsWith('/chat')) {
      const hasConvList = !!document.querySelector('[data-e2e="conversation-item"], [class*="conversation-item"], #island_b69f5 li');
      if (hasConvList) return true;
    }
    if (isDouyinMessagePage()) return true; 
    if (strictEditorBox()) return true; 
    if (findAnyMessageInput() && looksLikeMessagePage()) {
      log.warn('match() 走 fallback 模式：抖音 IM 严格选择器已失效，使用通用 DOM 扫描');
      return true;
    }
    return false;
  },
  matchMode() {
    if (!location.hostname.includes('douyin.com')) return null;
    if (isDouyinMessagePage() || strictEditorBox()) return 'strict';
    return 'fallback';
  },
  selectors: SEL,
  getMessageListRoot() {
    // 关键：必须用用户配置的选择器（mergedSelectors）而不是 SEL 默认值。
    // 2026-11-26 新版抖音私信面板把消息容器改成 .box-content-qyCVPY，
    // 默认 [class*="messageList"] 完全不匹配 → _backfill 用陈旧 root 把新会话
    // 所有消息判为归属不符而丢光（BD 12,0,0,12）。
    const m = mergedSelectors();
    const listSel = (m.listSelectors || []).join(',');
    const itemSel = (m.itemSelectors || []).join(',');
    const visible = isVisibleElement;
    const withItem = (sel, itemSelector) => Array.from(qsa(sel)).find((el) => visible(el) && el.querySelector(itemSelector));
    const root = withItem(listSel, itemSel)
      || withItem(SEL.MSG_LIST, SEL.MSG_ITEM)
      || Array.from(qsa(listSel || SEL.MSG_LIST)).find(visible)
      || qs(listSel || SEL.MSG_LIST)
      || closestScrollable(qsa(itemSel || SEL.MSG_ITEM)[0]);
    if (root) return root;
    // 兜底：IM 主面板（输入框/会话列表的最近公共祖先）
    // /chat 专用路由为双栏（左会话列表 + 右消息线程）：editor 所在可滚动祖先
    // 即消息线程面板；island 浮层用 im/message/chat 容器命中。
    const anchor = editorBox() || qs(SEL.CHAT_LIST);
    if (anchor) {
      const sc = closestScrollable(anchor);
      if (sc && sc !== document.body && sc.scrollHeight > sc.clientHeight) return sc;
    }
    return anchor ? anchor.closest('[class*="im"], [class*="message"], [class*="chat"], [class*="Im"], [class*="Message"], [class*="msg"], [class*="Msg"]') : null;
  },
  getMessageItems() {
    // 主路径：用户配置选择器优先 → SEL 默认候选 → SelectorEngine 结构启发式兜底。
    const m = mergedSelectors();
    const { items } = SelectorEngine.locateMessages({
      root: document,
      itemSelectors: m.itemSelectors,
      listSelectors: m.listSelectors,
    });
    // 关注关系系统文案是「自动关注陌生好友」的唯一信号源：普通系统消息仍过滤，
    // 只有命中 follow-signal 词表的系统消息进入解析（parseMessageItem 会标 system+extra）。
    const filtered = items.filter((it) => !isListNoise(it) && (!isSystemMessage(it) || !!followSignalFromSystemText(CHANNELS.DOUYIN, cleanText(it))));
    if (filtered.length) return filtered;
    // 兜底：抖音气泡 class 多变时，用「消息线程容器内的文本叶子」推断气泡。
    // 线程容器 = 最近的可滚动区域（输入框/会话列表之上的公共滚动区）。
    const thread = (() => {
      const anchor = editorBox() || qs(SEL.CHAT_LIST);
      if (!anchor) return null;
      const sc = closestScrollable(anchor);
      if (sc) return sc;
      return anchor.closest('[class*="im"], [class*="message"], [class*="chat"], [class*="Im"], [class*="Message"]') || null;
    })();
    if (!thread) return [];
    // 取线程容器内、含文本且可见的直接子级（或二级）div 作为气泡候选
    const leafText = [];
    const walk = (el, depth) => {
      if (depth > 3) return;
      for (const child of el.children) {
        const txt = cleanText(child);
        if (txt && child.offsetParent !== null && !child.querySelector(SEL.CHAT_LIST) && !child.querySelector(SEL.EDITOR)) {
          leafText.push(child);
        } else {
          walk(child, depth + 1);
        }
      }
    };
    walk(thread, 0);
    // 兜底走下去时，某个子级可能是「包着多条气泡的行容器」：先拆开再过滤，
    // 否则整段线程会被当成一条消息上报（历史回放 + 重复发送的放大器）。
    return SelectorEngine.expandMultiBubbleItems(leafText)
      .filter((el) => !SelectorEngine.isOversizedBubble(el))
      .filter((el) => !isListNoise(el) && (!isSystemMessage(el) || !!followSignalFromSystemText(CHANNELS.DOUYIN, cleanText(el))));
  },
  parseMessageItem(item) {
    if (isListNoise(item)) return null;
    requestDouyinMessageRefresh(item);
    const conversationId = getConversationId();
    if (isDouyinMessageStale(item, conversationId)) return null;
    if (isSystemMessage(item)) {
      const sysText = cleanText(item);
      // M-6：关注关系系统文案（互相关注/已添加好友/关注了你…）命中时打
      // new_user_unfollowed 标记（只加 extra 字段；msg_type='system' 归类与
      // 「系统消息不触发 AI」现状不变）。仅在已判 system 的分支打标 = 零误伤面。
      const sysParsed = {
        message_id: item.getAttribute('data-id') || item.getAttribute('data-msg-id') || item.id || `sys:${sysText}`,
        sender_type: SENDER.SYSTEM,
        text: sysText,
        media_url: '',
        msg_type: 'system',
        is_group: false,
        group_id: '',
        group_name: '',
        sender_name: '',
        sender_avatar: '',
        timestamp: Date.now(),
        raw: item.outerHTML?.slice(0, 500),
      };
      return applyFollowSignal(sysParsed, followSignalFromSystemText(CHANNELS.DOUYIN, sysText));
    }
    // 先判定消息类型（问题 3：非文字消息）。
    const { msgType, mediaUrl, text } = extractMessageContent(item);
    if (!text && msgType === 'text') return null; 
    const direction = readDouyinDirection(item, conversationId);
    // 方向判不出时显式标 unknown：服务端会落库但不触发 AI（方向不可信）。
    // 绝不能把未知方向默认成 customer —— 平台自己的气泡回放会被当成客户消息，
    // 进而污染 AI 上下文并形成自我回复循环。
    const sender_type = direction === 'self'
      ? SENDER.SELF
      : direction === 'customer' ? FRONTEND_DEFAULT_SENDER_TYPE : 'unknown';
    // 群聊识别（问题 2）：检测群特征（群标题 / @全员 / 多人昵称前缀）
    const groupInfo = detectGroup(item);
    // 发件人/对方昵称：
    //   - 群聊 → 气泡上方的发送者昵称行（MessageBoxMessageTitleavatarName，真机确认存在）
    //   - 1v1 客户消息 → 对方昵称（getPeerName 抓自会话头）
    //   - 1v1 自己消息 → 不需要，留空
    let senderName = groupInfo.senderName || '';
    if (!senderName && groupInfo.isGroup) {
      // 群聊成员的展示名就在本条气泡的标题行里；旧实现这里留空，
      // 导致群聊消息 sender_name 恒为空，AI 与线索侧无从知道是谁在说话。
      // 必须锚定外层消息盒：contentBox 内没有昵称行，模糊匹配会取到相邻消息的。
      const box = findOuterMessageBox(item);
      const nameEl = box && box.querySelector('.MessageBoxMessageTitleavatarName');
      if (nameEl) senderName = cleanText(nameEl);
    }
    if (!senderName && !groupInfo.isGroup && direction !== 'self') {
      senderName = getPeerName();
    }
    // 本条气泡真实渲染的头像（真机实测抖音约六成消息有，同侧完全一致）。
    const itemAvatar = readBubbleAvatar(item);
    // sender_avatar 语义：这条消息的发送者头像。
    //   1v1 客户消息 → 对方账号头像（与 sender_name 同语义）
    //   群聊 → 本条气泡头像（群聊里每个发言人不同，只有气泡头像能标识发言人）
    let senderAvatar = '';
    if (!groupInfo.isGroup && direction !== 'self') {
      senderAvatar = getPeerAvatar();
    } else if (groupInfo.isGroup) {
      senderAvatar = itemAvatar;
    }
    // 兜底 msg_id：优先取 DOM 自带 id，否则按文本内容生成确定性 id。
    // 幂等去重（消息ID / 内容hash）已由后端统一负责，前端不再计算内容 hash。
    const mid =
      item.getAttribute('data-id') ||
      item.getAttribute('data-msg-id') ||
      item.getAttribute('id') ||
      `c:${text}`;
    const extra = { direction_source: direction === 'unknown' ? 'unknown' : 'douyin-main-dom', direction_observed: direction, 'ctx.peer_name': getPeerName() };
    const peerAvatar = getPeerAvatar();
    if (peerAvatar) extra['ctx.peer_avatar'] = peerAvatar;
    if (itemAvatar) extra['ctx.sender_avatar'] = itemAvatar;
    const mention = buildMentionSignal({
      isGroup: groupInfo.isGroup,
      text: cleanText(item),
      aliases: resolveMentionAliases(CHANNELS.DOUYIN, getAccountId()),
    });
    if (mention) Object.assign(extra, mention);
    return {
      message_id: mid,
      sender_type,
      text,
      media_url: mediaUrl,
      msg_type: msgType,
      is_group: groupInfo.isGroup,
      group_id: groupInfo.groupId,
      group_name: groupInfo.groupName,
      sender_name: senderName,
      sender_avatar: senderAvatar,
      // sender_id 只报会话引用，不再由方向反推：旧实现按 direction 在「账号ID /
      // 会话ID」之间二选一，方向判错时 sender_id 必错，服务端拿不到独立证据。
      sender_id: conversationId || '',
      extra,
      timestamp: Date.now(),
      raw: item.outerHTML?.slice(0, 500),
    };
  },
  getAccountId,
  getConversationId,
  getConversationList,
  mergedSelectors,
  getPeerName,
  getPeerAvatar,
  async sendText(text, opts = {}) {
    const editor = findInputEl();
    if (!editor) {
      log.error('未找到抖音输入框（strict + fallback 均失败）');
      throw new Error('douyin input not found');
    }
    assertSubmissionActive(editor, opts);
    await fillContentEditableHumanized(editor, text, { signal: opts.signal, assertConv: opts.assertConv });
    await humanDelay('click', { channel: CHANNELS.DOUYIN, account: getAccountId(), signal: opts.signal });
    const btn = getRealSendButton();
    if (!btn) {
      log.error('未找到抖音发送按钮');
      throw new Error('douyin send button not found');
    }
    await prepareSubmission(editor, opts);
    enhancedClick(btn);
  },
  // M-3 下行媒体原生发送（2026-11-11）：媒体 URL 下载（content 直取 → background
  // bridge:fetchMedia 代理兜底）→ 编辑器注入（会话面板内 input[type=file] DataTransfer
  // 优先，合成 paste 兜底）→ DOM 校验媒体落地 →（可选文案拟人键入）→ assertConv 复核
  // → 既有发送按钮/回车路径。任一步失败清理编辑器后抛错，adapter 统一降级
  // 「[图片] URL」文本（via=text-fallback:*，不丢行）。风控不另设通道：sendMedia 由
  // adapter 在 rateLimiter.tryAcquire + 全局最小间隔通过后才分派，成功 markSent。
  // 真机形态（编辑器框架对 DataTransfer/paste 的响应、媒体落地 DOM）待真机校准。
  sendMedia: makeSendMediaHook({
    channelKey: CHANNELS.DOUYIN,
    channelLabel: '抖音',
    findInput: findInputEl,
    findSend: getRealSendButton,
    getAccount: getAccountId,
    log,
    clickFn: enhancedClick,
  }),
  // M-6 followUser（模拟点击关注/回关）：服务端策略（bridge/follow_user_enabled，默认关）
  // 经 outbox msg_type=follow_user 动作行触发，adapter.followUser 统一做开关/限速/
  // 会话冷却后分派到这里。按钮只在聊天 header 范围内找（已关注/互相关注态词表命中
  // 绝不点击——部分平台关注按钮是 toggle）。候选选择器为 fixture 口径，真机未校准。
  followUser: createFollowUserHook({
    channelKey: CHANNELS.DOUYIN,
    channelLabel: '抖音',
    findCandidates: () => {
      const scope = qs('[data-e2e="chat-header"], [class*="chat-header" i], [class*="ChatHeader" i]');
      const root = scope || document;
      return qsa('button, [role="button"], [class*="follow" i], [class*="Follow" i], [data-e2e*="follow" i]', root);
    },
    clickFn: enhancedClick,
    log,
  }),
};

export { getAccountId, getConversationId, getConversationList, getPeerName, getPeerAvatar, isListNoise, detectUnread, isSystemMessage, isTimeText, isSystemText, isCenterAligned, isDouyinMessagePage, isConversationListNode, hasUserProfileLink, dedupeRepeatedText };

export function buildDouyinAdapter() {
  return new BaseAdapter({
    name: 'douyin',
    channel: CHANNELS.DOUYIN,
    SEL,
    hooks,
    rateLimiter: undefined, 
  });
}
