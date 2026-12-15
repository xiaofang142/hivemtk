import { http } from '@/utils/request'

export function listReplyGroupGrants(accountId) {
  return http.get(`/api/channel-accounts/${accountId}/reply-group-grants`)
}

export function createReplyGroupGrant(accountId, grant) {
  return http.post(`/api/channel-accounts/${accountId}/reply-group-grants`, grant)
}

export function revokeReplyGroupGrant(accountId, grantId) {
  return http.delete(`/api/channel-accounts/${accountId}/reply-group-grants/${grantId}`)
}
