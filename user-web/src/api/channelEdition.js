import { http } from '@/utils/request'

export const channelEditionApi = {
  get() {
    return http.get('/api/channels/edition')
  },
  update(versionType) {
    return http.put('/api/channels/edition', { version_type: versionType })
  },
  reset() {
    return http.delete('/api/channels/edition')
  }
}

export default channelEditionApi
