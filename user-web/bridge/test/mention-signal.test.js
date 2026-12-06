import { describe, it, expect, beforeEach, vi } from 'vitest';
import { textMentionsAlias, resolveMentionAliases, buildMentionSignal, DEFAULT_MENTION_ALIAS } from '../src/core/mention-signal.js';

describe('群聊 @ 识别：文本层判据', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.unstubAllGlobals();
  });

  it('「@昵称 正文」命中', () => {
    expect(textMentionsAlias('@hivemtk 你们这个多少钱', [DEFAULT_MENTION_ALIAS])).toBe(true);
  });

  it('正文中间出现「@昵称」也命中', () => {
    expect(textMentionsAlias('想问下 @hivemtk 支持私有化吗', [DEFAULT_MENTION_ALIAS])).toBe(true);
  });

  it('@ 与昵称之间有零宽字符仍命中', () => {
    expect(textMentionsAlias('@\u200bhivemtk 在吗', [DEFAULT_MENTION_ALIAS])).toBe(true);
  });

  it('未带 @ 的普通群消息不命中', () => {
    expect(textMentionsAlias('hivemtk 这个产品多少钱', [DEFAULT_MENTION_ALIAS])).toBe(false);
  });

  it('@ 了更长的上位名不误判成本账号', () => {
    expect(textMentionsAlias('@hivemtk客服 在吗', [DEFAULT_MENTION_ALIAS])).toBe(false);
  });

  it('@ 了别的成员不命中', () => {
    expect(textMentionsAlias('@雪大王 你问吧', [DEFAULT_MENTION_ALIAS])).toBe(false);
  });

  it('公聊里提到产品名但没 @ 不命中', () => {
    expect(textMentionsAlias('请问 HiveMTK 支持抖音吗', [DEFAULT_MENTION_ALIAS])).toBe(false);
  });

  it('空文本与空别名表安全返回 false', () => {
    expect(textMentionsAlias('', [DEFAULT_MENTION_ALIAS])).toBe(false);
    expect(textMentionsAlias('@hivemtk 你好', [])).toBe(false);
    expect(textMentionsAlias(null, null)).toBe(false);
  });

  it('别名里的正则元字符按字面匹配', () => {
    expect(textMentionsAlias('@a.b 在吗', ['a.b'])).toBe(true);
    expect(textMentionsAlias('@axb 在吗', ['a.b'])).toBe(false);
  });
});

describe('别名来源与信号生成', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.unstubAllGlobals();
  });

  it('从 localStorage 按渠道账号读取别名', () => {
    localStorage.setItem('hivebridge:mention-aliases:douyin', JSON.stringify({ acc1: ['hivemtk', '蜂桥'] }));
    expect(resolveMentionAliases('douyin', 'acc1')).toEqual(['hivemtk', '蜂桥']);
    expect(resolveMentionAliases('douyin', 'acc2')).toEqual([]);
  });

  it('注入别名与存储别名合并去重', () => {
    localStorage.setItem('hivebridge:mention-aliases:xhs', JSON.stringify({ acc1: ['蜂桥'] }));
    expect(resolveMentionAliases('xhs', 'acc1', ['hivemtk', '蜂桥'])).toEqual(['hivemtk', '蜂桥']);
  });

  it('存储损坏时不抛错，返回注入别名', () => {
    localStorage.setItem('hivebridge:mention-aliases:xhs', '{坏掉的json');
    expect(resolveMentionAliases('xhs', 'acc1', ['hivemtk'])).toEqual(['hivemtk']);
  });

  it('单聊不注入任何群聊信号', () => {
    expect(buildMentionSignal({ isGroup: false, text: '@hivemtk 你好', aliases: [DEFAULT_MENTION_ALIAS] })).toBeNull();
  });

  it('群聊被 @ 时两个门禁键都为真', () => {
    const signal = buildMentionSignal({ isGroup: true, text: '@hivemtk 你好', aliases: [DEFAULT_MENTION_ALIAS] });
    expect(signal).toEqual({ 'ctx.mentioned': true, 'ctx.group_ai_enabled': true });
  });

  it('群聊未被 @ 时两个门禁键都为假，不冒充 opt-in', () => {
    const signal = buildMentionSignal({ isGroup: true, text: '大家好', aliases: [DEFAULT_MENTION_ALIAS] });
    expect(signal).toEqual({ 'ctx.mentioned': false, 'ctx.group_ai_enabled': false });
  });
});
