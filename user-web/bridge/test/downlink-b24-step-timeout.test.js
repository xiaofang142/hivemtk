import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { pollDownlink } from '../src/core/downlink.js';
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { abortableSleep } from '../src/core/abort.js';
import { outboundStepTimeoutMs } from '../src/core/constants.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, terminalAck } from './helpers/outbound-delivery.js';

let send;
let store;
const run = () => pollDownlink('douyin', 'acc1', async () => deliveryScope, { sendOutbound: send, sendOutboundTimeoutMs: 50 });

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ content: 'hi' })] });
  ackOutbox.mockImplementation(terminalAck);
  commitOutbox.mockResolvedValue(true);
});
afterEach(() => { vi.clearAllTimers(); vi.useRealTimers(); vi.unstubAllGlobals(); });

describe('下行有界超时包含回查预算', () => {
  it('发送超过打字预算但落在回查切片内仍只确认一次delivered', async () => {
    send = vi.fn(async (_text, _target, options) => {
      await options.beforeCommit();
      await abortableSleep(700, options.signal);
      return { ok: true, sendVerified: true };
    });
    const pending = run();
    await vi.advanceTimersByTimeAsync(700);
    await pending;
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...deliveryClaim(), status: 'delivered' }]);
    expect(send).toHaveBeenCalledTimes(1);
  });

  it('许可前永久等待会在总预算到期时取消并耐久记录failed', async () => {
    let signal;
    send = vi.fn((_text, _target, options) => { signal = options.signal; return new Promise(() => {}); });
    const pending = run();
    await vi.advanceTimersByTimeAsync(outboundStepTimeoutMs('hi', 50) - 1);
    expect(ackOutbox).not.toHaveBeenCalled();
    expect(signal.aborted).toBe(false);
    await vi.advanceTimersByTimeAsync(1);
    await pending;
    expect(signal.aborted).toBe(true);
    expect(await store.get(deliveryClaim())).toMatchObject({ phase: 'terminal', ack: { status: 'failed', error: 'operation-timeout' } });
    expect(commitOutbox).not.toHaveBeenCalled();
  });

  it('许可后永久等待记unknown，下一轮只能补相同ACK', async () => {
    send = vi.fn(async (_text, _target, options) => { await options.beforeCommit(); return new Promise(() => {}); });
    const pending = run();
    await vi.advanceTimersByTimeAsync(outboundStepTimeoutMs('hi', 50));
    await pending;
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'unknown', error: 'operation-timeout' } });
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(commitOutbox).toHaveBeenCalledTimes(1);
  });

  it('已提交但没有及时看到气泡不触发第二次发送', async () => {
    send = vi.fn(async (_text, _target, options) => { await options.beforeCommit(); return { ok: true, sendVerified: false }; });
    await run();
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'delivered' }, settled: true });
  });
});
