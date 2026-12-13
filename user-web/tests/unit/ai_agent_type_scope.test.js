import { expect, it, vi } from 'vitest'
import {
  AI_AGENT_DEDICATED_TYPES,
  AI_AGENT_REPLY_TYPES,
  filterGeneralAiAgents,
  filterReplyAiAgents,
  isDedicatedAiAgentType,
  isReplyAiAgentType
} from '@/constants/aiAgentType'

const agentRows = [
  { id: 41, agent_type: 'sales' },
  { id: 42, agent_type: 'customer_service' },
  { id: 43, agent_type: 'hybrid' },
  { id: 63, agent_type: 'lead_mining' },
  { id: 67, agent_type: 'customer_profile' },
  { id: 71, agent_type: 'marketing' },
  { id: 68, agent_type: 'future_type' },
  { id: 69, agent_type: '' },
  { id: 70 }
]

it('独立管理入口的类型只有线索发现与客户画像', () => {
  expect([...AI_AGENT_DEDICATED_TYPES]).toEqual(['lead_mining', 'customer_profile'])
  expect(isDedicatedAiAgentType('customer_profile')).toBe(true)
  expect(isDedicatedAiAgentType('lead_mining')).toBe(true)
  expect(isDedicatedAiAgentType('sales')).toBe(false)
  expect(isDedicatedAiAgentType(undefined)).toBe(false)
})

it('回复类白名单只含销售客服混合', () => {
  expect([...AI_AGENT_REPLY_TYPES]).toEqual(['sales', 'customer_service', 'hybrid'])
  expect(isReplyAiAgentType('hybrid')).toBe(true)
  expect(isReplyAiAgentType('customer_profile')).toBe(false)
})

it('通用选择下拉滤掉客户画像与线索发现', () => {
  const ids = filterGeneralAiAgents(agentRows).map((agent) => agent.id)
  expect(ids).toEqual([41, 42, 43, 71, 68, 69, 70])
  expect(ids).not.toContain(67)
  expect(ids).not.toContain(63)
})

it('回复配置下拉只保留销售客服混合', () => {
  expect(filterReplyAiAgents(agentRows).map((agent) => agent.id)).toEqual([41, 42, 43])
  expect(filterReplyAiAgents(agentRows).map((agent) => agent.id)).not.toContain(67)
})

it('非数组入参不抛错', () => {
  expect(filterGeneralAiAgents(undefined)).toEqual([])
  expect(filterReplyAiAgents(null)).toEqual([])
  expect(filterGeneralAiAgents({ list: agentRows })).toEqual([])
})
