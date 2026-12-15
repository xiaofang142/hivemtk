import { useI18n } from 'vue-i18n'
import { crmSearchMessages } from '@/i18n/crmSearchMessages'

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
