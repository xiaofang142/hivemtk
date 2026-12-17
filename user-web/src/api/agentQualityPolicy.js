import { http } from '@/utils/request'

export function getAgentQualityPolicy(accountId, module) {
  return http.get(`/api/agent-quality/accounts/${accountId}/policy`, { params: { module } })
}

export function updateAgentQualityPolicy(accountId, data) {
  return http.put(`/api/agent-quality/accounts/${accountId}/policy`, data)
}

export default { getAgentQualityPolicy, updateAgentQualityPolicy }
