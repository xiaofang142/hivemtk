import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BaseAdapter } from '../src/core/channel-adapter.js';

function createAdapter() {
  const identity = { account: 'account-a', conversation: 'peer-a' };
  const hooks = {
    getAccountId: () => identity.account,
    getConversationId: () => identity.conversation,
    getMessageItems: () => [],
    sendText: vi.fn(async () => {}),
  };
  const rateLimiter = {
    cfg: { minIntervalMs: 0 },
    tryAcquire: vi.fn(() => ({ allowed: true, waitHintMs: 0 })),
    markSent: vi.fn(),
  };
  const adapter = new BaseAdapter({ name: 'cancel', channel: 'douyin', hooks, rateLimiter });
  return { adapter, identity, hooks, rateLimiter };
}

beforeEach(() => {
  vi.useFakeTimers();
  localStorage.clear();
});

afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });

describe('出站身份与取消', () => {
  it('排队期间账号变化时不使用新账号发送旧任务', async () => {
    const { adapter, identity, hooks } = createAdapter();
    let release;
    const queued = new Promise(resolve => { release = resolve; });
    adapter._outboundQueue = queued;
    const pending = adapter.sendOutbound('old account task', 'peer-a', { sendVerifyMs: 0 });
    identity.account = 'account-b';
    release();
    expect((await pending).ok).toBe(false);
    expect(hooks.sendText).not.toHaveBeenCalled();
  });

  it('空会话身份不能通过提交前检查', async () => {
    const { adapter, identity, hooks } = createAdapter();
    let allowed;
    hooks.sendText.mockImplementation(async (_text, opts) => {
      identity.conversation = '';
      allowed = opts.assertConv();
    });
    await adapter.sendOutbound('reply', 'peer-a', { sendVerifyMs: 0 });
    expect(allowed).toBe(false);
  });

  it('风控等待中取消时不会开始输入', async () => {
    const { adapter, hooks, rateLimiter } = createAdapter();
    rateLimiter.tryAcquire.mockReturnValue({ allowed: true, waitHintMs: 1000 });
    const controller = new AbortController();
    const pending = adapter.sendOutbound('reply', 'peer-a', { signal: controller.signal, sendVerifyMs: 0 });
    const result = pending.catch(error => error);
    await vi.advanceTimersByTimeAsync(10);
    controller.abort();
    await vi.advanceTimersByTimeAsync(2000);
    expect(hooks.sendText).not.toHaveBeenCalled();
    expect((await result).ok).not.toBe(true);
  });

  it('已取消的排队任务立即退出并保持运行中计数', async () => {
    const { adapter } = createAdapter();
    adapter._outboundQueue = new Promise(() => {});
    adapter._outboundInFlight = 1;
    const controller = new AbortController();
    const pending = adapter.sendOutbound('reply', 'peer-a', { signal: controller.signal });
    const result = pending.catch(error => error);
    controller.abort();
    let outcome;
    result.then(value => { outcome = value; });
    await vi.advanceTimersByTimeAsync(0);
    expect(outcome).toMatchObject({ ok: false, cancelled: true });
    expect(adapter._outboundInFlight).toBe(1);
  });

  it('停止适配器会使进行中的提交检查失败', async () => {
    const { adapter, hooks } = createAdapter();
    let entered;
    const started = new Promise(resolve => { entered = resolve; });
    let release;
    const hold = new Promise(resolve => { release = resolve; });
    let allowed;
    hooks.sendText.mockImplementation(async (_text, opts) => {
      entered();
      await hold;
      allowed = opts.assertConv();
    });
    const pending = adapter.sendOutbound('reply', 'peer-a', { sendVerifyMs: 0 }).catch(error => error);
    await started;
    adapter.stop();
    release();
    await pending;
    expect(allowed).toBe(false);
  });

  it('未知媒体超时不会继续发送 URL 文本', async () => {
    const { adapter, hooks } = createAdapter();
    hooks.sendMedia = vi.fn(() => new Promise(() => {}));
    const pending = adapter.sendOutbound('', 'peer-a', {
      msgType: 'image', mediaUrl: 'https://assets.example/image.png', sendVerifyMs: 0,
    });
    const outcome = pending.catch(error => error);
    await vi.advanceTimersByTimeAsync(120000);
    expect((await outcome).ok).not.toBe(true);
    expect(hooks.sendText).not.toHaveBeenCalled();
  });
});
