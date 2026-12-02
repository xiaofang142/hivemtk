import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const boundary = vi.hoisted(() => ({ pollDownlink: vi.fn() }));
vi.mock('../src/core/downlink.js', () => ({ pollDownlink: boundary.pollDownlink, initDownlink: vi.fn() }));
import { PollingLoop } from '../src/core/polling-loop.js';

let loop;
let account;
let adapter;
let context;

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  account = 'a';
  context = null;
  adapter = { cancelPendingOutbound: vi.fn(), followUser: vi.fn(async () => ({ ok: true })) };
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
  boundary.pollDownlink.mockImplementation((_channel, _account, _config, options) => {
    context = options;
    return new Promise(resolve => options.signal?.addEventListener('abort', resolve, { once: true }));
  });
  loop = new PollingLoop({ channels: ['douyin'], getConfig: async () => ({ serverUrl: 'http://localhost' }),
    getMeta: () => ({ accountId: account }), getAdapter: () => adapter });
});
afterEach(() => { loop.stop(); vi.clearAllTimers(); vi.useRealTimers(); });

async function begin() {
  await loop.start();
  const pending = loop._downlinkSafe();
  await vi.advanceTimersByTimeAsync(0);
  expect(context).not.toBeNull();
  return { pending };
}

describe('下行调度取消边界', () => {
  it('stop 立即中止当前批次和适配器等待', async () => {
    const { pending } = await begin();
    loop.stop();
    expect(context.signal.aborted).toBe(true);
    expect(adapter.cancelPendingOutbound).toHaveBeenCalled();
    await pending;
    expect(boundary.pollDownlink).toHaveBeenCalledTimes(1);
  });

  it('后台隐藏不取消当前批次，恢复可见后补偿新批次', async () => {
    const { pending } = await begin();
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' });
    document.dispatchEvent(new Event('visibilitychange'));
    expect(context.signal.aborted).toBe(false);
    expect(context.assertIdentity()).toBe(true);
    loop.cancelPendingOutbound();
    await pending;
    boundary.pollDownlink.mockResolvedValue(undefined);
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(0);
    expect(boundary.pollDownlink).toHaveBeenCalledTimes(2);
  });

  it('账号变化立即使身份断言失效，下次 tick 中止旧批次', async () => {
    const { pending } = await begin();
    account = 'b';
    expect(context.assertIdentity()).toBe(false);
    boundary.pollDownlink.mockResolvedValue(undefined);
    await loop._downlinkSafe();
    await pending;
    expect(boundary.pollDownlink.mock.calls[0][3].signal.aborted).toBe(true);
  });

  it('配置失效通知中止旧许可等待', async () => {
    const { pending } = await begin();
    loop.cancelPendingOutbound();
    expect(context.signal.aborted).toBe(true);
    await pending;
  });

  it('关注执行器完整传递账号、取消及许可上下文', async () => {
    const options = { accountId: 'a', signal: new AbortController().signal, beforeCommit: vi.fn(), assertIdentity: () => true };
    await loop._followActionFor(adapter)('c', options);
    expect(adapter.followUser).toHaveBeenCalledExactlyOnceWith({ conversationId: 'c', ...options });
  });
});
