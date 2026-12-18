import { http } from '@/utils/request'
import { notificationApi } from '@/api/notification'

export function listSupplyChainAgents() {
  return http.get('/api/supply-chain/config/agents')
}

export function createSupplyChainAgent(payload) {
  return http.post('/api/supply-chain/config/agents', payload)
}

export function updateSupplyChainAgent(payload) {
  return http.put('/api/supply-chain/config/agents', payload)
}

export function listSupplyChainBindings() {
  return http.get('/api/supply-chain/config/bindings')
}

export function updateSupplyChainBinding(payload) {
  return http.put('/api/supply-chain/config/bindings', payload)
}

export function previewSupplyChainBinding(channelAccountId) {
  return http.get('/api/supply-chain/config/bindings/preview', { channel_account_id: channelAccountId })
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

export function markSupplyChainNotificationRead(notificationId) {
  return notificationApi.markRead(encodeURIComponent(notificationId))
}

export function recordSupplyChainEmployeeAction(notificationId, payload) {
  return http.post(
    `/api/supply-chain/notifications/${encodeURIComponent(notificationId)}/actions`,
    payload
  )
}

export function openSupplyChainLead(notificationId, payload) {
  return recordSupplyChainEmployeeAction(notificationId, { ...payload, action: 'opened' })
}

export function clickSupplyChainSource(notificationId, payload) {
  return recordSupplyChainEmployeeAction(notificationId, { ...payload, action: 'source_clicked' })
}
