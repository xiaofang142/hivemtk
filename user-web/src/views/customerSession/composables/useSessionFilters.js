import { computed, ref } from 'vue'
import i18n from '@/i18n'

export const formatTime = (time) => {
  if (!time) return ''
  const d = new Date(time)
  const now = new Date()
  if (d.toDateString() === now.toDateString()) {
    return d.toTimeString().substring(0, 5)
  }
  return `${d.getMonth() + 1}/${d.getDate()}`
}

export const mapSession = (s) => {
  if (!s) return null
  return {
    id: s.ID ?? s.id,
    sessionId: s.SessionID ?? s.session_id,
    customerId: s.UserID ?? s.user_id,
    customerName: s.UserName || s.user_name || i18n.global.t('roleName.guest'),
    channel: s.group_code ?? s.GroupCode ?? 'web',
    status: s.Status ?? s.status,
    handlerType: s.HandlerType || s.handler_type || 'ai',
    priority: s.Priority ?? s.priority ?? 0,
    lastMessage: s.LastMessage ?? s.last_message ?? '',
    lastTime: s.LastMessageAt ?? s.last_message_at ?? s.CreatedAt ?? s.created_at ?? '',
    createdAt: s.CreatedAt ?? s.created_at,
    unread: s.unread_count ?? s.unread ?? 0,
    tags: s.Tags ?? s.tags ?? []
  };
}

export const ALL_SESSIONS = '__all__'
export const ACTIVE_SESSIONS = '__active__'
export const ACTIVE_STATUSES = ['pending', 'ai_handling', 'human_handling', 'waiting']

export function useSessionFilters(sessions) {
  const filterStatus = ref(ALL_SESSIONS)
  const findSession = sessionId => sessions.value.find(session => session.sessionId === sessionId)

  const filteredSessions = computed(() => {
    if (filterStatus.value === ALL_SESSIONS) return sessions.value
    if (filterStatus.value === ACTIVE_SESSIONS) {
      return sessions.value.filter((s) => ACTIVE_STATUSES.includes(s.status))
    }
    return sessions.value.filter((s) => s.status === filterStatus.value)
  })

  return { filterStatus, filteredSessions, findSession }
}
