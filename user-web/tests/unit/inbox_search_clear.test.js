import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ElementPlus, { ElInput, ElPagination } from 'element-plus'

const mocks = vi.hoisted(() => ({
  get: vi.fn((url, params) => Promise.resolve(url === '/api/inbox/conversations'
    ? {
        list: params.nickname || params.keyword ? [] : [
          { id: 'conv-search', customer_name: '搜索回归客户', platform: 'web', status: 'open', unread_count: 0 }
        ],
        total: params.nickname || params.keyword ? 0 : 40
      }
    : {}))
}))

vi.mock('@/utils/request', () => ({ http: { get: mocks.get } }))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ userInfo: {} }) }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({
    ensure: vi.fn(),
    accountOptions: () => [],
    channelLabel: (value) => value,
    accountLabel: (value) => value
  })
}))

import List from '@/views/inbox/List.vue'
import i18n from '@/i18n'

let wrapper

beforeEach(async () => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  wrapper = mount(List, {
    global: {
      plugins: [ElementPlus, i18n],
      stubs: { ChannelSelect: true, EntityLabel: true }
    }
  })
  await flushPromises()
})

afterEach(() => wrapper?.unmount())

const listRequests = () => mocks.get.mock.calls.filter(([url]) => url === '/api/inbox/conversations')

async function expectClearRestoresFirstPage(placeholder, field) {
  const input = wrapper.findAllComponents(ElInput).find((item) => item.props('placeholder') === placeholder)
  expect(input).toBeTruthy()
  await input.find('input').setValue('no-matching-customer')
  await input.find('input').trigger('keyup.enter')
  await flushPromises()
  expect(listRequests().at(-1)[1][field]).toBe('no-matching-customer')
  expect(wrapper.findAll('.conv-item')).toHaveLength(0)

  wrapper.findAllComponents(ElPagination)[0].vm.$emit('current-change', 2)
  await flushPromises()
  expect(listRequests().at(-1)[1].page).toBe(2)

  const requestsBeforeClear = listRequests().length
  input.vm.$emit('update:modelValue', '')
  input.vm.$emit('clear')
  await flushPromises()

  expect(listRequests()).toHaveLength(requestsBeforeClear + 1)
  expect(listRequests().at(-1)[1]).toMatchObject({ page: 1, page_size: 20 })
  expect(listRequests().at(-1)[1][field]).toBeUndefined()
  expect(wrapper.findAll('.conv-item')).toHaveLength(1)
}

describe('收件箱搜索清除', () => {
  it('清除昵称筛选后立即恢复第一页会话', async () => {
    await expectClearRestoresFirstPage('用户昵称/客户ID', 'nickname')
  })

  it('清除客户关键词后立即恢复第一页会话', async () => {
    await expectClearRestoresFirstPage('客户名/ID', 'keyword')
  })
})
