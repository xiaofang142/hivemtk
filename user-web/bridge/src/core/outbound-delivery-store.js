export const OUTBOUND_PROTOCOL = 4;

const claimFields = ['tenant_id', 'platform', 'account_id', 'msg_id', 'conversation_id', 'claimed_at', 'push_attempts'];
const terminalStatuses = new Set(['delivered', 'failed', 'unknown']);
const phases = new Set(['prepared', 'permit-requested', 'commit-attempted', 'terminal']);

export function outboundClaim(row, scope) {
  const claim = Object.fromEntries(claimFields.map(field => [field, row?.[field]]));
  if (!Number.isSafeInteger(claim.tenant_id) || claim.tenant_id <= 0
    || !Number.isSafeInteger(claim.push_attempts) || claim.push_attempts <= 0
    || ['platform', 'account_id', 'msg_id', 'conversation_id', 'claimed_at'].some(field => typeof claim[field] !== 'string' || !claim[field].trim())
    || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})$/.test(claim.claimed_at)
    || !Number.isFinite(Date.parse(claim.claimed_at))
    || (scope && (claim.platform !== scope.channel || claim.account_id !== scope.accountId))) {
    throw new Error('outbound-claim-invalid');
  }
  return claim;
}

export function sameOutboundClaim(left, right) {
  return claimFields.every(field => left?.[field] === right?.[field]);
}

export class OutboundDeliveryStore {
  constructor(scope) {
    const server = new URL(scope.serverUrl.replace(/^ws/, 'http'));
    if (!['https:', 'http:'].includes(server.protocol) || server.username || server.password
      || !scope.channel || !scope.accountId || scope.accountId === 'default') throw new Error('outbound-scope-invalid');
    server.search = '';
    server.hash = '';
    this.scope = { serverUrl: server.href.replace(/\/$/, ''), tenantCode: scope.tenantCode || '', channel: scope.channel, accountId: scope.accountId };
    this.prefix = `bridge_delivery_v4:${encodeURIComponent(JSON.stringify(this.scope))}:`;
  }

  key(row) {
    const claim = outboundClaim(row, this.scope);
    return this.prefix + encodeURIComponent(JSON.stringify([claim.tenant_id, claim.msg_id, claim.conversation_id]));
  }

  validate(record, key) {
    if (!record || record.v !== OUTBOUND_PROTOCOL || !phases.has(record.phase)
      || this.key(record.claim) !== key || typeof record.settled !== 'boolean'
      || (record.phase === 'terminal' && (!terminalStatuses.has(record.ack?.status)
        || !sameOutboundClaim(record.claim, record.ack)))) throw new Error('outbound-record-invalid');
    return record;
  }

  async get(row) {
    const key = this.key(row);
    const values = await chrome.storage.local.get([key]);
    return values?.[key] == null ? null : this.validate(values[key], key);
  }

  async list() {
    const values = await chrome.storage.local.get(null);
    return Object.entries(values || {}).filter(([key]) => key.startsWith(this.prefix))
      .map(([key, record]) => this.validate(record, key));
  }

  async save(row, { phase, status, error, settled = false, target, digest }) {
    const claim = outboundClaim(row, this.scope);
    if (!phases.has(phase) || (phase === 'terminal' && !terminalStatuses.has(status))) throw new Error('outbound-state-invalid');
    const previous = await this.get(claim);
    if (previous && !sameOutboundClaim(previous.claim, claim)) throw new Error('outbound-claim-conflict');
    if (previous && [...phases].indexOf(phase) < [...phases].indexOf(previous.phase)) throw new Error('outbound-phase-regression');
    if (previous?.phase === 'terminal' && (phase !== 'terminal' || previous.ack.status !== status || (previous.ack.error || '') !== (error || ''))) {
      throw new Error('outbound-terminal-conflict');
    }
    const record = { v: OUTBOUND_PROTOCOL, claim, phase, settled, updatedAt: Date.now() };
    if (target || previous?.target) record.target = target || previous.target;
    if (digest || previous?.digest) record.digest = digest || previous.digest;
    if (phase === 'terminal') record.ack = { ...claim, status, ...(error ? { error: String(error) } : {}) };
    await chrome.storage.local.set({ [this.key(claim)]: record });
    return record;
  }
}
