import { http } from '@/utils/request'

const base = '/api/followup-records'
const seg = (id) => encodeURIComponent(id)

export const followupRecordApi = {
  list(params = {}) {
    return http.get(base, params, { _silent: true })
  },
  options(params) {
    return http.get(`${base}/options`, params, { _silent: true })
  },
  get(id) {
    return http.get(`${base}/${seg(id)}`)
  },
  create(data) {
    return http.post(base, data)
  },
  update(id, data) {
    return http.put(`${base}/${seg(id)}`, data)
  },
}

export default followupRecordApi
