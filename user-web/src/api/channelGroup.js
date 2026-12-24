import { http } from '@/utils/request'

export function listChannelGroups(params = {}) {
  return http.get('/api/channel-groups', params)
}

export function listChannelGroupOptions(params = {}) {
  return http.get('/api/channel-groups/options', params)
}

export function getChannelGroup(groupCode) {
  return http.get(`/api/channel-groups/${groupCode}`)
}
