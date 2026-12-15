import { expect, test, vi } from 'vitest'
import { shallowMount, flushPromises } from '@vue/test-utils'
import OperationLogList from '@/views/operationLog/List.vue'
import { getOperationLogs, exportOperationLogs } from '@/api/operationLog'

vi.mock('@/api/operationLog', () => ({
  getOperationLogs: vi.fn().mockResolvedValue({ list: [], total: 0 }),
  exportOperationLogs: vi.fn().mockResolvedValue(new Blob()),
  getOperationLogDetail: vi.fn(),
}))

test('按批次和员工查询日志时分页和下载使用相同范围', async () => {
  const wrapper = shallowMount(OperationLogList, { global: { mocks: { $t: key => key }, stubs: {
    ElCard: true, ElButton: true, ElIcon: true, ElInput: true, ElSelect: true, ElOption: true,
    ElDatePicker: true, ElTable: true, ElTableColumn: true, ElPagination: true, ElDialog: true,
    ElDescriptions: true, ElDescriptionsItem: true,
  }, directives: { loading: () => {} } } })
  await flushPromises()
  const state = wrapper.vm.$.setupState
  state.searchKeyword = ' job-21 '
  state.filterModule = 'crm'
  state.filterUser = 'alex'
  state.dateRange = ['2026-11-20', '2026-11-21']
  state.pagination.page = 2
  await state.loadLogs()
  const scope = { resource_id: 'job-21', module: 'crm', user: 'alex' }
  expect(getOperationLogs).toHaveBeenLastCalledWith({ ...scope, page: 2, page_size: 20, start_time: '2026-11-20', end_time: '2026-11-21' })
  const download = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
  await state.exportLogs()
  expect(exportOperationLogs).toHaveBeenCalledWith({ ...scope, start_date: '2026-11-20', end_date: '2026-11-21' })
  download.mockRestore()
  wrapper.unmount()
})
