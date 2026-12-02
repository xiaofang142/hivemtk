import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { pollDownlink } from '../src/core/downlink.js';
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, permittedSend, terminalAck } from './helpers/outbound-delivery.js';

let store;
let sendOutbound;
const run = options => pollDownlink(deliveryScope.channel, deliveryScope.accountId, async () => deliveryScope,
  { sendOutbound, rateRetryWaitMs: 1, ...options });

beforeEach(() => {
  vi.clearAllMocks();
  installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  sendOutbound = vi.fn(permittedSend);
  getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow()] });
  commitOutbox.mockResolvedValue(true);
  ackOutbox.mockImplementation(terminalAck);
});
afterEach(() => vi.unstubAllGlobals());

describe('downlink 耐久交付与会话分派', () => {
  it('成功发送落盘完整终态，取得许可后才确认delivered', async () => {
    await run();
    expect(sendOutbound).toHaveBeenCalledExactlyOnceWith('你好', 'c1', expect.objectContaining({ accountId: 'acc1' }));
    expect(commitOutbox).toHaveBeenCalledTimes(1);
    expect(await store.get(deliveryClaim())).toMatchObject({ phase: 'terminal', settled: true,
      ack: { ...deliveryClaim(), status: 'delivered' } });
  });

  it('同一行重推只能重发原ACK，不能再次提交', async () => {
    await run();
    await run();
    expect(sendOutbound).toHaveBeenCalledTimes(1);
    expect(commitOutbox).toHaveBeenCalledTimes(1);
    expect(ackOutbox).toHaveBeenCalledTimes(2);
    expect(ackOutbox.mock.calls.map(call => call[2].items)).toEqual([
      [{ ...deliveryClaim(), status: 'delivered' }], [{ ...deliveryClaim(), status: 'delivered' }],
    ]);
  });

  it('许可前明确失败写failed，重复投递不会重新执行', async () => {
    sendOutbound.mockResolvedValue({ ok: false, error: 'input-missing' });
    await run();
    await run();
    expect(sendOutbound).toHaveBeenCalledTimes(1);
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'failed', error: 'input-missing' }, settled: true });
  });

  it.each([false, true])('执行器返回unknown时原样保存且不因rateLimited=%s重试', async rateLimited => {
    sendOutbound.mockResolvedValue({ ok: false, unknown: true, rateLimited, error: 'media-outcome-unknown' });
    await run();
    await run();
    expect(sendOutbound).toHaveBeenCalledTimes(1);
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: true,
      ack: { ...deliveryClaim(), status: 'unknown', error: 'media-outcome-unknown' } });
    expect(ackOutbox.mock.calls.every(call => call[2].items[0].status === 'unknown')).toBe(true);
  });

  it('发送成功而ACK丢失，下一轮只恢复相同的终态信封', async () => {
    ackOutbox.mockResolvedValue({ status: 'error' });
    await run();
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'delivered' }, settled: false });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    ackOutbox.mockImplementation(terminalAck);
    await run();
    expect(sendOutbound).toHaveBeenCalledTimes(1);
    expect(ackOutbox).toHaveBeenCalledTimes(2);
    expect(ackOutbox.mock.calls[0][2].items).toEqual(ackOutbox.mock.calls[1][2].items);
    expect(await store.get(deliveryClaim())).toMatchObject({ settled: true });
  });

  it('空内容既不执行，也不申请许可或生成ACK', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ content: '' })] });
    await run();
    expect(sendOutbound).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox).not.toHaveBeenCalled();
    expect(await store.list()).toEqual([]);
  });

  it('同ID不同会话独立提交，ACK保留各自完整claim', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow(), deliveryRow({ conversation_id: 'c2' })] });
    await run();
    expect(sendOutbound.mock.calls.map(call => call[1])).toEqual(['c1', 'c2']);
    expect((await store.list()).map(record => record.claim.conversation_id).sort()).toEqual(['c1', 'c2']);
    expect(ackOutbox.mock.calls.map(call => call[2].items[0].conversation_id)).toEqual(['c1', 'c2']);
  });

  it('跨轮次出现同ID的新会话仍可提交', async () => {
    await run();
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ conversation_id: 'c2' })] });
    await run();
    expect(sendOutbound.mock.calls.map(call => call[1])).toEqual(['c1', 'c2']);
    expect(commitOutbox).toHaveBeenCalledTimes(2);
  });

  it('多会话文案逐条进入对应目标，提交不重叠', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ content: '回复A' }),
      deliveryRow({ msg_id: 'm2', conversation_id: 'c2', content: '回复B' })] });
    let active = 0;
    sendOutbound.mockImplementation(async (...args) => {
      active++;
      expect(active).toBe(1);
      await permittedSend(...args);
      active--;
      return { ok: true };
    });
    await run();
    expect(sendOutbound.mock.calls.map(call => call.slice(0, 2))).toEqual([['回复A', 'c1'], ['回复B', 'c2']]);
    expect(ackOutbox).toHaveBeenCalledTimes(2);
  });

  it('会话A持续限速只在许可前有限重试，会话B仍正常提交', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow(),
      deliveryRow({ msg_id: 'm2', conversation_id: 'c2' }), deliveryRow({ msg_id: 'm3', conversation_id: 'c2' })] });
    sendOutbound.mockImplementation((text, target, options) => target === 'c1'
      ? Promise.resolve({ ok: false, rateLimited: true }) : permittedSend(text, target, options));
    await run();
    expect(sendOutbound.mock.calls.filter(call => call[1] === 'c1')).toHaveLength(4);
    expect(sendOutbound.mock.calls.filter(call => call[1] === 'c2')).toHaveLength(2);
    expect(commitOutbox).toHaveBeenCalledTimes(2);
    expect(ackOutbox.mock.calls.map(call => call[2].items[0].status)).toEqual(['failed', 'delivered', 'delivered']);
  });
});
