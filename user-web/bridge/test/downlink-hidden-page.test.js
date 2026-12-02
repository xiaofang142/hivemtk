import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { getOutbox } from '../src/core/http-ingest.js';
import { PollingLoop } from '../src/core/polling-loop.js';
import { deliveryScope, installDeliveryStorage } from './helpers/outbound-delivery.js';

let loop;
const visibility = value => Object.defineProperty(document, 'visibilityState', { configurable: true, value });

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  installDeliveryStorage();
  visibility('visible');
  getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
  loop = new PollingLoop({ channels: ['douyin'], getConfig: async () => deliveryScope,
    getMeta: () => ({ accountId: 'acc1' }), getAdapter: () => null });
});
afterEach(() => { loop.stop(); visibility('visible'); vi.clearAllTimers(); vi.useRealTimers(); vi.unstubAllGlobals(); });

describe('页面可见性与下行调度', () => {
  it('后台隐藏页继续认领，恢复可见后补偿一次', async () => {
    visibility('hidden');
    await loop.start();
    await loop._downlinkSafe();
    expect(getOutbox).toHaveBeenCalledTimes(1);
    visibility('visible');
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(0);
    expect(getOutbox).toHaveBeenCalledTimes(2);
  });

  it('可见页携带当前稳定账号和批次取消信号认领', async () => {
    await loop.start();
    await loop._downlinkSafe();
    expect(getOutbox).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ channel: 'douyin', accountId: 'acc1' }),
      expect.objectContaining({ signal: expect.any(AbortSignal) }));
  });
});
