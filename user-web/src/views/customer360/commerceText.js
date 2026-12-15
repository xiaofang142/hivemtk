import i18n from '@/i18n'
import { crmCommerceMessages as messages } from '@/i18n/crmCommerceMessages'

export function commerceText(key) {
  const locale = i18n.global.locale.value
  return messages[key]?.[String(locale).startsWith('zh') ? 0 : 1] || '—'
}
