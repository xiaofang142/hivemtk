import { http } from '@/utils/request';

const LEGACY_IDENTITY_FIELDS = ['wechat_open_id', 'douyin_open_id', 'xiaohongshu_id']

const MERGE_FIELD_LABELS = Object.freeze({
  phone: '手机号',
  email: '邮箱',
  nickname: '昵称',
  region: '地区',
  device_fingerprint: '设备指纹',
  unionid: '联合渠道标识',
  openid: '开放渠道标识',
  external_id: '外部系统标识',
  wechat_open_id: '渠道标识',
  douyin_id: '渠道标识',
  douyin_open_id: '渠道标识',
  xiaohongshu_id: '渠道标识'
})

export const MERGE_RULE_FIELD_OPTIONS = Object.freeze([
  { value: 'phone', label: '手机号' },
  { value: 'email', label: '邮箱' },
  { value: 'nickname', label: '昵称' },
  { value: 'region', label: '地区' },
  { value: 'device_fingerprint', label: '设备指纹' }
])

export function formatMergeRuleField(field) {
  return MERGE_FIELD_LABELS[field] || field || '-'
}

export function getOneIDIdentityCount(customer) {
  if (!customer) return 0
  return ['phone', 'email', ...LEGACY_IDENTITY_FIELDS]
    .filter(key => String(customer[key] || '').trim()).length
}

export function listOneID(params) {
  return http.get('/api/customer/oneid/list', params)
}

export function listConflicts(params) {
  return http.get('/api/customer/oneid/conflicts', params)
}

export function mergeOneID(data) {
  return http.post('/api/customer/oneid/merge', data)
}

export function resolveConflict(id, data) {
  return http.post(`/api/customer/oneid/conflicts/${id}/resolve`, data)
}

export function getIdentityMappings(customerId) {
  return http.get(`/api/customer-oneid/${customerId}/identities`)
}

export function linkIdentity(customerId, data) {
  return http.post(`/api/customer-oneid/${customerId}/identities`, data)
}

export function resolveIdentity(data) {
  return http.post('/api/customer/oneid/resolve', data)
}

export function getOneIDStats() {
  return http.get('/api/customer/oneid/stats')
}

export function getMergeRules() {
  return http.get('/api/oneid/merge-rules')
}

export function saveMergeRules(data) {
  return http.post('/api/oneid/merge-rules', data)
}
