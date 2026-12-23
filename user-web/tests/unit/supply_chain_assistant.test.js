import { describe, expect, it } from 'vitest'
import {
  assistantAnswerLines,
  assistantEvidenceCards,
  assistantEvidenceKind,
  assistantEvidenceShowsSnippet,
  assistantEvidenceSpecification,
  hasStructuredAssistantEvidence
} from '@/utils/supplyChainAssistant'

describe('供应链助手展示工具', () => {
  it('回答按行拆分并剔除历史 ref 串', () => {
    const lines = assistantAnswerLines('结论：找到 1 条需求（ref: supply_chain_item:abc123）。\n1. 上海徐汇区小学数学家教，预算300元（ref：supply_chain_item:def456）\n- 家长要求有经验')
    expect(lines).toEqual([
      { text: '结论：找到 1 条需求。', list: false },
      { text: '上海徐汇区小学数学家教，预算300元', list: true },
      { text: '家长要求有经验', list: true }
    ])
    expect(assistantAnswerLines('')).toEqual([])
    expect(assistantAnswerLines('说明：pref: keep 内容，ref: supply_chain_item:abc）')).toEqual([{ text: '说明：pref: keep 内容，）', list: false }])
  })

  it('识别结构化证据类型并将规格 JSON 转为可读文本', () => {
    expect(assistantEvidenceKind({ object_type: 'supply_chain_item' })).toBe('item')
    expect(assistantEvidenceKind({ object_type: 'supply_chain_match' })).toBe('match')
    expect(assistantEvidenceKind({ object_type: 'source_evidence' })).toBe('source')
    expect(assistantEvidenceKind({ object_type: 'customer_knowledge' })).toBe('knowledge')
    expect(assistantEvidenceKind({ source: 'suppliers' })).toBe('supplier')
    expect(assistantEvidenceKind({ source: 'message_hub' })).toBe('source')
    const entry = { specification: '{"年级":"小学","科目":"英语"}' }
    expect(assistantEvidenceSpecification(entry)).toBe('年级: 小学；科目: 英语')
    expect(assistantEvidenceSpecification({ specification: '家教服务 求推荐家教 {"年级":"小学","科目":"英语"}' })).toBe('家教服务 求推荐家教（年级: 小学；科目: 英语）')
    expect(hasStructuredAssistantEvidence(entry)).toBe(true)
    expect(assistantEvidenceShowsSnippet({ ...entry, snippet: '原始摘要' })).toBe(false)
  })

  it('旧证据无结构化字段时保留摘要回退', () => {
    const entry = { ref: 'ref-1', source: 'supply_chain_matches', object_type: 'supply_chain_match', snippet: '小班课服务' }
    expect(hasStructuredAssistantEvidence(entry)).toBe(false)
    expect(assistantEvidenceShowsSnippet(entry)).toBe(true)
    expect(assistantEvidenceShowsSnippet({ source: 'suppliers', title: '供应商甲', snippet: '备注' })).toBe(true)
  })

  it('证据按引用状态置顶并保留原始顺序', () => {
    const cards = assistantEvidenceCards([
      { ref: 'a', source: 'supply_chain_items', title: 'A' },
      { ref: 'b', source: 'supply_chain_matches', title: 'B' },
      { ref: 'c', source: 'message_hub', excerpt: 'C' }
    ], ['b'])
    expect(cards.map(card => card.ref)).toEqual(['b', 'a', 'c'])
    expect(cards.map(card => card.cited)).toEqual([true, false, false])
    expect(cards.map(card => card.index)).toEqual([1, 0, 2])
  })
})
