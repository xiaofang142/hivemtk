import { http } from '@/utils/request'

const suggestionsUrl = accountId => `/api/agent-quality/accounts/${encodeURIComponent(accountId)}/tag-suggestions`

export const listTagSuggestions = (accountId, params) => http.get(suggestionsUrl(accountId), params)

export const decideTagSuggestion = (accountId, suggestionId, decision) =>
  http.post(`/api/agent-quality/accounts/${encodeURIComponent(accountId)}/tag-suggestions/${encodeURIComponent(suggestionId)}/decision`, decision)

export const getCustomerBasic = (id, signal) =>
  http.get(`/api/customer-360/basic?user_id=${id}`, undefined, { signal });

export const getCustomerEvents = (id, params, signal) =>
  http.get(`/api/customer-360/events`, { user_id: id, ...params }, { signal })

export const getCustomerSessions = (id, params, signal) =>
  http.get(`/api/customer-360/sessions`, { user_id: id, ...params }, { signal })

export const getCustomerTags = (id, signal) =>
  http.get(`/api/customer-360/tags?user_id=${encodeURIComponent(id)}`, undefined, { signal })

export const getCustomerMessages = (id, params, signal) =>
  http.get(`/api/customer-360/messages`, { user_id: id, ...params }, { signal })


export const getCustomerOrders = (id, params, signal) =>
  http.get(`/api/customer-360/orders`, { user_id: id, ...params }, { signal })

export const getCustomerOpportunities = (customerId, page, pageSize, unmatched = false) =>
  http.get('/api/customer-360/opportunities', { customer_id: customerId, page, page_size: pageSize, unmatched })

export const loadCustomer360 = async (id, { signal } = {}) => {
  const results = await Promise.allSettled([
    getCustomerBasic(id, signal),
    getCustomerEvents(id, { limit: 50 }, signal),
    getCustomerSessions(id, { limit: 20 }, signal),
    getCustomerTags(id, signal),
    getCustomerOrders(id, { limit: 20 }, signal)
  ])
  const [basic, events, sessions, tagResult, orders] = results
  const tagData = tagResult.status === 'fulfilled' ? tagResult.value : []
  const tags = Array.isArray(tagData) ? tagData : tagData?.tags || []
  const manualTags = Array.isArray(tagData?.manual_tags) ? tagData.manual_tags : (Array.isArray(tagData) ? tagData : tags)
  const profileTags = Array.isArray(tagData?.profile_tags) ? tagData.profile_tags : []
  return {
    basic: basic.status === 'fulfilled' ? basic.value : null,
    events: events.status === 'fulfilled' ? events.value : [],
    sessions: sessions.status === 'fulfilled' ? sessions.value : [],
    tags: Array.isArray(tags) ? tags : [],
    profileTags,
    profileTagEvidence: Array.isArray(tagData?.profile_tag_evidence) ? tagData.profile_tag_evidence : [],
    manualTags,
    importTags: Array.isArray(tagData?.import_tags) ? tagData.import_tags : [],
    orders: orders.status === 'fulfilled' ? orders.value : [],
    errors: results.filter((r) => r.status === 'rejected').map((r) => r.reason?.message)
  }
};

export const CACHE_KEY_PREFIX = 'c360:';

export const buildCacheKey = (id) => `${CACHE_KEY_PREFIX}${id}`

export const getCustomerList = (params) =>
  http.get('/api/customer-360/list', params);

export const getCustomerBasicById = (id) =>
  http.get(`/api/customer-360/basic?user_id=${encodeURIComponent(id)}`)

export const getCustomerDetail = async (id) => {
  const settled = await Promise.allSettled([
    getCustomerBasicById(id),
    getCustomerTags(id)
  ]);
  if (settled[0].status === 'rejected') throw settled[0].reason
  const basic = settled[0].value
  if (!basic || typeof basic !== 'object') throw new Error('客户基础资料响应不完整')
  const tagData = settled[1].status === 'fulfilled' ? settled[1].value : []
  const tags = Array.isArray(tagData) ? tagData : tagData?.tags || []
  const manualTags = Array.isArray(tagData?.manual_tags) ? tagData.manual_tags : (Array.isArray(tagData) ? tagData : tags)
  const profileTags = Array.isArray(tagData?.profile_tags) ? tagData.profile_tags : []
  return {
    ...(basic && typeof basic === 'object' ? basic : {}),
    basic_info: basic?.basic_info || basic?.basic_info === null ? (basic?.basic_info ?? basic) : basic,
    tags: Array.isArray(tags) ? tags : [],
    profile_tags: profileTags,
    profile_tag_evidence: Array.isArray(tagData?.profile_tag_evidence) ? tagData.profile_tag_evidence : [],
    manual_tags: manualTags,
    import_tags: Array.isArray(tagData?.import_tags) ? tagData.import_tags : [],
    message_history: []
  }
}

export const addCustomerTag = (id, tag) =>
  http.post(`/api/customer/${encodeURIComponent(id)}/tags`, { tag })

export const removeCustomerTag = (id, tag, source) =>
  http.delete(`/api/customer/${encodeURIComponent(id)}/tags/${encodeURIComponent(tag)}${source ? `?source=${encodeURIComponent(source)}` : ''}`)
