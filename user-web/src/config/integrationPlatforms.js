export const INTEGRATION_PLATFORM_LABELS = Object.freeze({
  crm_xiaoshouyi: '销售易 CRM',
  crm_fenxiangxiao: '纷享销客 CRM',
  ecommerce_taobao: '淘宝',
  ecommerce_jd: '京东',
  douyin: '抖音'
})

export const DEFAULT_INTEGRATION_PLATFORM = 'crm_xiaoshouyi'

export function integrationPlatformLabel(platform) {
  return INTEGRATION_PLATFORM_LABELS[platform] || platform || '-'
}
