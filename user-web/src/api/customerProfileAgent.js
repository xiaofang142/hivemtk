import { http } from '@/utils/request'

const base = '/api/manage/customer-profile-agents'

export const customerProfileAgentApi = {
  listAgents(params = {}) {
    return http.get(base, params)
  },
  getAgent(id) {
    return http.get(`${base}/${id}`)
  },
  createAgent(data) {
    return http.post(base, data)
  },
  updateAgent(id, data) {
    return http.put(`${base}/${id}`, data)
  },
  deleteAgent(id) {
    return http.delete(`${base}/${id}`)
  }
}

export default customerProfileAgentApi
