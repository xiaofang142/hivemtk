import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { pollDownlink } from '../src/core/downlink.js';
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, terminalAck } from './helpers/outbound-delivery.js';

let send;
let store;
const run = () => pollDownlink('douyin', 'acc1', async () => deliveryScope, { sendOutbound: send });

beforeEach(() => {
  vi.clearAllMocks();
  installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow()] });
  ackOutbox.mockImplementation(terminalAck);
  send = vi.fn(async () => ({ ok: false, notFound: true }));
});
afterEach(() => vi.unstubAllGlobals());

describe('目标不存在的耐久终态', () => {
  it('未申请许可的notFound按原claim确认failed', async () => {
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...deliveryClaim(), status: 'failed', error: 'target-missing' }]);
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: true });
  });

  it('failed ACK丢失也不能重新打开会话或重新提交', async () => {
    ackOutbox.mockResolvedValue({ status: 'error' });
    await run();
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: false, ack: { status: 'failed', error: 'target-missing' } });
    expect(ackOutbox.mock.calls.every(call => call[2].items[0].status === 'failed')).toBe(true);
  });

  it('空outbox仍可结清之前的notFound，保留防重墓碑', async () => {
    ackOutbox.mockResolvedValueOnce({ status: 'error' });
    await run();
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: true, ack: { status: 'failed' } });
  });
});
