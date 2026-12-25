import { describe, expect, it } from 'vitest'
import {
  externalNotifyGroups,
  isValidNotifyIdentity,
  normalizeNotifyIdentities,
  supportsNotifySender
} from '@/utils/notifyChannel'

describe('通知渠道分组能力配置', () => {
  const groups = [
    { group_code: 'in_app_only', name: '内部渠道', capabilities: {} },
    { group_code: 'custom_im', name: '自定义通道', capabilities: { notify_external: true, notify_identity: true, notify_sender: true } },
    { group_code: 'number_im', name: '数字通道', capabilities: { notify_external: true, notify_identity: true, notify_sender: false, notify_identity_format: 'signed_int64' } }
  ]

  it('外部通知通道由分组能力驱动并保留顺序', () => {
    expect(externalNotifyGroups(groups).map((group) => group.group_code)).toEqual(['custom_im', 'number_im'])
    expect(supportsNotifySender(groups[1])).toBe(true)
    expect(supportsNotifySender(groups[2])).toBe(false)
  })

  it('身份格式校验由分组能力决定', () => {
    expect(isValidNotifyIdentity(groups[1], 'any-text')).toBe(true)
    expect(isValidNotifyIdentity(groups[2], '-10012345678901234')).toBe(true)
    expect(isValidNotifyIdentity(groups[2], '0')).toBe(false)
    expect(isValidNotifyIdentity(groups[2], '9223372036854775808')).toBe(false)
    expect(isValidNotifyIdentity(groups[2], 'not-a-number')).toBe(false)
  })

  it('只保留已配置外部通道的身份映射', () => {
    expect(normalizeNotifyIdentities({ custom_im: ' member ', unknown: 'x' }, groups)).toEqual({ custom_im: 'member' })
  })
})
