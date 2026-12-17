import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import ProfileAgents from '@/views/customer360/ProfileAgents.vue'
import { settle } from './settle-helper'

const { listAgents, listAccounts } = vi.hoisted(() => ({ listAgents: vi.fn(), listAccounts: vi.fn() }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents } }))
vi.mock('@/api/channelAccount', () => ({ channelAccountApi: { listAccounts } }))
vi.mock('@/api/llmRouting', () => ({ LlmRoutingApi: { getModelList: async () => [] } }))

const agent = { id: 7, name: '售后画像', status: 1 }
const account = { customer_profile_agent_id: 7, name: '线上客服' }
let wrapper

beforeEach(() => {
  listAgents.mockReset().mockImplementation(async ({ keyword }) => ({ list: keyword ? [] : [agent] }))
  listAccounts.mockReset().mockResolvedValue({ list: [account] })
})

afterEach(() => wrapper?.unmount())

async function openList() {
  wrapper = mount(ProfileAgents, { global: { plugins: [ElementPlus], stubs: { ProfileTagSuggestions: true } } })
  await settle(wrapper)
  return wrapper.get('input[placeholder="名称/说明"]')
}

it('清除无匹配关键词时自动重新查询并恢复智能体及其绑定账号', async () => {
  const keyword = await openList()
  await keyword.setValue('不存在')
  await wrapper.get('.el-form .el-button--primary').trigger('click')
  await settle(wrapper)
  expect(wrapper.text()).toContain('暂无客户画像智能体')
  await wrapper.getComponent({ name: 'ElInput' }).trigger('mouseenter')
  await wrapper.get('.el-input__clear').trigger('click')
  await settle(wrapper)
  expect(keyword.element.value).toBe('')
  expect(wrapper.text()).toContain(agent.name)
  expect(wrapper.text()).toContain(account.name)
  expect(listAgents).toHaveBeenCalledTimes(3)
})

it('迟到的搜索结果不能覆盖最近一次回车查询', async () => {
  const keyword = await openList()
  const previous = Promise.withResolvers()
  listAgents.mockReturnValueOnce(previous.promise)
  await keyword.setValue('旧条件')
  await keyword.trigger('keyup.enter')
  await keyword.setValue('新条件')
  await keyword.trigger('keyup.enter')
  await settle(wrapper)
  expect(wrapper.text()).toContain('暂无客户画像智能体')
  previous.resolve({ list: [agent] })
  await settle(wrapper)
  expect(wrapper.text()).not.toContain(agent.name)
})

it('绑定账号仍在读取时不显示未绑定', async () => {
  const pending = Promise.withResolvers()
  listAccounts.mockReturnValueOnce(pending.promise)
  await openList()
  expect(wrapper.text()).not.toContain('未绑定')
  pending.resolve([account])
  await settle(wrapper)
  expect(wrapper.text()).toContain(account.name)
})

it('账号读取失败时保留智能体，只有成功读取空列表时才显示未绑定', async () => {
  listAccounts.mockRejectedValueOnce(new Error('账号读取失败')).mockResolvedValueOnce({ list: [] })
  const keyword = await openList()
  expect(wrapper.text()).toContain(agent.name)
  expect(wrapper.text()).not.toContain('未绑定')
  await keyword.trigger('keyup.enter')
  await settle(wrapper)
  expect(wrapper.text()).toContain('未绑定')
})
