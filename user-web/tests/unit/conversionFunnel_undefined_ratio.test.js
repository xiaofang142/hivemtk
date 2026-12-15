import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ getFunnel: vi.fn(), getStageDetails: vi.fn() }))
vi.mock('@/api/conversionFunnel', () => ({ default: api }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), channelLabel: value => value })
}))
vi.mock('@/utils/echarts', () => ({
  safeInit: vi.fn(() => ({ setOption: vi.fn(), dispose: vi.fn() }))
}))

import List from '@/views/conversionFunnel/List.vue'

let wrapper
let report
let details
let previousLocale

function funnelReport(visitCount = 0, clueCount = 21, sessionCount = 225) {
  return {
    start_time: '2026-11-05T09:00:00Z',
    end_time: '2026-12-05T09:00:00Z',
    degraded: false,
    stages: [
      { stage: 'visit', name: '访问', count: visitCount, rate: 100, drop_rate: 0 },
      { stage: 'clue', name: '线索', count: clueCount, rate: visitCount > 0 ? clueCount / visitCount * 100 : 0, drop_rate: 0 },
      { stage: 'intent', name: '意向', count: 584, rate: 584 / 21 * 100, drop_rate: 0 },
      { stage: 'session', name: '会话', count: sessionCount, rate: sessionCount / 584 * 100, drop_rate: 61.5 },
      { stage: 'opportunity', name: '商机', count: 21, rate: 21 / 225 * 100, drop_rate: 90.7 }
    ]
  }
}

function stageDetail(stage = 'clue', rate = 0, count = 21) {
  return {
    stage,
    name: { visit: '访问', clue: '线索', intent: '意向', session: '会话', opportunity: '商机' }[stage],
    count,
    rate,
    degraded: false,
    avg_duration_available: false,
    top_sources: []
  }
}

function pendingResponse() {
  let resolve
  const promise = new Promise(complete => { resolve = complete })
  return { promise, resolve }
}

async function mountPage() {
  wrapper = mount(List, {
    attachTo: document.body,
    global: { plugins: [createPinia(), ElementPlus, i18n] }
  })
  await settle(wrapper)
}

function overallRatio() {
  return wrapper.findAll('.summary-row .el-statistic')[2].find('.el-statistic__content').text()
}

function averageLossRate() {
  return wrapper.findAll('.summary-row .el-statistic')[3].find('.el-statistic__content').text()
}

function detailValue(label) {
  const cells = wrapper.find('.loss-card .el-descriptions').findAll('td')
  const labelIndex = cells.findIndex(cell => cell.text() === label)
  expect(labelIndex, `缺少 ${label} 详情`).toBeGreaterThanOrEqual(0)
  return cells[labelIndex + 1].text()
}

async function selectStage(stage) {
  const select = wrapper.findComponent({ name: 'ElSelect' })
  select.vm.$emit('update:modelValue', stage)
  select.vm.$emit('change', stage)
  await settle(wrapper)
}

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  report = funnelReport()
  details = stageDetail()
  api.getFunnel.mockImplementation(() => Promise.resolve(report))
  api.getStageDetails.mockImplementation(() => Promise.resolve(details))
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
  vi.resetAllMocks()
})

describe('转化漏斗零分母与阶段详情', () => {
  it('未知比值通过统计组件格式化接口显示，不产生属性类型告警', async () => {
    const warnings = vi.spyOn(console, 'warn')
    try {
      await mountPage()
      expect(overallRatio()).toBe('—')
      expect(warnings).not.toHaveBeenCalled()
    } finally {
      warnings.mockRestore()
    }
  })

  it('访问零、会话 225 时顶部端到端比值为破折号且不附百分号', async () => {
    await mountPage()
    expect(overallRatio()).toBe('—')
    expect(wrapper.findAll('.summary-row .el-statistic')[1].text()).toContain('225')
    expect(averageLossRate()).toBe('30%')
  })

  it('阶段查询失败时隐藏平均流失率，保留可用的端到端比值', async () => {
    report = { ...funnelReport(450), degraded: true, stage_errors: [{ stage: 'intent' }] }
    report.stages[2].count = 0
    await mountPage()
    expect(overallRatio()).toBe('50%')
    expect(averageLossRate()).toBe('—')
  })

  it('阶段缺少流失率或报告为空时不显示虚假的平均值', async () => {
    delete report.stages[1].drop_rate
    await mountPage()
    expect(averageLossRate()).toBe('—')
    report = { stages: [] }
    await wrapper.find('.page-header button').trigger('click')
    await settle(wrapper)
    expect(averageLossRate()).toBe('—')
  })

  it('真实零流失显示 0%，刷新等待期间清空上次读数', async () => {
    report.stages = [
      { stage: 'visit', name: '访问', count: 8, drop_rate: 0 },
      { stage: 'clue', name: '线索', count: 8, drop_rate: 0 }
    ]
    await mountPage()
    expect(averageLossRate()).toBe('0%')
    const refresh = pendingResponse()
    api.getFunnel.mockImplementationOnce(() => refresh.promise)
    await wrapper.find('.page-header button').trigger('click')
    expect(averageLossRate()).toBe('—')
    refresh.resolve(funnelReport())
    await settle(wrapper)
    expect(averageLossRate()).toBe('30%')
  })

  it('线索的前驱访问为零时详情为破折号，保留已正确的相邻阶段表格语义', async () => {
    await mountPage()
    expect(detailValue('相邻阶段比值')).toBe('—')
    const rows = wrapper.find('.chart-row .el-table').findAll('.el-table__body-wrapper tbody tr')
    expect(rows[1].findAll('td')[2].text()).toBe('—')
    expect(rows[2].findAll('td')[2].text()).toBe('2781.0%')
    expect(wrapper.find('.chart-row .el-table').findAll('th')[2].text()).toBe('相邻阶段比值')
  })

  it('正分母的真实零保留顶部 0% 和详情 0.0%', async () => {
    report = funnelReport(10, 0, 0)
    details = stageDetail('clue', 0, 0)
    await mountPage()
    expect(overallRatio()).toBe('0%')
    expect(detailValue('相邻阶段比值')).toBe('0.0%')
  })

  it('正分母的真实增长比值超过百分之百时不截断或换口径', async () => {
    report = funnelReport(10)
    details = stageDetail('clue', 210)
    await mountPage()
    expect(overallRatio()).toBe('2,250%')
    expect(detailValue('相邻阶段比值')).toBe('210.0%')
  })

  it('详情使用当前报告明确的窗口，避免分别取默认滑动窗口', async () => {
    await mountPage()
    expect(api.getStageDetails).toHaveBeenCalledWith('clue', {
      start_time: report.start_time,
      end_time: report.end_time
    })
  })

  it('缺前驱或详情响应没有明确有限数值时保守显示破折号', async () => {
    report.stages = report.stages.filter(stage => stage.stage !== 'visit')
    delete details.rate
    await mountPage()
    expect(overallRatio()).toBe('—')
    expect(detailValue('相邻阶段比值')).toBe('—')
  })

  it('明确降级的前驱或详情不能把失败后的零读成测得零', async () => {
    report = { ...funnelReport(10), degraded: true, stage_errors: [{ stage: 'visit', error: 'fixture' }] }
    details.degraded = true
    await mountPage()
    expect(overallRatio()).toBe('—')
    expect(detailValue('相邻阶段比值')).toBe('—')
  })

  it('切换阶段后立即清掉旧详情，并忽略迟到的旧阶段响应', async () => {
    const clue = pendingResponse()
    const intent = pendingResponse()
    api.getStageDetails.mockImplementation(stage => stage === 'clue' ? clue.promise : intent.promise)
    await mountPage()
    await selectStage('intent')
    intent.resolve(stageDetail('intent', 2780.952, 584))
    await settle(wrapper)
    expect(detailValue('阶段')).toBe('意向')
    expect(detailValue('相邻阶段比值')).toBe('2781.0%')
    clue.resolve(stageDetail())
    await settle(wrapper)
    expect(detailValue('阶段')).toBe('意向')
    expect(detailValue('相邻阶段比值')).toBe('2781.0%')
  })

  it('已有详情在新阶段请求等待期间隐藏，避免套用旧阶段的比值', async () => {
    await mountPage()
    const intent = pendingResponse()
    api.getStageDetails.mockImplementation(() => intent.promise)
    await selectStage('intent')
    expect(wrapper.find('.loss-card .el-descriptions').exists()).toBe(false)
    intent.resolve(stageDetail('intent', 2780.952, 584))
    await settle(wrapper)
    expect(detailValue('阶段')).toBe('意向')
  })

  it('切走再切回同一阶段时，最早请求不能覆盖最新同阶段结果', async () => {
    report = funnelReport(10)
    const firstClue = pendingResponse()
    const intent = pendingResponse()
    const lastClue = pendingResponse()
    api.getStageDetails.mockImplementationOnce(() => firstClue.promise)
      .mockImplementationOnce(() => intent.promise)
      .mockImplementationOnce(() => lastClue.promise)
    await mountPage()
    await selectStage('intent')
    await selectStage('clue')
    lastClue.resolve(stageDetail('clue', 210))
    await settle(wrapper)
    expect(detailValue('相邻阶段比值')).toBe('210.0%')
    firstClue.resolve(stageDetail('clue', 120))
    intent.resolve(stageDetail('intent', 400, 84))
    await settle(wrapper)
    expect(detailValue('阶段')).toBe('线索')
    expect(detailValue('相邻阶段比值')).toBe('210.0%')
  })

  it('报告刷新换了分母后，旧窗口的在途详情不再回写', async () => {
    const oldDetail = pendingResponse()
    const currentDetail = pendingResponse()
    api.getStageDetails.mockImplementationOnce(() => oldDetail.promise)
      .mockImplementationOnce(() => currentDetail.promise)
    await mountPage()
    report = { ...funnelReport(10), end_time: '2026-12-05T09:01:00Z' }
    await wrapper.find('.page-header button').trigger('click')
    await settle(wrapper)
    oldDetail.resolve(stageDetail())
    await settle(wrapper)
    expect(wrapper.find('.loss-card .el-descriptions').exists()).toBe(false)
    currentDetail.resolve(stageDetail('clue', 210))
    await settle(wrapper)
    expect(detailValue('相邻阶段比值')).toBe('210.0%')
    expect(overallRatio()).toBe('2,250%')
  })

  it('连续刷新时迟到的旧报表不覆盖最新报表或重新请求旧窗口详情', async () => {
    const firstReport = pendingResponse()
    const latestReport = pendingResponse()
    api.getFunnel.mockImplementationOnce(() => firstReport.promise)
      .mockImplementationOnce(() => latestReport.promise)
    details = stageDetail('clue', 210)
    await mountPage()
    await wrapper.find('.page-header button').trigger('click')
    await settle(wrapper)
    const latest = { ...funnelReport(10), end_time: '2026-12-05T09:02:00Z' }
    latestReport.resolve(latest)
    await settle(wrapper)
    expect(overallRatio()).toBe('2,250%')
    expect(api.getStageDetails).toHaveBeenCalledTimes(1)
    expect(api.getStageDetails).toHaveBeenLastCalledWith('clue', {
      start_time: latest.start_time,
      end_time: latest.end_time
    })
    firstReport.resolve(funnelReport(100, 3, 1))
    await settle(wrapper)
    expect(overallRatio()).toBe('2,250%')
    const rows = wrapper.find('.chart-row .el-table').findAll('.el-table__body-wrapper tbody tr')
    expect(rows[1].findAll('td')[1].text()).toBe('21')
    expect(api.getStageDetails).toHaveBeenCalledTimes(1)
  })
})
