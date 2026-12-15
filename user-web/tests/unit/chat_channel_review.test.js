import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { settle } from './settle-helper'
import List from '@/views/chatChannel/List.vue'
import Create from '@/views/chatChannel/Create.vue'
import Edit from '@/views/chatChannel/Edit.vue'
import InstallGuide from '@/views/chatChannel/InstallGuide.vue'
import { listChannels, getChannel, createChannel, updateChannel, getPublicChannelInfo } from '@/api/chatChannel'
import { listBindings, createBinding, updateBinding, deleteBinding } from '@/api/channelAgentBinding'
import { listEnabledAgents } from '@/api/aiAgent'

vi.mock('@/api/chatChannel', () => ({ listChannels: vi.fn(), getChannel: vi.fn(), createChannel: vi.fn(), updateChannel: vi.fn(), rotateAppKey: vi.fn(), resetAppSecret: vi.fn(), getPublicChannelInfo: vi.fn() }))
vi.mock('@/api/channelAgentBinding', () => ({ listBindings: vi.fn(), createBinding: vi.fn(), updateBinding: vi.fn(), deleteBinding: vi.fn() }))
vi.mock('@/api/aiAgent', () => ({ listEnabledAgents: vi.fn() }))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => ({ getMenuReturnPath: path => path }) }))
vi.mock('@/api/channelAccount', () => ({ default: { getAccount: vi.fn(async id => ({ id, identify_code: `cid_sample_${id}`, status: 1 })) } }))

const first = { id: 1, channel_id: 'north', app_key: 'sample-A', channel_name: '北站', allowed_origins: 'https://north.example.test', linked_account_id: 21, widget_position: 'bottom-left', status: 'active' }
const second = { id: 2, channel_id: 'south', app_key: 'sample-B', channel_name: '南站', allowed_origins: 'https://south.example.test', linked_account_id: 22, widget_position: 'bottom-right', status: 'active' }
let wrapper
let router

async function openPage(component, path) {
  router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/chatChannel/install-guide/:id?', name: 'ChatChannelInstallGuide', component: InstallGuide },
    { path: '/chatChannel/list', component: List },
    { path: '/chatChannel/create', name: 'ChatChannelCreate', component: Create },
    { path: '/chatChannel/edit/:id', component: Edit }
  ] })
  await router.push(path)
  wrapper = mount(component, { global: { plugins: [router, ElementPlus, i18n] } })
  await settle(wrapper)
}

beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  listChannels.mockResolvedValue({ list: [first, second], total: 2 })
  getChannel.mockImplementation(async id => ({ ...[first, second].find(row => row.channel_id === id) }))
  listEnabledAgents.mockResolvedValue([{ id: 3, name: '坐席甲', agent_type: 'sales' }, { id: 4, name: '坐席乙', agent_type: 'hybrid' }])
  listBindings.mockResolvedValue({ list: [] })
  updateChannel.mockResolvedValue({})
  deleteBinding.mockResolvedValue({})
})
afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  document.body.replaceChildren()
  vi.restoreAllMocks()
})

describe('客服渠道复验', () => {
  it('地址指定非首项，当前渠道、来源和安装模板保持一致', async () => {
    await openPage(InstallGuide, '/chatChannel/install-guide/south')
    expect(wrapper.get('textarea').element.value).toBe(second.allowed_origins)
    const snippet = wrapper.get('.code-block').text()
    expect(snippet).toContain('data-identify-code="cid_sample_22"')
    expect(snippet).toContain('data-position="bottom-right"')
    expect(snippet).not.toContain('sample-B')
  })

  it('没有渠道时连通性按钮不可点', async () => {
    listChannels.mockResolvedValue({ list: [], total: 0 })
    await openPage(InstallGuide, '/chatChannel/install-guide')
    expect(wrapper.get('.test-card button').element.disabled).toBe(true)
    expect(getChannel).not.toHaveBeenCalled()
  })

  it('指定渠道不存在时不可回落其他渠道', async () => {
    getChannel.mockRejectedValue(new Error('渠道不存在'))
    await openPage(InstallGuide, '/chatChannel/install-guide/lost')
    expect(getChannel).toHaveBeenCalledWith('lost')
    expect(wrapper.find('.code-block').exists()).toBe(false)
    expect(wrapper.get('.test-card button').element.disabled).toBe(true)
  })

  it('切换渠道更新地址并丢弃先发晚到的详情与预览草稿', async () => {
    const pending = Promise.withResolvers()
    getChannel.mockResolvedValueOnce(first).mockReturnValueOnce(pending.promise).mockResolvedValueOnce(first)
    await openPage(InstallGuide, '/chatChannel/install-guide/north')
    await wrapper.get('.widget-button').trigger('click')
    await wrapper.get('.window-input input').setValue('未发草稿')
    await wrapper.get('input[value="south"]').setValue()
    await settle(wrapper)
    expect(router.currentRoute.value.params.id).toBe('south')
    expect(wrapper.find('.widget-window').exists()).toBe(false)
    await wrapper.get('input[value="north"]').setValue()
    await settle(wrapper)
    pending.resolve(second)
    await settle(wrapper)
    expect(wrapper.get('textarea').element.value).toBe(first.allowed_origins)
    expect(wrapper.text()).not.toContain('未发草稿')
  })

  it('刷新为空时清除安装代码和可保存的来源', async () => {
    await openPage(InstallGuide, '/chatChannel/install-guide')
    listChannels.mockResolvedValue({ list: [], total: 0 })
    await wrapper.vm.loadChannels()
    await settle(wrapper)
    expect(wrapper.find('.code-block').exists()).toBe(false)
    expect(wrapper.find('textarea').exists()).toBe(false)
  })

  it('切换后不显示上一渠道迟到的连通性结果', async () => {
    const pending = Promise.withResolvers()
    getPublicChannelInfo.mockReturnValueOnce(pending.promise)
    await openPage(InstallGuide, '/chatChannel/install-guide/north')
    await wrapper.get('.test-card button').trigger('click')
    expect(getPublicChannelInfo).toHaveBeenCalledWith(first.app_key, 'cid_sample_21')
    await wrapper.get('input[value="south"]').setValue()
    await settle(wrapper)
    pending.resolve(first)
    await settle(wrapper)
    expect(wrapper.find('.test-result').exists()).toBe(false)
    getPublicChannelInfo.mockResolvedValueOnce(second)
    await wrapper.get('.test-card button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.test-result').text()).toBe('连接成功 · 南站')
  })

  it('无关联账号时只展示占位模板，不把 AppKey 当识别码', async () => {
    getChannel.mockResolvedValueOnce({ ...first, linked_account_id: null })
    await openPage(InstallGuide, '/chatChannel/install-guide/north')
    expect(wrapper.get('.test-card button').element.disabled).toBe(true)
    expect(wrapper.get('.code-block').text()).toContain('YOUR_CHANNEL_IDENTIFY_CODE')
    expect(wrapper.get('.code-block').text()).not.toContain(first.app_key)
  })

  it('失败的筛选和过期的列表请求都不能恢复旧结果', async () => {
    await openPage(List, '/chatChannel/list')
    const pending = Promise.withResolvers()
    listChannels.mockReturnValueOnce(pending.promise).mockRejectedValueOnce(new Error('筛选失败'))
    const delayed = wrapper.vm.loadList()
    await wrapper.vm.loadList()
    pending.resolve({ list: [second], total: 1 })
    await delayed
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('南站')
    expect(wrapper.text()).toContain('筛选失败')
  })

  it('创建后用返回的嵌套渠道编号绑定默认智能体', async () => {
    createChannel.mockResolvedValue({ channel: first, app_key: first.app_key })
    await openPage(Create, '/chatChannel/create')
    wrapper.vm.form.channel_name = '北站'
    wrapper.vm.form.default_agent_id = 3
    wrapper.vm.originsText = first.allowed_origins
    await wrapper.vm.onSubmit()
    expect(createBinding).toHaveBeenCalledWith({ channel_type: 'web_embed', account_id: 'north', agent_id: 3, is_primary: true, enabled: true })
    expect(wrapper.vm.embedCode).not.toContain('data-app-key')
  })

  it('编辑账号默认绑定不误改群组，也不先删除原绑定', async () => {
    listBindings.mockResolvedValue({ list: [{ id: 7, agent_id: 4, is_primary: true, chat_id: 'group' }, { id: 8, agent_id: 3, is_primary: true }] })
    await openPage(Edit, '/chatChannel/edit/north')
    expect(wrapper.vm.form.default_agent_id).toBe(3)
    wrapper.vm.form.default_agent_id = 4
    await wrapper.vm.onSubmit()
    expect(updateBinding).toHaveBeenCalledWith(8, expect.objectContaining({ account_id: 'north', agent_id: 4 }))
    expect(deleteBinding).not.toHaveBeenCalled()
  })

  it('加载失败时无可提交的空白编辑表单', async () => {
    getChannel.mockRejectedValue(new Error('渠道已移除'))
    await openPage(Edit, '/chatChannel/edit/north')
    expect(wrapper.text()).toContain('渠道已移除')
    expect(wrapper.find('form').exists()).toBe(false)
    expect(updateChannel).not.toHaveBeenCalled()
  })

  it('清空默认智能体只移除账号级记录，失败时保留编辑页', async () => {
    listBindings.mockResolvedValue({ list: [{ id: 7, agent_id: 4, is_primary: true, chat_id: 'group' }, { id: 8, agent_id: 3, is_primary: true }] })
    deleteBinding.mockRejectedValueOnce(new Error('未保存'))
    await openPage(Edit, '/chatChannel/edit/north')
    wrapper.vm.form.default_agent_id = undefined
    await wrapper.vm.onSubmit()
    expect(deleteBinding).toHaveBeenCalledExactlyOnceWith(8)
    expect(router.currentRoute.value.params.id).toBe('north')
    expect(wrapper.find('form').exists()).toBe(true)
  })
})
