// 群聊「是否 @ 我」判定。
//
// 服务端 gatewayGroupAIAllowed（user-server/internal/service/gateway_group_ai_policy.go）
// 对 douyin/xiaohongshu 群聊要求 extra 中出现 ctx.mentioned / ctx.at_me / ctx.group_ai_enabled
// 之一且为真，否则整条消息只落库不触发 AI。扩展此前从不上报这些键，于是群聊永远静默。
//
// 判据只做文本层匹配：平台把 @ 渲染成气泡内的可见文本（「@昵称 正文」或正文中间的
// 「@昵称」），昵称取自账号自身的展示名（channel_accounts.self_identify_name，线上为
// hivemtk）。选择文本匹配而不是 DOM 结构，是因为各渠道版权重写频繁、@ 的节点结构
// 没有跨渠道稳定形态；文本匹配失败时只是不回（fail-closed），不会误回。
//
// 为什么必须能配多个别名：运营改过账号昵称、或同一账号在不同群显示不同名时，
// 单一 defaultAlias 会漏判。aliases 由调用方注入，空则退回 defaultAlias。

const MENTION_ALIAS_STORAGE_PREFIX = 'hivebridge:mention-aliases:';

export const DEFAULT_MENTION_ALIAS = 'hivemtk';

function normalizeAlias(value) {
  return String(value || '').replace(/\s+/g, ' ').trim();
}

function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

// 从配置/存储里读出该渠道账号的 @ 别名表。读不到时返回空数组，不抛错。
export function resolveMentionAliases(channel, accountId, extraAliases) {
  const aliases = new Set();
  for (const value of Array.isArray(extraAliases) ? extraAliases : []) {
    const alias = normalizeAlias(value);
    if (alias) aliases.add(alias);
  }
  const key = `${MENTION_ALIAS_STORAGE_PREFIX}${channel}`;
  try {
    const raw = localStorage.getItem(key);
    if (raw) {
      const parsed = JSON.parse(raw);
      const scoped = accountId && parsed && typeof parsed === 'object' && !Array.isArray(parsed)
        ? parsed[accountId]
        : parsed;
      for (const value of Array.isArray(scoped) ? scoped : []) {
        const alias = normalizeAlias(value);
        if (alias) aliases.add(alias);
      }
    }
  } catch (_) {  }
  return [...aliases];
}

// 文本里是否出现了 @ + 任一别名。@ 与别名之间允许中间平台插入的零宽字符。
// 判定「@我」而不是「@了别人」：别名后必须紧跟分隔（空白/标点）或行尾，
// 避免「@hivemtk客服」这类更长的上位名被误判成本账号被 @。
export function textMentionsAlias(text, aliases) {
  const body = String(text || '');
  if (!body) return false;
  for (const raw of Array.isArray(aliases) ? aliases : []) {
    const alias = normalizeAlias(raw);
    if (!alias) continue;
    const pattern = new RegExp(`@[\u200b-\u200d\ufeff]*${escapeRegExp(alias)}(?=$|[\\s,，。！？!?、:：;；)）】\\]])`, 'i');
    if (pattern.test(body)) return true;
  }
  return false;
}

// 生成要并入上行 extra 的群聊信号。非群聊一律不注入，保持既有单聊报文不变。
// groupAIOptIn：平台侧是否有「允许机器人在群内发言」的显式开关命中（当前无来源，
// 恒为 false）；保留参数是为了将来接入真实开关时不必改调用点契约。
export function buildMentionSignal({ isGroup, text, aliases, groupAIOptIn = false }) {
  if (!isGroup) return null;
  const mentioned = textMentionsAlias(text, aliases);
  return {
    'ctx.mentioned': mentioned,
    'ctx.group_ai_enabled': mentioned || groupAIOptIn === true,
  };
}
