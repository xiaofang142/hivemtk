export const IN_APP_NOTIFY_CHANNEL = 'in_app'

function capabilityEnabled(value) {
  return value === true || String(value ?? '').trim().toLowerCase() === 'true'
}

export function isExternalNotifyGroup(group) {
  return Boolean(group && capabilityEnabled(group.capabilities?.notify_external))
}

export function supportsNotifySender(group) {
  return Boolean(group && capabilityEnabled(group.capabilities?.notify_sender))
}

export function externalNotifyGroups(groups = []) {
  return (Array.isArray(groups) ? groups : [])
    .filter(isExternalNotifyGroup)
    .map((group) => ({
      ...group,
      group_code: String(group.group_code || group.code || '').trim(),
      name: String(group.name || group.group_code || group.code || '').trim()
    }))
    .filter((group) => group.group_code)
}

export function supportsNotifyIdentity(group) {
  return Boolean(group && capabilityEnabled(group.capabilities?.notify_identity))
}

export function notifyIdentityFormat(group) {
  return String(group?.capabilities?.notify_identity_format || '').trim().toLowerCase()
}

export function isValidNotifyIdentity(group, value) {
  const normalized = String(value ?? '').trim()
  if (!normalized) return true
  if (notifyIdentityFormat(group) === 'signed_int64') {
    if (!/^[+-]?\d+$/.test(normalized)) return false
    try {
      const parsed = BigInt(normalized)
      return parsed !== 0n && BigInt.asIntN(64, parsed) === parsed
    } catch {
      return false
    }
  }
  return true
}

export function normalizeNotifyIdentities(updates = {}, groups = []) {
  const result = {}
  const allowed = new Set(externalNotifyGroups(groups).map((group) => group.group_code))
  for (const [rawCode, rawValue] of Object.entries(updates || {})) {
    const code = String(rawCode || '').trim()
    if (!code || (allowed.size && !allowed.has(code))) continue
    result[code] = String(rawValue ?? '').trim()
  }
  return result
}

export function normalizeSenderBindings(bindings = {}, groups = []) {
  const result = {}
  const allowed = new Set(externalNotifyGroups(groups).map((group) => group.group_code))
  for (const [rawCode, rawValue] of Object.entries(bindings || {})) {
    const code = String(rawCode || '').trim()
    if (!code || (allowed.size && !allowed.has(code))) continue
    result[code] = Number(rawValue) || 0
  }
  return result
}
