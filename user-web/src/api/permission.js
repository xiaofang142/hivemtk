import { http } from '@/utils/request';

export function listAuditLogs(params) {
  return http.get('/api/system/permissions/audit-logs', { params })
}

export const permissionApi = {
  listAuditLogs
};

export default permissionApi
