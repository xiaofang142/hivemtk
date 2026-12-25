import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage } from 'element-plus'
import { createI18n } from 'vue-i18n'
import NotifyRoutes from '@/views/leads/NotifyRoutes.vue'
import { leadsApi } from '@/api/leads'
import { listSystemUsers } from '@/api/systemUser'
import { settle } from './settle-helper'

vi.mock('@/api/leads', () => ({ leadsApi: {
  listNotifyRoutes: vi.fn().mockResolvedValue([]), createNotifyRoute: vi.fn().mockResolvedValue({}),
  listNotifySenders: vi.fn()
} }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn() }))
vi.mock('@/api/channelAccount', () => {
  const channelAccountApi = {
    listChannels: vi.fn().mockResolvedValue([]),
    listAccounts: vi.fn().mockResolvedValue([{ id: 41, name: '测试账号', channel_id: 7, owner_user_ids: [12] }])
  }
  return { channelAccountApi, default: channelAccountApi }
})
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn().mockResolvedValue({ channels: [{ id: 7, code: 'legacy_a', label: '历史接入 A' }], accounts: [] })
} }))
vi.mock('@/api/channelGroup', () => ({
  listChannelGroupOptions: vi.fn().mockResolvedValue({
    list: [
      { id: 1, group_code: 'wecom', name: '企业微信', capabilities: { notify_external: true, notify_sender: true } },
      { id: 2, group_code: 'feishu', name: '飞书', capabilities: { notify_external: true, notify_sender: true } },
      { id: 3, group_code: 'telegram', name: 'Telegram', capabilities: { notify_external: true, notify_sender: true } }
    ]
  }),
  listChannelGroups: vi.fn().mockResolvedValue({ list: [] })
}))

let wrapper
beforeEach(async () => {
  vi.clearAllMocks()
  listSystemUsers.mockResolvedValue({ list: [{ id: 12, username: '测试员工' }] })
  leadsApi.listNotifySenders.mockImplementation(async channel => [{
    id: channel === 'wecom' ? 52 : 65, name: `${channel}应用`
  }])
  const i18n = createI18n({
    legacy: false,
    locale: 'zh',
    messages: { zh: { leadNotifyRoutes: {
      senderAccount: '发送应用', noExternal: '不发送外部通知', senderLoading: '正在加载发送应用',
      senderPlaceholder: '选择发送应用', senderRequired: '请选择当前渠道的发送应用',
      senderLoadFailed: '发送应用加载失败', senderLoadRetry: '重试', senderUnavailable: '当前渠道没有可用发送应用'
    } } }
  })
  wrapper = mount(NotifyRoutes, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  await wrapper.get('.page-actions .el-button--primary').trigger('click')
  await settle(wrapper)
  wrapper.getComponent({ name: 'ChannelSelect' }).vm.$emit('update:modelValue', 7)
  await settle(wrapper)
  wrapper.findAllComponents({ name: 'ElSelect' }).find(select => select.props('placeholder') === '选择该渠道下的账号').vm.$emit('update:modelValue', 41)
  await settle(wrapper)
})
afterEach(() => {
  wrapper.unmount()
  ElMessage.closeAll()
})

async function saveRoute() {
  await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
  await settle(wrapper)
}

async function setMethods(methods) {
  const external = methods.find(method => method !== 'in_app') || ''
  const radioGroup = wrapper.getComponent({ name: 'ElRadioGroup' })
  radioGroup.vm.$emit('update:modelValue', external)
  radioGroup.vm.$emit('change', external)
  const inApp = wrapper.findComponent('.notify-in-app')
  inApp.vm.$emit('update:modelValue', methods.includes('in_app'))
  await settle(wrapper)
}

async function chooseSender(id) {
  const selector = wrapper.findComponent('.notify-sender')
  if (!selector.exists()) throw new Error('发送账号选择器尚未渲染')
  selector.vm.$emit('update:modelValue', String(id))
  await settle(wrapper)
}

describe('线索通知路由', () => {
  it('按渠道编码创建路由并发送字符串负责人编号', async () => {
    await chooseSender(52)
    await saveRoute()
    expect(leadsApi.createNotifyRoute).toHaveBeenCalledWith(expect.objectContaining({
      channel: 'legacy_a', channel_account_id: 41, notify_user_ids: ['12'], target: '52'
    }))
  })

  it('缺少发送账号或选择非本渠道账号时拦截外部路由', async () => {
    await saveRoute()
    await chooseSender(41)
    await saveRoute()
    expect(leadsApi.createNotifyRoute).not.toHaveBeenCalled()
  })

  it('切换外部渠道重选发送账号，允许同时站内通知', async () => {
    await chooseSender(52)
    await setMethods(['feishu', 'in_app'])
    expect(leadsApi.listNotifySenders).toHaveBeenLastCalledWith('feishu')
    await saveRoute()
    expect(leadsApi.createNotifyRoute).not.toHaveBeenCalled()
    await chooseSender(65)
    expect(wrapper.findComponent('.notify-sender').props('modelValue')).toBe('65')
    expect(leadsApi.listNotifySenders).toHaveBeenLastCalledWith('feishu')
    await saveRoute()
    expect(leadsApi.createNotifyRoute).toHaveBeenCalledWith(expect.objectContaining({
      notify_channel: 'feishu', notify_types: ['feishu', 'in_app'], target: '65'
    }))
  })

  it('仅站内通知时清除外部发送账号', async () => {
    await chooseSender(52)
    await setMethods(['in_app'])
    expect(wrapper.find('.notify-sender').exists()).toBe(false)
    await saveRoute()
    expect(leadsApi.createNotifyRoute).toHaveBeenCalledWith(expect.objectContaining({ notify_channel: 'in_app', target: '' }))
  })

  it('加载失败时清空选项并可重试，过期的响应不会替换新账号', async () => {
    let resolvePrevious
    leadsApi.listNotifySenders.mockReturnValueOnce(new Promise(resolve => { resolvePrevious = resolve }))
    await setMethods(['feishu'])
    leadsApi.listNotifySenders.mockRejectedValueOnce(new Error('error'))
    await setMethods(['telegram'])
    await wrapper.get('.retry-senders').trigger('click')
    await settle(wrapper)
    resolvePrevious([{ id: 52, name: '旧应用' }])
    await settle(wrapper)
    await chooseSender(65)
    await saveRoute()
    expect(leadsApi.createNotifyRoute).toHaveBeenCalledWith(expect.objectContaining({ notify_channel: 'telegram', target: '65' }))
  })

  it('数字负责人缺少外部身份时提示缺口', () => {
    expect(wrapper.get('.el-dialog').text()).toContain('测试员工 缺「企业微信」接收身份')
  })
})
