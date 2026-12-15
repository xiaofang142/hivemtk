import { http } from '@/utils/request'

export const agentModelStatusApi = {
  get(accountId, params) {
    return http.get(`/api/agent-quality/accounts/${accountId}/model-status`, params)
  }
}
