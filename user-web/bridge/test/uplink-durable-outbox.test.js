import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const postIngest = vi.fn();
vi.mock('../src/core/http-ingest.js', () => ({
  postIngest: (...args) => postIngest(...args),
  HTTP_INGEST_DEFAULTS: { longPollTimeoutMs: 30 },
}));

const { Uplink } = await import('../src/core/uplink.js');

const message = (content, overrides = {}) => ({
  channel: 'douyin',
  account_id: 'account-a',
  conversation_id: 'conversation-a',
  sender_type: 'customer',
  content,
  timestamp: 1,
  ...overrides,
});

function installStorage(initial = {}) {
  const values = { ...initial };
  globalThis.chrome = {
    storage: {
      local: {
        get: vi.fn(async (query) => {
          if (query == null) return { ...values };
          if (Array.isArray(query)) {
            return Object.fromEntries(query.map((key) => [key, values[key]]));
          }
          if (typeof query === 'string') return { [query]: values[query] };
          return Object.fromEntries(Object.keys(query).map((key) => [key, values[key] ?? query[key]]));
        }),
        set: vi.fn(async (patch) => Object.assign(values, patch)),
        remove: vi.fn(async (keys) => {
          for (const key of (Array.isArray(keys) ? keys : [keys])) delete values[key];
        }),
      },
    },
  };
  return values;
}

function config(accountId = 'account-a', overrides = {}) {
  return {
    serverUrl: 'http://bridge.example',
    tenantCode: 'tenant-a',
    token: 'token-a',
    accountId,
    ...overrides,
  };
}

describe('uplink durable outbox', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    postIngest.mockReset();
  });

  afterEach(() => {
    delete globalThis.chrome;
    vi.useRealTimers();
  });

  it('keeps missing, truncated, and dropped events pending until each gets a terminal ack', async () => {
    installStorage();
    const up = new Uplink({
      channel: 'douyin',
      getConfig: async () => config(),
      retryOpts: { maxRetries: 0, retryBaseMs: 1 },
    });
    up.enqueue(message('first'));
    up.enqueue(message('second'));
    up.enqueue(message('third'));
    const [first, second, third] = up.buffers.get('account-a|conversation-a').items;
    postIngest.mockResolvedValueOnce({
      acks: [{ event_id: first.event_id, status: 'accepted' }],
      truncated: true,
      dropped_event_ids: [third.event_id],
    });

    await up.flushAll();

    expect(up._confirmed.has(first.event_id)).toBe(true);
    expect(up.buffers.get('account-a|conversation-a').items.map((item) => item.event_id))
      .toEqual([second.event_id, third.event_id]);

    postIngest.mockResolvedValueOnce({
      acks: [
        { event_id: second.event_id, status: 'duplicate' },
        { event_id: third.event_id, status: 'accepted' },
      ],
    });
    await up.flushAll();

    expect(up.buffers.has('account-a|conversation-a')).toBe(false);
  });

  it('does not discard a 4xx batch and can deliver it on a later flush', async () => {
    installStorage();
    const up = new Uplink({
      channel: 'douyin',
      getConfig: async () => config(),
      retryOpts: { maxRetries: 0, retryBaseMs: 1 },
    });
    up.enqueue(message('keep-me'));
    postIngest.mockRejectedValueOnce(Object.assign(new Error('HTTP 400'), { nonRetryable: true }));

    await up.flushAll();

    expect(up.buffers.get('account-a|conversation-a').items).toHaveLength(1);
    expect(up.metrics.rejectedDropped).toBe(0);

    postIngest.mockResolvedValueOnce({ acks: [{ event_id: up.buffers.get('account-a|conversation-a').items[0].event_id, status: 'accepted' }] });
    await up.flushAll();
    expect(up.buffers.has('account-a|conversation-a')).toBe(false);
  });

  it('restores the original event_id from storage after an instance restart', async () => {
    const values = installStorage();
    const first = message('restart-me');
    const up1 = new Uplink({
      channel: 'douyin',
      getConfig: async () => config(),
      retryOpts: { maxRetries: 0, retryBaseMs: 1 },
    });
    up1.enqueue(first);
    postIngest.mockRejectedValueOnce(new Error('offline'));
    await up1.flushAll();
    const persistedKeys = Object.keys(values).filter((key) => key.startsWith('mtk_uplink_outbox_v2:'));
    expect(persistedKeys.length).toBe(1);

    const up2 = new Uplink({
      channel: 'douyin',
      getConfig: async () => config(),
      retryOpts: { maxRetries: 0, retryBaseMs: 1 },
    });
    up2.enqueue(message('restart-me'));
    const restoredId = up2.buffers.get('account-a|conversation-a').items[0].event_id;
    postIngest.mockResolvedValueOnce({ acks: [{ event_id: restoredId, status: 'accepted' }] });
    await up2.flushAll();

    expect(restoredId).toBe(first.event_id);
    expect(postIngest.mock.calls[1][1].messages[0].event_id).toBe(first.event_id);
    expect(Object.keys(values).filter((key) => key.startsWith('mtk_uplink_outbox_v2:'))).toHaveLength(0);
  });

  it('does not load pending events from another account or channel', async () => {
    const values = installStorage();
    const old = new Uplink({
      channel: 'douyin',
      getConfig: async () => config('account-old'),
      retryOpts: { maxRetries: 0, retryBaseMs: 1 },
    });
    old.enqueue(message('private-old', { account_id: 'account-old' }));
    postIngest.mockRejectedValueOnce(new Error('offline'));
    await old.flushAll();
    expect(Object.keys(values).filter((key) => key.startsWith('mtk_uplink_outbox_v2:'))).toHaveLength(1);

    const current = new Uplink({
      channel: 'xhs',
      getConfig: async () => config('account-new'),
      retryOpts: { maxRetries: 0, retryBaseMs: 1 },
    });
    current.enqueue(message('private-new', { channel: 'xhs', account_id: 'account-new' }));
    postIngest.mockResolvedValueOnce({
      acks: [{ event_id: current.buffers.get('account-new|conversation-a').items[0].event_id, status: 'accepted' }],
    });
    await current.flushAll();

    const sent = postIngest.mock.calls[1][1];
    expect(sent.messages).toHaveLength(1);
    expect(sent.messages[0].content).toBe('private-new');
    expect(sent.messages[0].account_id).toBe('account-new');
  });

  it('keeps pending messages in memory when storage writes fail', async () => {
    installStorage();
    chrome.storage.local.set.mockRejectedValue(new Error('quota'));
    const up = new Uplink({
      channel: 'douyin',
      getConfig: async () => config(),
      retryOpts: { maxRetries: 0, retryBaseMs: 1 },
    });
    up.enqueue(message('must-not-disappear'));
    postIngest.mockRejectedValueOnce(new Error('offline'));

    await up.flushAll();

    expect(up.buffers.get('account-a|conversation-a').items[0].content).toBe('must-not-disappear');
    expect(up.metrics.requeued).toBe(1);
  });

  it('serializes concurrent flushes for one key without duplicating the POST', async () => {
    installStorage();
    let resolvePost;
    postIngest.mockImplementationOnce(() => new Promise((resolve) => { resolvePost = resolve; }));
    const up = new Uplink({
      channel: 'douyin',
      getConfig: async () => config(),
      retryOpts: { maxRetries: 0, retryBaseMs: 1 },
    });
    up.enqueue(message('once'));

    const firstFlush = up.flushAll();
    const secondFlush = up.flushAll();
    await vi.runAllTimersAsync();
    expect(postIngest).toHaveBeenCalledTimes(1);
    resolvePost({ acks: [{ event_id: up.buffers.get('account-a|conversation-a').items[0].event_id, status: 'accepted' }] });
    await Promise.all([firstFlush, secondFlush]);
    expect(up.buffers.has('account-a|conversation-a')).toBe(false);
  });
});
