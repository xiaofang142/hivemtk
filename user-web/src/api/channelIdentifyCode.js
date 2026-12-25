import { http } from '@/utils/request'

export const channelIdentifyCodeApi = {
  list(params = {}) {
    return http.get('/api/identify-codes', params)
  },
  rotateForAccount(accountId) {
    return http.post('/api/identify-codes/rotate-for-account', { account_id: accountId })
  }
}

export default channelIdentifyCodeApi
