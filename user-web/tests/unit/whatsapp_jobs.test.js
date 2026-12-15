import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElDialog, ElMessage, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import { markUserReported } from '@/utils/errorReporting'
import { http } from '@/utils/request'
import WhatsappJobs from '@/views/whatsapp/WhatsappJobs.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn(), post: vi.fn() } }))

let wrapper
const jobsPath = '/api/whatsapp/jobs'
const newJob = '.card-header button'
const cancelJob = '.el-dialog__footer button:not(.el-button--primary)'
const submitJob = '.el-dialog__footer .el-button--primary'
const numbers = () => wrapper.get('.el-dialog textarea')
const draft = () => wrapper.get('.el-dialog__body').getComponent(ElSelect)
const status = () => wrapper.get('.search-form').getComponent(ElSelect)

beforeEach(async () => {
  i18n.global.locale.value = 'zh'
  http.get.mockReset().mockImplementation(async (url, { params }) => {
    if (url === '/api/whatsapp/drafts') return [{ id: 7, title: '草稿甲' }, { id: 8, title: '草稿乙' }]
    const job = { id: params.page, status: params.status || 'pending', draft_title: `${params.status || '全部'}-${params.page}` }
    return { list: [job], total: 31 }
  })
  http.post.mockReset()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  wrapper = mount(WhatsappJobs, { attachTo: document.body, global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  http.get.mockClear()
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
})

async function click(selector) {
  await wrapper.get(selector).trigger('click')
  await settle(wrapper)
}

async function fillJob(draftId, recipients) {
  await click(newJob)
  draft().vm.$emit('update:modelValue', draftId)
  await numbers().setValue(recipients)
  await settle(wrapper)
}

describe('WhatsApp 群发任务创建', () => {
  it('取消后新建清空草稿和目标号码，空表单不能创建任务', async () => {
    await fillJob(7, 'audit266')
    expect(draft().text()).toContain('草稿甲')
    expect(numbers().element.value).toBe('audit266')
    await click(cancelJob)
    await click(newJob)
    expect(numbers().element.value).toBe('')
    expect(draft().text()).toContain('请选择')
    await click(submitJob)
    expect(ElMessage.warning).toHaveBeenCalledWith('请选择草稿')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('通过弹窗关闭事件退出，重开也不会带入上次的草稿和号码', async () => {
    await fillJob(7, 'audit266')
    wrapper.getComponent(ElDialog).vm.$emit('update:modelValue', false)
    await settle(wrapper)
    await click(newJob)
    expect(numbers().element.value).toBe('')
    expect(draft().text()).toContain('请选择')
  })

  it('目标号码只有分隔符时不提交空数组', async () => {
    await fillJob(8, ' , ;\n ')
    await click(submitJob)
    expect(ElMessage.warning).toHaveBeenCalledWith('请填写目标号码')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('当前请求失败保留原始输入，重试按原接口提交号码数组，成功只刷新一次', async () => {
    const recipients = ' 1001, 1002;\n 1003 '
    http.post.mockRejectedValueOnce(new Error('创建受阻')).mockResolvedValueOnce({ id: 9 })
    await fillJob(7, recipients)
    await click(submitJob)
    expect(ElMessage.error).toHaveBeenCalledExactlyOnceWith('创建失败: 创建受阻')
    expect(numbers().isVisible()).toBe(true)
    expect(numbers().element.value).toBe(recipients)
    expect(draft().text()).toContain('草稿甲')
    expect(http.get).not.toHaveBeenCalled()
    await click(submitJob)
    const payload = { draft_id: 7, phone_numbers: ['1001', '1002', '1003'] }
    expect(http.post.mock.calls).toEqual([[jobsPath, payload], [jobsPath, payload]])
    expect(ElMessage.success).toHaveBeenCalledExactlyOnceWith('任务已创建')
    expect(wrapper.getComponent(ElDialog).props('modelValue')).toBe(false)
    expectSingleQuery('', 1)
    await click(newJob)
    expect(numbers().element.value).toBe('')
    expect(draft().text()).toContain('请选择')
  })

  it('请求层已提示的创建错误不重复弹出，仍可继续修改', async () => {
    http.post.mockRejectedValueOnce(markUserReported(new Error('创建受阻')))
    await fillJob(7, '1001')
    await click(submitJob)
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(numbers().element.value).toBe('1001')
    expect(wrapper.get(submitJob).element.disabled).toBe(false)
  })

  it('新弹窗还在填写时，旧创建成功不能清空输入或关闭弹窗', async () => {
    const previous = Promise.withResolvers()
    http.post.mockReturnValueOnce(previous.promise)
    await fillJob(7, '1001')
    await click(submitJob)
    await click(cancelJob)
    await fillJob(8, '2002')
    previous.resolve({ id: 1 })
    await settle(wrapper)
    expect(numbers().isVisible()).toBe(true)
    expect(numbers().element.value).toBe('2002')
    expect(draft().text()).toContain('草稿乙')
    expect(wrapper.get(submitJob).element.disabled).toBe(false)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(http.get).not.toHaveBeenCalled()
  })

  it.each(['成功', '失败'])('旧创建迟到%s不影响新弹窗、提交状态或提示', async result => {
    const previous = Promise.withResolvers()
    const current = Promise.withResolvers()
    http.post.mockReturnValueOnce(previous.promise).mockReturnValueOnce(current.promise)
    await fillJob(7, '1001')
    await click(submitJob)
    await click(cancelJob)
    await fillJob(8, '2002')
    await click(submitJob)
    if (result === '成功') previous.resolve({ id: 1 })
    else previous.reject(new Error('旧创建失败'))
    await settle(wrapper)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(http.get).not.toHaveBeenCalled()
    expect(http.post).toHaveBeenNthCalledWith(2, jobsPath, { draft_id: 8, phone_numbers: ['2002'] })
    expect(numbers().isVisible()).toBe(true)
    expect(numbers().element.value).toBe('2002')
    expect(draft().text()).toContain('草稿乙')
    expect(wrapper.get(submitJob).element.disabled).toBe(true)
    current.resolve({ id: 2 })
    await settle(wrapper)
    expect(ElMessage.success).toHaveBeenCalledTimes(1)
    expectSingleQuery('', 1)
  })
})

function expectSingleQuery(filter, page, pageSize = 10) {
  expect(http.get).toHaveBeenCalledExactlyOnceWith(jobsPath, { params: { page, page_size: pageSize, status: filter } })
  expect(wrapper.get('.el-table__row').text()).toContain(`${filter || '全部'}-${page}`)
  http.get.mockClear()
}

async function clearStatus() {
  await status().trigger('mouseenter')
  await click('.search-form .el-select__clear')
}

describe('WhatsApp 群发任务查询', () => {
  it('搜索回到首页，翻页沿用已查询状态，清空立即恢复全部任务首页', async () => {
    await click('.pagination .btn-next')
    expectSingleQuery('', 2)
    status().vm.$emit('update:modelValue', 'running')
    await click('.search-form button')
    expectSingleQuery('running', 1)
    status().vm.$emit('update:modelValue', 'failed')
    await click('.pagination .btn-next')
    expectSingleQuery('running', 2)
    await clearStatus()
    expectSingleQuery('', 1)
  })

  it.each([20, 50])('从第二页切换到每页 %i 条，只查询一次相同状态的第一页', async pageSize => {
    status().vm.$emit('update:modelValue', 'completed')
    await click('.search-form button')
    expectSingleQuery('completed', 1)
    await click('.pagination .btn-next')
    expectSingleQuery('completed', 2)
    wrapper.get('.pagination').getComponent(ElSelect).vm.$emit('change', pageSize)
    await settle(wrapper)
    expectSingleQuery('completed', 1, pageSize)
  })

  it.each(['成功', '失败'])('清空后忽略迟到的状态查询%s结果', async result => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    status().vm.$emit('update:modelValue', 'pending')
    await click('.search-form button')
    await clearStatus()
    if (result === '成功') previous.resolve({ list: [{ id: 3, status: 'pending', draft_title: '过期任务' }], total: 1 })
    else previous.reject(new Error('过期查询'))
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.el-table__row').text()).toContain('全部-1')
    expect(wrapper.get('.el-pagination__total').text()).toContain('31')
    expect(ElMessage.error).not.toHaveBeenCalled()
  })
})
