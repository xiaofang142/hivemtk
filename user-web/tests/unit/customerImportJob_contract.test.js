import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import ImportJobs from '@/views/customerImportJob/List.vue'
import { settle } from './settle-helper'

const jobs = vi.hoisted(() => ({ list: vi.fn(), precheck: vi.fn(), execute: vi.fn(), get: vi.fn(), errors: vi.fn() }))
vi.mock('@/api/customerImportJob', () => ({ customerImportJobApi: jobs }))

const report = {
  job_id: 'imp_A', file_name: 'a.csv', entity_type: 'customer', mapping: {}, dedup_strategy: 'skip',
  total_rows: 5, valid_rows: 4, duplicate_rows: 1, invalid_rows: 1
}
const outcome = {
  job_id: 'imp_A', status: 'completed', dedup_strategy: 'skip', total_rows: 5, success_rows: 4,
  skipped_rows: 1, updated_rows: 0, failed_rows: 1, errors: [{ row: 4, message: '无效号码' }]
}
const history = { ...report, job_id: 'imp_old', file_name: 'old.csv', status: 'prechecked' }
const csv = (name, text = 'phone\n123') => ({ raw: new File([text], name, { type: 'text/csv' }) })
let wrapper
let page

beforeEach(async () => {
  vi.resetAllMocks()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  jobs.list.mockResolvedValue({ list: [history], total: 1 })
  jobs.precheck.mockResolvedValue(report)
  jobs.execute.mockResolvedValue(outcome)
  wrapper = mount(ImportJobs, { global: { plugins: [ElementPlus, i18n] } })
  page = wrapper.vm
  await settle(wrapper)
  page.onFileChange(csv('a.csv'))
})
afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

describe('客户导入预检与执行', () => {
  it.each(['移除', '同名替换', '策略', '字段映射'])('%s后不能执行之前的预检任务', async change => {
    await page.doPrecheck()
    expect(wrapper.get('.upload-form').text()).toContain('执行导入')
    if (change === '移除') page.onFileRemove()
    if (change === '同名替换') page.onFileChange(csv('a.csv', 'phone\n999'))
    if (change === '策略') page.uploadForm.dedup_strategy = 'update'
    if (change === '字段映射') await wrapper.get('textarea').setValue('{"电话":"phone"}')
    await page.doExecute('imp_A')
    expect(jobs.execute).not.toHaveBeenCalled()
    expect(wrapper.get('.upload-form').text()).not.toContain('执行导入')
    expect(page.precheckReport).toBeNull()
  })

  it('旧预检在新文件之后才返回时不替换新报告', async () => {
    const previous = Promise.withResolvers()
    jobs.precheck.mockReturnValueOnce(previous.promise).mockResolvedValueOnce({ ...report, job_id: 'imp_B', file_name: 'b.csv' })
    const pending = page.doPrecheck()
    page.onFileChange(csv('b.csv'))
    await page.doPrecheck()
    previous.resolve(report)
    await pending
    expect(page.currentJobId).toBe('imp_B')
    expect(ElMessage.success).toHaveBeenCalledTimes(1)
    expect(jobs.precheck.mock.calls[1][0].get('file').name).toBe('b.csv')
  })

  it('重新预检失败或响应错配时不保留可执行的旧报告', async () => {
    await page.doPrecheck()
    jobs.precheck.mockRejectedValueOnce(new Error('预检失败'))
    await page.doPrecheck()
    expect(page.currentJobId).toBe('')
    jobs.precheck.mockResolvedValueOnce({ ...report, dedup_strategy: 'update' })
    await page.doPrecheck()
    expect(page.currentJobId).toBe('')
    expect(ElMessage.success).toHaveBeenCalledTimes(1)
  })

  it('只允许与预检一致的有效字段映射，拒绝同一目标的多个来源', async () => {
    page.uploadForm.mapping_json = '{"电话":"phone","手机":"Phone"}'
    await page.doPrecheck()
    expect(jobs.precheck).not.toHaveBeenCalled()
    page.uploadForm.mapping_json = '{" 电话 ":"Phone"}'
    await page.doPrecheck()
    expect(page.currentJobId).toBe('')
    jobs.precheck.mockResolvedValueOnce({ ...report, mapping: { 电话: 'phone' } })
    await page.doPrecheck()
    expect(page.currentJobId).toBe('imp_A')
  })

  it('同一任务执行超时后即使历史列表返回旧预检记录也不可再执行', async () => {
    jobs.list.mockResolvedValue({ list: [{ ...report, status: 'prechecked' }], total: 1 })
    await page.doPrecheck()
    jobs.execute.mockRejectedValueOnce(new Error('timeout'))
    await page.doExecute('imp_A')
    await wrapper.get('.el-table__body .el-button--success').trigger('click')
    expect(jobs.execute).toHaveBeenCalledTimes(1)
    expect(page.reportAlertType).toBe('warning')
    expect(page.reportSummary).toContain('核实')
  })

  it('历史记录明确失败后允许手动重试，更新不计为新增', async () => {
    const failed = { ...history, status: 'failed', dedup_strategy: 'update', failed_rows: 5 }
    jobs.list.mockResolvedValueOnce({ list: [failed], total: 1 })
    await page.load()
    jobs.execute.mockResolvedValueOnce({ ...outcome, job_id: failed.job_id, dedup_strategy: 'update', success_rows: 5, skipped_rows: 0, updated_rows: 4, failed_rows: 0 })
    await wrapper.get('.el-table__body .el-button--success').trigger('click')
    await settle(wrapper)
    expect(jobs.execute).toHaveBeenCalledWith(failed.job_id)
    expect(ElMessage.success).toHaveBeenCalledWith(expect.stringMatching(/新增 1.*更新 4/))
    expect(page.precheckReport).toBeNull()
  })

  it('导入完成只报实际新增和跳过数，部分失败有明确警告，表单不可重交', async () => {
    await page.doPrecheck()
    ElMessage.success.mockClear()
    await page.doExecute('imp_A')
    await page.doExecute('imp_A')
    expect(jobs.execute).toHaveBeenCalledTimes(1)
    expect(wrapper.get('.upload-form').text()).not.toContain('执行导入')
    expect(page.reportAlertType).toBe('warning')
    expect(page.reportSummary).toMatch(/新增 3.*跳过 1.*失败 1/)
    expect(page.reportSummary).not.toContain('有效 0')
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('失败 1'))
  })

  it('全部失败不能提示成功，重复点击只发一次，列表刷新失败单独提示', async () => {
    await page.doPrecheck()
    ElMessage.success.mockClear()
    jobs.list.mockRejectedValueOnce(new Error('offline'))
    jobs.execute.mockResolvedValue({ ...outcome, status: 'failed', failed_rows: 5, success_rows: 0, skipped_rows: 0 })
    await Promise.all([page.doExecute('imp_A'), page.doExecute('imp_A')])
    expect(jobs.execute).toHaveBeenCalledTimes(1)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('失败 5'))
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('列表'))
    expect(page.reportAlertType).toBe('error')
  })

  it('历史任务执行独立于当前文件并在刷新失败时防止重复提交', async () => {
    await page.doPrecheck()
    jobs.list.mockRejectedValueOnce(new Error('offline'))
    jobs.execute.mockResolvedValue({ ...outcome, job_id: history.job_id, success_rows: 5, failed_rows: 0 })
    await wrapper.get('.el-table__body .el-button--success').trigger('click')
    await settle(wrapper)
    expect(jobs.execute).toHaveBeenCalledWith('imp_old')
    expect(page.currentJobId).toBe('imp_A')
    expect(ElMessage.success).toHaveBeenCalledWith(expect.stringContaining('imp_old'))
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('列表'))
    expect(page.rows.every(row => row.status !== 'prechecked')).toBe(true)
  })

  it('执行中切换文件后旧回执不会变成新文件报告', async () => {
    await page.doPrecheck()
    const previous = Promise.withResolvers()
    jobs.execute.mockReturnValueOnce(previous.promise)
    const pending = page.doExecute('imp_A')
    page.onFileChange(csv('b.csv'))
    previous.resolve(outcome)
    await pending
    expect(page.currentJobId).toBe('')
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('imp_A'))
  })

  it.each([null, { ...outcome, job_id: 'imp_other' }, { ...outcome, success_rows: 8 }])('不确定的执行结果不报成功也不原地重发 %j', async result => {
    await page.doPrecheck()
    ElMessage.success.mockClear()
    jobs.execute.mockResolvedValue(result)
    await page.doExecute('imp_A')
    await page.doExecute('imp_A')
    expect(jobs.execute).toHaveBeenCalledTimes(1)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('核实'))
    expect(wrapper.get('.upload-form').text()).not.toContain('执行导入')
  })

  it('列表、详情和错误报告只显示对应任务的最新查询', async () => {
    const oldList = Promise.withResolvers()
    const oldDetail = Promise.withResolvers()
    const oldErrors = Promise.withResolvers()
    jobs.list.mockReturnValueOnce(oldList.promise)
    jobs.get.mockReturnValueOnce(oldDetail.promise).mockResolvedValueOnce(history)
    jobs.errors.mockReturnValueOnce(oldErrors.promise).mockResolvedValueOnce({ job_id: 'imp_old', errors: [{ message: 'B' }] })
    const previous = Promise.all([page.load(), page.loadDetail('imp_A'), page.viewErrors('imp_A')])
    await Promise.all([page.load(), page.loadDetail('imp_old'), page.viewErrors('imp_old')])
    oldList.resolve({ list: [], total: 0 })
    oldDetail.resolve(report)
    oldErrors.resolve({ job_id: 'imp_A', errors: [{ message: 'A' }] })
    await previous
    expect(page.rows[0]?.job_id).toBe('imp_old')
    expect(page.detail.job_id).toBe('imp_old')
    expect(page.currentErrorJobId).toBe('imp_old')
    expect(page.errorRows[0].message).toBe('B')
  })
})
