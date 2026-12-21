import { http } from '@/utils/request'

export function listSupplyChainAgents() {
  return http.get('/api/supply-chain/config/agents')
}

export function createSupplyChainAgent(payload) {
  return http.post('/api/supply-chain/config/agents', payload)
}

export function updateSupplyChainAgent(payload) {
  return http.put('/api/supply-chain/config/agents', payload)
}

export function deleteSupplyChainAgent(payload) {
  return http.delete(`/api/supply-chain/config/agents/${encodeURIComponent(payload.agent_id)}`, undefined, { data: payload })
}

export function listSupplyChainBindings() {
  return http.get('/api/supply-chain/config/bindings')
}

export function updateSupplyChainBinding(payload) {
  return http.put('/api/supply-chain/config/bindings', payload)
}

export function saveSupplyChainAccountBinding(payload) {
  return http.put('/api/supply-chain/config/account-bindings', payload)
}

export function previewSupplyChainBinding(channelAccountId) {
  return http.get('/api/supply-chain/config/bindings/preview', { channel_account_id: channelAccountId })
}

export function listSupplyChainNotificationGroups() {
  return http.get('/api/supply-chain/account-notification-groups')
}

export function replaceSupplyChainAccountNotificationGroupMembers(payload) {
  return http.put('/api/supply-chain/account-notification-groups/members', payload)
}

export function listSupplyChainMatchScopes() {
  return http.get('/api/supply-chain/match-scopes')
}

export function grantSupplyChainMatchScope(payload) {
  return http.post('/api/supply-chain/match-scopes', payload)
}

export function revokeSupplyChainMatchScope(id, payload) {
  return http.delete(`/api/supply-chain/match-scopes/${encodeURIComponent(id)}`, undefined, { data: payload })
}

export function searchSupplyChain(params = {}) {
  return http.get('/api/supply-chain/search', params)
}

export function getSupplyChainCustomer360(params = {}) {
  return http.get('/api/supply-chain/customer360', params)
}

export function getSupplyChainChat(params = {}) {
  return http.get('/api/supply-chain/chat', params)
}

export function listSupplyChainItems(params = {}) {
  return http.get('/api/supply-chain/items', params)
}

export function getSupplyChainNotificationDetail(notificationId, recipientId) {
  return http.get(
    `/api/supply-chain/notifications/${encodeURIComponent(notificationId)}/recipients/${encodeURIComponent(recipientId)}`
  )
}

export function markSupplyChainNotificationRead(notificationId, payload = {}) {
  return http.post(
    `/api/supply-chain/notifications/${encodeURIComponent(notificationId)}/read`,
    payload
  )
}

export function recordSupplyChainEmployeeAction(notificationId, payload) {
  return http.post(
    `/api/supply-chain/notifications/${encodeURIComponent(notificationId)}/actions`,
    payload
  )
}

export function getSupplyChainLeadMarks(messageIds = []) {
  const ids = (messageIds || []).filter(Boolean).join(',')
  return http.get('/api/supply-chain/lead-marks', { message_ids: ids })
}

export function openSupplyChainLead(notificationId, payload) {
  return recordSupplyChainEmployeeAction(notificationId, { ...payload, action: 'opened' })
}

export function clickSupplyChainSource(notificationId, payload) {
  return recordSupplyChainEmployeeAction(notificationId, { ...payload, action: 'source_clicked' })
}

export function askCrmAssistant(payload) {
  return http.post('/api/manage/crm/assistant/ask', payload)
}

export function askSupplyChainAssistant(questionOrPayload, options = {}) {
  const payload = typeof questionOrPayload === 'string'
    ? { question: questionOrPayload, ...options }
    : { ...(questionOrPayload || {}) }
  return askCrmAssistant(payload)
}
