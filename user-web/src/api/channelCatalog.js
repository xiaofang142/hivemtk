import { http } from '@/utils/request'

export const channelCatalogApi = {
  catalog() {
    return http.get('/api/channel-groups/catalog')
  },
  setTenantEnabled(groupCode, enabled) {
    return http.put(`/api/channel-groups/${encodeURIComponent(groupCode)}/tenant-enabled`, { enabled })
  },
  managedAccounts(params = {}) {
    return http.get('/api/channel-accounts/managed', params)
  },
  updateManagedAccount(id, data) {
    return http.put(`/api/channel-accounts/${id}/managed`, data)
  },
  setAccountStatus(id, status) {
    return http.put(`/api/channel-accounts/${id}/status`, { status })
  }
}

export default channelCatalogApi
