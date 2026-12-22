export function normalizedDisplayText(value) {
  return typeof value === 'string' ? value.trim() : value === null || value === undefined ? '' : String(value).trim()
}

export function looksLikeTechnicalIdentifier(value) {
  const text = normalizedDisplayText(value)
  if (!text) return false
  if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(text)) return true
  if (/^[0-9a-f]{24,}$/i.test(text)) return true
  return /^(sess_|hub:|sc-e2e|fixverify-)/i.test(text)
}

export function readableCustomerName(value, fallback = '未命名客户') {
  const name = normalizedDisplayText(value)
  if (!name || looksLikeTechnicalIdentifier(name)) return fallback
  return name
}

export function readableAccountName(value, fallback = '未知来源账号') {
  const name = normalizedDisplayText(value)
  if (!name || looksLikeTechnicalIdentifier(name)) return fallback
  return name
}

export function readableAuthorName(authorName, authorId, sideCustomerName, fallback = '未知发言者') {
  const name = normalizedDisplayText(authorName)
  const rawID = normalizedDisplayText(authorId)
  if (name && !looksLikeTechnicalIdentifier(name) && name !== rawID) return name
  const side = normalizedDisplayText(sideCustomerName)
  if (side && !looksLikeTechnicalIdentifier(side) && side !== rawID) return side
  return fallback
}

export function readableEvidenceTime(value) {
  const text = normalizedDisplayText(value)
  if (!text) return ''
  const date = new Date(text)
  if (Number.isNaN(date.getTime())) return ''
  const pad = number => String(number).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function readableSessionLabel(evidence, sideCustomerName, fallback = '来源会话') {
  const customer = readableCustomerName(sideCustomerName, '')
  const account = readableAccountName(evidence?.source_account_name, '')
  const time = readableEvidenceTime(evidence?.occurred_at)
  const parts = [customer, account, time].filter(Boolean)
  return parts.length ? parts.join(' · ') : fallback
}

export function truncateDisplayText(value, maxLength = 42) {
  const text = normalizedDisplayText(value)
  if (!text) return ''
  const runes = Array.from(text)
  if (runes.length <= maxLength) return text
  return `${runes.slice(0, maxLength).join('')}…`
}
