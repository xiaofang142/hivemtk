import { describe, expect, it } from 'vitest'
import * as channelConstants from '../../src/constants/channel.js'

describe('表驱动渠道分组通用能力', () => {
  it('常量模块不再内置任何品牌选项、别名或映射表', () => {
    for (const key of ['CHANNEL_OPTIONS', 'CHANNEL_LABEL_MAP', 'CHANNEL_LABEL_ALIAS', 'PLATFORM_GROUP_MEMBERS', 'PLATFORM_GROUP_MEMBERS_REVERSE', 'CHANNEL_LEGACY_WEB_TO_CANONICAL', 'CHANNEL_TAG_TYPE_MAP', 'CHANNEL_MAP']) {
      expect(channelConstants).not.toHaveProperty(key)
    }
  })

  it('分组标签颜色由方向与实验标记推导，不依赖品牌名', () => {
    expect(channelConstants.channelGroupTagType({ direction: 'inbound' })).toBe('success')
    expect(channelConstants.channelGroupTagType({ direction: 'outbound' })).toBe('warning')
    expect(channelConstants.channelGroupTagType({ direction: 'both' })).toBe('primary')
    expect(channelConstants.channelGroupTagType({ direction: 'inbound', experimental: true })).toBe('warning')
    expect(channelConstants.channelGroupTagType(null)).toBe('info')
    expect(channelConstants.channelGroupTagType({ direction: 'unknown' })).toBe('info')
  })

  it('能力列表只暴露已声明为真的通用能力键', () => {
    expect(channelConstants.channelGroupCapabilityKeys({ capabilities: { bridge_outbox: true, webhook: true, disabled: false } })).toEqual(['bridge_outbox', 'webhook'])
    expect(channelConstants.channelGroupCapabilityKeys({ capabilities: [] })).toEqual([])
    expect(channelConstants.channelGroupCapabilityKeys({ capabilities: null })).toEqual([])
    expect(channelConstants.channelGroupCapabilityKeys(null)).toEqual([])
  })

  it('传输方式只接受非空字符串数组', () => {
    expect(channelConstants.channelGroupTransportList({ transports: ['http', 'websocket', '', '  '] })).toEqual(['http', 'websocket'])
    expect(channelConstants.channelGroupTransportList({ transports: 'http' })).toEqual([])
    expect(channelConstants.channelGroupTransportList(null)).toEqual([])
  })
})
