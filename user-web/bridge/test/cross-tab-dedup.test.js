import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { pollDownlink, withOutboundLock } from '../src/core/downlink.js';
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, permittedSend, terminalAck } from './helpers/outbound-delivery.js';

let store;
const run = sendOutbound => pollDownlink('douyin', 'acc1', async () => deliveryScope, { sendOutbound });

beforeEach(() => {
  vi.clearAllMocks();
  installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow()] });
  ackOutbox.mockImplementation(terminalAck);
  commitOutbox.mockResolvedValue(true);
});
afterEach(() => vi.unstubAllGlobals());

function installLocks() {
  const tails = new Map();
  const request = vi.fn((name, _options, operation) => {
    const pending = (tails.get(name) || Promise.resolve()).catch(() => {}).then(operation);
    tails.set(name, pending);
    return pending;
  });
  vi.stubGlobal('navigator', { locks: { request } });
  return request;
}

describe('跨tab耐久交付隔离', () => {
  it('另一个tab刚写入的终态会在执行前读取，只恢复原ACK', async () => {
    const otherTab = new OutboundDeliveryStore(deliveryScope);
    await otherTab.save(deliveryClaim(), { phase: 'terminal', status: 'unknown', error: 'interrupted-commit-attempted', settled: true });
    const send = vi.fn(permittedSend);
    await run(send);
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox.mock.calls[0][2].items[0]).toMatchObject({ ...deliveryClaim(), status: 'unknown' });
  });

  it('逐记录写入不会覆盖另一个tab的记录', async () => {
    await new OutboundDeliveryStore(deliveryScope).save(deliveryClaim({ msg_id: 'other' }),
      { phase: 'terminal', status: 'delivered', settled: true });
    await run(permittedSend);
    expect((await store.list()).map(record => record.claim.msg_id).sort()).toEqual(['m1', 'other']);
  });

  it('原生锁按完整scope和消息会话键串行化同一行', async () => {
    const request = installLocks();
    const send = vi.fn(permittedSend);
    await Promise.all([run(send), run(send)]);
    expect(send).toHaveBeenCalledTimes(1);
    expect(commitOutbox).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalled();
    expect(request.mock.calls.every(call => call[0] === `bridge-outbound:${store.key(deliveryClaim())}`)).toBe(true);
  });

  it('没有原生锁时同一上下文仍保持排队', async () => {
    vi.stubGlobal('navigator', {});
    const order = [];
    let release;
    let markStarted;
    const started = new Promise(resolve => { markStarted = resolve; });
    const first = withOutboundLock('same', async () => {
      order.push('first-start');
      await new Promise(resolve => { release = resolve; markStarted(); });
      order.push('first-end');
    });
    await started;
    const second = withOutboundLock('same', async () => { order.push('second'); });
    expect(order).toEqual(['first-start']);
    release();
    await Promise.all([first, second]);
    expect(order).toEqual(['first-start', 'first-end', 'second']);
  });

  it('原生锁拒绝取消后的等待，操作不会执行', async () => {
    const controller = new AbortController();
    controller.abort();
    const operation = vi.fn();
    await expect(withOutboundLock('same', operation, controller.signal)).rejects.toMatchObject({ name: 'AbortError' });
    expect(operation).not.toHaveBeenCalled();
  });
});
