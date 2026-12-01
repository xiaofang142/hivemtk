const OUTBOX_PREFIX = 'mtk_uplink_outbox_v2:';

function getStorage() {
  if (typeof chrome === 'undefined' || !chrome.storage || !chrome.storage.local) return null;
  return chrome.storage.local;
}

function storageCall(method, arg) {
  const storage = getStorage();
  if (!storage || typeof storage[method] !== 'function') return Promise.reject(new Error('chrome.storage.local unavailable'));
  try {
    const result = storage[method](arg);
    if (result && typeof result.then === 'function') return result;
    return Promise.resolve(result);
  } catch (error) {
    return Promise.reject(error);
  }
}

export function outboxStorageKey(identity) {
  const value = [
    String(identity.channel || ''),
    String(identity.accountId || ''),
    String(identity.serverUrl || ''),
    String(identity.tenantCode || ''),
  ];
  return `${OUTBOX_PREFIX}${encodeURIComponent(JSON.stringify(value))}`;
}

export function isOutboxStorageKey(key) {
  return typeof key === 'string' && key.startsWith(OUTBOX_PREFIX);
}

export class DurableOutboxStore {
  constructor() {
    this._writes = new Map();
  }

  async load(identity) {
    const key = outboxStorageKey(identity);
    try {
      await this._writes.get(key);
      const result = await storageCall('get', key);
      const items = result && result[key];
      return { ok: true, items: Array.isArray(items) ? items : [] };
    } catch (_) {
      return { ok: false, items: [] };
    }
  }

  async save(identity, items) {
    const key = outboxStorageKey(identity);
    return this._enqueue(key, async () => {
      try {
        if (items.length) {
          await storageCall('set', { [key]: items });
        } else {
          await storageCall('remove', key);
        }
        return true;
      } catch (_) {
        return false;
      }
    });
  }

  async upsert(identity, item) {
    const key = outboxStorageKey(identity);
    return this._enqueue(key, async () => {
      try {
        const result = await storageCall('get', key);
        const items = Array.isArray(result && result[key]) ? result[key] : [];
        const next = items.filter((entry) => entry && entry.event_id !== item.event_id);
        next.push(item);
        await storageCall('set', { [key]: next });
        return true;
      } catch (_) {
        return false;
      }
    });
  }

  async remove(identity, eventIds) {
    if (!eventIds || !eventIds.size) return true;
    const key = outboxStorageKey(identity);
    return this._enqueue(key, async () => {
      try {
        const result = await storageCall('get', key);
        const items = Array.isArray(result && result[key]) ? result[key] : [];
        const next = items.filter((entry) => !entry || !eventIds.has(entry.event_id));
        if (next.length) await storageCall('set', { [key]: next });
        else await storageCall('remove', key);
        return true;
      } catch (_) {
        return false;
      }
    });
  }

  async _enqueue(key, fn) {
    const previous = this._writes.get(key) || Promise.resolve();
    const operation = previous.catch(() => {}).then(fn);
    this._writes.set(key, operation);
    const result = await operation;
    if (this._writes.get(key) === operation) this._writes.delete(key);
    return result;
  }
}

export { OUTBOX_PREFIX };
