import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

// 消息中枢 Dashboard 的渲染腿：证明"页面上那几个数"真的来自 /api/message-hub/stats，
// 而不是模板里自己造的。
//
// 这一页以前同时犯了三类错，每一类都只在渲染这一层才看得见：
//   1) 请求打的是 window=1h，而 stats 端点只读 start_time/end_time ⇒ 文案说"最近 1 小时"、数是全量；
//   2) 图表数据来自 Math.random()、标题写着「实时吞吐（SSE）」，还连了一个服务端根本不存在的
//      /api/sse/message-hub（现测 404）⇒ 曲线每次刷新都在动，但动的都是噪声；
//   3) 死信列表拿 {list,total} 整个对象当 :data，列名写的是 channel/retryCount（后端给的是
//      platform/retries），批量重试按钮挂在 !stats.dlq 上（stats 里根本没有 dlq 这一格）
//      ⇒ 表格永远空、按钮永远点不动。
// 所以下面每一条都断言**渲染出来的字符串或 setOption 的实参**，不看源码里写了什么。

const http = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  delete: vi.fn()
}))

vi.mock('@/utils/request', () => ({ http: http }))
vi.mock('@/api/channelCatalog.js', () => ({ default: {
  catalog: vi.fn().mockResolvedValue({ channels: [], accounts: [] })
} }))
vi.mock('@/api/channelAccount.js', () => ({ default: {
  listChannels: vi.fn().mockResolvedValue([])
} }))

// echarts 在 jsdom 里 init 不出 canvas，这里换成一个只记实参的桩：
// 这张桩收到的 option 就是"用户在这块画布上看见的那些柱子"。
const chart = vi.hoisted(() => ({ setOption: vi.fn() }))
vi.mock('@/utils/echarts', () => ({
  safeInit: () => chart,
  safeDispose: vi.fn(),
  echarts: {}
}))

import { ElMessageBox } from 'element-plus'
import Dashboard from '@/views/messageHub/Dashboard.vue'
import { getChannelLabel, getChannelTagType } from '@/constants/channel'

const STATS = {
  total: 6,
  inbound: 4,
  outbound: 2,
  unread: 1,
  by_platform: { douyin: 4, wechat: 2 },
  by_direction: { inbound: 4, outbound: 2 },
  by_msg_type: { text: 5, image: 1 },
  recent_24h: 42
}

const DLQ = {
  list: [
    {
      id: 11,
      platform: 'douyin',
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
  http.get.mockImplementation((url) => {
    if (url === '/api/message-hub/stats') return Promise.resolve(STATS)
    if (url === '/api/message-hub/dlq') return Promise.resolve(DLQ)
    return Promise.reject(new Error(`不该再请求 ${url}`))
  })
  // 服务端没有任何 /api/sse/* 前缀（现测 404），所以这一页一旦再新建 EventSource，
  // 这里就会留下痕迹；断言打在这个桩上，而不是打在"代码里没写"这种读源码的结论上。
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
  it('x 轴用渠道名、series 用同窗口的条数，并按数量降序', async () => {
    const wrapper = await mountPage()
    expect(chart.setOption).toHaveBeenCalledTimes(1)
    const option = chart.setOption.mock.calls[0][0]
    // douyin 有中文词表；wechat 是 hub 落库的公众号写法之一，channel.js 里 weixin 的
    // alias 表（['微信','wechat']）认得它 ⇒ 显示归一为「微信公众号」，与
    // channel_options_new_channels.test.js 锁的词表一致。原注释「wechat 没有
    // （前端词表是 weixin）」已过时：该 alias 是 2026-11 六渠道统一接待时补的。
    // 显示归一不改存储分桶；认不出的渠道仍原样露出，守护用例在下方
    // 「混合公众号写法」组里（pigeon_post 那条）。
    expect(option.xAxis.data).toEqual(['抖音', '微信公众号'])
    expect(option.series[0].data).toEqual([4, 2])
    // notMerge=true：渠道少一档时上一轮的柱子必须跟着消失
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

describe('渠道词表：canonical / alias / 显示三层职责分离', () => {
  // 词表唯一事实源是 src/constants/channel.js。三层职责各管各的：
  //   canonical（落库 ID）→ 中文名；旧网页别名 → 归到 canonical（历史数据不迁移照常可读）；
  //   显示别名（wechat/微信/企微）→ 所属渠道的中文名。个人微信是独立渠道，
  //   任何一层都不许把 personal_wx 并进公众号；未知值原样露出、空值统一 '-'。
  it('canonical 落库 ID 显示中文名；公众号两种写法同标签，个人微信独立不混标', () => {
    expect(getChannelLabel('weixin')).toBe('微信公众号')
    expect(getChannelLabel('wechat')).toBe('微信公众号')
    expect(getChannelLabel('wecom')).toBe('企业微信自建应用')
    expect(getChannelLabel('xiaohongshu')).toBe('小红书')
    expect(getChannelLabel('douyin')).toBe('抖音')
    expect(getChannelLabel('personal_wx')).toBe('个人微信')
    expect(getChannelLabel('personal_wx')).not.toBe('微信公众号')
  })

  it('旧网页别名仍能读取（历史值不迁移），归一到所属渠道的标签', () => {
    expect(getChannelLabel('xhs')).toBe('小红书')
    expect(getChannelLabel('wx_personal')).toBe('个人微信')
    expect(getChannelLabel('wechat_personal')).toBe('个人微信')
    expect(getChannelLabel('bili')).toBe('B站')
    expect(getChannelLabel('wb')).toBe('微博')
    expect(getChannelLabel('douyin_web')).toBe('抖音')
  })

  it('显示别名映射到所属渠道标签，tag 颜色也跟随 canonical（同名同色）', () => {
    expect(getChannelLabel('企微')).toBe('企业微信自建应用')
    expect(getChannelLabel('微信')).toBe('微信公众号')
    expect(getChannelTagType('wechat')).toBe(getChannelTagType('weixin'))
    expect(getChannelTagType('wx_personal')).toBe(getChannelTagType('personal_wx'))
    expect(getChannelTagType('企微')).toBe(getChannelTagType('wecom'))
  })

  it('未知字符串原样露出（可识别兜底），null/undefined/空串统一 "-"', () => {
    expect(getChannelLabel('pigeon_post')).toBe('pigeon_post')
    expect(getChannelLabel(null)).toBe('-')
    expect(getChannelLabel(undefined)).toBe('-')
    expect(getChannelLabel('')).toBe('-')
    expect(getChannelTagType('pigeon_post')).toBe('info')
  })
})

describe('混合公众号写法：仪表盘分组不丢行、不双计', () => {
  // hub 落库同时存在 wechat（入站控制器写）与 weixin（触达链路写）两种公众号写法。
  // 显示都归一为「微信公众号」，但统计按存储原值分桶——归一只发生在显示层，
  // 不改写查询成员集合：两桶不合并、同一行不双计、任何一桶都不许丢。
  const MIXED_STATS = {
    total: 10,
    inbound: 6,
    outbound: 4,
    unread: 3,
    by_platform: { wecom: 4, wechat: 3, weixin: 2, personal_wx: 1 },
    by_direction: { inbound: 6, outbound: 4 },
    by_msg_type: { text: 10 },
    recent_24h: 10
  }
  const MIXED_DLQ = {
    list: [
      {
        id: 21,
        platform: 'wechat',
        msg_id: 'm_21',
        direction: 'outbound',
        content: 'ok',
        error: '投递超时',
        retries: 1,
        failedAt: '2026-09-29 10:00:00'
      }
    ],
    total: 1
  }

  const mountMixed = async () => {
    http.get.mockImplementation((url) => {
      if (url === '/api/message-hub/stats') return Promise.resolve(MIXED_STATS)
      if (url === '/api/message-hub/dlq') return Promise.resolve(MIXED_DLQ)
      return Promise.reject(new Error(`不该再请求 ${url}`))
    })
    return mountPage()
  }

  it('四桶四柱：公众号两种写法各自成柱但同显「微信公众号」，计数原样、行数守恒', async () => {
    const wrapper = await mountMixed()
    const option = chart.setOption.mock.calls[0][0]
    // 按数量降序：wecom(4) > wechat(3) > weixin(2) > personal_wx(1)。
    // 两个公众号桶没被合并成一条（两个独立柱），也没把同一行算两遍（计数 3+2 原样）。
    expect(option.xAxis.data).toEqual(['企业微信自建应用', '微信公众号', '微信公众号', '个人微信'])
    expect(option.series[0].data).toEqual([4, 3, 2, 1])
    // 行数守恒：各桶计数之和 = total，没有一行在归一显示中蒸发或翻倍
    expect(option.series[0].data.reduce((a, b) => a + b, 0)).toBe(MIXED_STATS.total)
    // 个人微信在图上是独立一柱，不是公众号的别名桶
    expect(option.xAxis.data).toContain('个人微信')
    wrapper.unmount()
  })

  it('死信返回集合里的 wechat 行也显示「微信公众号」，不是裸码也不是个人微信', async () => {
    const wrapper = await mountMixed()
    const dlqRow = document.querySelectorAll('.dlq-card .el-table__row')[0]
    expect(dlqRow.textContent).toContain('微信公众号')
    expect(dlqRow.textContent).not.toContain('个人微信')
    wrapper.unmount()
  })

  it('筛选请求参数只按时间窗拉全量分布，没有按别名拆分/改写的渠道键', async () => {
    const wrapper = await mountMixed()
    const params = getStatsParams()
    expect(Object.keys(params).sort()).toEqual(['end_time', 'start_time'])
    wrapper.unmount()
  })

  it('认不出的渠道在图表上原样露出，不许替它编一个相近的渠道名', async () => {
    http.get.mockImplementation((url) => {
      if (url === '/api/message-hub/stats') {
        return Promise.resolve({ ...MIXED_STATS, by_platform: { pigeon_post: 2 } })
      }
      return Promise.resolve(MIXED_DLQ)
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
  it('两行都在，渠道译成中文、重试次数读得到', async () => {
    const wrapper = await mountPage()
    expect(wrapper.text()).toContain('待重试 7 条')
    const dlqRows = Array.from(document.querySelectorAll('.dlq-card .el-table__row'))
    expect(dlqRows.length).toBe(2)
    expect(dlqRows[0].textContent).toContain('抖音')
    expect(dlqRows[0].textContent).toContain('发送')
    expect(dlqRows[0].textContent).toContain('3')
    expect(dlqRows[1].textContent).toContain('Telegram')
    expect(dlqRows[1].textContent).toContain('接收')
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
    // 批量重试是破坏性动作，组件先弹 ElMessageBox 二次确认；这里替用户点「确定」。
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
