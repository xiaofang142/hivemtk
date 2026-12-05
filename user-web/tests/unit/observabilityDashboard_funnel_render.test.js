import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/echarts', () => ({ safeInit: vi.fn(), safeDispose: vi.fn() }))

import ObservabilityDashboard from '@/views/observabilityDashboard/Index.vue'

let wrapper
let snapshot
let previousLocale

function stage(node, nodeLabel, count, conversion, branch) {
  return {
    node,
    node_label: nodeLabel,
    count,
    conversion,
    branch,
    denominator: 110,
    denominator_node: 'ingest',
    observed_spans: count,
    unattributed_spans: 0,
    status: 'complete'
  }
}

function cohortSnapshot() {
  return {
    generated_at: '2026-12-05T09:20:00Z',
    window: '7d',
    funnel: {
      conversion_basis: 'cohort_reach',
      cohort_size: 110,
      unattributed_ingest_spans: 0,
      status: 'complete',
      window_start: '2026-11-28T09:20:00Z',
      window_end: '2026-12-05T09:20:00Z',
      stages: [
        stage('ingest', '消息上报接入', 110, 100, 'inbound'),
        stage('inbox_sync', '收件箱同步', 109, 99.1, 'inbound'),
        stage('ai_dispatch', 'AI 处理编排', 0, 0, 'ai_reply'),
        stage('outbound_enqueue', 'AI 回复出站入队', 1, 0.9, 'ai_reply'),
        stage('downlink_fetch', '下行出库拉取', 1, 0.9, 'ai_reply'),
        stage('delivered_ack', '送达确认', 0, 0, 'ai_reply')
      ]
    }
  }
}

async function mountPage() {
  wrapper = mount(ObservabilityDashboard, {
    attachTo: document.body,
    global: { plugins: [ElementPlus] }
  })
  await settle(wrapper)
}

function funnelTable() {
  return wrapper.findAll('.el-table')[1]
}

function stageCells(nodeLabel) {
  const row = funnelTable().findAll('.el-table__body-wrapper tbody tr')
    .find(candidate => candidate.text().includes(nodeLabel))
  expect(row, `缺少 ${nodeLabel} 行`).toBeDefined()
  return row.findAll('td .cell')
}

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  snapshot = cohortSnapshot()
  http.get.mockImplementation((url) => {
    if (url === '/api/observability/dashboard') return Promise.resolve({ data: snapshot })
    return Promise.reject(new Error(`不应请求 ${url}`))
  })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
  vi.clearAllMocks()
})

describe('观测漏斗入站 cohort 展示', () => {
  it('在既有三列表格明确累计到达率和统一入站分母，保留后端逐行读数', async () => {
    await mountPage()
    const headers = funnelTable().findAll('th').map(cell => cell.text())
    expect(headers).toEqual(['阶段 / 支线', '已证实轮次', '累计到达率（入站分母）'])
    expect(wrapper.text()).toContain('同一观测窗口内合格入站 110 轮')
    const inbox = stageCells('收件箱同步')
    expect(inbox[1].text()).toBe('109')
    expect(inbox[2].text()).toContain('99.1%')
    expect(inbox[2].text()).toContain('入站分母 110')
    expect(stageCells('AI 回复出站入队')[2].text()).toContain('0.9%')
    expect(funnelTable().findAll('.el-table__body-wrapper tbody tr')).toHaveLength(6)
    expect(http.get).toHaveBeenCalledWith('/api/observability/dashboard', { window: '7d' })
  })

  it('在阶段单元格区分入站基准、独立收件箱支线和 AI 回复支线', async () => {
    await mountPage()
    expect(stageCells('消息上报接入')[0].text()).toContain('入站基准')
    expect(stageCells('收件箱同步')[0].text()).toContain('入站支线')
    expect(stageCells('AI 处理编排')[0].text()).toContain('AI 回复支线')
    expect(wrapper.text()).toContain('收件箱同步是入站支线，与 AI 回复支线并列，不逐阶段相除')
    expect(stageCells('AI 处理编排')[2].text()).toContain('0%')
    expect(stageCells('收件箱同步')[2].text()).toContain('99.1%')
  })

  it('已知数值零显示百分比，保留百分之百和后端小数精度', async () => {
    await mountPage()
    expect(stageCells('AI 处理编排')[2].text()).toContain('0%')
    expect(stageCells('送达确认')[2].text()).toContain('0%')
    expect(stageCells('消息上报接入')[2].text()).toContain('100%')
    expect(stageCells('收件箱同步')[2].text()).toContain('99.1%')
    expect(stageCells('AI 回复出站入队')[2].text()).toContain('0.9%')
  })

  it.each([null, undefined, NaN, '0'])('不可计算读数 %s 明确为未知，合法数值零保持零到达率', async conversion => {
    snapshot.funnel.stages[1].conversion = conversion
    await mountPage()
    const unknown = stageCells('收件箱同步')[2].text()
    expect(unknown).toContain('未知（—）')
    expect(unknown).not.toMatch(/\d+(?:\.\d+)?%/)
    expect(stageCells('AI 处理编排')[2].text()).toContain('0%')
    expect(stageCells('消息上报接入')[2].text()).toContain('100%')
  })

  it('部分覆盖的计数标明已证实下界并展示未归属观测，比例保留未知', async () => {
    snapshot.funnel.status = 'partial'
    Object.assign(snapshot.funnel.stages[1], {
      count: 108,
      conversion: null,
      status: 'partial',
      unattributed_spans: 2
    })
    await mountPage()
    const inbox = stageCells('收件箱同步')
    expect(inbox[1].text()).toContain('108')
    expect(inbox[1].text()).toContain('已证实下界')
    expect(inbox[1].text()).toContain('未归属观测 2')
    expect(inbox[2].text()).toContain('未知（—）')
    expect(inbox[2].text()).toContain('覆盖不完整')
    expect(stageCells('消息上报接入')[2].text()).toContain('观测可归属')
    expect(wrapper.text()).toContain('不代表采集完整')
  })

  it('缺入站身份造成的全阶段 partial 不会把已证实零轮误标为真实零到达率', async () => {
    snapshot.funnel.status = 'partial'
    snapshot.funnel.unattributed_ingest_spans = 1
    for (const row of snapshot.funnel.stages) {
      row.conversion = null
      row.status = 'partial'
    }
    snapshot.funnel.stages[0].unattributed_spans = 1
    await mountPage()
    expect(stageCells('消息上报接入')[1].text()).toContain('未归属观测 1')
    expect(stageCells('AI 处理编排')[1].text()).toContain('已证实下界')
    expect(stageCells('AI 处理编排')[2].text()).toContain('未知（—）')
    expect(stageCells('AI 处理编排')[2].text()).not.toContain('0%')
  })

  it('无合格入站样本保留零分母并明确不可计算', async () => {
    snapshot.funnel.cohort_size = 0
    snapshot.funnel.status = 'unavailable'
    for (const row of snapshot.funnel.stages) {
      Object.assign(row, { count: 0, conversion: null, denominator: 0, status: 'unavailable' })
    }
    await mountPage()
    expect(wrapper.text()).toContain('同一观测窗口内合格入站 0 轮')
    const inbox = stageCells('收件箱同步')[2].text()
    expect(inbox).toContain('入站分母 0')
    expect(inbox).toContain('无合格入站样本')
    expect(inbox).toContain('未知（—）')
    expect(inbox).not.toContain('0%')
  })

  it('缺支线或覆盖元数据时显示未知，不猜测成功或伪造入站分母', async () => {
    delete snapshot.funnel.stages[1].branch
    delete snapshot.funnel.stages[1].status
    delete snapshot.funnel.stages[1].denominator
    await mountPage()
    expect(stageCells('收件箱同步')[0].text()).toContain('支线未知')
    const rate = stageCells('收件箱同步')[2].text()
    expect(rate).toContain('覆盖未知')
    expect(rate).toContain('入站分母 —')
    expect(rate).not.toContain('入站分母 0')
  })

  it('百分比直接呈现后端读数，不用封顶或相邻节点重算掩盖异常', async () => {
    snapshot.funnel.stages[1].conversion = 10900
    await mountPage()
    expect(stageCells('收件箱同步')[2].text()).toContain('10900%')
    expect(stageCells('收件箱同步')[2].text()).not.toContain('100%')
  })

  it('英文和既有中文回退通过同一消息目录，切换语言时语义即时更新', async () => {
    snapshot.funnel.stages[1].conversion = null
    await mountPage()
    i18n.global.locale.value = 'en'
    await settle(wrapper)
    expect(funnelTable().text()).toContain('Cumulative reach (inbound cohort)')
    expect(stageCells('收件箱同步')[0].text()).toContain('Inbound branch')
    expect(stageCells('收件箱同步')[2].text()).toContain('Unknown (—)')
    expect(stageCells('收件箱同步')[2].text()).toContain('Inbound denominator 110')
    for (const locale of ['ar', 'de', 'es', 'fr', 'ja', 'pt', 'ru']) {
      i18n.global.locale.value = locale
      await settle(wrapper)
      expect(funnelTable().text(), locale).toContain('累计到达率（入站分母）')
      expect(stageCells('收件箱同步')[2].text(), locale).toContain('未知（—）')
      expect(funnelTable().text(), locale).not.toContain('observabilityFunnel.')
    }
  })
})
