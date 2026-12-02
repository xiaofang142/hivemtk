import { beforeEach, describe, expect, it, vi } from 'vitest';

let values;
let OutboundDeliveryStore;

const scope = { serverUrl: 'https://server.example', tenantCode: 'tenant-a', channel: 'douyin', accountId: 'account-a' };
const claim = {
  tenant_id: 7, platform: 'douyin', account_id: 'account-a', msg_id: 'same', conversation_id: 'conversation-a',
  claimed_at: '2026-12-02T01:00:00.123456789Z', push_attempts: 2,
};

beforeEach(async () => {
  vi.resetModules();
  values = {};
  globalThis.chrome = { storage: { local: {
    get: vi.fn(async keys => keys == null ? structuredClone(values) : Object.fromEntries(keys.map(key => [key, structuredClone(values[key])]))),
    set: vi.fn(async patch => { Object.assign(values, structuredClone(patch)); }),
  } } };
  ({ OutboundDeliveryStore } = await import('../src/core/outbound-delivery-store.js'));
});

describe('耐久下行记录', () => {
  it('重启后保留原始完整claim与失败ACK信封', async () => {
    const first = new OutboundDeliveryStore(scope);
    await first.save(claim, { phase: 'terminal', status: 'failed', error: 'target-missing' });
    const record = await new OutboundDeliveryStore(scope).get(claim);
    expect(record.claim).toEqual(claim);
    expect(record.ack).toEqual({ ...claim, status: 'failed', error: 'target-missing' });
    expect(record.settled).toBe(false);
  });

  it('同msg_id跨会话、账号、租户与服务地址独立', async () => {
    const store = new OutboundDeliveryStore(scope);
    await store.save(claim, { phase: 'terminal', status: 'delivered' });
    expect(await store.get({ ...claim, conversation_id: 'conversation-b' })).toBeNull();
    expect(await new OutboundDeliveryStore({ ...scope, accountId: 'account-b' }).get({ ...claim, account_id: 'account-b' })).toBeNull();
    expect(await new OutboundDeliveryStore({ ...scope, tenantCode: 'tenant-b' }).get(claim)).toBeNull();
    expect(await new OutboundDeliveryStore({ ...scope, serverUrl: 'https://other.example' }).get(claim)).toBeNull();
  });

  it('新的领取栅栏不能覆盖旧的不可逆记录', async () => {
    const store = new OutboundDeliveryStore(scope);
    await store.save(claim, { phase: 'commit-attempted' });
    await expect(store.save({ ...claim, push_attempts: 3 }, { phase: 'prepared' })).rejects.toThrow();
    expect((await store.get(claim)).claim.push_attempts).toBe(2);
  });

  it('存储读取失败时拒绝启动发送', async () => {
    chrome.storage.local.get.mockRejectedValue(new Error('disk unavailable'));
    await expect(new OutboundDeliveryStore(scope).get(claim)).rejects.toThrow('disk unavailable');
  });

  it('存储写入失败不能当成已落盘', async () => {
    chrome.storage.local.set.mockRejectedValue(new Error('quota exceeded'));
    await expect(new OutboundDeliveryStore(scope).save(claim, { phase: 'prepared' })).rejects.toThrow('quota exceeded');
  });

  it('恢复只读取本作用域，保留原始栅栏且不带认证凭据', async () => {
    const store = new OutboundDeliveryStore({ ...scope, token: 'secret' });
    await store.save(claim, { phase: 'permit-requested' });
    await new OutboundDeliveryStore({ ...scope, accountId: 'account-b' }).save({ ...claim, account_id: 'account-b' }, { phase: 'prepared' });
    expect((await store.list()).map(record => record.claim)).toEqual([claim]);
    expect(JSON.stringify(values)).not.toContain('secret');
  });

  it('阶段推进保留投递目标与摘要', async () => {
    const store = new OutboundDeliveryStore(scope);
    await store.save(claim, { phase: 'prepared', target: 'member', digest: 'hash-only' });
    const record = await store.save(claim, { phase: 'permit-requested' });
    expect(record).toMatchObject({ target: 'member', digest: 'hash-only' });
  });

  it('已申请许可的记录不能退回可发送阶段', async () => {
    const store = new OutboundDeliveryStore(scope);
    await store.save(claim, { phase: 'commit-attempted' });
    await expect(store.save(claim, { phase: 'prepared' })).rejects.toThrow();
  });

  it.each([
    { tenant_id: 0 }, { platform: '' }, { account_id: '' }, { conversation_id: '' },
    { claimed_at: '' }, { push_attempts: 0 }, { push_attempts: 1.5 }, { platform: 'weibo' },
  ])('缺失或不匹配scope不能写入：%o', async patch => {
    await expect(new OutboundDeliveryStore(scope).save({ ...claim, ...patch }, { phase: 'prepared' })).rejects.toThrow();
    expect(chrome.storage.local.set).not.toHaveBeenCalled();
  });
});
