import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElMessageBox, ElOption, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import { fmtTime } from '@/utils/time'
import AgentStatus from '@/views/customerService/AgentStatus.vue'
import { settle } from './settle-helper'

const agentsApi = vi.hoisted(() => ({
  listAllAgents: vi.fn(), createAgent: vi.fn(), updateAgentStatus: vi.fn(),
  goOnline: vi.fn(), goOffline: vi.fn(), getAgentSessions: vi.fn()
}))
vi.mock('@/api/customerService.js', () => agentsApi)
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), channelLabel: channel => channel })
}))

const agents = [
  { id: 5, agent_id: 18, agent_name: 'Alice', status: 'online', active_sessions: 1, max_sessions: 5 },
  { id: 37, agent_id: 72, agent_name: '张三', status: 'busy', active_sessions: 0, max_sessions: 5 },
  { id: 91, agent_id: 43, agent_name: '李四', status: 'offline', active_sessions: 0, max_sessions: 3 }
]
const session = {
  id: 712, session_id: 'chat-18', agent_id: 18, user_name: '当前客户', status: 'human_handling',
  created_at: '2026-12-14T06:32:09+08:00', group_code: 'web'
}
let wrapper

beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  agentsApi.listAllAgents.mockResolvedValue(agents)
  agentsApi.getAgentSessions.mockResolvedValue([session])
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
})

async function openPage() {
  wrapper = mount(AgentStatus, { attachTo: document.body, global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

async function openCreate() {
  await wrapper.get('.header-card button').trigger('click')
  await settle(wrapper)
  await wrapper.get('.el-dialog .el-form-item:first-child input').setValue('123')
  await wrapper.get('.el-dialog .el-form-item:first-child input').trigger('change')
}

it('按展示的姓名和坐席 ID 过滤，忽略首尾空格，不匹配状态表主键', async () => {
  await openPage()
  const search = wrapper.get('.card-header input')
  await search.setValue(' aLI ')
  expect(wrapper.get('tbody').text()).toContain('Alice')
  expect(wrapper.get('tbody').text()).not.toContain('张三')
  await search.setValue('72')
  expect(wrapper.get('tbody').text()).toContain('张三')
  await search.setValue('37')
  expect(wrapper.get('tbody').text()).not.toContain('张三')
  await search.setValue('')
  expect(wrapper.get('tbody').text()).toContain('李四')
})

it('忙碌状态不计入离线，筛选不改变全列表的统计', async () => {
  await openPage()
  await wrapper.get('.card-header input').setValue('李四')
  expect(wrapper.get('.stat-row').text()).toContain('离线坐席1')
  expect(wrapper.get('.stat-row').text()).toContain('坐席总数3')
})

it('读取失败隐藏数字，重试成功后才展示空列表', async () => {
  agentsApi.listAllAgents.mockRejectedValueOnce(new Error('timeout')).mockResolvedValueOnce([])
  await openPage()
  expect(wrapper.find('.stat-row').exists()).toBe(false)
  expect(wrapper.text()).toContain('加载坐席失败')
  await wrapper.get('[role="alert"] button').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.stat-row').text()).toContain('坐席总数0')
  expect(wrapper.text()).not.toContain('加载坐席失败')
})

it('展示会话标识、接待状态和接口创建时间', async () => {
  await openPage()
  await wrapper.get('tbody tr:first-child button:last-child').trigger('click')
  await settle(wrapper)
  expect(agentsApi.getAgentSessions).toHaveBeenCalledWith(18)
  const dialog = wrapper.get('.el-dialog').text()
  expect(dialog).toContain('chat-18')
  expect(dialog).toContain('人工接待中')
  expect(dialog).toContain(fmtTime(session.created_at))
})

it('切换坐席后忽略上一位的迟到会话', async () => {
  const previous = Promise.withResolvers()
  agentsApi.getAgentSessions.mockReturnValueOnce(previous.promise).mockResolvedValueOnce([
    { ...session, agent_id: 72, session_id: 'chat-72', status: 'waiting', user_name: '新客户' }
  ])
  await openPage()
  await wrapper.get('tbody tr:first-child button:last-child').trigger('click')
  await settle(wrapper)
  await wrapper.get('.el-dialog__headerbtn').trigger('click')
  await settle(wrapper)
  await wrapper.get('tbody tr:nth-child(2) button:last-child').trigger('click')
  await settle(wrapper)
  previous.resolve([session])
  await settle(wrapper)
  expect(wrapper.get('.el-dialog').text()).toContain('新客户')
  expect(wrapper.get('.el-dialog').text()).toContain('等待接入')
  expect(wrapper.get('.el-dialog').text()).not.toContain('当前客户')
})

it('会话归属不匹配时不展示客户，允许重新读取', async () => {
  agentsApi.getAgentSessions.mockResolvedValueOnce([{ ...session, agent_id: 72 }])
  await openPage()
  await wrapper.get('tbody tr:first-child button:last-child').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.el-dialog').text()).toContain('加载会话失败')
  expect(wrapper.get('.el-dialog').text()).not.toContain('当前客户')
  await wrapper.get('.el-dialog__body button').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.el-dialog').text()).toContain('当前客户')
})

it('新增时拒绝空白姓名和超过 100 字符的姓名', async () => {
  await openPage()
  await openCreate()
  const name = wrapper.get('.el-dialog input[type="text"]')
  await name.setValue('   ')
  await wrapper.get('.el-dialog__footer button:last-child').trigger('click')
  expect(agentsApi.createAgent).not.toHaveBeenCalled()
  await name.setValue('李'.repeat(101))
  await wrapper.get('.el-dialog__footer button:last-child').trigger('click')
  expect(agentsApi.createAgent).not.toHaveBeenCalled()
})

it('保存中重复点击只提交一次，发送修剪过的姓名和整数上限', async () => {
  const pending = Promise.withResolvers()
  agentsApi.createAgent.mockReturnValue(pending.promise)
  await openPage()
  await openCreate()
  await wrapper.get('.el-dialog input[type="text"]').setValue('  Lina  ')
  const submit = wrapper.get('.el-dialog__footer button:last-child')
  await submit.trigger('click')
  await submit.trigger('click')
  expect(agentsApi.createAgent).toHaveBeenCalledTimes(1)
  expect(agentsApi.createAgent).toHaveBeenCalledWith({ agent_id: 123, agent_name: 'Lina', max_sessions: 5 })
  pending.resolve({ agent_id: 123 })
  await settle(wrapper)
  expect(agentsApi.listAllAgents).toHaveBeenCalledTimes(2)
})

it('有会话的坐席禁用快捷下线和编辑框离线选项', async () => {
  await openPage()
  expect(wrapper.get('tbody tr:first-child button:first-child').element.disabled).toBe(true)
  await wrapper.get('tbody tr:first-child button:nth-child(2)').trigger('click')
  await settle(wrapper)
  const offline = wrapper.findAllComponents(ElOption).find(option => option.props('value') === 'offline')
  expect(offline.props('disabled')).toBe(true)
  wrapper.getComponent(ElSelect).vm.$emit('update:modelValue', 'offline')
  await wrapper.get('.el-dialog__footer button:last-child').trigger('click')
  expect(agentsApi.updateAgentStatus).not.toHaveBeenCalled()
  expect(agentsApi.goOffline).not.toHaveBeenCalled()
})

it('编辑期间新增会话时由下线接口拒绝，保留弹窗且不再调用通用更新', async () => {
  agentsApi.goOffline.mockRejectedValueOnce(new Error('还有未完成的会话'))
  const confirmation = vi.spyOn(ElMessageBox, 'confirm').mockResolvedValueOnce('confirm')
  await openPage()
  await wrapper.get('tbody tr:nth-child(2) button:nth-child(2)').trigger('click')
  await settle(wrapper)
  wrapper.getComponent(ElSelect).vm.$emit('update:modelValue', 'offline')
  await wrapper.get('.el-dialog__footer button:last-child').trigger('click')
  await settle(wrapper)
  expect(agentsApi.goOffline).toHaveBeenCalledWith(72)
  expect(agentsApi.updateAgentStatus).not.toHaveBeenCalled()
  expect(wrapper.get('.el-dialog').isVisible()).toBe(true)
  expect(agentsApi.listAllAgents).toHaveBeenCalledTimes(1)
  confirmation.mockRestore()
})

it('修改接待上限后禁止同时下线，防止静默丢弃上限或分两次写入', async () => {
  await openPage()
  await wrapper.get('tbody tr:nth-child(2) button:nth-child(2)').trigger('click')
  await settle(wrapper)
  await wrapper.get('.el-dialog .el-input-number__increase').trigger('keydown', { key: 'Enter' })
  expect(wrapper.get('.el-dialog .el-input-number input').element.value).toBe('6')
  const offline = wrapper.findAllComponents(ElOption).find(option => option.props('value') === 'offline')
  expect(offline.props('disabled')).toBe(true)
  expect(wrapper.get('.el-dialog').text()).toContain('请先单独保存接待上限')
  wrapper.getComponent(ElSelect).vm.$emit('update:modelValue', 'offline')
  await wrapper.get('.el-dialog__footer button:last-child').trigger('click')
  expect(agentsApi.updateAgentStatus).not.toHaveBeenCalled()
  expect(agentsApi.goOffline).not.toHaveBeenCalled()
})

it('离线坐席只允许切换到在线，状态更新绑定坐席 ID 并防重', async () => {
  const pending = Promise.withResolvers()
  agentsApi.updateAgentStatus.mockReturnValue(pending.promise)
  await openPage()
  await wrapper.get('tbody tr:nth-child(3) button:nth-child(2)').trigger('click')
  await settle(wrapper)
  const busy = wrapper.findAllComponents(ElOption).find(option => option.props('value') === 'busy')
  expect(busy.props('disabled')).toBe(true)
  wrapper.getComponent(ElSelect).vm.$emit('update:modelValue', 'online')
  const submit = wrapper.get('.el-dialog__footer button:last-child')
  await submit.trigger('click')
  await submit.trigger('click')
  expect(agentsApi.updateAgentStatus).toHaveBeenCalledTimes(1)
  expect(agentsApi.updateAgentStatus).toHaveBeenCalledWith(43, { status: 'online', max_sessions: 3 })
  pending.resolve()
  await settle(wrapper)
})
