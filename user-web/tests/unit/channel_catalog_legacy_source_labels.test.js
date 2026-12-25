import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('@/api/channelCatalog', () => ({
  default: { catalog: vi.fn() },
  channelCatalogApi: { catalog: vi.fn() }
}))
vi.mock('@/api/channelAccount', () => ({
  default: { listChannels: vi.fn() },
  channelAccountApi: { listChannels: vi.fn() }
}))
vi.mock('@/api/channelGroup', () => ({
  listChannelGroups: vi.fn(),
  listChannelGroupOptions: vi.fn()
}))

import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { useChannelGroupStore } from '@/stores/channelGroup'

describe('channelCatalog 展示旧品牌来源渠道', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('旧品牌来源码显示中文标签，未知码原样保留', () => {
    const catalog = useChannelCatalogStore()
    expect(catalog.channelLabel('douyin')).toBe('抖音')
    expect(catalog.channelLabel('douyin_web')).toBe('抖音')
    expect(catalog.channelLabel('xiaohongshu')).toBe('小红书')
    expect(catalog.channelLabel('xhs')).toBe('小红书')
    expect(catalog.channelLabel('personal_wx')).toBe('个人微信')
    expect(catalog.channelLabel('wx_personal')).toBe('个人微信')
    expect(catalog.channelLabel('wechat')).toBe('微信公众号')
    expect(catalog.channelLabel('weixin')).toBe('微信公众号')
    expect(catalog.channelLabel('wecom_cs')).toBe('企业微信')
    expect(catalog.channelLabel('wecomcs')).toBe('企业微信客服')
    expect(catalog.channelLabel('qq')).toBe('QQ')
    expect(catalog.channelLabel('custom')).toBe('通用回调')
    expect(catalog.channelLabel('')).toBe('')
    expect(catalog.channelLabel('unknown-raw')).toBe('unknown-raw')
  })

  it('账号下拉按旧品牌来源归一到分组账号', () => {
    const catalog = useChannelCatalogStore()
    catalog.accounts = [{
      id: 7, channel_id: 31, channel_code: 'legacy_a', group_code: 'sagex', name: 'SageX 客服号'
    }]
    expect(catalog.accountOptions('douyin')).toHaveLength(1)
    expect(catalog.accountOptions('xhs')[0].value).toBe(7)
    expect(catalog.accountOptions('wechat_official')).toHaveLength(0)
  })

  it('分组码按分组目录或内置中文名显示，未知码原样保留', () => {
    const groupStore = useChannelGroupStore()
    const catalog = useChannelCatalogStore()
    expect(catalog.channelLabel('sagex')).toBe('SageX 采集与桥接')
    groupStore.groups = [{ group_code: 'sagex', name: '自定义分组名' }]
    expect(catalog.channelLabel('SageX')).toBe('自定义分组名')
    expect(catalog.channelLabel('wecomcs')).toBe('企业微信客服')
    expect(catalog.channelLabel('wechat_official')).toBe('微信公众号')
  })
})
