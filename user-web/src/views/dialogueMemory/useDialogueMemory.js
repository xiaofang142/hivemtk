import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { memoryApi } from '@/api/dialogueMemory.js'

export const intentLevels = ['high', 'medium', 'low']
export const pageSizes = [10, 20, 50, 100]

export function sessionIssue(row) {
  const id = row.session_id
  if (typeof id !== 'string' || !id.trim()) return 'dialogueMemoryPage.noSession'
  if (Array.from(id).length > 120) return 'serviceTools.longSession'
  if (id !== id.trim()) return 'dialogueMemoryPage.invalidSession'
  return ''
}

function sameMemory(left, right) {
  return left?.id === right.id && left.session_id === right.session_id && left.customer_id === right.customer_id
}

function validMemory(row, customerId) {
  return Number.isSafeInteger(row?.id) && row.id > 0 && row.customer_id === customerId &&
    typeof row.purchase_intent === 'string' && typeof row.summary === 'string' &&
    (row.key_facts == null || (typeof row.key_facts === 'object' && !Array.isArray(row.key_facts))) &&
    [row.objections, row.sop_history, row.intent_trail].every(items => items == null || Array.isArray(items))
}

function validPage(result, params) {
  if (!Number.isSafeInteger(result?.total) || result.total < 0 || !Array.isArray(result.list) ||
      result.page !== params.page || result.page_size !== params.page_size) return false
  const offset = (params.page - 1) * params.page_size
  if (!result.list.length) return offset >= result.total
  return result.list.length <= params.page_size && offset + result.list.length <= result.total &&
    result.list.every(row => validMemory(row, params.customer_id)) &&
    new Set(result.list.map(row => row.id)).size === result.list.length
}

function emptyList() {
  return { status: 'idle', rows: [], total: null }
}

export function useDialogueMemory() {
  const filterCustomerID = ref('')
  const customerId = computed(() => filterCustomerID.value.trim())
  const customerTooLong = computed(() => Array.from(customerId.value).length > 128)
  const canQuery = computed(() => !!customerId.value && !customerTooLong.value)
  const list = ref(emptyList())
  const page = ref(1)
  const pageSize = ref(20)
  const detail = ref(null)
  const pendingSessions = ref(new Set())

  function closeDetail() {
    detail.value = null
  }

  function resetQuery() {
    closeDetail()
    page.value = 1
    list.value = emptyList()
  }

  watch(filterCustomerID, resetQuery, { flush: 'sync' })
  onBeforeUnmount(resetQuery)

  async function loadList(nextPage = 1, nextSize = pageSize.value) {
    if (!canQuery.value || list.value.status === 'loading' || !pageSizes.includes(nextSize) ||
        !Number.isSafeInteger(nextPage) || nextPage < 1) return
    closeDetail()
    page.value = nextPage
    pageSize.value = nextSize
    const params = { customer_id: customerId.value, page: nextPage, page_size: nextSize }
    list.value = { ...emptyList(), status: 'loading', savedIntents: new Map() }
    const request = list.value
    try {
      const result = await memoryApi.list(params)
      if (list.value !== request) return
      if (!validPage(result, params)) {
        request.status = 'error'
        return
      }
      if (!result.list.length && nextPage > 1) {
        request.status = 'idle'
        return loadList(1)
      }
      request.rows = result.list.map(row => {
        const saved = request.savedIntents.get(row.session_id)
        return saved && sameMemory(saved, row) ? { ...row, purchase_intent: saved.purchase_intent } : row
      })
      request.total = result.total
      request.status = 'ready'
    } catch {
      request.status = 'error'
    }
  }

  async function loadShortTerm() {
    const target = detail.value
    if (!target || target.shortStatus === 'loading' || target.longStatus === 'mismatch') return
    target.shortStatus = 'loading'
    try {
      const messages = await memoryApi.getShortTerm({ session_id: target.row.session_id })
      if (target !== detail.value) return
      if (!Array.isArray(messages) || !messages.every(message =>
        typeof message?.role === 'string' && typeof message.content === 'string')) {
        target.shortStatus = 'error'
        return
      }
      target.messages = messages
      target.shortStatus = 'ready'
    } catch {
      target.shortStatus = 'error'
    }
  }

  async function viewDetail(row, withContext = false) {
    if (!list.value.rows.includes(row) || sessionIssue(row) || pendingSessions.value.has(row.session_id)) return
    detail.value = {
      row, tab: 'short', messages: [], shortStatus: 'idle', longStatus: 'loading', withContext,
      contextStatus: 'idle', contextText: '', pendingLevel: '', saveFailed: false
    }
    const target = detail.value
    void loadShortTerm()
    try {
      const memory = await memoryApi.getLongTerm({ session_id: row.session_id })
      if (target !== detail.value) return
      if (!validMemory(memory, row.customer_id) || !sameMemory(memory, row)) {
        target.longStatus = 'mismatch'
        return
      }
      const index = list.value.rows.indexOf(row)
      list.value.rows[index] = memory
      target.row = memory
      target.longStatus = 'ready'
      if (withContext) await buildContext()
    } catch {
      target.longStatus = 'error'
    }
  }

  function canUseSession(target) {
    return target?.longStatus === 'ready' && target.contextStatus !== 'loading' &&
      !pendingSessions.value.has(target.row.session_id)
  }

  async function buildContext() {
    const target = detail.value
    if (!canUseSession(target)) return
    target.contextStatus = 'loading'
    target.contextText = ''
    try {
      const result = await memoryApi.buildContext({ session_id: target.row.session_id })
      if (target !== detail.value) return
      if (typeof result?.context !== 'string') {
        target.contextStatus = 'error'
        return
      }
      const text = result.context.trim()
      if (!text || /^【客户长期记忆】\s*【最近对话】$/.test(text)) {
        target.contextStatus = 'empty'
        return
      }
      target.contextText = result.context
      target.contextStatus = 'ready'
    } catch {
      target.contextStatus = 'error'
    }
  }

  async function updateIntent(level) {
    const target = detail.value
    if (!canUseSession(target) || !intentLevels.includes(level) || level === target.row.purchase_intent) return
    const row = target.row
    pendingSessions.value.add(row.session_id)
    target.pendingLevel = level
    target.saveFailed = false
    try {
      await memoryApi.updatePurchaseIntent({ session_id: row.session_id, level })
      if (list.value.status === 'loading' && customerId.value === row.customer_id) {
        list.value.savedIntents.set(row.session_id, { ...row, purchase_intent: level })
      }
      const matchingRow = list.value.rows.find(item => sameMemory(item, row))
      if (matchingRow) matchingRow.purchase_intent = level
      if (detail.value !== target) return
      target.contextText = ''
      target.contextStatus = 'idle'
      ElMessage.success(i18n.global.t('购买意向已更新'))
    } catch {
      target.saveFailed = true
    } finally {
      target.pendingLevel = ''
      pendingSessions.value.delete(row.session_id)
    }
  }

  return {
    filterCustomerID, customerTooLong, canQuery, list, page, pageSize, detail, pendingSessions,
    loadList, viewDetail, closeDetail, loadShortTerm, canUseSession, buildContext, updateIntent
  }
}
