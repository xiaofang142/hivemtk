import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import AccountRuntimeCheck from '@/views/channels/AccountRuntimeCheck.vue'
import channelAccountApi from '@/api/channelAccount'
import adapterAccountApi from '@/api/adapterAccount'
import { agentModelStatusApi } from '@/api/agentModelStatus'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: { getAccount: vi.fn() } }))
vi.mock('@/api/adapterAccount', () => ({ default: { list: vi.fn() } }))
vi.mock('@/api/agentModelStatus', () => ({ agentModelStatusApi: { get: vi.fn() } }))

const account = {
  id: 67,
  group_code: 'feishu',
  name: '售前账号',
  status: 1,
  auto_reply_agent_id: 41,
  lead_mining_agent_id: null,
  customer_profile_agent_id: null
}
const modelStatus = {
  requested_model: 'model-a',
  registered: 1,
  enabled: 1,
  loaded: 1,
  matching: 1,
  instance_id: 'instance-a',
  load_version: 'version-a',
  reason: 'available',
  numerator: 0,
  denominator: 0
}

let wrapper

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  channelAccountApi.getAccount.mockReset().mockResolvedValue(account)
  adapterAccountApi.list.mockReset().mockResolvedValue({
    list: [{ id: 5, group_code: 'feishu', channel_account_id: 67, account_name: '飞书应用', identify_code: 'private-code' }],
    page: 1,
    page_size: 200,
    total: 1
  })
  agentModelStatusApi.get.mockReset().mockResolvedValue(modelStatus)
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = 'zh'
})

function mountCheck(accountId = 67) {
  wrapper = mount(AccountRuntimeCheck, {
    props: { accountId },
    global: { plugins: [ElementPlus, i18n] }
  })
  return wrapper
}

describe('渠道账号运行证据检查', () => {
  it('挂载时不请求，点击后只核对确切账号、平台关联和已绑定模块', async () => {
    mountCheck()
    await settle(wrapper)
    expect(channelAccountApi.getAccount).not.toHaveBeenCalled()
    expect(adapterAccountApi.list).not.toHaveBeenCalled()
    expect(agentModelStatusApi.get).not.toHaveBeenCalled()

    await wrapper.get('[data-testid="runtime-check-start"]').trigger('click')
    await settle(wrapper)

    expect(channelAccountApi.getAccount).toHaveBeenCalledExactlyOnceWith(67)
    expect(adapterAccountApi.list).toHaveBeenCalledExactlyOnceWith({ group_code: 'feishu', page: 1, page_size: 200 })
    expect(agentModelStatusApi.get).toHaveBeenCalledExactlyOnceWith(67, { module: 'reply', agent_id: 41 })
    expect(wrapper.text()).toContain('售前账号')
    expect(wrapper.text()).toContain('飞书应用')
    expect(wrapper.text()).toContain('model-a')
    expect(wrapper.text()).toContain('instance-a')
    expect(wrapper.text()).not.toContain('private-code')
    expect(wrapper.text()).toMatch(/回执.*未知|delivery receipt.*unknown/i)
    expect(wrapper.text()).not.toMatch(/消息正文|message content/i)
  })

  it('关联缺失时不按名称匹配，并明确显示平台关联未知', async () => {
    adapterAccountApi.list.mockResolvedValueOnce({
      list: [{ id: 5, group_code: 'feishu', channel_account_id: null, account_name: '售前账号' }],
      page: 1,
      page_size: 200,
      total: 1
    })
    mountCheck()
    await wrapper.get('[data-testid="runtime-check-start"]').trigger('click')
    await settle(wrapper)

    expect(wrapper.text()).toMatch(/关联.*未知|association.*unknown/i)
    expect(wrapper.text()).not.toContain('飞书应用')
    expect(wrapper.text()).not.toContain('private-code')
  })

  it('账号切换后忽略前一账号的延迟诊断结果', async () => {
    const lateModelStatus = Promise.withResolvers()
    channelAccountApi.getAccount.mockImplementation((accountId) => accountId === 67
      ? Promise.resolve(account)
      : Promise.resolve({ ...account, id: 68, name: '售后账号' }))
    agentModelStatusApi.get.mockReturnValueOnce(lateModelStatus.promise).mockResolvedValueOnce({ ...modelStatus, requested_model: 'model-b' })
    mountCheck()
    await wrapper.get('[data-testid="runtime-check-start"]').trigger('click')
    await settle(wrapper)
    expect(agentModelStatusApi.get).toHaveBeenCalledExactlyOnceWith(67, { module: 'reply', agent_id: 41 })
    await wrapper.setProps({ accountId: 68 })
    await wrapper.get('[data-testid="runtime-check-start"]').trigger('click')
    await settle(wrapper)

    lateModelStatus.resolve(modelStatus)
    await settle(wrapper)

    expect(wrapper.text()).toContain('售后账号')
    expect(wrapper.text()).toContain('model-b')
    expect(wrapper.text()).not.toContain('model-a')
  })
})

it.each([[2, 1, 'available', '可用'], [1, 0, 'disabled', '停用']])('D1 加载 %i 匹配 %i 原因 %s 展示 %s', async (loaded, matching, reason, label) => {
  agentModelStatusApi.get.mockResolvedValueOnce({ ...modelStatus, registered: loaded, enabled: matching, loaded, matching, reason })
  mountCheck()
  await wrapper.get('[data-testid="runtime-check-start"]').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.runtime-model-status').text()).toContain(label)
  expect(wrapper.get('.runtime-model-status').text()).toContain(`已加载 ${loaded}，匹配 ${matching}`)
})
