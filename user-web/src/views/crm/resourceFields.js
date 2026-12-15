import { onMounted, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { crmApi } from '@/api/crm'
import { crmResourceMessages } from '@/i18n/crmResourceMessages'

export const classificationFields = ['industry', 'business_type', 'requirement_category']

export function useResourceText() {
  return useI18n({ useScope: 'local', messages: crmResourceMessages, fallbackLocale: 'zh' }).t
}

export function useCRMClassifications(t) {
  const dictionaries = reactive({ industry: [], business_type: [], requirement_category: [] })
  onMounted(async () => {
    try {
      await Promise.all(classificationFields.map(async (field) => {
        const result = await crmApi.businessDictionary(`crm_${field}`)
        dictionaries[field] = result?.list || []
      }))
    } catch {
      ElMessage.error(t('dictionaryFailed'))
    }
  })
  const label = (field, value) => {
    const item = dictionaries[field]?.find(entry => entry.code === value)
    if (!item) return value || '—'
    return item.enabled ? item.name : `${item.name} (${t('retired')})`
  }
  return { dictionaries, label }
}

export function emptyCustomerFilters() {
  return { source_account_id: '', owner_user_id: '', company_id: '', industry: '', business_type: '', requirement_category: '', tag: '' }
}

export function customerQuery(filters) {
  return Object.fromEntries(Object.keys(emptyCustomerFilters())
    .map(key => [key, String(filters[key] ?? '').trim()])
    .filter(([, value]) => value))
}

export function resourceTags(raw) {
  let tags = raw || []
  if (typeof tags === 'string') {
    try { tags = JSON.parse(tags) } catch { tags = tags.split(/[,，、;；\r\n]/) }
  }
  if (!Array.isArray(tags)) return []
  const unique = new Map()
  for (const entry of tags) {
    const tag = String(entry).trim()
    if (tag && !unique.has(tag.toLowerCase())) unique.set(tag.toLowerCase(), tag)
  }
  return [...unique.values()]
}
