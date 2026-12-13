import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import Detail from '@/views/moduleMarket/Detail.vue'
import { settle } from './settle-helper'

const boundary = vi.hoisted(() => ({ detail: vi.fn(), menus: vi.fn(), push: vi.fn() }))

vi.mock('@/api/moduleMarket', async importOriginal => ({
  ...await importOriginal(),
  marketModuleDetail: boundary.detail
}))
vi.mock('@/api/menu', () => ({ getUserMenus: boundary.menus }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { key: 'customer-tools' }, fullPath: '/module-market/customer-tools' }),
  useRouter: () => ({ push: boundary.push })
}))

let wrapper

const moduleDetails = overrides => ({
  module_key: 'customer-tools',
  name: '客户工具',
  category: 'paid',
  summary: '客户资料维护',
  description: '查看与维护客户资料',
  price_cents: 9900,
  billing_cycle: 'once',
  menu_count: 1,
  menu_keys: ['customer-list'],
  owned: false,
  platform_enabled: true,
  auto_enabled: ['base-tools'],
  payable_dependencies: ['paid-tools'],
  ...overrides
})

async function open(overrides) {
  if (overrides) boundary.detail.mockResolvedValue(moduleDetails(overrides))
  wrapper = mount(Detail, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
}

function subscriptionButton(label = '去订阅') {
  const button = wrapper.findAll('button').find(item => item.text() === label)
  expect(button, label).toBeTruthy()
  return button
}

beforeEach(() => {
  vi.clearAllMocks()
  boundary.detail.mockReset().mockResolvedValue(moduleDetails())
  boundary.menus.mockReset().mockResolvedValue({
    tree: [{ key: 'customer-group', children: [{ key: 'customer-list', title: '客户列表', path: '/customers' }] }]
  })
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

describe('模块详情平台状态提示', () => {
  it('平台启用时隐藏未连接提示，保留详情、页面和订阅依赖', async () => {
    await open()

    expect(wrapper.text()).not.toContain('当前未连接平台')
    expect(subscriptionButton().attributes('disabled')).toBeUndefined()
    expect(wrapper.text()).toContain('查看与维护客户资料')
    expect(wrapper.text()).toContain('¥99.00 买断')
    expect(wrapper.get('.page-row').text()).toContain('客户列表')
    expect(wrapper.get('.p-path').text()).toBe('/customers')
    expect(wrapper.text()).toContain('base-tools')
    expect(wrapper.text()).toContain('paid-tools')
  })

  it('平台关闭时显示提示并禁用订阅，仍显示模块内容', async () => {
    await open({ platform_enabled: false })

    expect(wrapper.text()).toContain('当前未连接平台，暂不可订阅。基础能力不受影响。')
    expect(subscriptionButton().attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('查看与维护客户资料')
  })

  it('缺少平台字段时保留既有启用默认值，不显示未连接提示', async () => {
    await open({ platform_enabled: undefined })

    expect(wrapper.text()).not.toContain('当前未连接平台')
    expect(subscriptionButton().attributes('disabled')).toBeUndefined()
  })

  it('基础能力无独立页面时保留原有空态与禁用入口', async () => {
    await open({ category: 'base', free: true, menu_keys: [], menu_count: 0 })

    expect(wrapper.text()).toContain('该模块暂无独立页面')
    expect(subscriptionButton('已包含在基础能力中').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).not.toContain('当前未连接平台')
  })

  it('已拥有模块仍显示已开通入口', async () => {
    await open({ owned: true })

    expect(subscriptionButton('已开通').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).not.toContain('当前未连接平台')
  })

  it('免费开通的收费模块仍提供立即开通入口', async () => {
    await open({ free_to_enable: true, price_cents: 0 })

    expect(subscriptionButton('立即开通').attributes('disabled')).toBeUndefined()
  })

  it.each([401, 403])('详情返回 %s 时展示登录门并保留回跳地址', async status => {
    boundary.detail.mockRejectedValue({ status })
    await open()

    expect(wrapper.text()).toContain('登录后查看完整详情并订阅')
    expect(wrapper.text()).not.toContain('当前未连接平台')
    expect(boundary.menus).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    await subscriptionButton('登录 / 注册').trigger('click')
    await settle(wrapper)
    expect(boundary.push).toHaveBeenCalledWith({
      path: '/login', query: { redirect: '/module-market/customer-tools' }
    })
  })

  it('详情加载失败时保留错误提示，不显示平台状态或登录门', async () => {
    boundary.detail.mockRejectedValue(new Error('模块详情读取失败'))
    await open()

    expect(ElMessage.error).toHaveBeenCalledWith('模块详情读取失败')
    expect(wrapper.text()).not.toContain('当前未连接平台')
    expect(wrapper.text()).not.toContain('登录后查看完整详情并订阅')
  })

  it('菜单索引失败时保留页面 key 与目录占位', async () => {
    boundary.menus.mockRejectedValue(new Error('菜单读取失败'))
    await open()

    expect(wrapper.get('.p-title').text()).toBe('customer-list')
    expect(wrapper.get('.p-path').text()).toBe('（目录节点）')
    expect(ElMessage.error).not.toHaveBeenCalled()
  })
})
