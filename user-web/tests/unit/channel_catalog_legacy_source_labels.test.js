import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('@/api/channelCatalog', () => ({
  default: { catalog: vi.fn() },
  channelCatalogApi: { catalog: vi.fn() }
}))
vi.mock('@/api/channelAccount', () => ({
  default: { listAccounts: vi.fn() },
  channelAccountApi: { listAccounts: vi.fn() }
}))
vi.mock('@/api/channelGroup', () => ({
  listChannelGroups: vi.fn(),
  listChannelGroupOptions: vi.fn()
}))

import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { useChannelGroupStore } from '@/stores/channelGroup'

describe('channelCatalog 规范分组与来源展示', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('来源渠道只保留规范值中文标签，不再识别旧别名', () => {
    const catalog = useChannelCatalogStore()
    expect(catalog.channelLabel('douyin')).toBe('抖音')
    expect(catalog.channelLabel('xiaohongshu')).toBe('小红书')
    expect(catalog.channelLabel('personal_wx')).toBe('个人微信')
    expect(catalog.channelLabel('wechat_official')).toBe('微信公众号')
    expect(catalog.channelLabel('')).toBe('')
    expect(catalog.channelLabel('xhs')).toBe('xhs')
    expect(catalog.channelLabel('unknown-raw')).toBe('unknown-raw')
  })

  it('账号下拉只按 group_code 过滤，不再接受数字渠道 ID 或旧渠道码', () => {
    const catalog = useChannelCatalogStore()
    catalog.accounts = [{
      id: 7, group_code: 'sagex', name: 'SageX 客服号'
    }]
    expect(catalog.accountOptions('sagex')).toHaveLength(1)
    expect(catalog.accountOptions('douyin')).toHaveLength(0)
    expect(catalog.accountOptions(31)).toHaveLength(0)
    expect(catalog.accountOptions()).toHaveLength(1)
  })

  it('分组名称来自分组目录，未知编码原样保留', () => {
    const groupStore = useChannelGroupStore()
    const catalog = useChannelCatalogStore()
    groupStore.groups = [{ group_code: 'sagex', name: '自定义分组名' }]
    expect(catalog.channelLabel('SageX')).toBe('自定义分组名')
    expect(catalog.channelLabel('wecomcs')).toBe('企业微信客服')
    expect(catalog.channelLabel('unknown-raw')).toBe('unknown-raw')
    expect(catalog.channelLabel('wechat_official')).toBe('微信公众号')
  })
})
