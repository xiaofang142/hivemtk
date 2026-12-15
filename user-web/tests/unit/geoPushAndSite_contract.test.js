import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElInputNumber, ElMessage, ElOption, ElSelect, ElSwitch } from 'element-plus'
import i18n from '@/i18n'
import FunnelDashboard from '@/views/geo/FunnelDashboard.vue'
import PusherConfig from '@/views/geo/PusherConfig.vue'
import SitePublish from '@/views/geo/SitePublish.vue'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

const originalLocale = i18n.global.locale.value
const pusher = {
  id: 'pusher-1', platform: 'baidu', active: true, daily_limit: 500, used_today: 23,
  has_key: true, key_names: ['site', 'token'], updated_at: '2026-10-05T03:00:00Z'
}
const siteUrl = 'https://site.example.test'
let wrapper

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'info').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = originalLocale
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

async function openPage(component) {
  wrapper = mount(component, { attachTo: document.body, global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

async function openPusherDialog(row) {
  http.get.mockResolvedValue({ list: row ? [row] : [], total: row ? 1 : 0 })
  await openPage(PusherConfig)
  expect(http.get).toHaveBeenCalledWith('/api/geo/pushers', { page: 1, limit: 20 })
  const button = row ? '.el-table__body .el-button:first-child' : '.card-header .el-button'
  await wrapper.get(button).trigger('click')
  await settleBody()
  return wrapper.get('.el-dialog')
}

async function savePusher() {
  await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
  await settleBody()
}

describe('GEO 推送配置', () => {
  it('零配额不能推送，显式选择负一才表示无限额', async () => {
    const dialog = await openPusherDialog({ ...pusher, daily_limit: 0, used_today: 0 })
    expect(wrapper.get('.el-table__body').text()).toContain('0/0')
    expect(dialog.text()).toContain('0 表示不可推送')
    expect(dialog.getComponent(ElInputNumber).props('min')).toBe(-1)
    dialog.getComponent(ElInputNumber).vm.$emit('update:modelValue', -1)
    await savePusher()
    expect(http.put).toHaveBeenCalledWith('/api/geo/pushers/pusher-1', { daily_limit: -1 })
  })

  it('保存请求未结束时阻止重复提交', async () => {
    const dialog = await openPusherDialog(pusher)
    let finish
    http.put.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    dialog.getComponent(ElSwitch).vm.$emit('update:modelValue', false)
    await savePusher()
    await savePusher()
    finish({})
    await settleBody()
    expect(http.put).toHaveBeenCalledOnce()
  })

  it('修改配额为零时仅提交配额', async () => {
    const dialog = await openPusherDialog(pusher)
    dialog.getComponent(ElInputNumber).vm.$emit('update:modelValue', 0)
    await savePusher()
    expect(http.put).toHaveBeenCalledWith('/api/geo/pushers/pusher-1', { daily_limit: 0 })
  })

  it('告知留空保留、填写整份替换，空白文本与停用操作不会清空密钥', async () => {
    const dialog = await openPusherDialog(pusher)
    expect(dialog.get('textarea').element.value).toBe('')
    expect(dialog.text()).toMatch(/site.*token/)
    expect(dialog.text()).toMatch(/留空.*保留.*替换/)
    await dialog.get('textarea').setValue('  \n ')
    dialog.getComponent(ElSwitch).vm.$emit('update:modelValue', false)
    await savePusher()
    expect(http.put).toHaveBeenCalledWith('/api/geo/pushers/pusher-1', { active: false })
  })

  it.each([{ token: 'old-value' }, '{"token":"old-value"}'])('旧响应中的配置值不回显，未编辑不提交 %j', async config => {
    const dialog = await openPusherDialog({ ...pusher, config_json: config })
    expect(dialog.get('textarea').element.value).toBe('')
    await savePusher()
    expect(http.put).not.toHaveBeenCalled()
  })

  it('旧平台仍可单独停用，跳过平台重校验和原有配置', async () => {
    const dialog = await openPusherDialog({ ...pusher, platform: 'toutiao', daily_limit: -1 })
    expect(wrapper.get('.el-table__body').text()).toContain('toutiao')
    dialog.getComponent(ElSwitch).vm.$emit('update:modelValue', false)
    await savePusher()
    expect(http.put).toHaveBeenCalledWith('/api/geo/pushers/pusher-1', { active: false })
  })

  it('明确替换时按对象提交完整配置，兼容扩展字段，保留未修改的其他设置', async () => {
    const dialog = await openPusherDialog(pusher)
    const replacement = { site: 'site.example.test', token: 'fixture-value', options: { extra: true } }
    await dialog.get('textarea').setValue(JSON.stringify(replacement))
    await savePusher()
    expect(http.put).toHaveBeenCalledWith('/api/geo/pushers/pusher-1', { config_json: replacement })
    expect(ElMessage.success).toHaveBeenCalledOnce()
  })

  it.each(['{oops', '[]', 'null', '"abc"', '{}', '{"token":"partial"}'])('阻止无效配置 %s 覆盖现有值，保留草稿', async text => {
    const dialog = await openPusherDialog(pusher)
    await dialog.get('textarea').setValue(text)
    await savePusher()
    expect(http.put).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledOnce()
    expect(dialog.get('textarea').element.value).toBe(text)
  })

  it('新增只列出可装配的平台', async () => {
    const dialog = await openPusherDialog()
    const platform = dialog.getComponent(ElSelect)
    expect(platform.findAllComponents(ElOption).map(option => option.props('value'))).toEqual(['baidu', 'google', 'indexnow'])
  })

  it.each([
    ['indexnow', ''],
    ['indexnow', '{"host":"example.test"}'],
    ['google', '{"projects":[]}'],
    ['google', '{"projects":[{"client_email":"sample@example.test"}]}']
  ])('缺少 %s 推送所需的字段时不创建 %s', async (platform, text) => {
    const dialog = await openPusherDialog()
    dialog.getComponent(ElSelect).vm.$emit('update:modelValue', platform)
    await dialog.get('textarea').setValue(text)
    await savePusher()
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledOnce()
  })

  it.each([
    ['google', { projects: [{ client_email: 'sample@example.test', private_key: 'fixture' }] }],
    ['indexnow', { host: 'site.example.test', key: 'fixture', keyLocation: `${siteUrl}/location` }]
  ])('新增 %s 按原接口保留嵌套配置和零配额', async (platform, config) => {
    const dialog = await openPusherDialog()
    dialog.getComponent(ElSelect).vm.$emit('update:modelValue', platform)
    await dialog.get('textarea').setValue(JSON.stringify(config))
    await savePusher()
    expect(http.post).toHaveBeenCalledWith('/api/geo/pushers', { platform, config_json: config, daily_limit: 0, active: true })
  })
})

async function requestSiteAction(button) {
  await wrapper.get(`.el-button-group ${button}`).trigger('click')
  await settle(wrapper)
}

describe('GEO 发布到官网', () => {
  beforeEach(async () => { await openPage(SitePublish) })

  it('仅部署返回站点地址时只提示已受理，不标记导出、上线、推送或健康检查成功', async () => {
    http.post.mockResolvedValueOnce({ site_url: siteUrl })
    await requestSiteAction('button:nth-child(2)')
    expect(http.post).toHaveBeenCalledWith('/api/geo/site/deploy', undefined, { _silent: true })
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.info).toHaveBeenCalledWith(expect.stringContaining('已受理'))
    expect(wrapper.find('.el-step__title.is-success').exists()).toBe(false)
    const alert = wrapper.get('.el-alert--info')
    expect(alert.text()).toContain(siteUrl)
    expect(alert.text()).toMatch(/上线.*蜘蛛推送.*健康检查.*未确认/)
  })

  it('一键请求等待期间没有完成步骤，返回后仅导出有完成证据', async () => {
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    await requestSiteAction('.el-button--primary')
    expect(http.post).toHaveBeenCalledWith('/api/geo/site/full-pipeline', undefined, { _silent: true })
    expect(wrapper.find('.el-step__title.is-success').exists()).toBe(false)
    expect(wrapper.get('.el-button-group button:first-child').attributes('disabled')).toBeDefined()
    pending.resolve({ exported: 3, site_url: siteUrl })
    await settle(wrapper)
    expect(wrapper.findAll('.el-step__title.is-success').map(step => step.text())).toEqual([expect.stringContaining('导出')])
    const alert = wrapper.get('.el-alert--info')
    expect(alert.text()).toContain('导出 3 篇')
    expect(alert.text()).toContain(siteUrl)
    expect(alert.text()).toMatch(/已受理.*未确认/)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(http.post).toHaveBeenCalledOnce()
  })

  it('零篇导出和部署受理可同时成立，不能报全链路成功', async () => {
    http.post.mockResolvedValueOnce({ exported: 0, site_url: siteUrl })
    await requestSiteAction('.el-button--primary')
    expect(wrapper.get('.el-alert--warning').text()).toMatch(/导出 0 篇.*已受理/)
    expect(ElMessage.warning).toHaveBeenCalledOnce()
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('仅导出保留实际计数，后续请求失败会清理上次成功状态并显示静默接口的错误', async () => {
    http.post.mockResolvedValueOnce({ exported: 6 }).mockRejectedValueOnce(new Error('尚未启用静态站'))
    await requestSiteAction('button:first-child')
    expect(http.post).toHaveBeenCalledWith('/api/geo/site/export')
    expect(wrapper.get('.el-alert--success').text()).toContain('导出 6 篇')
    await requestSiteAction('button:nth-child(2)')
    expect(wrapper.find('.el-step__title.is-success').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('导出 6 篇')
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('尚未启用静态站'))
  })

  it('仅导出零篇显示提示', async () => {
    http.post.mockResolvedValueOnce({ exported: 0 })
    await requestSiteAction('button:first-child')
    expect(wrapper.get('.el-alert--warning').text()).toContain('导出 0 篇')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('缺少结果不会伪造导出数或发布成功', async () => {
    http.post.mockResolvedValueOnce({})
    await requestSiteAction('.el-button--primary')
    expect(wrapper.text()).not.toMatch(/undefined|导出 0 篇/)
    expect(wrapper.get('.el-alert--warning').text()).toContain('未确认')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('只有导出和触发部署属于此页的操作，受理时保留字符串计数和站点地址', async () => {
    http.post.mockResolvedValueOnce({ exported: '2', site_url: siteUrl })
    await requestSiteAction('.el-button--primary')
    expect(wrapper.get('.el-steps').text()).not.toMatch(/蜘蛛推送|健康检查/)
    expect(wrapper.get('.el-alert').text()).toContain('导出 2 篇')
    i18n.global.locale.value = 'en'
    await settle(wrapper)
    expect(wrapper.get('.el-alert').text()).toMatch(/accepted/i)
    expect(wrapper.get('.el-alert').text()).toContain(siteUrl)
  })
})

describe('GEO 官网漏斗', () => {
  it('呈现长尾到文章的实际分母，未导出时不虚构收录率', async () => {
    http.get.mockResolvedValueOnce({
      seed_count: 2, longtail_count: 8, article_count: 4, deployed_count: 0,
      indexed_by_engine: { baidu: 1 }, conversion_rates: { longtail_to_article: 50 }
    })
    await openPage(FunnelDashboard)
    expect(wrapper.findAll('.funnel-step').map(step => step.text())).toEqual(['2种子词', '8长尾词', '4文章', '0有导出记录'])
    expect(wrapper.get('.rate-row').text()).toContain('50.0%')
    expect(wrapper.get('.stats-row').text()).not.toContain('100%')
    expect(wrapper.get('.stats-row').text()).toContain('—')
  })

  it('刷新失败显示读取错误并移除上次统计', async () => {
    http.get.mockResolvedValueOnce({ seed_count: 2, longtail_count: 8, article_count: 4, deployed_count: 0 })
      .mockRejectedValueOnce(new Error('offline'))
    await openPage(FunnelDashboard)
    await wrapper.get('.card-header button').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('.funnel-row').exists()).toBe(false)
    expect(wrapper.get('.el-alert').text()).toContain('加载失败')
  })

  it('导出时就有时间戳的文章只计入导出记录和导出率，不能推断部署完成', async () => {
    http.get.mockResolvedValueOnce({
      seed_count: 1, longtail_count: 3, article_count: 8, deployed_count: 2,
      conversion_rates: { article_to_deployed: 25 }
    })
    await openPage(FunnelDashboard)
    expect(http.get).toHaveBeenCalledWith('/api/geo/index-tracking/funnel')
    expect(wrapper.get('.funnel-row').text()).toContain('2有导出记录')
    expect(wrapper.get('.rate-row').text()).toContain('文章→导出')
    expect(wrapper.get('.rate-row').text()).toContain('25.0%')
    expect(wrapper.text()).not.toMatch(/已部署|文章→部署/)
  })
})
