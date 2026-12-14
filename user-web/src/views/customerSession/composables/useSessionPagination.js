import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { ALL_SESSIONS, mapSession } from './useSessionFilters'
import { locateSession, readSessionPage, SESSION_PAGE_SIZE } from './sessionPages'

export function useSessionPagination({ sessions, filterStatus, filteredSessions, currentSession, selectSession, inputMsg }) {
  const route = useRoute()
  const page = ref(1)
  const total = ref(0)
  const loading = ref(false)
  const locating = ref(false)
  const failed = ref(false)
  let requestVersion = 0
  let pendingLink = null
  let disposed = false
  const pageDrafts = new Map()

  function identity(session) {
    return JSON.stringify([session.id, session.sessionId, session.channel, session.customerId])
  }

  function clearPageSelection() {
    if (currentSession.value && inputMsg.value) pageDrafts.set(identity(currentSession.value), inputMsg.value)
    currentSession.value = null
    inputMsg.value = ''
  }

  function displayPage(result) {
    const selected = currentSession.value
    sessions.value = result.rows.map(row => {
      const session = mapSession(row)
      if (selected && identity(selected) === identity(session)) {
        return Object.assign(selected, session)
      }
      return session
    })
    if (selected && !sessions.value.includes(selected)) clearPageSelection()
    total.value = result.total
    page.value = result.page
  }

  function chooseSession(session) {
    if (!sessions.value.includes(session)) return
    if (pendingLink) {
      requestVersion++
      pendingLink = null
      loading.value = false
      locating.value = false
      failed.value = false
    }
    const selection = selectSession(session)
    const key = identity(session)
    if (pageDrafts.has(key)) {
      inputMsg.value = pageDrafts.get(key)
      pageDrafts.delete(key)
    }
    return selection
  }

  async function loadSessions() {
    if (disposed) return
    const version = ++requestVersion
    const isCurrent = () => version === requestVersion
    const status = filterStatus.value
    const link = pendingLink
    loading.value = true
    locating.value = false
    failed.value = false
    try {
      let result = await readSessionPage(page.value, status, isCurrent)
      if (!isCurrent()) return
      const lastPage = Math.max(1, Math.ceil(result.total / SESSION_PAGE_SIZE))
      if (result.page > lastPage) {
        result = await readSessionPage(lastPage, status, isCurrent)
        if (!isCurrent()) return
      }
      displayPage(result)
      if (!link) return
      loading.value = false
      locating.value = true
      const match = await locateSession(result, link, isCurrent)
      if (!isCurrent()) return
      pendingLink = null
      if (!match) {
        ElMessage.warning(i18n.global.t('sessionPage.notFound', { id: link }))
        return
      }
      if (match.rows !== result.rows) displayPage(match)
      const session = sessions.value.find(item => item.sessionId === match.target.session_id && item.id === match.target.id)
      if (session) chooseSession(session)
    } catch {
      if (isCurrent()) {
        failed.value = true
        loading.value = false
        locating.value = false
        requestVersion++
      }
    } finally {
      if (isCurrent()) {
        loading.value = false
        locating.value = false
      }
    }
  }

  function changePage(nextPage, link = null) {
    pendingLink = link
    clearPageSelection()
    sessions.value = []
    page.value = nextPage
    loadSessions()
  }

  function changeFilter(status, link = null) {
    filterStatus.value = status
    total.value = 0
    changePage(1, link)
  }

  function openRoute() {
    const id = route.query?.session_id
    changeFilter(ALL_SESSIONS, typeof id === 'string' && id.trim() ? id : null)
  }

  watch(() => filteredSessions.value.length !== sessions.value.length, missing => {
    if (!missing) return
    if (currentSession.value && !filteredSessions.value.includes(currentSession.value)) clearPageSelection()
    loadSessions()
  })
  watch(() => route.query?.session_id, openRoute)
  onMounted(openRoute)
  onUnmounted(() => {
    disposed = true
    requestVersion++
  })

  return { page, total, loading, locating, failed, loadSessions, changeFilter, changePage, chooseSession }
}
