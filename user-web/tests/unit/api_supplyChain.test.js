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
  createSupplyChainAgent,
  updateSupplyChainAgent,
  listSupplyChainBindings,
  updateSupplyChainBinding,
  saveSupplyChainAccountBinding,
  previewSupplyChainBinding,
  replaceSupplyChainAccountNotificationGroupMembers,
  listSupplyChainMatchScopes,
  grantSupplyChainMatchScope,
  revokeSupplyChainMatchScope,
  searchSupplyChain,
  getSupplyChainCustomer360,
  getSupplyChainChat,
  listSupplyChainItems,
  markSupplyChainNotificationRead,
  recordSupplyChainEmployeeAction,
  openSupplyChainLead,
  clickSupplyChainSource,
  getSupplyChainNotificationDetail,
  askSupplyChainAssistant,
  askCrmAssistant,
  listSupplyChainNotificationGroups,
  deleteSupplyChainAgent
} from '@/api/supplyChain'

beforeEach(() => {
  vi.clearAllMocks()
})

describe('supplyChain API', () => {
  it('智能体配置接口使用配置路径并原样传递请求体', async () => {
    await listSupplyChainAgents()
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/config/agents')

    const createPayload = { name: '智能体', reason: '创建' }
    await createSupplyChainAgent(createPayload)
    expect(http.post).toHaveBeenCalledWith('/api/supply-chain/config/agents', createPayload)

    const updatePayload = { agent_id: 1, name: '智能体', status: 'active', expected_version: 1, reason: '启用' }
    await updateSupplyChainAgent(updatePayload)
    expect(http.put).toHaveBeenCalledWith('/api/supply-chain/config/agents', updatePayload)
  })

  it('绑定与预览接口使用账号查询参数', async () => {
    await listSupplyChainBindings()
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/config/bindings')

    const payload = { channel_account_id: '31', agent_id: 1, enabled: false, expected_version: 0, reason: '绑定' }
    await updateSupplyChainBinding(payload)
    expect(http.put).toHaveBeenCalledWith('/api/supply-chain/config/bindings', payload)

    const simplePayload = { channel_account_id: '31', agent_id: 1, enabled: true, reason: '授权账号' }
    await saveSupplyChainAccountBinding(simplePayload)
    expect(http.put).toHaveBeenCalledWith('/api/supply-chain/config/account-bindings', simplePayload)

    await previewSupplyChainBinding('31')
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/config/bindings/preview', { channel_account_id: '31' })
  })

  it('通知组与撮合范围接口传递原因、版本和删除请求体', async () => {
    const groupPayload = { group_id: 'g1', channel_account_ids: ['31'], expected_version: 1, employee_user_ids: [41], reason: '配置通知组' }
    await replaceSupplyChainAccountNotificationGroupMembers(groupPayload)
    expect(http.put).toHaveBeenCalledWith('/api/supply-chain/account-notification-groups/members', groupPayload)

    await listSupplyChainMatchScopes()
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/match-scopes')

    const grantPayload = { group_id: 'g1', group_version: 1, account_ids: ['31'], version: 1, reason: '授权' }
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

  it('个人助手使用管理端只读问答接口并原样传递载荷', async () => {
    await askCrmAssistant({ question: '谁能承接投流需求？' })
    expect(http.post).toHaveBeenCalledWith('/api/manage/crm/assistant/ask', { question: '谁能承接投流需求？' })

    await askSupplyChainAssistant({ question: '查供应商报价' })
    expect(http.post).toHaveBeenLastCalledWith('/api/manage/crm/assistant/ask', { question: '查供应商报价' })

    await askSupplyChainAssistant('查客户知识出处')
    expect(http.post).toHaveBeenLastCalledWith('/api/manage/crm/assistant/ask', { question: '查客户知识出处' })
  })

  it('配置页通知组列表与删除智能体请求指向对应配置接口', async () => {
    await listSupplyChainNotificationGroups()
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/account-notification-groups')

    const payload = { agent_id: 'agent/with?reserved#chars', expected_version: 2, reason: '删除停用定义' }
    await deleteSupplyChainAgent(payload)
    expect(http.delete).toHaveBeenCalledWith('/api/supply-chain/config/agents/agent%2Fwith%3Freserved%23chars', undefined, { data: payload })
  })
})
