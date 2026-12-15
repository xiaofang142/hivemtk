import { useI18n } from 'vue-i18n'

const zh = {
  searchTitle: '跨账号客户检索', searchInfo: '在授权账号内查找客户及关联档案，打开来源可查看对应客户的消息和业务记录。',
  cross: '跨账号行业交叉检索', category: '档案类型', customer: '客户', company: '公司', contact: '联系人', supplier: '供应商', service_provider: '服务商',
  keyword: '关键词', terms: '姓名、手机、邮箱、供货或服务内容', industry: '行业', source_account_id: '来源账号', business_type: '业务类型', requirement_category: '需求分类', tag: '标签',
  search: '检索', reset: '重置', all: '全部', scopeAll: '检索范围为全部授权账号', scopeSome: '已授权 {count} 个业务账号', masked: '手机号和邮箱已脱敏展示',
  denied: '无访问权限', missing: '无记录', failed: '加载失败', retry: '重试', pageInfo: '各类档案分别分页，合计 {total} 条可见记录',
  unavailable: '{type}加载失败', forbidden: '{type}无访问权限', dictFailure: '部分字典加载失败，可直接输入历史值。',
  name: '名称', id: '档案 ID', customerId: '客户 ID', phone: '手机号', email: '邮箱', source_channel: '来源渠道', company_id: '公司 ID',
  source: '来源', source_ref: '来源引用', role: '角色或品类', remark: '供货或服务内容', contact_info: '联系方式', tags: '标签', domain: '域名', region: '地区',
  relation_type: '关系', details: '详情', actions: '操作', openSource: '查看来源', timeline: '业务时间线', back: '返回检索',
  unclassified: '未分类', noAccount: '无账号', accountSearch: '查看该账号的档案', close: '关闭', scopeHelp: '检索说明',
  searchGuide: '可多选档案类型，按来源账号、行业及业务条件筛选。点击详情查看档案，点击来源进入客户 360。',
  profile: '客户 360 视图', load: '加载 360', summary: '基础信息', generate: '生成 AI 建议', suggestions: 'AI 建议（每条附证据）',
  emptySuggestions: '尚未生成', confidence: '置信度', aiFailure: 'AI 服务暂不可用', history: '合并留痕', rule: '规则', operator: '操作人', created: '时间',
  sourceTitle: '来源及消息', conversation: '会话 ID', message: '消息 ID', first: '首次触达', last: '最近触达', select: '请先加载客户',
  customer360: '进入客户 360', timelineInfo: '在客户 360 查看线索、商机、订单和跟进历史。', profileGuide: '输入客户 ID 加载可见档案。每类可单独翻页，点击姓名查看详情，点击来源账号返回该账号的检索。',
}

const en = {
  searchTitle: 'Cross-account customer search', searchInfo: 'Find customers and related records in authorized accounts. Open a source to see its messages and business activity.',
  cross: 'Cross-account industry search', category: 'Record types', customer: 'Customer', company: 'Company', contact: 'Contact', supplier: 'Supplier', service_provider: 'Service provider',
  keyword: 'Keyword', terms: 'Name, phone, email, products or services', industry: 'Industry', source_account_id: 'Source account', business_type: 'Business type', requirement_category: 'Requirement', tag: 'Tag',
  search: 'Search', reset: 'Reset', all: 'All', scopeAll: 'All authorized accounts', scopeSome: '{count} authorized accounts', masked: 'Phone numbers and email addresses are masked',
  denied: 'Access denied', missing: 'No records', failed: 'Failed to load', retry: 'Retry', pageInfo: 'Each type is paged separately. {total} visible records in total.',
  unavailable: 'Failed to load {type}', forbidden: 'Access denied for {type}', dictFailure: 'Some lists failed to load. You can enter a historical value.',
  name: 'Name', id: 'Record ID', customerId: 'Customer ID', phone: 'Phone', email: 'Email', source_channel: 'Channel', company_id: 'Company ID',
  source: 'Source', source_ref: 'Source reference', role: 'Role or product', remark: 'Products or services', contact_info: 'Contact details', tags: 'Tags', domain: 'Domain', region: 'Region',
  relation_type: 'Relationship', details: 'Details', actions: 'Actions', openSource: 'Open source', timeline: 'Business timeline', back: 'Back to search',
  unclassified: 'Unclassified', noAccount: 'No account', accountSearch: 'View records from this account', close: 'Close', scopeHelp: 'Search help',
  searchGuide: 'Select one or more record types and filter by account, industry or business needs. Open details to review a record or its source to visit CRM 360.',
  profile: 'Customer 360', load: 'Load 360', summary: 'Basic information', generate: 'Generate AI suggestions', suggestions: 'AI suggestions with evidence',
  emptySuggestions: 'No suggestions yet', confidence: 'Confidence', aiFailure: 'AI service unavailable', history: 'Merge history', rule: 'Rule', operator: 'Operator', created: 'Time',
  sourceTitle: 'Sources and messages', conversation: 'Conversation ID', message: 'Message ID', first: 'First contact', last: 'Last contact', select: 'Load a customer first',
  customer360: 'Open Customer 360', timelineInfo: 'Open Customer 360 to review leads, opportunities, orders and follow-ups.', profileGuide: 'Load a customer by ID. Page through each record type independently, open names for details, or return to the source account search.',
}

export const crmSearchMessages = { zh, en }

export function useCRMSearchLocale() {
  return useI18n({ useScope: 'local', messages: crmSearchMessages, fallbackLocale: 'en', fallbackWarn: false })
}

export function crmFailure(error) {
  const status = Number(error?.status || error?.response?.status || error?.bizCode)
  if (status === 403) return 'denied'
  if (status === 404) return 'missing'
  return 'failed'
}

export function crmTags(value) {
  if (Array.isArray(value)) return value
  if (!value) return []
  try {
    const parsed = JSON.parse(value)
    if (Array.isArray(parsed)) return parsed
  } catch {
    return value.split(/[,，]/).map(tag => tag.trim()).filter(Boolean)
  }
  return [value]
}
