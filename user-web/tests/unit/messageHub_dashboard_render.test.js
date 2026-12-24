import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  delete: vi.fn()
}))

const groupsApi = vi.hoisted(() => ({
  listChannelGroupOptions: vi.fn(),
  listChannelGroups: vi.fn()
}))

vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/api/channelCatalog.js', () => ({ default: {
  catalog: vi.fn().mockResolvedValue({ channels: [], accounts: [] })
} }))
vi.mock('@/api/channelAccount.js', () => ({ default: {
  listChannels: vi.fn().mockResolvedValue([])
} }))
vi.mock('@/api/channelGroup.js', () => groupsApi)

const GROUPS = [
  { group_code: 'sagex', name: 'SageX 采集与桥接', direction: 'both', enabled: true, sort_order: 10 },
  { group_code: 'telegram', name: 'Telegram API', direction: 'both', enabled: true, sort_order: 20 },
  { group_code: 'wecom', name: '企业微信自建应用', direction: 'both', enabled: true, sort_order: 40 },
  { group_code: 'wecomcs', name: '企业微信客服', direction: 'both', enabled: true, sort_order: 50 },
  { group_code: 'wechat_official', name: '微信公众号', direction: 'both', enabled: true, sort_order: 110 }
]

const chart = vi.hoisted(() => ({ setOption: vi.fn() }))
vi.mock('@/utils/echarts', () => ({
  safeInit: () => chart,
  safeDispose: vi.fn(),
  echarts: {}
}))

import { ElMessageBox } from 'element-plus'
import Dashboard from '@/views/messageHub/Dashboard.vue'

const STATS = {
  total: 6,
  inbound: 4,
  outbound: 2,
  unread: 1,
  by_platform: { sagex: 4, wechat_official: 2 },
  by_direction: { inbound: 4, outbound: 2 },
  by_msg_type: { text: 5, image: 1 },
  recent_24h: 42
}

const DLQ = {
  list: [
    {
      id: 11,
      platform: 'sagex',
      msg_id: 'm_11',
      direction: 'outbound',
      content: '在的呢',
      error: '投递失败',
      retries: 3,
      failedAt: '2026-09-29 10:00:00'
    },
    {
      id: 12,
      platform: 'telegram',
      msg_id: 'm_12',
      direction: 'inbound',
      content: 'hello',
      error: '投递失败',
      retries: 1,
      failedAt: '2026-09-29 10:05:00'
    }
  ],
  total: 7
}

const getStatsParams = () => {
  const call = http.get.mock.calls.find((c) => c[0] === '/api/message-hub/stats')
  expect(call, '必须有一次 /api/message-hub/stats 请求').toBeTruthy()
  return call[1]
}

const findButton = (text) =>
  Array.from(document.querySelectorAll('button')).find((b) => b.textContent.trim() === text)

async function mountPage() {
  const wrapper = mount(Dashboard, { attachTo: document.body, global: { plugins: [createPinia(), ElementPlus] } })
  await settle(wrapper)
  return wrapper
}

beforeEach(() => {
  vi.clearAllMocks()
  groupsApi.listChannelGroupOptions.mockResolvedValue({ list: GROUPS })
  groupsApi.listChannelGroups.mockResolvedValue({ list: GROUPS })
  http.get.mockImplementation((url) => {
    if (url === '/api/message-hub/stats') return Promise.resolve(STATS)
    if (url === '/api/message-hub/dlq') return Promise.resolve(DLQ)
    return Promise.reject(new Error(`不该再请求 ${url}`))
  })
  global.EventSource = vi.fn(function EventSource() {
    this.close = vi.fn()
  })
})

afterEach(() => {
  vi.useRealTimers()
  document.body.innerHTML = ''
})

describe('读数口径：文案里的窗口必须就是请求里的窗口', () => {
  it('带 start_time/end_time 且正好差一个窗长，不再发那个会被端点静默忽略的 window=', async () => {
    await mountPage()
    const params = getStatsParams()
    expect(params).not.toHaveProperty('window')
    expect(params.start_time).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/)
    expect(params.end_time).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/)
    const delta = new Date(params.end_time).getTime() - new Date(params.start_time).getTime()
    expect(delta).toBe(60 * 60 * 1000)
    expect(document.body.textContent).toContain('最近 1 小时')
  })

  it('四张卡的数字就是 stats 给的那四个，且没有一处再请求不存在的 channel-health', async () => {
    const wrapper = await mountPage()
    const values = Array.from(wrapper.findAll('.stat-value')).map((n) => n.text())
    expect(values).toEqual(['6', '2', '4', '1'])
    const urls = http.get.mock.calls.map((c) => c[0])
    expect(urls).toEqual(['/api/message-hub/stats', '/api/message-hub/dlq'])
    expect(urls.some((u) => u.includes('channel-health'))).toBe(false)
    wrapper.unmount()
  })

  it('近 24 小时累计这一格读的是 recent_24h，不是窗口总数', async () => {
    const wrapper = await mountPage()
    expect(wrapper.text()).toContain('近 24 小时累计 42 条')
    wrapper.unmount()
  })
})

describe('图表：柱子高度是 stats 里的计数，不是随机数', () => {
  it('x 轴用表驱动分组名、series 用同窗口的条数，并按数量降序', async () => {
    const wrapper = await mountPage()
    expect(groupsApi.listChannelGroupOptions).toHaveBeenCalledTimes(1)
    expect(chart.setOption).toHaveBeenCalledTimes(1)
    const option = chart.setOption.mock.calls[0][0]
    expect(option.xAxis.data).toEqual(['SageX 采集与桥接', '微信公众号'])
    expect(option.series[0].data).toEqual([4, 2])
    expect(chart.setOption.mock.calls[0][1]).toBe(true)
    wrapper.unmount()
  })

  it('标题里不再有 SSE / 实时吞吐那种它没做到的承诺', async () => {
    const wrapper = await mountPage()
    expect(wrapper.text()).toContain('渠道吞吐分布')
    expect(wrapper.text()).not.toContain('SSE')
    expect(global.EventSource).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('窗口内一条都没有时说的是"画不出"，不是留一张空白画布', async () => {
    http.get.mockImplementation((url) => {
      if (url === '/api/message-hub/stats') {
        return Promise.resolve({ ...STATS, total: 0, inbound: 0, outbound: 0, by_platform: {}, by_direction: {}, by_msg_type: {} })
      }
      return Promise.resolve(DLQ)
    })
    const wrapper = await mountPage()
    expect(chart.setOption).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('该窗口内没有消息')
    wrapper.unmount()
  })
})

describe('分组显示：表驱动标签，不合并未知分组，不虚构别名', () => {
  it('接口返回的分组编码显示分组名称，未知编码原样露出', async () => {
    http.get.mockImplementation((url) => {
      if (url === '/api/message-hub/stats') {
        return Promise.resolve({ ...STATS, by_platform: { wecom: 2, pigeon_post: 1 } })
      }
      return Promise.resolve(DLQ)
    })
    const wrapper = await mountPage()
    const option = chart.setOption.mock.calls[0][0]
    expect(option.xAxis.data).toEqual(['企业微信自建应用', 'pigeon_post'])
    expect(option.series[0].data).toEqual([2, 1])
    wrapper.unmount()
  })

  it('不同分组各自成柱但显示各自名称，计数原样、行数守恒', async () => {
    const mixedStats = {
      ...STATS,
      total: 10,
      by_platform: { wecom: 4, wechat_official: 3, wecomcs: 2, sagex: 1 }
    }
    http.get.mockImplementation((url) => {
      if (url === '/api/message-hub/stats') return Promise.resolve(mixedStats)
      return Promise.resolve(DLQ)
    })
    const wrapper = await mountPage()
    const option = chart.setOption.mock.calls[0][0]
    expect(option.xAxis.data).toEqual(['企业微信自建应用', '微信公众号', '企业微信客服', 'SageX 采集与桥接'])
    expect(option.series[0].data).toEqual([4, 3, 2, 1])
    expect(option.series[0].data.reduce((a, b) => a + b, 0)).toBe(mixedStats.total)
    expect(option.xAxis.data).toHaveLength(4)
    wrapper.unmount()
  })

  it('筛选请求参数只按时间窗拉全量分布，没有按别名拆分/改写的渠道键', async () => {
    const wrapper = await mountPage()
    const params = getStatsParams()
    expect(Object.keys(params).sort()).toEqual(['end_time', 'start_time'])
    wrapper.unmount()
  })

  it('认不出的分组在图表上原样露出，不许替它编一个相近的分组名', async () => {
    http.get.mockImplementation((url) => {
      if (url === '/api/message-hub/stats') {
        return Promise.resolve({ ...STATS, by_platform: { pigeon_post: 2 } })
      }
      return Promise.resolve(DLQ)
    })
    const wrapper = await mountPage()
    const option = chart.setOption.mock.calls[0][0]
    expect(option.xAxis.data).toEqual(['pigeon_post'])
    expect(option.series[0].data).toEqual([2])
    wrapper.unmount()
  })
})

describe('方向与类型分布：后端给 map，页面按降序把它译成人话', () => {
  const distRows = () => Array.from(document.querySelectorAll('.dist-table .el-table__row'))
    .map((r) => r.textContent)

  it('方向两格、类型两格都成行，各自按数量降序', async () => {
    await mountPage()
    expect(distRows()).toEqual(['方向接收4', '方向发送2', '消息类型文本5', '消息类型图片1'])
  })

  it('值域外的消息类型不许被译成任何一个已知类型', async () => {
    http.get.mockImplementation((url) => {
      if (url === '/api/message-hub/stats') {
        return Promise.resolve({ ...STATS, by_msg_type: { text: 5, sticker: 2 } })
      }
      return Promise.resolve(DLQ)
    })
    await mountPage()
    expect(distRows()).toContain('消息类型sticker2')
    expect(distRows().some((t) => t.includes('表情'))).toBe(false)
  })
})

describe('死信队列：表格吃的是 list，按钮吃的是 total', () => {
  it('两行都在，分组名来自表驱动配置、重试次数读得到', async () => {
    const wrapper = await mountPage()
    expect(wrapper.text()).toContain('待重试 7 条')
    const dlqRows = Array.from(document.querySelectorAll('.dlq-card .el-table__row'))
    expect(dlqRows.length).toBe(2)
    expect(dlqRows[0].textContent).toContain('SageX 采集与桥接')
    expect(dlqRows[0].textContent).toContain('发送')
    expect(dlqRows[0].textContent).toContain('3')
    expect(dlqRows[1].textContent).toContain('Telegram API')
    expect(dlqRows[1].textContent).toContain('接收')
    wrapper.unmount()
  })

  it('待重试 0 条时按钮禁着；有 7 条时必须点得动（以前挂在 stats.dlq 上，恒禁）', async () => {
    const filled = await mountPage()
    expect(findButton('批量重试').disabled).toBe(false)
    filled.unmount()

    document.body.innerHTML = ''
    http.get.mockImplementation((url) => {
      if (url === '/api/message-hub/stats') return Promise.resolve(STATS)
      return Promise.resolve({ list: [], total: 0 })
    })
    const empty = await mountPage()
    expect(findButton('批量重试').disabled).toBe(true)
    empty.unmount()
  })

  it('批量重试成功后按返回的 requeued 出声，并重新拉一次读数', async () => {
    const wrapper = await mountPage()
    const confirmSpy = vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
    http.post.mockResolvedValue({ requeued: 7 })
    findButton('批量重试').click()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledWith('/api/message-hub/dlq/batch-retry', {})
    expect(confirmSpy).toHaveBeenCalled()
    expect(document.body.textContent).toContain('已重新入队 7 条')
    confirmSpy.mockRestore()
    expect(http.get.mock.calls.filter((c) => c[0] === '/api/message-hub/stats').length).toBe(2)
    wrapper.unmount()
  })
})

describe('读不到的那一轮：旧数还在，但必须说它是旧数', () => {
  it('stats 挂了时页面挂着"上一次成功读到的"，不静默展示陈旧数', async () => {
    http.get.mockRejectedValueOnce(Object.assign(new Error('网关超时'), { status: 504 }))
    http.get.mockResolvedValue(DLQ)
    const wrapper = await mountPage()
    expect(wrapper.text()).toContain('统计本次没读到')
    expect(wrapper.text()).toContain('上一次成功读到的')
    wrapper.unmount()
  })

  it('30 秒后再拉一次：窗口是滚动的，不是一次性读数', async () => {
    const statsStarts = () =>
      http.get.mock.calls.filter((c) => c[0] === '/api/message-hub/stats').map((c) => c[1].start_time)
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-09-29T10:00:00Z'))
    const wrapper = await mountPage()
    expect(statsStarts()).toHaveLength(1)
    const first = statsStarts()[0]
    expect(first).toBe('2026-09-29T09:00:00.000Z')
    vi.advanceTimersByTime(30000)
    await settle(wrapper)
    expect(statsStarts()).toHaveLength(2)
    expect(new Date(statsStarts()[1]).getTime() - new Date(first).getTime()).toBe(30000)
    vi.useRealTimers()
    wrapper.unmount()
  })
})
