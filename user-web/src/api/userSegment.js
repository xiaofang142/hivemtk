import { http } from '@/utils/request';

export function getRFMList(params) {
  return http.get('/api/user-segment/rfm/list', params)
}
export function getRFMRule() {
  return http.get('/api/user-segment/rfm/rule')
}
export function saveRFMRule(data) {
  return http.post('/api/user-segment/rfm/rule', data)
}
export function updateRFMRule(id, data) {
  return http.put(`/api/user-segment/rfm/rule/${id}`, data)
}
export function getUserRFM(userId) {
  return http.get(`/api/user-segment/rfm/user?user_id=${userId}`)
}
export function getRFMStats() {
  return http.get('/api/user-segment/rfm/stats')
}
export function calculateRFM(data) {
  return http.post('/api/user-segment/rfm/calculate', data)
}
export function getLayerDescription() {
  return http.get('/api/user-segment/layers')
}

export function getUserSegments(params) {
  return http.get('/api/user-segments', params)
}
export function getSegmentStats() {
  return getRFMStats()
}

function toRFMRulePayload(data = {}) {
  const payload = {
    name: data.name ?? data.remark ?? '',
    r_days_1: Number(data.rDays) > 0 ? Number(data.rDays) : undefined,
    f_count_1: Number(data.fCount) > 0 ? Number(data.fCount) : undefined,
    m_amount_1: Number(data.mAmount) > 0 ? Number(data.mAmount) : undefined,
    is_active: data.status ? data.status === 'active' : undefined
  }
  if (data.rDays != null) {
    payload.r_days_2 = 14; payload.r_days_3 = 30; payload.r_days_4 = 60; payload.r_days_5 = 90
  }
  if (data.fCount != null) {
    payload.f_count_2 = 3; payload.f_count_3 = 5; payload.f_count_4 = 10; payload.f_count_5 = 20
  }
  if (data.mAmount != null) {
    payload.m_amount_2 = 50000; payload.m_amount_3 = 100000; payload.m_amount_4 = 500000; payload.m_amount_5 = 1000000
  }
  Object.keys(payload).forEach((k) => payload[k] === undefined && delete payload[k])
  return payload
}

export function createUserSegment(data) {
  return saveRFMRule(toRFMRulePayload(data))
}
export function updateUserSegment(id, data) {
  return updateRFMRule(id, toRFMRulePayload(data))
}
export function deleteUserSegment(id) {
  return http.delete(`/api/user-segment/rfm/rule/${id}`)
}
export function getSegmentUsers(segment, { page = 1, page_size = 20 } = {}) {
  return getRFMList({ segment, page, page_size })
}
export function getRFMMatrix() {
  return http.get('/api/user-segments/rfm')
}
export function getRFMMatrixStats() {
  return http.get('/api/user-segments/rfm/stats')
}
export function saveRFMMatrixSnapshot(snapshot) {
  return http.post('/api/user-segments', snapshot)
}
