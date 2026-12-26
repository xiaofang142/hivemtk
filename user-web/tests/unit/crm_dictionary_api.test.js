import { expect, test, vi } from 'vitest'
import { http } from '@/utils/request'
import { crmApi } from '@/api/crm'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))

test('CRM forms request the readable industry dictionary', async () => {
  http.get.mockResolvedValueOnce({ parent: 'crm_industry', items: [{ value: 'logistics' }], transitions: [] })
  const dictionary = await crmApi.businessDictionary('crm_industry')
  expect(http.get).toHaveBeenCalledWith('/api/config/dictionaries/crm_industry')
  expect(dictionary.list[0].value).toBe('logistics')
})
