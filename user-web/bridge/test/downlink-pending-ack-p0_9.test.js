import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { ackOutbox, commitOutbox, getOutbox } from '../src/core/http-ingest.js';
import { ackRetryBackoffMs, drainPendingAcks } from '../src/core/downlink.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryScope, installDeliveryStorage, terminalAck } from './helpers/outbound-delivery.js';

let store;
const drain = () => drainPendingAcks(deliveryScope.channel, deliveryScope);

beforeEach(() => {
  vi.clearAllMocks();
  installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  ackOutbox.mockImplementation(terminalAck);
});
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); });

describe('耐久待确认记录恢复', () => {
  it('退避预算保持指数增长并在60秒封顶', () => {
    expect([0, 1, 2, 3, 4, 5, 6, 7, 100].map(ackRetryBackoffMs)).toEqual([1000, 1000, 2000, 4000, 8000, 16000, 32000, 60000, 60000]);
  });

  it.each(['delivered', 'failed', 'unknown'])('%s终态在空outbox下也可恢复原ACK', async status => {
    const claim = deliveryClaim();
    await store.save(claim, { phase: 'terminal', status, error: 'original-error' });
    expect(await drain()).toEqual({ retried: 1, success: 1, fail: 0 });
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...claim, status, error: 'original-error' }]);
    expect(await store.get(claim)).toMatchObject({ settled: true });
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(getOutbox).not.toHaveBeenCalled();
  });

  it('ACK失败保留原信封，重新构造store后可结清', async () => {
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'failed', error: 'target-missing' });
    ackOutbox.mockResolvedValue({ status: 'error' });
    expect(await drain()).toEqual({ retried: 1, success: 0, fail: 1 });
    store = new OutboundDeliveryStore(deliveryScope);
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: false });
    ackOutbox.mockImplementation(terminalAck);
    expect(await drain()).toEqual({ retried: 1, success: 1, fail: 0 });
    expect(ackOutbox.mock.calls[0][2].items).toEqual(ackOutbox.mock.calls[1][2].items);
  });

  it('结清后保留耐久墓碑，空轮询不继续发送ACK', async () => {
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'unknown' });
    await drain();
    expect(await drain()).toEqual({ retried: 0, success: 0, fail: 0 });
    expect(await store.list()).toHaveLength(1);
    expect(ackOutbox).toHaveBeenCalledTimes(1);
  });

  it('超过旧十次重试上限仍不丢失不可重发记录', async () => {
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'unknown' });
    ackOutbox.mockResolvedValue({ status: 'error' });
    for (let attempt = 0; attempt < 12; attempt++) await drain();
    expect(await store.get(deliveryClaim())).toMatchObject({ phase: 'terminal', settled: false, ack: { status: 'unknown' } });
    expect(ackOutbox).toHaveBeenCalledTimes(12);
    expect(commitOutbox).not.toHaveBeenCalled();
  });

  it('跨越旧24小时TTL仍恢复原failed，不改写成delivered', async () => {
    vi.useFakeTimers();
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'failed', error: 'cancelled-before-commit' });
    vi.setSystemTime(Date.now() + 25 * 3600_000);
    await drain();
    expect(ackOutbox.mock.calls[0][2].items[0]).toEqual({ ...deliveryClaim(), status: 'failed', error: 'cancelled-before-commit' });
  });

  it.each(['prepared', 'permit-requested', 'commit-attempted'])('中断%s按原claim恢复保守终态', async phase => {
    await store.save(deliveryClaim(), { phase });
    await drain();
    expect(await store.get(deliveryClaim())).toMatchObject({ phase: 'terminal', settled: true,
      ack: { ...deliveryClaim(), status: phase === 'prepared' ? 'failed' : 'unknown', error: `interrupted-${phase}` } });
  });
});
