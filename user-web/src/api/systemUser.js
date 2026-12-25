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

export function getSelfNotifySettings() {
  return http.get('/api/auth/notify-settings')
}

export function updateSelfNotifySettings(data) {
  return http.put('/api/auth/notify-settings', data)
}

export function getTenantNotifySettings() {
  return http.get('/api/system/users/notify-settings')
}

export function updateTenantNotifySettings(data) {
  return http.put('/api/system/users/notify-settings', data)
}

export function getEmployeeNotifyOverview() {
  return http.get('/api/system/users/notify-settings/overview')
}

export function getUserNotifySettings(id) {
  return http.get(`/api/system/users/${id}/notify-settings`)
}

export function updateUserNotifySettings(id, data) {
  return http.put(`/api/system/users/${id}/notify-settings`, data)
}

export function getNotifyIdentityOptions(params) {
  const query = {}
  const bindings = params?.sender_bindings
  if (bindings && typeof bindings === 'object' && !Array.isArray(bindings)) {
    const normalized = {}
    for (const [code, value] of Object.entries(bindings)) {
      const id = Number(value)
      if (String(code || '').trim() && id > 0) normalized[String(code).trim()] = id
    }
    if (Object.keys(normalized).length) query.sender_bindings = JSON.stringify(normalized)
  }
  return Object.keys(query).length
    ? http.get('/api/system/users/notify-settings/identity-options', { params: query })
    : http.get('/api/system/users/notify-settings/identity-options')
}

export function getSelfNotifyIdentityOptions() {
  return http.get('/api/auth/notify-settings/identity-options')
}

export const systemUserApi = {
  list: listSystemUsers,
  get: getSystemUser,
  getSystemUserStats,
  create: createSystemUser,
  update: updateSystemUser,
  remove: deleteSystemUser,
  setEnabled: setSystemUserEnabled,
  resetPassword: resetSystemUserPassword,
  getSelfNotifySettings,
  updateSelfNotifySettings,
  getTenantNotifySettings,
  updateTenantNotifySettings,
  getEmployeeNotifyOverview,
  getUserNotifySettings,
  updateUserNotifySettings,
  getNotifyIdentityOptions,
  getSelfNotifyIdentityOptions
};

export default systemUserApi
