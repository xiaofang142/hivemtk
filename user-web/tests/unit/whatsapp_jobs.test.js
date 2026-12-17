import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElDialog, ElMessage, ElPagination, ElSelect } from 'element-plus'
import { createPinia } from 'pinia'
import { useUserStore } from '@/stores/user'
import i18n from '@/i18n'
import { markUserReported } from '@/utils/errorReporting'
import { http } from '@/utils/request'
import WhatsappJobs from '@/views/whatsapp/WhatsappJobs.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn(), post: vi.fn() } }))

let wrapper
let userStore
const jobsPath = '/api/whatsapp/jobs'
const status = () => wrapper.get('.search-form').getComponent(ElSelect)

function pageResult(page) {
  return { list: ['pending', 'running'].map(state => ({ id: `job-${page}-${state}`, draft_id: `draft-${page}`, status: state, total: 4, success: 2, failed: 0 })), total: 31 }
}

beforeEach(async () => {
  i18n.global.locale.value = 'zh'
  http.get.mockReset().mockImplementation(async (url, options) => {
    if (url === jobsPath) return pageResult(options.params.page)
    return { id: url.split('/').at(-1), draft_id: 'detail-draft', status: 'finished', total: 4, success: 4, failed: 0 }
  })
  http.post.mockReset()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  const pinia = createPinia()
  userStore = useUserStore(pinia)
  userStore.setUserInfo({ id: 'alice', tenant_id: 1, role: 'admin' })
  wrapper = mount(WhatsappJobs, { attachTo: document.body, global: { plugins: [pinia, ElementPlus, i18n] } })
  await settle(wrapper)
  http.get.mockClear()
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

async function click(selector) {
  await wrapper.get(selector).trigger('click')
  await settle(wrapper)
}

describe('WhatsApp 历史任务不创建投递', () => {
  it('管理员也没有新建入口或号码输入，不预读草稿且始终零创建请求', () => {
    expect(wrapper.get('.el-alert').text()).toMatch(/指定.*号码.*线索/)
    expect(wrapper.find('.card-header button').exists()).toBe(false)
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(http.get.mock.calls.some(([url]) => url === '/api/whatsapp/drafts')).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('关闭历史详情再打开时只有只读计数，不残留投递表单', async () => {
    await click('.el-table__row button')
    await click('.el-dialog__headerbtn')
    await click('.el-table__row button')
    expect(wrapper.get('.el-descriptions').text()).toContain('detail-draft')
    expect(wrapper.find('.el-dialog textarea').exists()).toBe(false)
    expect(wrapper.find('.el-dialog__footer').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('刷新和状态筛选不会触发历史任务重放', async () => {
    status().vm.$emit('update:modelValue', 'running')
    await click('.search-form button')
    expect(wrapper.findAll('.el-table__row')).toHaveLength(1)
    expect(wrapper.get('.el-table__row').text()).toContain('job-1-running')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('查询失败清除旧列表，重试只读回任务且不创建或宣称投递成功', async () => {
    http.get.mockRejectedValueOnce(new Error('查询受阻'))
    await click('.search-form button')
    expect(wrapper.find('.el-table__row').exists()).toBe(false)
    expect(ElMessage.error).toHaveBeenCalledExactlyOnceWith('加载任务失败')
    await click('.search-form button')
    expect(wrapper.get('.el-table__row').text()).toContain('job-1-pending')
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('请求层已提示的查询错误不重复弹出，仍可刷新且不外发', async () => {
    http.get.mockRejectedValueOnce(markUserReported(new Error('查询受阻')))
    await click('.search-form button')
    expect(ElMessage.error).not.toHaveBeenCalled()
    await click('.search-form button')
    expect(wrapper.get('.el-table__row').text()).toContain('job-1-pending')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('快速打开另一条详情时旧响应不能替换当前任务', async () => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    await click('.el-table__row:first-child button')
    await click('.el-table__row:last-child button')
    previous.resolve({ id: 'job-1-pending', draft_id: '过期草稿' })
    await settle(wrapper)
    expect(wrapper.get('.el-descriptions').text()).toContain('job-1-running')
    expect(wrapper.get('.el-descriptions').text()).not.toContain('过期草稿')
    expect(http.post).not.toHaveBeenCalled()
  })

  it.each(['成功', '失败'])('租户切换后旧详情迟到%s不能恢复旧数据或提示', async result => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    await click('.el-table__row button')
    userStore.setUserInfo({ id: 'bob', tenant_id: 2, role: 'admin' })
    await settle(wrapper)
    if (result === '成功') previous.resolve({ id: 'job-1-pending', draft_id: '旧租户草稿' })
    else previous.reject(new Error('旧租户失败'))
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('旧租户草稿')
    expect(wrapper.getComponent(ElDialog).props('modelValue')).toBe(false)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(http.post).not.toHaveBeenCalled()
  })
})

function expectSingleQuery(page, pageSize = 10) {
  expect(http.get).toHaveBeenCalledExactlyOnceWith(jobsPath, { params: { page, page_size: pageSize } })
  expect(wrapper.get('.el-table__row').text()).toContain(`job-${page}`)
  http.get.mockClear()
}

async function clearStatus() {
  await status().trigger('mouseenter')
  await click('.search-form .el-select__clear')
}

describe('WhatsApp 群发任务查询', () => {
  it('状态仅筛选本页，翻页和刷新不向后端传不受支持的状态参数', async () => {
    await click('.pagination .btn-next')
    expectSingleQuery(2)
    status().vm.$emit('update:modelValue', 'running')
    await settle(wrapper)
    expect(http.get).not.toHaveBeenCalled()
    expect(wrapper.findAll('.el-table__row')).toHaveLength(1)
    expect(wrapper.get('.el-table__row').text()).toContain('running')
    await clearStatus()
    expect(wrapper.findAll('.el-table__row')).toHaveLength(2)
    expect(http.get).not.toHaveBeenCalled()
    await click('.search-form button')
    expectSingleQuery(2)
  })

  it.each([20, 50])('从第二页切换到每页 %i 条，只读取第一页且保留本页筛选', async pageSize => {
    status().vm.$emit('update:modelValue', 'running')
    await click('.pagination .btn-next')
    expectSingleQuery(2)
    const pagination = wrapper.getComponent(ElPagination)
    pagination.vm.$emit('update:page-size', pageSize)
    pagination.vm.$emit('size-change', pageSize)
    await settle(wrapper)
    expectSingleQuery(1, pageSize)
    expect(wrapper.get('.el-table__row').text()).toContain('running')
  })

  it.each(['成功', '失败'])('更新一页后忽略迟到的上一页查询%s结果', async result => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    await click('.pagination .btn-next')
    await click('.pagination .btn-prev')
    if (result === '成功') previous.resolve({ list: [{ id: '过期任务', status: 'pending' }], total: 1 })
    else previous.reject(new Error('过期查询'))
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.el-table__row').text()).toContain('job-1-pending')
    expect(wrapper.text()).not.toContain('过期任务')
    expect(wrapper.get('.el-pagination__total').text()).toContain('31')
    expect(ElMessage.error).not.toHaveBeenCalled()
  })
})
