import { http } from '@/utils/request'

function groupPath(groupCode) {
  return encodeURIComponent(String(groupCode || '').trim().toLowerCase())
}

export const adapterAccountApi = {
  list(params = {}) {
    return http.get('/api/adapter-accounts', params)
  },
  get(groupCode, id) {
    return http.get(`/api/adapter-accounts/${groupPath(groupCode)}/${id}`)
  },
  create(data) {
    return http.post('/api/adapter-accounts', data)
  },
  update(groupCode, id, data) {
    return http.put(`/api/adapter-accounts/${groupPath(groupCode)}/${id}`, data)
  },
  remove(groupCode, id) {
    return http.delete(`/api/adapter-accounts/${groupPath(groupCode)}/${id}`)
  },
  setStatus(groupCode, id, status) {
    return http.put(`/api/adapter-accounts/${groupPath(groupCode)}/${id}/status`, { status })
  },
  testSend(groupCode, id, data) {
    return http.post(`/api/adapter-accounts/${groupPath(groupCode)}/${id}/test-send`, data)
  },
  refreshToken(groupCode, id) {
    return http.post(`/api/adapter-accounts/${groupPath(groupCode)}/${id}/refresh-token`, {})
  },
  registerWebhook(groupCode, id, data = {}) {
    return http.post(`/api/adapter-accounts/${groupPath(groupCode)}/${id}/register-webhook`, data)
  }
}

export default adapterAccountApi
