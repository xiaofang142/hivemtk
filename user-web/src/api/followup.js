import { http } from '@/utils/request'

const base = '/api/followups'
const seg = (id) => encodeURIComponent(id)

const SILENT = { _silent: true }

export const followupApi = {
  schedule(plan) {
    return http.post(base, plan)
  },

  reschedule(id, dueAt) {
    return http.put(`${base}/${seg(id)}/due`, { due_at: dueAt })
  },

  today(ownerId, date) {
    const params = { owner_id: ownerId }
    if (date) params.date = date
    return http.get(`${base}/today`, params, SILENT)
  },

  pending(ownerId, limit) {
    const params = { owner_id: ownerId }
    if (limit) params.limit = limit
    return http.get(`${base}/pending`, params, SILENT)
  },

  overdue(ownerId) {
    return http.get(`${base}/overdue`, { owner_id: ownerId }, SILENT)
  },

  complete(id, result, note) {
    return http.post(`${base}/${seg(id)}/complete`, { result: result || '', note: note || '' })
  },

  cancel(id) {
    return http.post(`${base}/${seg(id)}/cancel`)
  }
}

export default followupApi
