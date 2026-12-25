import { http } from '@/utils/request'

export function listChannelGroups(params = {}) {
  return http.get('/api/channel-groups', params)
}

export function listChannelGroupOptions(params = {}) {
  return http.get('/api/channel-groups/options', params)
}

export function getChannelGroup(groupCode) {
  return http.get(`/api/channel-groups/${encodeURIComponent(groupCode)}`)
}

export function setChannelGroupTenantEnabled(groupCode, enabled) {
  return http.put(`/api/channel-groups/${encodeURIComponent(groupCode)}/tenant-enabled`, { enabled })
}

export function createChannelGroup(data) {
  return http.post('/api/channel-groups', data)
}

export function updateChannelGroup(groupCode, data) {
  return http.put(`/api/channel-groups/${encodeURIComponent(groupCode)}`, data)
}

export function deleteChannelGroup(groupCode) {
  return http.delete(`/api/channel-groups/${encodeURIComponent(groupCode)}`)
}
