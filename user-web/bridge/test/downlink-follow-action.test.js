import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { FOLLOW_ACTION_MSG_TYPE, pollDownlink } from '../src/core/downlink.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';
import { deliveryClaim, deliveryRow, deliveryScope, installDeliveryStorage, permittedSend, terminalAck } from './helpers/outbound-delivery.js';

let follow;
let send;
let store;
const run = options => pollDownlink('douyin', 'acc1', async () => deliveryScope,
  { followAction: follow, sendOutbound: send, rateRetryWaitMs: 1, ...options });

beforeEach(() => {
  vi.clearAllMocks();
  installDeliveryStorage();
  store = new OutboundDeliveryStore(deliveryScope);
  getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ msg_type: FOLLOW_ACTION_MSG_TYPE, content: '' })] });
  ackOutbox.mockImplementation(terminalAck);
  commitOutbox.mockResolvedValue(true);
  send = vi.fn(permittedSend);
  follow = vi.fn(async (_target, options) => { await options.beforeCommit(); return { ok: true }; });
});
afterEach(() => vi.unstubAllGlobals());

describe('follow_user耐久交付', () => {
  it('关注取得一次许可，完整传递账号与取消上下文，重复行不再点击', async () => {
    await run();
    await run();
    expect(follow).toHaveBeenCalledExactlyOnceWith('c1', expect.objectContaining({ accountId: 'acc1',
      signal: expect.any(AbortSignal), beforeCommit: expect.any(Function), assertIdentity: expect.any(Function) }));
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).toHaveBeenCalledTimes(1);
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'delivered' }, settled: true });
  });

  it('许可前找不到关注按钮记录failed并保留原因', async () => {
    follow.mockResolvedValue({ ok: false, error: 'follow_button_not_found' });
    await run();
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...deliveryClaim(), status: 'failed', error: 'follow_button_not_found' }]);
    expect(commitOutbox).not.toHaveBeenCalled();
  });

  it('持续限速只在许可前重试四次，随后failed而非无限重推', async () => {
    follow.mockResolvedValue({ ok: false, rateLimited: true });
    await run();
    await run();
    expect(follow).toHaveBeenCalledTimes(4);
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'failed' } });
  });

  it.each(['disabled', 'busy', 'cooldown'])('%s跳过按failed收口，不能冒认delivered', async skipped => {
    follow.mockResolvedValue({ ok: false, skipped });
    await run();
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'failed', error: skipped } });
    expect(commitOutbox).not.toHaveBeenCalled();
  });

  it('已经关注也必须完成当前claim许可才能确认delivered', async () => {
    follow.mockImplementation(async (_target, options) => { await options.beforeCommit(); return { ok: true, skipped: 'already_followed' }; });
    await run();
    expect(commitOutbox).toHaveBeenCalledTimes(1);
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'delivered' } });
  });

  it('绕过许可直接返回already_followed不能伪造delivered', async () => {
    follow.mockResolvedValue({ ok: true, skipped: 'already_followed' });
    await run();
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'unknown', error: 'commit-not-invoked' } });
  });

  it('没有执行器时不记录已完成、不申请许可、不ACK', async () => {
    await run({ followAction: undefined });
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox).not.toHaveBeenCalled();
    expect(await store.list()).toEqual([]);
  });

  it('混合批次先处理文本再处理关注，两者分别申请许可', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [deliveryRow({ msg_type: FOLLOW_ACTION_MSG_TYPE, content: '' }),
      deliveryRow({ msg_id: 'm2', conversation_id: 'c2', content: 'AI回复' })] });
    await run();
    expect(send).toHaveBeenCalledExactlyOnceWith('AI回复', 'c2', expect.any(Object));
    expect(send.mock.invocationCallOrder[0]).toBeLessThan(follow.mock.invocationCallOrder[0]);
    expect(commitOutbox).toHaveBeenCalledTimes(2);
    expect(ackOutbox.mock.calls.map(call => call[2].items[0].msg_id)).toEqual(['m2', 'm1']);
  });

  it('申请许可后返回限速也不能再次执行关注', async () => {
    follow.mockImplementation(async (_target, options) => { await options.beforeCommit(); return { ok: false, rateLimited: true }; });
    await run();
    await run();
    expect(follow).toHaveBeenCalledTimes(1);
    expect(await store.get(deliveryClaim())).toMatchObject({ ack: { status: 'unknown' } });
  });
});
