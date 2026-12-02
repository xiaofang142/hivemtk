// 桥接凭证头契约测试（2026-09-28）
//
// 起因：服务端闸门 middleware.BridgeIngressGuard 只认 `X-Channel-Identify-Code` 头或 `bridge_token`
// 查询参数（router.go 把它挂在 /api/channelbus/gateway|outbox|outbox/ack|capabilities 上），
// 而扩展历史上只发 `Authorization: Bearer`。凭证在这五条路由上没有任何读取点 ⇒ 部署了通道凭证后
// 每一次上行/下行/ack 都是 401，用户看到的是"扩展已连接却一条也不同步"。
// 本文件把"每个 bridge 请求都带上服务端真正读取的凭证"钉成断言，防止再次回归。
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

import { postIngest, getOutbox, ackOutbox, commitOutbox, buildAuthHeaders } from '../src/core/http-ingest.js';
import { getServerCapabilities } from '../src/core/polling-loop.js';
import { deliveryClaim } from './helpers/outbound-delivery.js';

const TOKEN = 'bridge-secret-xyz';
const SERVER = 'http://localhost:8204';

let captured = [];

function stubFetch(responseFactory) {
  captured = [];
  globalThis.fetch = vi.fn(async (url, init = {}) => {
    captured.push({ url: String(url), init });
    return responseFactory ? responseFactory(url, init) : new Response('{}', { status: 200 });
  });
}

describe('凭证头单源构造 buildAuthHeaders', () => {
  it('X-Channel-Identify-Code 与 Authorization 同值', () => {
    const h = buildAuthHeaders(TOKEN);
    expect(h['X-Channel-Identify-Code']).toBe(TOKEN);
    expect(h['Authorization']).toBe(`Bearer ${TOKEN}`);
  });
});

describe('通道A/B/C 的 HTTP 请求带服务端可读凭证', () => {
  beforeEach(() => stubFetch());
  afterEach(() => delete globalThis.fetch);

  const ingestBody = {
    v: 2,
    channel: 'xiaohongshu',
    account_id: 'acc-1',
    messages: [
      {
        event_id: 'e1',
        conversation_id: 'conv-1',
        sender_id: 'cust-1',
        sender_name: '访客',
        msg_type: 'text',
        content: '你好',
        timestamp: 1700000000000,
      },
    ],
  };

  it('POST /api/channelbus/gateway', async () => {
    stubFetch(() =>
      new Response(JSON.stringify({ ok: true, ingested: [], server_time: 1 }), { status: 200 })
    );
    await postIngest(
      { serverUrl: SERVER, channel: 'xiaohongshu', accountId: 'acc-1', conversationId: 'conv-1', token: TOKEN },
      ingestBody,
      { timeoutMs: 2000 }
    );
    expect(captured).toHaveLength(1);
    expect(captured[0].url).toContain('/api/channelbus/gateway');
    expect(captured[0].init.headers['X-Channel-Identify-Code']).toBe(TOKEN);
    // 凭证绝不进 URL（会落进访问日志与浏览器历史）
    expect(captured[0].url).not.toContain(TOKEN);
  });

  it('GET /api/channelbus/outbox', async () => {
    stubFetch(() => new Response(JSON.stringify({ status: 'ok', messages: [] }), { status: 200 }));
    await getOutbox({ serverUrl: SERVER, channel: 'douyin', accountId: 'acc-1', token: TOKEN });
    expect(captured[0].url).toContain('/api/channelbus/outbox');
    expect(captured[0].init.headers['X-Channel-Identify-Code']).toBe(TOKEN);
    expect(captured[0].url).not.toContain(TOKEN);
  });

  it('POST /api/channelbus/outbox/ack', async () => {
    stubFetch(() => new Response(JSON.stringify({ status: 'ok', acked_items_count: 1 }), { status: 200 }));
    await ackOutbox(
      { serverUrl: SERVER, channel: 'douyin', accountId: 'acc-1', token: TOKEN },
      ['mh:00550fed'],
      { items: [{ ...deliveryClaim({ account_id: 'acc-1', msg_id: 'mh:00550fed', conversation_id: 'conv-1' }), status: 'delivered' }] }
    );
    expect(captured[0].url).toContain('/api/channelbus/outbox/ack');
    expect(captured[0].init.headers['X-Channel-Identify-Code']).toBe(TOKEN);
    expect(captured[0].url).not.toContain(TOKEN);
    expect(JSON.parse(captured[0].init.body).items[0].conversation_id).toBe('conv-1');
  });

  it('POST /api/channelbus/outbox/commit', async () => {
    stubFetch(() => new Response('{"code":0,"data":{"granted":true}}', { status: 200 }));
    await commitOutbox({ serverUrl: SERVER, channel: 'douyin', accountId: 'acc-1', token: TOKEN },
      deliveryClaim({ account_id: 'acc-1' }));
    expect(captured).toHaveLength(1);
    expect(captured[0].url).toContain('/api/channelbus/outbox/commit');
    expect(captured[0].init.headers['X-Channel-Identify-Code']).toBe(TOKEN);
    expect(captured[0].url).not.toContain(TOKEN);
  });

  it('未配置 token 时不伪造空头（服务端 fail-closed 的报错才有意义）', async () => {
    await postIngest(
      { serverUrl: SERVER, channel: 'xiaohongshu', accountId: 'acc-1', conversationId: 'conv-1', token: '' },
      ingestBody,
      { timeoutMs: 2000 }
    );
    expect(captured[0].init.headers['X-Channel-Identify-Code']).toBeUndefined();
  });
});


describe('能力探测带服务端可读凭证', () => {
  afterEach(() => delete globalThis.fetch);

  it('GET /api/channelbus/capabilities 带 X-Channel-Identify-Code，透传轮询间隔', async () => {
    stubFetch(() =>
      new Response(JSON.stringify({ poll_interval_ms: 1200 }), { status: 200 })
    );
    const caps = await getServerCapabilities({ serverUrl: SERVER, token: TOKEN });
    expect(captured[0].init.headers['X-Channel-Identify-Code']).toBe(TOKEN);
    expect(caps.poll_interval_ms).toBe(1200);
    expect(caps.poll_interval_ms).toBe(1200);
  });

  it('401 时保守降级（不抛错打断巡检）', async () => {
    stubFetch(() => new Response('{"code":"UNAUTHORIZED_2001"}', { status: 401 }));
    const caps = await getServerCapabilities({ serverUrl: SERVER, token: 'wrong' });
    expect(caps.poll_interval_ms).toBeGreaterThan(0);
  });
});
