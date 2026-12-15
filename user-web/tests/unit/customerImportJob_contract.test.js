import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import i18n from '@/i18n'
import ImportJobs from '@/views/customerImportJob/List.vue'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), upload: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

const base = '/api/customer-import-jobs'
const precheck = {
  job_id: 'imp_101', file_name: 'local.csv', entity_type: 'customer', dedup_strategy: 'skip', mapping: {},
  total_rows: 3, valid_rows: 2, invalid_rows: 1, duplicate_rows: 1,
}
const history = { ...precheck, job_id: 'imp_102', file_name: 'history.csv', dedup_strategy: 'update' }
const checkedVersion = '2026-12-14T09:00:00.123456Z'
const runRequest = { action: 'execute', expected_updated_at: checkedVersion }
const outcome = {
  job_id: precheck.job_id, dedup_strategy: 'skip', status: 'completed', total_rows: 3,
  success_rows: 2, skipped_rows: 1, updated_rows: 0, failed_rows: 1,
}

function storedJob(report, status = 'prechecked') {
  return {
    job_id: report.job_id, file_name: report.file_name, entity_type: report.entity_type,
    dedup_strategy: report.dedup_strategy, mapping_json: JSON.stringify(report.mapping),
    precheck_report: JSON.stringify(report), status, total_rows: report.total_rows,
    success_rows: 0, updated_rows: 0, skipped_rows: 0,
    failed_rows: status === 'failed' ? report.total_rows : report.invalid_rows,
    updated_at: checkedVersion,
  }
}

const csv = (content = 'phone\n123\n123\n,', name = 'local.csv') => new File([content], name, { type: 'text/csv' })
const wizardAction = '.upload-form .el-button--success'
const historyAction = '.el-table__body .el-button--success'
const originalLocale = i18n.global.locale.value
let wrapper
let jobs

async function openPage(records = []) {
  jobs = records
  wrapper = mount(ImportJobs, {
    global: {
      plugins: [ElementPlus, i18n],
      stubs: { ElPagination: true, ElSelect: true, ElSteps: true, ElUpload: true, ElTabs: true },
    },
  })
  await settle(wrapper)
  wrapper.vm.onFileChange({ raw: csv() })
}

beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
  http.get.mockImplementation(async path => {
    if (path === base) return { list: jobs, total: jobs.length }
    return jobs.find(job => path === `${base}/${job.job_id}`)
  })
  http.upload.mockResolvedValue(precheck)
  http.post.mockResolvedValue(outcome)
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = originalLocale
  vi.restoreAllMocks()
})

describe('客户导入预检', () => {
  it.each([
    ['未知目标', 'phone,姓名', '{"姓名":"nickname"}'],
    ['来源不存在', 'phone,name', '{"姓名":"name"}'],
    ['遗漏自定义列', 'phone,客户昵称', '{}'],
    ['中文别名与模板列目标冲突', 'phone,姓名,name', '{}'],
    ['内置列改名', 'phone,name', '{"name":"tags"}'],
    ['空列名', 'phone,', '{}'],
    ['重复表头', 'phone," PHONE "', '{}'],
    ['空格归一后表头重复', 'phone,Source Channel,source_channel', '{}'],
    ['来源重名', 'phone,姓名', '{" 姓名 ":"name","姓名":"tags"}'],
    ['重复 JSON 键', 'phone,姓名', '{"姓名":"name","姓名":"tags"}'],
    ['转义后重复 JSON 键', 'phone,Alias', '{"Alias":"tags","\\u0041lias":"name"}'],
    ['重复目标', 'phone,姓名,昵称', '{"姓名":"name","昵称":" Name "}'],
    ['内置列与映射目标冲突', 'phone,手机号', '{"手机号":"phone"}'],
    ['目标类型无效', 'phone,姓名', '{"姓名":4}'],
    ['空来源', 'phone', '{" ":"phone"}'],
    ['缺少身份标识', 'name,tags', '{}'],
  ])('%s时在上传前提示修正', async (_, headers, mapping) => {
    await openPage()
    wrapper.vm.onFileChange({ raw: csv(`${headers}\n123,A`) })
    await wrapper.get('textarea').setValue(mapping)
    await wrapper.vm.doPrecheck()
    expect(http.upload).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledOnce()
  })

  it('读取带 BOM、空行、引号、逗号和转义引号的表头并提交服务端使用的来源键', async () => {
    await openPage()
    const mapping = { mobile_no: 'phone', '客户,"名"': 'name' }
    wrapper.vm.onFileChange({ raw: csv('\uFEFF\r\n "Mobile No","客户,""名"""\r\n123,小李') })
    await wrapper.get('textarea').setValue(JSON.stringify({ ' Mobile No ': ' Phone ', '客户,"名"': 'name' }))
    http.upload.mockResolvedValueOnce({ ...precheck, mapping })
    await wrapper.vm.doPrecheck()
    expect(http.upload).toHaveBeenCalledExactlyOnceWith(`${base}/precheck`, expect.any(FormData))
    const form = http.upload.mock.calls[0][1]
    expect(JSON.parse(form.get('mapping_json'))).toEqual(mapping)
    expect(form.get('file').name).toBe('local.csv')
    expect(wrapper.find(wizardAction).exists()).toBe(true)
  })

  it('拒绝超过服务端读取上限的 CSV', async () => {
    await openPage()
    const file = csv()
    Object.defineProperty(file, 'size', { value: 10 * 1024 * 1024 + 1 })
    wrapper.vm.onFileChange({ raw: file })
    await wrapper.vm.doPrecheck()
    expect(http.upload).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('10 MiB'))
  })

  it.each([
    ['空文件', '', 'local.csv'], ['工作簿', 'phone\n123', 'local.xlsx'], ['伪装成 CSV 的工作簿', 'PK\x03\x04\n123', 'local.csv'],
    ['包含二进制数据', 'phone\n123\0', 'local.csv'], ['解码异常', 'phone\n\uFFFD', 'local.csv'],
  ])('%s不能沿用先前的预检或上传', async (_, contents, name) => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    expect(wrapper.get(wizardAction).element.disabled).toBe(false)
    wrapper.vm.onFileChange({ raw: csv(contents, name) })
    await wrapper.vm.doPrecheck()
    await wrapper.vm.doExecute(precheck.job_id)
    expect(wrapper.find(wizardAction).exists()).toBe(false)
    expect(http.upload).toHaveBeenCalledOnce()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('10 MiB'))
    expect(http.post).not.toHaveBeenCalled()
  })

  it('展示中文表头与自定义字段的解析结果，确认后按实际写入、跳过及无权行统计', async () => {
    const report = {
      ...precheck, denied_rows: 1, mapping: { 客户编号: 'phone' },
      resolved_mapping: { 姓名: 'name', 客户编号: 'phone', 行业: 'industry', 来源账号: 'source_account_id', 负责人: 'owner_user_id', 业务类型: 'business_type', 需求分类: 'requirement_category' },
      errors: [{ row: 4, field: 'source_account_id', message: '无权导入该账号' }],
    }
    await openPage([storedJob(report)])
    wrapper.vm.onFileChange({ raw: csv('姓名,客户编号,行业,来源账号,负责人,业务类型,需求分类\n甲,123,电商,A,7,直销,索样\n乙,123,电商,A,7,直销,索样\n丙,456,电商,B,7,直销,索样') })
    await wrapper.get('textarea').setValue(JSON.stringify(report.mapping))
    http.upload.mockResolvedValueOnce(report)
    await wrapper.vm.doPrecheck()
    expect(http.upload).toHaveBeenCalledExactlyOnceWith(`${base}/precheck`, expect.any(FormData))
    expect(JSON.parse(http.upload.mock.calls[0][1].get('mapping_json'))).toEqual(report.mapping)
    expect(wrapper.get('.el-alert').text()).toMatch(/有效 2.*无效 1.*无权写入 1/)
    expect(wrapper.get('.el-collapse').text()).toContain('姓名 → name')
    expect(wrapper.get('.el-collapse').text()).toContain('客户编号 → phone')
    expect(wrapper.text()).toContain('无权导入该账号')
    http.post.mockResolvedValueOnce({ ...outcome, success_rows: 1, denied_rows: 1, duplicate_rows: 1 })
    await wrapper.get(wizardAction).trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${base}/${report.job_id}/execute`, runRequest)
    expect(wrapper.get('.el-alert').text()).toMatch(/新增 1.*跳过 1.*失败 1.*无权写入 1/)
    expect(wrapper.find(wizardAction).exists()).toBe(false)
  })

  it.each([
    { status: 'pending' }, { status: 'completed' }, { status: null }, { job_id: ' ' },
    { file_name: 'other.csv' }, { dedup_strategy: 'update' }, { entity_type: 'order' },
    { valid_rows: 3 }, { duplicate_rows: 5 }, { mapping: {} }, { mapping: { 号码: 'phone' } },
    { denied_rows: 2 }, { denied_rows: -1 }, { resolved_mapping: { 手机号: 'email' } },
    { resolved_mapping: { 手机号: 'phone', 来源账号: 'source_account_id' } }, { resolved_mapping: null },
    { total_rows: 10001, valid_rows: 10000 },
  ])('预检报告与上传不符时不提供执行入口 %j', async mismatch => {
    await openPage()
    wrapper.vm.onFileChange({ raw: csv('手机号\n123') })
    await wrapper.get('textarea').setValue('{"手机号":"phone"}')
    http.upload.mockResolvedValueOnce({ ...precheck, mapping: { 手机号: 'phone' }, ...mismatch })
    await wrapper.vm.doPrecheck()
    expect(http.upload).toHaveBeenCalledOnce()
    expect(wrapper.find(wizardAction).exists()).toBe(false)
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('全部无效时保留报告且不能执行', async () => {
    await openPage()
    http.upload.mockResolvedValueOnce({ ...precheck, valid_rows: 0, invalid_rows: 3 })
    await wrapper.vm.doPrecheck()
    expect(wrapper.get('.el-alert').text()).toContain('无效 3')
    expect(wrapper.find(wizardAction).exists()).toBe(false)
  })

  it('英文环境使用完整的英文状态和报告', async () => {
    i18n.global.locale.value = 'en'
    await openPage()
    await wrapper.vm.doPrecheck()
    expect(wrapper.get('.el-alert').text()).toMatch(/Job imp_101 Prechecked.*Valid 2/)
  })

  it.each(['同名替换', '移除', '去重策略', '字段映射', '重新预检失败'])('%s后旧报告立即失效', async change => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    expect(wrapper.find(wizardAction).exists()).toBe(true)
    if (change === '同名替换') wrapper.vm.onFileChange({ raw: csv('phone\n999') })
    if (change === '移除') wrapper.vm.onFileRemove()
    if (change === '去重策略') wrapper.vm.uploadForm.dedup_strategy = 'update'
    if (change === '字段映射') await wrapper.get('textarea').setValue('{"号码":"phone"}')
    if (change === '重新预检失败') {
      http.upload.mockRejectedValueOnce(new Error('offline'))
      await wrapper.vm.doPrecheck()
    }
    await wrapper.vm.doExecute(precheck.job_id)
    expect(wrapper.find(wizardAction).exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('预检回执乱序时只显示最近选择的文件', async () => {
    await openPage()
    const previous = Promise.withResolvers()
    http.upload.mockReturnValueOnce(previous.promise).mockResolvedValueOnce(history)
    const pending = wrapper.vm.doPrecheck()
    await settle(wrapper)
    wrapper.vm.onFileChange({ raw: csv('phone\n456', history.file_name) })
    wrapper.vm.uploadForm.dedup_strategy = 'update'
    await wrapper.vm.doPrecheck()
    previous.resolve(precheck)
    await pending
    expect(wrapper.get('.el-alert').text()).toContain(history.job_id)
    expect(ElMessage.success).toHaveBeenCalledOnce()
  })

  it('读文件时切换同名文件不发旧上传请求', async () => {
    await openPage()
    const reading = Promise.withResolvers()
    const file = csv()
    vi.spyOn(file, 'text').mockReturnValueOnce(reading.promise)
    wrapper.vm.onFileChange({ raw: file })
    const pending = wrapper.vm.doPrecheck()
    wrapper.vm.onFileChange({ raw: csv('phone\n999') })
    reading.resolve('phone\n123')
    await pending
    expect(http.upload).not.toHaveBeenCalled()
    expect(wrapper.find(wizardAction).exists()).toBe(false)
  })
})

describe('当前预检执行确认', () => {
  it('预检和当前列表都未提供版本时不得执行', async () => {
    await openPage()
    await wrapper.vm.doPrecheck()
    http.get.mockResolvedValueOnce(storedJob(precheck))
    await wrapper.vm.doExecute(precheck.job_id)
    expect(ElMessageBox.confirm).not.toHaveBeenCalled()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('预检版本与详情的时区不同但时刻相同可以执行', async () => {
    await openPage()
    http.upload.mockResolvedValueOnce({ ...precheck, updated_at: '2026-12-14T17:00:00.123456+08:00' })
    await wrapper.vm.doPrecheck()
    http.get.mockResolvedValueOnce(storedJob(precheck))
    await wrapper.vm.doExecute(precheck.job_id)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${base}/${precheck.job_id}/execute`, runRequest)
  })

  it('当前任务确认后版本已变，即使预检内容相同也不执行', async () => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    http.get.mockResolvedValueOnce({ ...storedJob(precheck), updated_at: '2026-12-14T09:00:00.123457Z' })
    await wrapper.vm.doExecute(precheck.job_id)
    expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.find(wizardAction).exists()).toBe(false)
  })

  it('任务不在当前页时按预检返回的版本核对详情', async () => {
    await openPage([])
    http.upload.mockResolvedValueOnce({ ...precheck, updated_at: checkedVersion })
    await wrapper.vm.doPrecheck()
    http.get.mockResolvedValueOnce({ ...storedJob(precheck), updated_at: '2026-12-14T09:00:00.123457Z' })
    await wrapper.vm.doExecute(precheck.job_id)
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.find(wizardAction).exists()).toBe(false)
  })

  it.each([{ denied_rows: 0 }, { resolved_mapping: { email: 'email' } }])('确认后预检权限或解析列变化时禁止执行 %j', async change => {
    const report = { ...precheck, denied_rows: 1, resolved_mapping: { phone: 'phone' } }
    await openPage([storedJob(report)])
    http.upload.mockResolvedValueOnce(report)
    await wrapper.vm.doPrecheck()
    http.get.mockResolvedValueOnce(storedJob({ ...report, ...change }))
    await wrapper.vm.doExecute(report.job_id)
    expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('已变化'))
    expect(wrapper.find(wizardAction).exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('连续点击只显示一个当前任务确认框，明确确认后才核实并提交一次', async () => {
    ElMessageBox.confirm.mockRestore()
    const report = { ...precheck, dedup_strategy: 'update' }
    await openPage([storedJob(report)])
    wrapper.vm.uploadForm.dedup_strategy = 'update'
    http.upload.mockResolvedValueOnce(report)
    http.post.mockResolvedValueOnce({ ...outcome, dedup_strategy: 'update', skipped_rows: 0, updated_rows: 1 })
    await wrapper.vm.doPrecheck()
    const action = wrapper.get(wizardAction)
    try {
      await action.trigger('click')
      await action.trigger('click')
      await settleBody()
      expect(http.post).not.toHaveBeenCalled()
      expect(http.get).not.toHaveBeenCalledWith(`${base}/${report.job_id}`)
      expect(document.body.querySelectorAll('.el-message-box')).toHaveLength(1)
      const dialog = document.body.querySelector('.el-message-box')
      expect(dialog.textContent).toMatch(/确认执行当前导入任务.*imp_101.*local\.csv.*3.*update.*覆盖/)
      expect(action.element.disabled).toBe(true)
      dialog.querySelector('.el-message-box__btns .el-button--primary').click()
      await settle(wrapper)
      expect(http.get).toHaveBeenCalledWith(`${base}/${report.job_id}`)
      expect(http.post).toHaveBeenCalledExactlyOnceWith(`${base}/${report.job_id}/execute`, runRequest)
    } finally {
      ElMessageBox.close()
      await settleBody()
    }
  })

  it.each(['cancel', 'close'])('确认框 %s 后不核实也不执行，再次点击须重新确认', async reason => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    ElMessageBox.confirm.mockRejectedValueOnce(reason)
    await wrapper.get(wizardAction).trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(http.get).not.toHaveBeenCalledWith(`${base}/${precheck.job_id}`)
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(wrapper.get(wizardAction).element.disabled).toBe(false)
    await wrapper.get(wizardAction).trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm).toHaveBeenCalledTimes(2)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${base}/${precheck.job_id}/execute`, runRequest)
  })

  it.each(['同名替换', '映射修改后还原', '更换去重策略', '离开页面'])('等待确认时%s，迟到的确认不能执行', async change => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    const confirmation = Promise.withResolvers()
    ElMessageBox.confirm.mockReturnValueOnce(confirmation.promise)
    await wrapper.get(wizardAction).trigger('click')
    if (change === '同名替换') wrapper.vm.onFileChange({ raw: csv('phone\n999') })
    if (change === '映射修改后还原') {
      await wrapper.get('textarea').setValue('{"phone":"phone"}')
      await wrapper.get('textarea').setValue('{}')
    }
    if (change === '更换去重策略') wrapper.vm.uploadForm.dedup_strategy = 'error'
    if (change === '离开页面') wrapper.unmount()
    confirmation.resolve('confirm')
    await settleBody()
    expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
    expect(http.get).not.toHaveBeenCalledWith(`${base}/${precheck.job_id}`)
    expect(http.post).not.toHaveBeenCalled()
  })

  it.each(['移除文件', '修改映射'])('已确认并读取任务详情期间%s，不提交旧预检', async change => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    const detail = Promise.withResolvers()
    http.get.mockReturnValueOnce(detail.promise)
    await wrapper.get(wizardAction).trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
    expect(http.get).toHaveBeenCalledWith(`${base}/${precheck.job_id}`)
    if (change === '移除文件') wrapper.vm.onFileRemove()
    else await wrapper.get('textarea').setValue('{"phone":"phone"}')
    detail.resolve(storedJob(precheck))
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.find(wizardAction).exists()).toBe(false)
  })
})

describe('客户导入执行与历史记录', () => {
  it.each([undefined, '', 'invalid', '0001-01-01T00:00:00Z'])('任务版本无效时禁止执行与重试 %s', async version => {
    await openPage([{ ...storedJob(history, 'failed'), updated_at: version }])
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
    await wrapper.vm.doPrecheck()
    http.get.mockResolvedValueOnce({ ...storedJob(precheck), updated_at: version })
    await wrapper.vm.doExecute(precheck.job_id)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('失败任务在确认期间进入新一轮失败时须重新确认', async () => {
    const failed = storedJob(history, 'failed')
    await openPage([failed])
    http.get.mockResolvedValueOnce({ ...failed, updated_at: '2026-12-14T09:00:00.123457Z' })
    await wrapper.get(historyAction).trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
    expect(http.post).not.toHaveBeenCalled()
  })

  it.each(['pending', 'running', 'completed', 'unknown', '', null])('状态 %s 不可执行', async status => {
    await openPage([storedJob(history, status)])
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
  })

  it.each(['prechecked', 'failed'])('历史 %s 需确认文件、策略与任务，取消不会提交', async status => {
    await openPage([storedJob(history, status)])
    ElMessageBox.confirm.mockRejectedValueOnce('cancel')
    const action = wrapper.get(historyAction)
    expect(action.text()).toBe(status === 'failed' ? '重试' : '执行')
    await action.trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
    expect(ElMessageBox.confirm.mock.calls[0][0]).toMatch(/imp_102.*history.csv.*update/)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(action.element.disabled).toBe(false)
  })

  it('确认期间刷新列表后不执行旧行', async () => {
    const confirmation = Promise.withResolvers()
    ElMessageBox.confirm.mockReturnValueOnce(confirmation.promise)
    await openPage([storedJob(history)])
    await wrapper.get(historyAction).trigger('click')
    await wrapper.get(historyAction).trigger('click')
    jobs = [storedJob(history, 'completed')]
    await wrapper.vm.load()
    confirmation.resolve('confirm')
    await settle(wrapper)
    expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('历史执行确认后按所选任务提交一次', async () => {
    await openPage([storedJob(history)])
    http.post.mockResolvedValueOnce({ ...outcome, job_id: history.job_id, dedup_strategy: 'update', skipped_rows: 0 })
    await wrapper.get(historyAction).trigger('click')
    await settle(wrapper)
    expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
    expect(ElMessageBox.confirm.mock.calls[0][0]).toContain('覆盖')
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${base}/${history.job_id}/execute`, runRequest)
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
    expect(wrapper.find('.el-alert').exists()).toBe(false)
  })

  it('同一任务的列表记录与刚返回的预检映射不符时禁用两个入口', async () => {
    await openPage([storedJob({ ...precheck, mapping: { 联系方式: 'phone' } })])
    await wrapper.vm.doPrecheck()
    expect(wrapper.find(wizardAction).exists()).toBe(false)
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
    expect(ElMessage.warning).toHaveBeenCalled()
  })

  it('列表中的任务 ID 重复时不能执行其中任一条', async () => {
    await openPage([storedJob(history), storedJob({ ...history, file_name: 'other.csv' })])
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
  })

  it.each([{ status: 'running' }, { job_id: 'imp_999' }, { mapping_json: '{"号码":"phone"}' }, { precheck_report: '' }])('确认后服务端任务已变化则停止 %j', async change => {
    await openPage([storedJob(history)])
    http.get.mockResolvedValueOnce({ ...storedJob(history), ...change })
    await wrapper.get(historyAction).trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith(`${base}/${history.job_id}`)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalled()
  })

  it('失败任务确认后只重试该任务，跳过和更新不计入新增，保留向导预检', async () => {
    await openPage([storedJob(history, 'failed')])
    await wrapper.vm.doPrecheck()
    http.post.mockResolvedValueOnce({ ...outcome, job_id: history.job_id, dedup_strategy: 'update', success_rows: 3, failed_rows: 0, updated_rows: 2, skipped_rows: 0 })
    await wrapper.get(historyAction).trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${base}/${history.job_id}/execute`, { action: 'retry', expected_updated_at: checkedVersion })
    expect(wrapper.get('.el-alert').text()).toContain(precheck.job_id)
    expect(ElMessage.success).toHaveBeenCalledWith(expect.stringMatching(/imp_102.*新增 1.*更新 2/))
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
  })

  it('预检响应无状态也可执行一次，部分失败警告且旧列表不能恢复执行入口', async () => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    ElMessage.success.mockClear()
    await Promise.all([wrapper.vm.doExecute(precheck.job_id), wrapper.vm.doExecute(precheck.job_id)])
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${base}/${precheck.job_id}/execute`, runRequest)
    expect(wrapper.find(wizardAction).exists()).toBe(false)
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(wrapper.get('.el-alert').text()).toMatch(/新增 1.*跳过 1.*失败 1/)
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('失败 1'))
  })

  it('全部失败时即使任务刷新失败也保留真实结果，不提示成功', async () => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    ElMessage.success.mockClear()
    http.post.mockImplementationOnce(async () => {
      http.get.mockRejectedValueOnce(new Error('offline'))
      return { ...outcome, status: 'failed', success_rows: 0, failed_rows: 3, skipped_rows: 0 }
    })
    await wrapper.vm.doExecute(precheck.job_id)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('失败 3'))
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('列表'))
    expect(wrapper.get('.el-alert').text()).toContain('失败 3')
    expect(wrapper.find(historyAction).exists()).toBe(false)
  })

  it.each([null, { ...outcome, job_id: 'imp_999' }, { ...outcome, success_rows: 4 }, { ...outcome, status: 'failed' },
    { ...outcome, denied_rows: 1 }, { ...outcome, success_rows: 1, denied_rows: 2 }])('回执无法核实时两处均禁止重发 %j', async result => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    http.post.mockResolvedValueOnce(result)
    await wrapper.vm.doExecute(precheck.job_id)
    await wrapper.vm.doExecute(precheck.job_id)
    expect(http.post).toHaveBeenCalledOnce()
    expect(wrapper.get('.el-alert').text()).toContain('核实')
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
  })

  it('重试超时后旧失败记录不可重试，更新时间推进并确认失败后恢复', async () => {
    const failed = storedJob(history, 'failed')
    await openPage([failed])
    http.post.mockRejectedValueOnce(new Error('timeout'))
    await wrapper.get(historyAction).trigger('click')
    await settle(wrapper)
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
    expect(wrapper.get('.el-table__body').text()).toContain('核实')
    jobs = [{ ...failed, updated_at: '2026-12-14T09:00:00.123455Z' }]
    await wrapper.vm.load()
    expect(wrapper.get(historyAction).element.disabled).toBe(true)
    jobs = [{ ...failed, updated_at: '2026-12-14T09:00:00.123457Z' }]
    await wrapper.vm.load()
    expect(wrapper.get(historyAction).element.disabled).toBe(false)
  })

  it('旧文件执行回执不会成为新文件的报告', async () => {
    await openPage([storedJob(precheck)])
    await wrapper.vm.doPrecheck()
    const execution = Promise.withResolvers()
    http.post.mockReturnValueOnce(execution.promise)
    const pending = wrapper.vm.doExecute(precheck.job_id)
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledOnce()
    wrapper.vm.onFileChange({ raw: csv('phone\n456', 'next.csv') })
    execution.resolve(outcome)
    await pending
    expect(wrapper.find('.el-alert').exists()).toBe(false)
    expect(wrapper.find(wizardAction).exists()).toBe(false)
  })

  it('列表、详情与错误报告只展示最近一次请求的对应任务', async () => {
    await openPage([storedJob(history)])
    const list = Promise.withResolvers()
    const detail = Promise.withResolvers()
    const errors = Promise.withResolvers()
    http.get.mockReturnValueOnce(list.promise).mockReturnValueOnce(detail.promise).mockReturnValueOnce(errors.promise)
    const previous = Promise.all([wrapper.vm.load(), wrapper.vm.loadDetail('imp_101'), wrapper.vm.viewErrors('imp_101')])
    await wrapper.vm.load()
    await wrapper.vm.loadDetail('imp_102')
    http.get.mockResolvedValueOnce({ job_id: 'imp_102', errors: [{ message: '新报告' }] })
    await wrapper.vm.viewErrors('imp_102')
    list.resolve({ list: [], total: 0 })
    detail.resolve(storedJob(precheck))
    errors.resolve({ job_id: 'imp_101', errors: [{ message: '旧报告' }] })
    await previous
    await settle(wrapper)
    expect(wrapper.get('.el-table__body').text()).toContain('history.csv')
    expect(wrapper.text()).toContain('新报告')
    expect(wrapper.text()).not.toContain('local.csv')
    expect(wrapper.text()).not.toContain('旧报告')
  })
})
