const STORAGE_KEY = 'bridgeRuntimeByTab';
const FRESHNESS_MS = 60000;
let pendingWrite = Promise.resolve();

function readReports() {
  return new Promise((resolve, reject) => {
    chrome.storage.local.get(STORAGE_KEY, result => {
      if (chrome.runtime.lastError) reject(new Error('runtime_status_storage_unavailable'));
      else resolve(result[STORAGE_KEY]);
    });
  });
}

function writeReports(reports) {
  return new Promise((resolve, reject) => {
    chrome.storage.local.set({ [STORAGE_KEY]: reports }, () => {
      if (chrome.runtime.lastError) reject(new Error('runtime_status_storage_unavailable'));
      else resolve();
    });
  });
}

export function recordRuntimeStatus(message, sender) {
  if (!Number.isInteger(sender?.tab?.id) || !sender.documentId ||
      !/^[a-z][a-z0-9_-]{0,63}$/.test(message.channel || '') || typeof message.online !== 'boolean') {
    return Promise.resolve({ ok: false, reason: 'invalid_runtime_status' });
  }
  const update = pendingWrite.then(async () => {
    const now = Date.now();
    const reports = await readReports() || {};
    for (const [key, report] of Object.entries(reports)) {
      if (now - report.lastSeen > FRESHNESS_MS) delete reports[key];
    }
    const key = `${sender.tab.id}:${sender.frameId || 0}`;
    if (message.online) {
      reports[key] = {
        documentId: sender.documentId,
        channel: message.channel,
        online: true,
        accountId: typeof message.accountId === 'string' ? message.accountId.slice(0, 512) : '',
        conversationId: typeof message.conversationId === 'string' ? message.conversationId.slice(0, 512) : '',
        lastSeen: now,
      };
    } else if (reports[key]?.documentId === sender.documentId) {
      delete reports[key];
    }
    await writeReports(reports);
    return { ok: true };
  }).catch(() => ({ ok: false, reason: 'runtime_status_storage_unavailable' }));
  pendingWrite = update;
  return update;
}

export async function readRuntimeStatuses(legacyStatuses = {}) {
  await pendingWrite;
  const reports = await readReports();
  if (reports === undefined) return legacyStatuses;
  const statuses = {};
  const now = Date.now();
  for (const report of Object.values(reports)) {
    if (now - report.lastSeen > FRESHNESS_MS) continue;
    if (!statuses[report.channel] || report.lastSeen >= statuses[report.channel].lastSeen) {
      const { documentId: _documentId, ...status } = report;
      statuses[report.channel] = status;
    }
  }
  return statuses;
}
