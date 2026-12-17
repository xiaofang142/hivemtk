import { http } from '@/utils/request';

export function getRFMList(params) {
  return http.get('/api/user-segment/rfm/list', params)
}
export function getRFMRule() {
  return http.get('/api/user-segment/rfm/rule')
}
export function listRFMRules(params) {
  return http.get('/api/user-segment/rfm/rules', params)
}
export function saveRFMRule(rule) {
  return http.post('/api/user-segment/rfm/rule', rule)
}
export function updateRFMRule(ruleId, rule) {
  return http.put(`/api/user-segment/rfm/rule/${ruleId}`, rule)
}
export function deleteRFMRule(ruleId) {
  return http.delete(`/api/user-segment/rfm/rule/${ruleId}`)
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
export function createUserSegment(segment) {
  return http.post('/api/user-segments', segment)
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
