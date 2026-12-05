import { readFileSync } from 'node:fs';
import { describe, it, expect, beforeAll, afterAll, vi } from 'vitest';
import { processAckDetailedResult } from '../src/core/downlink.js';
import { getOutbox, commitOutbox, ackOutbox } from '../src/core/http-ingest.js';
import { outboundClaim } from '../src/core/outbound-delivery-store.js';

const config = process.env.HIVEMTK_E2E_CONFIG
  ? JSON.parse(readFileSync(process.env.HIVEMTK_E2E_CONFIG, 'utf8'))
  : null;
const DEFAULT_E2E_HOSTS = ['localhost', '127.0.0.1', '::1'];
const EXTRA_E2E_HOSTS = (process.env.HIVEMTK_E2E_ALLOWED_HOSTS || '')
  .split(',').map(s => s.trim().toLowerCase()).filter(Boolean);
const E2E_HOST_ALLOWLIST = new Set([...DEFAULT_E2E_HOSTS, ...EXTRA_E2E_HOSTS]);
const nativeFetch = globalThis.fetch;

function assertSafeE2eUrl(rawUrl) {
  const u = new URL(rawUrl);
  if (!['http:', 'https:'].includes(u.protocol)) throw new Error(`E2E 目标协议非法: ${u.protocol}`);
  if (u.username || u.password) throw new Error('E2E 目标禁止携带 userinfo');
  const host = u.hostname.toLowerCase().replace(/^\[|\]$/g, '');
  const listed = E2E_HOST_ALLOWLIST.has(host) || E2E_HOST_ALLOWLIST.has(u.hostname.toLowerCase());
  if (!listed) throw new Error(`E2E 目标 host 不在白名单: ${host}`);
  if (/^\d+\.\d+\.\d+\.\d+$/.test(host)) {
    const [a, b] = host.split('.').map(Number);
    const isLoopback = a === 127;
    const isInternal = a === 0 || a === 10 || a === 169 && b === 254 ||
      a === 172 && b >= 16 && b <= 31 || a === 192 && b === 168;
    if (!isLoopback && isInternal) throw new Error(`E2E 目标禁止内网/保留地址: ${host}`);
  }
  return rawUrl;
}

async function fetchAllowlisted(rawUrl, options = {}) {
  return nativeFetch(assertSafeE2eUrl(rawUrl), {
    ...options, redirect: 'error', signal: options.signal || AbortSignal.timeout(5000),
  });
}

describe('029 Bridge HTTP：隔离生产路由与v4契约', { skip: !config, sequential: true }, () => {
  let scope;
  let claim;
  const requestOptions = { maxRetries: 0, timeoutMs: 3000 };

  beforeAll(async () => {
    for (const key of ['baseUrl', 'channel', 'accountId', 'identifyCode', 'otherAccountId', 'otherTenantAccountId', 'outboundMsgId', 'outboundContent']) {
      expect(config[key], `隔离夹具缺少${key}`).toBeTypeOf('string');
      expect(config[key].length).toBeGreaterThan(0);
    }
    expect(config.tenantId).toBeGreaterThan(0);
    assertSafeE2eUrl(config.baseUrl);
    scope = { serverUrl: config.baseUrl, channel: config.channel, accountId: config.accountId, token: config.identifyCode };
    vi.stubGlobal('fetch', fetchAllowlisted);
    const health = await fetchAllowlisted(`${config.baseUrl}/healthz`);
    expect(health.status).toBe(200);
  });

  afterAll(() => vi.unstubAllGlobals());

  function scopedPath(path, accountId = config.accountId, channel = config.channel) {
    const query = new URLSearchParams({ channel, account_id: accountId, v: '4' });
    return `${path}?${query}`;
  }

  async function requestJSON(path, body, token = config.identifyCode) {
    const headers = { 'Content-Type': 'application/json' };
    if (token) headers['X-Channel-Identify-Code'] = token;
    const response = await fetchAllowlisted(`${config.baseUrl}${path}`, {
      method: body === undefined ? 'GET' : 'POST', headers,
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
    return { status: response.status, body: await response.json() };
  }

  function acknowledge(items) {
    return ackOutbox(scope, items.map(item => item.msg_id), { ...requestOptions, items });
  }

  it('认证上报两条消息并重报，逐条返回accepted和duplicate', async () => {
    const now = Date.now();
    const body = {
      action: 'report', schema_version: 'hivemtk.channel.v1', channel: config.channel, account_id: config.accountId,
      messages: [1, 2].map(index => ({
        event_id: `mh:029bridgehttp#${index}`, channel: config.channel, account_id: config.accountId,
        conversation_id: '029-bridge-http-inbound-thread', sender_id: '029-bridge-http-member', sender_name: '隔离测试成员',
        sender_type: 'customer', msg_type: 'text', content: `029隔离上报${index}🙂`, timestamp: now + index,
        occurred_at: now + index, client_seq: index, direction: 'inbound', is_group: false,
        extra: { direction_observed: true, direction_source: 'dom' },
      })),
    };
    const first = await requestJSON(scopedPath('/api/channelbus/gateway'), body);
    expect(first.status).toBe(200);
    expect(first.body).toMatchObject({ status: 'ok', schema_version: 'hivemtk.channel.v1' });
    expect(first.body.acks).toEqual(body.messages.map(message => expect.objectContaining({ event_id: message.event_id, status: 'accepted' })));
    const repeated = await requestJSON(scopedPath('/api/channelbus/gateway'), body);
    expect(repeated.status).toBe(200);
    expect(repeated.body.acks).toEqual(body.messages.map(message => expect.objectContaining({ event_id: message.event_id, status: 'duplicate' })));
  });

  it('实际HTTP客户端仅领取本账号一条消息并保留完整v4栅栏', async () => {
    const response = await getOutbox(scope, { ...requestOptions, limit: 10 });
    expect(response.status).toBe('ok');
    expect(response.messages).toHaveLength(1);
    const row = response.messages[0];
    expect(row).toMatchObject({
      tenant_id: config.tenantId, platform: config.channel, account_id: config.accountId,
      msg_id: config.outboundMsgId, content: config.outboundContent, push_attempts: 1,
    });
    claim = outboundClaim(row, scope);
    expect(Object.keys(claim)).toHaveLength(7);
    expect(claim.claimed_at).toMatch(/^\d{4}-\d{2}-\d{2}T/);
    expect(claim.conversation_id).toBe('029-bridge-http-outbound-thread');
  });

  it('交付ACK必须先取得提交许可，不存在的完整claim不得消费', async () => {
    expect(claim).toBeDefined();
    const ack = { ...claim, status: 'delivered' };
    const premature = await acknowledge([ack]);
    expect(premature).toMatchObject({ status: 'ok', affected_count: 0, not_in_scope_count: 1 });
    expect(premature.items).toEqual([expect.objectContaining({ msg_id: claim.msg_id, status: 'stale_claim' })]);
    expect(await commitOutbox(scope, claim, requestOptions)).toBe(true);
    const missing = { ...ack, msg_id: '029-bridge-http-nonexistent' };
    const response = await acknowledge([ack, missing]);
    expect(response).toMatchObject({ status: 'ok', affected_count: 1, acked_items_count: 1, duplicate_count: 0, not_in_scope_count: 1 });
    expect(response.items).toEqual([
      expect.objectContaining({ msg_id: claim.msg_id, status: 'acked' }),
      expect.objectContaining({ msg_id: missing.msg_id, status: 'stale_claim' }),
    ]);
  });

  it('重复ACK返回duplicate，确认后的消息不再领取', async () => {
    expect(claim).toBeDefined();
    const response = await acknowledge([{ ...claim, status: 'delivered' }]);
    expect(response).toMatchObject({ status: 'ok', affected_count: 0, duplicate_count: 1 });
    expect(response.items).toEqual([expect.objectContaining({ msg_id: claim.msg_id, status: 'duplicate' })]);
    expect(processAckDetailedResult(response, [claim.msg_id])).toMatchObject({ duplicate: 1, acked: 0 });
    expect(await getOutbox(scope, requestOptions)).toMatchObject({ status: 'ok', messages: [] });
  });

  it('缺失或无效识别码均被认证中间件拒绝', async () => {
    const missing = await requestJSON(scopedPath('/api/channelbus/outbox'), undefined, '');
    expect(missing.status).toBe(401);
    const invalid = await requestJSON(scopedPath('/api/channelbus/outbox'), undefined, '029-invalid-identify-code');
    expect(invalid.status).toBe(401);
  });

  it('识别码固定账号作用域，跨租户提示不泄露消息，未知渠道被拒绝', async () => {
    const otherAccount = await requestJSON(scopedPath('/api/channelbus/outbox', config.otherAccountId));
    expect(otherAccount.status).toBe(403);
    const otherTenant = await requestJSON(scopedPath('/api/channelbus/outbox', config.otherTenantAccountId));
    expect(otherTenant.status).toBe(200);
    expect(otherTenant.body).toMatchObject({ status: 'ok', messages: [] });
    const unsupported = await requestJSON(scopedPath('/api/channelbus/outbox', config.accountId, 'evil_unknown'));
    expect(unsupported.status).toBe(400);
  });

  it('旧协议、缺失栅栏及过期尝试均不能作为有效确认', async () => {
    expect(claim).toBeDefined();
    const legacy = await requestJSON(scopedPath('/api/channelbus/outbox').replace('v=4', 'v=3'));
    expect(legacy.status).toBe(426);
    const incomplete = await requestJSON(scopedPath('/api/channelbus/outbox/ack'), {
      v: 4, items: [{ msg_id: claim.msg_id, status: 'delivered' }],
    });
    expect(incomplete.status).toBe(400);
    const stale = await acknowledge([{ ...claim, push_attempts: claim.push_attempts + 1, status: 'delivered' }]);
    expect(stale).toMatchObject({ status: 'ok', affected_count: 0, duplicate_count: 0, not_in_scope_count: 1 });
    expect(stale.items).toEqual([expect.objectContaining({ msg_id: claim.msg_id, status: 'stale_claim' })]);
  });
});

describe('P3-H 本地ACK协议', () => {
  it('空 msg_ids：processAckDetailedResult 不会抛错', () => {
    expect(() => processAckDetailedResult({ status: 'ok', items: [] }, [])).not.toThrow();
  });

  it('ackIds 含空字符串：processAckDetailedResult 安全跳过', () => {
    const result = processAckDetailedResult(
      { status: 'ok', items: [{ msg_id: 'm1', status: 'acked' }] }, ['', 'm1', ''],
    );
    expect(result.acked).toBe(1);
  });
});
