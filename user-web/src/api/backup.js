import { http } from '@/utils/request';

export function getBackupList(params, config) {
  return config ? http.get('/api/backups', params, config) : http.get('/api/backups', params)
}

export function getBackupByID(id) {
  return http.get(`/api/backups/${id}`)
}

export function createBackup(data, config) {
  return config ? http.post('/api/backups', data, config) : http.post('/api/backups', data)
}

export function deleteBackup(id, config) {
  return config ? http.delete(`/api/backups/${id}`, undefined, config) : http.delete(`/api/backups/${id}`)
}

export function restoreBackup(data, config) {
  return config ? http.post('/api/restore', data, config) : http.post('/api/restore', data)
}

export function getRestoreList(params, config) {
  return config ? http.get('/api/restore/list', params, config) : http.get('/api/restore/list', params)
}

export function getLastRestore() {
  return http.get('/api/restore/last')
}
