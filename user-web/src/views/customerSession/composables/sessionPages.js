import { getSessions } from '@/api/customerSession.js'
import { rtNum } from '@/utils/runtimeConfig'
import { ACTIVE_SESSIONS, ACTIVE_STATUSES, ALL_SESSIONS } from './useSessionFilters'

export const SESSION_PAGE_SIZE = 20
const MAX_PAGE_SIZE = 100
const statuses = new Set([...ACTIVE_STATUSES, 'resolved', 'closed'])

function validateIdentities(rows) {
  const ids = new Set()
  const sessionIds = new Set()
  for (const row of rows) {
    if (!Number.isSafeInteger(row?.id) || row.id < 1 || typeof row.session_id !== 'string' || !row.session_id.trim() ||
      ids.has(row.id) || sessionIds.has(row.session_id) || !statuses.has(row.status) ||
      (row.ID != null && row.ID !== row.id) || (row.SessionID != null && row.SessionID !== row.session_id) ||
      (row.UserID != null && row.UserID !== row.user_id) || (row.user_id != null && typeof row.user_id !== 'string')) {
      throw new Error('Invalid session row')
    }
    ids.add(row.id)
    sessionIds.add(row.session_id)
  }
}

async function readPage(page, size, status) {
  const params = { page, page_size: size }
  if (status) params.status = status
  const result = await getSessions(!status && page === 1 && size === SESSION_PAGE_SIZE ? undefined : params)
  const total = result?.total
  const rows = result?.list === null && total === 0 ? [] : result?.list
  if (!Array.isArray(rows) || (result.code != null && result.code !== 0) || !Number.isSafeInteger(total) || total < 0 ||
    (result.page !== undefined && result.page !== page) || (result.page_size !== undefined && result.page_size !== size) ||
    rows.length !== Math.min(size, Math.max(0, total - (page - 1) * size))) {
    throw new Error('Invalid session page')
  }
  validateIdentities(rows)
  if (status && rows.some(row => row.status !== status)) throw new Error('Unexpected session status')
  return { rows, total, page }
}

function compareSessions(left, right) {
  const leftTime = left.last_message_at ? Date.parse(left.last_message_at) : -Infinity
  const rightTime = right.last_message_at ? Date.parse(right.last_message_at) : -Infinity
  return (right.priority ?? 0) - (left.priority ?? 0) || rightTime - leftTime || right.id - left.id
}

async function activePrefix(status, limit, isCurrent) {
  const size = Math.min(limit, MAX_PAGE_SIZE)
  const first = await readPage(1, size, status)
  const total = first.total
  const rows = [...first.rows]
  for (let page = 2; rows.length < Math.min(limit, total) && isCurrent(); page++) {
    const next = await readPage(page, size, status)
    if (next.total !== total) throw new Error('Session count changed')
    rows.push(...next.rows)
  }
  return { rows, total }
}

export async function readSessionPage(page, status, isCurrent) {
  if (status !== ACTIVE_SESSIONS) {
    return readPage(page, SESSION_PAGE_SIZE, status === ALL_SESSIONS ? undefined : status)
  }
  const end = page * SESSION_PAGE_SIZE
  const groups = await Promise.all(ACTIVE_STATUSES.map(value => activePrefix(value, end, isCurrent)))
  const rows = groups.flatMap(group => group.rows)
  validateIdentities(rows)
  const total = groups.reduce((sum, group) => sum + group.total, 0)
  return { page, total, rows: rows.sort(compareSessions).slice(end - SESSION_PAGE_SIZE, end) }
}

function linkedPage(batch, index, size) {
  const offset = (batch.page - 1) * size + index
  const page = Math.floor(offset / SESSION_PAGE_SIZE) + 1
  const start = index - offset % SESSION_PAGE_SIZE
  return { page, total: batch.total, rows: batch.rows.slice(start, start + SESSION_PAGE_SIZE), target: batch.rows[index] }
}

export async function locateSession(firstPage, sessionId, isCurrent) {
  const first = firstPage.rows.find(row => row.session_id === sessionId)
  if (first) return { ...firstPage, target: first }
  const configuredSize = rtNum('frontend_ui', 'deep_link_scan_page_size', MAX_PAGE_SIZE)
  const pagesPerBatch = Math.max(1, Math.floor(Math.min(MAX_PAGE_SIZE, configuredSize) / SESSION_PAGE_SIZE))
  const size = pagesPerBatch * SESSION_PAGE_SIZE
  let numericMatch = null
  const firstIndex = firstPage.rows.findIndex(row => String(row.id) === sessionId)
  if (firstIndex >= 0) numericMatch = linkedPage(firstPage, firstIndex, SESSION_PAGE_SIZE)
  if (firstPage.total <= SESSION_PAGE_SIZE) return numericMatch
  const startPage = size === SESSION_PAGE_SIZE ? 2 : 1
  for (let page = startPage; (page - 1) * size < firstPage.total && isCurrent(); page++) {
    const batch = await readPage(page, size)
    if (batch.total !== firstPage.total) throw new Error('Session count changed')
    const index = batch.rows.findIndex(row => row.session_id === sessionId)
    if (index >= 0) return linkedPage(batch, index, size)
    const primaryIndex = batch.rows.findIndex(row => String(row.id) === sessionId)
    if (primaryIndex >= 0) numericMatch = linkedPage(batch, primaryIndex, size)
  }
  return numericMatch
}
