import i18n from '@/i18n'
import { crmFollowupMessages as labels } from '@/i18n/crmFollowupMessages'

export const followupText = key => Object.hasOwn(labels, key) ? labels[key][i18n.global.locale.value === 'en' ? 1 : 0] : key
