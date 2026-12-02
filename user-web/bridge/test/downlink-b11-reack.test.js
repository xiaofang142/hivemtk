import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { pollDownlink, dmAwareConvId } from '../src/core/downlink.js';
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, permittedSend, terminalAck } from './helpers/outbound-delivery.js';

let store;
let send;
const run = () => pollDownlink('douyin', 'acc1', async () => deliveryScope, { sendOutbound: send });

beforeEach(() => {
  vi.clearAllMocks();
  installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  send = vi.fn(permittedSend);
  getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
  ackOutbox.mockImplementation(terminalAck);
  commitOutbox.mockResolvedValue(true);
});
afterEach(() => vi.unstubAllGlobals());

describe('主动私信目标与原始claim分离', () => {
  it.each([{ dm_target: 'member' }, '{"dm_target":"member"}'])('成员私信使用receiver_id：%o', extra => {
    expect(dmAwareConvId({ receiver_id: 'member7', extra }, 'group9')).toBe('member7');
  });

  it.each([{ receiver_id: 'u1', extra: { dm_target: 'conv' } },
    { receiver_id: 'u1', extra: '{bad json' }, { extra: { dm_target: 'member' } },
    { receiver_id: 'c1', extra: { dm_target: 'member' } },
  ])('没有有效成员重映射则保持原会话：%o', row => {
    expect(dmAwareConvId(row, 'c1')).toBe('c1');
  });

  it('已结清行补原始ACK，新行继续取得许可并发送', async () => {
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'delivered', settled: true });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow(), deliveryRow({ msg_id: 'm2', conversation_id: 'c2' })] });
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(send.mock.calls[0][1]).toBe('c2');
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...deliveryClaim(), status: 'delivered' }]);
    expect(ackOutbox).toHaveBeenCalledTimes(2);
  });

  it('成员DM恢复依然使用原始数据库会话和纳秒栅栏', async () => {
    const claim = deliveryClaim({ conversation_id: 'group9' });
    await store.save(claim, { phase: 'terminal', status: 'unknown', target: 'member7', settled: true });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ ...claim, receiver_id: 'member7', extra: { dm_target: 'member' } })] });
    await run();
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...claim, status: 'unknown' }]);
  });

  it('补确认失败保留原会话与终态，下一轮空outbox仍能恢复', async () => {
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'failed', error: 'target-missing' });
    ackOutbox.mockResolvedValue({ status: 'error' });
    await run();
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: false });
    ackOutbox.mockImplementation(terminalAck);
    await run();
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: true });
    expect(ackOutbox.mock.calls[0][2].items).toEqual(ackOutbox.mock.calls[1][2].items);
    expect(send).not.toHaveBeenCalled();
  });

  it('缺少会话归属的行不发送也不降级ACK', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ conversation_id: undefined })] });
    await run();
    expect(send).not.toHaveBeenCalled();
    expect(ackOutbox).not.toHaveBeenCalled();
  });
});
