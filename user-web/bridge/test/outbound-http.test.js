import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as http from '../src/core/http-ingest.js';

const scope = { serverUrl: 'https://server.example', tenantCode: 'tenant-a', channel: 'douyin', accountId: 'account-a', token: 'identify' };
const claim = { tenant_id: 7, platform: 'douyin', account_id: 'account-a', msg_id: 'm', conversation_id: 'original-group', claimed_at: '2026-12-02T01:00:00.123456789Z', push_attempts: 2 };
const response = body => ({ ok: true, status: 200, text: async () => JSON.stringify(body), json: async () => body });

beforeEach(() => { globalThis.fetch = vi.fn(async () => response({ code: 0, data: { granted: true } })); });
afterEach(() => { vi.restoreAllMocks(); });

describe('下行v4传输', () => {
  it('GET声明v4且保留账号与租户查询范围', async () => {
    await http.getOutbox(scope);
    const url = new URL(fetch.mock.calls[0][0]);
    expect(url.searchParams.get('v')).toBe('4');
    expect(url.searchParams.get('account_id')).toBe(scope.accountId);
    expect(url.searchParams.get('tenant_code')).toBe(scope.tenantCode);
    expect(url.href).not.toContain(scope.token);
  });

  it('许可只请求一次并逐字保留原始claim', async () => {
    await expect(http.commitOutbox(scope, claim)).resolves.toBe(true);
    expect(fetch).toHaveBeenCalledTimes(1);
    const [url, options] = fetch.mock.calls[0];
    expect(new URL(url).pathname).toBe('/api/channelbus/outbox/commit');
    expect(JSON.parse(options.body)).toEqual({ v: 4, ...claim });
    expect(options.headers['X-Channel-Identify-Code']).toBe(scope.token);
  });

  it.each([null, {}, { status: 'ok', granted: true }, { code: 0, data: { granted: false } }])('畸形或拒绝许可不授权：%o', async body => {
    fetch.mockResolvedValue(response(body));
    await expect(http.commitOutbox(scope, claim)).rejects.toThrow();
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it('许可响应丢失不自动重试', async () => {
    fetch.mockRejectedValue(new Error('connection lost'));
    await expect(http.commitOutbox(scope, claim)).rejects.toThrow();
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it('同批ACK保留每条原始状态、错误与完整claim', async () => {
    const items = [{ ...claim, status: 'failed', error: 'target-missing' }, { ...claim, conversation_id: 'other', status: 'unknown', error: 'timeout' }];
    await http.ackOutbox(scope, ['m', 'm'], { items });
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({ v: 4, items });
  });

  it('缺scope或逐项status的ACK不能降级为legacy', async () => {
    await expect(http.ackOutbox(scope, ['m'], { conversationId: 'original-group', status: 'failed' })).resolves.toMatchObject({ status: 'error' });
    await expect(http.ackOutbox(scope, ['m'], { items: [claim] })).resolves.toMatchObject({ status: 'error' });
    expect(fetch).not.toHaveBeenCalled();
  });

  it('取消悬挂许可时及时结束且不重试', async () => {
    const controller = new AbortController();
    fetch.mockImplementation(() => new Promise(() => {}));
    const pending = http.commitOutbox(scope, claim, { signal: controller.signal });
    await vi.waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
    controller.abort();
    await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});
