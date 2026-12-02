import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { pollDownlink } from '../src/core/downlink.js';
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, permittedSend, terminalAck } from './helpers/outbound-delivery.js';

let store;
let storage;
let send;
const run = () => pollDownlink('douyin', 'acc1', async () => deliveryScope, { sendOutbound: send });

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  storage = installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  send = vi.fn(permittedSend);
  getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow()] });
  ackOutbox.mockImplementation(terminalAck);
  commitOutbox.mockResolvedValue(true);
});
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); });

describe('耐久墓碑不因年龄或旧容量上限放开重发', () => {
  it.each([23, 25, 24 * 365])('%s小时前的已结清记录仍阻止提交', async hours => {
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'delivered', settled: true });
    vi.setSystemTime(Date.now() + hours * 3600_000);
    await run();
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox.mock.calls[0][2].items[0]).toEqual({ ...deliveryClaim(), status: 'delivered' });
    expect(await store.list()).toHaveLength(1);
  });

  it('同一运行上下文跨过旧TTL也不会重新发送', async () => {
    await run();
    vi.setSystemTime(Date.now() + 25 * 3600_000);
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(commitOutbox).toHaveBeenCalledTimes(1);
  });

  it.each(['failed', 'unknown'])('长期未确认的%s只恢复原终态', async status => {
    await store.save(deliveryClaim(), { phase: 'terminal', status, error: 'saved-error' });
    vi.setSystemTime(Date.now() + 366 * 24 * 3600_000);
    await run();
    expect(send).not.toHaveBeenCalled();
    expect(ackOutbox.mock.calls.every(call => call[2].items[0].status === status
      && call[2].items[0].error === 'saved-error')).toBe(true);
  });

  it('空轮询也不会删除已结清记录', async () => {
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'unknown', settled: true });
    vi.setSystemTime(Date.now() + 25 * 3600_000);
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    await run();
    expect(await store.list()).toHaveLength(1);
    expect(storage.local.remove).not.toHaveBeenCalled();
  });

  it('超过旧2000条容量不会淘汰旧墓碑', async () => {
    for (let index = 0; index < 2001; index++) {
      await store.save(deliveryClaim({ msg_id: `saved-${index}` }), { phase: 'terminal', status: 'delivered', settled: true });
    }
    await run();
    expect(await store.list()).toHaveLength(2002);
    expect(await store.get(deliveryClaim({ msg_id: 'saved-0' }))).toMatchObject({ settled: true });
    expect(storage.local.remove).not.toHaveBeenCalled();
  });

  it('存储配额耗尽时保留墓碑并阻止新提交', async () => {
    await store.save(deliveryClaim({ msg_id: 'saved' }), { phase: 'terminal', status: 'delivered', settled: true });
    storage.local.set.mockRejectedValue(new Error('quota exceeded'));
    await run();
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(await store.get(deliveryClaim({ msg_id: 'saved' }))).toMatchObject({ settled: true });
  });
});
