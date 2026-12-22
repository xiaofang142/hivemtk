import { beforeEach, describe, expect, it, vi } from 'vitest'

const http = vi.hoisted(() => ({
  get: vi.fn(() => Promise.resolve({})),
  post: vi.fn(() => Promise.resolve({})),
  put: vi.fn(() => Promise.resolve({})),
  delete: vi.fn(() => Promise.resolve({}))
}))

vi.mock('@/utils/request', () => ({ http }))

import {
  listSupplyChainAgents,
  listSupplyChainAgentModels,
  createSupplyChainAgent,
  updateSupplyChainAgent,
  listSupplyChainBindings,
  updateSupplyChainBinding,
  saveSupplyChainAccountBinding,
  previewSupplyChainBinding,
  listSupplyChainMatchScopes,
  grantSupplyChainMatchScope,
  revokeSupplyChainMatchScope,
  searchSupplyChain,
  getSupplyChainCustomer360,
  getSupplyChainCustomerTags,
  getSupplyChainChat,
  listSupplyChainItems,
  markSupplyChainNotificationRead,
  recordSupplyChainEmployeeAction,
  openSupplyChainLead,
  clickSupplyChainSource,
  getSupplyChainNotificationDetail,
  askCrmAssistant,
  deleteSupplyChainAgent
} from '@/api/supplyChain'
import * as supplyChainApi from '@/api/supplyChain'
import { channelAccountApi } from '@/api/channelAccount'

beforeEach(() => {
  vi.clearAllMocks()
})

describe('supplyChain API', () => {
  it('智能体配置接口使用配置路径并原样传递请求体', async () => {
    await listSupplyChainAgents()
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/config/agents')

    await listSupplyChainAgentModels()
    expect(http.get).toHaveBeenCalledWith('/api/llm/models', { purpose: 'agent' })

    const createPayload = {
      name: '智能体', description: '负责撮合', extraction_model: 'deepseek-chat', matching_model: 'gpt-4o-mini', status: 'disabled', system_prompt: '提示', matching_prompt: '排序偏好'
    }
    await createSupplyChainAgent(createPayload)
    expect(http.post).toHaveBeenCalledWith('/api/supply-chain/config/agents', createPayload)

    const updatePayload = {
      agent_id: 1, name: '智能体', description: '更新说明', extraction_model: 'deepseek-chat', matching_model: 'gpt-4o-mini',
      status: 'active', expected_version: 1, system_prompt: '提示', matching_prompt: '排序偏好'
    }
    await updateSupplyChainAgent(updatePayload)
    expect(http.put).toHaveBeenCalledWith('/api/supply-chain/config/agents', updatePayload)
  })

  it('绑定与预览接口使用账号查询参数', async () => {
    const enrichedBinding = {
      id: 9, channel_account_id: '31', agent_id: 7, enabled: true, version: 2,
      account_name: '账号甲', account_status: 0, channel_code: 'wecom'
    }
    http.get.mockResolvedValueOnce({ list: [enrichedBinding], total: 1 })
    const bindingList = await listSupplyChainBindings()
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/config/bindings')
    expect(bindingList.list[0]).toMatchObject({
      account_name: '账号甲', account_status: 0, channel_code: 'wecom'
    })

    const payload = { channel_account_id: '31', agent_id: 1, enabled: false, expected_version: 0, reason: '绑定' }
    await updateSupplyChainBinding(payload)
    expect(http.put).toHaveBeenCalledWith('/api/supply-chain/config/bindings', payload)

    const simplePayload = { channel_account_id: '31', agent_id: 1, enabled: true, reason: '授权账号' }
    await saveSupplyChainAccountBinding(simplePayload)
    expect(http.put).toHaveBeenCalledWith('/api/supply-chain/config/account-bindings', simplePayload)

    await previewSupplyChainBinding('31')
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/config/bindings/preview', { channel_account_id: '31' })
  })

  it('额外授权账号使用管理面 managed 接口与分页查询参数', async () => {
    await channelAccountApi.managedAccounts({ limit: 200, offset: 0 })
    expect(http.get).toHaveBeenCalledWith('/api/channel-accounts/managed', { limit: 200, offset: 0 })
  })

  it('撮合授权按智能体读取记录与提交，撤销携带版本和原因', async () => {
    await listSupplyChainMatchScopes()
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/match-scopes')
    await listSupplyChainMatchScopes({ agent_id: 7 })
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/match-scopes', { agent_id: 7 })

    const grantPayload = { agent_id: 7, account_ids: ['31'], reason: '授权账号', expires_at: null }
    await grantSupplyChainMatchScope(grantPayload)
    expect(http.post).toHaveBeenCalledWith('/api/supply-chain/match-scopes', grantPayload)

    const revokePayload = { reason: '撤销', version: 1 }
    await revokeSupplyChainMatchScope('scope/1', revokePayload)
    expect(http.delete).toHaveBeenCalledWith('/api/supply-chain/match-scopes/scope%2F1', undefined, { data: revokePayload })
  })

  it('工作台查询接口使用供应链查询路径并传递筛选分页参数', async () => {
    await searchSupplyChain({ keyword: '上海', status: 'active', page: 2 })
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/search', { keyword: '上海', status: 'active', page: 2 })

    await getSupplyChainCustomer360({ customer_id: 'cust-1', buyer_page: 1, seller_page: 2 })
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/customer360', { customer_id: 'cust-1', buyer_page: 1, seller_page: 2 })

    await getSupplyChainCustomerTags('cust-1', { include_historical: true })
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/customer-tags', { customer_id: 'cust-1', include_historical: true })

    await getSupplyChainChat({ session_id: 'sess-1', message_id: 'msg-1' })
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/chat', { session_id: 'sess-1', message_id: 'msg-1' })

    await listSupplyChainItems({ role: 'seller', status: 'active' })
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/items', { role: 'seller', status: 'active' })
  })

  it('通知已读、打开、来源点击与业务处置使用彼此独立的接口或动作', async () => {
    await markSupplyChainNotificationRead('notif-1')
    expect(http.post).toHaveBeenCalledWith('/api/supply-chain/notifications/notif-1/read', {})

    await recordSupplyChainEmployeeAction('notif-1', { action: 'claimed', customer_id: 'cust-1', before_state: 'unprocessed', after_state: 'claimed' })
    expect(http.post).toHaveBeenCalledWith('/api/supply-chain/notifications/notif-1/actions', {
      action: 'claimed',
      customer_id: 'cust-1',
      before_state: 'unprocessed',
      after_state: 'claimed'
    })

    await openSupplyChainLead('notif-1', { customer_id: 'cust-1', before_state: 'unprocessed', after_state: 'unprocessed' })
    expect(http.post).toHaveBeenLastCalledWith('/api/supply-chain/notifications/notif-1/actions', {
      customer_id: 'cust-1',
      before_state: 'unprocessed',
      after_state: 'unprocessed',
      action: 'opened'
    })

    await clickSupplyChainSource('notif-1', { customer_id: 'cust-1', session_id: 'sess-1', message_id: 'msg-1', before_state: 'unprocessed', after_state: 'unprocessed' })
    expect(http.post).toHaveBeenLastCalledWith('/api/supply-chain/notifications/notif-1/actions', {
      customer_id: 'cust-1',
      session_id: 'sess-1',
      message_id: 'msg-1',
      before_state: 'unprocessed',
      after_state: 'unprocessed',
      action: 'source_clicked'
    })
  })

  it('通知详情按通知与接收人路径读取并编码路径参数', async () => {
    await getSupplyChainNotificationDetail('notif/1', '42')
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/notifications/notif%2F1/recipients/42')
  })

  it('CRM 助手使用管理端只读问答接口并原样传递载荷，供应链个人助手入口已移除', async () => {
    await askCrmAssistant({ question: '谁能承接投流需求？' })
    expect(http.post).toHaveBeenCalledWith('/api/manage/crm/assistant/ask', { question: '谁能承接投流需求？' })
    expect(supplyChainApi.askSupplyChainAssistant).toBeUndefined()
  })

  it('删除智能体请求编码路径参数并携带期望版本', async () => {
    const payload = { agent_id: 'agent/with?reserved#chars', expected_version: 2 }
    await deleteSupplyChainAgent(payload)
    expect(http.delete).toHaveBeenCalledWith('/api/supply-chain/config/agents/agent%2Fwith%3Freserved%23chars', undefined, { data: payload })
  })
})
