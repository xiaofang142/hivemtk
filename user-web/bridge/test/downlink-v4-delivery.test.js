import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/core/http-ingest.js', () => ({ getOutbox: vi.fn(), ackOutbox: vi.fn(), commitOutbox: vi.fn() }));
import { getOutbox, ackOutbox, commitOutbox } from '../src/core/http-ingest.js';
import { pollDownlink } from '../src/core/downlink.js';
import { OutboundDeliveryStore } from '../src/core/outbound-delivery-store.js';

const claim = { tenant_id: 7, platform: 'douyin', account_id: 'account-a', msg_id: 'same', conversation_id: 'original-group', claimed_at: '2026-12-02T01:00:00.123456789Z', push_attempts: 2 };
let data;
let cfg;
let send;
const scope = () => ({ ...cfg, channel: 'douyin', accountId: 'account-a' });
const row = patch => ({ ...claim, content: '你好😀', ...patch });
const records = () => Object.values(data).filter(value => value?.v === 4);
const run = options => pollDownlink('douyin', 'account-a', async () => ({ ...cfg }), { sendOutbound: send, ...options });

beforeEach(() => {
  vi.clearAllMocks();
  data = {};
  cfg = { serverUrl: 'https://server.example', token: 'identify', tenantCode: 'tenant-a' };
  vi.stubGlobal('chrome', { storage: { local: {
    get: vi.fn(async keys => keys == null ? structuredClone(data) : Object.fromEntries(keys.map(key => [key, structuredClone(data[key])]))),
    set: vi.fn(async patch => { Object.assign(data, structuredClone(patch)); }),
    remove: vi.fn(async keys => { for (const key of keys) delete data[key]; }),
  } } });
  getOutbox.mockResolvedValue({ v: 4, status: 'ok', messages: [row()] });
  ackOutbox.mockImplementation(async (_scope, _ids, { items }) => ({ status: 'ok', items: items.map(item => ({ msg_id: item.msg_id, conversation_id: item.conversation_id, status: 'acked' })) }));
  commitOutbox.mockResolvedValue(true);
  send = vi.fn(async (_text, _conv, opts) => { await opts.beforeCommit({ signal: opts.signal }); return { ok: true }; });
});

afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); });

describe('v4下行耐久交付', () => {
  it('许可前落盘、不可逆动作前再落盘、ACK保留原始DB会话与claim', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [row({ receiver_id: 'member', extra: { dm_target: 'member' } })] });
    commitOutbox.mockImplementation(async (_scope, current) => {
      expect(current).toEqual(claim);
      expect(records()[0].phase).toBe('permit-requested');
      return true;
    });
    let clicks = 0;
    send.mockImplementation(async (_text, conv, opts) => {
      expect(conv).toBe('member');
      await opts.beforeCommit({ signal: opts.signal });
      expect(records()[0].phase).toBe('commit-attempted');
      clicks++;
      return { ok: true };
    });
    await run();
    expect(clicks).toBe(1);
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...claim, status: 'delivered' }]);
    expect(records()[0]).toMatchObject({ phase: 'terminal', settled: true, ack: { status: 'delivered' } });
  });

  it.each(['failed', 'unknown', 'delivered'])('重启只重试原始%s信封且不重新提交', async status => {
    await new OutboundDeliveryStore(scope()).save(claim, { phase: 'terminal', status, error: 'original-reason' });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    await run();
    expect(ackOutbox.mock.calls[0][2].items).toEqual([{ ...claim, status, error: 'original-reason' }]);
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
  });

  it.each(['prepared', 'permit-requested', 'commit-attempted'])('中断的%s记录不能重新提交', async phase => {
    await new OutboundDeliveryStore(scope()).save(claim, { phase });
    await run();
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox.mock.calls[0][2].items[0]).toMatchObject({ ...claim, status: phase === 'prepared' ? 'failed' : 'unknown' });
  });

  it('ACK失败与重复投递只能补原信封', async () => {
    ackOutbox.mockResolvedValue({ status: 'error' });
    await run();
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(commitOutbox).toHaveBeenCalledTimes(1);
    expect(ackOutbox.mock.calls.every(call => JSON.stringify(call[2].items) === JSON.stringify([{ ...claim, status: 'delivered' }]))).toBe(true);
  });

  it('同ID跨会话与账号不相互去重', async () => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [row(), row({ conversation_id: 'other' })] });
    await run();
    getOutbox.mockResolvedValue({ status: 'ok', messages: [row({ account_id: 'account-b' })] });
    await pollDownlink('douyin', 'account-b', async () => cfg, { sendOutbound: send });
    expect(send).toHaveBeenCalledTimes(3);
    expect(records()).toHaveLength(3);
  });

  it.each([{ tenant_id: 0 }, { account_id: 'other' }, { claimed_at: '' }, { push_attempts: 0 }])('无效scope或claim不发送也不降级ACK：%o', async patch => {
    getOutbox.mockResolvedValue({ status: 'ok', messages: [row(patch)] });
    await run();
    expect(send).not.toHaveBeenCalled();
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(ackOutbox).not.toHaveBeenCalled();
  });

  it('存储失败时不申请许可', async () => {
    chrome.storage.local.set.mockRejectedValue(new Error('quota exceeded'));
    await run().catch(() => {});
    expect(commitOutbox).not.toHaveBeenCalled();
    expect(send).not.toHaveBeenCalled();
  });

  it('许可响应丢失记unknown且不重复申请', async () => {
    commitOutbox.mockRejectedValue(new Error('connection lost'));
    await run();
    await run();
    expect(commitOutbox).toHaveBeenCalledTimes(1);
    expect(records()[0].ack.status).toBe('unknown');
  });

  it('许可等待期间配置变化阻止不可逆动作', async () => {
    let clicks = 0;
    commitOutbox.mockImplementation(async () => { cfg.tenantCode = 'tenant-b'; return true; });
    send.mockImplementation(async (_text, _conv, opts) => { await opts.beforeCommit(); clicks++; return { ok: true }; });
    await run();
    expect(clicks).toBe(0);
    expect(records()[0].ack.status).toBe('unknown');
  });

  it('超时后迟到hook不能申请许可或点击', async () => {
    vi.useFakeTimers();
    let late;
    let clicks = 0;
    send.mockImplementation((_text, _conv, opts) => new Promise(resolve => { late = async () => {
      await opts.beforeCommit(); clicks++; resolve({ ok: true });
    }; }));
    const pending = run({ sendOutboundTimeoutMs: 20 });
    await vi.advanceTimersByTimeAsync(10000);
    await pending;
    await expect(late()).rejects.toThrow();
    expect(clicks).toBe(0);
    expect(commitOutbox).not.toHaveBeenCalled();
  });

  it('beforeCommit不能重复使用', async () => {
    let denied;
    send.mockImplementation(async (_text, _conv, opts) => {
      await opts.beforeCommit();
      try { await opts.beforeCommit(); } catch (error) { denied = error; }
      return { ok: true };
    });
    await run();
    expect(denied).toBeInstanceOf(Error);
    expect(commitOutbox).toHaveBeenCalledTimes(1);
  });

  it('不可逆动作后的存储失败仍由提交记录防止重发', async () => {
    send.mockImplementation(async (_text, _conv, opts) => {
      await opts.beforeCommit();
      chrome.storage.local.set.mockRejectedValueOnce(new Error('disk unavailable'));
      return { ok: true };
    });
    await run().catch(() => {});
    await run();
    expect(send).toHaveBeenCalledTimes(1);
    expect(records()[0].ack.status).toBe('unknown');
  });

  it('缺少ACK会话的同ID响应不能结清记录', async () => {
    ackOutbox.mockResolvedValue({ status: 'ok', items: [{ msg_id: claim.msg_id, status: 'acked' }] });
    await run();
    expect(records()[0].settled).toBe(false);
  });

  it.each(['failed', 'unknown'])('服务端首次%s终态回执能结清原始信封', async status => {
    await new OutboundDeliveryStore(scope()).save(claim, { phase: 'terminal', status });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    ackOutbox.mockResolvedValue({ status: 'ok', items: [{ msg_id: claim.msg_id,
      conversation_id: claim.conversation_id, status, terminal_status: status }] });
    await run();
    expect(records()[0].settled).toBe(true);
  });

  it('服务端返回不同终态不能结清原始信封', async () => {
    await new OutboundDeliveryStore(scope()).save(claim, { phase: 'terminal', status: 'failed' });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    ackOutbox.mockResolvedValue({ status: 'ok', items: [{ msg_id: claim.msg_id,
      conversation_id: claim.conversation_id, status: 'unknown', terminal_status: 'unknown' }] });
    await run();
    expect(records()[0].settled).toBe(false);
  });

  it.each(['failed', 'unknown'])('缺少终态字段的acked不能结清%s记录', async status => {
    await new OutboundDeliveryStore(scope()).save(claim, { phase: 'terminal', status });
    getOutbox.mockResolvedValue({ status: 'ok', messages: [] });
    ackOutbox.mockResolvedValue({ status: 'ok', items: [{ msg_id: claim.msg_id,
      conversation_id: claim.conversation_id, status: 'acked' }] });
    await run();
    expect(records()[0].settled).toBe(false);
  });
});
