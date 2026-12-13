import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import { fmtTime } from '@/utils/time'
import { settle, settleBody } from './settle-helper'
import UserSegmentList from '@/views/userSegment/List.vue'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
const router = vi.hoisted(() => ({ push: vi.fn() }))
const confirm = vi.hoisted(() => vi.fn())
const messages = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), info: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('vue-router', () => ({ useRouter: () => router }))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => permission }))
vi.mock('element-plus', async original => ({ ...await original(), ElMessageBox: { confirm }, ElMessage: messages }))

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
const permission = reactive({ isAdmin: true, canAccessPath: vi.fn() })
const savedSegment = {
  id: 41, name: '活动复购分群', description: '仅用于记录', trigger: 'manual', size: 137,
  rules_json: '{"type":"CUSTOM","criteria":"回购两次"}', created_at: '2026-11-01T04:05:00Z'
}
const thresholds = {
  r_days_1: 4, r_days_2: 12, r_days_3: 23, r_days_4: 51, r_days_5: 89,
  f_count_1: 2, f_count_2: 4, f_count_3: 8, f_count_4: 15, f_count_5: 25,
  m_amount_1: 12345, m_amount_2: 45678, m_amount_3: 89101, m_amount_4: 123456, m_amount_5: 789123
}
const scoringRule = { id: 41, name: '年度评分', ...thresholds, is_active: false, created_at: '2026-12-01T04:05:00Z' }
const counts = { champion: 11, loyal: 31, potential: 8, at_risk: 9, churn: 2 }
const rfmMember = { id: 41, customer_id: 'customer-693', segment: 'loyal', r_score: 4, f_score: 3, m_score: 2, last_active_at: '2026-12-03T00:00:00Z' }
const membersPath = '/api/user-segment/rfm/list'
const rulePath = '/api/user-segment/rfm/rule'
let wrapper
let originalLocale
let rules
let segments
let loadMembers

beforeEach(() => {
  vi.resetAllMocks()
  originalLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  permission.isAdmin = true
  permission.canAccessPath.mockReturnValue(true)
  confirm.mockResolvedValue('confirm')
  rules = [structuredClone(scoringRule)]
  segments = [structuredClone(savedSegment)]
  loadMembers = vi.fn().mockResolvedValue({ list: [rfmMember], total: 31 })
  http.get.mockImplementation(async (url, params) => {
    if (url === '/api/user-segments') return { list: segments, total: segments.length }
    if (url === `${rulePath}s`) return { list: rules, total: rules.length }
    if (url === '/api/user-segment/rfm/stats') return { total_users: 61, segment_count: counts }
    if (url === membersPath) return loadMembers(params)
    throw new Error(`Unexpected GET ${url}`)
  })
  http.post.mockImplementation(async (_url, payload) => ({ ...payload, id: 42 }))
  http.put.mockImplementation(async (_url, payload) => ({ ...payload, id: 41 }))
})

afterEach(() => {
  wrapper?.unmount()
  document.body.innerHTML = ''
  i18n.global.locale.value = originalLocale
})

async function mountList() {
  wrapper = mount(UserSegmentList, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, i18n], stubs: { ElForm, ElFormItem } }
  })
  await settle(wrapper)
}

async function press(selector) {
  await wrapper.get(selector).trigger('click')
  await settleBody()
}

describe('用户分群与 RFM 规则的边界', () => {
  it('分群行不能操作同号规则或查询未筛选的 RFM 客户', async () => {
    await mountList()
    const segment = wrapper.get('.segments-card .el-table__row')
    expect(segment.text()).toContain(savedSegment.name)
    expect(segment.text()).not.toMatch(/编辑|删除|查看用户/)
    expect(segment.text()).toContain(savedSegment.description)
    expect(segment.text()).toContain('回购两次')
    expect(segment.text()).toContain('137')
    expect(segment.text()).toContain(fmtTime(savedSegment.created_at))
    expect(wrapper.get('.segments-card').text()).toContain('不支持编辑、删除或查询成员')
    expect(wrapper.get('.rules-card .el-table__row').text()).toContain(scoringRule.name)
    expect(wrapper.get('.rules-card .el-table__row').text()).toContain('已禁用')
    expect(wrapper.get('.rules-card .el-table__row').text()).toContain('123.45')
    expect(loadMembers).not.toHaveBeenCalled()
  })

  it('创建分群只保存定义，回读分群列表，支持按名称搜索', async () => {
    permission.isAdmin = false
    http.post.mockImplementation(async (_url, payload) => {
      const created = { id: 42, ...payload, rules_json: JSON.stringify(payload.rules), size: 0 }
      segments = [created, savedSegment]
      return created
    })
    await mountList()
    await press('.header-actions .el-button--primary')
    await wrapper.get('.el-dialog .el-form-item input').setValue(' 周末客户 ')
    await wrapper.get('.el-dialog textarea').setValue(' 周末购买 ')
    await press('.el-dialog__footer .el-button--primary')
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/user-segments', {
      name: '周末客户', description: '', rules: { type: 'CUSTOM', criteria: '周末购买' }, trigger: 'manual'
    })
    await wrapper.get('.segments-card input').setValue('周末')
    await settle(wrapper)
    expect(wrapper.get('.segments-card').text()).toContain('周末客户')
    expect(wrapper.get('.segments-card').text()).not.toContain(savedSegment.name)
  })

  it('分群名称与条件拒绝空白，保存失败保留输入', async () => {
    await mountList()
    await press('.header-actions .el-button--primary')
    await wrapper.get('.el-dialog .el-form-item input').setValue('   ')
    await wrapper.get('.el-dialog textarea').setValue('   ')
    await press('.el-dialog__footer .el-button--primary')
    expect(http.post).not.toHaveBeenCalled()
    await vi.waitFor(() => {
      expect(wrapper.get('.el-dialog').text()).toContain('请输入分群名称')
      expect(wrapper.get('.el-dialog').text()).toContain('请输入分群规则')
    })
    http.post.mockRejectedValueOnce(new Error('分群保存失败'))
    await wrapper.get('.el-dialog .el-form-item input').setValue('测试分群')
    await wrapper.get('.el-dialog textarea').setValue('测试条件')
    await press('.el-dialog__footer .el-button--primary')
    expect(wrapper.get('.el-dialog textarea').element.value).toBe('测试条件')
    expect(messages.success).not.toHaveBeenCalled()
  })

  it('管理员编辑同号规则时完整保留五档阈值、分币精度与停用状态', async () => {
    rules[0].m_amount_5 = 9007199254740990
    await mountList()
    expect(http.get).toHaveBeenCalledWith(`${rulePath}s`, { page: 1, page_size: 20 })
    await press('.rules-card .el-table__row .el-button--primary')
    const name = wrapper.get('.el-dialog input')
    expect(name.element.value).toBe(scoringRule.name)
    await name.setValue('新评分')
    await wrapper.get('.el-dialog [aria-label="M 2"]').setValue('456.79')
    await press('.el-dialog__footer .el-button--primary')
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${rulePath}/41`, {
      ...thresholds, name: '新评分', m_amount_2: 45679, m_amount_5: 9007199254740990, is_active: false
    })
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.get('.segments-card').text()).toContain(savedSegment.name)
  })

  it('管理员只能从明确的规则入口创建 RFM 规则', async () => {
    await mountList()
    expect(wrapper.text()).toContain('创建 RFM 规则')
    await press('.rules-card .card-header .el-button--primary')
    await wrapper.get('.el-dialog input').setValue('新评分')
    await wrapper.get('.el-dialog [aria-label="R 1"]').setValue('30')
    await press('.el-dialog__footer .el-button--primary')
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.get('.el-dialog').text()).toContain('递增')
    await wrapper.get('.el-dialog [aria-label="R 1"]').setValue('6')
    await press('.el-dialog__footer .el-button--primary')
    expect(http.post).toHaveBeenCalledExactlyOnceWith(rulePath, {
      name: '新评分', is_active: true,
      r_days_1: 6, r_days_2: 14, r_days_3: 30, r_days_4: 60, r_days_5: 90,
      f_count_1: 1, f_count_2: 3, f_count_3: 5, f_count_4: 10, f_count_5: 20,
      m_amount_1: 10000, m_amount_2: 50000, m_amount_3: 100000, m_amount_4: 500000, m_amount_5: 1000000
    })
  })

  it('确认文案标明规则名和编号，取消不删除，确认后仅删除这条规则', async () => {
    await mountList()
    expect(wrapper.text()).toContain(scoringRule.name)
    confirm.mockRejectedValueOnce('cancel')
    await press('.rules-card .el-table__row .el-button--danger')
    expect(confirm.mock.calls[0][0]).toMatch(/RFM.*年度评分.*41/)
    expect(http.delete).not.toHaveBeenCalled()
    await press('.rules-card .el-table__row .el-button--danger')
    expect(http.delete).toHaveBeenCalledExactlyOnceWith(`${rulePath}/41`)
    expect(wrapper.get('.segments-card').text()).toContain(savedSegment.name)
  })

  it('普通用户可读规则，不能写规则或跳转到未授权页面', async () => {
    permission.isAdmin = false
    permission.canAccessPath.mockImplementation(path => path === '/userSegment/list')
    await mountList()
    expect(wrapper.get('.header-actions').text()).not.toContain('规则构建器')
    expect(wrapper.get('.rules-card').text()).not.toMatch(/创建 RFM 规则|编辑|删除 RFM 规则/)
    expect(wrapper.get('.rules-card').text()).toContain(scoringRule.name)
    expect(wrapper.find('.rules-card .el-table__row button').exists()).toBe(false)
    await press('[data-segment="loyal"]')
    expect(wrapper.get('.el-dialog').text()).toContain(rfmMember.customer_id)
    expect(wrapper.get('.el-dialog').text()).not.toContain('详情')
  })

  it('打开确认框后权限被撤销，不向服务端发出删除请求', async () => {
    const pending = Promise.withResolvers()
    confirm.mockReturnValueOnce(pending.promise)
    await mountList()
    await press('.rules-card .el-table__row .el-button--danger')
    expect(confirm).toHaveBeenCalledOnce()
    permission.isAdmin = false
    pending.resolve('confirm')
    await settle(wrapper)
    expect(http.delete).not.toHaveBeenCalled()
    expect(messages.success).not.toHaveBeenCalled()
  })

  it('分群和规则查询独立，规则加载失败禁写，刷新后允许从空列表创建', async () => {
    const respond = http.get.getMockImplementation()
    http.get.mockImplementation((url, params) => {
      if (url === `${rulePath}s`) return Promise.reject(new Error('加载失败'))
      return respond(url, params)
    })
    await mountList()
    expect(wrapper.get('.segments-card').text()).toContain(savedSegment.name)
    expect(wrapper.get('.rules-card').text()).toContain('加载失败')
    expect(wrapper.get('.rules-card .card-header button').element.disabled).toBe(true)
    http.get.mockImplementation(respond)
    rules = []
    await press('.header-actions button:last-child')
    expect(wrapper.get('.rules-card .card-header button').element.disabled).toBe(false)
  })

  it('遇到错发的分群行和无效规则编号，禁止误写', async () => {
    rules = [savedSegment, { ...scoringRule, id: 0 }]
    await mountList()
    expect(wrapper.get('.segments-card .el-table__row').text()).not.toMatch(/编辑|删除/)
    expect(wrapper.find('.rules-card .el-table__row button:not(:disabled)').exists()).toBe(false)
    expect(wrapper.get('.rules-card').text()).toContain('加载失败')
  })
})

describe('RFM 分层成员', () => {
  it('兼容 layer_count，缺失的分层计数显示零，错误分布不伪装成全零', async () => {
    const respond = http.get.getMockImplementation()
    let distribution = { total_users: 13, layer_count: { loyal: 13 } }
    http.get.mockImplementation((url, params) => url.endsWith('/stats') ? distribution : respond(url, params))
    await mountList()
    expect(wrapper.get('[data-segment="loyal"]').text()).toContain('13')
    expect(wrapper.get('[data-segment="champion"]').text()).toContain('(0)')
    distribution = { total_users: 13, segment_count: [] }
    await press('.header-actions button:last-child')
    expect(wrapper.get('.overview-row').text()).toContain('加载失败')
    expect(wrapper.find('[data-segment]').exists()).toBe(false)
  })

  it('只用实际五档统计，按 segment 分页，按客户 ID 打开客户详情', async () => {
    await mountList()
    expect(wrapper.get('.overview-row').text()).toContain('61')
    expect(wrapper.findAll('[data-segment]')).toHaveLength(5)
    expect(wrapper.get('[data-segment="loyal"]').text()).toContain('31')
    await press('[data-segment="loyal"]')
    expect(loadMembers).toHaveBeenCalledExactlyOnceWith({ segment: 'loyal', page: 1, page_size: 20 })
    const member = wrapper.get('.el-dialog .el-table__row')
    expect(member.text()).toContain(rfmMember.customer_id)
    expect(member.text()).toContain(fmtTime(rfmMember.last_active_at))
    expect(member.findAll('td').map(cell => cell.text())).toEqual(expect.arrayContaining(['4', '3', '2']))
    await press('.el-dialog .btn-next')
    expect(loadMembers).toHaveBeenLastCalledWith({ segment: 'loyal', page: 2, page_size: 20 })
    await press('.el-dialog .el-table__row .el-button--primary')
    expect(router.push).toHaveBeenCalledWith({ path: '/customer360/list', query: { id: rfmMember.customer_id } })
  })

  it('分层切换后忽略迟到的上一层结果，拒绝筛选不匹配的客户', async () => {
    const pending = Promise.withResolvers()
    loadMembers.mockReturnValueOnce(pending.promise)
    await mountList()
    expect(wrapper.text()).toContain('忠诚客户')
    await press('[data-segment="champion"]')
    await press('.el-dialog__footer button')
    await press('[data-segment="loyal"]')
    pending.resolve({ list: [{ ...rfmMember, customer_id: 'old-customer', segment: 'champion' }], total: 1 })
    await settleBody()
    expect(wrapper.get('.el-dialog').text()).toContain(rfmMember.customer_id)
    expect(wrapper.get('.el-dialog').text()).not.toContain('old-customer')
    await press('.el-dialog__footer button')
    await press('[data-segment="at_risk"]')
    expect(wrapper.get('.el-dialog').text()).not.toContain(rfmMember.customer_id)
    expect(wrapper.get('.el-dialog').text()).toContain('加载用户列表失败')
  })
})
