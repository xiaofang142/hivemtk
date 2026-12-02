import { vi } from 'vitest';

export const deliveryScope = Object.freeze({ serverUrl: 'http://localhost:8204', token: 't',
  tenantCode: 'tenant-a', channel: 'douyin', accountId: 'acc1' });

export function deliveryClaim(patch = {}) {
  return { tenant_id: 7, platform: 'douyin', account_id: 'acc1', msg_id: 'm1', conversation_id: 'c1',
    claimed_at: '2026-12-02T01:00:00.123456789Z', push_attempts: 2, ...patch };
}

export function deliveryRow(patch = {}) {
  return { ...deliveryClaim(), msg_type: 'text', content: '你好', ...patch };
}

export function installDeliveryStorage(initial = {}) {
  const data = structuredClone(initial);
  const local = {
    get: vi.fn(async keys => {
      if (keys == null) return structuredClone(data);
      const requested = Array.isArray(keys) ? keys : [keys];
      return Object.fromEntries(requested.filter(key => key in data).map(key => [key, structuredClone(data[key])]));
    }),
    set: vi.fn(async values => { Object.assign(data, structuredClone(values)); }),
    remove: vi.fn(async keys => { for (const key of Array.isArray(keys) ? keys : [keys]) delete data[key]; }),
  };
  vi.stubGlobal('chrome', { storage: { local } });
  return { data, local };
}

export async function permittedSend(_text, _target, options) {
  await options.beforeCommit({ signal: options.signal });
  return { ok: true };
}

export function terminalAck(_scope, _ids, { items }) {
  return Promise.resolve({ status: 'ok', items: items.map(item => ({ msg_id: item.msg_id,
    conversation_id: item.conversation_id, terminal_status: item.status,
    status: item.status === 'delivered' ? 'acked' : item.status })) });
}
