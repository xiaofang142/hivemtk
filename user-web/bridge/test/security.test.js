import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { pollDownlink, drainPendingAcks } from '../src/core/downlink.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, permittedSend, terminalAck } from './helpers/outbound-delivery.js';

let store;
let send;
const run = (scope = deliveryScope) => pollDownlink(scope.channel, scope.accountId, async () => scope, { sendOutbound: send });

beforeEach(() => {
  vi.clearAllMocks();
  installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  send = vi.fn(permittedSend);
  getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow()] });
  commitOutbox.mockResolvedValue(true);
  ackOutbox.mockImplementation(terminalAck);
});
afterEach(() => vi.unstubAllGlobals());

describe('下行身份隔离与拒绝边界', () => {
  it.each(['not_in_scope', 'not_found', 'stale_claim', 'unknown_future_state'])('%s不能结清或触发重新发送', async status => {
    ackOutbox.mockResolvedValue({ status: 'ok', items: [{ msg_id: 'm1', conversation_id: 'c1', status }] });
    await run();
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(commitOutbox).toHaveBeenCalledTimes(1);
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: false, ack: { status: 'delivered' } });
    expect(ackOutbox.mock.calls.every(call => call[0].accountId === 'acc1'
      && call[2].items[0].account_id === 'acc1')).toBe(true);
  });

  it.each(['acked', 'duplicate'])('%s只结清匹配消息和会话的原终态', async status => {
    ackOutbox.mockResolvedValue({ status: 'ok', items: [{ msg_id: 'm1', conversation_id: 'c1', status, terminal_status: 'delivered' }] });
    await run();
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: true });
    await drainPendingAcks('douyin', deliveryScope);
    expect(ackOutbox).toHaveBeenCalledTimes(1);
  });

  it.each([{ conversation_id: 'other' }, { account_id: 'other' }, { tenant_id: 8 },
    { claimed_at: '2026-12-02T01:00:00.123456788Z' }, { push_attempts: 3 },
  ])('ACK身份或栅栏不匹配保留原记录：%o', async patch => {
    ackOutbox.mockResolvedValue({ status: 'ok', items: [{ ...deliveryClaim(), status: 'acked', ...patch }] });
    await run();
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: false });
  });

  it.each([{}, { items: [] }, { items: [{ msg_id: 'm1', status: 'acked' }] },
    { items: [{ msg_id: 'm1', conversation_id: 'c1', status: 'acked' }, { msg_id: 'm1', conversation_id: 'c1', status: 'acked' }] },
  ])('缺失或重复ACK项不能结清：%o', async response => {
    ackOutbox.mockResolvedValue({ status: 'ok', ...response });
    await run();
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: false });
  });

  it.each([{ channel: 'xhs' }, { accountId: 'acc2' }, { tenantCode: 'tenant-b' },
    { serverUrl: 'http://other.example' },
  ])('恢复不会将原ACK转投另一个scope：%o', async patch => {
    await store.save(deliveryClaim(), { phase: 'terminal', status: 'unknown' });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    await run({ ...deliveryScope, ...patch });
    expect(ackOutbox).not.toHaveBeenCalled();
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: false });
  });

  it('同ID跨渠道、账号、服务端、租户独立落盘', async () => {
    for (const patch of [{}, { channel: 'xhs' }, { accountId: 'acc2' }, { tenantCode: 'tenant-b' }, { serverUrl: 'http://other.example' }]) {
      const scope = { ...deliveryScope, ...patch };
      getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ platform: scope.channel, account_id: scope.accountId })] });
      await run(scope);
      expect(await new OutboundDeliveryStore(scope).list()).toHaveLength(1);
    }
    expect(send).toHaveBeenCalledTimes(5);
  });

  it.each([{ account_id: 'other' }, { platform: 'xhs' }, { tenant_id: 0 }, { push_attempts: 0 }, { claimed_at: '' }])('无效claim不进入提交或ACK：%o', async patch => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow(patch)] });
    await run();
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox).not.toHaveBeenCalled();
  });
});
