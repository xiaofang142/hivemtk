import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { routeLocationKey } from 'vue-router'
import Consents from '@/views/customer360/Consents.vue'
import { settle } from './settle-helper'

const consent = vi.hoisted(() => ({ getTimeline: vi.fn(), getPreferences: vi.fn(), record: vi.fn(), setPreference: vi.fn() }))
vi.mock('@/api/contactConsent', () => ({ contactConsentApi: consent }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), channels: [{ code: 'sms', label: '短信' }], channelLabel: code => code })
}))
vi.mock('@/stores/channelGroup', () => ({
  useChannelGroupStore: () => ({ ensure: vi.fn(), ensureAll: vi.fn(), groups: [{ group_code: 'sms', name: '短信', enabled: true }], allGroups: [] })
}))

const preference = id => ({ one_id: id, purpose: 'support', channel: 'sms', timezone: 'Asia/Shanghai', paused: true })
let route
let wrapper
let page
beforeEach(() => {
  vi.resetAllMocks()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  route = reactive({ query: { customer_id: 'A' } })
  consent.getTimeline.mockImplementation(async id => ({ list: [{ one_id: id, evidence_ref: `event-${id}`, decision: 'grant' }] }))
  consent.getPreferences.mockImplementation(async id => ({ list: [preference(id)] }))
  consent.record.mockResolvedValue({ recorded: true })
  consent.setPreference.mockResolvedValue({ updated: true })
})
afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

async function openPage() {
  wrapper = mount(Consents, { attachTo: document.body, global: { plugins: [ElementPlus], provide: { [routeLocationKey]: route } } })
  page = wrapper.vm
  await settle(wrapper)
}

async function changeCustomer(id, load = false) {
  await wrapper.get('.customer-bar input').setValue(id)
  if (load) await wrapper.get('.customer-bar button').trigger('click')
  await settle(wrapper)
}

describe('授权与偏好归属', () => {
  it.each(['B', ''])('输入改为「%s」时清除旧表格和授权草稿，拒绝旧行及未加载的写入', async id => {
    await openPage()
    const previous = page.preferences[0]
    page.recordForm.evidence_ref = 'only-A'
    await changeCustomer(id)
    page.openPreferenceDialog(previous)
    await settle(wrapper)
    expect(page.prefDialogVisible).toBe(false)
    expect(page.timeline).toEqual([])
    expect(page.preferences).toEqual([])
    expect(page.recordForm.evidence_ref).toBe('')
    expect(wrapper.get('.record-form button.el-button--primary').attributes('disabled')).toBeDefined()
    await page.submitRecord()
    expect(consent.record).not.toHaveBeenCalled()
  })

  it('切换客户后旧编辑失效，切回同一 ID 也不能提交旧草稿', async () => {
    await openPage()
    page.openPreferenceDialog(page.preferences[0])
    await settle(wrapper)
    page.prefForm.timezone = 'Asia/Tokyo'
    await changeCustomer('B', true)
    await page.submitPreference()
    await changeCustomer('A', true)
    await page.submitPreference()
    expect(consent.setPreference).not.toHaveBeenCalled()
    expect(page.prefDialogVisible).toBe(false)
    expect(page.prefForm.timezone).toBe('')
  })

  it('深链 one_id 变化时重读，移除查询后清除结果', async () => {
    await openPage()
    route.query = { one_id: ' B ' }
    await settle(wrapper)
    expect(page.preferences[0].one_id).toBe('B')
    expect(wrapper.text()).toContain('event-B')
    route.query = {}
    await settle(wrapper)
    expect(page.customerId).toBe('')
    expect(page.preferences).toEqual([])
    expect(page.timeline).toEqual([])
  })

  it('旧请求的成功与失败都不能改变新客户的结果', async () => {
    const events = Promise.withResolvers()
    const prefs = Promise.withResolvers()
    consent.getTimeline.mockReturnValueOnce(events.promise)
    consent.getPreferences.mockReturnValueOnce(prefs.promise)
    await openPage()
    page.customerId = 'B'
    page.loadAll()
    await settle(wrapper)
    events.reject(new Error('A 授权失败'))
    prefs.resolve({ list: [preference('A')] })
    await settle(wrapper)
    expect(page.preferences[0].one_id).toBe('B')
    expect(wrapper.text()).toContain('event-B')
    expect(wrapper.text()).not.toContain('A 授权失败')
  })

  it('同一客户多次刷新只展示最后一次结果，分区失败不互相掩盖', async () => {
    const previous = Promise.withResolvers()
    consent.getPreferences.mockReturnValueOnce(previous.promise).mockRejectedValueOnce(new Error('偏好读取失败'))
    await openPage()
    await page.loadPreferences()
    await page.loadTimeline()
    previous.resolve({ list: [preference('A')] })
    await settle(wrapper)
    expect(page.preferences).toEqual([])
    expect(wrapper.text()).toContain('偏好读取失败')
    page.openPreferenceDialog()
    expect(page.prefDialogVisible).toBe(false)
    await page.loadPreferences()
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('偏好读取失败')
  })

  it('合并身份按行原始 one_id、目的和渠道编辑，新增仍写查询客户', async () => {
    consent.getPreferences.mockResolvedValueOnce({ list: [preference('linked-42')] })
    await openPage()
    await wrapper.get('.el-table__body .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('linked-42')
    expect(wrapper.get('.el-dialog').text()).toContain('linked-42')
    expect(wrapper.get('.el-dialog .el-select__wrapper').classes()).toContain('is-disabled')
    page.prefForm.paused = false
    await page.submitPreference()
    await settle(wrapper)
    expect(consent.setPreference).toHaveBeenCalledWith('linked-42', { purpose: 'support', channel: 'sms', paused: false, paused_until: '', timezone: 'Asia/Shanghai' })
    expect(consent.getPreferences).toHaveBeenLastCalledWith('A')
    page.openPreferenceDialog()
    await settle(wrapper)
    await page.submitPreference()
    expect(consent.setPreference).toHaveBeenLastCalledWith('A', expect.objectContaining({ purpose: 'marketing', channel: '' }))
  })

  it('保存与追加未返回时拒绝重复操作，迟到响应不关闭新草稿或触发新客户刷新', async () => {
    const record = Promise.withResolvers()
    const save = Promise.withResolvers()
    consent.record.mockReturnValueOnce(record.promise)
    consent.setPreference.mockReturnValueOnce(save.promise)
    await openPage()
    page.openPreferenceDialog(page.preferences[0])
    await settle(wrapper)
    page.submitPreference()
    page.submitPreference()
    page.submitRecord()
    page.submitRecord()
    await settle(wrapper)
    expect(consent.record).toHaveBeenCalledTimes(1)
    expect(consent.setPreference).toHaveBeenCalledTimes(1)
    await changeCustomer('B', true)
    page.openPreferenceDialog()
    page.recordForm.evidence_ref = 'only-B'
    record.resolve({ recorded: true })
    save.resolve({ updated: true })
    await settle(wrapper)
    expect(page.recordForm.evidence_ref).toBe('only-B')
    expect(page.prefDialogVisible).toBe(true)
    expect(consent.getPreferences).toHaveBeenCalledTimes(2)
    expect(consent.getTimeline).toHaveBeenCalledTimes(2)
    expect(ElMessage.success).not.toHaveBeenCalled()
  })
})
