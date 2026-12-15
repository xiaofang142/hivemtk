import { http } from '@/utils/request'

const base = '/api/business-account-auths'
const seg = (id) => encodeURIComponent(id)
const channelGrant = (userId, accountId) => `/api/channel-accounts/${seg(userId)}/authorizations/${seg(accountId)}`

export const businessAccountAuthApi = {
  list(params = {}) {
    return http.get(base, params)
  },
  upsert(data) {
    return http.post(base, data)
  },
  remove(id) {
    return http.delete(`${base}/${seg(id)}`)
  },
  saveChannel(userId, accountId, rule) {
    return http.put(channelGrant(userId, accountId), rule)
  },
  revokeChannel(userId, accountId) {
    return http.delete(channelGrant(userId, accountId))
  },
}

export default businessAccountAuthApi
