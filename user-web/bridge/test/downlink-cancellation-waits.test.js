import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { getOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { drainPendingAcks, pollDownlink, withOutboundLock } from '../src/core/downlink.js';
import { deliveryScope, installDeliveryStorage } from './helpers/outbound-delivery.js';

beforeEach(() => { vi.useFakeTimers(); vi.clearAllMocks(); installDeliveryStorage(); });
afterEach(() => { vi.clearAllTimers(); vi.useRealTimers(); vi.unstubAllGlobals(); });

describe('下行等待取消', () => {
  it.each([1, 2])('第%s次配置读取永久等待也能被取消', async blockedRead => {
    const controller = new AbortController();
    let reads = 0;
    let markBlocked;
    const blocked = new Promise(resolve => { markBlocked = resolve; });
    const getConfig = () => {
      reads++;
      if (reads !== blockedRead) return Promise.resolve(deliveryScope);
      markBlocked();
      return new Promise(() => {});
    };
    let outcome;
    const task = pollDownlink('douyin', 'acc1', getConfig, { signal: controller.signal })
      .then(() => { outcome = 'resolved'; }, error => { outcome = error; });
    await blocked;
    controller.abort();
    await vi.advanceTimersByTimeAsync(0);
    expect(outcome).toMatchObject({ name: 'AbortError' });
    await task;
    expect(getOutbox).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
  });

  it('读取耐久记录永久等待时仍能取消当前批次', async () => {
    chrome.storage.local.get.mockReturnValue(new Promise(() => {}));
    const controller = new AbortController();
    let outcome;
    const task = drainPendingAcks('douyin', deliveryScope, { signal: controller.signal })
      .then(() => { outcome = 'resolved'; }, error => { outcome = error; });
    controller.abort();
    await vi.advanceTimersByTimeAsync(0);
    expect(outcome).toMatchObject({ name: 'AbortError' });
    await task;
  });

  it('等待本地锁时取消立即退出，后继任务仍排在现有持锁者后面', async () => {
    vi.stubGlobal('navigator', {});
    const controller = new AbortController();
    let release;
    let markStarted;
    const started = new Promise(resolve => { markStarted = resolve; });
    const first = withOutboundLock('cancel-wait', () => new Promise(resolve => { release = resolve; markStarted(); }));
    await started;
    const cancelled = vi.fn();
    let outcome;
    const second = withOutboundLock('cancel-wait', cancelled, controller.signal)
      .then(() => { outcome = 'resolved'; }, error => { outcome = error; });
    controller.abort();
    await vi.advanceTimersByTimeAsync(0);
    expect(outcome).toMatchObject({ name: 'AbortError' });
    const successor = vi.fn();
    const third = withOutboundLock('cancel-wait', successor);
    await vi.advanceTimersByTimeAsync(0);
    expect(successor).not.toHaveBeenCalled();
    release();
    await Promise.all([first, second, third]);
    expect(cancelled).not.toHaveBeenCalled();
    expect(successor).toHaveBeenCalledTimes(1);
  });
});
