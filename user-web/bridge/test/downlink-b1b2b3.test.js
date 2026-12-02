import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', async importOriginal => ({ ...await importOriginal(),
  getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { pollDownlink } from '../src/core/downlink.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, permittedSend, terminalAck } from './helpers/outbound-delivery.js';

beforeEach(() => {
  vi.clearAllMocks();
  installDeliveryStorage();
  getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow()] });
  ackOutbox.mockImplementation(terminalAck);
  commitOutbox.mockResolvedValue(true);
});
afterEach(() => vi.unstubAllGlobals());

describe('下行逐条完整claim ACK', () => {
  it('普通消息的许可与ACK使用同一数据库claim', async () => {
    await pollDownlink('douyin', 'acc1', async () => deliveryScope, { sendOutbound: permittedSend });
    expect(commitOutbox.mock.calls[0][1]).toEqual(deliveryClaim());
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...deliveryClaim(), status: 'delivered' }]);
  });

  it('DM重映射只改变发送目标，许可及ACK仍使用原始会话', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ receiver_id: 'member7', extra: { dm_target: 'member' } })] });
    const send = vi.fn(permittedSend);
    await pollDownlink('douyin', 'acc1', async () => deliveryScope, { sendOutbound: send });
    expect(send.mock.calls[0][1]).toBe('member7');
    expect(commitOutbox.mock.calls[0][1].conversation_id).toBe('c1');
    expect(ackOutbox.mock.calls[0][2].items[0].conversation_id).toBe('c1');
  });

  it.each([undefined, ''])('缺少原始会话%s不回退legacy协议', async conversation_id => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ conversation_id })] });
    const send = vi.fn(permittedSend);
    await pollDownlink('douyin', 'acc1', async () => deliveryScope, { sendOutbound: send });
    expect(send).not.toHaveBeenCalled();
    expect(ackOutbox).not.toHaveBeenCalled();
  });

  it('耐久恢复透传原会话、原栅栏、原终态及原因', async () => {
    await new OutboundDeliveryStore(deliveryScope).save(deliveryClaim(), { phase: 'terminal', status: 'unknown', error: 'connection-lost' });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    await pollDownlink('douyin', 'acc1', async () => deliveryScope);
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...deliveryClaim(), status: 'unknown', error: 'connection-lost' }]);
  });
});

describe('ACK真实HTTP请求形状', () => {
  beforeEach(() => vi.stubGlobal('fetch', vi.fn(async () => new Response('{"status":"ok"}', { status: 200 }))));

  it('逐项保留不同会话、终态、错误和纳秒精度，顶层仅含v4与items', async () => {
    const real = await vi.importActual('../src/core/http-ingest.js');
    const items = [{ ...deliveryClaim(), status: 'delivered' },
      { ...deliveryClaim({ msg_id: 'm2', conversation_id: 'c2' }), status: 'failed', error: 'target-missing' },
      { ...deliveryClaim({ msg_id: 'm3', conversation_id: 'c3' }), status: 'unknown', error: 'connection-lost' }];
    await real.ackOutbox(deliveryScope, ['m1', 'm2', 'm3'], { items });
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({ v: 4, items });
  });

  it.each([{}, { conversationId: 'c1' }, { conversationId: '_unknown_' },
    { items: [{ msg_id: 'm1', conversation_id: 'c1', status: 'delivered' }] },
    { items: [{ ...deliveryClaim(), status: 'delivered', account_id: 'other' }] },
  ])('残缺或跨scope输入不产生HTTP请求：%o', async options => {
    const real = await vi.importActual('../src/core/http-ingest.js');
    expect(await real.ackOutbox(deliveryScope, ['m1'], options)).toEqual({ status: 'error' });
    expect(fetch).not.toHaveBeenCalled();
  });
});
