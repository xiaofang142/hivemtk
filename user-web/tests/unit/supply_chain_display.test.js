import { describe, expect, it } from 'vitest'
import {
  looksLikeTechnicalIdentifier,
  readableAccountName,
  readableAuthorName,
  readableCustomerName
} from '@/utils/supplyChainDisplay'

describe('供应链展示名称', () => {
  it('保留渠道账号名称等可读文本，仅将 UUID、长哈希与系统标识视为技术 ID', () => {
    expect(looksLikeTechnicalIdentifier('sc-e2e-20261222-家教-家长-林')).toBe(false)
    expect(readableAccountName('sc-e2e-20261222-家教-家长-林')).toBe('sc-e2e-20261222-家教-家长-林')
    expect(readableAccountName('a5356458-60d2-4e5e-960d-13f85d94e9c2')).toBe('未知来源账号')
    expect(readableAccountName('sess_qq_11_group')).toBe('未知来源账号')
    expect(readableCustomerName('hub:184779')).toBe('未命名客户')
  })

  it('发言者优先显示姓名，技术 ID 或与作者 ID 相同的值回退到对侧客户名', () => {
    expect(readableAuthorName('最终验收家长', 'author-1', '买方甲')).toBe('最终验收家长')
    expect(readableAuthorName('author-1', 'author-1', '买方甲')).toBe('买方甲')
    expect(readableAuthorName('sess_qq_11', 'author-1', '买方甲')).toBe('买方甲')
    expect(readableAuthorName('', '', '')).toBe('未知发言者')
  })
})
