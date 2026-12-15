import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { crmApi } from '@/api/crm'
import { http } from '@/utils/request'
import { customerFile, customerExportParams, validCustomerUpload } from '@/views/crm/customerFiles'
import ImportExport from '@/views/crm/ImportExport.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))

describe('客户 CSV 文件', () => {
  it('只导出所选来源、筛选项和列，CSV 请求二进制响应', async () => {
    const csv = new Blob(['name,phone\n张三,138****8000\n'], { type: 'text/csv; charset=utf-8' })
    http.get.mockResolvedValueOnce(csv)
    const query = customerExportParams({ source_account_id: 13, fields: ['name', 'phone'], industry: 'ecommerce', owner_user_id: 7, company_id: '3', tag: '客户', business_type: 'direct_sales', requirement_category: 'quote' }, 'csv')
    const file = customerFile(await crmApi.exportRows(query), 'csv')
    expect(file).toBe(csv)
    expect(http.get).toHaveBeenCalledWith('/api/manage/crm/export', { format: 'csv', entity_type: 'customer', source_account_id: 13, fields: 'name,phone', industry: 'ecommerce', owner_user_id: 7, company_id: '3', tag: '客户', business_type: 'direct_sales', requirement_category: 'quote' }, { responseType: 'blob' })
  })

  it('保留 JSON，拒绝错误响应和其他文件类型', () => {
    expect(customerFile({ rows: [{ name: '客户' }], total: 1 }, 'json').type).toContain('application/json')
    expect(() => customerFile(new Blob(['{}'], { type: 'application/json' }), 'csv')).toThrow()
    expect(() => customerFile({ rows: [] }, 'xlsx')).toThrow()
    expect(() => customerExportParams({ entity_type: 'company' }, 'csv')).toThrow()
    expect(() => customerExportParams({}, 'xlsx')).toThrow()
    expect(() => customerExportParams({ fields: ['unavailable'] }, 'csv')).toThrow()
    expect(() => customerExportParams({ source_account_id: ['A', 'B'] }, 'csv')).toThrow()
  })

  it('CSV 在通用拦截器取出 Blob 前保留真实批次、总数和脱敏状态', async () => {
    const csv = new Blob(['name\n客户\n'], { type: 'text/csv' })
    const report = vi.fn()
    http.get.mockImplementationOnce(async (_url, _params, config) => config.transformResponse(csv, {
      'x-export-job-id': 'exp_123', 'x-total-count': '1', 'x-sensitive-masked': 'true',
    }))
    expect(await crmApi.exportRows({ format: 'csv' }, report)).toBe(csv)
    expect(report).toHaveBeenCalledWith({ job_id: 'exp_123', total: 1, sensitive_masked: true })
  })

  it('按列顺序生成批次文件，筛选变化后不下载在途旧文件或复用批次', async () => {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: ImportExport }] })
    await router.push('/')
    const previousLocale = i18n.global.locale.value
    i18n.global.locale.value = 'zh'
    vi.spyOn(crmApi, 'businessDictionary').mockResolvedValue({ list: [] })
    vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
    const download = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = vi.fn(() => 'blob:csv')
      static revokeObjectURL = vi.fn()
    })
    const wrapper = mount(ImportExport, {
      global: {
        plugins: [router, ElementPlus, i18n],
        stubs: { ChannelAccountSelect: true, EntitySelect: true, CRMClassificationSelect: true, CRMVisibleSelect: true, ElSelect: true },
      },
    })
    try {
      await settle(wrapper)
      const file = new Blob(['phone,name\n138****0000,张三'], { type: 'text/csv' })
      http.get.mockClear().mockImplementationOnce(async (_path, _params, config) => config.transformResponse(file, {
        'x-export-job-id': 'exp_321', 'x-total-count': '1', 'x-sensitive-masked': 'true',
      }))
      const account = wrapper.getComponent({ name: 'ChannelAccountSelect' })
      account.vm.$emit('update:modelValue', 33)
      wrapper.get('.export-columns').getComponent({ name: 'ElSelect' }).vm.$emit('update:modelValue', ['phone', 'name'])
      await settle(wrapper)
      const csvAction = wrapper.get('.export-actions .el-button--primary')
      await csvAction.trigger('click')
      await settle(wrapper)
      expect(http.get).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/export', {
        entity_type: 'customer', format: 'csv', source_account_id: 33, fields: 'phone,name',
      }, { responseType: 'blob', transformResponse: expect.any(Function) })
      expect(download.mock.contexts[0].download).toBe('customers-exp_321.csv')
      expect(URL.createObjectURL).toHaveBeenCalledExactlyOnceWith(file)
      expect(URL.revokeObjectURL).toHaveBeenCalledExactlyOnceWith('blob:csv')
      expect(wrapper.get('.result').text()).toMatch(/共 1 条.*联系方式已脱敏.*exp_321/)
      const pending = Promise.withResolvers()
      http.get.mockReturnValueOnce(pending.promise)
      await csvAction.trigger('click')
      expect(http.get).toHaveBeenCalledTimes(2)
      account.vm.$emit('update:modelValue', 34)
      pending.resolve(file)
      await settle(wrapper)
      expect(download).toHaveBeenCalledOnce()
      expect(ElMessage.success).toHaveBeenCalledOnce()
      expect(wrapper.find('.result').exists()).toBe(false)
    } finally {
      wrapper.unmount()
      vi.restoreAllMocks()
      vi.unstubAllGlobals()
      i18n.global.locale.value = previousLocale
    }
  })

  it('向导接受非空 CSV，拒绝表格、空文件及超过限制的文件', () => {
    expect(validCustomerUpload(new File(['phone\n123'], 'test.CSV'))).toBe(true)
    expect(validCustomerUpload(new File(['phone\n123'], 'test.xlsx'))).toBe(false)
    expect(validCustomerUpload(new File([], 'test.csv'))).toBe(false)
    expect(validCustomerUpload({ name: 'test.csv', size: (10 << 20) + 1 })).toBe(false)
  })
})
