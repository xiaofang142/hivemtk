import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import { createI18n } from 'vue-i18n'
import ExternalImport from '@/views/KnowledgeWorkspace/ExternalImport.vue'
import knowledgeJourney from '@/i18n/locales/knowledgeJourney.zh.json'
import { knowledgeMerchantAPI } from '@/api/knowledgeMerchant'
import { settle } from './settle-helper'

vi.mock('@/api/knowledgeMerchant', () => ({
  knowledgeMerchantAPI: { listExternalJobs: vi.fn(), externalImport: vi.fn() }
}))
vi.mock('@/api/ragProductConfig', () => ({
  ragProductConfigAPI: { listProducts: async () => [{ id: 'kb-1', name: '售后库' }, { id: 'kb-2', name: '售后库' }] }
}))

const currentUser = reactive({ tenant_id: 41, id: 7 })
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ userInfo: currentUser }) }))

let wrapper
let confirmWrite
beforeEach(() => {
  Object.assign(currentUser, { tenant_id: 41, id: 7 })
  knowledgeMerchantAPI.listExternalJobs.mockReset().mockResolvedValue({ items: [] })
  knowledgeMerchantAPI.externalImport.mockReset()
  confirmWrite = vi.spyOn(ElMessageBox, 'confirm').mockRejectedValue('cancel')
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
})
afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  ElMessage.closeAll()
  sessionStorage.removeItem('knowledge_merchant_token')
  sessionStorage.removeItem('knowledge_merchant_token:41:7')
  sessionStorage.removeItem('knowledge_merchant_token:41:8')
  sessionStorage.removeItem('knowledge_merchant_token:single:7')
  sessionStorage.removeItem('knowledge-import:41:7')
  sessionStorage.removeItem('knowledge-import:single:7')
  sessionStorage.removeItem('knowledge-import:41:8')
})

async function openImport() {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { knowledgeJourney } }, missingWarn: false, fallbackWarn: false })
  wrapper = mount(ExternalImport, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

async function setDestination() {
  await wrapper.getComponent({ name: 'ElSelect' }).setValue('kb-2')
  await wrapper.get('input[type="password"]').setValue('test-write-token')
}

async function previewJSON(text) {
  await wrapper.get('textarea').setValue(text)
  expect(wrapper.find('.import-preview-button').exists()).toBe(true)
  await wrapper.get('.import-preview-button').trigger('click')
  await settle(wrapper)
}

async function requestImport() {
  await wrapper.get('.import-write-button').trigger('click')
  await settle(wrapper)
}

it('只在能填写文档数据的通用 JSON 模式提供载入模板', async () => {
  await openImport()
  const templateButton = () => wrapper.findAll('button').find(button => button.text() === '载入模板')
  await templateButton().trigger('click')
  expect(JSON.parse(wrapper.get('textarea').element.value).map(item => item.title)).toEqual(['退款流程', '保修政策'])
  await wrapper.get('input[value="feishu"]').setValue()
  expect(wrapper.text()).toContain('飞书 DocID')
  expect(templateButton()).toBeUndefined()
  await wrapper.get('input[value="notion"]').setValue()
  expect(wrapper.text()).toContain('Notion PageID')
  expect(templateButton()).toBeUndefined()
  await wrapper.get('input[value="custom"]').setValue()
  expect(templateButton()).toBeDefined()
  expect(wrapper.get('textarea').element.value).toBe('')
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it('未填凭据也能本地预览，编辑后旧预览失效，预览不加载任务或写入', async () => {
  await openImport()
  expect(wrapper.text()).not.toContain('导入测试')
  expect(wrapper.text()).toContain('同步和后台导入都会写入')
  await previewJSON('[{"content":"缺省标题的正文"},{"title":"操作指南","content":"第二条"}]')
  const preview = wrapper.get('.import-preview').text()
  expect(preview).toContain('2 条')
  expect(preview).toContain('缺省标题的正文')
  expect(preview).toContain('自动生成标题')
  expect(preview).toContain('操作指南')
  expect(wrapper.get('.import-write-button').element.disabled).toBe(true)
  await setDestination()
  expect(wrapper.get('.import-write-button').element.disabled).toBe(false)
  await wrapper.get('textarea').setValue('[{"content":"已改"}]')
  expect(wrapper.find('.import-preview').exists()).toBe(false)
  expect(wrapper.get('.import-write-button').element.disabled).toBe(true)
  expect(knowledgeMerchantAPI.listExternalJobs).toHaveBeenCalledTimes(1)
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it.each([
  ['{', 'JSON 语法错误'], ['{}', '非空数组'], ['[]', '非空数组'],
  ['[{"content":"正常"},null]', '第 2 行必须是对象'],
  ['[{"content":"正常"},[]]', '第 2 行必须是对象'],
  ['[{"content":"正常"},{}]', '第 2 行 content'],
  ['[{"content":false}]', '第 1 行 content'],
  ['[{"content":"  \\n "}]', '第 1 行 content'],
  ['[{"content":"正文","title":1}]', '第 1 行 title'],
  ['[{"content":"正文","category":{}}]', '第 1 行 category'],
  ['[{"content":"正文","source":123}]', '第 1 行 source'],
  ['[{"content":"正文","tags":"退款"}]', '第 1 行 tags'],
  ['[{"content":"正文","tags":["退款",1]}]', '第 1 行 tags']
])('本地拒绝 %s，阻止整批写入', async (text, reason) => {
  await openImport()
  await previewJSON(text)
  expect(wrapper.text()).toContain(reason)
  expect(wrapper.find('.import-preview').exists()).toBe(false)
  expect(wrapper.get('.import-write-button').element.disabled).toBe(true)
  expect(confirmWrite).not.toHaveBeenCalled()
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it('确认框明确目标名称和编号、条数和模式，取消保留草稿且不写入', async () => {
  await openImport()
  await previewJSON('[{"content":"待确认正文"}]')
  await setDestination()
  await requestImport()
  const [message, title, options] = confirmWrite.mock.calls[0]
  expect(title).toContain('写入')
  expect(message).toContain('售后库')
  expect(message).toContain('kb-2')
  expect(message).toContain('1 条')
  expect(message).toContain('通用 JSON')
  expect(message).toContain('后台')
  expect(message).not.toContain('test-write-token')
  expect(message).not.toContain('待确认正文')
  expect(options.confirmButtonText).toContain('写入')
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
  expect(wrapper.get('textarea').element.value).toContain('待确认正文')
  expect(wrapper.get('.import-preview').text()).toContain('待确认正文')
})

it.each([['feishu', '飞书', 'feishu_doc_id'], ['notion', 'Notion', 'notion_page_id']])(
  '%s 只核对来源和 ID，确认后仅带对应参数提交，后台受理不宣称写入成功', async (source, label, field) => {
    await openImport()
    expect(wrapper.get('input[value="dingtalk"]').element.disabled).toBe(true)
    await wrapper.get(`input[value="${source}"]`).setValue()
    expect(wrapper.text()).toContain('核对来源和 ID')
    const input = wrapper.get('.import-document-id input')
    await input.setValue('  ')
    expect(wrapper.get('.import-preview-button').element.disabled).toBe(true)
    await input.setValue('  doc-123  ')
    await wrapper.get('.import-preview-button').trigger('click')
    const preview = wrapper.get('.import-preview').text()
    expect(preview).toContain(label)
    expect(preview).toContain('doc-123')
    expect(preview).toContain('条数待解析')
    expect(preview).toContain('尚未读取正文')
    expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
    await setDestination()
    confirmWrite.mockResolvedValue('confirm')
    knowledgeMerchantAPI.externalImport.mockResolvedValue({ job_no: 'EXT-2', status: 'pending', async: true, total: 1, accepted: 0, failed_items: 0 })
    await requestImport()
    expect(confirmWrite.mock.calls[0][0]).toContain('doc-123')
    expect(confirmWrite.mock.calls[0][0]).toContain('条数待解析')
    expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
    expect(knowledgeMerchantAPI.externalImport.mock.calls[0][0]).toEqual({
      source, product_id: 'kb-2', sync: false, [field]: 'doc-123', request_id: expect.any(String)
    })
    expect(knowledgeMerchantAPI.externalImport.mock.calls[0][0].request_id).toMatch(/^[0-9a-f-]{36}$/)
    expect(knowledgeMerchantAPI.externalImport.mock.calls[0][1]).toBe('test-write-token')
    const result = wrapper.get('.import-result').text()
    expect(result).toContain('后台已受理')
    expect(result).toContain('EXT-2')
    expect(result).not.toContain('写入成功')
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(knowledgeMerchantAPI.listExternalJobs).toHaveBeenCalledTimes(2)
  }
)

it.each([
  [1, 1, '部分失败'], [0, 2, '全部失败'], [2, 0, '写入成功']
])('同步 completed 按实际写入 %i 条、失败 %i 条展示结果', async (accepted, failed, status) => {
  await openImport()
  const items = [{ content: '第一条' }, { title: '指南', content: '正文', category: '售后', tags: ['退款'] }]
  await previewJSON(JSON.stringify(items))
  await setDestination()
  await wrapper.get('input[type="checkbox"]').setValue(true)
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockResolvedValue({
    job_no: 'EXT-3', status: 'completed', async: false, total: 2, accepted, rejected: failed, failed_items: failed,
    errors: failed ? ['第 2 项: 内部错误'] : [], document_ids: [42, 43].slice(0, accepted)
  })
  await requestImport()
  expect(confirmWrite.mock.calls[0][0]).toContain('同步')
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
  expect(knowledgeMerchantAPI.externalImport.mock.calls[0][0]).toEqual({
    source: 'custom', product_id: 'kb-2', sync: true, items, request_id: expect.any(String)
  })
  expect(knowledgeMerchantAPI.externalImport.mock.calls[0][1]).toBe('test-write-token')
  const result = wrapper.get('.import-result').text()
  expect(result).toContain('售后库')
  expect(result).toContain('kb-2')
  expect(result).toContain(status)
  expect(result).toContain(`已写入 ${accepted} 条，失败 ${failed} 条`)
  if (accepted) expect(result).toContain('#42')
  if (failed) expect(result).toContain('第 2 项')
  expect(ElMessage.success).toHaveBeenCalledTimes(failed ? 0 : 1)
  expect(wrapper.get('.import-write-button').element.disabled).toBe(true)
})

it.each([
  ['partial', '部分失败', 'warning'],
  ['interrupted', '执行中断', 'danger']
])('同步 %s 结果可见且不会被当作成功', async (status, label, type) => {
  await openImport()
  await previewJSON('[{"content":"第一条"}]')
  await setDestination()
  await wrapper.get('input[type="checkbox"]').setValue(true)
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockResolvedValue({
    job_no: `EXT-${status}`, status, async: false, total: 1, accepted: status === 'partial' ? 1 : 0, rejected: status === 'partial' ? 1 : 1, failed_items: 1
  })
  await requestImport()
  expect(wrapper.get('.import-result').text()).toContain(label)
  expect(wrapper.get('.import-result .el-tag').classes()).toContain(`el-tag--${type}`)
  expect(ElMessage.success).not.toHaveBeenCalled()
})

it('历史后台任务以实际失败条数纠正 completed 状态', async () => {
  knowledgeMerchantAPI.listExternalJobs.mockResolvedValue({ items: [
    { job_no: 'EXT-a', status: 'completed', total_items: 2, done_items: 1, failed_items: 1 },
    { job_no: 'EXT-b', status: 'completed', total_items: 2, done_items: 0, failed_items: 2 }
  ] })
  await openImport()
  expect(wrapper.get('.el-table').text()).toContain('部分失败')
  expect(wrapper.get('.el-table').text()).toContain('全部失败')
})

it('写入结果未知后即使重新编辑也阻止本页再次提交', async () => {
  await openImport()
  await previewJSON('[{"content":"待核对正文"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockRejectedValue(new Error('private server detail'))

  await requestImport()

  expect(wrapper.get('.import-write-outcome-unknown').text()).toContain('避免重复提交')
  expect(wrapper.get('.import-write-outcome-unknown').text()).not.toContain('private server detail')
  await previewJSON('[{"content":"修改后的正文"}]')
  expect(wrapper.get('.import-write-button').element.disabled).toBe(true)
  await requestImport()
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
})

it.each([true, false])('刷新后按请求号找回原任务，不重复写入 (sync=%s)', async sync => {
  await openImport()
  await previewJSON('[{"content":"不能保存的正文"}]')
  await setDestination()
  if (sync) await wrapper.get('input[type="checkbox"]').setValue(true)
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockRejectedValueOnce(new Error('lost response'))
  await requestImport()
  const { request_id } = knowledgeMerchantAPI.externalImport.mock.calls[0][0]
  const pending = sessionStorage.getItem('knowledge-import:41:7')
  expect(pending).toContain(request_id)
  expect(pending).not.toContain('不能保存的正文')
  expect(pending).not.toContain('test-write-token')
  wrapper.unmount()
  knowledgeMerchantAPI.listExternalJobs.mockImplementation(async params => ({ items: params.request_id === request_id ? [{
    request_id, job_no: 'EXT-ORIGINAL', product_id: 'kb-2', source: 'custom', status: 'completed', async: !sync, total_items: 1, done_items: 1, failed_items: 0
  }] : [] }))
  await openImport()
  expect(knowledgeMerchantAPI.listExternalJobs).toHaveBeenCalledWith(expect.objectContaining({ request_id }))
  const result = wrapper.get('.import-result').text()
  expect(result).toContain('EXT-ORIGINAL')
  expect(result).toContain('已写入 1 条，失败 0 条')
  expect(result).toContain(sync ? '同步写入' : '后台写入')
  expect(wrapper.find('.import-write-outcome-unknown').exists()).toBe(false)
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBeNull()
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
})

it.each(['pending', 'running'])('同步导入仍为 %s 时保留请求号，查到终态后才允许新提交', async status => {
  const job = {
    request_id: 'unresolved-sync', job_no: 'EXT-SYNC', product_id: 'kb-2', source: 'custom', status,
    async: false, total_items: 1, done_items: 0, failed_items: 0
  }
  sessionStorage.setItem('knowledge-import:41:7', job.request_id)
  knowledgeMerchantAPI.listExternalJobs.mockImplementation(async params => ({ items: params.request_id === job.request_id ? [{ ...job }] : [] }))
  await openImport()
  expect(wrapper.get('.import-result').text()).toContain('EXT-SYNC')
  expect(wrapper.get('.import-result').text()).toContain('状态待核对')
  expect(wrapper.get('.import-write-outcome-unknown').text()).toContain(job.request_id)
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBe(job.request_id)
  await previewJSON('[{"content":"同步任务仍未确认"}]')
  await setDestination()
  expect(wrapper.get('.import-write-button').element.disabled).toBe(true)
  job.status = 'completed'
  job.done_items = 1
  await wrapper.findAll('button').find(button => button.text() === '刷新').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.import-result').text()).toContain('已写入 1 条，失败 0 条')
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBeNull()
  expect(wrapper.find('.import-write-outcome-unknown').exists()).toBe(false)
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it('同步提交只收到待处理回执时不按后台受理解除保护', async () => {
  await openImport()
  await previewJSON('[{"content":"同步提交"}]')
  await setDestination()
  await wrapper.get('input[type="checkbox"]').setValue(true)
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockImplementationOnce(async ({ request_id }) => ({ request_id, job_no: 'EXT-SYNC', status: 'pending', async: false }))
  await requestImport()
  const { request_id } = knowledgeMerchantAPI.externalImport.mock.calls[0][0]
  expect(wrapper.get('.import-result').text()).toContain('状态待核对')
  expect(wrapper.get('.import-write-outcome-unknown').text()).toContain(request_id)
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBe(request_id)
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
})

it('不接受其他请求的结果，刷新时隔离租户和账号，查不到回执时保持保护', async () => {
  await openImport()
  await previewJSON('[{"content":"待核对"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockResolvedValueOnce({ request_id: 'other', job_no: 'EXT-WRONG', status: 'completed', accepted: 1, failed_items: 0 })
  await requestImport()
  const { request_id } = knowledgeMerchantAPI.externalImport.mock.calls[0][0]
  expect(ElMessage.success).not.toHaveBeenCalled()
  expect(wrapper.get('.import-write-outcome-unknown').text()).toContain(request_id)
  wrapper.unmount()
  currentUser.tenant_id = 42
  await openImport()
  expect(wrapper.text()).not.toContain(request_id)
  wrapper.unmount()
  Object.assign(currentUser, { tenant_id: 41, id: 8 })
  await openImport()
  expect(wrapper.text()).not.toContain(request_id)
  expect(knowledgeMerchantAPI.listExternalJobs).not.toHaveBeenCalledWith(expect.objectContaining({ request_id }))
  wrapper.unmount()
  currentUser.id = 7
  knowledgeMerchantAPI.listExternalJobs.mockResolvedValue({ items: [{ request_id: 'other', job_no: 'EXT-WRONG', status: 'completed', done_items: 1, failed_items: 0 }] })
  await openImport()
  expect(wrapper.get('.import-write-outcome-unknown').text()).toContain(request_id)
  await previewJSON('[{"content":"修改后的内容"}]')
  await setDestination()
  expect(wrapper.get('.import-write-button').element.disabled).toBe(true)
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
})

it.each([
  [400, 'INVALID_PARAM_1001'],
  [401, 'UNAUTHORIZED_2001'],
  [403, 'FORBIDDEN_2002']
])('明确拒绝导入 (%i) 后允许更正，不重发请求', async (status, code) => {
  await openImport()
  await previewJSON('[{"content":"等待更正"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockRejectedValueOnce({ response: { status, data: { code } } })
  await requestImport()
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBeNull()
  expect(wrapper.find('.import-write-outcome-unknown').exists()).toBe(false)
  expect(wrapper.get('textarea').element.value).toContain('等待更正')
  expect(wrapper.get('.import-write-button').element.disabled).toBe(false)
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
})

it('单租户登录没有租户编号时仍按账号保留待核对请求', async () => {
  currentUser.tenant_id = ''
  await openImport()
  await previewJSON('[{"content":"单租户内容"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockRejectedValueOnce({ response: { status: 504 } })
  await requestImport()
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
  const { request_id } = knowledgeMerchantAPI.externalImport.mock.calls[0][0]
  expect(sessionStorage.getItem('knowledge-import:single:7')).toBe(request_id)
  wrapper.unmount()
  await openImport()
  expect(wrapper.get('.import-write-outcome-unknown').text()).toContain(request_id)
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
})

it('账号切换后忽略此前发出的历史列表和回执查询结果', async () => {
  const oldHistory = Promise.withResolvers()
  const oldReceipt = Promise.withResolvers()
  sessionStorage.setItem('knowledge-import:41:7', 'old-request')
  knowledgeMerchantAPI.listExternalJobs.mockImplementationOnce(() => oldHistory.promise)
  await openImport()
  currentUser.id = 8
  await settle(wrapper)
  oldHistory.resolve({ items: [{ job_no: 'OLD-HISTORY', status: 'running' }] })
  await settle(wrapper)
  expect(wrapper.text()).not.toContain('OLD-HISTORY')
  expect(wrapper.text()).not.toContain('old-request')
  knowledgeMerchantAPI.listExternalJobs.mockImplementation(async params => params.request_id ? oldReceipt.promise : { items: [] })
  currentUser.id = 7
  await settle(wrapper)
  expect(knowledgeMerchantAPI.listExternalJobs).toHaveBeenCalledWith(expect.objectContaining({ request_id: 'old-request' }))
  currentUser.id = 8
  await settle(wrapper)
  oldReceipt.resolve({ items: [{ request_id: 'old-request', job_no: 'OLD-RECEIPT', status: 'completed', done_items: 1, failed_items: 0 }] })
  await settle(wrapper)
  expect(wrapper.text()).not.toContain('OLD-RECEIPT')
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBe('old-request')
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it('网关返回不匹配的错误码时保留请求号，手动刷新只查原任务', async () => {
  await openImport()
  await previewJSON('[{"content":"待核对"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  knowledgeMerchantAPI.externalImport.mockRejectedValueOnce({ response: { status: 400, data: { code: 9999 } } })
  await requestImport()
  const { request_id } = knowledgeMerchantAPI.externalImport.mock.calls[0][0]
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBe(request_id)
  knowledgeMerchantAPI.listExternalJobs.mockImplementation(async params => ({ items: params.request_id === request_id ? [{
    request_id, job_no: 'EXT-MANUAL', product_id: 'kb-2', source: 'custom', status: 'interrupted', async: true, total_items: 2, done_items: 1, failed_items: 0
  }] : [] }))
  const refresh = wrapper.findAll('button').find(button => button.text() === '刷新')
  await refresh.trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.import-result').text()).toContain('EXT-MANUAL')
  expect(wrapper.get('.import-result').text()).toContain('执行中断')
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBeNull()
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
})

it('只恢复同租户同账号输入的凭据，不采用归属不明的旧值', async () => {
  sessionStorage.setItem('knowledge_merchant_token', 'legacy-placeholder')
  await openImport()
  const token = () => wrapper.get('input[type="password"]').element.value
  expect(token()).toBe('')
  await setDestination()
  wrapper.unmount()
  await openImport()
  expect(token()).toBe('test-write-token')
  currentUser.tenant_id = 42
  await settle(wrapper)
  expect(token()).toBe('')
  Object.assign(currentUser, { tenant_id: 41, id: 8 })
  await settle(wrapper)
  expect(token()).toBe('')
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it('切换账号后原提交不能锁住新账号或覆盖新结果', async () => {
  const oldWrite = Promise.withResolvers()
  knowledgeMerchantAPI.externalImport.mockReturnValueOnce(oldWrite.promise)
  await openImport()
  await previewJSON('[{"content":"原账号"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  await requestImport()
  const original = knowledgeMerchantAPI.externalImport.mock.calls[0][0].request_id
  currentUser.id = 8
  await settle(wrapper)
  expect(wrapper.get('textarea').element.value).toBe('')
  await previewJSON('[{"content":"新账号"}]')
  await setDestination()
  expect(wrapper.get('.import-write-button').element.disabled).toBe(false)
  knowledgeMerchantAPI.externalImport.mockImplementationOnce(async ({ request_id }) => ({ request_id, job_no: 'EXT-NEW', status: 'pending' }))
  await requestImport()
  oldWrite.resolve({ request_id: original, job_no: 'EXT-OLD', status: 'pending' })
  await settle(wrapper)
  expect(wrapper.get('.import-result').text()).toContain('EXT-NEW')
  expect(wrapper.text()).not.toContain('EXT-OLD')
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBe(original)
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(2)
})

it('确认框打开期间离开页面不会继续写入', async () => {
  const decision = Promise.withResolvers()
  confirmWrite.mockReturnValueOnce(decision.promise)
  await openImport()
  await previewJSON('[{"content":"不提交"}]')
  await setDestination()
  await requestImport()
  wrapper.unmount()
  decision.resolve('confirm')
  await decision.promise
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
  expect(sessionStorage.getItem('knowledge-import:41:7')).toBeNull()
})

it.each(['getItem', 'setItem'])('会话存储 %s 不可用时保留草稿并阻止提交', async method => {
  const report = vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  const original = Storage.prototype[method]
  vi.spyOn(Storage.prototype, method).mockImplementation(function (key, ...args) {
    if (key.startsWith('knowledge')) throw new DOMException('Storage blocked', 'SecurityError')
    return original.call(this, key, ...args)
  })
  await openImport()
  await previewJSON('[{"content":"保留这条"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  await requestImport()
  expect(report).toHaveBeenCalledWith(expect.stringContaining('无法为当前账号保存请求号'))
  expect(wrapper.get('textarea').element.value).toContain('保留这条')
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it('K1 结果沿用请求目标', async () => {
  const response = Promise.withResolvers()
  knowledgeMerchantAPI.externalImport.mockReturnValueOnce(response.promise)
  await openImport()
  await previewJSON('[{"content":"甲"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  await requestImport()
  expect(knowledgeMerchantAPI.externalImport.mock.calls[0][0].product_id).toBe('kb-2')
  await wrapper.getComponent({ name: 'ElSelect' }).setValue('kb-1')
  response.resolve({ job_no: 'K1', status: 'pending', async: true, total: 1 })
  await settle(wrapper)
  expect(wrapper.get('.import-result').text()).toContain('售后库（kb-2）')
})

it('K2 未知响应禁止重复提交', async () => {
  knowledgeMerchantAPI.externalImport.mockResolvedValue({})
  await openImport()
  await previewJSON('[{"content":"甲"}]')
  await setDestination()
  confirmWrite.mockResolvedValue('confirm')
  await requestImport()
  expect(wrapper.get('.import-result').text()).toContain('状态待核对')
  await wrapper.get('.import-preview-button').trigger('click')
  await settle(wrapper)
  await requestImport()
  expect(knowledgeMerchantAPI.externalImport).toHaveBeenCalledTimes(1)
})

it('K3 确认期间修改草稿需再次预览', async () => {
  const decision = Promise.withResolvers()
  confirmWrite.mockReturnValueOnce(decision.promise)
  knowledgeMerchantAPI.externalImport.mockResolvedValue({ status: 'pending', job_no: 'K3', async: true })
  await openImport()
  await previewJSON('[{"content":"甲"}]')
  await setDestination()
  await requestImport()
  expect(confirmWrite.mock.calls[0][0]).toContain('kb-2')
  await wrapper.getComponent({ name: 'ElSelect' }).setValue('kb-1')
  await wrapper.get('textarea').setValue('[{"content":"乙"}]')
  expect(wrapper.find('.import-preview').exists()).toBe(false)
  decision.resolve('confirm')
  await settle(wrapper)
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it('K4 清空凭据后不再恢复', async () => {
  await openImport()
  const input = wrapper.get('input[type="password"]')
  await input.setValue('synthetic-placeholder')
  await input.setValue('')
  wrapper.unmount()
  await openImport()
  expect(Boolean(wrapper.get('input[type="password"]').element.value)).toBe(false)
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})

it('K5 失败标识及详情脱敏', async () => {
  knowledgeMerchantAPI.externalImport.mockResolvedValue({ job_no: 'K5', status: 'completed', async: false, total: 1, accepted: 0, rejected: 1, failed_items: 1, errors: ['第 1 项: 合成失败原因'] })
  await openImport()
  await previewJSON('[{"content":"甲"}]')
  await setDestination()
  await wrapper.get('input[type="checkbox"]').setValue(true)
  confirmWrite.mockResolvedValue('confirm')
  await requestImport()
  const result = wrapper.get('.import-result')
  expect(result.get('.el-tag--danger').text()).toContain('全部失败')
  expect(result.text()).not.toContain('合成失败原因')
  expect(result.find('.el-tag--success').exists()).toBe(false)
  expect(ElMessage.success).not.toHaveBeenCalled()
})
