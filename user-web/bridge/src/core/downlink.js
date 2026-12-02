import { getOutbox, ackOutbox, commitOutbox } from './http-ingest.js';
import { sanitizeForDisplay, stripMarkdownForDM } from './sanitize.js';
import { contentHash } from './types.js';
import { BRIDGE_THREE_CHANNEL, RATE_LIMIT_DEFAULTS, outboundStepTimeoutMs } from './constants.js';
import { createLogger } from './logger.js';
import { abortableSleep, runAbortable, throwIfAborted, untilAborted } from './abort.js';
import { OutboundDeliveryStore, outboundClaim } from './outbound-delivery-store.js';

const log = createLogger('downlink');
const localLocks = new Map();
export const FOLLOW_ACTION_MSG_TYPE = 'follow_user';

export async function withOutboundLock(key, operation, signal) {
  throwIfAborted(signal);
  const locks = globalThis.navigator?.locks;
  if (locks?.request) return locks.request(`bridge-outbound:${key}`, { ...(signal ? { signal } : {}) }, operation);
  const previous = localLocks.get(key) || Promise.resolve();
  const current = previous.catch(() => {}).then(() => { throwIfAborted(signal); return operation(); });
  localLocks.set(key, current);
  const release = () => { if (localLocks.get(key) === current) localLocks.delete(key); };
  current.then(release, release);
  return untilAborted(current, signal);
}

export function dmAwareConvId(row, fallbackConvId) {
  let extra = row?.extra;
  if (typeof extra === 'string') { try { extra = JSON.parse(extra); } catch (_) { extra = null; } }
  return row?.receiver_id && extra?.dm_target === 'member' ? row.receiver_id : fallbackConvId;
}

function responseAcknowledges(response, ack) {
  if (response?.status !== 'ok' || !Array.isArray(response.items)) return false;
  const matches = response.items.filter(item => item.msg_id === ack.msg_id && item.conversation_id === ack.conversation_id);
  if (matches.length !== 1) return false;
  const item = matches[0];
  if (['tenant_id', 'platform', 'account_id', 'claimed_at', 'push_attempts'].some(field => item[field] != null && item[field] !== ack[field])) return false;
  if (item.terminal_status && item.terminal_status !== ack.status) return false;
  if (item.status === 'duplicate') return true;
  return item.status === (ack.status === 'delivered' ? 'acked' : ack.status);
}

async function acknowledge(store, record, cred, signal) {
  if (record.phase !== 'terminal') throw new Error('outbound-terminal-required');
  const response = await ackOutbox(cred, [record.claim.msg_id], {
    items: [record.ack], signal, label: `[下行 ack] ${cred.channel}:${record.claim.conversation_id}`,
  });
  if (responseAcknowledges(response, record.ack) && !record.settled) {
    await store.save(record.claim, { phase: 'terminal', status: record.ack.status, error: record.ack.error, settled: true });
    return true;
  }
  return responseAcknowledges(response, record.ack);
}

async function recoverRecord(store, record, cred, signal) {
  if (record.phase !== 'terminal') {
    const status = record.phase === 'prepared' ? 'failed' : 'unknown';
    record = await store.save(record.claim, { phase: 'terminal', status, error: `interrupted-${record.phase}` });
  }
  return acknowledge(store, record, cred, signal);
}

export async function drainPendingAcks(channel, cred, options = {}) {
  throwIfAborted(options.signal);
  const scope = { ...cred, channel };
  const store = new OutboundDeliveryStore(scope);
  const records = await untilAborted(store.list(), options.signal);
  const result = { retried: 0, success: 0, fail: 0 };
  for (const record of records) {
    if (record.settled) continue;
    throwIfAborted(options.signal);
    await withOutboundLock(store.key(record.claim), async () => {
      const current = await untilAborted(store.get(record.claim), options.signal);
      if (!current || current.settled) return;
      result.retried++;
      try {
        if (await recoverRecord(store, current, scope, options.signal)) result.success++;
        else result.fail++;
      } catch (_) { result.fail++; }
    }, options.signal);
  }
  return result;
}

export async function initDownlink() {}

function configIdentity(cfg) {
  return JSON.stringify([cfg?.serverUrl?.replace(/^ws/, 'http').replace(/\/$/, ''), cfg?.tenantCode || '', cfg?.token || '']);
}

function retryWaitMs() {
  const cfg = RATE_LIMIT_DEFAULTS;
  return cfg.minIntervalMs + cfg.jitterMinMs + Math.random() * Math.max(0, cfg.jitterMaxMs - cfg.jitterMinMs);
}

async function deliverRow({ cred, row, store, execute, assertScope, options, isFollow = false }) {
  const claim = outboundClaim(row, cred);
  const target = dmAwareConvId(row, claim.conversation_id);
  return withOutboundLock(store.key(claim), async () => {
    await assertScope();
    const previous = await store.get(claim);
    if (previous) { await recoverRecord(store, previous, cred, options.signal); return { skipped: true }; }
    if (!execute) return { noExecutor: true };
    const text = stripMarkdownForDM(sanitizeForDisplay(row.content || ''));
    const media = !!row.media_url && !['', 'text', 'system', 'recall'].includes(row.msg_type || '');
    if (!isFollow && !text && !media) return { empty: true };
    let record = await store.save(claim, { phase: 'prepared', target, digest: contentHash(text, row.media_url || '') });
    let permitRequested = false;
    let finished = false;
    let status;
    let error;
    try {
      const result = await runAbortable(async signal => {
        const beforeCommit = async (context = {}) => {
          throwIfAborted(signal);
          throwIfAborted(context.signal);
          if (finished || permitRequested) throw new Error('outbound-commit-already-used');
          permitRequested = true;
          await assertScope();
          throwIfAborted(signal);
          record = await store.save(claim, { phase: 'permit-requested' });
          throwIfAborted(signal);
          if (await commitOutbox(cred, claim, { signal }) !== true) throw new Error('outbound-permit-denied');
          await assertScope();
          throwIfAborted(signal);
          record = await store.save(claim, { phase: 'commit-attempted' });
          await assertScope();
          throwIfAborted(signal);
          throwIfAborted(context.signal);
          if (finished) throw new Error('outbound-completed');
        };
        for (let attempt = 0; ; attempt++) {
          await assertScope();
          throwIfAborted(signal);
          const result = await execute(text, target, {
            accountId: cred.accountId, viaAdapter: cred.channel, signal, beforeCommit,
            assertIdentity: () => !signal.aborted && !finished && (!options.assertIdentity || options.assertIdentity() === true),
            ...(media ? { msgType: row.msg_type, mediaUrl: row.media_url } : {}),
          });
          if (result?.unknown || !result?.rateLimited || permitRequested || attempt >= 3) return result;
          await abortableSleep(options.rateRetryWaitMs ?? retryWaitMs(), signal);
        }
      }, { signal: options.signal, timeoutMs: isFollow ? options.followActionTimeoutMs || BRIDGE_THREE_CHANNEL.sendOutboundTimeoutMs
        : outboundStepTimeoutMs(text, options.sendOutboundTimeoutMs || BRIDGE_THREE_CHANNEL.sendOutboundTimeoutMs), label: `outbound(${cred.channel}:${target})` });
      if (result?.unknown) { status = 'unknown'; error = result.error || 'outbound-outcome-unknown'; }
      else if (permitRequested) status = result?.ok && record.phase === 'commit-attempted' ? 'delivered' : 'unknown';
      else if (result?.ok || result?.skipped === 'already_followed') { status = 'unknown'; error = 'commit-not-invoked'; }
      else { status = 'failed'; error = result?.notFound ? 'target-missing' : result?.error || result?.skipped || 'outbound-not-submitted'; }
    } catch (cause) {
      status = permitRequested ? 'unknown' : 'failed';
      error = cause?.code || (cause?.name === 'AbortError' ? 'cancelled-before-commit' : 'outbound-failed');
    } finally { finished = true; }
    record = await store.save(claim, { phase: 'terminal', status, error });
    await acknowledge(store, record, cred, options.signal);
    return { status };
  }, options.signal);
}

export async function pollDownlink(channel, accountId, getConfig, options = {}) {
  throwIfAborted(options.signal);
  if (!channel || !accountId || accountId === 'default') return;
  const cfg = await untilAborted(getConfig(), options.signal);
  if (!cfg?.serverUrl) return;
  const cred = { serverUrl: cfg.serverUrl, token: cfg.token || '', tenantCode: cfg.tenantCode || '', channel, accountId };
  const identity = configIdentity(cfg);
  const assertScope = async () => {
    throwIfAborted(options.signal);
    if (options.assertIdentity && options.assertIdentity() !== true) throw new Error('outbound-identity-changed');
    const current = await untilAborted(getConfig(), options.signal);
    throwIfAborted(options.signal);
    if (configIdentity(current) !== identity) throw new Error('outbound-identity-changed');
  };
  const store = new OutboundDeliveryStore(cred);
  await assertScope();
  await drainPendingAcks(channel, cred, options);
  await assertScope();
  const response = await getOutbox(cred, { signal: options.signal, batchSize: options.outboxBatchSize, label: `[下行 outbox] ${channel}` });
  await assertScope();
  const rows = Array.isArray(response?.messages) ? response.messages : [];
  const sorted = [...rows.filter(row => row?.msg_type !== FOLLOW_ACTION_MSG_TYPE), ...rows.filter(row => row?.msg_type === FOLLOW_ACTION_MSG_TYPE)];
  for (const row of sorted) {
    try {
      const isFollow = row?.msg_type === FOLLOW_ACTION_MSG_TYPE;
      await deliverRow({ cred, row, store, assertScope, options, isFollow,
        execute: isFollow ? options.followAction && ((_text, target, opts) => options.followAction(target, opts)) : options.sendOutbound });
    } catch (error) {
      throwIfAborted(options.signal);
      log.warn('下行操作未执行或记录未确认', { channel, error: error?.message || 'outbound-failed' });
    }
  }
}

export async function processFollowActionRow({ cred, row, followAction, ...options }) {
  try {
    return await deliverRow({ cred, row, store: new OutboundDeliveryStore(cred), options, isFollow: true,
      assertScope: async () => { throwIfAborted(options.signal); },
      execute: followAction && ((_text, target, opts) => followAction(target, opts)) });
  } catch (_) { return { failed: true }; }
}

export function ackRetryBackoffMs(attempt) { return Math.min(60000, 1000 * 2 ** Math.max(0, attempt - 1)); }

export async function withTimeout(promise, ms, label) {
  return runAbortable(() => promise, { timeoutMs: ms, label });
}

export function processAckDetailedResult(response, ids) {
  const result = { acked: 0, duplicate: 0, not_found: 0, not_in_scope: 0, retriable: 0 };
  for (const id of ids || []) {
    const item = response?.status === 'ok' && response.items?.find(item => item.msg_id === id);
    if (item && Object.hasOwn(result, item.status) && item.status !== 'retriable') result[item.status]++;
    else result.retriable++;
  }
  return result;
}
