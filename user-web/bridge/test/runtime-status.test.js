import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

let listeners;
let stored;

beforeEach(async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date('2026-12-05T03:00:00Z'));
  vi.resetModules();
  listeners = [];
  stored = {};
  vi.stubGlobal('chrome', {
    runtime: { onMessage: { addListener: listener => listeners.push(listener) } },
    storage: { local: {
      get: (keys, callback) => queueMicrotask(() => callback(Object.fromEntries(
        (Array.isArray(keys) ? keys : [keys]).map(key => [key, stored[key]])
      ))),
      set: (values, callback) => queueMicrotask(() => { Object.assign(stored, values); callback?.(); }),
    } },
    tabs: { query: (_query, callback) => callback([]) },
    webNavigation: { onCommitted: { addListener: vi.fn() } },
  });
  await import('../src/background/index.js');
});

afterEach(() => {
  vi.clearAllTimers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function dispatch(message, sender = {}) {
  return new Promise(resolve => {
    for (const listener of listeners) {
      if (listener(message, sender, resolve) === true) return;
    }
    resolve(undefined);
  });
}

const senderFor = (tabId, documentId = 'document-a') => ({ tab: { id: tabId }, documentId, frameId: 0 });
const report = (channel = 'douyin', overrides = {}) => ({
  type: 'bridge:runtimeStatus', channel, online: true, accountId: 'account-a', conversationId: 'conversation-a', ...overrides,
});

describe('后台内容脚本运行状态', () => {
  it('已启动的内容脚本报告进入弹窗状态且只存白名单元数据', async () => {
    expect(await dispatch(report('douyin', { token: 'private-token', content: 'private-message' }), senderFor(1))).toEqual({ ok: true });
    const result = await dispatch({ type: 'getStatus' });
    expect(result.statuses.douyin).toMatchObject({ channel: 'douyin', online: true, accountId: 'account-a', conversationId: 'conversation-a' });
    expect(JSON.stringify(stored)).not.toContain('private-token');
    expect(JSON.stringify(stored)).not.toContain('private-message');
  });

  it('拒绝没有真实标签页来源的状态', async () => {
    expect(await dispatch(report())).toEqual({ ok: false, reason: 'invalid_runtime_status' });
    expect((await dispatch({ type: 'getStatus' })).statuses).toEqual({});
  });

  it('并发报告保留两个渠道', async () => {
    await Promise.all([dispatch(report('douyin'), senderFor(1)), dispatch(report('xiaohongshu'), senderFor(2))]);
    expect(Object.keys((await dispatch({ type: 'getStatus' })).statuses).sort()).toEqual(['douyin', 'xiaohongshu']);
  });

  it('关闭同渠道的一个标签页仍保留另一个活动账号', async () => {
    await dispatch(report(), senderFor(1));
    await dispatch(report('douyin', { accountId: 'account-b' }), senderFor(2));
    await dispatch(report('douyin', { online: false }), senderFor(1));
    expect((await dispatch({ type: 'getStatus' })).statuses.douyin.accountId).toBe('account-b');
  });

  it('旧文档迟到的离线报告不删除新文档状态', async () => {
    await dispatch(report(), senderFor(1, 'old-document'));
    await dispatch(report('douyin', { accountId: 'new-account' }), senderFor(1, 'new-document'));
    await dispatch(report('douyin', { online: false }), senderFor(1, 'old-document'));
    expect((await dispatch({ type: 'getStatus' })).statuses.douyin.accountId).toBe('new-account');
  });

  it('超过一分钟没有报告的脚本不再显示在线', async () => {
    expect(await dispatch(report(), senderFor(1))).toEqual({ ok: true });
    expect((await dispatch({ type: 'getStatus' })).statuses.douyin.online).toBe(true);
    vi.setSystemTime(Date.now() + 60001);
    expect((await dispatch({ type: 'getStatus' })).statuses).toEqual({});
  });

  it('当前文档停止后状态立即清除且账号管理同步', async () => {
    expect(await dispatch(report(), senderFor(1))).toEqual({ ok: true });
    expect((await dispatch({ type: 'getAccounts' })).accounts.douyin.online).toBe(true);
    await dispatch(report('douyin', { online: false }), senderFor(1));
    expect((await dispatch({ type: 'getStatus' })).statuses).toEqual({});
    expect((await dispatch({ type: 'getAccounts' })).accounts).toEqual({});
  });
});
