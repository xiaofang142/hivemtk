import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import OwnerNotifyPreview from '@/views/channels/OwnerNotifyPreview.vue'
import { getUserNotifySettings } from '@/api/systemUser.js'
import { settle } from './settle-helper'

vi.mock('@/api/systemUser.js', () => ({
  getUserNotifySettings: vi.fn()
}))

const employees = [
  { id: 7, real_name: '林小安', status: 1 },
  { id: 8, real_name: '周小满', status: 1 }
]

const mountPreview = (ownerIds = ['7', 'legacy']) => mount(OwnerNotifyPreview, {
  props: { ownerIds, employees },
  global: { plugins: [ElementPlus, i18n] }
})

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  getUserNotifySettings.mockResolvedValue({ data: {
    user_id: 7,
    configured: true,
    channels: ['in_app', 'feishu'],
    sender_bindings: { feishu: 0 },
    channel_ready: { in_app: true, feishu: false },
    readiness_gaps: ['private readiness detail'],
    notify_identities: { feishu: 'private-identity' }
  } })
})

describe('负责人通知预览', () => {
  it('只在请求后按确切员工 ID读取摘要，不读取历史 ID或展示身份与原始缺口', async () => {
    const wrapper = mountPreview()
    try {
      expect(getUserNotifySettings).not.toHaveBeenCalled()
      await wrapper.get('[data-testid="owner-notify-preview-start"]').trigger('click')
      await settle(wrapper)
      expect(getUserNotifySettings).toHaveBeenCalledExactlyOnceWith(7)
      expect(wrapper.text()).toContain('林小安')
      expect(wrapper.text()).toContain('飞书')
      expect(wrapper.text()).toContain('租户默认')
      expect(wrapper.text()).toContain('需检查')
      expect(wrapper.text()).not.toContain('private-readiness-detail')
      expect(wrapper.text()).not.toContain('private-identity')
      expect(wrapper.text()).toContain('历史员工 ID')
    } finally {
      wrapper.unmount()
    }
  })

  it('读取失败时给出可重试的未知状态，不展示服务端错误', async () => {
    getUserNotifySettings.mockRejectedValueOnce(new Error('private server detail'))
    const wrapper = mountPreview(['8'])
    try {
      await wrapper.get('[data-testid="owner-notify-preview-start"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.text()).toContain('暂时无法检查')
      expect(wrapper.text()).not.toContain('private server detail')
      expect(wrapper.find('[data-testid="owner-notify-preview-retry"]').exists()).toBe(true)
    } finally {
      wrapper.unmount()
    }
  })
})

it('E3 停用后重新评估接收资格', async () => {
  getUserNotifySettings.mockResolvedValueOnce({ user_id: 7, configured: true, channels: ['in_app'], event_types: ['lead_discovery'], channel_ready: { in_app: true } })
  const wrapper = mountPreview(['7'])
  try {
    await wrapper.get('[data-testid="owner-notify-preview-start"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('可用')
    await wrapper.setProps({ employees: [{ ...employees[0], status: 0, enabled: false }, employees[1]] })
    expect(wrapper.text()).not.toContain('可用')
    await wrapper.get('[data-testid="owner-notify-preview-start"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('停用')
    expect(wrapper.text()).not.toContain('可用')
  } finally { wrapper.unmount() }
})
