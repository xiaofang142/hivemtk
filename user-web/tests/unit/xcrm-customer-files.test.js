import { describe, expect, it, vi } from 'vitest'
import { crmApi } from '@/api/crm'
import { http } from '@/utils/request'
import { customerFile, customerExportParams, validCustomerUpload } from '@/views/crm/customerFiles'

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

  it('向导接受非空 CSV，拒绝表格、空文件及超过限制的文件', () => {
    expect(validCustomerUpload(new File(['phone\n123'], 'test.CSV'))).toBe(true)
    expect(validCustomerUpload(new File(['phone\n123'], 'test.xlsx'))).toBe(false)
    expect(validCustomerUpload(new File([], 'test.csv'))).toBe(false)
    expect(validCustomerUpload({ name: 'test.csv', size: (10 << 20) + 1 })).toBe(false)
  })
})
