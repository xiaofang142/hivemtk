import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import Guide from '@/views/system/Guide.vue'
import Monitor from '@/views/system/Monitor.vue'
import { settle } from './settle-helper'

const { getSystemInfo, push } = vi.hoisted(() => ({ getSystemInfo: vi.fn(), push: vi.fn() }))
vi.mock('@/api/stats', () => ({ StatsApi: { getSystemInfo } }))
vi.mock('vue-router', async (importOriginal) => ({ ...(await importOriginal()), useRouter: () => ({ push }) }))

let wrapper
let previousLocale
const render = async component => {
  wrapper = mount(component, { global: { plugins: [ElementPlus, i18n], stubs: { ArrowRight: true } } })
  await settle(wrapper)
}

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = previousLocale
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

describe('管理员指南', () => {
  it('只介绍目标页面可执行的操作，存储入口跳转到已有配置页', async () => {
    push.mockResolvedValue(undefined)
    await render(Guide)
    expect(wrapper.text()).not.toMatch(/install.lock|MinIO|素材添加标签|短信营销|生成短链并发布/)
    expect(wrapper.find('.el-steps').exists()).toBe(false)
    expect(wrapper.findAll('h3').map(title => title.text())).toEqual(['存储配置', '素材库', '抖音卡片', 'RAG 产品管理'])
    await wrapper.get('.step-card button').trigger('click')
    expect(push).toHaveBeenCalledWith('/system/obs-config')
  })

  it('打开目标页失败时告知用户', async () => {
    push.mockRejectedValue(new Error('route unavailable'))
    await render(Guide)
    await wrapper.get('.step-card button').trigger('click')
    await settle(wrapper)
    expect(ElMessage.error).toHaveBeenCalledWith('操作失败')
  })
})

describe('服务器监控', () => {
  it('按 Go 运行时口径显示内存与协程数量，保留真实零值', async () => {
    getSystemInfo.mockResolvedValue({ cpu_usage: 0, memory_usage: 45.129, disk_usage: 32, num_goroutine: 123, uptime: 90060 })
    await render(Monitor)
    expect(wrapper.text()).not.toMatch(/网络速度|Mbps/)
    expect(wrapper.text()).toContain('Go 内存占比')
    expect(wrapper.text()).toContain('Go 协程数')
    expect(wrapper.findAll('.metric-value').slice(0, 5).map(metric => metric.text())).toEqual(['0.00%', '45.13%', '32.00%', '123', '1天 1小时 1分钟'])
  })

  it('部分值无效时只保留可信的采样值', async () => {
    getSystemInfo.mockResolvedValue({ cpu_usage: null, memory_usage: '', disk_usage: 25, num_goroutine: -1, uptime: -2 })
    await render(Monitor)
    expect(wrapper.findAll('.metric-value').slice(0, 5).map(metric => metric.text())).toEqual(['-', '-', '25.00%', '-', '-'])
  })

  it.each([null, { platform_enabled: true }])('未返回监控字段时显示错误并允许刷新', async response => {
    getSystemInfo.mockResolvedValueOnce(response).mockResolvedValueOnce({ hostname: 'recovered' })
    await render(Monitor)
    expect(wrapper.text()).toContain('获取系统监控数据失败')
    expect(wrapper.text()).not.toMatch(/NaN|0\.00%/)
    await wrapper.get('button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('recovered')
    expect(wrapper.text()).not.toContain('获取系统监控数据失败')
  })

  it('刷新失败后不再将上一次监控快照显示为当前状态', async () => {
    getSystemInfo.mockResolvedValueOnce({ hostname: 'old-machine' }).mockRejectedValueOnce(new Error('offline'))
    await render(Monitor)
    expect(wrapper.text()).toContain('old-machine')
    await wrapper.get('button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('old-machine')
    expect(wrapper.text()).toContain('获取系统监控数据失败')
  })
})
