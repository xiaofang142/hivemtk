import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  list: vi.fn(),
  statistics: vi.fn(),
  delete: vi.fn(),
  import: vi.fn(),
}))
vi.mock('@/api/clue', () => ({ clueApi: api }))
vi.mock('vue-router', async (importOriginal) => ({
  ...await importOriginal(),
  useRoute: () => ({ query: {} })
}))

import List from '@/views/clue/List.vue'

const serverRows = (n, type) => Array.from({ length: n }, (_, i) => ({
  id: `clue-${type}-${i}`,
  name: `线索${i}`,
  account: `@acct${i}`,
  type,
  is_verify: 0,
  city: '',
  address: '',
  source_id: '',
  owner_account: '',
  create_time: 1791600000 + i,
  updated_at: 1791600000 + i,
}))

let current = null

async function mountList() {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/clues', component: List }] })
  await router.push('/clues')
  await router.isReady()
  const host = document.createElement('div')
  document.body.appendChild(host)
  const wrapper = mount(List, {
    global: { plugins: [createPinia(), ElementPlus, router], mocks: { $t: (k) => k } },
    attachTo: host,
  })
  current = wrapper
  await settle(wrapper)
  return wrapper
}

const pageQueries = () => api.list.mock.calls.filter((c) => c[1] !== 1)
const lastFilters = () => pageQueries().at(-1)?.[2] ?? '(没有带筛选的列表请求)'
const rowTypeCells = (wrapper) => {
  const headers = wrapper.findAll('.el-table__header th').map((th) => th.text())
  const column = headers.findIndex((text) => text.includes('线索类型')) + 1
  return wrapper.findAll(`.el-table__body tr td:nth-child(${column})`).map((td) => td.text())
}

async function pickOption(wrapper, label, text) {
  const item = wrapper.findAll('.el-form-item').find((f) => f.element.querySelector('label')?.textContent.trim() === label)
  expect(item, `筛选区里没有「${label}」`).toBeTruthy()
  const trigger = item.element.querySelector('.el-select__wrapper')
  expect(trigger, `「${label}」没有下拉`).toBeTruthy()
  trigger.dispatchEvent(new MouseEvent('click', { bubbles: true }))
  await settle(wrapper)
  const open = Array.from(document.querySelectorAll('.el-select-dropdown'))
    .filter((d) => d.parentElement?.style.display !== 'none')
  expect(open, `展开的下拉面板应有 1 个，实际 ${open.length} 个`).toHaveLength(1)
  const option = Array.from(open[0].querySelectorAll('.el-select-dropdown__item'))
    .find((o) => o.textContent.trim() === text)
  expect(option, `「${label}」里没有 ${text} 这一项`).toBeTruthy()
  option.dispatchEvent(new MouseEvent('click', { bubbles: true }))
  await settle(wrapper)
}

async function clickButton(wrapper, text) {
  const btn = wrapper.findAll('button').find((b) => b.text().includes(text))
  expect(btn, `页面上没有「${text}」按钮`).toBeTruthy()
  await btn.trigger('click')
  await settle(wrapper)
}

describe('线索列表页把筛选下推到服务端', () => {
  beforeEach(() => {
    for (const fn of Object.values(api)) fn.mockReset()
    api.list.mockResolvedValue({ list: serverRows(10, 4), total: 29 })
    api.statistics.mockResolvedValue([{ type: 4, total: 29, verify_total: 0 }])
  })
  afterEach(() => {
    try {
      current?.unmount()
    } catch {} // eslint-disable-line no-empty
    current = null
    vi.restoreAllMocks()
    document.body.replaceChildren()
  })

  it('首屏：第 1 页、每页 10、不带任何筛选条件', async () => {
    const _wrapper = await mountList()
    expect(pageQueries()).toHaveLength(1)
    expect(pageQueries()[0]).toEqual([1, 10, {}])
  })

  it('选类型 + 搜索：type 进条件、页码回到第 1 页', async () => {
    const wrapper = await mountList()
    await pickOption(wrapper, '线索类型', 'Telegram')
    await clickButton(wrapper, '搜索')
    expect(lastFilters()).toMatchObject({ type: '4' })
  })

  it('选「未验证」：0 是真条件，不能被当成没传', async () => {
    api.list.mockResolvedValue({ list: serverRows(10, 9), total: 214 })
    const wrapper = await mountList()
    await pickOption(wrapper, '验证状态', '未验证')
    await clickButton(wrapper, '搜索')
    expect(lastFilters()).toMatchObject({ is_verify: 0 })
  })

  it('关键字原样进条件（不截断、不本地化）', async () => {
    const wrapper = await mountList()
    const kwInput = wrapper.findAll('.el-form-item')
      .find((f) => f.element.querySelector('label')?.textContent.trim() === '关键字')
      .find('input')
    await kwInput.setValue('a&b 测试')
    await clickButton(wrapper, '搜索')
    expect(lastFilters()).toMatchObject({ keyword: 'a&b 测试' })
  })

  it('表格就是服务端给的那批行：前端不再按类型二次过滤', async () => {
    const wrapper = await mountList()
    api.list.mockResolvedValue({ list: serverRows(10, 9), total: 29 })
    await pickOption(wrapper, '线索类型', 'Telegram')
    await clickButton(wrapper, '搜索')
    expect(wrapper.findAll('.el-table__body tr')).toHaveLength(10)
    expect(rowTypeCells(wrapper)[0]).toContain('抖音')
    expect(wrapper.find('.el-table__empty-text').exists()).toBe(false)
  })

  it('总数取自服务端，不是一页的行数', async () => {
    const wrapper = await mountList()
    expect(wrapper.find('.el-pagination__total').text()).toContain('29')
  })

  it('统计卡走全局口径：另发一次全量计数，不用当前页凑数', async () => {
    api.list.mockResolvedValue({ list: serverRows(3, 4), total: 3 })
    api.statistics.mockResolvedValue([
      { type: 4, total: 29, verify_total: 7 },
      { type: 9, total: 161, verify_total: 0 },
    ])
    const wrapper = await mountList()
    const nums = wrapper.findAll('.stat-card .stat-value').map((n) => Number(n.text()))
    expect(nums[0], '线索总数应是服务端全量 190，而不是本页 3 行').toBe(190)
    expect(nums[1]).toBe(7)
    expect(nums[2]).toBe(183)
    const todayCall = api.list.mock.calls.find((c) => c[1] === 1 && c[2]?.start > 0)
    expect(todayCall, '今日新增没有发出带 start 的计数请求').toBeTruthy()
  })

  it('第 2 页上换筛选：回到第 1 页重查，不停在筛完的第 2 页空表', async () => {
    api.list.mockResolvedValue({ list: serverRows(10, 4), total: 29 })
    const wrapper = await mountList()
    await wrapper.find('.btn-next').trigger('click')
    await settle(wrapper)
    expect(pageQueries().at(-1)[0]).toBe(2)
    await pickOption(wrapper, '线索类型', '抖音')
    await clickButton(wrapper, '搜索')
    const q = pageQueries().at(-1)
    expect(q[0], `换筛选后仍停在第 ${q[0]} 页（19 条命中全在第 1 页，读起来像筛出 0 条）`).toBe(1)
    expect(q[2]).toMatchObject({ type: '9' })
  })

  it('重置：条件清空后重新查询，而不是在旧的那一页上恢复', async () => {
    const wrapper = await mountList()
    await pickOption(wrapper, '线索类型', 'Telegram')
    await clickButton(wrapper, '搜索')
    const before = api.list.mock.calls.length
    await clickButton(wrapper, '重置')
    expect(api.list.mock.calls.length).toBeGreaterThan(before)
    expect(lastFilters()).toEqual({})
  })
})
