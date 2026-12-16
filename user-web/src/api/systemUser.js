import { http } from '@/utils/request';

export function listSystemUsers(params) {
  return http.get('/api/system/users', { params })
}

export function getSystemUser(id) {
  return http.get(`/api/system/users/${id}`)
}

export function getSystemUserStats() {
  return http.get('/api/system/users/stats')
}

export function createSystemUser(data) {
  return http.post('/api/system/users', data)
}

export function updateSystemUser(id, data) {
  return http.put(`/api/system/users/${id}`, data)
}

export function deleteSystemUser(id) {
  return http.delete(`/api/system/users/${id}`)
}

export function setSystemUserEnabled(id, enabled) {
  return http.put(`/api/system/users/${id}/enabled`, { enabled })
}

export function resetSystemUserPassword(id, password) {
  return http.put(`/api/system/users/${id}/password`, { password })
}

export const systemUserApi = {
  list: listSystemUsers,
  get: getSystemUser,
  getSystemUserStats,
  create: createSystemUser,
  update: updateSystemUser,
  remove: deleteSystemUser,
  setEnabled: setSystemUserEnabled,
  resetPassword: resetSystemUserPassword
};

export default systemUserApi
