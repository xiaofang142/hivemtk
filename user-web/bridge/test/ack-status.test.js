import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { ackOutbox } from '../src/core/http-ingest.js';
import { deliveryClaim, deliveryScope } from './helpers/outbound-delivery.js';

beforeEach(() => vi.stubGlobal('fetch', vi.fn(async () => new Response('{"status":"ok"}', { status: 200 }))));
afterEach(() => vi.unstubAllGlobals());

describe('ackOutbox v4 逐项终态', () => {
  it.each(['delivered', 'failed', 'unknown'])('%s 明确写入完整claim且保留纳秒栅栏', async status => {
    const item = { ...deliveryClaim(), status, error: 'original-reason' };
    await ackOutbox(deliveryScope, [item.msg_id], { items: [item] });
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({ v: 4, items: [item] });
  });

  it.each([{}, { status: 'failed' }, { conversationId: 'c1' },
    { items: [{ msg_id: 'm1', conversation_id: 'c1', status: 'failed' }] },
    { items: [deliveryClaim()] }, { items: [{ ...deliveryClaim(), status: 'pending' }] },
  ])('缺少claim或明确终态时拒绝请求，不回退legacy：%o', async options => {
    await expect(ackOutbox(deliveryScope, ['m1'], options)).resolves.toEqual({ status: 'error' });
    expect(fetch).not.toHaveBeenCalled();
  });
});
